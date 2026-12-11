package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/audit"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/blocks"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/events"
	"tonatiuh/backend/internal/executor"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/firstrun"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/live"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/panels"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
	"tonatiuh/backend/internal/versions"
	"tonatiuh/backend/internal/wsd"
)

var ctx = context.Background()

const (
	pin     = "482913"
	keyName = "una contraseña larga"
	host    = "tonatiuh.local"
)

func mac(n int) string     { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
func txt(s string) *string { return &s }

// fakeExecutor checks a PIN and accepts actions.
type fakeExecutor struct {
	mu          sync.Mutex
	down        bool
	err         func(rpath string) error // what fails
	mute        bool                     // it does not answer reads: the switch is not responding
	pins        int
	wifi        *executor.Blocks // nil: not configured
	requested   []string
	plan        orders.Plan                          // the last one it accepted
	others      []string                             // the other switches it writes to
	permissions []orders.Permission                  // the ones it granted
	ends        func(orders.Plan, *orders.PlanState) // how it ends; nil: still in progress
	notices     map[string]string                    // ports of the main switch with a warning: scheduling them asks for confirmation
	pinned      string                               // the first-run PIN (0.1)
}

func (e *fakeExecutor) Request(ctx context.Context, method, rpath string, data, destination any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err != nil {
		if err := e.err(rpath); err != nil {
			return err
		}
	}
	if e.mute && method == "GET" {
		e.mu.Unlock()
		<-ctx.Done()
		e.mu.Lock()
		return signing.ErrNoResponse
	}
	e.requested = append(e.requested, method+" "+rpath)
	if strings.HasPrefix(rpath, "/wifi") {
		return e.blocks(ctx, method, rpath, data, destination)
	}
	if e.down {
		return signing.ErrNoService
	}
	bad := func(p string) error {
		e.pins++
		if p != pin {
			return fault.NoSession("pin", "Wrong PIN").T("error.pin.wrong")
		}
		return nil
	}
	if x, es := data.(orders.PIN); es && rpath == "/pin/set" {
		if e.pinned != "" { // like the real one: with a PIN set it is not changed here
			return fault.Conflict("pin_already_set", "A PIN is already set: it can't be changed from the setup wizard").T("error.pin.already_set")
		}
		e.pinned = x.PIN
		return nil
	}
	switch x := data.(type) {
	case orders.PIN:
		return bad(x.PIN)
	case orders.Action:
		if x.Action == "off" && !x.Confirmed && x.Port != nil && *x.Port == "Gi0/11" {
			return fault.ConfirmMissing("the internet goes down").T("error.action.confirm", "warning", "the internet goes down")
		}
		if err := bad(x.PIN); err != nil {
			return err
		}
		*destination.(*orders.State) = orders.State{ID: x.ID, Switch: x.Switch, Action: x.Action, Port: x.Port, Phase: orders.InProgress, Start: time.Now().UTC()}
		return nil
	}
	if x, es := data.(orders.NewPermission); es {
		if a, there := e.notices[x.Port]; there && !x.Confirmed {
			return fault.ConfirmMissing("%s", a).T("error.action.confirm", "warning", a)
		}
		if err := bad(x.PIN); err != nil {
			return err
		}
		x.Created = time.Now().UTC()
		e.permissions = append(e.permissions, x.Permission)
		*destination.(*orders.Permission) = x.Permission
		return nil
	}
	if x, es := data.(orders.Plan); es {
		if err := bad(x.PIN); err != nil {
			return err
		}
		e.plan = x
		*destination.(*orders.PlanState) = orders.PlanState{ID: x.ID, Port: x.Port, Phase: orders.InProgress, Step: "applying", LastsS: 30, Start: time.Now().UTC()}
		return nil
	}
	if strings.HasSuffix(rpath, "?switch=sotano") {
		switch d := destination.(type) {
		case *[]orders.Available:
			*d = []orders.Available{{Actions: []string{"save"}}, {Port: txt("Gi0/9"), Actions: []string{"off"}}, {Port: txt("Gi0/24"), Actions: []string{}, Warning: txt("Link to main.home")}}
		case *map[string]orders.Protected:
			*d = map[string]orders.Protected{"Gi0/24": {Blocks: []string{"off"}, Warning: "Link to main.home", Link: "main.home"}}
		}
		return nil
	}
	switch d := destination.(type) {
	case *[]string: // GET /switches
		*d = append([]string{"switch"}, e.others...)
	case *orders.PlanState:
		*d = orders.PlanState{ID: e.plan.ID, Port: e.plan.Port, Phase: orders.InProgress, Step: "applying"}
		if e.ends != nil {
			e.ends(e.plan, d)
		}
	case *[]orders.Available:
		*d = []orders.Available{{Actions: []string{"save"}}, {Port: txt("Gi0/9"), Actions: []string{"off"}, Schedulable: []string{"off", "bounce"}}}
		for p, a := range e.notices {
			*d = append(*d, orders.Available{Port: txt(p), Actions: []string{"off"}, Schedulable: []string{"off", "bounce"}, Warning: txt(a)})
		}
	case *map[string]orders.Protected:
		*d = map[string]orders.Protected{"Gi0/13": {Blocks: []string{"off"}, Warning: "x"}}
	case *orders.State:
		*d = orders.State{ID: rpath[len("/actions/"):], Action: "off", Phase: orders.Done, After: txt("off")}
	}
	return nil
}

type fakeCollector struct {
	requested  []string
	err        error
	connectors []collector.ConnectorState
	test       home.Result // what POST /cameras/test answers
	wsd        wsd.Result  // what discover answers
	testedOne  []home.Test
	// 0.2, the blocks
	legacy        map[string]map[string]any
	assigned      map[string]bool
	secrets       []map[string]*string // what was sent to PUT /connectors/secrets
	connectorTest collector.Test
	tested        []map[string]any // what was sent to POST /connectors/{id}/test
}

func (r *fakeCollector) Request(_ context.Context, m, rpath string, data, destination any) error {
	r.requested = append(r.requested, m+" "+rpath)
	if r.err != nil {
		return r.err
	}
	if d, es := destination.(*[]byte); es {
		*d = []byte("\x89PNG")
	}
	switch d := destination.(type) {
	case *map[string]map[string]any:
		*d = r.legacy
	case *map[string]bool:
		*d = r.assigned
	case *collector.Test:
		*d = r.connectorTest
	}
	if c, es := data.(map[string]any); es && strings.HasSuffix(rpath, "/test") && strings.HasPrefix(rpath, "/connectors/") {
		r.tested = append(r.tested, c)
	}
	if c, es := data.(map[string]*string); es && rpath == "/connectors/secrets" {
		r.secrets = append(r.secrets, c)
		if r.assigned == nil {
			r.assigned = map[string]bool{}
		}
		for n, v := range c {
			r.assigned[n] = v != nil
		}
	}
	if d, es := destination.(*[]collector.ConnectorState); es {
		*d = r.connectors
	}
	if d, es := destination.(*wsd.Result); es {
		*d = r.wsd
	}
	if d, es := destination.(*home.Result); es {
		r.testedOne = append(r.testedOne, data.(home.Test))
		*d = r.test
	}
	return nil
}

const cfg = "version 15.2\nhostname SW\nenable secret 9 abc\ninterface GigabitEthernet0/1\n description a\ninterface GigabitEthernet0/2\n description b\nend\n"

type bench struct {
	t         *testing.T
	settings  string // folder of settings.json (0.1)
	s         *Server
	h         http.Handler
	ej        *fakeExecutor
	re        *fakeCollector
	bit       *auditlog.AuditLog
	cookie    map[string]string // role → cookie
	wall      string
	v         *live.LiveHub
	center    *events.Center
	mu        sync.Mutex
	skew      time.Duration
	idle      time.Time // with it, the clock does not run (only with passes)
	withLimit bool
	op        *db.Base
	agents    string   // the folder of the host's file
	data      string   // the core's
	changes   []string // the change marks live announced (summary, internet…)
}

func (b *bench) now() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.idle.IsZero() {
		return b.idle.Add(b.skew)
	}
	return time.Now().Add(b.skew)
}

// stop halts the bench clock where it is.
func (b *bench) stop() { b.mu.Lock(); b.idle = time.Now(); b.mu.Unlock() }

func newBench(t *testing.T) *bench {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	d := t.TempDir()
	b := &bench{t: t, ej: &fakeExecutor{}, re: &fakeCollector{}, cookie: map[string]string{}}
	open := func(n string, op bool) *db.Base {
		m := migrations.Series
		if op {
			m = migrations.Operations
		}
		x, err := db.Open(ctx, filepath.Join(d, n), m, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { x.Close() })
		return x
	}
	op, se := open("o.db", true), open("s.db", false)
	b.op = op
	b.bit = auditlog.New(op, filepath.Join(d, "anchor"), b.now)
	ses, err := sessions.New(ctx, op, b.bit, b.now)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventory.Open(ctx, op, b.bit, b.now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	his, err := series.Open(ctx, se, b.now, log)
	if err != nil {
		t.Fatal(err)
	}
	b.center = events.New(func(bool) {})
	b.v, err = live.New(ctx, his, inv.Snapshot, b.now, log, live.Notices{Version: func(l []reading.Version) { b.s.Software.Receive(ctx, l) }, State: func(string, string, time.Time) {}, Traffic: func(time.Time, []reading.Port) {}, Network: func(series.Event) {}, Change: func(q string) { b.mu.Lock(); b.changes = append(b.changes, q); b.mu.Unlock() }, Source: func(live.Source) {}})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "ca.der"), []byte("CA de prueba"), 0o644)
	b.s, err = New(Config{Hosts: []string{host, "192.0.2.61"}, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Timezone: time.UTC, Syslog: filepath.Join(d, "syslog"), Version: "test", Commit: "abc", Now: b.now, Data: d, Notices: filepath.Join(d, "notices"), CA: filepath.Join(d, "ca.der"), Settings: filepath.Join(d, "settings")}, log)
	b.settings = filepath.Join(d, "settings")
	os.MkdirAll(b.settings, 0o750)
	b.data = d
	if err != nil {
		t.Fatal(err)
	}
	c, end := context.WithCancel(ctx)
	ac := actions.New(c, b.ej, op, b.bit, b.now, log, func(orders.State) {})
	t.Cleanup(func() { end(); ac.Wait() })
	b.s.Sessions, b.s.Book, b.s.Inventory, b.s.Series, b.s.LiveHub, b.s.Events, b.s.Actions, b.s.Collector, b.s.OUI = ses, b.bit, inv, his, b.v, b.center, ac, b.re, oui.New("")
	b.s.Backups = backups.New(filepath.Join(d, "backups"), op, b.bit, b.now, log,
		map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return []byte(cfg), nil }},
		map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return []byte(cfg), nil }})
	b.s.Sets = panels.New(op, b.bit)
	b.s.Scheduler = scheduled.New(op, b.bit, ac, time.UTC, b.now, func() bool { return true }, log)
	b.s.Scheduler.IsAdmin = ses.IsAdmin
	ac.OnClose = b.s.Scheduler.Closed
	if b.s.Software, err = versions.New(ctx, op, b.now, log); err != nil {
		t.Fatal(err)
	}
	b.s.Software.Match, b.s.Software.Name = b.s.Match, b.s.Online
	b.s.Blocks = blocks.New(c, op, b.bit, ac, b.now, log)
	agentsFolder := filepath.Join(d, "agents")
	b.agents = agentsFolder
	os.MkdirAll(agentsFolder, 0o700)
	if b.s.Agents, err = agents.New(c, op, b.bit, agentsFolder, b.now); err != nil {
		t.Fatal(err)
	}
	b.v.Agents = b.s.Agents.Orders
	inv.OnRemove = func(ctx context.Context, tx db.Querier, device string, a inventory.Actor) (func(), error) {
		return b.s.Agents.RemoveIn(ctx, tx, device, a.Who, a.Since)
	}
	t.Cleanup(func() { end(); b.s.Blocks.Wait() })
	b.s.Silences = audit.NewSilences(op, b.bit, b.now)
	if b.s.First, err = firstrun.Open(d, b.now, true); err != nil { // with an admin: the wizard no longer exists
		t.Fatal(err)
	}
	ac.Refresh()
	if b.h, err = b.s.Handler(); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{sessions.Admin, sessions.Viewer} {
		p := keyName
		if _, err := ses.Create(ctx, sessions.Data{User: u, Name: u, Role: u, Password: &p}, "test", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		_, g, err := ses.Login(ctx, u, keyName, "192.0.2.9", "test")
		if err != nil {
			t.Fatal(err)
		}
		b.cookie[u] = g
	}
	_, b.wall, err = ses.CreateKey(ctx, "Sala", "", "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, b.cookie[sessions.Wall], err = ses.WallLogin(ctx, b.wall, "192.0.2.10", "test"); err != nil {
		t.Fatal(err)
	}
	return b
}

type req struct {
	method, rpath, role string
	body                any
	cab                 map[string]string
}

func (b *bench) ask(p req) *httptest.ResponseRecorder {
	b.t.Helper()
	var r io.Reader
	if p.body != nil {
		if t, es := p.body.(string); es {
			r = strings.NewReader(t)
		} else {
			j, err := json.Marshal(p.body)
			if err != nil {
				b.t.Fatal(err)
			}
			r = bytes.NewReader(j)
		}
	}
	q := httptest.NewRequest(p.method, "http://"+host+p.rpath, r)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	if r != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if g := b.cookie[p.role]; g != "" {
		q.AddCookie(&http.Cookie{Name: cookie, Value: g})
	}
	for k, v := range p.cab {
		q.Header.Set(k, v)
		if k == "Host" {
			q.Host = v
		}
	}
	if !b.withLimit {
		b.s.bound = &bucket{byIP: map[string]*drops{}, now: b.now}
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, q)
	b.reviewTexts(w)
	b.reviewCode(q, w.Code)
	return w
}

func exact(t *testing.T, method string, parts []string) bool {
	return slices.ContainsFunc(all(t), func(o operations) bool { return o.rpath.Method == method && o.rpath.Path == strings.Join(parts, "/") })
}

// fromAll: every operation can answer these: shape, session, permission, rate and an error of its own (contract/README.md).
var fromAll = []int{400, 401, 403, 429, 500}

// reviewCode: what every operation answers is declared in the contract.
func (b *bench) reviewCode(q *http.Request, code int) {
	b.t.Helper()
	parts := strings.Split(strings.TrimPrefix(q.URL.EscapedPath(), prefix), "/")
	for _, o := range all(b.t) {
		l := strings.Split(o.rpath.Path, "/")
		equal := o.rpath.Method == q.Method && len(l) == len(parts)
		for i := 0; equal && i < len(l); i++ {
			equal = strings.HasPrefix(l[i], "{") || l[i] == parts[i]
		}
		if !equal || strings.Contains(o.rpath.Path, "{") && exact(b.t, q.Method, parts) {
			continue
		}
		if slices.Contains(fromAll, code) || o.rpath.Operation.Responses.Status(code) != nil {
			return
		}
		b.t.Errorf("%s %s answered %d and the contract doesn't say so", o.id, q.URL.Path, code)
		return
	}
}

func fromJSON(x map[string]any) (t texts.Texts) {
	j, _ := json.Marshal(x)
	_ = json.Unmarshal(j, &t)
	return
}

// reviewTexts: the texts of every response are in the catalog, match their types and say the same as their field; and every error carries its own.
func (b *bench) reviewTexts(w *httptest.ResponseRecorder) {
	b.t.Helper()
	var x any
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		return
	}
	var view func(x any)
	view = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				view(y)
			}
		case map[string]any:
			l, _ := x["texts"].(map[string]any)
			for k, v := range l {
				j, _ := json.Marshal(v)
				var t texts.Text
				if err := json.Unmarshal(j, &t); err != nil {
					b.t.Error(k, err)
				} else if err := catalog.Review(t); err != nil {
					b.t.Error(k, err)
				}
				field, _, _ := strings.Cut(k, ".")
				var err error
				switch es := x[field].(type) {
				case string:
					err = catalog.Same(fromJSON(l), map[string]string{field: es})
				case []any:
					if i, e := strconv.Atoi(k[len(field)+1:]); e != nil || i >= len(es) || !catalog.Says(es[i].(string), t) {
						err = fmt.Errorf("%v", es)
					}
				default:
					err = errors.New("without its field")
				}
				if err != nil {
					b.t.Errorf("texts.%s: %v", k, err)
				}
			}
			for k, y := range x {
				if k != "texts" {
					view(y)
				}
			}
		}
	}
	view(x)
	if m, _ := x.(map[string]any); w.Code >= 400 && m["texts"] == nil {
		b.t.Errorf("error without texts: %d %s", w.Code, w.Body)
	}
}

func (b *bench) good(p req, destination any) {
	b.t.Helper()
	w := b.ask(p)
	if w.Code/100 != 2 {
		b.t.Fatalf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
	}
	if destination != nil {
		if err := json.Unmarshal(w.Body.Bytes(), destination); err != nil {
			b.t.Fatal(err)
		}
	}
}

func code(w *httptest.ResponseRecorder) string {
	var e struct{ Code, RequestId string }
	json.Unmarshal(w.Body.Bytes(), &e)
	if e.RequestId == "" {
		return "no format"
	}
	return e.Code
}

// fill leaves data of everything so every read has something to answer. It returns useful ids.
func (b *bench) fill() map[string]string {
	b.t.Helper()
	if err := b.s.Inventory.Import(ctx, inventory.Actor{Who: "p", Since: "127.0.0.1"}, inventory.Import{
		Network: inventory.Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: inventory.Diagram{ID: "main", Title: "x", Nodes: []inventory.Node{}, Groups: []inventory.Group{}},
		Floors: []inventory.Floor{{ID: "pb", Title: "Planta <baja>", HeightCm: 260, Walls: [][]float64{{0, 0, 800, 0, 800, 1000}}, Rooms: []inventory.Room{{Name: "Sala & más", Width: 10, Depth: 10, Color: "#dbeafe", Points: [][]float64{{0, 0}, {10, 0}, {10, 10}, {5, 12}, {0, 10}}}, {Name: "Patio", Color: "\"><script>", Width: 300, Depth: 300, Note: "sin <techo>"}}, Drawing: inventory.Drawing{Stairs: [][]float64{{0, 0}, {5, 0}, {5, 5}}, NameStairs: "a", Entrance: [][]float64{{1, 2}, {3, 2}}}}}}); err != nil {
		b.t.Fatal(err)
	}
	r := map[string]string{}
	enroll := func(name, typ string, n int, extra map[string]any) {
		c := map[string]any{"name": name, "type": typ, "macs": []string{mac(n)}, "location": map[string]any{"floor": "pb", "x": 10 * n, "y": 20, "angle": nil, "label": nil}}
		for k, v := range extra {
			c[k] = v
		}
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: c}, &e)
		r[name] = e.Id
	}
	role := func(ap any, presence bool, rule any) map[string]any {
		return map[string]any{"networkRole": map[string]any{"syslogSender": false, "presence": presence, "fixedPoint": !presence, "ap": ap, "rule": rule}}
	}
	enroll("Switch", "switch", 2, role(nil, false, "switch"))
	enroll("AP Norte", "ap", 4, role("Norte", false, nil))
	enroll("Teléfono", "phone", 1, role(nil, true, nil))
	enroll("PC", "computer", 5, role(nil, false, "computer"))
	enroll("HP", "printer", 6, role(nil, false, "printer"))
	enroll("3D", "printer3d", 7, nil)
	enroll("Router", "router", 8, nil)
	enroll("DVR", "dvr", 9, map[string]any{"streams": []any{map[string]any{"type": "dahua", "channel": 1, "secret": "missing"}, map[string]any{"type": "dahua", "channel": 2, "secret": "missing"}}})
	n := func(v int64) *int64 { return &v }
	f := func(v float64) *float64 { return &v }
	k, si := func(v int) *int { return &v }, true
	batch := func(source string, d any, ago time.Duration) {
		j, _ := json.Marshal(d)
		if _, err := b.v.Receive(ctx, reading.Batch{Source: source, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
			b.t.Fatal(source, err)
		}
	}
	for _, ago := range []time.Duration{2 * time.Minute, time.Minute, 0} {
		batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), IP: "192.0.2.100", AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30, Mbps: 300},
			{MAC: mac(40), AP: "Norte", SSID: "network", Band: "2.4 GHz", Channel: 6, RSSI: -70}}, APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Model: "EJ", Radios: []reading.Radio{{Band: "5 GHz", Channel: k(36), On: true, ChannelUse: k(10), Stations: k(1)}, {Band: "2.4 GHz"}}}}}, ago)
		p := reading.Port{Port: "Gi0/9", N: 9, Description: "DVR", State: "up", Mbps: 100, Duplex: "full", VLAN: k(1), InBps: n(1000), OutBps: n(2000), Errors: n(0), Discards: n(0), Seconds: 60,
			PoE: &reading.PoE{State: "delivering", Class: new(4), Watts: new(9.5)}, MACs: []reading.MACPort{{MAC: mac(9), IP: "192.0.2.10"}}, ChangeAgoS: n(5)}
		q := p
		q.Port, q.N, q.Neighbor, q.MACs = "Gi0/5", 5, &reading.PortNeighbor{Name: "NORTE"}, []reading.MACPort{}
		z := p
		z.Port, z.N, z.MACs = "Gi0/13", 13, []reading.MACPort{{MAC: mac(8)}, {MAC: mac(5), IP: "192.0.2.69"}}
		batch(reading.Switch, reading.SwitchData{Temperature: f(50), CPU: f(20), PoEUsedW: f(38), PoEBudgetW: f(240), OnS: n(1000), STPChanges: n(1), VLANs: []int{1}, Ports: []reading.Port{z, q, p}, ARP: map[string]string{mac(9): "192.0.2.10"}}, ago)
		batch(reading.Internet, reading.InternetData{Online: true, Modem: true, LatencyMs: f(12), LossPct: f(0)}, ago)
	}
	batch(reading.Neighbors, []reading.Neighbor{{MAC: mac(50), SSID: "ajena", RSSI: -60, AP: "Norte", Band: "2.4 GHz", Channel: 6}}, 0)
	batch(reading.Speed, reading.SpeedData{DownloadMbps: 95, UploadMbps: 90}, 0)
	batch(reading.Usage, reading.UsageData{DownloadBps: 1e6, UploadBps: 2e5}, 0)
	batch(reading.PC, reading.PCData{MAC: mac(5), CPU: f(2), RAM: f(20), Disk: f(5), OnH: f(5), SSH: &si, Read: b.now().UTC()}, 0)
	batch(reading.Printer, reading.PrinterData{Versions: []reading.Version{{IP: "192.0.2.6", Version: "1", Source: "ipp", Read: b.now()}}, IP: "192.0.2.76", State: "ready", Inks: []reading.Ink{{Color: "negro", Percentage: k(80)}, {Color: "cian"}}}, 0)
	batch(reading.Bambu, reading.BambuData{Online: true, State: "printing", Progress: f(42), Cover: true, Light: &si, AMS: []reading.Tray{{Tray: 1, Material: "PLA", Color: "#ff0000", Active: true}}, Errors: []string{}, Nozzle: &reading.Temperature{Current: 1, Target: 2}}, 0)
	batch(reading.Host, reading.HostData{Versions: []reading.Version{{Version: "6.6", Source: "system", Read: b.now()}}, Temperature: new(50.0), DiskPct: 10, RAMPct: 20, Load: .5, OnH: 3}, 0)
	batch(reading.Cameras, []reading.CameraData{{Stream: r["DVR"] + "-1", OK: true, Codec: "h264"}, {Stream: r["DVR"] + "-2"}}, 0)
	batch(reading.Probes, []reading.Probe{{Device: r["Switch"], OK: true, LatencyMs: f(1)}, {Device: r["HP"], OK: true}, {Device: r["Router"], OK: true}}, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		b.t.Fatal(err)
	}
	var e struct{ Backup struct{ Id string } }
	b.good(req{method: "POST", rpath: "/api/v1/backups/switch", role: "admin"}, &e)
	r["backup"] = e.Backup.Id
	var a struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/actions", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9"}, cab: map[string]string{"X-Pin": pin}}, &a)
	r["action"] = a.Id
	b.s.Actions.Wait()
	if c, x := b.background("pb", pngWithMetadata(b.t)); c != 200 { // 0.2: so pb's background has something to answer
		b.t.Fatal(c, x)
	}
	return r
}

// pathOf puts real ids in a contract path.
func pathOf(o operations, ids map[string]string) string {
	p := map[string]string{"device": ids["DVR"], "floor": "pb", "diagram": "main", "port": "Gi0%2F9", "key": "sw.cpu", "backup": ids["backup"], "action": ids["action"], "camera": ids["DVR"] + "-1",
		"link": "x", "user": "x", "session": "x", "revision": "x", "month": "2026-11", "change": ids["action"]}
	if strings.HasPrefix(o.rpath.Path, "/backups") {
		p["device"] = "switch"
	}
	if o.id == "record" || o.id == "presenceTimeline" {
		p["device"] = ids["Teléfono"]
	}
	r := o.rpath.Path
	for k, v := range p {
		if v == "" {
			v = "x"
		}
		r = strings.ReplaceAll(r, "{"+k+"}", v)
	}
	r = strings.ReplaceAll(r, "{mac}", mac(40))
	q := url.Values{}
	for _, x := range o.rpath.Operation.Parameters {
		if x.Value.In == "query" && x.Value.Required {
			q.Set(x.Value.Name, map[string]string{"q": "02:00", "old": ids["DVR"], "mac": mac(40), "when": time.Now().UTC().Format(time.RFC3339), "a": ids["backup"], "b": ids["backup"], "confirm": "yes", "backup": ids["backup"]}[x.Value.Name])
		}
	}
	if o.id == "comparePorts" {
		q.Set("a", "Gi0/1")
		q.Set("b", "Gi0/2")
	}
	if len(q) > 0 {
		r += "?" + q.Encode()
	}
	return prefix + r
}

var read = sync.OnceValues(readOperations)

func all(t *testing.T) []operations {
	ops, err := read()
	if err != nil {
		t.Fatal(err)
	}
	var r []operations
	for _, o := range ops {
		r = append(r, o)
	}
	sort.Slice(r, func(i, j int) bool { return r[i].id < r[j].id })
	return r
}

// Every operation × every role, taken from the contract: nobody gets through by omission.
func TestMatrixOfRoles(t *testing.T) {
	b := newBench(t)
	ops := all(t)
	if len(ops) < 90 {
		t.Fatal(len(ops))
	}
	ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
	n := 0
	for _, o := range ops {
		for _, role := range []string{"", sessions.Viewer, sessions.Wall, sessions.Admin} {
			if o.id == "liveEvents" && slices.Contains(o.roles, role) {
				continue // open forever: it has its own test
			}
			if o.id == "logout" && role != "" {
				continue // it would close the matrix's session: it has its own test
			}
			w := b.ask(req{method: o.rpath.Method, rpath: pathOf(o, ids), role: role})
			n++
			allowed := slices.Contains(o.roles, public) || slices.Contains(o.roles, role)
			c := code(w)
			switch {
			case allowed && (c == "no_session" || c == "no_permission"):
				t.Errorf("%s as %q: %d %s", o.id, role, w.Code, c)
			case allowed && o.pin && (w.Code != 401 || c != "pin"):
				t.Errorf("%s without PIN: %d %s", o.id, w.Code, c)
			case !allowed && role == "" && (w.Code != 401 || c != "no_session"):
				t.Errorf("%s without session: %d %s", o.id, w.Code, c)
			case !allowed && role != "" && (w.Code != 403 || c != "no_permission"):
				t.Errorf("%s as %s: %d %s", o.id, role, w.Code, c)
			}
			if w.Code >= 500 && w.Code != 503 {
				t.Errorf("%s as %q: %d %s", o.id, role, w.Code, w.Body)
			}
		}
	}
	if n < 350 || b.ej.pins != 0 {
		t.Fatal(n, b.ej.pins)
	}
}

// No API read waits for a device: with the switch mute, all of them answer.
func TestNoneReadingWaitToADevice(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	b.ej.mu.Lock()
	b.ej.mute = true
	b.ej.mu.Unlock()
	go b.s.Actions.Refresh() // and someone is already asking
	n := 0
	for _, o := range all(t) {
		b.mu.Lock()
		b.skew += 3 * time.Minute // nothing remembered is useful anymore
		b.mu.Unlock()
		// the stream stays open; the printer's cover is fetched when asked for
		if o.rpath.Method != "GET" || o.id == "liveEvents" || o.id == "bambuCover" {
			continue
		}
		n++
		ini := time.Now()
		w := b.ask(req{method: "GET", rpath: pathOf(o, ids), role: "admin", cab: map[string]string{"X-Pin": pin}})
		if d := time.Since(ini); d > 2*time.Second {
			t.Errorf("%s took %v (%d)", o.id, d.Round(time.Millisecond), w.Code)
		}
	}
	if n < 40 {
		t.Fatal(n)
	}
	var p struct {
		Port struct{ Protected *struct{ Blocks []string } }
	}
	b.good(req{method: "GET", rpath: prefix + "/network/switch/ports/Gi0%2F13", role: "viewer"}, &p)
	if p.Port.Protected == nil {
		t.Error("a protected port doesn't stop looking protected because the switch doesn't answer")
	}
}

// The viewer and the wall can't change anything, even with a perfect body and the PIN.
func TestViewerNotChangesNothing(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	before := b.snapshot()
	for _, o := range all(t) {
		if o.rpath.Method == "GET" || slices.Contains(o.roles, public) || slices.Contains(o.roles, sessions.Viewer) {
			continue
		}
		for _, role := range []string{sessions.Viewer, sessions.Wall} {
			w := b.ask(req{method: o.rpath.Method, rpath: pathOf(o, ids), role: role, body: map[string]any{"name": "x", "type": "tv", "action": "save"}, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 403 {
				t.Errorf("%s as %s: %d", o.id, role, w.Code)
			}
		}
	}
	if d := b.snapshot(); d != before {
		t.Fatal("something changed")
	}
}

func (b *bench) snapshot() string {
	j, _ := json.Marshal(b.s.Inventory.Snapshot())
	p, _ := b.bit.Page(ctx, 0, 1)
	k, _ := json.Marshal(p)
	return string(j) + string(k)
}

// as checks that the response has the exact shape of the contract.
func (b *bench) as(o operations, rpath string, w *httptest.ResponseRecorder) {
	b.t.Helper()
	q := httptest.NewRequest("GET", "http://"+host+rpath, nil)
	if err := openapi3filter.ValidateResponse(ctx, &openapi3filter.ResponseValidationInput{RequestValidationInput: &openapi3filter.RequestValidationInput{Request: q, Route: o.rpath}, Status: 200, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true, ExcludeResponseBody: !strings.Contains(w.Header().Get("Content-Type"), "json") || strings.Contains(w.Header().Get("Content-Type"), "ndjson")}}); err != nil {
		b.t.Errorf("%s: %.600v", o.id, err)
	}
}

// Every read answers 200 with the exact shape of the contract.
func TestResponsesPassContract(t *testing.T) {
	b := newBench(t)
	for _, empty := range []bool{true, false} {
		ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
		if !empty {
			ids = b.fill()
		}
		n := 0
		for _, o := range all(t) {
			if o.rpath.Method != "GET" || o.id == "liveEvents" {
				continue
			}
			role := "admin"
			if !slices.Contains(o.roles, role) { // the wall's
				role = o.roles[0]
			}
			w := b.ask(req{method: "GET", rpath: pathOf(o, ids), role: role, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 200 {
				if !empty && o.id != "planState" && o.id != "dryRun" && o.id != "report" && o.id != "scheduledChangeRuns" && o.id != "simulateScheduledChange" && o.id != "wifiBlockChange" && o.id != "agent" { // they need a plan and a port of the configuration: plans_test.go
					t.Errorf("%s: %d %s", o.id, w.Code, w.Body)
				}
				if empty && w.Code != 404 && w.Code != 400 && w.Code != 503 && w.Code != 409 {
					t.Errorf("%s empty: %d %s", o.id, w.Code, w.Body)
				}
				continue
			}
			n++
			b.as(o, pathOf(o, ids), w)
			if o.id != "about" && strings.Contains(w.Body.String(), pin) {
				t.Errorf("%s: the PIN came out", o.id)
			}
		}
		if n < 30 {
			t.Fatal(n)
		}
	}
}

func TestLoginAndLogout(t *testing.T) {
	b := newBench(t)
	w := b.ask(req{method: "POST", rpath: prefix + "/session", body: map[string]string{"user": "admin", "password": keyName}})
	g := w.Result().Cookies()
	if w.Code != 200 || len(g) != 1 || g[0].Name != "__Host-tonatiuh" || !g[0].Secure || !g[0].HttpOnly || g[0].SameSite != http.SameSiteStrictMode || g[0].Path != "/" || g[0].Domain != "" {
		t.Fatal(w.Code, g)
	}
	if strings.Contains(w.Body.String(), g[0].Value) {
		t.Fatal("the secret came out in the body")
	}
	b.cookie["yo"] = g[0].Value
	b.good(req{method: "GET", rpath: prefix + "/session", role: "yo"}, nil)
	w = b.ask(req{method: "DELETE", rpath: prefix + "/session", role: "yo"})
	if c := w.Result().Cookies(); w.Code != 204 || c[0].MaxAge >= 0 {
		t.Fatal(w.Code, c)
	}
	if w = b.ask(req{method: "GET", rpath: prefix + "/session", role: "yo"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for i := range 6 {
		w = b.ask(req{method: "POST", rpath: prefix + "/session", body: map[string]string{"user": "admin", "password": "bad"}})
		if w.Code != map[bool]int{true: 401, false: 429}[i < 5] {
			t.Fatal(i, w.Code)
		}
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("without Retry-After")
	}
	w = b.ask(req{method: "POST", rpath: prefix + "/session/wall", body: map[string]string{"key": b.wall}})
	if c := w.Result().Cookies(); len(c) != 1 || time.Duration(c[0].MaxAge)*time.Second <= sessions.MaxLife {
		t.Fatal("the wall cookie expires after 30 days", c)
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"wall"`) {
		t.Fatal(w.Code, w.Body)
	}
	var p struct{ Theme string }
	b.good(req{method: "PUT", rpath: prefix + "/session/preferences", role: "viewer", body: map[string]any{"theme": "ivory", "level": "base", "reduceMotion": true}}, &p)
	if p.Theme != "ivory" {
		t.Fatal(p)
	}
}

func TestOriginHostAndType(t *testing.T) {
	b := newBench(t)
	n := map[string]string{"user": "admin", "password": keyName}
	for i, c := range []struct {
		cab map[string]string
		w   int
	}{{cab: map[string]string{"Host": "malo.example"}, w: 403}, {cab: map[string]string{"Origin": "https://malo.example"}, w: 403}, {cab: map[string]string{"Sec-Fetch-Site": "cross-site"}, w: 403}, {cab: map[string]string{"Sec-Fetch-Site": "same-site"}, w: 403},
		{cab: map[string]string{"Content-Type": "text/plain"}, w: 400}, {cab: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, w: 400}, {cab: map[string]string{"Origin": "null"}, w: 403},
		{cab: map[string]string{"Origin": "https://" + host, "Sec-Fetch-Site": "same-origin"}, w: 200}, {cab: map[string]string{"Host": host + ":8443", "Origin": "https://" + host + ":8443"}, w: 200}, {cab: map[string]string{"Host": "192.0.2.61"}, w: 200}} {
		if w := b.ask(req{method: "POST", rpath: prefix + "/session", body: n, cab: c.cab}); w.Code != c.w {
			t.Errorf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	w := b.ask(req{method: "GET", rpath: prefix + "/live"})
	for k, v := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"} {
		if w.Header().Get(k) != v {
			t.Error(k)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || w.Header().Get("X-Request-Id") == "" {
		t.Error(w.Header())
	}
	for _, r := range []string{"/", "/api/v1/no-existe", "/api/v2/devices", "/api/v1/../../etc/passwd"} {
		if w := b.ask(req{method: "GET", rpath: r, role: "admin"}); w.Code == 200 || w.Code >= 500 {
			t.Error(r, w.Code)
		}
	}
}

func TestIpOfWhoAsks(t *testing.T) {
	b := newBench(t)
	for _, c := range [][3]string{{"127.0.0.1:1", "192.0.2.7", "192.0.2.7"}, {"127.0.0.1:1", "203.0.113.9, 192.0.2.7", "192.0.2.7"}, {"127.0.0.1:1", "", "127.0.0.1"}, {"198.51.100.3:1", "192.0.2.7", "198.51.100.3"},
		{"127.0.0.1:1", "basura", "127.0.0.1"}, {"127.0.0.1:1", "::ffff:192.0.2.8", "192.0.2.8"}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c[0]
		if c[1] != "" {
			r.Header.Set("X-Forwarded-For", c[1])
		}
		if ip := b.s.ipOf(r); ip != c[2] {
			t.Error(c, ip)
		}
	}
}

func TestValidAgainstContract(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	for _, p := range []req{
		{method: "POST", rpath: prefix + "/devices", body: "{mal"},
		{method: "POST", rpath: prefix + "/devices", body: map[string]any{"type": "tv"}},
		{method: "POST", rpath: prefix + "/devices", body: map[string]any{"name": "x", "type": "tv", "deMas": 1}},
		{method: "POST", rpath: prefix + "/devices", body: map[string]any{"name": 5, "type": "tv"}},
		{method: "POST", rpath: prefix + "/devices", body: map[string]any{"name": "x", "type": "tv", "macs": []string{"AA:BB"}}},
		{method: "POST", rpath: prefix + "/devices", body: map[string]any{"name": strings.Repeat("x", 100_000), "type": "tv"}},
		{method: "POST", rpath: prefix + "/devices"},
		{method: "GET", rpath: prefix + "/devices?limit=0"}, {method: "GET", rpath: prefix + "/devices?limit=9999"}, {method: "GET", rpath: prefix + "/devices?limit=x"}, {method: "GET", rpath: prefix + "/devices?cursor=x"},
		{method: "GET", rpath: prefix + "/operations/snapshot"}, {method: "GET", rpath: prefix + "/operations/snapshot?when=ayer"}, {method: "GET", rpath: prefix + "/operations/snapshot?when=2020-01-01T00:00:00Z"},
		{method: "GET", rpath: prefix + "/operations/incidents?days=31"}, {method: "GET", rpath: prefix + "/operations/syslog?severity=9"}, {method: "GET", rpath: prefix + "/operations/syslog?cursor=zz"},
		{method: "POST", rpath: prefix + "/actions", body: map[string]any{"action": "formatear"}, cab: map[string]string{"X-Pin": pin}},
		{method: "POST", rpath: prefix + "/actions", body: map[string]any{"action": "save"}, cab: map[string]string{"X-Pin": "1"}},
		{method: "PUT", rpath: prefix + "/session/preferences", body: map[string]any{"theme": "rosa", "level": "base", "reduceMotion": true}},
		{method: "PUT", rpath: prefix + "/backups/modem", body: map[string]any{"base64": "***"}},
		{method: "POST", rpath: prefix + "/devices/pending", body: map[string]any{"macs": []string{}}},
		{method: "GET", rpath: prefix + "/devices", body: map[string]any{"x": 1}},
	} {
		p.role = "admin"
		w := b.ask(p)
		if w.Code != 400 || code(w) == "no format" {
			t.Errorf("%s %s %.60v: %d %s", p.method, p.rpath, p.body, w.Code, w.Body)
		}
	}
	w := b.ask(req{method: "POST", rpath: prefix + "/settings/users", role: "admin", cab: map[string]string{"X-Pin": pin}, body: map[string]any{"user": "ana", "name": "Ana", "role": "viewer", "password": "Secreta-1"}})
	if w.Code != 400 || strings.Contains(w.Body.String(), "Secreta-1") {
		t.Error("the error repeated the password", w.Body)
	}
	_ = ids
}

func TestPinInThatTouches(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	r := prefix + "/backups/switch/" + ids["backup"]
	if w := b.ask(req{method: "GET", rpath: r + "/file", role: "admin", cab: map[string]string{"X-Pin": "999999"}}); w.Code != 401 || code(w) != "pin" {
		t.Fatal(w.Code, w.Body)
	}
	w := b.ask(req{method: "GET", rpath: r + "/file", role: "admin", cab: map[string]string{"X-Pin": pin}})
	if w.Code != 200 || w.Body.String() != cfg || !strings.Contains(w.Header().Get("Content-Disposition"), "switch-") {
		t.Fatal(w.Code, w.Header())
	}
	b.ej.mu.Lock()
	b.ej.down = true
	b.ej.mu.Unlock()
	for _, p := range []req{{method: "DELETE", rpath: r}, {method: "POST", rpath: prefix + "/settings/walls", body: map[string]any{"name": "x"}}} {
		p.role, p.cab = "admin", map[string]string{"X-Pin": pin}
		if w := b.ask(p); w.Code != 503 {
			t.Error("without the executor no PIN is valid", p.rpath, w.Code)
		}
	}
	if w := b.ask(req{method: "GET", rpath: r, role: "viewer"}); w.Code != 200 || strings.Contains(w.Body.String(), "abc") {
		t.Error("the viewer sees, without secrets", w.Body)
	}
	b.ej.mu.Lock()
	b.ej.down = false
	b.ej.mu.Unlock()
	b.good(req{method: "DELETE", rpath: r, role: "admin", cab: map[string]string{"X-Pin": pin}}, nil)
	var trace strings.Builder
	if err := b.bit.Export(ctx, &trace); err != nil || strings.Contains(trace.String(), pin) || strings.Contains(trace.String(), "999999") || !strings.Contains(trace.String(), "Wrong PIN") {
		t.Fatal(err)
	}
	if v, err := b.bit.Verify(ctx); err != nil || !v.Intact {
		t.Fatal(v, err)
	}
}

func TestActions(t *testing.T) {
	b := newBench(t)
	b.fill()
	a := func(c map[string]any, p string) *httptest.ResponseRecorder {
		return b.ask(req{method: "POST", rpath: prefix + "/actions", role: "admin", body: c, cab: map[string]string{"X-Pin": p}})
	}
	if w := a(map[string]any{"action": "off", "port": "Gi0/11"}, pin); w.Code != 428 || code(w) != "confirm_missing" {
		t.Fatal(w.Code, w.Body)
	}
	if w := a(map[string]any{"action": "off", "port": "Gi0/11", "confirmed": true}, "000000"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := a(map[string]any{"action": "off", "port": "Gi0/11", "confirmed": true}, pin)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var e struct{ Id, Phase string }
	json.Unmarshal(w.Body.Bytes(), &e)
	for range 40 {
		b.good(req{method: "GET", rpath: prefix + "/actions/" + e.Id, role: "viewer"}, &e)
		if e.Phase == "done" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var sw struct{ Unsaved bool }
	b.good(req{method: "GET", rpath: prefix + "/network/switch", role: "viewer"}, &sw)
	if e.Phase != "done" || !sw.Unsaved {
		t.Fatal(e, sw)
	}
}

func TestInventoryByApi(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var e struct {
		Id, Name, Stage string
		Revision        int
		Interfaces      []struct{ Ip *string }
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/" + ids["DVR"], role: "wall"}, &e)
	if e.Interfaces[0].Ip == nil || *e.Interfaces[0].Ip != "192.0.2.10" {
		t.Fatal(e)
	}
	b.good(req{method: "PATCH", rpath: prefix + "/devices/" + ids["DVR"], role: "admin", body: map[string]any{"revision": e.Revision, "changes": map[string]any{"name": "DVR 2", "type": "dvr"}}}, &e)
	if e.Name != "DVR 2" {
		t.Fatal(e)
	}
	w := b.ask(req{method: "PATCH", rpath: prefix + "/devices/" + ids["DVR"], role: "admin", body: map[string]any{"revision": 1, "changes": map[string]any{"name": "X", "type": "dvr"}}})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "DVR 2") {
		t.Fatal(w.Code, w.Body)
	}
	var rv struct {
		Data []struct {
			Id     string
			Before map[string]any
		}
		Next *string
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/" + ids["DVR"] + "/revisions?limit=1", role: "viewer"}, &rv)
	if len(rv.Data) != 1 || rv.Next == nil || rv.Data[0].Before["name"] != "DVR" {
		t.Fatalf("%+v", rv)
	}
	b.good(req{method: "POST", rpath: prefix + "/revisions/" + rv.Data[0].Id + "/undo", role: "admin"}, nil)
	b.good(req{method: "GET", rpath: prefix + "/devices/" + ids["DVR"], role: "viewer"}, &e)
	if e.Name != "DVR" {
		t.Fatal(e)
	}
	b.good(req{method: "PUT", rpath: prefix + "/devices/" + ids["DVR"] + "/secret", role: "admin", body: map[string]any{"user": "u", "password": "muy-secreta"}}, nil)
	if len(b.re.requested) != 1 || b.re.requested[0] != "PUT /cameras/"+ids["DVR"]+"/secret" {
		t.Fatal(b.re.requested)
	}
	var trace strings.Builder
	b.bit.Export(ctx, &trace)
	if strings.Contains(trace.String(), "muy-secreta") {
		t.Fatal("the password was left in the audit log")
	}
	var pa []struct{ Mac string }
	b.good(req{method: "GET", rpath: prefix + "/devices/pending", role: "viewer"}, &pa)
	if len(pa) != 1 || pa[0].Mac != mac(40) {
		t.Fatal(pa)
	}
	var plan struct{ Steps, Inherits []string }
	b.good(req{method: "GET", rpath: prefix + "/devices/replacement?old=" + ids["DVR"] + "&mac=" + mac(40), role: "viewer"}, &plan)
	if len(plan.Steps) < 3 {
		t.Fatal(plan)
	}
	b.good(req{method: "POST", rpath: prefix + "/devices/replacement", role: "admin", body: map[string]any{"old": ids["DVR"], "mac": mac(40)}}, &e)
	if e.Name != "DVR" || e.Id == ids["DVR"] {
		t.Fatal(e)
	}
	b.good(req{method: "POST", rpath: prefix + "/devices/" + e.Id + "/retirement", role: "admin"}, &e)
	b.good(req{method: "DELETE", rpath: prefix + "/devices/" + e.Id + "/retirement", role: "admin"}, &e)
	if e.Stage != "in_use" {
		t.Fatal(e)
	}
	b.good(req{method: "DELETE", rpath: prefix + "/devices/" + e.Id + "?confirm=DVR", role: "admin"}, nil)
	var all struct {
		Data []struct{ Name string }
		Next *string
	}
	seen := 0
	for rpath := prefix + "/devices?limit=3"; ; rpath = prefix + "/devices?limit=3&cursor=" + *all.Next {
		all.Next = nil
		b.good(req{method: "GET", rpath: rpath, role: "viewer"}, &all)
		seen += len(all.Data)
		if all.Next == nil {
			break
		}
	}
	if seen != 7 {
		t.Fatal(seen)
	}
}

func TestDiagramDiscoversLinks(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var d struct {
		Revision int
		Nodes    []map[string]any
		Groups   []map[string]any
		Links    []struct {
			Id, Type, Origin string
			A, B             struct {
				Device string
				Port   *string
			}
			Mbps *int
		}
	}
	read := func() { b.good(req{method: "GET", rpath: prefix + "/network/diagrams/main", role: "viewer"}, &d) }
	read()
	one := func(a, z string) bool {
		for _, e := range d.Links {
			if e.A.Device == a && e.B.Device == z && e.Origin == "discovered" {
				return true
			}
		}
		return false
	}
	if !one(ids["DVR"], ids["Switch"]) || !one(ids["AP Norte"], ids["Switch"]) || !one(ids["Teléfono"], ids["AP Norte"]) || !one(ids["Router"], ids["Switch"]) || !one(ids["PC"], ids["Router"]) || len(d.Links) != 5 {
		t.Fatalf("%+v", d.Links)
	}
	id := d.Links[0].Id
	read()
	if d.Links[0].Id != id {
		t.Fatal("the id of a discovered link doesn't change")
	}
	b.good(req{method: "POST", rpath: prefix + "/network/links", role: "admin", body: map[string]any{"a": map[string]any{"device": ids["DVR"], "port": nil}, "b": map[string]any{"device": ids["Switch"], "port": "Gi0/9"}, "type": "cable"}}, nil)
	read()
	if len(d.Links) != 5 || one(ids["DVR"], ids["Switch"]) {
		t.Fatalf("made by hand wins: %+v", d.Links)
	}
	var r struct{ Traffic []struct{ Link string } }
	b.good(req{method: "GET", rpath: prefix + "/home", role: "wall"}, &r)
	if len(r.Traffic) != 3 {
		t.Fatal(r)
	}
	b.good(req{method: "PUT", rpath: prefix + "/network/diagrams/main", role: "admin", body: map[string]any{"revision": d.Revision, "nodes": d.Nodes[:2], "groups": []any{}}}, nil)
	if w := b.ask(req{method: "PUT", rpath: prefix + "/network/diagrams/main", role: "admin", body: map[string]any{"revision": d.Revision, "nodes": d.Nodes, "groups": []any{}}}); w.Code != 409 || !strings.Contains(w.Body.String(), `"current"`) {
		t.Fatal(w.Code, w.Body)
	}
}

// A device nobody enrolled also has a history; one never seen does not.
func TestRecordOfAMac(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct {
		Mac           string
		Days, Minutes int
		ByAp          map[string]int
		Ssids, Ports  []string
		PerHour       []int
	}
	b.good(req{method: "GET", rpath: prefix + "/network/record/" + mac(40) + "?days=3", role: "viewer"}, &e)
	if e.Mac != mac(40) || e.Days != 3 || e.Minutes < 2 || e.ByAp["Norte"] < 2 || !slices.Equal(e.Ssids, []string{"network"}) || len(e.PerHour) != 24 {
		t.Fatalf("%+v", e)
	}
	b.good(req{method: "GET", rpath: prefix + "/network/record/" + mac(9), role: "wall"}, &e) // enrolled and wired
	if !slices.Equal(e.Ports, []string{"Gi0/9"}) {
		t.Fatalf("%+v", e)
	}
	for rpath, c := range map[string]int{mac(99): 404, "00:00:5E:00:53:28": 400, "x": 400} {
		if w := b.ask(req{method: "GET", rpath: prefix + "/network/record/" + rpath, role: "viewer"}); w.Code != c {
			t.Error(rpath, w.Code, w.Body)
		}
	}
}

// Findings and events bring something to show them with: the device's name or the port's description.
func TestNameInFindingsAndEvents(t *testing.T) {
	b := newBench(t)
	b.fill()
	type con struct {
		Rule, Object, Type string
		Name               *string
	}
	de := func(l []con, object string) *string {
		for _, x := range l {
			if x.Object == object {
				return x.Name
			}
		}
		t.Fatal("not there ", object, l)
		return nil
	}
	var h []con
	b.good(req{method: "GET", rpath: prefix + "/operations/health", role: "viewer"}, &h)
	if n := de(h, "Gi0/9"); n == nil || *n != "DVR" {
		t.Error("port: ", h)
	}
	if n := de(h, "AP Norte · 2.4 GHz"); n == nil || *n != "AP Norte" {
		t.Error("device: ", h)
	}
	var ev struct{ Data []con }
	b.good(req{method: "GET", rpath: prefix + "/network/events", role: "viewer"}, &ev)
	if n := de(ev.Data, mac(1)); n == nil || *n != "Teléfono" {
		t.Error("event of a device: ", ev)
	}
	if n := de(ev.Data, mac(40)); n != nil {
		t.Error("not enrolled, no name: ", *n)
	}
	if x := b.s.NetworkEvent(series.Event{TS: 1, Type: "port", Object: "Gi0/9"}); x.Name == nil || *x.Name != "DVR" {
		t.Error("event of a port")
	}
}

func TestFloorPlanEscapesText(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	w := b.ask(req{method: "GET", rpath: prefix + "/home/floorPlans/pb?language=es", role: "wall"}) // the Spanish labels; the default is en since 0.3
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Planta &lt;baja&gt;") || !strings.Contains(w.Body.String(), "Sala &amp; más") || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatal(w.Body)
	}
	for _, x := range []string{`points="0,0 10,0 10,10 5,12 0,10" fill="#dbeafe"`, "sin &lt;techo&gt;", "≈ 9.0 m²", "Escalera a", "in", "url(#rayas)", "Teléfono"} {
		if !strings.Contains(w.Body.String(), x) {
			t.Error("missing", x)
		}
	}
	if strings.Contains(w.Body.String(), "<script") {
		t.Error("a color is not a color")
	}
	var p []struct {
		Rooms []struct{ Points [][]float64 }
	}
	b.good(req{method: "GET", rpath: prefix + "/home/floors", role: "wall"}, &p)
	if len(p[0].Rooms[0].Points) != 5 || p[0].Rooms[1].Points != nil {
		t.Error(p)
	}
	_ = ids
}

func TestMetricsDiscardsAndSignal(t *testing.T) {
	l := []series.PortSample{}
	for i := range int64(70) { // 1 discard per minute, and a gap at the end
		l = append(l, series.PortSample{TS: 3600 + 60*i, Seconds: 60, Discards: 1})
	}
	r := discards(api.Series{}, l, 3600, 3600+60*71)
	if len(r.Points) != 70 || *r.Points[69].V != 60 || *r.Points[0].V != 60 {
		t.Fatalf("per hour, with today's 15-min window: %v %v", *r.Points[0].V, *r.Points[69].V)
	}
	l = append(l, series.PortSample{TS: 3600 + 60*70, Seconds: 60, Discards: 301})
	if r = discards(api.Series{}, l, 3600, 3600+60*71); *r.Points[70].V != (14+301)*4 {
		t.Fatal(*r.Points[70].V)
	}
	if r = discards(api.Series{PerHour: true}, l, 3600, 3600+60*71); len(r.Points) != 2 || *r.Points[0].V != 60 || *r.Points[0].Max != 60 || *r.Points[1].Max != (14+301)*4 {
		t.Fatalf("%+v", r)
	}
	if r = discards(api.Series{}, l, 3600+60*60, 3600+60*71); len(r.Points) != 11 {
		t.Fatal("what came before only serves for the window", len(r.Points))
	}
	b := newBench(t)
	b.fill()
	var s struct {
		Unit   string
		Points []struct{ V *float64 }
	}
	for _, h := range []string{"24", "48"} {
		b.good(req{method: "GET", rpath: prefix + "/operations/metrics/wifi." + mac(1) + ".rssi?hours=" + h, role: "viewer"}, &s)
		if s.Unit != "dBm" || len(s.Points) == 0 || *s.Points[0].V != -50 {
			t.Fatal(h, s)
		}
		b.good(req{method: "GET", rpath: prefix + "/operations/metrics/sw.Gi0%2F9.discards?hours=" + h, role: "viewer"}, &s)
		if s.Unit != "packets/h" || len(s.Points) == 0 || *s.Points[0].V != 0 {
			t.Fatal(h, s)
		}
	}
}

func (b *bench) batch(source string, d any, ago time.Duration) {
	b.t.Helper()
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: source, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
		b.t.Fatal(source, err)
	}
}

// Stopped (no paper, jammed) but answering: it needs attention, it is not offline.
func TestStoppedPrinterContinuesInTimeline(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var i struct {
		State  string
		Online bool
	}
	ve := func(what, state string, online bool) {
		t.Helper()
		b.good(req{method: "GET", rpath: prefix + "/devices/printer", role: "viewer"}, &i)
		if i.State != state || i.Online != online {
			t.Error(what, i)
		}
	}
	ve("ready", "ready", true)
	b.batch(reading.Printer, reading.PrinterData{State: "stopped", Inks: []reading.Ink{}}, 0)
	ve("stopped", "stopped", true)
	if e, _ := b.v.State(ids["HP"]); e != "warning" {
		t.Error("needs attention", e)
	}
	b.batch(reading.Probes, []reading.Probe{{Device: ids["HP"], LossPct: 100}}, 0)
	ve("not answering", "stopped", false)
	b.batch(reading.Probes, []reading.Probe{{Device: ids["Switch"], OK: true}}, 0)
	ve("no ping, but its state answers", "stopped", true)
	b.mu.Lock()
	b.skew = 2 * time.Hour
	b.mu.Unlock()
	ve("nothing read for a long time", "stopped", false)
}

// «Need attention» counts in-use devices that are down or warning: the same list that is shown.
func TestSummaryAccountDevices(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	ve := func(what string, there int) {
		t.Helper()
		var r struct {
			State              string
			Problems, ToReview int
		}
		b.good(req{method: "GET", rpath: prefix + "/home", role: "wall"}, &r)
		var l struct {
			Data []struct{ Stage, State string }
		}
		b.good(req{method: "GET", rpath: prefix + "/devices", role: "wall"}, &l)
		var h []struct{ Level string }
		b.good(req{method: "GET", rpath: prefix + "/operations/health", role: "wall"}, &h)
		n, rev, worst := 0, 0, "ok"
		for _, e := range l.Data {
			if e.Stage == "in_use" && (e.State == "down" || e.State == "warning") {
				n++
				if worst != "down" {
					worst = e.State
				}
			}
		}
		for _, x := range h {
			if x.Level != "info" {
				rev++
			}
		}
		if n != there || rev == 0 || r.Problems != n || r.ToReview != rev || r.State != worst {
			t.Errorf("%s: %+v, in the list %d, findings %d, worst %s", what, r, n, rev, worst)
		}
	}
	ve("all good, with findings to review", 0)
	no := false
	b.batch(reading.PC, reading.PCData{MAC: mac(5), SSH: &no, Read: b.now().UTC()}, 0)
	ve("one warning", 1)
	b.batch(reading.Probes, []reading.Probe{{Device: ids["Switch"], OK: true}, {Device: ids["Router"]}}, 0)
	ve("and one down", 2)
}

func TestDownMinutesInSevenDays(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.stop() // the 7-day window moves with the clock: one extra second changed the result
	a := b.now().Unix()
	for _, c := range []series.Outage{{Start: a - 10*series.Day, End: a - 10*series.Day + 600}, {Start: a - 7*series.Day - 300, End: a - 7*series.Day + 600}, {Start: a - 3600, End: a - 3600 + 90}} {
		b.s.Series.SetOutage(c)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var i struct {
		DownMinutes7d *float64
		Outages7d     int
	}
	b.good(req{method: "GET", rpath: prefix + "/operations/internet", role: "viewer"}, &i)
	if i.DownMinutes7d == nil || *i.DownMinutes7d != 11.5 {
		t.Fatal("10 min of the one that started before the 7 days and 1.5 of the other: ", i.DownMinutes7d)
	}
}

func TestLeafOfFloorPlans(t *testing.T) {
	b := newBench(t)
	b.fill()
	asks := func(rpath string) string {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/home/floorPlans" + rpath, role: "wall"})
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
			t.Fatal(rpath, w.Code, w.Body)
		}
		if err := xml.Unmarshal(w.Body.Bytes(), new(any)); err != nil {
			t.Error(rpath, err)
		}
		return w.Body.String()
	}
	con, sin := asks("?language=es"), asks("?devices=false&language=es") // the Spanish labels; the default is en since 0.3
	for _, x := range []string{"Planta &lt;baja&gt;", "frente 8.00 m · fondo 10.00 m", "CALLE ↓", "muro con la casa vecina", ">fondo<", "Sala &amp; más", "Rayado rojo"} {
		if !strings.Contains(con, x) || !strings.Contains(sin, x) {
			t.Error("missing", x)
		}
	}
	if !strings.Contains(con, "Teléfono") || !strings.Contains(con, "puntos azules") || strings.Contains(sin, "Teléfono") || strings.Contains(sin, "puntos azules") {
		t.Error("devices")
	}
	if x := asks("/pb?devices=false"); strings.Contains(x, "Teléfono") || !strings.Contains(x, "Patio") {
		t.Error("a floor without devices")
	}
	p := inventory.Floor{Title: "Alta", Walls: [][]float64{{0, 0, 400, 900}}}
	two := leaf([]inventory.Floor{b.s.Inventory.Snapshot().Floors[0], p}, nil, labelsOf["es"])
	if strings.Count(two, "CALLE ↓") != 2 || strings.Count(two, "frente 8.00 m · fondo 10.00 m") != 2 || !strings.Contains(two, `translate(90 120)`) || !strings.Contains(two, `translate(1065 120)`) || strings.Count(two, "<defs>") != 1 {
		t.Error("the floors go side by side, with the whole lot", two)
	}
	if w := newBench(t).ask(req{method: "GET", rpath: prefix + "/home/floorPlans", role: ""}); w.Code != 401 {
		t.Error(w.Code)
	}
}

func TestVideo(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var f struct{ Key, Webrtc string }
	b.good(req{method: "GET", rpath: prefix + "/cameras/" + ids["DVR"] + "-2/stream", role: "wall"}, &f)
	asks := func(role, uri string) int {
		return b.ask(req{method: "GET", rpath: "/internal/video", role: role, cab: map[string]string{"X-Forwarded-Uri": uri}}).Code
	}
	uri := f.Webrtc // it already carries the key: used as is
	if c := asks("wall", uri); c != 204 {
		t.Fatal(c)
	}
	for _, x := range []struct {
		role, uri string
		w         int
	}{{role: "", uri: uri, w: 401}, {role: "viewer", uri: uri, w: 403}, {role: "wall", uri: strings.Replace(uri, "-2", "-1", 1), w: 403}, {role: "wall", uri: strings.Split(f.Webrtc, "?")[0] + "?src=" + ids["DVR"] + "-2", w: 403}, {role: "wall", uri: "/otra" + strings.TrimPrefix(f.Webrtc, "/video"), w: 403}} {
		if c := asks(x.role, x.uri); c != x.w {
			t.Error(x, c)
		}
	}
	b.mu.Lock()
	b.skew = 3 * time.Minute
	b.mu.Unlock()
	if c := asks("wall", uri); c != 403 {
		t.Fatal("the permission didn't expire", c)
	}
}

func TestLimitByIp(t *testing.T) {
	b := newBench(t)
	b.withLimit = true
	n := 0
	for range burst + 50 {
		if b.ask(req{method: "GET", rpath: prefix + "/live"}).Code == 429 {
			n++
		}
	}
	if n < 20 {
		t.Fatal(n)
	}
	if b.ask(req{method: "GET", rpath: prefix + "/live", cab: map[string]string{"X-Forwarded-For": "192.0.2.200"}}).Code != 200 {
		t.Fatal("another device must not be left out")
	}
}

func TestStreamInLive(t *testing.T) {
	b := newBench(t)
	srv := httptest.NewServer(b.h)
	defer srv.Close()
	open := func(role, last string) (*http.Response, *bufio.Reader) {
		q, _ := http.NewRequest("GET", srv.URL+prefix+"/events", nil)
		q.Host = host
		q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
		if last != "" {
			q.Header.Set("Last-Event-ID", last)
		}
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		return r, bufio.NewReader(r.Body)
	}
	until := func(r *bufio.Reader, typ string) (id, data string) {
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case strings.HasPrefix(l, "id: "):
				id = strings.TrimSpace(l[4:])
			case l == "event: "+typ+"\n":
				d, _ := r.ReadString('\n')
				return id, strings.TrimSpace(strings.TrimPrefix(d, "data: "))
			}
		}
	}
	r, f := open("viewer", "")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(r.StatusCode, r.Header)
	}
	f.ReadString('\n')
	b.center.Publish("state", map[string]string{"device": "a"})
	id, d := until(f, "state")
	if d != `{"device":"a"}` || id == "" {
		t.Fatal(id, d)
	}
	r.Body.Close()
	b.center.Publish("state", map[string]string{"device": "b"}) // while it was away
	r, f = open("viewer", id)
	if _, d = until(f, "state"); d != `{"device":"b"}` {
		t.Fatal(d)
	}
	r.Body.Close()
	r, f = open("wall", "otro-99")
	if _, d = until(f, "inventory"); d != `{"object":"all","id":"","revision":0}` {
		t.Fatal(d)
	}
	b.s.Finish()
	if _, err := io.ReadAll(f); err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
}

func TestPanicNotDropsService(t *testing.T) {
	b := newBench(t)
	b.s.LiveHub = nil
	w := b.ask(req{method: "GET", rpath: prefix + "/network/switch", role: "admin"})
	if w.Code != 500 || code(w) != "internal" || strings.Contains(w.Body.String(), "nil") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestCompareAgainstDeviceIsOnlyOfAdmin(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	r := prefix + "/backups/switch/"
	for _, x := range []string{"compare?a=now&b=" + ids["backup"], "compare?b=start&a=" + ids["backup"], "ports?backup=now&a=Gi0%2F1&b=Gi0%2F2", "ports?backup=start&a=Gi0%2F1&b=Gi0%2F2",
		"compare?a=running&b=startup"} { // the contract's now and start; running and startup still taken (a build before the audit)
		for role, w := range map[string]int{"admin": 200, "viewer": 403, "wall": 403} {
			if d := b.ask(req{method: "GET", rpath: r + x, role: role}); d.Code != w || w == 403 && code(d) != "no_permission" {
				t.Error(x, role, d.Code, d.Body)
			}
		}
	}
	for _, role := range []string{"viewer", "wall"} {
		for _, x := range []string{"compare?a=" + ids["backup"] + "&b=" + ids["backup"], "ports?backup=" + ids["backup"] + "&a=Gi0%2F1&b=Gi0%2F2"} {
			b.good(req{method: "GET", rpath: r + x, role: role}, nil)
		}
	}
}

func TestWithoutDataAndCodes(t *testing.T) {
	b := newBench(t)
	for _, r := range []string{"/network/wifi/clients", "/network/wifi/aps", "/network/wifi/neighbors", "/network/wifi/map", "/network/wifi/unidentified", "/network/switch", "/network/switch/ports/Gi0%2F9", "/network/addresses", "/network/search?q=xx",
		"/devices/pending", "/network/observed", "/operations/internet", "/operations/host"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "viewer"}); w.Code != 503 || code(w) != "no_data" {
			t.Error(r, w.Code, w.Body)
		}
	}
	for _, r := range []string{"/devices/bambu", "/devices/bambu/cover", "/devices/printer", "/devices/router"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "viewer"}); w.Code != 404 {
			t.Error(r, w.Code)
		}
	}
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "3D", "type": "printer3d"}}, nil)
	if w := b.ask(req{method: "PUT", rpath: prefix + "/devices/bambu/light", role: "admin", body: map[string]any{"on": true}}); w.Code != 503 || code(w) != "no_data" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/session", body: map[string]string{"user": "admin", "password": "x"}}); w.Code != 401 || code(w) != "credential" {
		t.Error(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	b.ej.down = true
	b.ej.mu.Unlock()
	b.s.Actions.Refresh()
	if w := b.ask(req{method: "GET", rpath: prefix + "/actions", role: "viewer"}); w.Code != 503 || code(w) != "executor" {
		t.Error(w.Code, w.Body)
	}
}

func TestInterfacesAndLocationByApi(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	type eq struct {
		Id         string
		Revision   int
		Location   *struct{ Floor string }
		Interfaces []struct {
			Mac, IpMode string
			ExpectedIp  *string
		}
	}
	var e eq
	edits := func(l ...map[string]any) int {
		b.good(req{method: "GET", rpath: prefix + "/devices/" + ids["DVR"], role: "viewer"}, &e)
		w := b.ask(req{method: "PATCH", rpath: prefix + "/devices/" + ids["DVR"], role: "admin", body: map[string]any{"revision": e.Revision, "changes": map[string]any{"name": "DVR", "type": "dvr", "macs": []string{mac(77)}, "interfaces": l}}})
		e = eq{}
		json.Unmarshal(w.Body.Bytes(), &e)
		return w.Code
	}
	if c := edits(map[string]any{"mac": mac(9), "ipMode": "fixed", "expectedIp": "192.0.2.10"}); c != 200 || len(e.Interfaces) != 1 || *e.Interfaces[0].ExpectedIp != "192.0.2.10" {
		t.Fatal(c, e)
	}
	if c := edits(map[string]any{"mac": mac(9)}); c != 200 || e.Interfaces[0].IpMode != "fixed" || e.Interfaces[0].ExpectedIp == nil {
		t.Fatal("what isn't sent is kept", c, e)
	}
	if c := edits(map[string]any{"mac": mac(9), "expectedIp": nil}); c != 400 {
		t.Fatal("fixed without an IP", c)
	}
	if c := edits(map[string]any{"mac": mac(9), "ipMode": "dhcp", "expectedIp": nil}); c != 200 || e.Interfaces[0].ExpectedIp != nil {
		t.Fatal(c, e)
	}
	b.good(req{method: "DELETE", rpath: prefix + "/devices/" + ids["DVR"] + "/location", role: "admin"}, &e)
	if e.Location != nil {
		t.Fatal(e)
	}
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/devices/" + ids["DVR"] + "?confirm=yes", role: "admin"}); w.Code != 409 || code(w) != "confirmation" {
		t.Fatal(w.Code)
	}
}

func TestBambu(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	const r = prefix + "/devices/bambu"
	var d struct {
		Online bool
		State  string
		Cover  *string
		Errors []string
	}
	batch := func(x reading.BambuData, e string) {
		t.Helper()
		x.AMS, x.Errors = []reading.Tray{}, []string{}
		j, _ := json.Marshal(x)
		l := reading.Batch{Source: reading.Bambu, When: b.now().UTC(), EveryS: 60, Error: e, Data: j}
		if e != "" {
			l.Data = nil
		}
		if _, err := b.v.Receive(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	view := func() {
		t.Helper()
		d.Errors, d.Cover = nil, nil
		b.good(req{method: "GET", rpath: r, role: "wall"}, &d)
	}
	if view(); !d.Online || d.State != "printing" || d.Cover == nil || *d.Cover != r+"/cover" {
		t.Fatalf("%+v", d)
	}
	w := b.ask(req{method: "GET", rpath: r + "/cover", role: "wall"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG" {
		t.Fatal(w.Code, w.Header())
	}
	for _, c := range []struct {
		e    error
		http int
	}{{e: signing.ErrNoService, http: 503}, {e: fault.NotAvailable("bambu", "x").T("error.bambu.other", "reason", "x"), http: 503}, {e: fault.NotFound("This print has no preview").T("error.bambu.no_cover"), http: 404}} {
		b.re.err = c.e
		if w := b.ask(req{method: "GET", rpath: r + "/cover", role: "viewer"}); w.Code != c.http {
			t.Error(c.e, w.Code)
		}
	}
	light := func(role string) *httptest.ResponseRecorder {
		return b.ask(req{method: "PUT", rpath: r + "/light", role: role, body: map[string]any{"on": false}})
	}
	for role, c := range map[string]int{"": 401, "viewer": 403, "wall": 403} {
		if w := light(role); w.Code != c {
			t.Error(role, w.Code)
		}
	}
	if len(b.ej.requested) > 0 && strings.Contains(strings.Join(b.ej.requested, " "), "/light") {
		t.Fatal("it reached the executor without being admin")
	}
	if w := light("admin"); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	p, _ := b.bit.Page(ctx, 0, 1)
	if p[0].What != "3D printer light" || p[0].Who != "admin" || *p[0].Before != "on" || *p[0].After != "off" || *p[0].Object != ids["3D"] {
		t.Fatalf("%+v", p[0])
	}
	batch(reading.BambuData{State: "idle"}, "")
	if w := light("admin"); w.Code != 409 || code(w) != "disconnected" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "GET", rpath: r + "/cover", role: "viewer"}); w.Code != 404 {
		t.Error(w.Code)
	}
	batch(reading.BambuData{Online: true, State: "idle"}, "")
	batch(reading.BambuData{}, bambu.ErrRejected.Error())
	if view(); d.Online || len(d.Errors) != 1 || !strings.Contains(d.Errors[0], "Link the printer again") {
		t.Fatalf("%+v", d)
	}
	batch(reading.BambuData{Online: true, State: "idle"}, "")
	if view(); !d.Online || len(d.Errors) != 0 {
		t.Fatalf("%+v", d)
	}
	b.mu.Lock()
	b.skew += 30 * time.Minute // it stopped arriving
	b.mu.Unlock()
	if view(); d.Online {
		t.Fatal("no readings and connected")
	}
}

func TestRejectedBambuSinceStart(t *testing.T) {
	b := newBench(t)
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "3D", "type": "printer3d"}}, nil)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now().UTC(), EveryS: 60, Error: bambu.ErrRejected.Error()}); err != nil {
		t.Fatal(err)
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/devices/bambu", role: "viewer"}); w.Code != 503 || code(w) != "no_data" || !strings.Contains(w.Body.String(), "Link the printer again") {
		t.Fatal(w.Code, w.Body)
	}
}

// A computer enrolled in the UI (no rule) shows in the list; with another rule picked by hand, it does not.
func TestComputerWithoutRule(t *testing.T) {
	b := newBench(t)
	b.fill()
	enroll := func(n int, rule any) (e struct{ Id string }) {
		b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "PC " + mac(n), "type": "computer", "macs": []string{mac(n)},
			"networkRole": map[string]any{"syslogSender": false, "presence": false, "fixedPoint": false, "ap": nil, "rule": rule}}}, &e)
		return
	}
	sin, other := enroll(61, nil), enroll(62, "online")
	b.batch(reading.PC, reading.PCData{MAC: mac(61), CPU: func() *float64 { v := 7.0; return &v }(), Read: b.now().UTC()}, 0)
	var l []struct {
		Device string
		Cpu    *float64
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/computers", role: "viewer"}, &l)
	var esta bool
	for _, x := range l {
		if x.Device == sin.Id {
			esta = x.Cpu != nil && *x.Cpu == 7
		}
		if x.Device == other.Id {
			t.Error("its rule says it isn't the one reporting")
		}
	}
	if !esta || len(l) != 2 {
		t.Errorf("%+v", l)
	}
}

// A client whose AP doesn't give its signal yet doesn't count as one at −100 dBm.
func TestClientWithoutSignal(t *testing.T) {
	b := newBench(t)
	b.fill()
	data := func(withSignal bool) reading.WiFiData {
		l := []reading.Client{{MAC: mac(40), AP: "Norte", Band: "5 GHz", RSSI: -100}, {MAC: mac(41), AP: "Norte", Band: "5 GHz", RSSI: -100}}
		if withSignal {
			l = append(l, reading.Client{MAC: mac(1), AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30})
		}
		return reading.WiFiData{Clients: l, APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []reading.Radio{}}}}
	}
	type ap struct {
		Clients       int
		AverageSignal *int
		Quality       string
	}
	var aps []ap
	for _, si := range []bool{false, true} {
		b.batch(reading.WiFi, data(si), 0)
		b.good(req{method: "GET", rpath: prefix + "/network/wifi/aps", role: "viewer"}, &aps)
		x := aps[0]
		if !si && (x.Clients != 2 || x.AverageSignal != nil || x.Quality != "no_signal") {
			t.Errorf("nobody with signal: %+v", x)
		}
		if si && (x.Clients != 3 || x.AverageSignal == nil || *x.AverageSignal != -50 || x.Quality != "good") {
			t.Errorf("the average counted them: %+v", x)
		}
	}
	var m struct{ Rings []struct{ Mac string } }
	b.good(req{method: "GET", rpath: prefix + "/network/wifi/map", role: "viewer"}, &m)
	for _, a := range m.Rings {
		if a.Mac == mac(41) {
			t.Error("it made up a distance")
		}
	}
	if len(m.Rings) == 0 {
		t.Error("the others do have a ring")
	}
	var e struct{ Signal *struct{ Min float64 } }
	b.good(req{method: "GET", rpath: prefix + "/network/record/" + mac(41), role: "viewer"}, &e)
	if e.Signal != nil {
		t.Error("signal in the record:", *e.Signal)
	}
	var s struct{ Points []struct{ V *float64 } }
	for _, h := range []string{"24", "48"} {
		b.good(req{method: "GET", rpath: prefix + "/operations/metrics/wifi." + mac(41) + ".rssi?hours=" + h, role: "viewer"}, &s)
		for _, p := range s.Points {
			if p.V != nil && *p.V <= -100 {
				t.Error("point in the chart of", h, "h:", *p.V)
			}
		}
	}
}

// What the AP hasn't measured comes out as null, not shaped like a measurement; what was measured, as always.
func TestClientWithoutMeasureExitsNull(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(41), IP: "192.0.2.141", AP: "Norte", Band: "5 GHz", RSSI: -100}, {MAC: mac(42), AP: "Norte", SSID: "network", Band: "6 GHz", RSSI: -60, SNR: 20, Mbps: 100},
		{MAC: mac(43), AP: "Norte", SSID: "network", Band: "2.4 GHz", Channel: 6, RSSI: -80, SNR: 9, Mbps: 20}},
		APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []reading.Radio{}}}}, 0)
	want := map[string]string{
		mac(41): `null null null null null null null`,
		mac(42): `"network" "6 GHz" null -60 20 100 "regular"`, // The worst wins (SNR 20 is fair)
		mac(43): `"network" "2.4 GHz" 6 -80 9 20 "bad"`,
	}
	var live []map[string]any
	var snapshot struct{ Clients []map[string]any }
	b.good(req{method: "GET", rpath: prefix + "/network/wifi/clients", role: "viewer"}, &live)
	b.good(req{method: "GET", rpath: prefix + "/operations/snapshot?when=" + b.now().UTC().Format(time.RFC3339), role: "viewer"}, &snapshot)
	for where, l := range map[string][]map[string]any{"clients": live, "snapshot": snapshot.Clients} {
		n := 0
		for _, c := range l {
			w, es := want[c["mac"].(string)]
			if !es {
				continue
			}
			n++
			var p []string
			for _, k := range []string{"ssid", "band", "channel", "rssi", "snr", "mbps", "quality"} {
				j, _ := json.Marshal(c[k])
				p = append(p, string(j))
			}
			if v := strings.Join(p, " "); v != w {
				t.Errorf("%s: %s, expected %s", where, v, w)
			}
		}
		if n != 3 && where == "clients" || n == 0 {
			t.Errorf("%s: only %d", where, n)
		}
	}
	var e struct {
		ByBand  map[string]int
		Ssids   []string
		Minutes int
	}
	b.good(req{method: "GET", rpath: prefix + "/network/record/" + mac(41), role: "viewer"}, &e)
	if len(e.ByBand) != 0 || len(e.Ssids) != 0 || e.Minutes == 0 {
		t.Errorf("record: %+v", e)
	}
	var d []struct{ Where string }
	b.good(req{method: "GET", rpath: prefix + "/network/search?q=" + mac(41), role: "viewer"}, &d)
	if len(d) != 1 || d[0].Where != "AP Norte" {
		t.Errorf("search: %+v", d)
	}
}

func TestRecordWithoutHistory(t *testing.T) {
	b := newBench(t)
	b.fill()
	var id struct{ Id string }
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "Nunca visto", "type": "tv", "macs": []string{mac(90)}}}, &id)
	var e map[string]any
	b.good(req{method: "GET", rpath: prefix + "/devices/" + id.Id + "/record", role: "viewer"}, &e)
	j, _ := json.Marshal(e)
	if w := `{"byAp":{},"byBand":{},"days":7,"device":"` + id.Id + `","exits":0,"first":null,"hops":0,"ips":[],"last":null,"minutes":0,"perHour":[` +
		strings.TrimSuffix(strings.Repeat("0,", 24), ",") + `],"ports":[],"signal":null,"ssids":[]}`; string(j) != w {
		t.Errorf("\n%s\n%s", j, w)
	}
	for rpath, c := range map[string]int{"/devices/01a22cb7-2a65-7000-8000-000000000000/record": 404, "/network/record/" + mac(90): 404} {
		if w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "viewer"}); w.Code != c {
			t.Error(rpath, w.Code, w.Body)
		}
	}
}

// The cover's state comes from the devices it shows: a problem finding without any device in trouble doesn't change it.
func TestSummaryNotWarnsWithoutNothingThatShow(t *testing.T) {
	b := newBench(t)
	b.fill()
	d := *b.v.Snapshot().Switch
	d.Ports = slices.Clone(d.Ports)
	d.Ports[0].Duplex = "half"
	b.batch(reading.Switch, d, -time.Second)
	var h []struct{ Level string }
	b.good(req{method: "GET", rpath: prefix + "/operations/health", role: "viewer"}, &h)
	if !slices.ContainsFunc(h, func(x struct{ Level string }) bool { return x.Level == "problem" }) {
		t.Fatal("the finding is missing", h)
	}
	var r struct {
		State              string
		Problems, ToReview int
	}
	b.good(req{method: "GET", rpath: prefix + "/home", role: "wall"}, &r)
	if r.State != "ok" || r.Problems != 0 || r.ToReview == 0 {
		t.Errorf("%+v", r)
	}
}

func (b *bench) health() (l []struct {
	Rule, Object, What string
	Texts              map[string]any
}) {
	clear(b.s.memo.m)
	b.good(req{method: "GET", rpath: prefix + "/operations/health", role: "viewer"}, &l)
	for _, h := range l {
		if h.Texts["what"] == nil || h.Texts["review"] == nil {
			b.t.Errorf("finding without a key: %+v", h)
		}
	}
	return
}

func TestOddAddresses(t *testing.T) {
	b := newBench(t)
	b.fill()
	fixed := func(n int, ip string) string {
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "Fijo " + ip, "type": "phone",
			"interfaces": []any{map[string]any{"mac": mac(n), "ipMode": "fixed", "expectedIp": ip}}}}, &e)
		return e.Id
	}
	changed := fixed(71, "192.0.2.60")
	fixed(72, "192.0.2.7")
	fixed(73, "192.0.2.61")
	const private, other, noIP = "02:00:5e:00:53:01", "02:00:5e:00:53:02", "00:00:5e:00:53:c3"
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: private, IP: "192.0.2.60", AP: "Norte"}, {MAC: other, IP: "192.0.2.61", AP: "Norte"}, {MAC: mac(73), IP: "192.0.2.61", AP: "Norte"},
		{MAC: mac(72), IP: "192.0.2.155", AP: "Norte"}, {MAC: noIP, IP: "192.0.2.60", AP: "Norte"}}}, 0)
	there := map[string]string{}
	for _, h := range b.health() {
		if h.Rule == "mac_changed" || h.Rule == "different_ip" {
			there[h.Rule+" "+h.Object] = h.What
		}
	}
	if len(there) != 2 || !strings.Contains(there["mac_changed Fijo 192.0.2.60"], private) || !strings.Contains(there["different_ip Fijo 192.0.2.7"], "192.0.2.155; it should be 192.0.2.7") {
		t.Errorf("%v", there)
	}
	var pa []struct {
		Mac, Where     string
		MacChangedFrom *string
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/pending", role: "viewer"}, &pa)
	views := 0
	for _, x := range pa {
		if x.Mac == private {
			views++
		}
		if x.Mac == private != (x.MacChangedFrom != nil && *x.MacChangedFrom == changed) || x.Mac != private && x.MacChangedFrom != nil || x.Where != "AP Norte" {
			t.Errorf("%+v", x)
		}
	}
	if views != 1 {
		t.Error(pa)
	}
}

func TestComputersWithoutReport(t *testing.T) {
	b := newBench(t)
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "PC", "type": "computer", "macs": []string{mac(61)}}}, nil)
	var l []struct {
		Device string
		Read   *time.Time
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/computers", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Read != nil {
		t.Fatalf("%+v", l)
	}
}

type address struct {
	Ip, Mode              string
	Name, Mac, Difference *string
	View                  *time.Time
}

func (b *bench) addresses() (network string, m map[string]address) {
	b.t.Helper()
	var d struct {
		Network   string
		Addresses []address
	}
	r, err := b.s.Addresses(ctx, api.AddressesRequestObject{}) // without a session: the test moves days ahead
	if err != nil {
		b.t.Fatal(err)
	}
	raw, _ := json.Marshal(r)
	if err := json.Unmarshal(raw, &d); err != nil {
		b.t.Fatal(err)
	}
	m = map[string]address{}
	var before netip.Addr
	for _, x := range d.Addresses {
		a := netip.MustParseAddr(x.Ip)
		if before.IsValid() && !before.Less(a) {
			b.t.Error("repeated or out of order", x.Ip)
		}
		before, m[x.Ip] = a, x
	}
	return d.Network, m
}

// The table is the whole network, not what fit on the previous app's screen.
func TestAddressesAllNetwork(t *testing.T) {
	b := newBench(t)
	b.fill() // /24, with «table until» 80
	_, m := b.addresses()
	if len(m) != 254 || m["192.0.2.1"].Ip == "" || m["192.0.2.254"].Mode != "free" || m["192.0.2.0"].Ip != "" || m["192.0.2.255"].Ip != "" {
		t.Fatal(len(m))
	}
}

func TestUseful(t *testing.T) {
	for _, c := range []struct {
		network, dhcp, first, last string
		n                          int
		cuts                       bool
	}{{network: "192.0.2.0/24", dhcp: "192.0.2.71", first: "192.0.2.1", last: "192.0.2.254", n: 254, cuts: false}, {network: "192.0.2.77/24", dhcp: "192.0.2.71", first: "192.0.2.1", last: "192.0.2.254", n: 254, cuts: false},
		{network: "192.0.2.64/26", dhcp: "192.0.2.71", first: "192.0.2.65", last: "192.0.2.126", n: 62, cuts: false}, {network: "10.0.0.0/8", dhcp: "10.0.5.100", first: "10.0.5.0", last: "10.0.5.255", n: 256, cuts: true},
		{network: "192.0.2.0/23", dhcp: "192.0.3.9", first: "192.0.3.0", last: "192.0.3.254", n: 255, cuts: true}, {network: "192.0.2.4/31", dhcp: "192.0.2.4", first: "192.0.2.4", last: "192.0.2.5", n: 2, cuts: false}, {network: "192.0.2.4/32", dhcp: "192.0.2.4", first: "192.0.2.4", last: "192.0.2.4", n: 1, cuts: false}} {
		p, list := netip.MustParsePrefix(c.network), []netip.Addr{}
		de, there := helpers(p, netip.MustParseAddr(c.dhcp))
		for a := de.Addr(); de.Contains(a); a = a.Next() {
			if useful(p, a) {
				list = append(list, a)
			}
		}
		if len(list) != c.n || list[0].String() != c.first || list[len(list)-1].String() != c.last || there != c.cuts {
			t.Error(c, len(list), list[0], there)
		}
	}
}

// An IP from days ago is not in use now; and what is seen now wins over what was remembered.
func TestAddressesOfAgoDays(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "Fija", "type": "phone",
		"interfaces": []any{map[string]any{"mac": mac(70), "ipMode": "fixed", "expectedIp": "192.0.2.50"}}}}, nil)
	wifi := func(c ...reading.Client) { b.batch(reading.WiFi, reading.WiFiData{Clients: c}, 0) }
	cl := func(n, ip int) reading.Client {
		return reading.Client{MAC: mac(n), IP: fmt.Sprintf("192.0.2.%d", ip), AP: "Norte"}
	}
	wifi(cl(71, 92), cl(72, 93), cl(73, 92), cl(74, 95), cl(75, 50), cl(70, 51))
	_, m := b.addresses()
	if d := m["192.0.2.92"]; d.Difference == nil || !strings.Contains(*d.Difference, "Two") || !strings.Contains(*d.Difference, mac(71)) && !strings.Contains(*d.Difference, mac(73)) {
		t.Errorf("two at once: %+v", d)
	}
	if d := m["192.0.2.50"]; d.Difference == nil || *d.Difference != "Seen at 192.0.2.51" {
		t.Errorf("%+v", d)
	}
	if d := m["192.0.2.93"]; d.Difference != nil || d.Mac == nil {
		t.Errorf("just seen: %+v", d)
	}
	b.mu.Lock()
	b.skew += 3 * 24 * time.Hour
	b.mu.Unlock()
	wifi(cl(71, 94), cl(74, 96), cl(72, 92))
	_, m = b.addresses()
	for ip, w := range map[string]string{"192.0.2.94": mac(71), "192.0.2.96": mac(74), "192.0.2.92": mac(72)} {
		if d := m[ip]; d.Mac == nil || *d.Mac != w || d.Difference != nil {
			t.Errorf("%s: %+v", ip, d)
		}
	}
	for _, ip := range []string{"192.0.2.93", "192.0.2.95"} { // their devices are on another one now
		if d := m[ip]; d.Mode != "free" || d.Mac != nil {
			t.Errorf("%s: %+v", ip, d)
		}
	}
	if d := m["192.0.2.50"]; d.Difference == nil || *d.Difference != "Seen at 192.0.2.51 3 days ago" {
		t.Errorf("%+v", d)
	}
	wifi()
	b.mu.Lock()
	b.skew += 2 * 24 * time.Hour
	b.mu.Unlock()
	wifi()
	_, m = b.addresses()
	if d := m["192.0.2.94"]; d.Mode != "dhcp" || d.Mac == nil || d.Difference == nil || *d.Difference != "Not seen for 2 days: it may be free" {
		t.Errorf("%+v %s", d, view(d.Difference))
	}
}

func view(p *string) string {
	if p == nil {
		return "nil"
	}
	return *p
}

// The language belongs to each account and each wall key; saving the rest doesn't change it.
func TestLanguage(t *testing.T) {
	b := newBench(t)
	var s struct {
		Preferences struct{ Theme, Language string }
	}
	me := func(role, want string) {
		t.Helper()
		b.good(req{method: "GET", rpath: prefix + "/session", role: role}, &s)
		if s.Preferences.Language != want {
			t.Error(role, s)
		}
	}
	set := func(role, language, want string) {
		t.Helper()
		c := map[string]any{"theme": "ivory", "level": "base", "reduceMotion": true}
		if language != "" {
			c["language"] = language
		}
		var p struct{ Language string }
		b.good(req{method: "PUT", rpath: prefix + "/session/preferences", role: role, body: c}, &p)
		if p.Language != want {
			t.Error(role, language, p)
		}
		me(role, want)
	}
	me("admin", "en") // English is the default since 0.3
	set("admin", "", "en")
	set("admin", "es", "es")
	set("admin", "", "es")
	me("viewer", "en")
	if w := b.ask(req{method: "PUT", rpath: prefix + "/session/preferences", role: "admin", body: map[string]any{"theme": "gold", "level": "auto", "reduceMotion": false, "language": "fr"}}); w.Code != 400 {
		t.Error(w.Code)
	}
	var l struct {
		Key  string
		Data struct{ Language string }
	}
	b.good(req{method: "POST", rpath: prefix + "/settings/walls", role: "admin", body: map[string]any{"name": "Cocina", "language": "es"}, cab: map[string]string{"X-Pin": "482913"}}, &l)
	var all []struct{ Name, Language string }
	b.good(req{method: "GET", rpath: prefix + "/settings/walls", role: "admin"}, &all)
	if l.Data.Language != "es" || len(all) != 2 || all[0].Language != "en" || all[1].Language != "es" {
		t.Error(l, all)
	}
	b.good(req{method: "POST", rpath: prefix + "/session/wall", body: map[string]any{"key": l.Key}}, &s)
	if s.Preferences.Language != "es" {
		t.Error(s)
	}
	me("wall", "en")
	set("wall", "es", "es")
}

// Every error carries its sentence by key, also those coming from the executor or the collector.
func TestErrorsWithKey(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	asks := func(p req, keyName string, data map[string]any) {
		t.Helper()
		var e struct {
			Texts map[string]struct {
				Key  string
				Data map[string]any
			}
		}
		w := b.ask(p)
		json.Unmarshal(w.Body.Bytes(), &e)
		if x := e.Texts["message"]; x.Key != keyName || !reflect.DeepEqual(x.Data, data) {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	nothing := map[string]any{}
	asks(req{method: "GET", rpath: prefix + "/devices"}, "error.session.login", nothing)
	asks(req{method: "GET", rpath: prefix + "/no-hay", role: "admin"}, "error.request.not_found", nothing)
	asks(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "Otro", "type": "tv", "macs": []string{mac(9)}}}, "error.device.duplicate_mac", map[string]any{"mac": mac(9), "from": "DVR"})
	asks(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": 3, "type": "tv"}}, "error.request.field", map[string]any{"field": "name"})
	asks(req{method: "GET", rpath: prefix + "/operations/metrics/no.hay", role: "viewer"}, "error.operations.metric", nothing)
	b.re.err = fault.NotAvailable("collector", "Couldn't save the password").T("error.collector.secret")
	asks(req{method: "PUT", rpath: prefix + "/devices/" + ids["DVR"] + "/secret", role: "admin", body: map[string]any{"user": "u", "password": "c"}}, "error.collector.secret", nothing)
}

func TestErrorBetweenServicesKeepsItsKey(t *testing.T) {
	w := httptest.NewRecorder()
	signing.Respond(w, fault.Conflict("x", "y").T("error.action.vlan_not_found", "vlan", 7))
	var f fault.Failed
	if err := json.Unmarshal(w.Body.Bytes(), &f); err != nil || f.Text == nil || catalog.Review(*f.Text) != nil {
		t.Fatalf("%s %v", w.Body, err)
	}
}

// Locations, addresses, replacement and backups: every text the server builds also goes by key. That they say the same is checked on every response.
func TestTextsInEveryScreen(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	b.good(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: map[string]any{"name": "Fija", "type": "phone",
		"interfaces": []any{map[string]any{"mac": mac(70), "ipMode": "fixed", "expectedIp": "192.0.2.50"}}}}, nil)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(70), IP: "192.0.2.51", AP: "Norte", SSID: "network", Channel: 36, Band: "5 GHz"}, {MAC: mac(41), IP: "192.0.2.41", AP: "Norte"}}}, 0)
	account := func(rpath string, fields ...string) {
		t.Helper()
		var x any
		b.good(req{method: "GET", rpath: prefix + rpath, role: "admin"}, &x)
		there := map[string]int{}
		var view func(any)
		view = func(x any) {
			switch x := x.(type) {
			case []any:
				for _, y := range x {
					view(y)
				}
			case map[string]any:
				l, _ := x["texts"].(map[string]any)
				for k := range l {
					field, _, _ := strings.Cut(k, ".")
					there[field]++
				}
				for _, y := range x {
					view(y)
				}
			}
		}
		view(x)
		for _, c := range fields {
			if there[c] == 0 {
				t.Errorf("%s: no text for %s: %v", rpath, c, there)
			}
		}
	}
	account("/network/addresses", "difference")
	account("/network/search?q=00:00", "where")
	account("/devices/pending", "where")
	account("/devices/"+ids["Teléfono"], "where")
	account("/home/presence", "where")
	account("/devices/replacement?old="+ids["DVR"]+"&mac="+mac(41), "inherits", "steps")
	account("/backups", "name")
}

// Guides and floor plans in the language asked for; without asking, in English (canonical since 0.3). What the owner wrote doesn't change.
func TestGuidesAndFloorPlansByLanguage(t *testing.T) {
	b := newBench(t)
	b.fill()
	var es, en, sin []struct {
		Device string
		Steps  []string
	}
	for q, d := range map[string]any{"?language=es": &es, "?language=en": &en, "": &sin} {
		b.good(req{method: "GET", rpath: prefix + "/devices/guides" + q, role: "viewer"}, d)
	}
	if !reflect.DeepEqual(en, sin) || len(es) == 0 || len(en) != len(es) {
		t.Fatal(len(es), len(en), len(sin))
	}
	for i := range es {
		if len(es[i].Steps) != len(en[i].Steps) {
			t.Errorf("%s: %d steps and %d", es[i].Device, len(es[i].Steps), len(en[i].Steps))
		}
		for j, p := range en[i].Steps {
			if p == "" || p == es[i].Steps[j] {
				t.Errorf("untranslated: %s", p)
			}
		}
	}
	svg := func(rpath string) string {
		w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "viewer"})
		if w.Code != 200 {
			t.Fatal(rpath, w.Code)
		}
		return w.Body.String()
	}
	for _, r := range []string{"/home/floorPlans", "/home/floorPlans/pb"} {
		a, z := svg(r), svg(r+"?language=en")
		if a != z || !strings.Contains(svg(r+"?language=es"), "CALLE ↓") || !strings.Contains(z, "STREET ↓") {
			t.Error(r)
		}
		for _, p := range []string{"CALLE", "fondo<", "entrada<", "muro con", "frente ", "Cuartos aproximados", "Rayado rojo", "Cuadros azules", "Escalera "} {
			if strings.Contains(z, p) {
				t.Errorf("%s: %q was left", r, p)
			}
		}
		if !strings.Contains(z, "Planta &lt;baja&gt;") || !strings.Contains(z, "Sala &amp; más") {
			t.Error("the names are the owner's", r)
		}
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/home/floorPlans?language=fr", role: "viewer"}); w.Code != 400 {
		t.Error(w.Code)
	}
}

// With the other services down or the device mute, every operation answers something the contract declares.
func TestCodesWithDownServices(t *testing.T) {
	device := fault.Device("The switch isn't responding: x").T("error.switch.not_answering", "reason", "x")
	busy := fault.Conflict("busy", "Another copy is in progress").T("error.switch.copy_busy")
	noPIN := fault.NotAvailable("executor", "No PIN is set on the executor: actions are disabled").T("error.executor.no_pin")
	blocked := fault.Blocked("Too many attempts: locked for %d min", 3).T("error.pin.blocked", "n", 3)
	noCollector := fault.NotAvailable("collector", "The EWC isn't configured").T("error.collector.ewc")
	for _, c := range []struct{ pin, rest, archive, collector error }{
		{pin: signing.ErrNoService, rest: signing.ErrNoService, archive: signing.ErrNoService, collector: signing.ErrNoService},
		{pin: signing.ErrNoResponse, rest: signing.ErrNoResponse, archive: signing.ErrNoResponse, collector: signing.ErrNoResponse},
		{pin: noPIN, rest: noPIN, archive: busy, collector: noCollector}, {pin: blocked, rest: device, archive: device, collector: noCollector}, {pin: nil, rest: device, archive: device, collector: noCollector},
	} {
		b := newBench(t)
		ids := b.fill()
		b.ej.mu.Lock()
		b.ej.err = func(rpath string) error {
			switch {
			case rpath == "/pin" || rpath == "/actions" && c.pin != nil:
				return c.pin
			case rpath == "/light": // its domain is Bambu's cloud: it gives no 423 nor 502
				return signing.ErrNoService
			}
			return c.rest
		}
		b.ej.mu.Unlock()
		b.re.err = c.collector
		failure := map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return nil, c.archive }}
		b.s.Backups = backups.New(t.TempDir(), b.op, b.bit, b.now, slog.New(slog.DiscardHandler), failure, failure)
		b.s.Actions.Refresh()
		for _, o := range all(t) {
			if o.id == "liveEvents" || o.id == "logout" {
				continue
			}
			p := req{method: o.rpath.Method, rpath: pathOf(o, ids), role: "admin", cab: map[string]string{"X-Pin": pin}}
			if o.rpath.Operation.RequestBody != nil {
				p.body = map[string]any{"action": "save", "on": true, "user": "u", "password": "c", "name": "x"}
				switch o.id {
				case "runAction":
					p.body = map[string]any{"action": "save"}
				case "bambuLight":
					p.body = map[string]any{"on": true}
				case "setSecret":
					p.body = map[string]any{"user": "u", "password": "c"}
				}
			}
			b.ask(p)
		}
		for _, r := range []string{"/backups/switch/compare?a=now&b=start", "/backups/switch/ports?backup=now&a=Gi0%2F1&b=Gi0%2F2", "/devices/replacement?old=" + ids["DVR"] + "&mac=" + mac(9), "/devices/replacement?old=" + ids["DVR"] + "&mac=" + mac(99)} {
			b.ask(req{method: "GET", rpath: prefix + r, role: "admin"})
		}
	}
}

// A MAC seen only behind a neighbor is not remembered: its time is the reading's, not 1970.
func TestAddressOfMacThatNotRemembers(t *testing.T) {
	b := newBench(t)
	b.fill()
	ago := 2 * time.Minute
	b.batch(reading.Switch, reading.SwitchData{VLANs: []int{}, ARP: map[string]string{mac(88): "192.0.2.88"}, Ports: []reading.Port{{Port: "Gi0/5", N: 5, State: "up", Duplex: "full",
		Neighbor: &reading.PortNeighbor{Name: "NORTE"}, MACs: []reading.MACPort{{MAC: mac(88), IP: "192.0.2.88"}}}}}, ago)
	if _, there := b.s.Series.SeenAll()[mac(88)]; there {
		t.Fatal("the test no longer works")
	}
	_, m := b.addresses()
	d := m["192.0.2.88"]
	if d.View == nil || d.Mac == nil || *d.Mac != mac(88) || b.now().Sub(*d.View) < ago-time.Second || b.now().Sub(*d.View) > ago+5*time.Second {
		t.Fatalf("%+v %v", d, d.View)
	}
}

// Whoever comes in halfway sees what is running, also the viewer and the wall, and nothing they shouldn't.
func TestThatRunsInSummary(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.s.Tasks = tasks.New(b.now, func(tasks.Task) {})
	view := func(role string) (r struct {
		Action *struct{ Action, Phase, Step, Who string }
		Tasks  []struct{ Task, Device, Name, Phase, Step, Who string }
	}, raw string) {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/home", role: role})
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, c := view("wall"); r.Action != nil || len(r.Tasks) != 0 || !strings.Contains(c, `"action":null`) || !strings.Contains(c, `"tasks":[]`) {
		t.Fatal(c)
	}
	v := b.s.Tasks.Start(tasks.Task{Class: tasks.Backup, Device: "switch", Name: "Switch", Who: "admin", Texts: texts.Texts{"name": texts.T("backup.device.switch")}})
	v.Step("reading")
	if w := b.ask(req{method: "POST", rpath: prefix + "/actions", role: "admin", body: map[string]any{"action": "vlan", "port": "Gi0/9", "value": "10"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	for _, role := range []string{"admin", "viewer", "wall"} {
		r, c := view(role)
		if r.Action == nil || r.Action.Who != "admin" || r.Action.Phase != "in_progress" || len(r.Tasks) != 1 || r.Tasks[0].Step != "reading" || r.Tasks[0].Who != "admin" {
			t.Errorf("%s: %s", role, c)
		}
		for _, no := range []string{pin, "192.0.2.9", `"valor"`, `"desde"`, `"pin"`} {
			if strings.Contains(c, no) {
				t.Errorf("%s sees %s", role, no)
			}
		}
	}
	v.Finish(nil, "saved x", texts.T("task.backup.saved", "backup", "x"))
	b.s.Actions.Wait()
	if r, c := view("wall"); r.Action != nil || len(r.Tasks) != 0 {
		t.Error(c)
	}
}

// Closing the app halfway through a backup doesn't cut it.
func TestCloseAppNotCutsBackup(t *testing.T) {
	b := newBench(t)
	continues, entered := make(chan struct{}), make(chan struct{})
	b.s.Tasks = tasks.New(b.now, func(tasks.Task) {})
	b.s.Backups = backups.New(t.TempDir(), b.op, b.bit, b.now, slog.New(slog.DiscardHandler), map[string]backups.Source{"switch": func(c context.Context) ([]byte, error) {
		close(entered)
		<-continues
		return []byte(cfg), c.Err()
	}}, nil)
	b.s.Backups.Tasks = b.s.Tasks
	c, closeFn := context.WithCancel(ctx)
	q := httptest.NewRequest("POST", "http://"+host+prefix+"/backups/switch", nil).WithContext(c)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie["admin"]})
	w, ready := httptest.NewRecorder(), make(chan struct{})
	go func() { b.h.ServeHTTP(w, q); close(ready) }()
	<-entered
	closeFn()
	if l := b.s.Tasks.Current(); len(l) != 1 || l[0].Who != "admin" {
		t.Errorf("%+v", l)
	}
	close(continues)
	<-ready
	l, err := b.s.Backups.List(ctx)
	if err != nil || len(l[0].Backups) != 1 || len(b.s.Tasks.Current()) != 0 {
		t.Fatalf("%+v %v %s", l, err, w.Body)
	}
}

// What a device says with its addresses is read only by whoever administers. And the wall doesn't get what was written on a port.
func TestWhoReadsThat(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.err = func(string) error {
		return fault.Device("The switch isn't responding: 192.0.2.2 timeout").T("error.switch.not_answering", "reason", "192.0.2.2 timeout")
	}
	b.ej.mu.Unlock()
	b.s.Actions.Refresh()
	for role, ve := range map[string]bool{"admin": true, "viewer": false, "wall": false} {
		w := b.ask(req{method: "GET", rpath: prefix + "/actions", role: role})
		if w.Code != 502 || strings.Contains(w.Body.String(), "192.0.2.2") != ve {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	b.ej.err = nil
	b.ej.mu.Unlock()
	de := func(action, before, after, phase string) orders.State {
		e := orders.State{ID: "0197a000-0000-7000-8000-000000000008", Action: action, Phase: phase, Before: &before, After: &after, Detail: before + " → " + after,
			Texts: texts.Texts{"detail": texts.T("action.change_value", "before", before, "after", after)}}
		return e
	}
	for _, c := range []struct {
		e   orders.State
		ve  bool
		det string
	}{{e: de("description", "uno", "secret", "done"), ve: false, det: ""}, {e: de("vlan", "uno", "secret", "done"), ve: false, det: ""}, {e: de("description", "uno", "secret", "failed"), ve: false, det: ""}, {e: de("off", "up", "secret", "done"), ve: true, det: "up → secret"}} {
		j, _ := json.Marshal(b.s.WallAction(c.e))
		if strings.Contains(string(j), "secret") != c.ve {
			t.Errorf("%s", j)
		}
		if j, _ := json.Marshal(b.s.Action(c.e)); !strings.Contains(string(j), "secret") {
			t.Error("to the viewer and the admin, yes", string(j))
		}
	}
	for role, ve := range map[string]bool{"viewer": true, "wall": false} {
		c, end := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefix+"/events", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.center.PublishFor("action", b.s.Action(de("vlan", "uno", "secret", "done")), b.s.WallAction(de("vlan", "uno", "secret", "done")))
			time.Sleep(200 * time.Millisecond)
			end()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: action") || strings.Contains(s, "secret") != ve {
			t.Errorf("%s: %s", role, s)
		}
	}
}

// Mutation in operations.go: the wall asking for the state of a description action doesn't see the values; the admin does.
func TestActionStateToWall(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct{ Id string }
	w := b.ask(req{method: "POST", rpath: prefix + "/actions", role: "admin", body: map[string]any{"action": "description", "port": "Gi0/9", "value": "secreta"}, cab: map[string]string{"X-Pin": pin}})
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &e) != nil {
		t.Fatal(w.Code, w.Body)
	}
	b.s.Actions.Wait()
	for role, ve := range map[string]bool{"admin": true, "wall": false} { // the fake executor answers «off» as what was left
		w := b.ask(req{method: "GET", rpath: prefix + "/actions/" + e.Id, role: role})
		if w.Code != 200 || strings.Contains(w.Body.String(), `"after":"off"`) != ve {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
}

// Mutation in gateway.go: a body over 64 KB is rejected in the core (outside there is only Caddy, which allows more).
func TestBodyLargeVery(t *testing.T) {
	b := newBench(t)
	w := b.ask(req{method: "POST", rpath: prefix + "/devices", role: "admin", body: `{"x":"` + strings.Repeat("a", 64<<10) + `"}`})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "too_large") {
		t.Fatal(w.Code, w.Body)
	}
}

// B9: a source's error carries the collector's addresses and users. In full, only to the admin; to the viewer and the wall, the
// public text. The same in GET /settings/sources and in the `source` event.
func TestErrorOfPublicSource(t *testing.T) {
	b := newBench(t)
	raw := "snmp 192.0.2.2 usuario monitor: timeout"
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Error: raw}); err != nil {
		t.Fatal(err)
	}
	for role, ve := range map[string]bool{"admin": true, "viewer": false, "wall": false} {
		w := b.ask(req{method: "GET", rpath: prefix + "/settings/sources", role: role})
		if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.2") != ve || !strings.Contains(w.Body.String(), `"error":"`) {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
	for role, ve := range map[string]bool{"admin": true, "viewer": false, "wall": false} {
		c, end := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefix+"/events", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.s.PublishSource(live.Source{ID: "switch", State: "down", Error: &raw, EveryS: 60})
			time.Sleep(200 * time.Millisecond)
			end()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: source") || strings.Contains(s, "192.0.2.2") != ve {
			t.Errorf("event to %s: %s", role, s)
		}
	}
}

// The wall no longer reads the computers (system, services and patches).
func TestWallWithoutComputers(t *testing.T) {
	b := newBench(t)
	for role, k := range map[string]int{"admin": 200, "viewer": 200, "wall": 403} {
		if w := b.ask(req{method: "GET", rpath: prefix + "/devices/computers", role: role}); w.Code != k {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
}

// B13: power brings its gaps (here, everything: there are no readings).
func TestPowerSaysTheirGaps(t *testing.T) {
	b := newBench(t)
	var e api.Power
	b.good(req{method: "GET", rpath: prefix + "/operations/power", role: "viewer"}, &e)
	if e.Gaps == nil || len(*e.Gaps) != 1 || e.Hours != 0 {
		t.Fatalf("%+v", e)
	}
}

// Changing the stream of a device with a video password without a PIN leaves it «missing»; with a good PIN it stays; with a bad one
// nothing changes.
func TestEditCameraWithoutPinRemovesSecret(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	id := ids["DVR"]
	edit := func(pin string) (int, api.Device) {
		b.good(req{method: "PUT", rpath: prefix + "/devices/" + id + "/secret", role: "admin", body: map[string]any{"user": "u", "password": "c"}}, nil)
		var e api.Device
		b.good(req{method: "GET", rpath: prefix + "/devices/" + id, role: "admin"}, &e)
		fl := []map[string]any{}
		for _, f := range e.Streams {
			c := 2
			if f.Channel != nil && *f.Channel == 2 {
				c = 3
			}
			fl = append(fl, map[string]any{"type": f.Type, "channel": c, "secret": f.Secret})
		}
		q := req{method: "PATCH", rpath: prefix + "/devices/" + id, role: "admin", body: map[string]any{"revision": e.Revision, "changes": map[string]any{"name": e.Name, "type": e.Type, "streams": fl}}}
		if pin != "" {
			q.cab = map[string]string{"X-Pin": pin}
		}
		w := b.ask(q)
		b.good(req{method: "GET", rpath: prefix + "/devices/" + id, role: "admin"}, &e)
		return w.Code, e
	}
	if k, e := edit(""); k != 200 || e.Streams[0].Secret != "missing" {
		t.Fatal("without PIN:", k, e.Streams)
	}
	if k, e := edit(pin); k != 200 || e.Streams[0].Secret != "set" {
		t.Fatal("with PIN:", k, e.Streams)
	}
	if k, e := edit("000000"); k == 200 || e.Streams[0].Secret != "set" { // without changing anything
		t.Fatal("bad PIN:", k, e.Streams)
	}
}

// Minor: logging in with a valid cookie closes that cookie's session: two don't stay open for the same device.
func TestLoginPreviousCloses(t *testing.T) {
	b := newBench(t)
	old := b.cookie["viewer"]
	w := b.ask(req{method: "POST", rpath: prefix + "/session", role: "viewer", body: map[string]any{"user": "viewer", "password": keyName}})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if _, err := b.s.Sessions.Validate(ctx, old); err == nil {
		t.Fatal("the previous one is still open")
	}
}

// If a CONFIG_I was dropped by its per-minute limit in the last 24 h, Health says so.
func TestHealthWarnsLimitOfConfig(t *testing.T) {
	b := newBench(t)
	there := func() bool {
		b.passes(31 * time.Second) // what was remembered
		w := b.ask(req{method: "GET", rpath: prefix + "/operations/health", role: "viewer"})
		return strings.Contains(w.Body.String(), `"rule":"config_capped"`)
	}
	if there() {
		t.Fatal("without a limit it doesn't warn")
	}
	b.batch(reading.Syslog, reading.SyslogData{Saved: 1, ConfigCapped: b.now().Unix() - 60}, 0)
	if !there() {
		t.Fatal("it didn't warn")
	}
}

// The printer's notices and errors travel with their keys, so a Spanish screen reads «Aviso HMS_…» (0.4 real-services run).
func TestBambuErrorsHaveTexts(t *testing.T) {
	b := newBench(t)
	b.fill()
	j, _ := json.Marshal(reading.BambuData{Online: true, State: "printing", AMS: []reading.Tray{}, Errors: []string{"Error 0300-400C", "Warning HMS_0700_2000_0002_0001"}})
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now().UTC(), EveryS: 60, Data: j}); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Errors []string
		Texts  map[string]struct {
			Key  string
			Data map[string]any
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/devices/bambu", role: "wall"}, &d)
	if len(d.Errors) != 2 || d.Texts["errors.0"].Key != "bambu.error" || d.Texts["errors.1"].Key != "bambu.hms" || d.Texts["errors.1"].Data["code"] != "HMS_0700_2000_0002_0001" {
		t.Fatalf("%+v", d)
	}
}
