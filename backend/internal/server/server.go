package server

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/audit"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/blocks"
	"tonatiuh/backend/internal/events"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/firstrun"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/live"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/panels"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/versions"
	"tonatiuh/backend/internal/wifi"
)

// Config is the API's configuration.
type Config struct {
	Hosts          []string       // names and IPs it is reached by: anything else is rejected
	TrustedProxies []netip.Prefix // whose X-Forwarded-For is trusted
	Timezone       *time.Location
	Syslog         string // folder
	Version        string
	Commit         string
	Repo           string // public repository, with a final «/» (bootstrap.Repo); empty: no guide or report links
	Now            func() time.Time
	Data           string // the core's folder: data/imports go there
	Notices        string // what release leaves behind: available.json is there
	CA             string // the local CA's certificate (DER or PEM): a path, or an http(s) URL of the edge over the internal network (0.1)
	Settings       string // folder of settings.json, which the collector reads; empty means Data
}

// Collector is what is asked of the collector.
type Collector interface {
	Request(ctx context.Context, method, rpath string, data, destination any) error
}

// Server joins the domains behind the API.
type Server struct {
	c         Config
	log       *slog.Logger
	Sessions  *sessions.Service
	Book      *auditlog.AuditLog
	Inventory *inventory.Inventory
	Series    *series.Series
	LiveHub   *live.LiveHub
	Events    *events.Center
	Actions   *actions.Actions
	Backups   *backups.Backups
	Silences  *audit.Silences
	Sets      *panels.Panels
	Collector Collector
	OUI       *oui.List
	Tasks     *tasks.Logging
	Scheduler *scheduled.Service       // scheduled changes
	Blocks    *blocks.Service          // on the Wi-Fi
	Software  *versions.Service        // what each device says about itself
	Agents    *agents.Service          // the agents' credentials
	Own       func() []reports.Finding // what the core knows about itself (audit log)
	Since     time.Time                // when this version first started; zero if unknown
	First     *firstrun.First          // the first-run wizard (0.1)
	firstDone firstDone

	dryRuns dryRuns
	configs configs

	bound  *bucket
	video  []byte
	guides map[string][]api.Guide // by language
	memo   memory
	end    chan struct{}
	once   sync.Once
}

//go:embed guides.es.json
var jsonGuides []byte

//go:embed guides.json
var guidesInJSON []byte

// New returns a server; the domains are set before Handler.
func New(c Config, log *slog.Logger) (*Server, error) {
	s := &Server{c: c, log: log, end: make(chan struct{}), bound: &bucket{byIP: map[string]*drops{}, now: c.Now}, video: make([]byte, 32), memo: memory{now: c.Now, m: map[string]*recall{}}}
	_, _ = rand.Read(s.video)
	s.guides = map[string][]api.Guide{}
	for i, d := range map[string][]byte{"es": jsonGuides, "en": guidesInJSON} {
		var l []api.Guide
		if err := json.Unmarshal(d, &l); err != nil {
			return nil, err
		}
		s.guides[i] = l
	}
	return s, nil
}

// Handler is the complete HTTP handler.
func (s *Server) Handler() (http.Handler, error) {
	ops, err := readOperations()
	if err != nil {
		return nil, err
	}
	if s.Series != nil {
		s.Series.Name(s.SwitchName)
		if s.Inventory != nil {
			s.Series.Inventoried(func(m string) bool { return s.Inventory.Snapshot().FromMAC(m) != nil })
		}
	}
	r := &routes{mux: http.NewServeMux(), s: s, ops: ops}
	si := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.fail(w, q, fault.Invalid("shape", "Invalid request").T("error.request.shape"))
		},
		ResponseErrorHandlerFunc: s.fail,
	})
	api.HandlerWithOptions(si, api.StdHTTPServerOptions{BaseURL: prefix, BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.fail(w, q, fault.Invalid("shape", "Invalid request").T("error.request.shape"))
		}})
	if r.n != len(ops) {
		return nil, fmt.Errorf("the contract has %d operations and %d are served", len(ops), r.n)
	}
	r.mux.HandleFunc("GET /internal/video", s.videoPermission)
	r.mux.HandleFunc("/", func(w http.ResponseWriter, q *http.Request) {
		s.fail(w, q, fault.NotFound("Not found").T("error.request.not_found"))
	})
	return s.handler(r), nil
}

// memory shares for a few seconds what is costly to compute among those watching. Once at a time per key.
type memory struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[string]*recall
}

type recall struct {
	mu sync.Mutex
	t  time.Time
	v  any
}

const maxMemories = 64

func remember[T any](m *memory, keyName string, lasts time.Duration, f func() (T, error)) (T, error) {
	m.mu.Lock()
	r := m.m[keyName]
	if r == nil {
		if len(m.m) >= maxMemories {
			clear(m.m)
		}
		r = &recall{}
		m.m[keyName] = r
	}
	m.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.t.IsZero() && m.now().Sub(r.t) < lasts {
		return r.v.(T), nil
	}
	v, err := f()
	if err == nil {
		r.v, r.t = v, m.now()
	}
	return v, err
}

// ── conversions ─────────────────────────────────────────────────────────────

func (s *Server) statusReport() reports.Base {
	return reports.Base{S: s.Series, Inv: s.Inventory.Snapshot(), Timezone: s.c.Timezone, Today: s.c.Now(), TplinkPort: s.LiveHub.TplinkPort()}
}

func (s *Server) actor(ctx context.Context) inventory.Actor {
	p := de(ctx)
	return inventory.Actor{Who: p.ses.User, Since: p.ip}
}

func uid(id string) openapi_types.UUID { return ids.UUID(id) }

func uidP(id *string) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	u := ids.UUID(*id)
	return &u
}

func deviceId(e *inventory.Device) *openapi_types.UUID {
	if e == nil {
		return nil
	}
	return uidP(&e.ID)
}

func text(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

func f32(v *float64) *float32 {
	if v == nil {
		return nil
	}
	x := float32(*v)
	return &x
}

func ent(v *int64) *int {
	if v == nil {
		return nil
	}
	x := int(*v)
	return &x
}

func date(ts int64) time.Time { return time.Unix(ts, 0).UTC() }

func pDate(ts *int64) *time.Time {
	if ts == nil {
		return nil
	}
	t := date(*ts)
	return &t
}

// measured: zero means it was not measured (a Wi-Fi client's channel, SNR and speed).
// mbps turns the controller's (integer) mbps into the contract's number; 0 means «no data».
func mbps(n int) *float64 {
	if n == 0 {
		return nil
	}
	return new(float64(n))
}

func measured(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func notZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func o[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// pass converts between structs with the same JSON, allowing no extra fields.
func pass[T any](x any) (T, error) {
	var r T
	j, err := json.Marshal(x)
	if err != nil {
		return r, err
	}
	d := json.NewDecoder(strings.NewReader(string(j)))
	d.DisallowUnknownFields()
	return r, d.Decode(&r)
}

func cursor(c *string) (int64, error) {
	if c == nil || *c == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(*c, 10, 64)
	if err != nil || n <= 0 {
		return 0, fault.Invalid("cursor", "Invalid cursor").T("error.request.cursor")
	}
	return n, nil
}

func location(l *inventory.Location) *api.Location {
	if l == nil {
		return nil
	}
	r := &api.Location{Floor: l.Floor, X: float32(l.X), Y: float32(l.Y), Angle: f32(l.Angle)}
	if len(l.Label) == 2 {
		r.Label = &[]float32{float32(l.Label[0]), float32(l.Label[1])}
	}
	return r
}

func fromLocation(l *api.Location) *inventory.Location {
	if l == nil {
		return nil
	}
	r := &inventory.Location{Floor: l.Floor, X: float64(l.X), Y: float64(l.Y)}
	if l.Angle != nil {
		a := float64(*l.Angle)
		r.Angle = &a
	}
	if l.Label != nil {
		for _, x := range *l.Label {
			r.Label = append(r.Label, float64(x))
		}
	}
	return r
}

func (s *Server) device(ctx context.Context, e *inventory.Device) api.Device {
	state, since := s.LiveHub.State(e.ID)
	if e.Stage == inventory.Retired {
		state, since = "unknown", nil
	}
	r := api.Device{Id: uid(e.ID), Name: e.Name, Type: e.Type, Icon: e.Icon, Model: e.Model, Owner: e.Owner, Notes: e.Notes, Stage: api.DeviceStage(e.Stage),
		State: api.DeviceState(state), StateSince: since, Interfaces: []api.Interface{}, Location: location(e.Location), Streams: []api.Stream{}, Replaces: uidP(e.ToReplaces), Revision: e.Revision,
		Monitoring:  api.Monitoring{Type: api.MonitoringType(e.Monitoring.Type), Port: e.Monitoring.Port, Quality: e.Monitoring.Quality, OffOnPurpose: e.Monitoring.PurposeToTurnsoff},
		NetworkRole: api.NetworkRole{SyslogSender: e.NetworkRole.SyslogSender, Presence: e.NetworkRole.Presence, FixedPoint: e.NetworkRole.FixedPoint, Ap: e.NetworkRole.AP, Rule: e.NetworkRole.Rule}}
	seen, snapshot := s.Series.SeenAll(), s.LiveHub.Snapshot()
	for _, i := range e.Interfaces {
		x := api.Interface{Id: uid(i.ID), Mac: i.MAC, IpMode: api.InterfaceIpMode(i.IPMode), ExpectedIp: i.ExpectedIP}
		if i.MAC != nil {
			x.PrivateMac, x.Vendor = reading.PrivateMAC(*i.MAC), s.OUI.Vendor(*i.MAC)
			if v, there := seen[*i.MAC]; there {
				x.View, x.Where, x.Ip = pDate(&v.Last), text(s.rawWhere(v.MAC, v.Where, v.Last)), text(v.IP)
				x.Texts = inAPI(s.tWhere(s.rawWhere(v.MAC, v.Where, v.Last)))
			}
			if snapshot.Switch != nil && snapshot.Switch.ARP[*i.MAC] != "" {
				x.Ip = text(snapshot.Switch.ARP[*i.MAC])
			}
		}
		if r.Vendor == "" {
			r.Vendor = x.Vendor
		}
		r.Interfaces = append(r.Interfaces, x)
	}
	for _, f := range e.Streams {
		r.Streams = append(r.Streams, api.Stream{Type: api.StreamType(f.Type), Channel: f.Channel, Secret: api.StreamSecret(f.Secret), Path: f.Path, Port: f.Port, Profile: f.Profile})
	}
	s.token(&r, e, de(ctx).ses.Role)
	return r
}

// interfaces from the body as they came: here it matters whether a field came null or did not come.
func (s *Server) interfaces(ctx context.Context, rpath ...string) *[]inventory.NewInterface {
	raw := json.RawMessage(de(ctx).body)
	for _, k := range rpath {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m[k] == nil {
			return nil
		}
		raw = m[k]
	}
	var l []map[string]*string
	if json.Unmarshal(raw, &l) != nil || l == nil {
		return nil
	}
	r := []inventory.NewInterface{}
	for _, x := range l {
		n := inventory.NewInterface{MAC: o(x["mac"], ""), IPMode: x["ipMode"], IP: x["expectedIp"]}
		_, n.IPSets = x["expectedIp"]
		r = append(r, n)
	}
	return &r
}

func newer(n api.NewDevice, iface *[]inventory.NewInterface) inventory.New {
	r := inventory.New{Name: n.Name, Type: n.Type, Icon: n.Icon, Model: n.Model, Owner: n.Owner, Notes: n.Notes, MACs: n.Macs, Interfaces: iface, Location: fromLocation(n.Location)}
	r.Token = inventory.NewToken{Serial: n.Serial, OsSoftware: n.SoftwareOs, SoftwareVersion: n.SoftwareVersion, Purchase: n.Purchase, Warranty: n.Warranty, Labels: n.Labels, Services: n.WatchedServices}
	if n.Documents != nil {
		l := []inventory.Document{}
		for _, d := range *n.Documents {
			l = append(l, inventory.Document{Title: d.Title, Type: string(d.Type), Value: d.Value})
		}
		r.Token.Documents = &l
	}
	if v := n.Monitoring; v != nil {
		r.Monitoring = &inventory.Monitoring{Type: string(v.Type), Port: v.Port, Quality: v.Quality, PurposeToTurnsoff: v.OffOnPurpose}
	}
	if v := n.NetworkRole; v != nil {
		r.NetworkRole = &inventory.NetworkRole{SyslogSender: v.SyslogSender, Presence: v.Presence, FixedPoint: v.FixedPoint, AP: v.Ap, Rule: v.Rule}
	}
	if n.Streams != nil {
		f := []inventory.Stream{}
		for _, x := range *n.Streams {
			f = append(f, inventory.Stream{Type: string(x.Type), Channel: x.Channel, Path: x.Path, Port: x.Port, Profile: x.Profile})
		}
		r.Streams = &f
	}
	return r
}

func (s *Server) client(c reading.Client) api.WifiClient {
	inv := s.Inventory.Snapshot()
	r := api.WifiClient{Blockable: true, Mac: c.MAC, Device: deviceId(inv.FromMAC(c.MAC)), Name: text(inv.Name(c.MAC)), Ip: text(c.IP), Ap: c.AP, Ssid: text(c.SSID), Channel: measured(c.Channel), Snr: measured(c.SNR), Mbps: mbps(c.Mbps), Since: c.Since}
	if b := api.WifiClientBand(c.KnownBand()); b != "" {
		r.Band = &b
	}
	byRssi, bySnr := "", ""
	if c.WithSignal() {
		r.Rssi, byRssi = &c.RSSI, quality(c.RSSI)
	}
	if c.SNR > 0 {
		bySnr = wifi.SNRQuality(float64(c.SNR))
	}
	if q := api.WifiClientQuality(wifi.Worst(byRssi, bySnr)); q != "" { // The worst wins
		r.Quality = &q
	}
	if c.Protocol != "" {
		p := api.WifiProtocol(c.Protocol)
		r.Protocol = &p
	}
	r.Streams, r.Vlan, r.Authentication = c.Streams, c.VLAN, text(c.Authentication)
	return r
}

// tplinkClient in the Wi-Fi list: «via TP-Link», without signal or quality (its firmware doesn't give them).
// With its speed, «since» (read time minus time connected) and its band's SSID; it can't be blocked.
func (s *Server) tplinkClient(c reading.TplinkClient, wasRead time.Time) api.WifiClient {
	inv, via := s.Inventory.Snapshot(), api.WifiClientViaTplink
	r := api.WifiClient{Mac: c.MAC, Device: deviceId(inv.FromMAC(c.MAC)), Name: text(cmp.Or(inv.Name(c.MAC), c.Name)), Ip: text(c.IP), Ap: apTplink, Via: &via,
		Mbps: c.Mbps, Ssid: text(c.SSID)}
	if b := api.WifiClientBand(c.Band); b != "" {
		r.Band = &b
	}
	if x, es := c.Client(wasRead); es {
		r.Since = x.Since
	}
	return r
}

const apTplink = reading.APTplink

// NetworkEvent in the contract's shape (it also goes out on the live stream).
func (s *Server) NetworkEvent(e series.Event) api.NetworkEvent {
	r := api.NetworkEvent{When: date(e.TS), Type: api.NetworkEventType(e.Type), Object: e.Object, Device: deviceId(s.Inventory.Snapshot().FromMAC(e.Object)), From: s.locationOf(e.From), To: s.locationOf(e.A)}
	if c, p, ok := reading.FromOtherSwitch(e.Object); ok { // a port of another switch: its key apart
		r.Switch, r.Object = &c, p
		if d, _ := s.LiveHub.Snapshot().FromSwitch(c); d != nil {
			for _, x := range d.Ports {
				if x.Port == p {
					r.Name = text(x.Description)
				}
			}
		}
		return r
	}
	r.Name = s.name(e.Object, nil)
	return r
}

// locationOf an event (where a MAC moved from and to): a port of another switch, with that switch's name.
func (s *Server) locationOf(l *string) *string {
	if l == nil {
		return nil
	}
	if c, p, ok := reading.FromOtherSwitch(*l); ok {
		return text(s.SwitchName(c) + " " + p)
	}
	return l
}

// name an object is shown with: the device's, or the port's description. Nil if it has none.
func (s *Server) name(object string, device *string) *string {
	inv := s.Inventory.Snapshot()
	if device != nil {
		if e := inv.Device(*device); e != nil {
			return text(e.Name)
		}
	}
	for _, p := range s.LiveHub.Snapshot().Ports() {
		if p.Port == object {
			return text(p.Description)
		}
	}
	return text(inv.Name(object))
}

// noData: the source hasn't delivered its first reading yet. The message is the key's English text; what is unused.
func noData(what, keyName string) error {
	return fault.NotAvailable("no_data", "%s", cmp.Or(noDataText[keyName], "There's no reading yet")).T(keyName)
}

// noDataText: the English texts of error.no_data.* (contract/texts/en.yaml).
var noDataText = map[string]string{
	"error.no_data.network":   "There's no reading from the network yet",
	"error.no_data.wifi":      "There's no Wi-Fi reading yet",
	"error.no_data.switch":    "There's no reading from the switch yet",
	"error.no_data.neighbors": "There's no reading of neighboring networks yet",
	"error.no_data.internet":  "There's no internet reading yet",
	"error.no_data.host":      "There's no reading from the server yet",
	"error.no_data.printer":   "There's no reading from the printer yet",
	"error.no_data.printer3d": "There's no reading from the 3D printer yet",
}

// ── video ───────────────────────────────────────────────────────────────────

const lasts = 2 * time.Minute

func (s *Server) videoSigning(stream, session string, expires int64) string {
	m := hmac.New(sha256.New, s.video)
	fmt.Fprintf(m, "%s\n%s\n%d", stream, session, expires)
	return strconv.FormatInt(expires, 36) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// videoPermission answers the edge (Caddy, forward_auth) whether that stream may be given to that session. The key is short-lived and belongs to that session.
func (s *Server) videoPermission(w http.ResponseWriter, r *http.Request) {
	err := func() error {
		g, err := r.Cookie(cookie)
		if err != nil {
			return fault.NoSession("no_session", "Sign in first").T("error.session.login")
		}
		ses, err := s.Sessions.Validate(r.Context(), g.Value)
		if err != nil {
			return err
		}
		u, err := url.Parse(r.Header.Get("X-Forwarded-Uri"))
		if err != nil || !strings.HasPrefix(u.Path, "/video/") || r.Method != http.MethodGet {
			return fault.Forbidden("video", "Invalid address").T("error.video.address")
		}
		q := u.Query()
		v, _, _ := strings.Cut(q.Get("key"), ".")
		expires, err := strconv.ParseInt(v, 36, 64)
		if err != nil || s.c.Now().Unix() > expires || !hmac.Equal([]byte(q.Get("key")), []byte(s.videoSigning(q.Get("src"), ses.ID, expires))) {
			return fault.Forbidden("video", "The video permission expired").T("error.video.expired")
		}
		return nil
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
