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

// ejecutorFalso verifica un PIN y acepta acciones.
type fakeExecutor struct {
	mu          sync.Mutex
	down        bool
	err         func(rpath string) error // lo que falla
	mute        bool                     // a las lecturas no contesta: el switch no responde
	pins        int
	wifi        *executor.Blocks // nulo: no configurado
	requested   []string
	plan        orders.Plan                          // el último que aceptó
	others      []string                             // los demás switches a los que escribe
	permissions []orders.Permission                  // los que dio
	ends        func(orders.Plan, *orders.PlanState) // cómo termina; nula: sigue en curso
	notices     map[string]string                    // puertos del principal con aviso: programarlos pide confirmar
	pinned      string                               // el PIN del primer arranque (0.1)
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
			return fault.NoSession("pin", "PIN incorrecto").T("error.pin.incorrecto")
		}
		return nil
	}
	if x, is := data.(orders.PIN); is && rpath == "/pin/fijar" {
		if e.pinned != "" { // como el de verdad: con PIN puesto no se cambia por aquí
			return fault.Conflict("pin_puesto", "Ya hay PIN: no se cambia desde el asistente").T("error.pin.puesto")
		}
		e.pinned = x.PIN
		return nil
	}
	switch x := data.(type) {
	case orders.PIN:
		return bad(x.PIN)
	case orders.Action:
		if x.Action == "apagar" && !x.Confirmed && x.Port != nil && *x.Port == "Gi0/11" {
			return fault.ConfirmMissing("se corta internet").T("error.accion.confirmar", "aviso", "se corta internet")
		}
		if err := bad(x.PIN); err != nil {
			return err
		}
		*destination.(*orders.State) = orders.State{ID: x.ID, Switch: x.Switch, Action: x.Action, Port: x.Port, Phase: orders.InProgress, Start: time.Now().UTC()}
		return nil
	}
	if x, is := data.(orders.NewPermission); is {
		if a, there := e.notices[x.Port]; there && !x.Confirmed {
			return fault.ConfirmMissing("%s", a).T("error.accion.confirmar", "aviso", a)
		}
		if err := bad(x.PIN); err != nil {
			return err
		}
		x.Created = time.Now().UTC()
		e.permissions = append(e.permissions, x.Permission)
		*destination.(*orders.Permission) = x.Permission
		return nil
	}
	if x, is := data.(orders.Plan); is {
		if err := bad(x.PIN); err != nil {
			return err
		}
		e.plan = x
		*destination.(*orders.PlanState) = orders.PlanState{ID: x.ID, Port: x.Port, Phase: orders.InProgress, Step: "aplicando", LastsS: 30, Start: time.Now().UTC()}
		return nil
	}
	if strings.HasSuffix(rpath, "?switch=sotano") {
		switch d := destination.(type) {
		case *[]orders.Available:
			*d = []orders.Available{{Actions: []string{"guardar"}}, {Port: txt("Gi0/9"), Actions: []string{"apagar"}}, {Port: txt("Gi0/24"), Actions: []string{}, Warning: txt("Enlace con principal.casa")}}
		case *map[string]orders.Protected:
			*d = map[string]orders.Protected{"Gi0/24": {Blocks: []string{"apagar"}, Warning: "Enlace con principal.casa", Link: "principal.casa"}}
		}
		return nil
	}
	switch d := destination.(type) {
	case *[]string: // GET /switches
		*d = append([]string{"switch"}, e.others...)
	case *orders.PlanState:
		*d = orders.PlanState{ID: e.plan.ID, Port: e.plan.Port, Phase: orders.InProgress, Step: "aplicando"}
		if e.ends != nil {
			e.ends(e.plan, d)
		}
	case *[]orders.Available:
		*d = []orders.Available{{Actions: []string{"guardar"}}, {Port: txt("Gi0/9"), Actions: []string{"apagar"}, Schedulable: []string{"apagar", "bounce"}}}
		for p, a := range e.notices {
			*d = append(*d, orders.Available{Port: txt(p), Actions: []string{"apagar"}, Schedulable: []string{"apagar", "bounce"}, Warning: txt(a)})
		}
	case *map[string]orders.Protected:
		*d = map[string]orders.Protected{"Gi0/13": {Blocks: []string{"apagar"}, Warning: "x"}}
	case *orders.State:
		*d = orders.State{ID: rpath[len("/acciones/"):], Action: "apagar", Phase: orders.Done, After: txt("apagado")}
	}
	return nil
}

type fakeCollector struct {
	requested  []string
	err        error
	connectors []collector.ConnectorState
	test       home.Result // lo que contesta POST /camaras/probar
	wsd        wsd.Result  // lo que contesta descubrir
	testedOne  []home.Test
	// 0.2, los bloques
	legacy        map[string]map[string]any
	assigned      map[string]bool
	secrets       []map[string]*string // lo que se le mandó a PUT /conectores/secretos
	connectorTest collector.Test
	tested        []map[string]any // lo que se le mandó a POST /conectores/{id}/probar
}

func (r *fakeCollector) Request(_ context.Context, m, rpath string, data, destination any) error {
	r.requested = append(r.requested, m+" "+rpath)
	if r.err != nil {
		return r.err
	}
	if d, is := destination.(*[]byte); is {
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
	if c, is := data.(map[string]any); is && strings.HasSuffix(rpath, "/probar") && strings.HasPrefix(rpath, "/conectores/") {
		r.tested = append(r.tested, c)
	}
	if c, is := data.(map[string]*string); is && rpath == "/conectores/secretos" {
		r.secrets = append(r.secrets, c)
		if r.assigned == nil {
			r.assigned = map[string]bool{}
		}
		for n, v := range c {
			r.assigned[n] = v != nil
		}
	}
	if d, is := destination.(*[]collector.ConnectorState); is {
		*d = r.connectors
	}
	if d, is := destination.(*wsd.Result); is {
		*d = r.wsd
	}
	if d, is := destination.(*home.Result); is {
		r.testedOne = append(r.testedOne, data.(home.Test))
		*d = r.test
	}
	return nil
}

const cfg = "version 15.2\nhostname SW\nenable secret 9 abc\ninterface GigabitEthernet0/1\n description a\ninterface GigabitEthernet0/2\n description b\nend\n"

type bench struct {
	t         *testing.T
	settings  string // carpeta de ajustes.json (0.1)
	s         *Server
	h         http.Handler
	eg        *fakeExecutor
	re        *fakeCollector
	bit       *auditlog.AuditLog
	cookie    map[string]string // rol → cookie
	wall      string
	v         *live.LiveHub
	center    *events.Center
	mu        sync.Mutex
	skew      time.Duration
	idle      time.Time // con él, el reloj no corre (solo con pasa)
	withLimit bool
	op        *db.Base
	agents    string   // la carpeta del archivo del host
	data      string   // la del núcleo
	changes   []string // las marcas de cambio que avisó vivo (resumen, internet…)
}

func (b *bench) now() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.idle.IsZero() {
		return b.idle.Add(b.skew)
	}
	return time.Now().Add(b.skew)
}

// parar el reloj del banco donde va.
func (b *bench) stop() { b.mu.Lock(); b.idle = time.Now(); b.mu.Unlock() }

func newBench(t *testing.T) *bench {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	d := t.TempDir()
	b := &bench{t: t, eg: &fakeExecutor{}, re: &fakeCollector{}, cookie: map[string]string{}}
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
	b.bit = auditlog.New(op, filepath.Join(d, "ancla"), b.now)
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
	b.s, err = New(Config{Hosts: []string{host, "192.0.2.61"}, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Timezone: time.UTC, Syslog: filepath.Join(d, "syslog"), Version: "prueba", Commit: "abc", Now: b.now, Data: d, Notices: filepath.Join(d, "avisos"), CA: filepath.Join(d, "ca.der"), Settings: filepath.Join(d, "ajustes")}, log)
	b.settings = filepath.Join(d, "ajustes")
	os.MkdirAll(b.settings, 0o750)
	b.data = d
	if err != nil {
		t.Fatal(err)
	}
	c, end := context.WithCancel(ctx)
	ac := actions.New(c, b.eg, op, b.bit, b.now, log, func(orders.State) {})
	t.Cleanup(func() { end(); ac.Wait() })
	b.s.Sessions, b.s.Book, b.s.Inventory, b.s.Series, b.s.LiveHub, b.s.Events, b.s.Actions, b.s.Collector, b.s.OUI = ses, b.bit, inv, his, b.v, b.center, ac, b.re, oui.New("")
	b.s.Backups = backups.New(filepath.Join(d, "respaldos"), op, b.bit, b.now, log,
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
	agentsFolder := filepath.Join(d, "agentes")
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
	if b.s.First, err = firstrun.Open(d, b.now, true); err != nil { // con admin: el asistente ya no existe
		t.Fatal(err)
	}
	ac.Refresh()
	if b.h, err = b.s.Handler(); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{sessions.Admin, sessions.Viewer} {
		p := keyName
		if _, err := ses.Create(ctx, sessions.Data{User: u, Name: u, Role: u, Password: &p}, "prueba", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		_, g, err := ses.Login(ctx, u, keyName, "192.0.2.9", "prueba")
		if err != nil {
			t.Fatal(err)
		}
		b.cookie[u] = g
	}
	_, b.wall, err = ses.CreateKey(ctx, "Sala", "", "prueba", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, b.cookie[sessions.Wall], err = ses.WallLogin(ctx, b.wall, "192.0.2.10", "prueba"); err != nil {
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
		if t, is := p.body.(string); is {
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
	return slices.ContainsFunc(all(t), func(or operations) bool {
		return or.rpath.Method == method && or.rpath.Path == strings.Join(parts, "/")
	})
}

// de toda operación: la forma, la sesión, el permiso, el ritmo y un error propio (contrato/README.md).
var fromAll = []int{400, 401, 403, 429, 500}

// revisarCodigo: lo que contesta cada operación está declarado en el contrato.
func (b *bench) reviewCode(q *http.Request, code int) {
	b.t.Helper()
	parts := strings.Split(strings.TrimPrefix(q.URL.EscapedPath(), prefix), "/")
	for _, or := range all(b.t) {
		l := strings.Split(or.rpath.Path, "/")
		equal := or.rpath.Method == q.Method && len(l) == len(parts)
		for i := 0; equal && i < len(l); i++ {
			equal = strings.HasPrefix(l[i], "{") || l[i] == parts[i]
		}
		if !equal || strings.Contains(or.rpath.Path, "{") && exact(b.t, q.Method, parts) {
			continue
		}
		if slices.Contains(fromAll, code) || or.rpath.Operation.Responses.Status(code) != nil {
			return
		}
		b.t.Errorf("%s %s contestó %d y el contrato no lo dice", or.id, q.URL.Path, code)
		return
	}
}

func fromJSON(x map[string]any) (t texts.Texts) {
	j, _ := json.Marshal(x)
	_ = json.Unmarshal(j, &t)
	return
}

// revisarTextos: los de toda respuesta están en el catálogo, cumplen sus tipos y dicen lo mismo que su campo; y todo error lleva el suyo.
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
			for _, and := range x {
				view(and)
			}
		case map[string]any:
			l, _ := x["textos"].(map[string]any)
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
				switch is := x[field].(type) {
				case string:
					err = catalog.Same(fromJSON(l), map[string]string{field: is})
				case []any:
					if i, e := strconv.Atoi(k[len(field)+1:]); e != nil || i >= len(is) || !catalog.Says(is[i].(string), t) {
						err = fmt.Errorf("%v", is)
					}
				default:
					err = errors.New("sin su campo")
				}
				if err != nil {
					b.t.Errorf("textos.%s: %v", k, err)
				}
			}
			for k, and := range x {
				if k != "textos" {
					view(and)
				}
			}
		}
	}
	view(x)
	if m, _ := x.(map[string]any); w.Code >= 400 && m["textos"] == nil {
		b.t.Errorf("error sin textos: %d %s", w.Code, w.Body)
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
		return "sin formato"
	}
	return e.Code
}

// llenar deja datos de todo para que cada lectura tenga qué contestar. Devuelve ids útiles.
func (b *bench) fill() map[string]string {
	b.t.Helper()
	if err := b.s.Inventory.Import(ctx, inventory.Actor{Who: "p", Since: "127.0.0.1"}, inventory.Import{
		Network: inventory.Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: inventory.Diagram{ID: "principal", Title: "x", Nodes: []inventory.Node{}, Groups: []inventory.Group{}},
		Floors: []inventory.Floor{{ID: "pb", Title: "Planta <baja>", HeightCm: 260, Walls: [][]float64{{0, 0, 800, 0, 800, 1000}}, Rooms: []inventory.Room{{Name: "Sala & más", Width: 10, Background: 10, Color: "#dbeafe", Points: [][]float64{{0, 0}, {10, 0}, {10, 10}, {5, 12}, {0, 10}}}, {Name: "Patio", Color: "\"><script>", Width: 300, Background: 300, Note: "sin <techo>"}}, Drawing: inventory.Drawing{Stairs: [][]float64{{0, 0}, {5, 0}, {5, 5}}, NameStairs: "a", In: [][]float64{{1, 2}, {3, 2}}}}}}); err != nil {
		b.t.Fatal(err)
	}
	r := map[string]string{}
	enroll := func(name, typ string, n int, extra map[string]any) {
		c := map[string]any{"nombre": name, "tipo": typ, "macs": []string{mac(n)}, "lugar": map[string]any{"piso": "pb", "x": 10 * n, "y": 20, "angulo": nil, "etiqueta": nil}}
		for k, v := range extra {
			c[k] = v
		}
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: c}, &e)
		r[name] = e.Id
	}
	role := func(ap any, presence bool, rule any) map[string]any {
		return map[string]any{"rolRed": map[string]any{"emisorSyslog": false, "presencia": presence, "puntoFijo": !presence, "ap": ap, "regla": rule}}
	}
	enroll("Switch", "switch", 2, role(nil, false, "switch"))
	enroll("AP Norte", "ap", 4, role("Norte", false, nil))
	enroll("Teléfono", "telefono", 1, role(nil, true, nil))
	enroll("PC", "computadora", 5, role(nil, false, "computadora"))
	enroll("HP", "impresora", 6, role(nil, false, "impresora"))
	enroll("3D", "impresora3d", 7, nil)
	enroll("Router", "router", 8, nil)
	enroll("DVR", "dvr", 9, map[string]any{"flujos": []any{map[string]any{"tipo": "dahua", "canal": 1, "secreto": "falta"}, map[string]any{"tipo": "dahua", "canal": 2, "secreto": "falta"}}})
	n := func(v int64) *int64 { return &v }
	f := func(v float64) *float64 { return &v }
	k, yes := func(v int) *int { return &v }, true
	batch := func(source string, d any, ago time.Duration) {
		j, _ := json.Marshal(d)
		if _, err := b.v.Receive(ctx, reading.Batch{Source: source, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
			b.t.Fatal(source, err)
		}
	}
	for _, ago := range []time.Duration{2 * time.Minute, time.Minute, 0} {
		batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), IP: "192.0.2.100", AP: "Norte", SSID: "red", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30, Mbps: 300},
			{MAC: mac(40), AP: "Norte", SSID: "red", Band: "2.4 GHz", Channel: 6, RSSI: -70}}, APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Model: "EJ", Radios: []reading.Radio{{Band: "5 GHz", Channel: k(36), On: true, ChannelUse: k(10), Stations: k(1)}, {Band: "2.4 GHz"}}}}}, ago)
		p := reading.Port{Port: "Gi0/9", N: 9, Description: "DVR", State: "arriba", Mbps: 100, Duplex: "full", VLAN: k(1), InBps: n(1000), OutBps: n(2000), Errors: n(0), Discards: n(0), Seconds: 60,
			PoE: &reading.PoE{State: "entregando", Class: 4, Watts: 9.5}, MACs: []reading.MACPort{{MAC: mac(9), IP: "192.0.2.10"}}, ChangeAgoS: n(5)}
		q := p
		q.Port, q.N, q.Neighbor, q.MACs = "Gi0/5", 5, &reading.CDPNeighbor{Name: "NORTE"}, []reading.MACPort{}
		z := p
		z.Port, z.N, z.MACs = "Gi0/13", 13, []reading.MACPort{{MAC: mac(8)}, {MAC: mac(5), IP: "192.0.2.69"}}
		batch(reading.Switch, reading.SwitchData{Temperature: f(50), CPU: f(20), PoEUsedW: f(38), PoEBudgetW: f(240), OnS: n(1000), STPChanges: n(1), VLANs: []int{1}, Ports: []reading.Port{z, q, p}, ARP: map[string]string{mac(9): "192.0.2.10"}}, ago)
		batch(reading.Internet, reading.InternetData{Online: true, Modem: true, LatencyMs: f(12), LossPct: f(0)}, ago)
	}
	batch(reading.Neighbors, []reading.Neighbor{{MAC: mac(50), SSID: "ajena", RSSI: -60, AP: "Norte", Band: "2.4 GHz", Channel: 6}}, 0)
	batch(reading.Speed, reading.SpeedData{DownloadMbps: 95, UploadMbps: 90}, 0)
	batch(reading.Usage, reading.UsageData{DownloadBps: 1e6, UploadBps: 2e5}, 0)
	batch(reading.PC, reading.PCData{MAC: mac(5), CPU: f(2), RAM: f(20), Disk: f(5), OnH: f(5), SSH: &yes, Read: b.now().UTC()}, 0)
	batch(reading.Printer, reading.PrinterData{Versions: []reading.Version{{IP: "192.0.2.6", Version: "1", Source: "ipp", Read: b.now()}}, IP: "192.0.2.76", State: "lista", Inks: []reading.Ink{{Color: "negro", Percentage: k(80)}, {Color: "cian"}}}, 0)
	batch(reading.Bambu, reading.BambuData{Online: true, State: "imprimiendo", Progress: f(42), Cover: true, Light: &yes, AMS: []reading.Tray{{Tray: 1, Material: "PLA", Color: "#ff0000", Active: true}}, Errors: []string{}, Nozzle: &reading.Temperature{Current: 1, Target: 2}}, 0)
	batch(reading.Host, reading.HostData{Versions: []reading.Version{{Version: "6.6", Source: "sistema", Read: b.now()}}, Temperature: new(50.0), DiskPct: 10, RAMPct: 20, Load: .5, OnH: 3}, 0)
	batch(reading.Cameras, []reading.CameraData{{Stream: r["DVR"] + "-1", OK: true, Codec: "h264"}, {Stream: r["DVR"] + "-2"}}, 0)
	batch(reading.Probes, []reading.Probe{{Device: r["Switch"], OK: true, LatencyMs: f(1)}, {Device: r["HP"], OK: true}, {Device: r["Router"], OK: true}}, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		b.t.Fatal(err)
	}
	var e struct{ Backup struct{ Id string } }
	b.good(req{method: "POST", rpath: "/api/v1/respaldos/switch", role: "admin"}, &e)
	r["respaldo"] = e.Backup.Id
	var a struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/acciones", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9"}, cab: map[string]string{"X-Pin": pin}}, &a)
	r["accion"] = a.Id
	b.s.Actions.Wait()
	if c, x := b.background("pb", pngWithMetadata(b.t)); c != 200 { // 0.2: que el fondo de pb tenga qué contestar
		b.t.Fatal(c, x)
	}
	return r
}

// rutaDe pone ids reales en una ruta del contrato.
func pathOf(or operations, ids map[string]string) string {
	p := map[string]string{"equipo": ids["DVR"], "piso": "pb", "diagrama": "principal", "puerto": "Gi0%2F9", "clave": "sw.cpu", "respaldo": ids["respaldo"], "accion": ids["accion"], "camara": ids["DVR"] + "-1",
		"enlace": "x", "usuario": "x", "sesion": "x", "llave": "x", "revision": "x", "mes": "2026-11", "cambio": ids["accion"]}
	if strings.HasPrefix(or.rpath.Path, "/respaldos") {
		p["equipo"] = "switch"
	}
	if or.id == "expediente" || or.id == "presenciaLinea" {
		p["equipo"] = ids["Teléfono"]
	}
	r := or.rpath.Path
	for k, v := range p {
		if v == "" {
			v = "x"
		}
		r = strings.ReplaceAll(r, "{"+k+"}", v)
	}
	r = strings.ReplaceAll(r, "{mac}", mac(40))
	q := url.Values{}
	for _, x := range or.rpath.Operation.Parameters {
		if x.Value.In == "query" && x.Value.Required {
			q.Set(x.Value.Name, map[string]string{"q": "02:00", "viejo": ids["DVR"], "mac": mac(40), "cuando": time.Now().UTC().Format(time.RFC3339), "a": ids["respaldo"], "b": ids["respaldo"], "confirmo": "si", "respaldo": ids["respaldo"]}[x.Value.Name])
		}
	}
	if or.id == "compararPuertos" {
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
	for _, or := range ops {
		r = append(r, or)
	}
	sort.Slice(r, func(i, j int) bool { return r[i].id < r[j].id })
	return r
}

// Cada operación × cada rol, sacado del contrato: nadie pasa por omisión.
func TestMatrixOfRoles(t *testing.T) {
	b := newBench(t)
	ops := all(t)
	if len(ops) < 90 {
		t.Fatal(len(ops))
	}
	ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
	n := 0
	for _, or := range ops {
		for _, role := range []string{"", sessions.Viewer, sessions.Wall, sessions.Admin} {
			if or.id == "eventosVivos" && slices.Contains(or.roles, role) {
				continue // abierto para siempre: tiene su prueba
			}
			if or.id == "salir" && role != "" {
				continue // cerraría la sesión de la matriz: tiene su prueba
			}
			w := b.ask(req{method: or.rpath.Method, rpath: pathOf(or, ids), role: role})
			n++
			allowed := slices.Contains(or.roles, public) || slices.Contains(or.roles, role)
			c := code(w)
			switch {
			case allowed && (c == "sin_sesion" || c == "sin_permiso"):
				t.Errorf("%s como %q: %d %s", or.id, role, w.Code, c)
			case allowed && or.pin && (w.Code != 401 || c != "pin"):
				t.Errorf("%s sin PIN: %d %s", or.id, w.Code, c)
			case !allowed && role == "" && (w.Code != 401 || c != "sin_sesion"):
				t.Errorf("%s sin sesión: %d %s", or.id, w.Code, c)
			case !allowed && role != "" && (w.Code != 403 || c != "sin_permiso"):
				t.Errorf("%s como %s: %d %s", or.id, role, w.Code, c)
			}
			if w.Code >= 500 && w.Code != 503 {
				t.Errorf("%s como %q: %d %s", or.id, role, w.Code, w.Body)
			}
		}
	}
	if n < 350 || b.eg.pins != 0 {
		t.Fatal(n, b.eg.pins)
	}
}

// Ninguna lectura de la API espera a un aparato: con el switch mudo contestan todas.
func TestNoneReadingWaitToADevice(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	b.eg.mu.Lock()
	b.eg.mute = true
	b.eg.mu.Unlock()
	go b.s.Actions.Refresh() // y alguien ya está preguntando
	n := 0
	for _, or := range all(t) {
		b.mu.Lock()
		b.skew += 3 * time.Minute // nada de lo recordado sirve ya
		b.mu.Unlock()
		// el flujo queda abierto; la portada de la impresora se baja al pedirla
		if or.rpath.Method != "GET" || or.id == "eventosVivos" || or.id == "portadaBambu" {
			continue
		}
		n++
		ini := time.Now()
		w := b.ask(req{method: "GET", rpath: pathOf(or, ids), role: "admin", cab: map[string]string{"X-Pin": pin}})
		if d := time.Since(ini); d > 2*time.Second {
			t.Errorf("%s tardó %v (%d)", or.id, d.Round(time.Millisecond), w.Code)
		}
	}
	if n < 40 {
		t.Fatal(n)
	}
	var p struct {
		Port struct{ Protected *struct{ Blocks []string } }
	}
	b.good(req{method: "GET", rpath: prefix + "/red/switch/puertos/Gi0%2F13", role: "lector"}, &p)
	if p.Port.Protected == nil {
		t.Error("un puerto protegido no deja de verse protegido porque el switch no conteste")
	}
}

// El lector y la pared no pueden cambiar nada, aunque manden un cuerpo perfecto y el PIN.
func TestViewerNotChangesNothing(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	before := b.snapshot()
	for _, or := range all(t) {
		if or.rpath.Method == "GET" || slices.Contains(or.roles, public) || slices.Contains(or.roles, sessions.Viewer) {
			continue
		}
		for _, role := range []string{sessions.Viewer, sessions.Wall} {
			w := b.ask(req{method: or.rpath.Method, rpath: pathOf(or, ids), role: role, body: map[string]any{"nombre": "x", "tipo": "tv", "accion": "guardar"}, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 403 {
				t.Errorf("%s como %s: %d", or.id, role, w.Code)
			}
		}
	}
	if d := b.snapshot(); d != before {
		t.Fatal("algo cambió")
	}
}

func (b *bench) snapshot() string {
	j, _ := json.Marshal(b.s.Inventory.Snapshot())
	p, _ := b.bit.Page(ctx, 0, 1)
	k, _ := json.Marshal(p)
	return string(j) + string(k)
}

// conforme: la respuesta tiene la forma exacta del contrato.
func (b *bench) as(or operations, rpath string, w *httptest.ResponseRecorder) {
	b.t.Helper()
	q := httptest.NewRequest("GET", "http://"+host+rpath, nil)
	if err := openapi3filter.ValidateResponse(ctx, &openapi3filter.ResponseValidationInput{RequestValidationInput: &openapi3filter.RequestValidationInput{Request: q, Route: or.rpath}, Status: 200, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true, ExcludeResponseBody: !strings.Contains(w.Header().Get("Content-Type"), "json") || strings.Contains(w.Header().Get("Content-Type"), "ndjson")}}); err != nil {
		b.t.Errorf("%s: %.600v", or.id, err)
	}
}

// Cada lectura contesta 200 con la forma exacta del contrato.
func TestResponsesPassContract(t *testing.T) {
	b := newBench(t)
	for _, empty := range []bool{true, false} {
		ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
		if !empty {
			ids = b.fill()
		}
		n := 0
		for _, or := range all(t) {
			if or.rpath.Method != "GET" || or.id == "eventosVivos" {
				continue
			}
			role := "admin"
			if !slices.Contains(or.roles, role) { // lo de la pared
				role = or.roles[0]
			}
			w := b.ask(req{method: "GET", rpath: pathOf(or, ids), role: role, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 200 {
				if !empty && or.id != "planEstado" && or.id != "simulacro" && or.id != "reporte" && or.id != "corridasProgramada" && or.id != "simularProgramada" && or.id != "cambioBloqueoWifi" && or.id != "agente" { // piden un plan y un puerto de la configuración: planes_test.go
					t.Errorf("%s: %d %s", or.id, w.Code, w.Body)
				}
				if empty && w.Code != 404 && w.Code != 400 && w.Code != 503 && w.Code != 409 {
					t.Errorf("%s vacío: %d %s", or.id, w.Code, w.Body)
				}
				continue
			}
			n++
			b.as(or, pathOf(or, ids), w)
			if or.id != "acerca" && strings.Contains(w.Body.String(), pin) {
				t.Errorf("%s: salió el PIN", or.id)
			}
		}
		if n < 30 {
			t.Fatal(n)
		}
	}
}

func TestLoginAndLogout(t *testing.T) {
	b := newBench(t)
	w := b.ask(req{method: "POST", rpath: prefix + "/sesion", body: map[string]string{"usuario": "admin", "contrasena": keyName}})
	g := w.Result().Cookies()
	if w.Code != 200 || len(g) != 1 || g[0].Name != "__Host-tonatiuh" || !g[0].Secure || !g[0].HttpOnly || g[0].SameSite != http.SameSiteStrictMode || g[0].Path != "/" || g[0].Domain != "" {
		t.Fatal(w.Code, g)
	}
	if strings.Contains(w.Body.String(), g[0].Value) {
		t.Fatal("el secreto salió en el cuerpo")
	}
	b.cookie["yo"] = g[0].Value
	b.good(req{method: "GET", rpath: prefix + "/sesion", role: "yo"}, nil)
	w = b.ask(req{method: "DELETE", rpath: prefix + "/sesion", role: "yo"})
	if c := w.Result().Cookies(); w.Code != 204 || c[0].MaxAge >= 0 {
		t.Fatal(w.Code, c)
	}
	if w = b.ask(req{method: "GET", rpath: prefix + "/sesion", role: "yo"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for i := range 6 {
		w = b.ask(req{method: "POST", rpath: prefix + "/sesion", body: map[string]string{"usuario": "admin", "contrasena": "mala"}})
		if w.Code != map[bool]int{true: 401, false: 429}[i < 5] {
			t.Fatal(i, w.Code)
		}
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("sin Retry-After")
	}
	w = b.ask(req{method: "POST", rpath: prefix + "/sesion/pared", body: map[string]string{"llave": b.wall}})
	if c := w.Result().Cookies(); len(c) != 1 || time.Duration(c[0].MaxAge)*time.Second <= sessions.MaxLife {
		t.Fatal("la cookie de la pared caduca a los 30 días", c)
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"rol":"pared"`) {
		t.Fatal(w.Code, w.Body)
	}
	var p struct{ Topic string }
	b.good(req{method: "PUT", rpath: prefix + "/sesion/preferencias", role: "lector", body: map[string]any{"tema": "marfil", "nivel": "base", "reducirMovimiento": true}}, &p)
	if p.Topic != "marfil" {
		t.Fatal(p)
	}
}

func TestOriginHostAndType(t *testing.T) {
	b := newBench(t)
	n := map[string]string{"usuario": "admin", "contrasena": keyName}
	for i, c := range []struct {
		cab map[string]string
		w   int
	}{{map[string]string{"Host": "malo.example"}, 403}, {map[string]string{"Origin": "https://malo.example"}, 403}, {map[string]string{"Sec-Fetch-Site": "cross-site"}, 403}, {map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{map[string]string{"Content-Type": "text/plain"}, 400}, {map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 400}, {map[string]string{"Origin": "null"}, 403},
		{map[string]string{"Origin": "https://" + host, "Sec-Fetch-Site": "same-origin"}, 200}, {map[string]string{"Host": host + ":8443", "Origin": "https://" + host + ":8443"}, 200}, {map[string]string{"Host": "192.0.2.61"}, 200}} {
		if w := b.ask(req{method: "POST", rpath: prefix + "/sesion", body: n, cab: c.cab}); w.Code != c.w {
			t.Errorf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	w := b.ask(req{method: "GET", rpath: prefix + "/viva"})
	for k, v := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"} {
		if w.Header().Get(k) != v {
			t.Error(k)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || w.Header().Get("X-Id-Peticion") == "" {
		t.Error(w.Header())
	}
	for _, r := range []string{"/", "/api/v1/no-existe", "/api/v2/equipos", "/api/v1/../../etc/passwd"} {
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
		{method: "POST", rpath: prefix + "/equipos", body: "{mal"},
		{method: "POST", rpath: prefix + "/equipos", body: map[string]any{"tipo": "tv"}},
		{method: "POST", rpath: prefix + "/equipos", body: map[string]any{"nombre": "x", "tipo": "tv", "deMas": 1}},
		{method: "POST", rpath: prefix + "/equipos", body: map[string]any{"nombre": 5, "tipo": "tv"}},
		{method: "POST", rpath: prefix + "/equipos", body: map[string]any{"nombre": "x", "tipo": "tv", "macs": []string{"AA:BB"}}},
		{method: "POST", rpath: prefix + "/equipos", body: map[string]any{"nombre": strings.Repeat("x", 100_000), "tipo": "tv"}},
		{method: "POST", rpath: prefix + "/equipos"},
		{method: "GET", rpath: prefix + "/equipos?limite=0"}, {method: "GET", rpath: prefix + "/equipos?limite=9999"}, {method: "GET", rpath: prefix + "/equipos?limite=x"}, {method: "GET", rpath: prefix + "/equipos?cursor=x"},
		{method: "GET", rpath: prefix + "/operacion/foto"}, {method: "GET", rpath: prefix + "/operacion/foto?cuando=ayer"}, {method: "GET", rpath: prefix + "/operacion/foto?cuando=2020-01-01T00:00:00Z"},
		{method: "GET", rpath: prefix + "/operacion/incidentes?dias=31"}, {method: "GET", rpath: prefix + "/operacion/syslog?severidad=9"}, {method: "GET", rpath: prefix + "/operacion/syslog?cursor=zz"},
		{method: "POST", rpath: prefix + "/acciones", body: map[string]any{"accion": "formatear"}, cab: map[string]string{"X-Pin": pin}},
		{method: "POST", rpath: prefix + "/acciones", body: map[string]any{"accion": "guardar"}, cab: map[string]string{"X-Pin": "1"}},
		{method: "PUT", rpath: prefix + "/sesion/preferencias", body: map[string]any{"tema": "rosa", "nivel": "base", "reducirMovimiento": true}},
		{method: "PUT", rpath: prefix + "/respaldos/modem", body: map[string]any{"base64": "***"}},
		{method: "POST", rpath: prefix + "/equipos/por-aprobar", body: map[string]any{"macs": []string{}}},
		{method: "GET", rpath: prefix + "/equipos", body: map[string]any{"x": 1}},
	} {
		p.role = "admin"
		w := b.ask(p)
		if w.Code != 400 || code(w) == "sin formato" {
			t.Errorf("%s %s %.60v: %d %s", p.method, p.rpath, p.body, w.Code, w.Body)
		}
	}
	w := b.ask(req{method: "POST", rpath: prefix + "/ajustes/usuarios", role: "admin", cab: map[string]string{"X-Pin": pin}, body: map[string]any{"usuario": "ana", "nombre": "Ana", "rol": "lector", "contrasena": "Secreta-1"}})
	if w.Code != 400 || strings.Contains(w.Body.String(), "Secreta-1") {
		t.Error("el error repitió la contraseña", w.Body)
	}
	_ = ids
}

func TestPinInThatTouches(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	r := prefix + "/respaldos/switch/" + ids["respaldo"]
	if w := b.ask(req{method: "GET", rpath: r + "/archivo", role: "admin", cab: map[string]string{"X-Pin": "999999"}}); w.Code != 401 || code(w) != "pin" {
		t.Fatal(w.Code, w.Body)
	}
	w := b.ask(req{method: "GET", rpath: r + "/archivo", role: "admin", cab: map[string]string{"X-Pin": pin}})
	if w.Code != 200 || w.Body.String() != cfg || !strings.Contains(w.Header().Get("Content-Disposition"), "switch-") {
		t.Fatal(w.Code, w.Header())
	}
	b.eg.mu.Lock()
	b.eg.down = true
	b.eg.mu.Unlock()
	for _, p := range []req{{method: "DELETE", rpath: r}, {method: "POST", rpath: prefix + "/ajustes/paredes", body: map[string]any{"nombre": "x"}}} {
		p.role, p.cab = "admin", map[string]string{"X-Pin": pin}
		if w := b.ask(p); w.Code != 503 {
			t.Error("sin ejecutor no hay PIN que valga", p.rpath, w.Code)
		}
	}
	if w := b.ask(req{method: "GET", rpath: r, role: "lector"}); w.Code != 200 || strings.Contains(w.Body.String(), "abc") {
		t.Error("el lector ve, sin secretos", w.Body)
	}
	b.eg.mu.Lock()
	b.eg.down = false
	b.eg.mu.Unlock()
	b.good(req{method: "DELETE", rpath: r, role: "admin", cab: map[string]string{"X-Pin": pin}}, nil)
	var trace strings.Builder
	if err := b.bit.Export(ctx, &trace); err != nil || strings.Contains(trace.String(), pin) || strings.Contains(trace.String(), "999999") || !strings.Contains(trace.String(), "PIN incorrecto") {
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
		return b.ask(req{method: "POST", rpath: prefix + "/acciones", role: "admin", body: c, cab: map[string]string{"X-Pin": p}})
	}
	if w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11"}, pin); w.Code != 428 || code(w) != "falta_confirmar" {
		t.Fatal(w.Code, w.Body)
	}
	if w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11", "confirmado": true}, "000000"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11", "confirmado": true}, pin)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var e struct{ Id, Phase string }
	json.Unmarshal(w.Body.Bytes(), &e)
	for range 40 {
		b.good(req{method: "GET", rpath: prefix + "/acciones/" + e.Id, role: "lector"}, &e)
		if e.Phase == "hecha" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var sw struct{ NoSave bool }
	b.good(req{method: "GET", rpath: prefix + "/red/switch", role: "lector"}, &sw)
	if e.Phase != "hecha" || !sw.NoSave {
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
	b.good(req{method: "GET", rpath: prefix + "/equipos/" + ids["DVR"], role: "pared"}, &e)
	if e.Interfaces[0].Ip == nil || *e.Interfaces[0].Ip != "192.0.2.10" {
		t.Fatal(e)
	}
	b.good(req{method: "PATCH", rpath: prefix + "/equipos/" + ids["DVR"], role: "admin", body: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR 2", "tipo": "dvr"}}}, &e)
	if e.Name != "DVR 2" {
		t.Fatal(e)
	}
	w := b.ask(req{method: "PATCH", rpath: prefix + "/equipos/" + ids["DVR"], role: "admin", body: map[string]any{"revision": 1, "cambios": map[string]any{"nombre": "X", "tipo": "dvr"}}})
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
	b.good(req{method: "GET", rpath: prefix + "/equipos/" + ids["DVR"] + "/revisiones?limite=1", role: "lector"}, &rv)
	if len(rv.Data) != 1 || rv.Next == nil || rv.Data[0].Before["nombre"] != "DVR" {
		t.Fatalf("%+v", rv)
	}
	b.good(req{method: "POST", rpath: prefix + "/revisiones/" + rv.Data[0].Id + "/deshacer", role: "admin"}, nil)
	b.good(req{method: "GET", rpath: prefix + "/equipos/" + ids["DVR"], role: "lector"}, &e)
	if e.Name != "DVR" {
		t.Fatal(e)
	}
	b.good(req{method: "PUT", rpath: prefix + "/equipos/" + ids["DVR"] + "/secreto", role: "admin", body: map[string]any{"usuario": "u", "contrasena": "muy-secreta"}}, nil)
	if len(b.re.requested) != 1 || b.re.requested[0] != "PUT /camaras/"+ids["DVR"]+"/secreto" {
		t.Fatal(b.re.requested)
	}
	var trace strings.Builder
	b.bit.Export(ctx, &trace)
	if strings.Contains(trace.String(), "muy-secreta") {
		t.Fatal("la contraseña quedó en la bitácora")
	}
	var pa []struct{ Mac string }
	b.good(req{method: "GET", rpath: prefix + "/equipos/por-aprobar", role: "lector"}, &pa)
	if len(pa) != 1 || pa[0].Mac != mac(40) {
		t.Fatal(pa)
	}
	var plan struct{ Steps, Inherits []string }
	b.good(req{method: "GET", rpath: prefix + "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(40), role: "lector"}, &plan)
	if len(plan.Steps) < 3 {
		t.Fatal(plan)
	}
	b.good(req{method: "POST", rpath: prefix + "/equipos/reemplazo", role: "admin", body: map[string]any{"viejo": ids["DVR"], "mac": mac(40)}}, &e)
	if e.Name != "DVR" || e.Id == ids["DVR"] {
		t.Fatal(e)
	}
	b.good(req{method: "POST", rpath: prefix + "/equipos/" + e.Id + "/retiro", role: "admin"}, &e)
	b.good(req{method: "DELETE", rpath: prefix + "/equipos/" + e.Id + "/retiro", role: "admin"}, &e)
	if e.Stage != "en_uso" {
		t.Fatal(e)
	}
	b.good(req{method: "DELETE", rpath: prefix + "/equipos/" + e.Id + "?confirmo=DVR", role: "admin"}, nil)
	var all struct {
		Data []struct{ Name string }
		Next *string
	}
	seen := 0
	for rpath := prefix + "/equipos?limite=3"; ; rpath = prefix + "/equipos?limite=3&cursor=" + *all.Next {
		all.Next = nil
		b.good(req{method: "GET", rpath: rpath, role: "lector"}, &all)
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
	read := func() { b.good(req{method: "GET", rpath: prefix + "/red/diagramas/principal", role: "lector"}, &d) }
	read()
	one := func(a, z string) bool {
		for _, e := range d.Links {
			if e.A.Device == a && e.B.Device == z && e.Origin == "descubierto" {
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
		t.Fatal("el id de un enlace descubierto no cambia")
	}
	b.good(req{method: "POST", rpath: prefix + "/red/enlaces", role: "admin", body: map[string]any{"a": map[string]any{"equipo": ids["DVR"], "puerto": nil}, "b": map[string]any{"equipo": ids["Switch"], "puerto": "Gi0/9"}, "tipo": "cable"}}, nil)
	read()
	if len(d.Links) != 5 || one(ids["DVR"], ids["Switch"]) {
		t.Fatalf("hecho a mano gana: %+v", d.Links)
	}
	var r struct{ Traffic []struct{ Link string } }
	b.good(req{method: "GET", rpath: prefix + "/casa", role: "pared"}, &r)
	if len(r.Traffic) != 3 {
		t.Fatal(r)
	}
	b.good(req{method: "PUT", rpath: prefix + "/red/diagramas/principal", role: "admin", body: map[string]any{"revision": d.Revision, "nodos": d.Nodes[:2], "grupos": []any{}}}, nil)
	if w := b.ask(req{method: "PUT", rpath: prefix + "/red/diagramas/principal", role: "admin", body: map[string]any{"revision": d.Revision, "nodos": d.Nodes, "grupos": []any{}}}); w.Code != 409 || !strings.Contains(w.Body.String(), `"actual"`) {
		t.Fatal(w.Code, w.Body)
	}
}

// Un aparato que nadie dio de alta también tiene historia; uno nunca visto, no.
func TestRecordOfAMac(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct {
		Mac           string
		Days, Minutes int
		ByAp          map[string]int
		Ssids, Ports  []string
		ByHour        []int
	}
	b.good(req{method: "GET", rpath: prefix + "/red/expediente/" + mac(40) + "?dias=3", role: "lector"}, &e)
	if e.Mac != mac(40) || e.Days != 3 || e.Minutes < 2 || e.ByAp["Norte"] < 2 || !slices.Equal(e.Ssids, []string{"red"}) || len(e.ByHour) != 24 {
		t.Fatalf("%+v", e)
	}
	b.good(req{method: "GET", rpath: prefix + "/red/expediente/" + mac(9), role: "pared"}, &e) // con alta y por cable
	if !slices.Equal(e.Ports, []string{"Gi0/9"}) {
		t.Fatalf("%+v", e)
	}
	for rpath, c := range map[string]int{mac(99): 404, "00:00:5E:00:53:28": 400, "x": 400} {
		if w := b.ask(req{method: "GET", rpath: prefix + "/red/expediente/" + rpath, role: "lector"}); w.Code != c {
			t.Error(rpath, w.Code, w.Body)
		}
	}
}

// Hallazgos y eventos traen con qué mostrarlos: el nombre del equipo o la descripción del puerto.
func TestNameInFindingsAndEvents(t *testing.T) {
	b := newBench(t)
	b.fill()
	type with struct {
		Rule, Object, Type string
		Name               *string
	}
	de := func(l []with, object string) *string {
		for _, x := range l {
			if x.Object == object {
				return x.Name
			}
		}
		t.Fatal("no está ", object, l)
		return nil
	}
	var h []with
	b.good(req{method: "GET", rpath: prefix + "/operacion/salud", role: "lector"}, &h)
	if n := de(h, "Gi0/9"); n == nil || *n != "DVR" {
		t.Error("puerto: ", h)
	}
	if n := de(h, "AP Norte · 2.4 GHz"); n == nil || *n != "AP Norte" {
		t.Error("equipo: ", h)
	}
	var ev struct{ Data []with }
	b.good(req{method: "GET", rpath: prefix + "/red/eventos", role: "lector"}, &ev)
	if n := de(ev.Data, mac(1)); n == nil || *n != "Teléfono" {
		t.Error("evento de un equipo: ", ev)
	}
	if n := de(ev.Data, mac(40)); n != nil {
		t.Error("sin alta no hay nombre: ", *n)
	}
	if x := b.s.NetworkEvent(series.Event{TS: 1, Type: "puerto", Object: "Gi0/9"}); x.Name == nil || *x.Name != "DVR" {
		t.Error("evento de un puerto")
	}
}

func TestFloorPlanEscapesText(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	w := b.ask(req{method: "GET", rpath: prefix + "/casa/planos/pb?idioma=es", role: "pared"}) // the Spanish labels; the default is en since 0.3
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Planta &lt;baja&gt;") || !strings.Contains(w.Body.String(), "Sala &amp; más") || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatal(w.Body)
	}
	for _, x := range []string{`points="0,0 10,0 10,10 5,12 0,10" fill="#dbeafe"`, "sin &lt;techo&gt;", "≈ 9.0 m²", "Escalera a", "entrada", "url(#rayas)", "Teléfono"} {
		if !strings.Contains(w.Body.String(), x) {
			t.Error("falta", x)
		}
	}
	if strings.Contains(w.Body.String(), "<script") {
		t.Error("un color no es un color")
	}
	var p []struct {
		Rooms []struct{ Points [][]float64 }
	}
	b.good(req{method: "GET", rpath: prefix + "/casa/pisos", role: "pared"}, &p)
	if len(p[0].Rooms[0].Points) != 5 || p[0].Rooms[1].Points != nil {
		t.Error(p)
	}
	_ = ids
}

func TestMetricsDiscardsAndSignal(t *testing.T) {
	l := []series.PortSample{}
	for i := range int64(70) { // 1 descarte por minuto, y un hueco al final
		l = append(l, series.PortSample{TS: 3600 + 60*i, Seconds: 60, Discards: 1})
	}
	r := discards(api.Serial{}, l, 3600, 3600+60*71)
	if len(r.Colon) != 70 || *r.Colon[69].V != 60 || *r.Colon[0].V != 60 {
		t.Fatalf("por hora, con la ventana de 15 min de hoy: %v %v", *r.Colon[0].V, *r.Colon[69].V)
	}
	l = append(l, series.PortSample{TS: 3600 + 60*70, Seconds: 60, Discards: 301})
	if r = discards(api.Serial{}, l, 3600, 3600+60*71); *r.Colon[70].V != (14+301)*4 {
		t.Fatal(*r.Colon[70].V)
	}
	if r = discards(api.Serial{PerHour: true}, l, 3600, 3600+60*71); len(r.Colon) != 2 || *r.Colon[0].V != 60 || *r.Colon[0].Max != 60 || *r.Colon[1].Max != (14+301)*4 {
		t.Fatalf("%+v", r)
	}
	if r = discards(api.Serial{}, l, 3600+60*60, 3600+60*71); len(r.Colon) != 11 {
		t.Fatal("lo de antes solo sirve para la ventana", len(r.Colon))
	}
	b := newBench(t)
	b.fill()
	var s struct {
		Unit   string
		Points []struct{ V *float64 }
	}
	for _, h := range []string{"24", "48"} {
		b.good(req{method: "GET", rpath: prefix + "/operacion/metricas/wifi." + mac(1) + ".rssi?horas=" + h, role: "lector"}, &s)
		if s.Unit != "dBm" || len(s.Points) == 0 || *s.Points[0].V != -50 {
			t.Fatal(h, s)
		}
		b.good(req{method: "GET", rpath: prefix + "/operacion/metricas/sw.Gi0%2F9.descartes?horas=" + h, role: "lector"}, &s)
		if s.Unit != "paquetes/h" || len(s.Points) == 0 || *s.Points[0].V != 0 {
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

// Detenida (sin papel, atascada) pero contestando: pide atención, no está fuera de línea.
func TestStoppedPrinterContinuesInTimeline(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var i struct {
		State  string
		Online bool
	}
	sees := func(what, state string, online bool) {
		t.Helper()
		b.good(req{method: "GET", rpath: prefix + "/equipos/impresora", role: "lector"}, &i)
		if i.State != state || i.Online != online {
			t.Error(what, i)
		}
	}
	sees("lista", "lista", true)
	b.batch(reading.Printer, reading.PrinterData{State: "detenida", Inks: []reading.Ink{}}, 0)
	sees("detenida", "detenida", true)
	if e, _ := b.v.State(ids["HP"]); e != "aviso" {
		t.Error("pide atención", e)
	}
	b.batch(reading.Probes, []reading.Probe{{Device: ids["HP"], LossPct: 100}}, 0)
	sees("no contesta", "detenida", false)
	b.batch(reading.Probes, []reading.Probe{{Device: ids["Switch"], OK: true}}, 0)
	sees("sin ping, pero contesta su estado", "detenida", true)
	b.mu.Lock()
	b.skew = 2 * time.Hour
	b.mu.Unlock()
	sees("hace mucho que no se lee nada", "detenida", false)
}

// «Piden atención» cuenta equipos en uso caídos o en aviso: la misma lista que se enseña.
func TestSummaryAccountDevices(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	sees := func(what string, there int) {
		t.Helper()
		var r struct {
			State              string
			Problems, ByReview int
		}
		b.good(req{method: "GET", rpath: prefix + "/casa", role: "pared"}, &r)
		var l struct {
			Data []struct{ Stage, State string }
		}
		b.good(req{method: "GET", rpath: prefix + "/equipos", role: "pared"}, &l)
		var h []struct{ Level string }
		b.good(req{method: "GET", rpath: prefix + "/operacion/salud", role: "pared"}, &h)
		n, rev, worst := 0, 0, "ok"
		for _, e := range l.Data {
			if e.Stage == "en_uso" && (e.State == "caido" || e.State == "aviso") {
				n++
				if worst != "caido" {
					worst = e.State
				}
			}
		}
		for _, x := range h {
			if x.Level != "info" {
				rev++
			}
		}
		if n != there || rev == 0 || r.Problems != n || r.ByReview != rev || r.State != worst {
			t.Errorf("%s: %+v, en la lista %d, hallazgos %d, peor %s", what, r, n, rev, worst)
		}
	}
	sees("todo bien, con hallazgos por revisar", 0)
	not := false
	b.batch(reading.PC, reading.PCData{MAC: mac(5), SSH: &not, Read: b.now().UTC()}, 0)
	sees("uno en aviso", 1)
	b.batch(reading.Probes, []reading.Probe{{Device: ids["Switch"], OK: true}, {Device: ids["Router"]}}, 0)
	sees("y uno caído", 2)
}

func TestDownMinutesInSevenDays(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.stop() // la ventana de 7 días se corre con el reloj: un segundo de más cambiaba el resultado
	a := b.now().Unix()
	for _, c := range []series.Outage{{Start: a - 10*series.Day, End: a - 10*series.Day + 600}, {Start: a - 7*series.Day - 300, End: a - 7*series.Day + 600}, {Start: a - 3600, End: a - 3600 + 90}} {
		b.s.Series.SetOutage(c)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var i struct {
		DownMin7d *float64
		Outages7d int
	}
	b.good(req{method: "GET", rpath: prefix + "/operacion/internet", role: "lector"}, &i)
	if i.DownMin7d == nil || *i.DownMin7d != 11.5 {
		t.Fatal("10 min de la que empezó antes de los 7 días y 1.5 de la otra: ", i.DownMin7d)
	}
}

func TestLeafOfFloorPlans(t *testing.T) {
	b := newBench(t)
	b.fill()
	asks := func(rpath string) string {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/casa/planos" + rpath, role: "pared"})
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
			t.Fatal(rpath, w.Code, w.Body)
		}
		if err := xml.Unmarshal(w.Body.Bytes(), new(any)); err != nil {
			t.Error(rpath, err)
		}
		return w.Body.String()
	}
	with, no := asks("?idioma=es"), asks("?equipos=false&idioma=es") // the Spanish labels; the default is en since 0.3
	for _, x := range []string{"Planta &lt;baja&gt;", "frente 8.00 m · fondo 10.00 m", "CALLE ↓", "muro con la casa vecina", ">fondo<", "Sala &amp; más", "Rayado rojo"} {
		if !strings.Contains(with, x) || !strings.Contains(no, x) {
			t.Error("falta", x)
		}
	}
	if !strings.Contains(with, "Teléfono") || !strings.Contains(with, "puntos azules") || strings.Contains(no, "Teléfono") || strings.Contains(no, "puntos azules") {
		t.Error("equipos")
	}
	if x := asks("/pb?equipos=false"); strings.Contains(x, "Teléfono") || !strings.Contains(x, "Patio") {
		t.Error("un piso sin equipos")
	}
	p := inventory.Floor{Title: "Alta", Walls: [][]float64{{0, 0, 400, 900}}}
	two := leaf([]inventory.Floor{b.s.Inventory.Snapshot().Floors[0], p}, nil, labelsOf["es"])
	if strings.Count(two, "CALLE ↓") != 2 || strings.Count(two, "frente 8.00 m · fondo 10.00 m") != 2 || !strings.Contains(two, `translate(90 120)`) || !strings.Contains(two, `translate(1065 120)`) || strings.Count(two, "<defs>") != 1 {
		t.Error("los pisos van lado a lado, con el terreno entero", two)
	}
	if w := newBench(t).ask(req{method: "GET", rpath: prefix + "/casa/planos", role: ""}); w.Code != 401 {
		t.Error(w.Code)
	}
}

func TestVideo(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	var f struct{ Key, Webrtc string }
	b.good(req{method: "GET", rpath: prefix + "/camaras/" + ids["DVR"] + "-2/flujo", role: "pared"}, &f)
	asks := func(role, uri string) int {
		return b.ask(req{method: "GET", rpath: "/interno/video", role: role, cab: map[string]string{"X-Forwarded-Uri": uri}}).Code
	}
	uri := f.Webrtc // ya lleva la clave: se usa tal cual
	if c := asks("pared", uri); c != 204 {
		t.Fatal(c)
	}
	for _, x := range []struct {
		role, uri string
		w         int
	}{{"", uri, 401}, {"lector", uri, 403}, {"pared", strings.Replace(uri, "-2", "-1", 1), 403}, {"pared", strings.Split(f.Webrtc, "?")[0] + "?src=" + ids["DVR"] + "-2", 403}, {"pared", "/otra" + strings.TrimPrefix(f.Webrtc, "/video"), 403}} {
		if c := asks(x.role, x.uri); c != x.w {
			t.Error(x, c)
		}
	}
	b.mu.Lock()
	b.skew = 3 * time.Minute
	b.mu.Unlock()
	if c := asks("pared", uri); c != 403 {
		t.Fatal("el permiso no venció", c)
	}
}

func TestLimitByIp(t *testing.T) {
	b := newBench(t)
	b.withLimit = true
	n := 0
	for range burst + 50 {
		if b.ask(req{method: "GET", rpath: prefix + "/viva"}).Code == 429 {
			n++
		}
	}
	if n < 20 {
		t.Fatal(n)
	}
	if b.ask(req{method: "GET", rpath: prefix + "/viva", cab: map[string]string{"X-Forwarded-For": "192.0.2.200"}}).Code != 200 {
		t.Fatal("otro aparato no debe quedar fuera")
	}
}

func TestStreamInLive(t *testing.T) {
	b := newBench(t)
	srv := httptest.NewServer(b.h)
	defer srv.Close()
	open := func(role, last string) (*http.Response, *bufio.Reader) {
		q, _ := http.NewRequest("GET", srv.URL+prefix+"/eventos", nil)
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
	r, f := open("lector", "")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(r.StatusCode, r.Header)
	}
	f.ReadString('\n')
	b.center.Publish("estado", map[string]string{"equipo": "a"})
	id, d := until(f, "estado")
	if d != `{"equipo":"a"}` || id == "" {
		t.Fatal(id, d)
	}
	r.Body.Close()
	b.center.Publish("estado", map[string]string{"equipo": "b"}) // mientras no estaba
	r, f = open("lector", id)
	if _, d = until(f, "estado"); d != `{"equipo":"b"}` {
		t.Fatal(d)
	}
	r.Body.Close()
	r, f = open("pared", "otro-99")
	if _, d = until(f, "inventario"); d != `{"objeto":"todo","id":"","revision":0}` {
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
	w := b.ask(req{method: "GET", rpath: prefix + "/red/switch", role: "admin"})
	if w.Code != 500 || code(w) != "interno" || strings.Contains(w.Body.String(), "nil") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestCompareAgainstDeviceIsOnlyOfAdmin(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	r := prefix + "/respaldos/switch/"
	for _, x := range []string{"comparar?a=ahora&b=" + ids["respaldo"], "comparar?b=arranque&a=" + ids["respaldo"], "puertos?respaldo=ahora&a=Gi0%2F1&b=Gi0%2F2", "puertos?respaldo=arranque&a=Gi0%2F1&b=Gi0%2F2"} {
		for role, w := range map[string]int{"admin": 200, "lector": 403, "pared": 403} {
			if d := b.ask(req{method: "GET", rpath: r + x, role: role}); d.Code != w || w == 403 && code(d) != "sin_permiso" {
				t.Error(x, role, d.Code, d.Body)
			}
		}
	}
	for _, role := range []string{"lector", "pared"} {
		for _, x := range []string{"comparar?a=" + ids["respaldo"] + "&b=" + ids["respaldo"], "puertos?respaldo=" + ids["respaldo"] + "&a=Gi0%2F1&b=Gi0%2F2"} {
			b.good(req{method: "GET", rpath: r + x, role: role}, nil)
		}
	}
}

func TestWithoutDataAndCodes(t *testing.T) {
	b := newBench(t)
	for _, r := range []string{"/red/wifi/clientes", "/red/wifi/aps", "/red/wifi/vecinos", "/red/wifi/mapa", "/red/wifi/sin-identificar", "/red/switch", "/red/switch/puertos/Gi0%2F9", "/red/direcciones", "/red/buscar?q=xx",
		"/equipos/por-aprobar", "/red/observados", "/operacion/internet", "/operacion/host"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "lector"}); w.Code != 503 || code(w) != "sin_datos" {
			t.Error(r, w.Code, w.Body)
		}
	}
	for _, r := range []string{"/equipos/bambu", "/equipos/bambu/portada", "/equipos/impresora", "/equipos/router"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "lector"}); w.Code != 404 {
			t.Error(r, w.Code)
		}
	}
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "3D", "tipo": "impresora3d"}}, nil)
	if w := b.ask(req{method: "PUT", rpath: prefix + "/equipos/bambu/luz", role: "admin", body: map[string]any{"encendida": true}}); w.Code != 503 || code(w) != "sin_datos" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/sesion", body: map[string]string{"usuario": "admin", "contrasena": "x"}}); w.Code != 401 || code(w) != "credencial" {
		t.Error(w.Code, w.Body)
	}
	b.eg.mu.Lock()
	b.eg.down = true
	b.eg.mu.Unlock()
	b.s.Actions.Refresh()
	if w := b.ask(req{method: "GET", rpath: prefix + "/acciones", role: "lector"}); w.Code != 503 || code(w) != "ejecutor" {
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
		b.good(req{method: "GET", rpath: prefix + "/equipos/" + ids["DVR"], role: "lector"}, &e)
		w := b.ask(req{method: "PATCH", rpath: prefix + "/equipos/" + ids["DVR"], role: "admin", body: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "macs": []string{mac(77)}, "interfaces": l}}})
		e = eq{}
		json.Unmarshal(w.Body.Bytes(), &e)
		return w.Code
	}
	if c := edits(map[string]any{"mac": mac(9), "modoIp": "fija", "ipEsperada": "192.0.2.10"}); c != 200 || len(e.Interfaces) != 1 || *e.Interfaces[0].ExpectedIp != "192.0.2.10" {
		t.Fatal(c, e)
	}
	if c := edits(map[string]any{"mac": mac(9)}); c != 200 || e.Interfaces[0].IpMode != "fija" || e.Interfaces[0].ExpectedIp == nil {
		t.Fatal("lo que no se manda se conserva", c, e)
	}
	if c := edits(map[string]any{"mac": mac(9), "ipEsperada": nil}); c != 400 {
		t.Fatal("fija sin IP", c)
	}
	if c := edits(map[string]any{"mac": mac(9), "modoIp": "dhcp", "ipEsperada": nil}); c != 200 || e.Interfaces[0].ExpectedIp != nil {
		t.Fatal(c, e)
	}
	b.good(req{method: "DELETE", rpath: prefix + "/equipos/" + ids["DVR"] + "/lugar", role: "admin"}, &e)
	if e.Location != nil {
		t.Fatal(e)
	}
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/equipos/" + ids["DVR"] + "?confirmo=si", role: "admin"}); w.Code != 409 || code(w) != "confirmacion" {
		t.Fatal(w.Code)
	}
}

func TestBambu(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	const r = prefix + "/equipos/bambu"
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
		b.good(req{method: "GET", rpath: r, role: "pared"}, &d)
	}
	if view(); !d.Online || d.State != "imprimiendo" || d.Cover == nil || *d.Cover != r+"/portada" {
		t.Fatalf("%+v", d)
	}
	w := b.ask(req{method: "GET", rpath: r + "/portada", role: "pared"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG" {
		t.Fatal(w.Code, w.Header())
	}
	for _, c := range []struct {
		e    error
		http int
	}{{signing.ErrNoService, 503}, {fault.NotAvailable("bambu", "x").T("error.bambu.otro", "motivo", "x"), 503}, {fault.NotFound("Lo que imprime no tiene portada").T("error.bambu.sin_portada"), 404}} {
		b.re.err = c.e
		if w := b.ask(req{method: "GET", rpath: r + "/portada", role: "lector"}); w.Code != c.http {
			t.Error(c.e, w.Code)
		}
	}
	light := func(role string) *httptest.ResponseRecorder {
		return b.ask(req{method: "PUT", rpath: r + "/luz", role: role, body: map[string]any{"encendida": false}})
	}
	for role, c := range map[string]int{"": 401, "lector": 403, "pared": 403} {
		if w := light(role); w.Code != c {
			t.Error(role, w.Code)
		}
	}
	if len(b.eg.requested) > 0 && strings.Contains(strings.Join(b.eg.requested, " "), "/luz") {
		t.Fatal("llegó al ejecutor sin ser admin")
	}
	if w := light("admin"); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	p, _ := b.bit.Page(ctx, 0, 1)
	if p[0].What != "luz de la impresora 3D" || p[0].Who != "admin" || *p[0].Before != "encendida" || *p[0].After != "apagada" || *p[0].Object != ids["3D"] {
		t.Fatalf("%+v", p[0])
	}
	batch(reading.BambuData{State: "en espera"}, "")
	if w := light("admin"); w.Code != 409 || code(w) != "desconectada" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "GET", rpath: r + "/portada", role: "lector"}); w.Code != 404 {
		t.Error(w.Code)
	}
	batch(reading.BambuData{Online: true, State: "en espera"}, "")
	batch(reading.BambuData{}, bambu.ErrRejected.Error())
	if view(); d.Online || len(d.Errors) != 1 || !strings.Contains(d.Errors[0], "Vuelve a vincular") {
		t.Fatalf("%+v", d)
	}
	batch(reading.BambuData{Online: true, State: "en espera"}, "")
	if view(); !d.Online || len(d.Errors) != 0 {
		t.Fatalf("%+v", d)
	}
	b.mu.Lock()
	b.skew += 30 * time.Minute // dejó de llegar
	b.mu.Unlock()
	if view(); d.Online {
		t.Fatal("sin lecturas y conectada")
	}
}

func TestRejectedBambuSinceStart(t *testing.T) {
	b := newBench(t)
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "3D", "tipo": "impresora3d"}}, nil)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now().UTC(), EveryS: 60, Error: bambu.ErrRejected.Error()}); err != nil {
		t.Fatal(err)
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/equipos/bambu", role: "lector"}); w.Code != 503 || code(w) != "sin_datos" || !strings.Contains(w.Body.String(), "Vuelve a vincular") {
		t.Fatal(w.Code, w.Body)
	}
}

// Una computadora dada de alta en la interfaz (sin regla) sale en la lista; con otra regla elegida a mano, no.
func TestComputerWithoutRule(t *testing.T) {
	b := newBench(t)
	b.fill()
	enroll := func(n int, rule any) (e struct{ Id string }) {
		b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "PC " + mac(n), "tipo": "computadora", "macs": []string{mac(n)},
			"rolRed": map[string]any{"emisorSyslog": false, "presencia": false, "puntoFijo": false, "ap": nil, "regla": rule}}}, &e)
		return
	}
	no, other := enroll(61, nil), enroll(62, "en_linea")
	b.batch(reading.PC, reading.PCData{MAC: mac(61), CPU: func() *float64 { v := 7.0; return &v }(), Read: b.now().UTC()}, 0)
	var l []struct {
		Device string
		Cpu    *float64
	}
	b.good(req{method: "GET", rpath: prefix + "/equipos/computadoras", role: "lector"}, &l)
	var is bool
	for _, x := range l {
		if x.Device == no.Id {
			is = x.Cpu != nil && *x.Cpu == 7
		}
		if x.Device == other.Id {
			t.Error("su regla dice que no es la que reporta")
		}
	}
	if !is || len(l) != 2 {
		t.Errorf("%+v", l)
	}
}

// Un cliente del que el AP aún no da su señal no cuenta como uno de −100 dBm.
func TestClientWithoutSignal(t *testing.T) {
	b := newBench(t)
	b.fill()
	data := func(withSignal bool) reading.WiFiData {
		l := []reading.Client{{MAC: mac(40), AP: "Norte", Band: "5 GHz", RSSI: -100}, {MAC: mac(41), AP: "Norte", Band: "5 GHz", RSSI: -100}}
		if withSignal {
			l = append(l, reading.Client{MAC: mac(1), AP: "Norte", SSID: "red", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30})
		}
		return reading.WiFiData{Clients: l, APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []reading.Radio{}}}}
	}
	type ap struct {
		Clients       int
		AverageSignal *int
		Quality       string
	}
	var aps []ap
	for _, yes := range []bool{false, true} {
		b.batch(reading.WiFi, data(yes), 0)
		b.good(req{method: "GET", rpath: prefix + "/red/wifi/aps", role: "lector"}, &aps)
		x := aps[0]
		if !yes && (x.Clients != 2 || x.AverageSignal != nil || x.Quality != "sin_senal") {
			t.Errorf("nadie con señal: %+v", x)
		}
		if yes && (x.Clients != 3 || x.AverageSignal == nil || *x.AverageSignal != -50 || x.Quality != "buena") {
			t.Errorf("el promedio los contó: %+v", x)
		}
	}
	var m struct{ Rings []struct{ Mac string } }
	b.good(req{method: "GET", rpath: prefix + "/red/wifi/mapa", role: "lector"}, &m)
	for _, a := range m.Rings {
		if a.Mac == mac(41) {
			t.Error("le inventó una distancia")
		}
	}
	if len(m.Rings) == 0 {
		t.Error("los demás sí tienen anillo")
	}
	var e struct{ Signal *struct{ Min float64 } }
	b.good(req{method: "GET", rpath: prefix + "/red/expediente/" + mac(41), role: "lector"}, &e)
	if e.Signal != nil {
		t.Error("señal en el expediente:", *e.Signal)
	}
	var s struct{ Points []struct{ V *float64 } }
	for _, h := range []string{"24", "48"} {
		b.good(req{method: "GET", rpath: prefix + "/operacion/metricas/wifi." + mac(41) + ".rssi?horas=" + h, role: "lector"}, &s)
		for _, p := range s.Points {
			if p.V != nil && *p.V <= -100 {
				t.Error("punto en la gráfica de", h, "h:", *p.V)
			}
		}
	}
}

// Lo que el AP no ha medido sale en null, no con forma de medición; lo medido, igual que siempre.
func TestClientWithoutMeasureExitsNull(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(41), IP: "192.0.2.141", AP: "Norte", Band: "5 GHz", RSSI: -100}, {MAC: mac(42), AP: "Norte", SSID: "red", Band: "6 GHz", RSSI: -60, SNR: 20, Mbps: 100},
		{MAC: mac(43), AP: "Norte", SSID: "red", Band: "2.4 GHz", Channel: 6, RSSI: -80, SNR: 9, Mbps: 20}},
		APs: []reading.AP{{Name: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []reading.Radio{}}}}, 0)
	want := map[string]string{
		mac(41): `null null null null null null null`,
		mac(42): `"red" "6 GHz" null -60 20 100 "regular"`, // Gana la peor (SNR 20 es regular)
		mac(43): `"red" "2.4 GHz" 6 -80 9 20 "mala"`,
	}
	var live []map[string]any
	var snapshot struct{ Clients []map[string]any }
	b.good(req{method: "GET", rpath: prefix + "/red/wifi/clientes", role: "lector"}, &live)
	b.good(req{method: "GET", rpath: prefix + "/operacion/foto?cuando=" + b.now().UTC().Format(time.RFC3339), role: "lector"}, &snapshot)
	for where, l := range map[string][]map[string]any{"clientes": live, "foto": snapshot.Clients} {
		n := 0
		for _, c := range l {
			w, is := want[c["mac"].(string)]
			if !is {
				continue
			}
			n++
			var p []string
			for _, k := range []string{"ssid", "banda", "canal", "rssi", "snr", "mbps", "calidad"} {
				j, _ := json.Marshal(c[k])
				p = append(p, string(j))
			}
			if v := strings.Join(p, " "); v != w {
				t.Errorf("%s: %s, se esperaba %s", where, v, w)
			}
		}
		if n != 3 && where == "clientes" || n == 0 {
			t.Errorf("%s: solo %d", where, n)
		}
	}
	var e struct {
		ByBand  map[string]int
		Ssids   []string
		Minutes int
	}
	b.good(req{method: "GET", rpath: prefix + "/red/expediente/" + mac(41), role: "lector"}, &e)
	if len(e.ByBand) != 0 || len(e.Ssids) != 0 || e.Minutes == 0 {
		t.Errorf("expediente: %+v", e)
	}
	var d []struct{ Where string }
	b.good(req{method: "GET", rpath: prefix + "/red/buscar?q=" + mac(41), role: "lector"}, &d)
	if len(d) != 1 || d[0].Where != "AP Norte" {
		t.Errorf("buscar: %+v", d)
	}
}

func TestRecordWithoutHistory(t *testing.T) {
	b := newBench(t)
	b.fill()
	var id struct{ Id string }
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "Nunca visto", "tipo": "tv", "macs": []string{mac(90)}}}, &id)
	var e map[string]any
	b.good(req{method: "GET", rpath: prefix + "/equipos/" + id.Id + "/expediente", role: "lector"}, &e)
	j, _ := json.Marshal(e)
	if w := `{"dias":7,"equipo":"` + id.Id + `","ips":[],"minutos":0,"porAp":{},"porBanda":{},"porHora":[` + strings.TrimSuffix(strings.Repeat("0,", 24), ",") +
		`],"primera":null,"puertos":[],"salidas":0,"saltos":0,"senal":null,"ssids":[],"ultima":null}`; string(j) != w {
		t.Errorf("\n%s\n%s", j, w)
	}
	for rpath, c := range map[string]int{"/equipos/01a22cb7-2a65-7000-8000-000000000000/expediente": 404, "/red/expediente/" + mac(90): 404} {
		if w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "lector"}); w.Code != c {
			t.Error(rpath, w.Code, w.Body)
		}
	}
}

// El estado de la portada sale de los equipos que enseña: un hallazgo de problema sin equipos mal no lo cambia.
func TestSummaryNotWarnsWithoutNothingThatShow(t *testing.T) {
	b := newBench(t)
	b.fill()
	d := *b.v.Snapshot().Switch
	d.Ports = slices.Clone(d.Ports)
	d.Ports[0].Duplex = "half"
	b.batch(reading.Switch, d, -time.Second)
	var h []struct{ Level string }
	b.good(req{method: "GET", rpath: prefix + "/operacion/salud", role: "lector"}, &h)
	if !slices.ContainsFunc(h, func(x struct{ Level string }) bool { return x.Level == "problema" }) {
		t.Fatal("falta el hallazgo", h)
	}
	var r struct {
		State              string
		Problems, ByReview int
	}
	b.good(req{method: "GET", rpath: prefix + "/casa", role: "pared"}, &r)
	if r.State != "ok" || r.Problems != 0 || r.ByReview == 0 {
		t.Errorf("%+v", r)
	}
}

func (b *bench) health() (l []struct {
	Rule, Object, What string
	Texts              map[string]any
}) {
	clear(b.s.memo.m)
	b.good(req{method: "GET", rpath: prefix + "/operacion/salud", role: "lector"}, &l)
	for _, h := range l {
		if h.Texts["que"] == nil || h.Texts["revisar"] == nil {
			b.t.Errorf("hallazgo sin clave: %+v", h)
		}
	}
	return
}

func TestOddAddresses(t *testing.T) {
	b := newBench(t)
	b.fill()
	fixed := func(n int, ip string) string {
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "Fijo " + ip, "tipo": "telefono",
			"interfaces": []any{map[string]any{"mac": mac(n), "modoIp": "fija", "ipEsperada": ip}}}}, &e)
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
		if h.Rule == "mac_cambiada" || h.Rule == "ip_distinta" {
			there[h.Rule+" "+h.Object] = h.What
		}
	}
	if len(there) != 2 || !strings.Contains(there["mac_cambiada Fijo 192.0.2.60"], private) || !strings.Contains(there["ip_distinta Fijo 192.0.2.7"], "192.0.2.155; debe tener 192.0.2.7") {
		t.Errorf("%v", there)
	}
	var pa []struct {
		Mac, Where   string
		ChangedMacOf *string
	}
	b.good(req{method: "GET", rpath: prefix + "/equipos/por-aprobar", role: "lector"}, &pa)
	views := 0
	for _, x := range pa {
		if x.Mac == private {
			views++
		}
		if x.Mac == private != (x.ChangedMacOf != nil && *x.ChangedMacOf == changed) || x.Mac != private && x.ChangedMacOf != nil || x.Where != "AP Norte" {
			t.Errorf("%+v", x)
		}
	}
	if views != 1 {
		t.Error(pa)
	}
}

func TestComputersWithoutReport(t *testing.T) {
	b := newBench(t)
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "PC", "tipo": "computadora", "macs": []string{mac(61)}}}, nil)
	var l []struct {
		Device string
		Read   *time.Time
	}
	b.good(req{method: "GET", rpath: prefix + "/equipos/computadoras", role: "lector"}, &l)
	if len(l) != 1 || l[0].Read != nil {
		t.Fatalf("%+v", l)
	}
}

type address struct {
	Ip, Mode              string
	Name, Mac, Difference *string
	Seen                  *time.Time
}

func (b *bench) addresses() (network string, m map[string]address) {
	b.t.Helper()
	var d struct {
		Network   string
		Addresses []address
	}
	r, err := b.s.Addresses(ctx, api.AddressesRequestObject{}) // sin sesión: la prueba adelanta días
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
			b.t.Error("repetida o sin orden", x.Ip)
		}
		before, m[x.Ip] = a, x
	}
	return d.Network, m
}

// La tabla es la red entera, no lo que cabía en la pantalla de la app anterior.
func TestAddressesAllNetwork(t *testing.T) {
	b := newBench(t)
	b.fill() // /24, con «tabla hasta» 80
	_, m := b.addresses()
	if len(m) != 254 || m["192.0.2.1"].Ip == "" || m["192.0.2.254"].Mode != "libre" || m["192.0.2.0"].Ip != "" || m["192.0.2.255"].Ip != "" {
		t.Fatal(len(m))
	}
}

func TestUseful(t *testing.T) {
	for _, c := range []struct {
		network, dhcp, first, last string
		n                          int
		cuts                       bool
	}{{"192.0.2.0/24", "192.0.2.71", "192.0.2.1", "192.0.2.254", 254, false}, {"192.0.2.77/24", "192.0.2.71", "192.0.2.1", "192.0.2.254", 254, false},
		{"192.0.2.64/26", "192.0.2.71", "192.0.2.65", "192.0.2.126", 62, false}, {"10.0.0.0/8", "10.0.5.100", "10.0.5.0", "10.0.5.255", 256, true},
		{"192.0.2.0/23", "192.0.3.9", "192.0.3.0", "192.0.3.254", 255, true}, {"192.0.2.4/31", "192.0.2.4", "192.0.2.4", "192.0.2.5", 2, false}, {"192.0.2.4/32", "192.0.2.4", "192.0.2.4", "192.0.2.4", 1, false}} {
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

// Una IP de hace días no está en uso ahora; y lo que se ve ahora manda sobre lo recordado.
func TestAddressesOfAgoDays(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "Fija", "tipo": "telefono",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.50"}}}}, nil)
	wifi := func(c ...reading.Client) { b.batch(reading.WiFi, reading.WiFiData{Clients: c}, 0) }
	cl := func(n, ip int) reading.Client {
		return reading.Client{MAC: mac(n), IP: fmt.Sprintf("192.0.2.%d", ip), AP: "Norte"}
	}
	wifi(cl(71, 92), cl(72, 93), cl(73, 92), cl(74, 95), cl(75, 50), cl(70, 51))
	_, m := b.addresses()
	if d := m["192.0.2.92"]; d.Difference == nil || !strings.Contains(*d.Difference, "dos") || !strings.Contains(*d.Difference, mac(71)) && !strings.Contains(*d.Difference, mac(73)) {
		t.Errorf("dos a la vez: %+v", d)
	}
	if d := m["192.0.2.50"]; d.Difference == nil || *d.Difference != "Se ve en 192.0.2.51" {
		t.Errorf("%+v", d)
	}
	if d := m["192.0.2.93"]; d.Difference != nil || d.Mac == nil {
		t.Errorf("recién vista: %+v", d)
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
	for _, ip := range []string{"192.0.2.93", "192.0.2.95"} { // sus aparatos están ahora en otra
		if d := m[ip]; d.Mode != "libre" || d.Mac != nil {
			t.Errorf("%s: %+v", ip, d)
		}
	}
	if d := m["192.0.2.50"]; d.Difference == nil || *d.Difference != "Se vio en 192.0.2.51 hace 3 días" {
		t.Errorf("%+v", d)
	}
	wifi()
	b.mu.Lock()
	b.skew += 2 * 24 * time.Hour
	b.mu.Unlock()
	wifi()
	_, m = b.addresses()
	if d := m["192.0.2.94"]; d.Mode != "dhcp" || d.Mac == nil || d.Difference == nil || *d.Difference != "No se ve desde hace 2 días: quizá ya está libre" {
		t.Errorf("%+v %s", d, view(d.Difference))
	}
}

func view(p *string) string {
	if p == nil {
		return "nulo"
	}
	return *p
}

// El idioma es de cada cuenta y de cada llave de pared; guardar lo demás no lo cambia.
func TestLanguage(t *testing.T) {
	b := newBench(t)
	var s struct {
		Preferences struct{ Topic, Language string }
	}
	me := func(role, want string) {
		t.Helper()
		b.good(req{method: "GET", rpath: prefix + "/sesion", role: role}, &s)
		if s.Preferences.Language != want {
			t.Error(role, s)
		}
	}
	set := func(role, language, want string) {
		t.Helper()
		c := map[string]any{"tema": "marfil", "nivel": "base", "reducirMovimiento": true}
		if language != "" {
			c["idioma"] = language
		}
		var p struct{ Language string }
		b.good(req{method: "PUT", rpath: prefix + "/sesion/preferencias", role: role, body: c}, &p)
		if p.Language != want {
			t.Error(role, language, p)
		}
		me(role, want)
	}
	me("admin", "en") // English is the default since 0.3
	set("admin", "", "en")
	set("admin", "es", "es")
	set("admin", "", "es")
	me("lector", "en")
	if w := b.ask(req{method: "PUT", rpath: prefix + "/sesion/preferencias", role: "admin", body: map[string]any{"tema": "oro", "nivel": "auto", "reducirMovimiento": false, "idioma": "fr"}}); w.Code != 400 {
		t.Error(w.Code)
	}
	var l struct {
		Key  string
		Data struct{ Language string }
	}
	b.good(req{method: "POST", rpath: prefix + "/ajustes/paredes", role: "admin", body: map[string]any{"nombre": "Cocina", "idioma": "es"}, cab: map[string]string{"X-Pin": "482913"}}, &l)
	var all []struct{ Name, Language string }
	b.good(req{method: "GET", rpath: prefix + "/ajustes/paredes", role: "admin"}, &all)
	if l.Data.Language != "es" || len(all) != 2 || all[0].Language != "en" || all[1].Language != "es" {
		t.Error(l, all)
	}
	b.good(req{method: "POST", rpath: prefix + "/sesion/pared", body: map[string]any{"llave": l.Key}}, &s)
	if s.Preferences.Language != "es" {
		t.Error(s)
	}
	me("pared", "en")
	set("pared", "es", "es")
}

// Cada error lleva su frase por clave, también los que vienen del ejecutor o del recolector.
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
		if x := e.Texts["mensaje"]; x.Key != keyName || !reflect.DeepEqual(x.Data, data) {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	nothing := map[string]any{}
	asks(req{method: "GET", rpath: prefix + "/equipos"}, "error.sesion.entra", nothing)
	asks(req{method: "GET", rpath: prefix + "/no-hay", role: "admin"}, "error.peticion.no_existe", nothing)
	asks(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "Otro", "tipo": "tv", "macs": []string{mac(9)}}}, "error.equipo.mac_repetida", map[string]any{"mac": mac(9), "de": "DVR"})
	asks(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": 3, "tipo": "tv"}}, "error.peticion.campo", map[string]any{"campo": "nombre"})
	asks(req{method: "GET", rpath: prefix + "/operacion/metricas/no.hay", role: "lector"}, "error.operacion.metrica", nothing)
	b.re.err = fault.NotAvailable("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto")
	asks(req{method: "PUT", rpath: prefix + "/equipos/" + ids["DVR"] + "/secreto", role: "admin", body: map[string]any{"usuario": "u", "contrasena": "c"}}, "error.recolector.secreto", nothing)
}

func TestErrorBetweenServicesKeepsItsKey(t *testing.T) {
	w := httptest.NewRecorder()
	signing.Respond(w, fault.Conflict("x", "y").T("error.accion.vlan_no_existe", "vlan", 7))
	var f fault.Failed
	if err := json.Unmarshal(w.Body.Bytes(), &f); err != nil || f.Text == nil || catalog.Review(*f.Text) != nil {
		t.Fatalf("%s %v", w.Body, err)
	}
}

// Lugares, direcciones, reemplazo y respaldos: cada texto que arma el servidor va también por clave. Que digan lo mismo lo revisa cada respuesta.
func TestTextsInEveryScreen(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	b.good(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: map[string]any{"nombre": "Fija", "tipo": "telefono",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.50"}}}}, nil)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(70), IP: "192.0.2.51", AP: "Norte", SSID: "red", Channel: 36, Band: "5 GHz"}, {MAC: mac(41), IP: "192.0.2.41", AP: "Norte"}}}, 0)
	account := func(rpath string, fields ...string) {
		t.Helper()
		var x any
		b.good(req{method: "GET", rpath: prefix + rpath, role: "admin"}, &x)
		there := map[string]int{}
		var view func(any)
		view = func(x any) {
			switch x := x.(type) {
			case []any:
				for _, and := range x {
					view(and)
				}
			case map[string]any:
				l, _ := x["textos"].(map[string]any)
				for k := range l {
					field, _, _ := strings.Cut(k, ".")
					there[field]++
				}
				for _, and := range x {
					view(and)
				}
			}
		}
		view(x)
		for _, c := range fields {
			if there[c] == 0 {
				t.Errorf("%s: ningún texto de %s: %v", rpath, c, there)
			}
		}
	}
	account("/red/direcciones", "diferencia")
	account("/red/buscar?q=00:00", "donde")
	account("/equipos/por-aprobar", "donde")
	account("/equipos/"+ids["Teléfono"], "donde")
	account("/casa/presencia", "donde")
	account("/equipos/reemplazo?viejo="+ids["DVR"]+"&mac="+mac(41), "hereda", "pasos")
	account("/respaldos", "nombre")
}

// Guías y planos en el idioma que se pide; sin pedirlo, en inglés (el canónico desde 0.3). Lo que escribió el dueño no cambia.
func TestGuidesAndFloorPlansByLanguage(t *testing.T) {
	b := newBench(t)
	b.fill()
	var is, in, no []struct {
		Device string
		Steps  []string
	}
	for q, d := range map[string]any{"?idioma=es": &is, "?idioma=en": &in, "": &no} {
		b.good(req{method: "GET", rpath: prefix + "/equipos/guias" + q, role: "lector"}, d)
	}
	if !reflect.DeepEqual(in, no) || len(is) == 0 || len(in) != len(is) {
		t.Fatal(len(is), len(in), len(no))
	}
	for i := range is {
		if len(is[i].Steps) != len(in[i].Steps) {
			t.Errorf("%s: %d pasos y %d", is[i].Device, len(is[i].Steps), len(in[i].Steps))
		}
		for j, p := range in[i].Steps {
			if p == "" || p == is[i].Steps[j] {
				t.Errorf("sin traducir: %s", p)
			}
		}
	}
	svg := func(rpath string) string {
		w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "lector"})
		if w.Code != 200 {
			t.Fatal(rpath, w.Code)
		}
		return w.Body.String()
	}
	for _, r := range []string{"/casa/planos", "/casa/planos/pb"} {
		a, z := svg(r), svg(r+"?idioma=en")
		if a != z || !strings.Contains(svg(r+"?idioma=es"), "CALLE ↓") || !strings.Contains(z, "STREET ↓") {
			t.Error(r)
		}
		for _, p := range []string{"CALLE", "fondo<", "entrada<", "muro con", "frente ", "Cuartos aproximados", "Rayado rojo", "Cuadros azules", "Escalera "} {
			if strings.Contains(z, p) {
				t.Errorf("%s: quedó %q", r, p)
			}
		}
		if !strings.Contains(z, "Planta &lt;baja&gt;") || !strings.Contains(z, "Sala &amp; más") {
			t.Error("los nombres son del dueño", r)
		}
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/casa/planos?idioma=fr", role: "lector"}); w.Code != 400 {
		t.Error(w.Code)
	}
}

// Con los otros servicios caídos o el aparato mudo, cada operación contesta algo que el contrato declara.
func TestCodesWithDownServices(t *testing.T) {
	device := fault.Device("El switch no contesta: x").T("error.switch.no_contesta", "motivo", "x")
	busy := fault.Conflict("ocupado", "Hay otra copia en curso").T("error.switch.copia_ocupada")
	noPIN := fault.NotAvailable("ejecutor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.ejecutor.sin_pin")
	blocked := fault.Blocked("Demasiados intentos: bloqueado %d min", 3).T("error.pin.bloqueado", "n", 3)
	noCollector := fault.NotAvailable("recolector", "El EWC no está configurado").T("error.recolector.ewc")
	for _, c := range []struct{ pin, rest, archive, collector error }{
		{signing.ErrNoService, signing.ErrNoService, signing.ErrNoService, signing.ErrNoService},
		{signing.ErrNoResponse, signing.ErrNoResponse, signing.ErrNoResponse, signing.ErrNoResponse},
		{noPIN, noPIN, busy, noCollector}, {blocked, device, device, noCollector}, {nil, device, device, noCollector},
	} {
		b := newBench(t)
		ids := b.fill()
		b.eg.mu.Lock()
		b.eg.err = func(rpath string) error {
			switch {
			case rpath == "/pin" || rpath == "/acciones" && c.pin != nil:
				return c.pin
			case rpath == "/luz": // su dominio es la nube de Bambu: no da 423 ni 502
				return signing.ErrNoService
			}
			return c.rest
		}
		b.eg.mu.Unlock()
		b.re.err = c.collector
		failure := map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return nil, c.archive }}
		b.s.Backups = backups.New(t.TempDir(), b.op, b.bit, b.now, slog.New(slog.DiscardHandler), failure, failure)
		b.s.Actions.Refresh()
		for _, or := range all(t) {
			if or.id == "eventosVivos" || or.id == "salir" {
				continue
			}
			p := req{method: or.rpath.Method, rpath: pathOf(or, ids), role: "admin", cab: map[string]string{"X-Pin": pin}}
			if or.rpath.Operation.RequestBody != nil {
				p.body = map[string]any{"accion": "guardar", "encendida": true, "usuario": "u", "contrasena": "c", "nombre": "x"}
				switch or.id {
				case "ejecutarAccion":
					p.body = map[string]any{"accion": "guardar"}
				case "luzBambu":
					p.body = map[string]any{"encendida": true}
				case "ponerSecreto":
					p.body = map[string]any{"usuario": "u", "contrasena": "c"}
				}
			}
			b.ask(p)
		}
		for _, r := range []string{"/respaldos/switch/comparar?a=ahora&b=arranque", "/respaldos/switch/puertos?respaldo=ahora&a=Gi0%2F1&b=Gi0%2F2", "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(9), "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(99)} {
			b.ask(req{method: "GET", rpath: prefix + r, role: "admin"})
		}
	}
}

// Una MAC que solo se ve tras un vecino no se recuerda: su hora es la de la lectura, no 1970.
func TestAddressOfMacThatNotRemembers(t *testing.T) {
	b := newBench(t)
	b.fill()
	ago := 2 * time.Minute
	b.batch(reading.Switch, reading.SwitchData{VLANs: []int{}, ARP: map[string]string{mac(88): "192.0.2.88"}, Ports: []reading.Port{{Port: "Gi0/5", N: 5, State: "arriba", Duplex: "full",
		Neighbor: &reading.CDPNeighbor{Name: "NORTE"}, MACs: []reading.MACPort{{MAC: mac(88), IP: "192.0.2.88"}}}}}, ago)
	if _, there := b.s.Series.SeenAll()[mac(88)]; there {
		t.Fatal("ya no sirve la prueba")
	}
	_, m := b.addresses()
	d := m["192.0.2.88"]
	if d.Seen == nil || d.Mac == nil || *d.Mac != mac(88) || b.now().Sub(*d.Seen) < ago-time.Second || b.now().Sub(*d.Seen) > ago+5*time.Second {
		t.Fatalf("%+v %v", d, d.Seen)
	}
}

// Quien entra a media ve lo que corre, también el lector y la pared, y nada que no deba.
func TestThatRunsInSummary(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.s.Tasks = tasks.New(b.now, func(tasks.Task) {})
	view := func(role string) (r struct {
		Action *struct{ Action, Phase, Step, Who string }
		Tasks  []struct{ Task, Device, Name, Phase, Step, Who string }
	}, raw string) {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/casa", role: role})
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, c := view("pared"); r.Action != nil || len(r.Tasks) != 0 || !strings.Contains(c, `"accion":null`) || !strings.Contains(c, `"tareas":[]`) {
		t.Fatal(c)
	}
	v := b.s.Tasks.Start(tasks.Task{Class: tasks.Backup, Device: "switch", Name: "Switch", Who: "admin", Texts: texts.Texts{"nombre": texts.T("respaldo.equipo.switch")}})
	v.Step("leyendo")
	if w := b.ask(req{method: "POST", rpath: prefix + "/acciones", role: "admin", body: map[string]any{"accion": "vlan", "puerto": "Gi0/9", "valor": "10"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	for _, role := range []string{"admin", "lector", "pared"} {
		r, c := view(role)
		if r.Action == nil || r.Action.Who != "admin" || r.Action.Phase != "en_curso" || len(r.Tasks) != 1 || r.Tasks[0].Step != "leyendo" || r.Tasks[0].Who != "admin" {
			t.Errorf("%s: %s", role, c)
		}
		for _, not := range []string{pin, "192.0.2.9", `"valor"`, `"desde"`, `"pin"`} {
			if strings.Contains(c, not) {
				t.Errorf("%s ve %s", role, not)
			}
		}
	}
	v.Finish(nil, "guardado x", texts.T("tarea.respaldo.guardado", "respaldo", "x"))
	b.s.Actions.Wait()
	if r, c := view("pared"); r.Action != nil || len(r.Tasks) != 0 {
		t.Error(c)
	}
}

// Cerrar la app a medio respaldo no lo corta.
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
	q := httptest.NewRequest("POST", "http://"+host+prefix+"/respaldos/switch", nil).WithContext(c)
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

// Lo que dice un aparato con sus direcciones solo lo lee quien administra. Y a la pared no le llega lo que se escribió en un puerto.
func TestWhoReadsThat(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	b.eg.err = func(string) error {
		return fault.Device("El switch no contesta: 192.0.2.2 timeout").T("error.switch.no_contesta", "motivo", "192.0.2.2 timeout")
	}
	b.eg.mu.Unlock()
	b.s.Actions.Refresh()
	for role, sees := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		w := b.ask(req{method: "GET", rpath: prefix + "/acciones", role: role})
		if w.Code != 502 || strings.Contains(w.Body.String(), "192.0.2.2") != sees {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
	b.eg.mu.Lock()
	b.eg.err = nil
	b.eg.mu.Unlock()
	de := func(action, before, after, phase string) orders.State {
		e := orders.State{ID: "0197a000-0000-7000-8000-000000000008", Action: action, Phase: phase, Before: &before, After: &after, Detail: before + " → " + after,
			Texts: texts.Texts{"detalle": texts.T("accion.cambio_valor", "antes", before, "despues", after)}}
		return e
	}
	for _, c := range []struct {
		e    orders.State
		sees bool
		det  string
	}{{de("descripcion", "uno", "secreto", "hecha"), false, ""}, {de("vlan", "uno", "secreto", "hecha"), false, ""}, {de("descripcion", "uno", "secreto", "fallo"), false, ""}, {de("apagar", "arriba", "secreto", "hecha"), true, "arriba → secreto"}} {
		j, _ := json.Marshal(b.s.WallAction(c.e))
		if strings.Contains(string(j), "secreto") != c.sees {
			t.Errorf("%s", j)
		}
		if j, _ := json.Marshal(b.s.Action(c.e)); !strings.Contains(string(j), "secreto") {
			t.Error("al lector y al admin sí", string(j))
		}
	}
	for role, sees := range map[string]bool{"lector": true, "pared": false} {
		c, end := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefix+"/eventos", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.center.PublishFor("accion", b.s.Action(de("vlan", "uno", "secreto", "hecha")), b.s.WallAction(de("vlan", "uno", "secreto", "hecha")))
			time.Sleep(200 * time.Millisecond)
			end()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: accion") || strings.Contains(s, "secreto") != sees {
			t.Errorf("%s: %s", role, s)
		}
	}
}

// Mutación operacion.go: la pared que pide el estado de una acción de descripción no ve los valores; el admin sí.
func TestActionStateToWall(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct{ Id string }
	w := b.ask(req{method: "POST", rpath: prefix + "/acciones", role: "admin", body: map[string]any{"accion": "descripcion", "puerto": "Gi0/9", "valor": "secreta"}, cab: map[string]string{"X-Pin": pin}})
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &e) != nil {
		t.Fatal(w.Code, w.Body)
	}
	b.s.Actions.Wait()
	for role, sees := range map[string]bool{"admin": true, "pared": false} { // el ejecutor falso contesta «apagado» como lo que quedó
		w := b.ask(req{method: "GET", rpath: prefix + "/acciones/" + e.Id, role: role})
		if w.Code != 200 || strings.Contains(w.Body.String(), `"despues":"apagado"`) != sees {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
}

// Mutación puerta.go: un cuerpo de más de 64 KB se rechaza en el núcleo (afuera solo está Caddy, que deja más).
func TestBodyLargeVery(t *testing.T) {
	b := newBench(t)
	w := b.ask(req{method: "POST", rpath: prefix + "/equipos", role: "admin", body: `{"x":"` + strings.Repeat("a", 64<<10) + `"}`})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "muy_grande") {
		t.Fatal(w.Code, w.Body)
	}
}

// B9: el error de una fuente lleva direcciones y usuarios del recolector. Completo, solo al admin; al lector y a la pared, el
// texto público. Igual en GET /ajustes/fuentes y en el evento `fuente`.
func TestErrorOfPublicSource(t *testing.T) {
	b := newBench(t)
	raw := "snmp 192.0.2.2 usuario monitor: timeout"
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Error: raw}); err != nil {
		t.Fatal(err)
	}
	for role, sees := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		w := b.ask(req{method: "GET", rpath: prefix + "/ajustes/fuentes", role: role})
		if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.2") != sees || !strings.Contains(w.Body.String(), `"error":"`) {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
	for role, sees := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		c, end := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefix+"/eventos", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.s.PublishSource(live.Source{ID: "switch", State: "caido", Error: &raw, EveryS: 60})
			time.Sleep(200 * time.Millisecond)
			end()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: fuente") || strings.Contains(s, "192.0.2.2") != sees {
			t.Errorf("evento a %s: %s", role, s)
		}
	}
}

// La pared ya no lee las computadoras (sistema, servicios y parches).
func TestWallWithoutComputers(t *testing.T) {
	b := newBench(t)
	for role, k := range map[string]int{"admin": 200, "lector": 200, "pared": 403} {
		if w := b.ask(req{method: "GET", rpath: prefix + "/equipos/computadoras", role: role}); w.Code != k {
			t.Errorf("%s: %d %s", role, w.Code, w.Body)
		}
	}
}

// B13: la energía trae sus huecos (aquí, todo: no hay lecturas).
func TestPowerSaysTheirGaps(t *testing.T) {
	b := newBench(t)
	var e api.Power
	b.good(req{method: "GET", rpath: prefix + "/operacion/energia", role: "lector"}, &e)
	if e.Gaps == nil || len(*e.Gaps) != 1 || e.Hours != 0 {
		t.Fatalf("%+v", e)
	}
}

// Cambiar el flujo de un equipo con contraseña de video sin PIN la deja en «falta»; con PIN bueno se queda; con uno malo no
// cambia nada.
func TestEditCameraWithoutPinRemovesSecret(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	id := ids["DVR"]
	edit := func(pin string) (int, api.Device) {
		b.good(req{method: "PUT", rpath: prefix + "/equipos/" + id + "/secreto", role: "admin", body: map[string]any{"usuario": "u", "contrasena": "c"}}, nil)
		var e api.Device
		b.good(req{method: "GET", rpath: prefix + "/equipos/" + id, role: "admin"}, &e)
		fl := []map[string]any{}
		for _, f := range e.Streams {
			c := 2
			if f.Channel != nil && *f.Channel == 2 {
				c = 3
			}
			fl = append(fl, map[string]any{"tipo": f.Type, "canal": c, "secreto": f.Secret})
		}
		q := req{method: "PATCH", rpath: prefix + "/equipos/" + id, role: "admin", body: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": e.Name, "tipo": e.Type, "flujos": fl}}}
		if pin != "" {
			q.cab = map[string]string{"X-Pin": pin}
		}
		w := b.ask(q)
		b.good(req{method: "GET", rpath: prefix + "/equipos/" + id, role: "admin"}, &e)
		return w.Code, e
	}
	if k, e := edit(""); k != 200 || e.Streams[0].Secret != "falta" {
		t.Fatal("sin PIN:", k, e.Streams)
	}
	if k, e := edit(pin); k != 200 || e.Streams[0].Secret != "puesto" {
		t.Fatal("con PIN:", k, e.Streams)
	}
	if k, e := edit("000000"); k == 200 || e.Streams[0].Secret != "puesto" { // sin cambiar nada
		t.Fatal("PIN malo:", k, e.Streams)
	}
}

// Menor: entrar con una cookie vigente cierra la sesión de esa cookie: no se quedan dos abiertas por el mismo aparato.
func TestLoginPreviousCloses(t *testing.T) {
	b := newBench(t)
	old := b.cookie["lector"]
	w := b.ask(req{method: "POST", rpath: prefix + "/sesion", role: "lector", body: map[string]any{"usuario": "lector", "contrasena": keyName}})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if _, err := b.s.Sessions.Validate(ctx, old); err == nil {
		t.Fatal("la anterior sigue abierta")
	}
}

// Si en las últimas 24 h se descartó un CONFIG_I por su tope por minuto, Salud lo dice.
func TestHealthWarnsLimitOfConfig(t *testing.T) {
	b := newBench(t)
	there := func() bool {
		b.passes(31 * time.Second) // lo recordado
		w := b.ask(req{method: "GET", rpath: prefix + "/operacion/salud", role: "lector"})
		return strings.Contains(w.Body.String(), `"regla":"config_topado"`)
	}
	if there() {
		t.Fatal("sin tope no avisa")
	}
	b.batch(reading.Syslog, reading.SyslogData{Saved: 1, ConfigCapped: b.now().Unix() - 60}, 0)
	if !there() {
		t.Fatal("no avisó")
	}
}
