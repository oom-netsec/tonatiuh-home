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

// On a switch that is not the main one, a port whose CDP neighbor announces itself as a switch is a link and is always
// protected, even if the list does not name it. An AP neighbor (trunk or not) is not.
func TestLinkWithOtherSwitchProtectedAlways(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/7":{"warning":"cámara"}}`)
	ag.Set(modeOid+"."+idx(9), 1)                              // configured as a trunk: a real link
	ag.Set(capacityCDPOid+"."+idx(9)+".1", "\x00\x00\x00\x28") // Switch + IGMP
	ag.Set(nameCDPOid+"."+idx(9)+".1", "principal.casa\n\x07\x1b")
	for _, acc := range []string{"off", "bounce", "vlan", "poe_off", "poe_restart", "cable_test"} {
		p, v := "Gi0/9", "10"
		_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: acc, Port: &p, Value: &v, PIN: pin, Origin: lan, Confirmed: true})
		if f := fault.From(err); f == nil || f.Code != "protected" || !strings.Contains(f.Message, "Link to principal.casa") {
			t.Errorf("%s: %v", acc, err)
		}
	}
	p := "Gi0/8" // its neighbor is an AP
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}); err != nil {
		t.Error(err)
	}
	s.Wait()
	pr, err := s.Protected(ctx)
	if err != nil || pr["Gi0/9"].Warning != "Link to principal.casa" || len(pr["Gi0/9"].Blocks) != 6 {
		t.Error(pr, err)
	}
}

// The main switch stays exactly as it is: fixed ports and protected.json, even if a neighbor announces itself as a switch.
func TestMainNotProtectsLinks(t *testing.T) {
	b := newBench(t)
	b.ag.Set(capacityCDPOid+"."+idx(9)+".1", "\x00\x00\x00\x28")
	b.ag.Set(nameCDPOid+"."+idx(9)+".1", "sotano.home")
	b.good(req{action: "off", port: "Gi0/9"})
	if p, err := b.a.Protected(ctx); err != nil || p["Gi0/9"].Warning != "" {
		t.Error(p, err)
	}
}

// With the switch not answering, the main switch's protected ports do not wait for it (they are its file), and the available list
// says the switch is not answering: so "Refresh" stays within the core's limit and the message is the usual one.
func TestProtectedMainOfNotExpectToSwitch(t *testing.T) {
	b := newBench(t)
	b.ag.Mute(true)
	ini := time.Now()
	if p, err := b.a.Protected(ctx); err != nil || p["Gi0/7"].Warning == "" {
		t.Fatal(p, err)
	}
	if d := time.Since(ini); d > 100*time.Millisecond {
		t.Error("waited for the switch:", d)
	}
	_, err := b.a.Available(ctx)
	if f := fault.From(err); f == nil || f.Text == nil || f.Text.Key != "error.switch.not_answering" {
		t.Error(err)
	}
	if d := time.Since(ini); d > 15*time.Second {
		t.Error(d)
	}
}

// other switch of the executor: its own agent, list and journal; the PIN and the turn are the main switch's.
func (b *bench) other(keyName, protected string) (*Actions, *fakeagent.Agent) {
	return b.otherWith(keyName, protected, true)
}

// otherWith: cdp says whether its CDP table has a neighbor (an AP on Gi0/8); without it, with ports up, which port is the link is unknown.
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
	rpath := filepath.Join(b.dir, "protected-"+keyName+".json")
	if protected != "" {
		os.WriteFile(rpath, []byte(protected), 0o600)
	}
	a, err := New(Config{Key: keyName, Turn: b.a.turn, Protected: rpath, Journal: filepath.Join(b.dir, "actions-"+keyName+".jsonl"), LAN: b.a.c.LAN, VPN: b.a.c.VPN},
		c, b.a.guard, slog.New(slog.DiscardHandler), b.clock.now)
	if err != nil {
		b.t.Fatal("another switch without a list does not stop the executor:", err)
	}
	a.wait = b.a.wait
	return a, ag
}

func TestOtherSwitchWithoutListNotWrites(t *testing.T) {
	for _, list := range []string{"", "{}", "not json"} {
		b := newBench(t)
		s, ag := b.other("sotano", list)
		p := "Gi0/9"
		_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan})
		if f := fault.From(err); f == nil || f.HTTP != 503 || len(ag.Writes()) != 0 {
			t.Errorf("%q: %v %v", list, err, ag.Writes())
		}
		b.good(req{action: "off"}) // the main one, as always
	}
}

func TestOtherSwitchWithListFixedWithoutMainOf(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/9":{"blocks":["off"],"warning":"cámara"}}`)
	p := "Gi0/7" // protected on the main switch; here it is just any port
	e, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan})
	if err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Wait()
	if ag.Value(adminOid+"."+idx(7)) != 2 || b.ag.Value(adminOid+"."+idx(7)) != 1 {
		t.Error("wrote to the wrong one")
	}
	if x, err := s.State(e.ID); err != nil || x.Phase != orders.Done || x.Switch != "sotano" {
		t.Error(x, err)
	}
	p = "Gi0/9"
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}); fault.From(err) == nil || fault.From(err).Code != "protected" {
		t.Error(err)
	}
	if b.a.turn != s.turn {
		t.Error("one at a time in the whole house: the turn is the same")
	}
}

// The executor's routes with two switches: a request goes to the one with its key and is found by id; an unknown key does not exist.
func TestRoutesWithTwoSwitches(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/9":{"blocks":["off"],"warning":"cámara"}}`)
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
	if err := cl.Request(ctx, "POST", "/actions", orders.Action{Switch: "sotano", ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}, &e); err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Wait()
	if ag.Value(adminOid+"."+idx(7)) != 2 || b.ag.Value(adminOid+"."+idx(7)) != 1 {
		t.Error("wrote to the wrong one")
	}
	var x orders.State
	if err := cl.Request(ctx, "GET", "/actions/"+e.ID, nil, &x); err != nil || x.Phase != orders.Done {
		t.Error(x, err)
	}
	if err := cl.Request(ctx, "POST", "/actions", orders.Action{Switch: "nothing", ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}, nil); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Error(err)
	}
	var prot map[string]orders.Protected
	if err := cl.Request(ctx, "GET", "/protected?switch=sotano", nil, &prot); err != nil || prot["Gi0/9"].Warning != "cámara" || prot["Gi0/7"].Warning != "" {
		t.Error(prot, err)
	}
	if err := cl.Request(ctx, "GET", "/protected", nil, &prot); err != nil || prot["Gi0/7"].Warning == "" {
		t.Error("the main one, with its fixed ports:", prot, err)
	}
}

// Without its list, its available actions say why not (no protected list), port by port.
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

// noCDP: a switch whose CDP table cannot be read.
type noCDP struct{ device }

func (s noCDP) Table(ctx context.Context, oid string) (map[string]snmp.Value, error) {
	if strings.HasPrefix(oid, ".1.3.6.1.4.1.9.9.23.") {
		return nil, errors.New("no permission")
	}
	return s.device.Table(ctx, oid)
}

// Without reading CDP, which port is the link is unknown: another switch is not written to (no CDP). An empty table with ports up is
// the same (the view hides it). The main switch stays as it is.
func TestOtherSwitchWithoutCdpNotWrites(t *testing.T) {
	b := newBench(t)
	s, ag := b.otherWith("sotano", `{"Gi0/9":{"blocks":["off"],"warning":"cámara"}}`, false)
	p := "Gi0/7"
	ask := func(a *Actions) error {
		_, err := a.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan})
		return err
	}
	for name, a := range map[string]*Actions{"empty with ports up": s, "failed read": b.con(s, noCDP{s.e})} {
		if f := fault.From(ask(a)); f == nil || f.HTTP != 503 || !strings.Contains(f.Message, "CDP") {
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
	ag.Set(capacityCDPOid+"."+idx(8)+".1", "\x00\x00\x00\x02") // with a readable neighbor, it is known
	ag.Set(nameCDPOid+"."+idx(8)+".1", "AP-Norte")
	s.mu.Lock()
	s.seen = nil
	s.mu.Unlock()
	if err := ask(s); err != nil {
		t.Error(err)
	}
	s.Wait()
	main := b.con(b.a, noCDP{b.a.e}) // the main switch reads nothing extra: without CDP it writes as always
	b.a = main
	b.good(req{action: "off"})
}

// con: the same actions over another device (to fail a read on purpose).
func (b *bench) con(a *Actions, e device) *Actions {
	b.t.Helper()
	x, err := New(a.c, e, a.guard, slog.New(slog.DiscardHandler), b.clock.now)
	if err != nil {
		b.t.Fatal(err)
	}
	x.wait = a.wait
	return x
}

// busy says which action holds the turn, on which switch and port, even if it is on another switch.
func TestBusySaysWhoAndWhere(t *testing.T) {
	b := newBench(t)
	s, _ := b.other("sotano", `{"Gi0/9":{"warning":"cámara"}}`)
	p := "Gi0/7"
	b.a.turn.Lock()
	b.a.turn.set(&orders.State{ID: ids.New(), Action: "bounce", Port: text("Gi0/5"), Start: b.clock.now(), LastsS: 60})
	_, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan})
	if f := fault.From(err); f == nil || f.Code != "busy" || !strings.Contains(f.Message, "Gi0/5") || !strings.Contains(f.Message, "switch") {
		t.Error(err)
	}
	b.a.turn.set(&orders.State{ID: ids.New(), Switch: "sotano", Action: "off", Port: text("Gi0/7"), Start: b.clock.now(), LastsS: 60})
	_, err = b.ask(req{action: "off"})
	if f := fault.From(err); f == nil || f.Code != "busy" || !strings.Contains(f.Message, "sotano") || !strings.Contains(f.Message, "Gi0/7") {
		t.Error(err)
	}
	b.a.turn.set(nil)
	b.a.turn.Unlock()
}

// TFTP copies from several switches go one at a time: they all use the same receiver.
func TestArchivesAToTime(t *testing.T) {
	var turn sync.Mutex
	a := &Copier{Published: true, Turn: &turn}
	turn.Lock()
	defer turn.Unlock()
	if _, err := a.Copy(ctx, orders.Running); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
}

// DELETE /permissions/{id} touches only the file of that permission's switch; a plan for another switch is refused.
func TestPermissionAndPlanOfOtherSwitch(t *testing.T) {
	b := newBench(t)
	s, _ := b.other("sotano", `{"Gi0/9":{"warning":"cámara"}}`)
	id := ids.New()
	s.perm.l = []orders.Permission{{ID: id, Switch: "sotano", Action: "off", Port: "Gi0/7"}}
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
	if err := cl.Request(ctx, "DELETE", "/permissions/"+id, nil, nil); err != nil || len(s.Permissions()) != 0 {
		t.Fatal(err, s.Permissions())
	}
	if _, err := os.Stat(b.a.permissionsPath()); !errors.Is(err, os.ErrNotExist) {
		t.Error("the main switch's file was written:", err)
	}
	if err := cl.Request(ctx, "POST", "/plans", orders.Plan{Switch: "sotano", ID: ids.New(), Port: "Gi0/7", PIN: pin, Origin: lan}, nil); fault.From(err) == nil || fault.From(err).Code != "actions_only" {
		t.Error(err)
	}
}

// Audit 0.3 E3: a device on an access port could make its own port "protected" by announcing itself as a switch over CDP, and the
// owner could no longer turn it off. CDP only protects a port configured as a trunk; the neighbor's name arrives cleaned.
func TestCdpFakeNotProtectsItsPort(t *testing.T) {
	b := newBench(t)
	s, ag := b.other("sotano", `{"Gi0/7":{"warning":"cámara"}}`)
	ag.Set(capacityCDPOid+"."+idx(8)+".1", "\x00\x00\x00\x28") // it says it is a switch, on an access port
	ag.Set(nameCDPOid+"."+idx(8)+".1", "main.home")
	p := "Gi0/8"
	if _, err := s.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}); err != nil {
		t.Fatal("an access port is not a link because its device says so:", err)
	}
	s.Wait()
	if pr, err := s.Protected(ctx); err != nil || pr["Gi0/8"].Warning != "" {
		t.Fatal(pr, err)
	}
}
