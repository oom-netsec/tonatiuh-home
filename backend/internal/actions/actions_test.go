package actions

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

var ctx = context.Background()

type fake struct {
	mu        sync.Mutex
	err       error
	plan      *orders.PlanState
	end       *orders.State // how it ends; nil = unknown
	asks      []string
	disp      []orders.Available
	noRead    error    // reading the switch fails with this
	onRequest func()   // runs on receiving a POST, before answering
	slow      string   // this route does not answer until its time runs out
	switches  []string // what GET /switches answers
}

func (f *fake) Request(ctx context.Context, method, rpath string, data, destination any) error {
	if ctx.Err() != nil && f.slow != "" { // like the real one: without time it does not answer (only in the tests that ask for it)
		return ctx.Err()
	}
	f.mu.Lock()
	if f.slow != "" && rpath == f.slow {
		f.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	defer f.mu.Unlock()
	f.asks = append(f.asks, method+" "+rpath)
	if method == "POST" {
		if f.onRequest != nil {
			f.onRequest()
		}
		if f.err != nil {
			return f.err
		}
		if o, es := data.(orders.Plan); es {
			*destination.(*orders.PlanState) = orders.PlanState{ID: o.ID, Phase: orders.InProgress}
		}
		if o, es := data.(orders.Action); es {
			*destination.(*orders.State) = orders.State{ID: o.ID, Action: o.Action, Port: o.Port, Phase: orders.InProgress, Start: time.Now()}
		}
		return nil
	}
	switch d := destination.(type) {
	case *orders.PlanState:
		if f.plan == nil {
			return fault.NotFound("no")
		}
		*d = *f.plan
	case *orders.State:
		if f.end == nil {
			return fault.NotFound("no")
		}
		*d = *f.end
		d.ID = rpath[len("/actions/"):]
	case *[]orders.Available:
		if f.noRead != nil {
			return f.noRead
		}
		*d = []orders.Available{{Actions: []string{"save"}}}
		if f.disp != nil {
			*d = f.disp
		}
	case *map[string]orders.Protected:
		*d = map[string]orders.Protected{"Gi0/7": {Warning: "x"}}
	case *[]string:
		*d = f.switches
	}
	return nil
}

type bench struct {
	a   *Actions
	f   *fake
	bit *auditlog.AuditLog
	b   *db.Base
	mu  sync.Mutex
	av  []orders.State
}

func newer(t *testing.T) *bench {
	t.Helper()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	x := &bench{f: &fake{}, bit: auditlog.New(b, "", time.Now), b: b}
	c, end := context.WithCancel(ctx)
	x.a = New(c, x.f, b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(e orders.State) { x.mu.Lock(); x.av = append(x.av, e); x.mu.Unlock() })
	x.a.notKnows = 0
	t.Cleanup(func() { end(); x.a.Wait(); b.Close() })
	return x
}

func text(s string) *string { return &s }

func (x *bench) ask(action string) (orders.State, error) {
	return x.a.Run(ctx, orders.Action{Action: action, Port: text("Gi0/9"), PIN: "482913", Origin: "192.0.2.9"}, "jefe")
}

func (x *bench) trace(t *testing.T) string {
	t.Helper()
	p, err := x.bit.Page(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, a := range p {
		b.WriteString(a.What + "|" + a.Detail + "|")
	}
	if strings.Contains(b.String(), "482913") {
		t.Fatal("the PIN ended up in the audit log")
	}
	return b.String()
}

func TestAcceptedContinuesUntilEnd(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "off", Port: text("Gi0/9"), Phase: orders.Done, Before: text("up"), After: text("off"), Detail: "up → off",
		Texts: texts.Texts{"before": texts.T("action.state.up"), "after": texts.T("action.state.off"), "detail": texts.T("action.change", "before", texts.T("action.state.up"), "after", texts.T("action.state.off"))}}
	e, err := x.ask("off")
	if err != nil || e.Phase != orders.InProgress {
		t.Fatal(e, err)
	}
	x.a.Wait()
	if e, err = x.a.State(ctx, e.ID); err != nil || e.Phase != orders.Done || *e.After != "off" || e.End == nil || len(e.Texts) != 3 {
		t.Fatal(e, err)
	}
	if len(x.av) != 2 || x.av[1].Phase != orders.Done || len(x.av[1].Texts) != 3 {
		t.Fatal(x.av)
	}
	if r := x.trace(t); !strings.Contains(r, "action: off|up → off|action: off|accepted") {
		t.Fatal(r)
	}
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("there are unsaved changes")
	}
	x.f.end = &orders.State{Action: "cable_test", Phase: orders.Done}
	x.ask("cable_test")
	x.a.Wait()
	x.f.end = &orders.State{Action: "save", Phase: orders.Failed}
	x.ask("save")
	x.a.Wait()
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("a failed save did not save")
	}
	x.f.end = &orders.State{Action: "save", Phase: orders.Done}
	x.ask("save")
	x.a.Wait()
	if s, _ := x.a.NoSave(ctx); s {
		t.Fatal("it was already saved")
	}
	if h, err := x.a.Done(ctx, 0); err != nil || len(h) != 3 || h[0].Port != "Gi0/9" {
		t.Fatal(h, err)
	}
}

func TestRejectedLeavesTrace(t *testing.T) {
	x := newer(t)
	x.f.err = fault.NoSession("pin", "Wrong PIN").Con(map[string]any{"block": true})
	if _, err := x.ask("off"); fault.From(err) == nil || fault.From(err).HTTP != 401 {
		t.Fatal(err)
	}
	if r := x.trace(t); !strings.Contains(r, "Wrong PIN") || !strings.Contains(r, "block|") {
		t.Fatal(r)
	}
	var n int
	x.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM actions").Scan(&n)
	if n != 0 {
		t.Fatal("a rejected one is not an action")
	}
	if err := x.a.PIN(ctx, "1", "jefe", "x", "backup: delete", "switch"); fault.From(err) == nil {
		t.Fatal(err)
	}
	x.f.err = nil
	if err := x.a.PIN(ctx, "1", "jefe", "x", "y", "z"); err != nil {
		t.Fatal(err)
	}
}

func TestWithoutExecutor(t *testing.T) {
	x := newer(t)
	x.f.err = signing.ErrNoService
	if _, err := x.ask("off"); fault.From(err) == nil || fault.From(err).HTTP != 503 {
		t.Fatal(err)
	}
	if r := x.trace(t); !strings.Contains(r, "isn't responding") {
		t.Fatal(r)
	}
	x.f.err = signing.ErrNoResponse
	_, err := x.ask("off")
	if f := fault.From(err); f == nil || f.HTTP != 503 || f.Detail["action"] == nil || strings.Contains(f.Message, "was not done") {
		t.Fatal(err)
	}
	x.a.Wait() // the executor says it does not know it: it ends as a failure, with a trace
	if r := x.trace(t); !strings.Contains(r, "doesn't know how it ended") {
		t.Fatal(r)
	}
}

func TestCutConnectionNotDeletesTrace(t *testing.T) {
	x := newer(t)
	x.f.err = fault.NoSession("pin", "Wrong PIN")
	c, cut := context.WithCancel(ctx)
	cut()
	if err := x.a.PIN(c, "1", "jefe", "192.0.2.9", "delete", "x"); fault.From(err) == nil {
		t.Fatal(err)
	}
	c, cut = context.WithCancel(ctx) // cut while the executor answers, not before reaching it
	x.f.onRequest = cut
	x.a.Run(c, orders.Action{Action: "off", Port: text("Gi0/9"), PIN: "1", Origin: "192.0.2.9"}, "jefe")
	if r := x.trace(t); strings.Count(r, "Wrong PIN") != 2 || !slices.Contains(x.f.asks, "POST /actions") {
		t.Fatal(r, x.f.asks)
	}
}

func TestRecoverAfterRestart(t *testing.T) {
	x := newer(t)
	x.a.exec(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','in_progress','',1,'jefe','192.0.2.9')")
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.Done, After: text("up")}
	if err := x.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if e, _ := x.a.State(ctx, "0197a000-0000-7000-8000-000000000001"); e.Phase != orders.Done {
		t.Fatal(e)
	}
	if _, err := x.a.State(ctx, "x"); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Fatal(err)
	}
}

// A viewer gets the latest read; only Refresh asks the executor.
func TestAvailableNotQuestion(t *testing.T) {
	x := newer(t)
	if _, err := x.a.Available(); fault.From(err) == nil || fault.From(err).HTTP != 503 || len(x.f.asks) != 0 {
		t.Fatal("before the first read no list is made up", err, x.f.asks)
	}
	x.a.Refresh()
	for range 5 {
		if d, err := x.a.Available(); err != nil || len(d) != 1 || x.a.Protected()["Gi0/7"].Warning == "" {
			t.Fatal(d, err)
		}
	}
	if len(x.f.asks) != 3 { // protected, available and which other switches it writes to: only on refresh
		t.Fatal(x.f.asks)
	}
	x.f.noRead = signing.ErrNoResponse
	x.a.Refresh()
	if _, err := x.a.Available(); fault.From(err) == nil || fault.From(err).HTTP != 503 || x.a.Protected()["Gi0/7"].Warning == "" {
		t.Fatal("with a silent switch: 503, and the protected ones remain", err)
	}
	x.f.noRead = nil
	x.a.Refresh()
	if _, err := x.a.Available(); err != nil {
		t.Fatal(err)
	}
}

// Whoever learns that an action ended already sees what can be done after it.
func TestToFinishReturnsToRead(t *testing.T) {
	x := newer(t)
	x.a.Refresh()
	x.f.end = &orders.State{Action: "off", Phase: orders.Done}
	var seen []orders.Available
	x.a.notify = func(e orders.State) {
		if e.Phase == orders.Done {
			seen, _ = x.a.Available()
		} else {
			x.f.mu.Lock()
			x.f.disp = []orders.Available{{Actions: []string{"on"}}}
			x.f.mu.Unlock()
		}
	}
	if _, err := x.ask("off"); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if len(seen) != 1 || seen[0].Actions[0] != "on" {
		t.Fatal(seen)
	}
}

func TestLightLeavesTrace(t *testing.T) {
	x := newer(t)
	no := false
	if err := x.a.Light(ctx, true, &no, "jefe", "192.0.2.9", "equipo-1", "3D"); err != nil {
		t.Fatal(err)
	}
	r := x.trace(t)
	p, err := x.bit.Page(ctx, 0, 10)
	if err != nil || len(p) != 2 || len(x.f.asks) != 1 || x.f.asks[0] != "POST /light" {
		t.Fatal(err, r, x.f.asks)
	}
	for _, a := range p {
		if a.Who != "jefe" || a.Since != "192.0.2.9" || a.What != "3D printer light" || *a.Before != "off" || *a.After != "on" || !a.OK || *a.Object != "equipo-1" {
			t.Fatalf("%+v", a)
		}
	}
	for _, c := range []struct {
		e    error
		http int
	}{{e: signing.ErrNoService, http: 503}, {e: signing.ErrNoResponse, http: 503}, {e: fault.Conflict("printer", "it refused"), http: 409}, {e: fault.NoSession("signature", "x"), http: 503}} {
		x.f.err = c.e
		if f := fault.From(x.a.Light(ctx, false, nil, "jefe", "x", "e", "3D")); f == nil || f.HTTP != c.http {
			t.Error(c.e, f)
		}
	}
	if p, _ = x.bit.Page(ctx, 0, 20); len(p) != 10 {
		t.Fatal("every attempt leaves its entry and its result", len(p))
	}
	x.f.asks = nil
	x.b.Close() // no audit log, no change
	if err := x.a.Light(ctx, true, nil, "jefe", "x", "e", "3D"); err == nil || len(x.f.asks) != 0 {
		t.Fatal("changed without an audit entry", err, x.f.asks)
	}
}

// Repeating the same while another action runs leaves a single line; another order, person or action in progress, its own. Wrong PINs, all of them.
func TestBusyFullNotAuditLog(t *testing.T) {
	x := newer(t)
	busy := func(id string) error {
		return fault.Conflict("busy", "Another action is in progress: bounce on Gi0/9").Con(map[string]any{"id": id})
	}
	lines := func() int {
		p, err := x.bit.Page(ctx, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(p)
	}
	asks := func(what, who, since string, err error, want int) {
		t.Helper()
		x.f.err = err
		before := lines()
		for range 4 {
			if _, e := x.a.Run(ctx, orders.Action{Action: what, Port: text("Gi0/9"), PIN: "482913", Origin: since}, who); fault.From(e) == nil {
				t.Fatal(e)
			}
		}
		if n := lines() - before; n != want {
			t.Errorf("%s %s %s: %d lines", what, who, since, n)
		}
	}
	asks("off", "jefe", "192.0.2.9", busy("a"), 1)
	asks("on", "jefe", "192.0.2.9", busy("a"), 1)
	asks("off", "other", "192.0.2.9", busy("a"), 1)
	asks("off", "jefe", "192.0.2.10", busy("a"), 1)
	asks("off", "jefe", "192.0.2.9", busy("b"), 1)
	asks("off", "jefe", "192.0.2.9", fault.NoSession("pin", "Wrong PIN"), 4)
	asks("off", "jefe", "192.0.2.9", fault.Conflict("busy", "without saying which"), 4)
}

// Texts by key live in memory: after a restart the stored plain detail remains, and the audit log never carries them.
func TestTextsOnlyInMemory(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "save", Phase: orders.Done, Detail: "configuration saved", Texts: texts.Texts{"detail": texts.T("action.saved")}}
	e, err := x.ask("save")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if e, _ = x.a.State(ctx, e.ID); len(e.Texts) != 1 {
		t.Fatalf("%+v", e)
	}
	other := New(ctx, x.f, x.b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(orders.State) {})
	if e, err = other.State(ctx, e.ID); err != nil || e.Texts != nil || e.Detail != "configuration saved" {
		t.Fatalf("%+v %v", e, err)
	}
	for range maxMemory + 5 {
		x.a.remember(orders.State{ID: ids.New()})
	}
	if len(x.a.recall) != maxMemory || len(x.a.order) != maxMemory {
		t.Fatal(len(x.a.recall), len(x.a.order))
	}
}

func (x *bench) until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for bound := time.Now().Add(5 * time.Second); !f(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(bound) {
			t.Fatal(what)
		}
	}
}

// From the first to the last screen: start, each step, and the end; and whoever joins midway sees it.
func TestProgressOfAction(t *testing.T) {
	x := newer(t)
	if x.a.Current() != nil {
		t.Fatal()
	}
	va := func(phase, step string) {
		x.f.mu.Lock()
		x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: phase, Step: step, LastsS: 65, Detail: map[string]string{orders.Done: "restarted: up"}[phase]}
		x.f.mu.Unlock()
	}
	va(orders.InProgress, "turningOff")
	e, err := x.ask("bounce")
	if err != nil || e.Who != "jefe" || x.a.Current() == nil || x.a.Current().ID != e.ID {
		t.Fatal(e, err)
	}
	x.until(t, "the first step", func() bool { return x.a.Current().Step == "turningOff" })
	va(orders.InProgress, "waiting_for_link")
	x.until(t, "the second", func() bool { return x.a.Current().Step == "waiting_for_link" })
	if v, err := x.a.State(ctx, e.ID); err != nil || v.Step != "waiting_for_link" || v.LastsS != 65 || v.Who != "jefe" {
		t.Errorf("%+v %v", v, err)
	}
	time.Sleep(3 * probe) // without changes it does not repeat
	va(orders.Done, "")
	x.a.Wait()
	x.mu.Lock()
	defer x.mu.Unlock()
	var steps []string
	for _, a := range x.av {
		if a.Who != "jefe" {
			t.Errorf("%+v", a)
		}
		steps = append(steps, a.Phase+" "+a.Step)
	}
	if !slices.Equal(steps, []string{"in_progress ", "in_progress turningOff", "in_progress waiting_for_link", "done "}) || x.a.Current() != nil {
		t.Error(steps, x.a.Current())
	}
	if v, _ := x.a.State(ctx, e.ID); v.Phase != orders.Done || v.Who != "jefe" || v.LastsS != 65 || v.Step != "" {
		t.Errorf("%+v", v)
	}
}

// The core restarts mid-action: the executor goes on, and as soon as it answers it shows again, with who sent it. One it does not know is not shown as in progress.
func TestProgressAfterRestart(t *testing.T) {
	x := newer(t)
	x.a.exec(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','in_progress','',1,'jefe','192.0.2.9')")
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.InProgress, Step: "waiting", LastsS: 65}
	if err := x.a.Recover(ctx); err != nil || x.a.Current() != nil {
		t.Fatal("it is not yet known whether it runs", err)
	}
	x.until(t, "to show again", func() bool {
		a := x.a.Current()
		return a != nil && a.Step == "waiting" && a.Who == "jefe" && a.LastsS == 65
	})
	x.f.mu.Lock()
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.Failed, Detail: "no"}
	x.f.mu.Unlock()
	x.a.Wait()
	if x.a.Current() != nil || x.av[len(x.av)-1].Phase != orders.Failed {
		t.Fatalf("%+v", x.av)
	}
	y := newer(t)
	y.a.exec(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES ('0197a000-0000-7000-8000-000000000002','bounce','Gi0/9','in_progress','',1,'jefe','192.0.2.9')")
	if err := y.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	y.a.Wait()
	if len(y.av) != 1 || y.av[0].Phase != orders.Failed || y.a.Current() != nil {
		t.Fatalf("%+v", y.av)
	}
	z := newer(t)
	z.f.err = fault.Conflict("busy", "x")
	if z.ask("off"); z.a.Current() != nil || len(z.av) != 0 {
		t.Fatal("a rejected one never ran")
	}
}

func TestLightSees(t *testing.T) {
	x := newer(t)
	var av []tasks.Task
	x.a.Tasks = tasks.New(time.Now, func(y tasks.Task) { av = append(av, y) })
	before := false
	if err := x.a.Light(ctx, true, &before, "jefe", "192.0.2.9", "id-3d", "Printer"); err != nil {
		t.Fatal(err)
	}
	x.f.err = signing.ErrNoResponse
	if err := x.a.Light(ctx, false, nil, "jefe", "192.0.2.9", "id-3d", "Printer"); err == nil {
		t.Fatal()
	}
	if len(av) != 4 || av[0].Phase != orders.InProgress || av[0].Name != "Printer" || av[0].Who != "jefe" || *av[0].Before != "off" || av[1].Phase != orders.Done || av[3].Phase != orders.Failed || len(x.a.Tasks.Current()) != 0 {
		t.Fatalf("%+v", av)
	}
	for _, y := range []tasks.Task{av[1], av[3]} {
		if err := catalog.Same(y.Texts, map[string]string{"detail": y.Detail, "after": *y.After}); err != nil {
			t.Error(err)
		}
	}
}

// The raw part goes to the audit log and nowhere else.
func TestRawOnlyToAuditLog(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "off", Port: text("Gi0/9"), Phase: orders.Failed, Detail: "the device is not responding", Raw: "write udp 192.0.2.61->192.0.2.2", Texts: texts.Texts{"detail": texts.T("action.failed.device")}}
	e, err := x.ask("off")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if !strings.Contains(x.trace(t), "192.0.2.61") {
		t.Error("no trace of what it said")
	}
	e, _ = x.a.State(ctx, e.ID)
	j, _ := json.Marshal(append(x.av, e))
	if strings.Contains(string(j), "192.0.2") || e.Detail != "the device is not responding" {
		t.Errorf("%s", j)
	}
}

// B17 and B18, with a second writable switch: the final audit entry says which switch it is, and «unsaved» on the main one is not
// cleared by a «save» on another.
func TestOtherSwitchInAuditEntryAndWithoutSave(t *testing.T) {
	x := newer(t)
	sw2 := func(action string, port *string) {
		t.Helper()
		x.f.mu.Lock()
		x.f.end = &orders.State{Switch: "sw2", Action: action, Port: port, Phase: orders.Done}
		x.f.mu.Unlock()
		if _, err := x.a.Run(ctx, orders.Action{Switch: "sw2", Action: action, Port: port, PIN: "482913", Origin: "192.0.2.9"}, "jefe"); err != nil {
			t.Fatal(err)
		}
		x.a.Wait()
	}
	x.f.mu.Lock()
	x.f.end = &orders.State{Action: "off", Port: text("Gi0/9"), Phase: orders.Done}
	x.f.mu.Unlock()
	x.ask("off")
	x.a.Wait()
	sw2("off", text("Gi0/2"))
	sw2("save", nil)
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("the main one is still unsaved")
	}
	p, err := x.bit.Page(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p {
		if a.What == "action: off" && a.Detail != "accepted" && a.Object != nil && *a.Object == "Gi0/2" {
			t.Fatal("the final audit entry does not name the switch:", *a.Object)
		}
	}
}

// Minor: if the main one uses up its time, the other switches get their own: they are not left «not read yet».
func TestRefreshEverySwitchItsTime(t *testing.T) {
	x := newer(t)
	defer func(d time.Duration) { dispLimit = d }(dispLimit)
	dispLimit = 200 * time.Millisecond
	x.f.mu.Lock()
	x.f.slow, x.f.switches = "/available", []string{"switch", "sw2"}
	x.f.mu.Unlock()
	x.a.Refresh()
	if _, err := x.a.AvailableOf("sw2"); err != nil {
		t.Fatal(err)
	}
}

// Minor: a single action that ended «unknown» (the executor no longer knows it) may have changed the configuration: it counts as
// unsaved.
func TestNotKnowsAccountWithoutSave(t *testing.T) {
	x := newer(t)
	x.a.notKnows = 0
	if _, err := x.ask("off"); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if s, err := x.a.NoSave(ctx); err != nil || !s {
		t.Fatal("unknown and it does not count", s, err)
	}
}
