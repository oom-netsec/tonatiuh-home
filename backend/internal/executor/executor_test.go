package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/fakeagent"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

var ctx = context.Background()

const pin, lan, vpn = "482913", "192.0.2.60", "198.51.100.5"

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (r *clock) now() time.Time         { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *clock) passes(d time.Duration) { r.mu.Lock(); r.t = r.t.Add(d); r.mu.Unlock() }

type bench struct {
	t      *testing.T
	a      *Actions
	ag     *fakeagent.Agent
	clock  *clock
	dir    string
	client *snmp.Client
	mu     sync.Mutex
	waits  []time.Duration
}

func idx(n int) string { return strconv.Itoa(10100 + n) }

func pinFile(t *testing.T, dir string) string {
	t.Helper()
	h, err := hashWith(pin, []byte("0123456789abcdef"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	r := filepath.Join(dir, "pin.env")
	os.WriteFile(r, []byte("# PIN\nPIN_HASH="+h+"\n"), 0o600)
	return r
}

func newBench(t *testing.T) *bench {
	t.Helper()
	v := map[string]any{nameOid + ".1": "Vl1", vlansOid + ".1.1": 1, vlansOid + ".1.2": 1, vlansOid + ".1.10": 1, vlansOid + ".1.1002": 1}
	for _, p := range []struct {
		n, admin, oper, trunk int
		poe                   bool
	}{{n: 7, admin: 1, oper: 1, trunk: 2, poe: true}, {n: 8, admin: 1, oper: 1, trunk: 2, poe: true}, {n: 5, admin: 1, oper: 1, trunk: 2, poe: true}, {n: 9, admin: 1, oper: 1, trunk: 1, poe: true}, {n: 16, admin: 2, oper: 2, trunk: 2, poe: false}} {
		i := idx(p.n)
		v[nameOid+"."+i], v[adminOid+"."+i], v[operOid+"."+i] = fmt.Sprintf("Gi0/%d", p.n), p.admin, p.oper
		v[aliasOid+"."+i], v[vlanOid+"."+i], v[trunkOid+"."+i] = "", 1, p.trunk
		if p.poe {
			v[fmt.Sprintf("%s.1.%d", poeOid, p.n)], v[fmt.Sprintf("%s.1.%d", estPoEOid, p.n)] = 1, 3
		}
	}
	b := &bench{t: t, ag: fakeagent.New(t, v), clock: &clock{t: time.Unix(1_800_000_000, 0)}, dir: t.TempDir()}
	b.ag.React(reaction)
	var err error
	if b.client, err = snmp.New(snmp.Config{Host: "127.0.0.1", Port: b.ag.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: fakeagent.Priv, Wait: 150 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.client.Close)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/7":{"blocks":["off","bounce","cable_test","poe_off","poe_restart","vlan"],"warning":"TP-Link"},"Gi0/8":{"blocks":["vlan"],"warning":"se corta internet","vpnBlocks":["off"]}}`), 0o600)
	b.restart()
	return b
}

func (b *bench) restart() {
	b.t.Helper()
	a, err := New(Config{Protected: filepath.Join(b.dir, "protected.json"), Journal: filepath.Join(b.dir, "actions.jsonl"),
		LAN: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, VPN: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}},
		b.client, NewGuard(pinFile(b.t, b.dir), b.clock.now), slog.New(slog.DiscardHandler), b.clock.now)
	if err != nil {
		b.t.Fatal(err)
	}
	a.wait = func(_ context.Context, d time.Duration) {
		b.mu.Lock()
		b.waits = append(b.waits, d)
		b.mu.Unlock()
		b.clock.passes(d)
	}
	b.a = a
}

// reaction: the link follows the administrative state and the copy finishes at once.
func reaction(v map[string]any, e fakeagent.Write) (bool, error) {
	if p, there := strings.CutPrefix(e.OID, adminOid+"."); there {
		v[operOid+"."+p] = map[any]int{1: 1, 2: 2}[e.Value]
	}
	if f, there := strings.CutPrefix(e.OID, archiveOid+".14."); there && e.Value == 4 {
		v[archiveOid+".10."+f] = successArchive
	}
	return false, nil
}

type req struct {
	action, port, pin, origin string
	value                     *string
	confirmed                 bool
}

func text(s string) *string { return &s }

func (b *bench) ask(p req) (orders.State, error) {
	b.t.Helper()
	if p.port == "" && p.action != "save" {
		p.port = "Gi0/5"
	}
	if p.pin == "" {
		p.pin = pin
	}
	if p.origin == "" {
		p.origin = lan
	}
	o := orders.Action{ID: ids.New(), Action: p.action, Value: p.value, PIN: p.pin, Origin: p.origin, Confirmed: p.confirmed}
	if p.port != "" {
		o.Port = &p.port
	}
	e, err := b.a.Run(ctx, o)
	if err != nil {
		return e, err
	}
	b.a.Wait()
	e, err = b.a.State(o.ID)
	fields := map[string]string{}
	if e.Detail != "" {
		fields["detail"] = e.Detail
	}
	if p.action != "vlan" && p.action != "description" {
		for k, v := range map[string]*string{"before": e.Before, "after": e.After} {
			if v != nil {
				fields[k] = *v
			}
		}
	}
	if m := catalog.Same(e.Texts, fields); m != nil {
		b.t.Errorf("%s: %v", p.action, m)
	}
	return e, err
}

func (b *bench) good(p req) orders.State {
	b.t.Helper()
	e, err := b.ask(p)
	if err != nil || e.Phase != orders.Done {
		b.t.Fatalf("%+v %v", e, err)
	}
	return e
}

func code(err error) int {
	if f := fault.From(err); f != nil {
		return f.HTTP
	}
	return 0
}

func (b *bench) en(oid string) (r []any) {
	for _, e := range b.ag.Writes() {
		if e.OID == oid {
			r = append(r, e.Value)
		}
	}
	return r
}

func TestOffVerifies(t *testing.T) {
	b := newBench(t)
	e := b.good(req{action: "off"})
	if view(e.Before) != "up" || view(e.After) != "off" || *e.Port != "Gi0/5" || e.End == nil {
		t.Fatalf("%+v", e)
	}
	if !slices.Equal(b.en(adminOid+"."+idx(5)), []any{2}) {
		t.Fatal(b.ag.Writes())
	}
	if e = b.good(req{action: "on"}); view(e.After) != "up" {
		t.Fatalf("%+v", e)
	}
}

func TestIfNotRemainedNotSaysThatIf(t *testing.T) {
	b := newBench(t)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) { return true, nil }) // applies and does not answer: unknown
	if e, err := b.ask(req{action: "off"}); err != nil || e.Phase != orders.Failed || e.Detail != notAnswers || !strings.Contains(e.Raw, "SNMP") {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestBounce(t *testing.T) {
	b := newBench(t)
	b.good(req{action: "bounce"})
	if !slices.Equal(b.en(adminOid+"."+idx(5)), []any{2, 1}) || !slices.Contains(b.waits, offWait) {
		t.Fatal(b.ag.Writes(), b.waits)
	}
}

func TestBounceOffOfNotEnables(t *testing.T) {
	b := newBench(t)
	e, err := b.ask(req{action: "bounce", port: "Gi0/16"})
	if err != nil || e.Phase != orders.Failed || !strings.Contains(e.Detail, "Bring up") || len(b.ag.Writes()) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestBounceNeverToAverages(t *testing.T) {
	n := 0
	for name, c := range map[string]struct {
		reacts func(v map[string]any, e fakeagent.Write) (bool, error)
		phase  string
		detail string
		admin  int
	}{
		"off applied but did not answer": {reacts: func(v map[string]any, e fakeagent.Write) (bool, error) {
			_, _ = reaction(v, e)
			return e.Value == 2, nil
		}, phase: orders.Done, detail: "", admin: 1},
		"on fails once": {reacts: func(v map[string]any, e fakeagent.Write) (bool, error) {
			if e.Value == 1 {
				if n++; n == 1 {
					return false, errors.New("no")
				}
			}
			return reaction(v, e)
		}, phase: orders.Done, detail: "", admin: 1},
		"on never takes": {reacts: func(v map[string]any, e fakeagent.Write) (bool, error) {
			if e.Value == 1 {
				return false, errors.New("no")
			}
			return reaction(v, e)
		}, phase: orders.Failed, detail: "stayed down", admin: 2},
		"the link does not come back": {reacts: func(v map[string]any, e fakeagent.Write) (bool, error) {
			v[operOid+"."+idx(5)] = 2
			return false, nil
		}, phase: orders.Failed, detail: "the link didn't come back", admin: 1},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.ag.React(c.reacts)
			e, err := b.ask(req{action: "bounce"})
			if err != nil || e.Phase != c.phase || !strings.Contains(e.Detail, c.detail) || b.ag.Value(adminOid+"."+idx(5)) != c.admin {
				t.Fatalf("%+v %v admin=%v", e, err, b.ag.Value(adminOid+"."+idx(5)))
			}
		})
	}
}

func TestFinalReadingFailureUnknownSays(t *testing.T) {
	b := newBench(t)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if e.Value == 1 {
			delete(v, adminOid+"."+idx(5))
			delete(v, operOid+"."+idx(5))
			return false, nil
		}
		return reaction(v, e)
	})
	b.a.e = afterDeletes{b.a.e, b.ag}
	e, err := b.ask(req{action: "bounce"})
	if err != nil || e.Phase != orders.Failed || !strings.Contains(e.Detail, "unknown") || !slices.Equal(b.en(adminOid+"."+idx(5)), []any{2, 1}) {
		t.Fatalf("%+v %v", e, err)
	}
}

// afterDeletes: after turning on, the switch stops answering.
type afterDeletes struct {
	device
	ag *fakeagent.Agent
}

func (x afterDeletes) Write(ctx context.Context, c ...snmp.Change) error {
	err := x.device.Write(ctx, c...)
	if c[0].Value == 1 {
		x.ag.Mute(true)
	}
	return err
}

func TestPoe(t *testing.T) {
	b := newBench(t)
	if e := b.good(req{action: "poe_restart"}); view(e.After) != "on" || !slices.Equal(b.en(poeOid+".1.5"), []any{2, 1}) {
		t.Fatalf("%+v", e)
	}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) { return e.Value == 2, nil })
	if e := b.good(req{action: "poe_restart"}); view(e.After) != "on" {
		t.Fatalf("%+v", e)
	}
	b.ag.React(reaction)
	if e := b.good(req{action: "poe_off"}); view(e.Before) != "on" || view(e.After) != "off" {
		t.Fatalf("%+v", e)
	}
}

func TestProtected(t *testing.T) {
	b := newBench(t)
	for _, a := range []string{"off", "bounce", "vlan", "poe_off", "poe_restart", "cable_test"} {
		if _, err := b.ask(req{action: a, port: "Gi0/7", value: text("10"), confirmed: true}); code(err) != 403 {
			t.Fatal(a, err)
		}
	}
	if _, err := b.ask(req{action: "vlan", port: "Gi0/8", value: text("10"), confirmed: true}); code(err) != 403 { // the modem's, by the list
		t.Fatal(err)
	}
	for _, p := range []string{"gi0/7", "Gi0/07", "GigabitEthernet0/7", " Gi0/7", "Gi0/7\x00", "10107", "Vl1"} {
		if _, err := b.ask(req{action: "off", port: p, confirmed: true}); code(err) != 400 {
			t.Fatalf("%q %v", p, err)
		}
	}
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{mal`), 0o600)
	if _, err := b.ask(req{action: "off"}); code(err) != 503 {
		t.Fatal("without the list nothing is touched", err)
	}
	os.Remove(filepath.Join(b.dir, "protected.json"))
	if _, err := b.ask(req{action: "off"}); code(err) != 503 {
		t.Fatal("without the list nothing is touched", err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal(b.ag.Writes())
	}
}

func TestIndexChangeOfPort(t *testing.T) {
	b := newBench(t)
	if _, err := b.a.Available(ctx); err != nil { // leaves the view in memory
		t.Fatal(err)
	}
	b.ag.Set(nameOid+"."+idx(5), "Gi0/7") // the switch restarted and renumbered
	e, err := b.ask(req{action: "off"})
	if err != nil || e.Phase != orders.Failed || len(b.ag.Writes()) != 0 {
		t.Fatalf("wrote to another port: %+v %v", e, err)
	}
}

func TestWarningAsksConfirm(t *testing.T) {
	b := newBench(t)
	_, err := b.ask(req{action: "off", port: "Gi0/8"})
	if code(err) != 428 || !strings.Contains(err.Error(), "se corta internet") {
		t.Fatal(err)
	}
	b.good(req{action: "off", port: "Gi0/8", confirmed: true})
}

func TestVpn(t *testing.T) {
	b := newBench(t)
	if _, err := b.ask(req{action: "off", port: "Gi0/8", origin: vpn, confirmed: true}); code(err) != 403 {
		t.Fatal(err)
	}
	b.good(req{action: "bounce", port: "Gi0/8", origin: vpn, confirmed: true})
	for _, o := range []string{"172.17.0.1", "no-es-ip", "203.0.113.4", "::1"} {
		if _, err := b.ask(req{action: "off", origin: o}); code(err) != 403 {
			t.Fatal(o, err)
		}
	}
	b.good(req{action: "off", origin: "::ffff:192.0.2.60"})
}

func TestPin(t *testing.T) {
	b := newBench(t)
	for i, p := range []string{"000000", "  ", "1", "x", strings.Repeat("9", 100)} {
		_, err := b.ask(req{action: "off", pin: p})
		if code(err) != 401 || (fault.From(err).Detail["block"] == true) != (i == 4) {
			t.Fatal(i, err, fault.From(err).Detail)
		}
	}
	if _, err := b.ask(req{action: "off"}); code(err) != 423 {
		t.Fatal(err)
	}
	if err := b.a.guard.Verify(pin); code(err) != 423 {
		t.Fatal("the lock applies to everything", err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal("touched the switch")
	}
	b.clock.passes(block + time.Second)
	b.good(req{action: "off"})
	for range 4 {
		b.ask(req{action: "off", pin: "1"})
	}
	b.good(req{action: "on"}) // a success resets the count
	for range 4 {
		b.ask(req{action: "off", pin: "1"})
	}
	b.good(req{action: "off"})
}

func TestConcurrentPin(t *testing.T) {
	g := NewGuard(pinFile(t, t.TempDir()), time.Now)
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := map[int]int{}
	for range 20 {
		wg.Go(func() { err := g.Verify("000000"); mu.Lock(); n[code(err)]++; mu.Unlock() })
	}
	wg.Wait()
	if n[401] != 5 || n[423] != 15 {
		t.Fatal(n)
	}
}

func TestFormatOfPinOfToday(t *testing.T) {
	h, _ := hashWith("123456", make([]byte, 16), 1000)
	if h != "pbkdf2_sha256$1000$00000000000000000000000000000000$c4b2f911865b1a55abf7deb663563bef104af632bfc246b91581ea0eac11630f" { // computed with legado/app/catalyst/pin.py
		t.Fatal(h)
	}
	d := t.TempDir()
	for name, v := range map[string]string{"empty": "", "text": "PIN_HASH=texto\n", "zero": "PIN_HASH=pbkdf2_sha256$0$" + strings.Repeat("0", 32) + "$" + strings.Repeat("0", 64)} {
		os.WriteFile(filepath.Join(d, "p"), []byte(v), 0o600)
		g := NewGuard(filepath.Join(d, "p"), time.Now)
		if g.Active() || code(g.Verify("123456")) != 503 {
			t.Fatal(name)
		}
	}
	if NewGuard("/no/existe", time.Now).Active() {
		t.Fatal()
	}
}

func TestValidations(t *testing.T) {
	b := newBench(t)
	for _, p := range []req{{action: "description", value: text(strings.Repeat("x", 65))}, {action: "description", value: text("cámara")}, {action: "description", value: text("a\nb")},
		{action: "vlan", value: text("99")}, {action: "vlan", port: "Gi0/9", value: text("10")}, {action: "formatear"}, {action: "off", port: "Gi0/99"},
		{action: "poe_off", port: "Gi0/16"}, {action: "vlan", value: text("diez")}, {action: "vlan"}, {action: "vlan", value: text("1002")}, {action: "save", port: "Gi0/5"}, {action: "off", port: "{}"}} {
		if _, err := b.ask(p); code(err) != 400 {
			t.Fatalf("%+v %v", p, err)
		}
	}
	if _, err := b.a.Run(ctx, orders.Action{Action: "save", PIN: pin, Origin: lan}); code(err) != 400 {
		t.Fatal("no id", err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal(b.ag.Writes())
	}
}

func TestDescriptionYvlan(t *testing.T) {
	b := newBench(t)
	if e := b.good(req{action: "description", value: text(`Camara "patio" \ 1`)}); view(e.After) != `Camara "patio" \ 1` {
		t.Fatalf("%+v", e)
	}
	if e := b.good(req{action: "vlan", value: text("10")}); view(e.Before) != "1" || view(e.After) != "10" {
		t.Fatalf("%+v", e)
	}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) { return false, errors.New("notWritable") })
	if e, err := b.ask(req{action: "vlan", value: text("2")}); err != nil || e.Phase != orders.Failed {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestSave(t *testing.T) {
	b := newBench(t)
	if e := b.good(req{action: "save"}); e.Port != nil {
		t.Fatalf("%+v", e)
	}
	w := b.ag.Writes()
	if len(w) != 4 || w[3].Value != 6 {
		t.Fatal("the temporary row is always destroyed", w)
	}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if f, there := strings.CutPrefix(e.OID, archiveOid+".14."); there && e.Value == 4 {
			v[archiveOid+".10."+f] = failureArchive
		}
		return false, nil
	})
	if e, _ := b.ask(req{action: "save"}); e.Phase != orders.Failed || !strings.Contains(e.Detail, "error while saving") {
		t.Fatalf("%+v", e)
	}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if f, there := strings.CutPrefix(e.OID, archiveOid+".14."); there {
			v[archiveOid+".10."+f] = 2
		}
		return false, nil
	})
	if e, _ := b.ask(req{action: "save"}); !strings.Contains(e.Detail, "timed out") {
		t.Fatalf("%+v", e)
	}
}

func TestTestCable(t *testing.T) {
	b := newBench(t)
	i := idx(5)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if e.OID == cableOid+".1."+i {
			e.Value = 2
			v[cableOid+".2."+i], v[cableOid+".4."+i] = 1, 1
			for pair := 1; pair <= 4; pair++ {
				for col, x := range map[int]int{3: 12, 5: -1, 7: 2, 8: 2} {
					v[fmt.Sprintf("%s.%d.%s.%d", pairCableOid, col, i, pair)] = x
				}
			}
			v[fmt.Sprintf("%s.8.%s.3", pairCableOid, i)], v[fmt.Sprintf("%s.5.%s.3", pairCableOid, i)] = 5, 7
		}
		return false, nil
	})
	e := b.good(req{action: "cable_test"})
	if e.Detail != view(e.After) {
		t.Fatal(e.Detail)
	}
	if view(e.After) != "pair 1-2 ok (12 m) · pair 3-6 ok (12 m) · pair 4-5 open at 7 m · pair 7-8 ok (12 m)" {
		t.Fatal(view(e.After))
	}
	// What the distance is: the length of the good pair, the distance to the fault of the open one
	pp, _ := e.Texts["after"].Data["pairs"].([]texts.Pair)
	if len(pp) != 4 || pp[0].IsDistance == nil || *pp[0].IsDistance != "length" || pp[2].IsDistance == nil || *pp[2].IsDistance != "failure" {
		t.Fatalf("%+v", pp)
	}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		v[cableOid+".2."+i] = 6
		return false, nil
	})
	if e, _ = b.ask(req{action: "cable_test"}); !strings.Contains(e.Detail, "shut down") {
		t.Fatalf("%+v", e)
	}
}

func TestAToTimeAndSurvivesToThatRequested(t *testing.T) {
	b := newBench(t)
	continues, entered := make(chan struct{}), make(chan struct{})
	var one sync.Once
	b.a.wait = func(context.Context, time.Duration) { one.Do(func() { close(entered); <-continues }) }
	c, cancel := context.WithCancel(ctx)
	p := "Gi0/5"
	o := orders.Action{ID: ids.New(), Action: "bounce", Port: &p, PIN: pin, Origin: lan}
	e, err := b.a.Run(c, o)
	if err != nil || e.Phase != orders.InProgress {
		t.Fatalf("%+v %v", e, err)
	}
	<-entered
	cancel() // the core left in the middle of the action
	if _, err := b.a.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}); code(err) != 409 {
		t.Fatal(err)
	}
	close(continues)
	b.a.Wait()
	if e, _ = b.a.State(o.ID); e.Phase != orders.Done || b.ag.Value(adminOid+"."+idx(5)) != 1 {
		t.Fatalf("%+v", e)
	}
	b.a.wait = func(context.Context, time.Duration) {}
	b.good(req{action: "off"})
}

type blowsUp struct{ device }

func (blowsUp) Write(context.Context, ...snmp.Change) error { panic("odd value") }

func TestUnexpectedErrorFinalHas(t *testing.T) {
	b := newBench(t)
	good := b.a.e
	b.a.e = blowsUp{b.a.e}
	if e, err := b.ask(req{action: "off"}); err != nil || e.Phase != orders.Failed {
		t.Fatalf("%+v %v", e, err)
	}
	b.a.e = good
	b.good(req{action: "off"}) // the turn was freed
}

func TestJournalSurvivesARestart(t *testing.T) {
	b := newBench(t)
	e := b.good(req{action: "off"})
	cut := orders.State{ID: ids.New(), Action: "bounce", Phase: orders.InProgress, Start: time.Now()}
	if err := b.a.remember(&cut, true); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if x, err := b.a.State(e.ID); err != nil || x.Phase != orders.Done {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err := b.a.State(cut.ID); err != nil || x.Phase != orders.Failed || !strings.Contains(x.Detail, "restarted") {
		t.Fatalf("%+v %v", x, err)
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "actions.jsonl")); strings.Contains(string(d), pin) {
		t.Fatal("the PIN ended up in the journal")
	}
	if _, err := b.a.State("x"); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestWithoutJournalNotAgoNothing(t *testing.T) {
	b := newBench(t)
	b.a.c.Journal = "/no/existe/diario"
	if _, err := b.ask(req{action: "off"}); code(err) != 503 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
}

func TestMuteSwitch(t *testing.T) {
	b := newBench(t)
	b.ag.Mute(true)
	if _, err := b.ask(req{action: "off"}); code(err) != 502 {
		t.Fatal(err)
	}
}

// Every action has a name for a person: no text shows the internal one.
func TestNamesOfActions(t *testing.T) {
	for _, a := range orders.Actions {
		if n := orders.Name(a); n == a {
			t.Error(a, "no name")
		}
	}
}

func TestAvailable(t *testing.T) {
	b := newBench(t)
	d, err := b.a.Available(ctx)
	if err != nil || len(d) != 6 || d[0].Port != nil || *d[1].Port != "Gi0/5" || *d[5].Port != "Gi0/16" {
		t.Fatalf("%v %v", d, err)
	}
	if x := d[2]; !slices.Equal(x.Actions, []string{"description"}) || view(x.Warning) != "TP-Link" {
		t.Fatalf("%+v", x)
	}
	for _, x := range d[1:] { // all of them, each once and with its reason
		l := slices.Clone(x.Actions)
		for _, n := range x.NotApplicable {
			l = append(l, n.Action)
			if m := catalog.Same(n.Texts, map[string]string{"reason": n.Reason}); m != nil {
				t.Error(m)
			}
		}
		for _, n := range x.Limited {
			if m := catalog.Same(n.Texts, map[string]string{"reason": n.Reason}); m != nil || n.State != "unchecked" || !slices.Contains(x.Actions, n.Action) {
				t.Error(m, n)
			}
		}
		slices.Sort(l)
		all := slices.DeleteFunc(slices.Clone(orders.Actions), func(a string) bool { return a == "save" })
		if slices.Sort(all); !slices.Equal(l, all) {
			t.Error(*x.Port, l)
		}
		if p := *x.Port; (p == "Gi0/8" || p == "Gi0/7") && slices.Contains(x.Actions, "vlan") {
			t.Error(p, "offers the VLAN")
		}
	}
	if _, err := b.ask(req{action: "vlan", port: "Gi0/8", value: text("10"), confirmed: true}); code(err) != 403 {
		t.Error(err)
	}
	if slices.Contains(d[4].Actions, "vlan") || slices.Contains(d[5].Actions, "poe_off") {
		t.Fatal(d)
	}
}

// The cable test: unknown until the switch runs it or rejects it for lack of permission.
func TestLimitedSeenBy(t *testing.T) {
	b := newBench(t)
	de := func() string {
		t.Helper()
		b.clock.passes(2 * currentSeen)
		d, err := b.a.Available(ctx)
		if err != nil {
			t.Fatal(err)
		}
		x, r := d[3], "offered" // Gi0/5
		if !slices.Contains(x.Actions, "cable_test") {
			r = "not offered"
		}
		for _, l := range x.Limited {
			r += " " + l.State
			if m := catalog.Same(l.Texts, map[string]string{"reason": l.Reason}); m != nil {
				t.Error(m)
			}
		}
		return r
	}
	if r := de(); r != "offered unchecked" {
		t.Fatal(r)
	}
	b.ag.React(func(map[string]any, fakeagent.Write) (bool, error) { return false, errors.New("no") })
	if e, _ := b.ask(req{action: "description", value: text("x")}); e.Phase != orders.Failed {
		t.Fatal(e)
	}
	if e, _ := b.ask(req{action: "cable_test"}); e.Phase != orders.Failed || e.Detail != rejection {
		t.Fatal(e)
	}
	if r := de(); r != "not offered rejected" {
		t.Fatal(r)
	}
	b.restart() // with the view fixed: it is offered again
	if r := de(); r != "offered unchecked" {
		t.Fatal(r)
	}
	if err := b.a.remember(&orders.State{ID: ids.New(), Action: "cable_test", Phase: orders.Done}, true); err != nil {
		t.Fatal(err)
	}
	b.restart() // known from the journal
	if r := de(); r != "offered" {
		t.Fatal(r)
	}
}

// Only what applies to the port's state: off or on, never both; the same with PoE. And after an action it is read again.
func TestAvailablePerState(t *testing.T) {
	b := newBench(t)
	de := func(port string) string {
		t.Helper()
		d, err := b.a.Available(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range d {
			if x.Port != nil && *x.Port == port {
				return strings.Join(x.Actions, " ")
			}
		}
		t.Fatal(port)
		return ""
	}
	ve := func(what, port string, si, no []string) {
		t.Helper()
		l := strings.Fields(de(port))
		for _, x := range si {
			if !slices.Contains(l, x) {
				t.Errorf("%s: %s missing from %v", what, x, l)
			}
		}
		for _, x := range no {
			if slices.Contains(l, x) {
				t.Errorf("%s: %s should not be in %v", what, x, l)
			}
		}
	}
	ve("up", "Gi0/5", []string{"off", "bounce", "cable_test", "poe_off", "poe_restart", "description", "vlan"}, []string{"on", "poe_on"})
	ve("off and without PoE", "Gi0/16", []string{"on", "description", "vlan"}, []string{"off", "bounce", "cable_test", "poe_off", "poe_on", "poe_restart"})
	b.good(req{action: "off"})
	ve("just turned off", "Gi0/5", []string{"on", "poe_off"}, []string{"off", "bounce", "cable_test"})
	b.good(req{action: "poe_off"})
	ve("without PoE", "Gi0/5", []string{"poe_on"}, []string{"poe_off", "poe_restart"})
	b.good(req{action: "on"})
	b.good(req{action: "poe_on"})
	ve("back on", "Gi0/5", []string{"off", "poe_off"}, []string{"on", "poe_on"})
}

// A successful action says how things ended, in "detail".
func TestDetailDoneOf(t *testing.T) {
	b := newBench(t)
	for _, c := range []struct {
		p      req
		detail string
	}{
		{p: req{action: "off"}, detail: "up → off"}, {p: req{action: "off"}, detail: "it already was: off"}, {p: req{action: "on"}, detail: "off → up"},
		{p: req{action: "poe_off"}, detail: "on → off"}, {p: req{action: "poe_on"}, detail: "off → on"}, {p: req{action: "vlan", value: text("10")}, detail: "1 → 10"},
		{p: req{action: "description", value: text("AP Sala")}, detail: "(empty) → AP Sala"}, {p: req{action: "bounce"}, detail: "restarted: up"}, {p: req{action: "poe_restart"}, detail: "restarted: on"},
		{p: req{action: "save"}, detail: "configuration saved"},
	} {
		if e := b.good(c.p); e.Detail != c.detail {
			t.Errorf("%s: %q, want %q", c.p.action, e.Detail, c.detail)
		}
	}
}

func TestRejectedRestartNotDoneSays(t *testing.T) {
	for _, a := range []string{"bounce", "poe_restart"} {
		b := newBench(t)
		b.ag.React(func(map[string]any, fakeagent.Write) (bool, error) { return false, errors.New("noAccess") })
		if e, err := b.ask(req{action: a}); err != nil || e.Phase != orders.Failed || !strings.Contains(e.Detail, "rejected") {
			t.Fatalf("%s: %+v %v", a, e, err)
		}
		b = newBench(t)
		b.a.e = deaf{b.a.e} // says yes and does nothing
		if e, err := b.ask(req{action: a}); err != nil || e.Phase != orders.Failed || !strings.Contains(e.Detail, "didn't shut it down") {
			t.Fatalf("%s: %+v %v", a, e, err)
		}
	}
}

type deaf struct{ device }

func (deaf) Write(context.Context, ...snmp.Change) error { return nil }

func TestProtectedWithErrorOfFinger(t *testing.T) {
	b := newBench(t)
	for _, x := range []string{`{"Gi0/5":{"bloquear":["apagar"]}}`, `{"Gi0/5":{"blocks":["cable"]}}`, `{"gi0/5":{"blocks":["off"]}}`, `{"Gi0/5":{"vpnBlocks":["x"]}}`, `{"Gi0/77":{}}`} {
		os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(x), 0o600)
		if _, err := b.ask(req{action: "off"}); code(err) != 503 {
			t.Fatal(x, err)
		}
	}
}

func TestFullJournalNotLeavesActionInProgress(t *testing.T) {
	b := newBench(t)
	var one sync.Once
	b.a.wait = func(context.Context, time.Duration) {
		one.Do(func() { b.a.mu.Lock(); b.a.c.Journal = "/no/existe/diario"; b.a.mu.Unlock() })
	}
	if e, err := b.ask(req{action: "bounce"}); err != nil || e.Phase != orders.Done {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestWhoRequestedAlreadyNotIs(t *testing.T) {
	b := newBench(t)
	b.a.Available(ctx)
	c, cut := context.WithCancel(ctx)
	cut()
	p := "Gi0/5"
	if _, err := b.a.Run(c, orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}); err == nil || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
}

func TestProtectedThatNotExistsInSwitch(t *testing.T) {
	b := newBench(t)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/01":{"blocks":["off"]}}`), 0o600)
	for _, p := range []req{{action: "off", port: "Gi0/8", confirmed: true}, {action: "save"}} {
		if _, err := b.ask(p); code(err) != 503 || !strings.Contains(err.Error(), "Gi0/01") {
			t.Fatal("protects nobody and nobody says so", err)
		}
	}
	if _, err := b.a.Available(ctx); code(err) != 503 || !strings.Contains(err.Error(), "Gi0/01") || fault.From(err).Detail["reason"] != "protected" {
		t.Fatal(err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal()
	}
}

// paused holds the first read of a table until told to go on.
type paused struct {
	device
	ya                 atomic.Bool
	arrived, continues chan struct{}
}

func (p *paused) Table(ctx context.Context, oid string) (map[string]snmp.Value, error) {
	if oid == poeOid && p.ya.CompareAndSwap(false, true) {
		close(p.arrived)
		<-p.continues
	}
	return p.device.Table(ctx, oid)
}

// A read that started before the action and ends after it does not bring back the old view.
func TestSeenOldNotReturns(t *testing.T) {
	b := newBench(t)
	p := &paused{device: b.a.e, arrived: make(chan struct{}), continues: make(chan struct{})}
	b.a.e = p
	ended := make(chan error)
	go func() { _, err := b.a.Available(ctx); ended <- err }()
	<-p.arrived // it already read that Gi0/5 is on
	if e, err := b.ask(req{action: "off"}); err != nil || e.Phase != orders.Done {
		t.Fatal(e, err)
	}
	close(p.continues)
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	d, err := b.a.Available(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range d {
		if x.Port != nil && *x.Port == "Gi0/5" && slices.Contains(x.Actions, "off") {
			t.Error("offers to turn off what is off")
		}
	}
}

// noCable: the port turns on and off, but never has a link.
func noCable(v map[string]any, e fakeagent.Write) (bool, error) {
	r, err := reaction(v, e)
	v[operOid+"."+idx(5)] = 2
	return r, err
}

func (b *bench) wait() (t time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.waits {
		t += x
	}
	b.waits = nil
	return t
}

func TestWithoutLinkSaysHowIs(t *testing.T) {
	b := newBench(t)
	b.ag.React(noCable)
	b.ag.Set(operOid+"."+idx(5), 2)
	const sin = noLink
	for _, c := range []struct {
		action, before, after, detail string
		maximum                       time.Duration
	}{
		{action: "bounce", before: sin, after: sin, detail: sin + ", as before", maximum: offWait},
		{action: "off", before: sin, after: "off", detail: sin + " → off", maximum: 0},
		{action: "on", before: "off", after: sin, detail: "off → " + sin, maximum: 10 * time.Second},
		{action: "on", before: sin, after: sin, detail: "it already was: " + sin, maximum: 0},
	} {
		e := b.good(req{action: c.action})
		if view(e.Before) != c.before || view(e.After) != c.after || e.Detail != c.detail {
			t.Errorf("%s: %+v %s → %s", c.action, e, view(e.Before), view(e.After))
		}
		if d := b.wait(); d > c.maximum {
			t.Errorf("%s waited %s", c.action, d)
		}
	}
	b.ag.Set(operOid+"."+idx(5), 1) // it had a link and it does not come back: that is a failure
	e, err := b.ask(req{action: "bounce"})
	if err != nil || e.Phase != orders.Failed || view(e.Before) != "up" || view(e.After) != sin || !strings.Contains(e.Detail, "60 s") {
		t.Errorf("%+v %v", e, err)
	}
}

// The link takes a few seconds: turning on with a cable is not recorded as "no link".
func TestOnWaitToLink(t *testing.T) {
	b := newBench(t)
	b.good(req{action: "off"})
	b.ag.React(noCable)
	n := 0
	b.a.wait = func(context.Context, time.Duration) {
		if n++; n == 3 {
			b.ag.Set(operOid+"."+idx(5), 1)
		}
	}
	if e := b.good(req{action: "on"}); e.Detail != "off → up" || n != 3 {
		t.Fatalf("%+v %d", e, n)
	}
}

func TestBusySaysWithThat(t *testing.T) {
	b := newBench(t)
	continues, entered := make(chan struct{}), make(chan struct{})
	var one sync.Once
	b.a.wait = func(context.Context, time.Duration) { one.Do(func() { close(entered); <-continues }) }
	p, other := "Gi0/5", "Gi0/9"
	o := orders.Action{ID: ids.New(), Action: "bounce", Port: &p, PIN: pin, Origin: lan}
	if _, err := b.a.Run(ctx, o); err != nil {
		t.Fatal(err)
	}
	<-entered
	b.clock.passes(12 * time.Second)
	_, err := b.a.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &other, PIN: pin, Origin: lan})
	f := fault.From(err)
	if f == nil || f.HTTP != 409 || f.Code != "busy" || !strings.Contains(f.Message, orders.Name("bounce")+" on Gi0/5") || f.Detail["id"] != o.ID || f.Detail["action"] != "bounce" || f.Detail["port"] != "Gi0/5" {
		t.Fatalf("%+v", f)
	}
	if f.Text == nil || f.Text.Key != "error.action.busy_with" || f.Text.Data["remaining"] != f.Detail["remainingS"] {
		t.Errorf("%+v", f.Text)
	}
	if r, _ := f.Detail["remainingS"].(int); r < 40 || r > 60 || !strings.Contains(f.Message, fmt.Sprint(r)) {
		t.Fatalf("%+v", f)
	}
	if _, err := b.a.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &other, PIN: "1", Origin: lan}); code(err) != 401 {
		t.Fatal("a wrong PIN counts even while busy", err)
	}
	b.clock.passes(5 * time.Minute) // it is past what it usually takes: no remaining time is made up
	_, err = b.a.Run(ctx, orders.Action{ID: ids.New(), Action: "off", Port: &other, PIN: pin, Origin: lan})
	if f = fault.From(err); f == nil || f.Detail["remainingS"] != nil || !strings.Contains(f.Message, "longer than usual") || f.Text.Key != "error.action.too_busy" {
		t.Errorf("%+v", f)
	}
	close(continues)
	b.a.Wait()
}

// Every action says where it really is: the step is set before doing it, and at the end there is none.
func TestRealSteps(t *testing.T) {
	b := newBench(t)
	var mu sync.Mutex
	var seen []string
	records := func() {
		b.a.mu.Lock()
		p := ""
		if b.a.progress != nil {
			p = b.a.progress.Step
			if e := b.a.states[b.a.progress.ID]; e.Step != p || e.Phase != orders.InProgress || e.LastsS < 1 {
				t.Errorf("%+v", e)
			}
		}
		b.a.mu.Unlock()
		mu.Lock()
		defer mu.Unlock()
		if len(seen) == 0 || seen[len(seen)-1] != p {
			seen = append(seen, p)
		}
	}
	b.a.wait = func(context.Context, time.Duration) { records() }
	var cable atomic.Bool
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		records()
		if strings.HasPrefix(e.OID, cableOid+".1.") {
			v[e.OID] = 3
			cable.Store(true)
		}
		return noCable(v, e)
	})
	for _, c := range []struct {
		action string
		steps  []string
	}{
		{action: "bounce", steps: []string{"turningOff", "waiting", "turningOn", "waiting_for_link"}},
		{action: "off", steps: []string{"turningOff"}},
		{action: "on", steps: []string{"turningOn", "waiting_for_link"}},
		{action: "poe_restart", steps: []string{"turningOff", "waiting", "turningOn"}},
		{action: "poe_off", steps: []string{"turningOff"}},
		{action: "poe_on", steps: []string{"turningOn"}},
		{action: "save", steps: []string{"saving"}},
		{action: "cable_test", steps: []string{"measuring"}},
		{action: "vlan", steps: []string{""}},
	} {
		mu.Lock()
		seen = nil
		mu.Unlock()
		if c.action == "bounce" {
			b.ag.Set(operOid+"."+idx(5), 1)
		}
		p := req{action: c.action}
		if c.action == "vlan" {
			p.value = text("10")
		}
		e, err := b.ask(p)
		mu.Lock()
		l := slices.Clone(seen)
		mu.Unlock()
		if err != nil || !slices.Equal(l, c.steps) || e.Step != "" || e.LastsS != lastsS[c.action] || e.LastsS < 1 {
			t.Errorf("%s: %v, want %v; %+v %v", c.action, l, c.steps, e, err)
		}
	}
	if !cable.Load() {
		t.Error("the cable was not tested")
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "actions.jsonl")); strings.Contains(string(d), `"step"`) {
		t.Error("steps do not go to the journal: it is a disk, and they are about now")
	}
}

type withIP struct {
	device
	err error
}

func (c withIP) Write(context.Context, ...snmp.Change) error { return c.err }

// A device's raw error (with its addresses) is not shown to everyone: it goes separately, for the audit log.
func TestErrorRawGoesSeparate(t *testing.T) {
	b := newBench(t)
	good := b.a.e
	for _, c := range []struct {
		err    error
		detail string
	}{{err: errors.New("write udp 192.0.2.61:4000->192.0.2.2:161: i/o timeout"), detail: notAnswers}, {err: fmt.Errorf("%w: notWritable 192.0.2.2", snmp.ErrRejected), detail: rejection}} {
		b.a.e = withIP{good, c.err}
		e, err := b.ask(req{action: "off"})
		j, _ := json.Marshal(e.Texts)
		if err != nil || e.Phase != orders.Failed || e.Detail != c.detail || strings.Contains(string(j)+e.Detail, "192.0.2") || e.Raw != c.err.Error() {
			t.Errorf("%+v %s %v", e, j, err)
		}
	}
	b.a.e = good
	if e := b.good(req{action: "off"}); e.Raw != "" {
		t.Errorf("%+v", e)
	}
}

// B16: the PoE index does not come only from the last number: Gi1/3 is not Gi0/7. Without knowing its PoE group, a port outside
// module 0 has no PoE for the executor, and both are listed.
func TestPoeOfOtherModule(t *testing.T) {
	b := newBench(t)
	i := "10203"
	for oid, v := range map[string]any{nameOid: "Gi1/3", adminOid: 1, operOid: 1, aliasOid: "", vlanOid: 1, trunkOid: 2} {
		b.ag.Set(oid+"."+i, v)
	}
	b.restart()
	if _, err := b.ask(req{action: "poe_off", port: "Gi1/3", confirmed: true}); err == nil {
		t.Fatal("turned off Gi1/3's PoE")
	}
	for _, e := range b.ag.Writes() {
		if strings.HasPrefix(e.OID, poeOid) {
			t.Fatal("wrote to PoE:", e)
		}
	}
	d, err := b.a.Available(ctx)
	if err != nil || !slices.ContainsFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == "Gi1/3" }) || !slices.ContainsFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == "Gi0/7" }) {
		t.Fatal(d, err)
	}
}
