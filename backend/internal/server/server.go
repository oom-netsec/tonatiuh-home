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

// Config de la API.
type Config struct {
	Hosts          []string       // nombres e IP con que se llega: todo lo demás se rechaza
	TrustedProxies []netip.Prefix // de quién se cree X-Forwarded-For
	Timezone       *time.Location
	Syslog         string // carpeta
	Version        string
	Commit         string
	Now            func() time.Time
	Data           string // carpeta del núcleo: ahí van datos/importaciones
	Notices        string // lo que release deja dicho: ahí está disponible.json
	CA             string // certificado de la CA local (DER o PEM): una ruta, o una URL http(s) de la puerta por la red interna (0.1)
	Settings       string // carpeta de ajustes.json, que lee el recolector; vacía, Datos
}

// Recolector es lo que se le pide al recolector.
type Collector interface {
	Request(ctx context.Context, method, rpath string, data, destination any) error
}

// Servidor junta los dominios detrás de la API.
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
	Scheduler *scheduled.Service       // cambios programados
	Blocks    *blocks.Service          // en el Wi-Fi
	Software  *versions.Service        // lo que cada equipo dice de sí mismo
	Agents    *agents.Service          // credenciales de los agentes
	Own       func() []reports.Finding // lo que el núcleo sabe de sí mismo (bitácora)
	Since     time.Time                // cuándo arrancó por primera vez esta versión; cero si no se sabe
	First     *firstrun.First          // el asistente del primer arranque (0.1)
	firstDone firstDone

	dryRuns dryRuns
	configs configs

	bound  *bucket
	video  []byte
	guides map[string][]api.Guide // por idioma
	memo   memory
	end    chan struct{}
	once   sync.Once
}

//go:embed guias.json
var jsonGuides []byte

//go:embed guias.en.json
var guidesInJSON []byte

// Nuevo servidor; los dominios se ponen antes de Manejador.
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

// Manejador HTTP completo.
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
	yes := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.fail(w, q, fault.Invalid("forma", "Petición inválida").T("error.peticion.forma"))
		},
		ResponseErrorHandlerFunc: s.fail,
	})
	api.HandlerWithOptions(yes, api.StdHTTPServerOptions{BaseURL: prefix, BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.fail(w, q, fault.Invalid("forma", "Petición inválida").T("error.peticion.forma"))
		}})
	if r.n != len(ops) {
		return nil, fmt.Errorf("el contrato tiene %d operaciones y se sirven %d", len(ops), r.n)
	}
	r.mux.HandleFunc("GET /interno/video", s.videoPermission)
	r.mux.HandleFunc("/", func(w http.ResponseWriter, q *http.Request) {
		s.fail(w, q, fault.NotFound("No existe").T("error.peticion.no_existe"))
	})
	return s.handler(r), nil
}

// memoria comparte unos segundos lo que cuesta calcular, entre quienes miran. Una sola vez a la vez por clave.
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

// ── conversiones ────────────────────────────────────────────────────────────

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

// medido: cero es que no se midió (canal, SNR y velocidad de un cliente Wi-Fi).
// mbps del controlador (entera) como número del contrato; 0 es «sin dato».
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

func or[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// pasar convierte entre estructuras con el mismo JSON, sin dejar campos de más.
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
		return 0, fault.Invalid("cursor", "Cursor inválido").T("error.peticion.cursor")
	}
	return n, nil
}

func location(l *inventory.Location) *api.Location {
	if l == nil {
		return nil
	}
	r := &api.Location{Floor: l.Floor, X: float32(l.X), And: float32(l.And), Angle: f32(l.Angle)}
	if len(l.Label) == 2 {
		r.Label = &[]float32{float32(l.Label[0]), float32(l.Label[1])}
	}
	return r
}

func fromLocation(l *api.Location) *inventory.Location {
	if l == nil {
		return nil
	}
	r := &inventory.Location{Floor: l.Floor, X: float64(l.X), And: float64(l.And)}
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
		state, since = "desconocido", nil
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

// interfaces del cuerpo tal como llegaron: aquí importa si un campo vino nulo o no vino.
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
		n := inventory.NewInterface{MAC: or(x["mac"], ""), IPMode: x["modoIp"], IP: x["ipEsperada"]}
		_, n.IPSets = x["ipEsperada"]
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
	if q := api.WifiClientQuality(wifi.Worst(byRssi, bySnr)); q != "" { // Gana la peor
		r.Quality = &q
	}
	if c.Protocol != "" {
		p := api.WifiProtocol(c.Protocol)
		r.Protocol = &p
	}
	r.Streams, r.Vlan, r.Authentication = c.Streams, c.VLAN, text(c.Authentication)
	return r
}

// clienteTplink en la lista del Wi-Fi: «vía TP-Link», sin señal ni calidad (su firmware no la da).
// Con su velocidad, «desde» (leido menos el tiempo conectado) y el SSID de su banda; no se bloquea.
func (s *Server) tplinkClient(c reading.TplinkClient, wasRead time.Time) api.WifiClient {
	inv, via := s.Inventory.Snapshot(), api.WifiClientViaTplink
	r := api.WifiClient{Mac: c.MAC, Device: deviceId(inv.FromMAC(c.MAC)), Name: text(cmp.Or(inv.Name(c.MAC), c.Name)), Ip: text(c.IP), Ap: apTplink, Via: &via,
		Mbps: c.Mbps, Ssid: text(c.SSID)}
	if b := api.WifiClientBand(c.Band); b != "" {
		r.Band = &b
	}
	if x, is := c.Client(wasRead); is {
		r.Since = x.Since
	}
	return r
}

const apTplink = reading.APTplink

// EventoRed en la forma del contrato (también sale por el flujo en vivo).
func (s *Server) NetworkEvent(e series.Event) api.NetworkEvent {
	r := api.NetworkEvent{When: date(e.TS), Type: api.NetworkEventType(e.Type), Object: e.Object, Device: deviceId(s.Inventory.Snapshot().FromMAC(e.Object)), From: s.locationOf(e.De), To: s.locationOf(e.A)}
	if c, p, ok := reading.FromOtherSwitch(e.Object); ok { // un puerto de otro switch: su clave aparte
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

// lugarDe un evento (de dónde a dónde se movió una MAC): un puerto de otro switch, con el nombre de ese switch.
func (s *Server) locationOf(l *string) *string {
	if l == nil {
		return nil
	}
	if c, p, ok := reading.FromOtherSwitch(*l); ok {
		return text(s.SwitchName(c) + " " + p)
	}
	return l
}

// nombre con que se muestra un objeto: el del equipo, o la descripción del puerto. Nulo si no tiene.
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

// sinDatos: la fuente aún no entrega su primera lectura.
func noData(what, keyName string) error {
	return fault.NotAvailable("sin_datos", "Aún no hay lectura %s", what).T(keyName)
}

// ── video ───────────────────────────────────────────────────────────────────

const lasts = 2 * time.Minute

func (s *Server) videoSigning(stream, session string, expires int64) string {
	m := hmac.New(sha256.New, s.video)
	fmt.Fprintf(m, "%s\n%s\n%d", stream, session, expires)
	return strconv.FormatInt(expires, 36) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// permisoVideo contesta a la puerta (Caddy, forward_auth) si ese flujo se le puede dar a esa sesión. La clave es corta y de esa sesión.
func (s *Server) videoPermission(w http.ResponseWriter, r *http.Request) {
	err := func() error {
		g, err := r.Cookie(cookie)
		if err != nil {
			return fault.NoSession("sin_sesion", "Entra primero").T("error.sesion.entra")
		}
		ses, err := s.Sessions.Validate(r.Context(), g.Value)
		if err != nil {
			return err
		}
		u, err := url.Parse(r.Header.Get("X-Forwarded-Uri"))
		if err != nil || !strings.HasPrefix(u.Path, "/video/") || r.Method != http.MethodGet {
			return fault.Forbidden("video", "Dirección inválida").T("error.video.direccion")
		}
		q := u.Query()
		v, _, _ := strings.Cut(q.Get("clave"), ".")
		expires, err := strconv.ParseInt(v, 36, 64)
		if err != nil || s.c.Now().Unix() > expires || !hmac.Equal([]byte(q.Get("clave")), []byte(s.videoSigning(q.Get("src"), ses.ID, expires))) {
			return fault.Forbidden("video", "Permiso de video vencido").T("error.video.vencido")
		}
		return nil
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
