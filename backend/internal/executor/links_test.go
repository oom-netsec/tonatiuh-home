package executor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

// En un switch que no es el principal, un puerto con vecino CDP que anuncia ser switch es un enlace y está protegido
// siempre, aunque la lista no lo nombre. Un AP de vecino (troncal o no) no lo es.
func TestLinkWithOtherSwitchProtectedAlways(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/7":{"aviso":"cámara"}}`)
	ag.Set(modeOid+"."+idx(9), 1)                              // configured as a trunk: a real link
	ag.Set(capacityCDPOid+"."+idx(9)+".1", "\x00\x00\x00\x28") // Switch + IGMP
	ag.Set(nameCDPOid+"."+idx(9)+".1", "principal.casa\n\x07\x1b")
	for _, acc := range []string{"apagar", "bounce", "vlan", "poe_apagar", "poe_reiniciar", "probar_cable"} {
		p, v := "Gi0/9", "10"
		_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: acc, Port: &p, Value: &v, PIN: pin, Origin: lan, Confirmed: true})
		if f := fault.De(err); f == nil || f.Code != "protegido" || !strings.Contains(f.Message, "Enlace con principal.casa") {
			t.Errorf("%s: %v", acc, err)
		}
	}
	p := "Gi0/8" // su vecino es un AP
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}); err != nil {
		t.Error(err)
	}
	s.Wait()
	pr, err := s.Protected(ctx)
	if err != nil || pr["Gi0/9"].Warning != "Enlace con principal.casa" || len(pr["Gi0/9"].Blocks) != 6 {
		t.Error(pr, err)
	}
}

// El principal queda exactamente como hoy: fijos y protegidos.json, aunque un vecino anuncie ser switch.
func TestMainNotProtectsLinks(t *testing.T) {
	b := newBench(t)
	b.ag.Set(capacityCDPOid+"."+idx(9)+".1", "\x00\x00\x00\x28")
	b.ag.Set(nameCDPOid+"."+idx(9)+".1", "sotano.casa")
	b.good(req{action: "apagar", port: "Gi0/9"})
	if p, err := b.a.Protected(ctx); err != nil || p["Gi0/9"].Warning != "" {
		t.Error(p, err)
	}
}

// Con el switch sin contestar, los protegidos del principal no lo esperan (son su archivo), y lo disponible dice que el switch no
// contesta: así «Refrescar» no pasa del tope del núcleo y el mensaje es el de hoy.
func TestProtectedMainOfNotExpectToSwitch(t *testing.T) {
	b := newBench(t)
	b.ag.Mute(true)
	ini := time.Now()
	if p, err := b.a.Protected(ctx); err != nil || p["Gi0/7"].Warning == "" {
		t.Fatal(p, err)
	}
	if d := time.Since(ini); d > 100*time.Millisecond {
		t.Error("esperó al switch:", d)
	}
	_, err := b.a.Available(ctx)
	if f := fault.De(err); f == nil || f.Text == nil || f.Text.Key != "error.switch.no_contesta" {
		t.Error(err)
	}
	if d := time.Since(ini); d > 15*time.Second {
		t.Error(d)
	}
}

// otro switch del ejecutor: su propio agente, su lista y su diario; el PIN y el turno, los del principal.
func (b *bench) other(keyName, protected string) (*Actions, *fakeagent.Agent) {
	return b.otherWith(keyName, protected, true)
}

// otroCon: cdp dice si su tabla CDP trae un vecino (un AP en Gi0/8); sin él, con puertos arriba, no se sabe cuál es el enlace.
func (b *bench) otherWith(keyName, protected string, cdp bool) (*Actions, *fakeagent.Agent) {
	b.t.Helper()
	v := map[string]any{nameOid + ".1": "Vl1", vlansOid + ".1.1": 1}
	if cdp {
		v[capacityCDPOid+"."+idx(8)+".1"], v[nameCDPOid+"."+idx(8)+".1"] = "\x00\x00\x00\x02", "AP-Norte"
	}
	for _, n := range []int{7, 8, 9} {
		i := idx(n)
		v[nameOid+"."+i], v[adminOid+"."+i], v[operOid+"."+i], v[aliasOid+"."+i], v[vlanOid+"."+i], v[trunkOid+"."+i] = fmt.Sprintf("Gi0/%d", n), 1, 1, "", 1, 2
	}
	ag := fakeagent.New(b.t, v)
	ag.React(reaction)
	c, err := snmp.New(snmp.Config{Host: "127.0.0.1", Port: ag.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: fakeagent.Priv, Wait: 150 * time.Millisecond})
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(c.Close)
	rpath := filepath.Join(b.dir, "protegidos-"+keyName+".json")
	if protected != "" {
		os.WriteFile(rpath, []byte(protected), 0o600)
	}
	a, err := New(Config{Key: keyName, Turn: b.a.turn, Protected: rpath, Journal: filepath.Join(b.dir, "acciones-"+keyName+".jsonl"), LAN: b.a.c.LAN, VPN: b.a.c.VPN},
		c, b.a.guard, slog.New(slog.DiscardHandler), b.clock.now)
	if err != nil {
		b.t.Fatal("otro switch sin lista no detiene al ejecutor:", err)
	}
	a.wait = b.a.wait
	return a, ag
}

func TestOtherSwitchWithoutListNotWrites(t *testing.T) {
	for _, list := range []string{"", "{}", "no es json"} {
		b := newBench(t)
		s, ag := b.other("sotano", list)
		p := "Gi0/9"
		_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan})
		if f := fault.De(err); f == nil || f.HTTP != 503 || len(ag.Writes()) != 0 {
			t.Errorf("%q: %v %v", list, err, ag.Writes())
		}
		b.good(req{action: "apagar"}) // el principal, como siempre
	}
}

func TestOtherSwitchWithListFixedWithoutMainOf(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`)
	p := "Gi0/7" // en el principal está protegido; aquí es un puerto cualquiera
	e, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan})
	if err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Wait()
	if ag.Value(adminOid+"."+idx(7)) != 2 || b.ag.Value(adminOid+"."+idx(7)) != 1 {
		t.Error("se escribió en el que no era")
	}
	if x, err := s.State(e.ID); err != nil || x.Phase != orders.Done || x.Switch != "sotano" {
		t.Error(x, err)
	}
	p = "Gi0/9"
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}); fault.De(err) == nil || fault.De(err).Code != "protegido" {
		t.Error(err)
	}
	if b.a.turn != s.turn {
		t.Error("una a la vez en toda la casa: el turno es el mismo")
	}
}

// Las rutas del ejecutor con dos switches: lo que se pide va al de su clave y se encuentra por id; una clave que no hay no existe.
func TestRoutesWithTwoSwitches(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`)
	rpath := filepath.Join(t.TempDir(), "e.sock")
	l, err := signing.Listen(rpath)
	if err != nil {
		t.Fatal(err)
	}
	key := signing.Key("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: signing.Require(key, time.Now, Server(b.a.guard, b.a, nil, &Light{}, nil, Other{Key: "sotano", A: s}))}
	go srv.Serve(l)
	defer srv.Close()
	cl := signing.NewClient(rpath, key)
	var keys []string
	if err := cl.Request(ctx, "GET", "/switches", nil, &keys); err != nil || strings.Join(keys, ",") != "switch,sotano" {
		t.Error(keys, err)
	}
	p := "Gi0/7"
	var e orders.State
	if err := cl.Request(ctx, "POST", "/acciones", orders.Action{Switch: "sotano", ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}, &e); err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Wait()
	if ag.Value(adminOid+"."+idx(7)) != 2 || b.ag.Value(adminOid+"."+idx(7)) != 1 {
		t.Error("se escribió en el que no era")
	}
	var x orders.State
	if err := cl.Request(ctx, "GET", "/acciones/"+e.ID, nil, &x); err != nil || x.Phase != orders.Done {
		t.Error(x, err)
	}
	if err := cl.Request(ctx, "POST", "/acciones", orders.Action{Switch: "nada", ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}, nil); fault.De(err) == nil || fault.De(err).HTTP != 404 {
		t.Error(err)
	}
	var prot map[string]orders.Protected
	if err := cl.Request(ctx, "GET", "/protegidos?switch=sotano", nil, &prot); err != nil || prot["Gi0/9"].Warning != "cámara" || prot["Gi0/7"].Warning != "" {
		t.Error(prot, err)
	}
	if err := cl.Request(ctx, "GET", "/protegidos", nil, &prot); err != nil || prot["Gi0/7"].Warning == "" {
		t.Error("el principal, con sus fijos:", prot, err)
	}
}

// Sin su lista, sus acciones disponibles dicen por qué no (sin_protegidos), puerto por puerto.
func TestOtherSwitchWithoutListSaysThatNot(t *testing.T) {
	b := newBench(t)
	s, _ := b.other("sotano", "")
	d, err := s.Available(ctx)
	if err != nil || len(d) != 4 {
		t.Fatal(d, err)
	}
	for _, x := range d {
		if x.NotReason == nil || *x.NotReason != orders.NoProtected || len(x.Actions) != 0 {
			t.Errorf("%+v", x)
		}
	}
}

// sinCDP: un switch cuya tabla CDP no se deja leer.
type noCDP struct{ device }

func (s noCDP) Table(ctx context.Context, oid string) (map[string]snmp.Value, error) {
	if strings.HasPrefix(oid, ".1.3.6.1.4.1.9.9.23.") {
		return nil, errors.New("sin permiso")
	}
	return s.device.Table(ctx, oid)
}

// Sin poder leer CDP no se sabe cuál es el enlace: a otro switch no se le escribe (sin_cdp). Una tabla vacía con puertos arriba es lo
// mismo (la vista no la deja ver). El principal sigue como hoy.
func TestOtherSwitchWithoutCdpNotWrites(t *testing.T) {
	b := newBench(t)
	s, ag := b.otherWith("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`, false)
	p := "Gi0/7"
	ask := func(a *Actions) error {
		_, err := a.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan})
		return err
	}
	for name, a := range map[string]*Actions{"vacía con puertos arriba": s, "lectura fallida": b.with(s, noCDP{s.e})} {
		if f := fault.De(ask(a)); f == nil || f.HTTP != 503 || !strings.Contains(f.Message, "CDP") {
			t.Errorf("%s: %v", name, f)
		}
		d, err := a.Available(ctx)
		if err != nil || d[1].NotReason == nil || *d[1].NotReason != orders.NoCDP {
			t.Errorf("%s: %+v %v", name, d, err)
		}
	}
	if len(ag.Writes()) != 0 {
		t.Error(ag.Writes())
	}
	ag.Set(capacityCDPOid+"."+idx(8)+".1", "\x00\x00\x00\x02") // con un vecino que se lee, ya se sabe
	ag.Set(nameCDPOid+"."+idx(8)+".1", "AP-Norte")
	s.mu.Lock()
	s.seen = nil
	s.mu.Unlock()
	if err := ask(s); err != nil {
		t.Error(err)
	}
	s.Wait()
	main := b.with(b.a, noCDP{b.a.e}) // el principal no lee de más: sin CDP escribe como siempre
	b.a = main
	b.good(req{action: "apagar"})
}

// con: las mismas acciones sobre otro equipo (para fallar a propósito una lectura).
func (b *bench) with(a *Actions, e device) *Actions {
	b.t.Helper()
	x, err := New(a.c, e, a.guard, slog.New(slog.DiscardHandler), b.clock.now)
	if err != nil {
		b.t.Fatal(err)
	}
	x.wait = a.wait
	return x
}

// ocupado dice qué acción tiene el turno, en qué switch y en qué puerto, aunque sea de otro switch.
func TestBusySaysWhoAndWhere(t *testing.T) {
	b := newBench(t)
	s, _ := b.other("sotano", `{"Gi0/9":{"aviso":"cámara"}}`)
	p := "Gi0/7"
	b.a.turn.Lock()
	b.a.turn.set(&orders.State{ID: ids.New(), Action: "bounce", Port: text("Gi0/5"), Start: b.clock.now(), LastsS: 60})
	_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan})
	if f := fault.De(err); f == nil || f.Code != "ocupado" || !strings.Contains(f.Message, "Gi0/5") || !strings.Contains(f.Message, "switch") {
		t.Error(err)
	}
	b.a.turn.set(&orders.State{ID: ids.New(), Switch: "sotano", Action: "apagar", Port: text("Gi0/7"), Start: b.clock.now(), LastsS: 60})
	_, err = b.ask(req{action: "apagar"})
	if f := fault.De(err); f == nil || f.Code != "ocupado" || !strings.Contains(f.Message, "sotano") || !strings.Contains(f.Message, "Gi0/7") {
		t.Error(err)
	}
	b.a.turn.set(nil)
	b.a.turn.Unlock()
}

// Las copias TFTP de varios switches van una a la vez: todas usan el mismo receptor.
func TestArchivesAToTime(t *testing.T) {
	var turn sync.Mutex
	a := &Copier{Published: true, Turn: &turn}
	turn.Lock()
	defer turn.Unlock()
	if _, err := a.Copy(ctx, orders.Running); fault.De(err) == nil || fault.De(err).Code != "ocupado" {
		t.Error(err)
	}
}

// DELETE /permisos/{id} toca solo el archivo del switch de ese permiso; un plan para otro switch se niega.
func TestPermissionAndPlanOfOtherSwitch(t *testing.T) {
	b := newBench(t)
	s, _ := b.other("sotano", `{"Gi0/9":{"aviso":"cámara"}}`)
	id := ids.New()
	s.perm.l = []orders.Permission{{ID: id, Switch: "sotano", Action: "apagar", Port: "Gi0/7"}}
	rpath := filepath.Join(t.TempDir(), "e.sock")
	l, err := signing.Listen(rpath)
	if err != nil {
		t.Fatal(err)
	}
	key := signing.Key("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: signing.Require(key, time.Now, Server(b.a.guard, b.a, nil, &Light{}, nil, Other{Key: "sotano", A: s}))}
	go srv.Serve(l)
	defer srv.Close()
	cl := signing.NewClient(rpath, key)
	if err := cl.Request(ctx, "DELETE", "/permisos/"+id, nil, nil); err != nil || len(s.Permissions()) != 0 {
		t.Fatal(err, s.Permissions())
	}
	if _, err := os.Stat(b.a.permissionsPath()); !errors.Is(err, os.ErrNotExist) {
		t.Error("se escribió el archivo del principal:", err)
	}
	if err := cl.Request(ctx, "POST", "/planes", orders.Plan{Switch: "sotano", ID: ids.New(), Port: "Gi0/7", PIN: pin, Origin: lan}, nil); fault.De(err) == nil || fault.De(err).Code != "solo_acciones" {
		t.Error(err)
	}
}

// Audit 0.3 E3: a device on an access port could make its own port «protected» by announcing itself as a switch over CDP, and the
// owner could no longer turn it off. CDP only protects a port configured as a trunk; the neighbor's name arrives cleaned.
func TestCdpFakeNotProtectsItsPort(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/7":{"aviso":"cámara"}}`)
	ag.Set(capacityCDPOid+"."+idx(8)+".1", "\x00\x00\x00\x28") // it says it is a switch, on an access port
	ag.Set(nameCDPOid+"."+idx(8)+".1", "principal.casa")
	p := "Gi0/8"
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}); err != nil {
		t.Fatal("an access port is not a link because its device says so:", err)
	}
	s.Wait()
	if pr, err := s.Protected(ctx); err != nil || pr["Gi0/8"].Warning != "" {
		t.Fatal(pr, err)
	}
}
