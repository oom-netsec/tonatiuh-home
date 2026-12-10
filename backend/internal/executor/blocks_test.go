package executor

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
)

const (
	tablet  = "00:00:5e:00:53:09"
	inPoint = "0000.5e00.5309"
	pi      = "00:00:5e:00:53:01"
	ownPin  = "482913"
)

type wifiBench struct {
	t   *testing.T
	e   *fakeewc.Controller
	c   ConfigWifi
	g   *Guard
	mu  sync.Mutex
	t0  time.Time
	b   *Blocks
	reg bytes.Buffer
}

func (w *wifiBench) now() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.t0 }
func (w *wifiBench) passes(d time.Duration) {
	w.mu.Lock()
	w.t0 = w.t0.Add(d)
	w.mu.Unlock()
}

func (w *wifiBench) starts() {
	w.t.Helper()
	b, err := NewBlocks(w.c, w.g, func(o string) string { return map[string]string{"192.0.2.50": "lan"}[o] }, slog.New(slog.NewTextHandler(&w.reg, nil)), w.now)
	if err != nil {
		w.t.Fatal(err)
	}
	w.b = b
	w.t.Cleanup(b.Wait)
}

func (w *wifiBench) file(n, v string) string {
	w.t.Helper()
	r := filepath.Join(w.t.TempDir(), n)
	if err := os.WriteFile(r, []byte(v), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return r
}

func withWifi(t *testing.T) *wifiBench {
	t.Helper()
	e, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	w := &wifiBench{t: t, e: e, t0: time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)}
	h, err := hashWith(ownPin, []byte("0123456789abcdef"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	w.g = NewGuard(w.file("pin.env", "PIN_HASH="+h+"\n"), w.now)
	d := t.TempDir()
	e.Secrets(t, d, `[{"mac":"00:00:5E:00:53:01","name":"Pi","why":"Servidor"}]`)
	w.c = ConfigWifi{Config: controller.Config{Address: e.Dir, Folder: d}, Journal: filepath.Join(t.TempDir(), "blocks.jsonl")}
	w.starts()
	return w
}

func (w *wifiBench) asks(action, mac string, f ...func(*orders.Block)) (orders.WifiChange, error) {
	o := orders.Block{ID: ids.New(), Action: action, MAC: mac, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true}
	for _, x := range f {
		x(&o)
	}
	c, err := w.b.Change(context.Background(), o)
	w.b.Wait()
	if err == nil {
		c, err = w.b.State(c.ID)
	}
	return c, err
}

func (w *wifiBench) failure(err error, keyName string) {
	w.t.Helper()
	f := fault.From(err)
	if f == nil || f.Text == nil || f.Text.Key != keyName {
		w.t.Errorf("wanted %s: %v", keyName, err)
	}
}

func TestBlockAndUnblock(t *testing.T) {
	w := withWifi(t)
	c, err := w.asks("block", tablet)
	if err != nil || c.Phase != orders.Done || c.Remained != "blocked" || c.Session != "requested" || c.Detail != "Blocked: it is on the controller's list" || c.End == nil || c.Step != "" {
		t.Fatalf("%v %+v", err, c)
	}
	if f := w.e.List()[inPoint]; f.Description != orders.Brand(c.ID) {
		t.Error(f)
	}
	v := w.b.View(context.Background(), true)
	if v.State != "ready" || v.Excluded == nil || len(*v.Excluded) != 1 || (*v.Excluded)[0].Brand != orders.Brand(c.ID) || *v.Remain != 4 || v.InProgress != nil || (*v.Untouchables)[0].MAC != pi {
		t.Fatalf("%+v", v)
	}
	_, err = w.asks("block", tablet)
	w.failure(err, "error.block.already")
	if c, err = w.asks("unblock", tablet); err != nil || c.Phase != orders.Done || c.Remained != "free" || c.Session != "not_applicable" {
		t.Fatalf("%v %+v", err, c)
	}
	if v := w.b.View(context.Background(), true); *v.Remain != 4 || len(*v.Excluded) != 0 {
		t.Error("unblocking does not count", *v.Remain, *v.Excluded)
	}
	if strings.Contains(fmt.Sprint(w.e.Orders()), "write") {
		t.Error("it saved")
	}
}

// Unconfigured, nothing is opened and no PIN attempt is used.
func TestOff(t *testing.T) {
	w := withWifi(t)
	whole := w.c
	for n, f := range map[string]func(){
		"address":      func() { w.c.Address = "" },
		"user":         func() { w.c.Folder = move(t, whole.Folder, "ewc_user") },
		"key":          func() { w.c.Folder = move(t, whole.Folder, "ewc_ed25519") },
		"fingerprint":  func() { w.c.Folder = move(t, whole.Folder, "ewc_host") },
		"untouchables": func() { w.c.Folder = move(t, whole.Folder, "ewc_untouchables.json") },
	} {
		w.c = whole
		f()
		w.starts()
		_, err := w.asks("block", tablet, func(o *orders.Block) { o.PIN = "malo" })
		w.failure(err, "error.block.not_configured")
		if v := w.b.View(context.Background(), true); v.State != "not_configured" || !slices.Equal(v.Missing, []string{n}) || v.Excluded != nil || v.Read != nil {
			t.Errorf("%s: %+v", n, v)
		}
	}
	w.c = ConfigWifi{}
	w.starts()
	if v := w.b.View(context.Background(), true); len(v.Missing) != 5 {
		t.Error(v.Missing)
	}
	w.e.Con(func(e *fakeewc.Controller) {
		if e.Connected != 0 {
			t.Error("opened a connection")
		}
	})
	if w.g.failures != 0 {
		t.Error("used a PIN attempt")
	}
}

func TestDenies(t *testing.T) {
	w := withWifi(t)
	w.e.Set("0000.5e00.530a", fakeewc.Row{Reason: "Wrong PSK", Subtracts: "58"})
	w.e.Set("0000.5e00.530b", fakeewc.Row{Reason: "Rara", Subtracts: "?"})
	for _, x := range []struct {
		action, mac, keyName string
		f                    func(*orders.Block)
	}{
		{action: "block", mac: pi, keyName: "error.block.untouchable", f: nil},
		{action: "block", mac: "ff:ff:ff:ff:ff:ff", keyName: "error.block.mac", f: nil},
		{action: "block", mac: "01:00:5e:00:00:01", keyName: "error.block.mac", f: nil},
		{action: "block", mac: "00:00:00:00:00:00", keyName: "error.block.mac", f: nil},
		{action: "block", mac: "00:00:5E:00:53:09", keyName: "error.block.mac", f: nil},
		{action: "block", mac: "zz", keyName: "error.block.mac", f: nil},
		{action: "delete", mac: tablet, keyName: "error.action.unknown", f: nil},
		{action: "unblock", mac: tablet, keyName: "error.block.absent", f: nil},
		{action: "unblock", mac: "00:00:5e:00:53:0a", keyName: "error.block.from_controller", f: nil},
		{action: "unblock", mac: "00:00:5e:00:53:0b", keyName: "error.block.not_recognized", f: nil},
		{action: "block", mac: tablet, keyName: "error.action.origin", f: func(o *orders.Block) { o.Origin = "8.8.8.8" }},
		{action: "block", mac: tablet, keyName: "error.block.confirm", f: func(o *orders.Block) { o.Confirmed = false }},
		{action: "block", mac: tablet, keyName: "error.pin.wrong", f: func(o *orders.Block) { o.PIN = "000000" }},
		{action: "block", mac: tablet, keyName: "error.action.missing_id", f: func(o *orders.Block) { o.ID = "x" }},
	} {
		c, err := w.asks(x.action, x.mac, func(o *orders.Block) {
			if x.f != nil {
				x.f(o)
			}
		})
		w.failure(err, x.keyName)
		if c.ID != "" {
			t.Error(x, c)
		}
	}
	if l := w.e.Orders(); len(l) != 0 {
		t.Error("sent", l)
	}
	// one the controller excluded for a while can really be blocked
	if c, err := w.asks("block", "00:00:5e:00:53:0a"); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

func TestBadUntouchables(t *testing.T) {
	w := withWifi(t)
	for n, v := range map[string]string{"empty": `[]`, "null": `null`, "nothing": ``, "other field": `[{"mac":"00:00:5e:00:53:01","name":"Pi","why":"","quitar":true}]`, "bad mac": `[{"mac":"02","name":"Pi"}]`, "no name": `[{"mac":"00:00:5e:00:53:01","name":" "}]`,
		"trailing": `[{"mac":"00:00:5e:00:53:01","name":"Pi"}] x`, "truncated": `[{"mac":"00:00:5e:00:53:01","name":"Pi"}`} {
		if err := os.WriteFile(w.c.Untouchables(), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := w.asks("block", tablet)
		w.failure(err, "error.block.untouchables")
		if x := w.b.View(context.Background(), true); x.Untouchables != nil || x.NotReason == "" || x.State != "ready" {
			t.Errorf("%s: %+v", n, x)
		}
	}
	if l := w.e.Orders(); len(l) != 0 {
		t.Error(l)
	}
}

func TestLimitByHour(t *testing.T) {
	w := withWifi(t)
	for i := range byHour {
		if c, err := w.asks("block", fmt.Sprintf("00:00:5e:00:53:%02x", 0x60+i)); err != nil || c.Phase != orders.Done {
			t.Fatal(i, err, c)
		}
	}
	w.starts() // a restart does not forget them
	_, err := w.asks("block", tablet)
	w.failure(err, "error.block.limit")
	if f := fault.From(err); f.HTTP != 429 || f.Code != "limit" {
		t.Error(f)
	}
	if v := w.b.View(context.Background(), true); *v.Remain != 0 || v.Free == nil || !v.Free.Equal(w.now().Add(time.Hour)) {
		t.Errorf("%+v", v)
	}
	w.passes(-30 * time.Minute) // the clock went back: they still count
	_, err = w.asks("block", tablet)
	w.failure(err, "error.block.limit")
	if c, err := w.asks("unblock", "00:00:5e:00:53:60"); err != nil || c.Phase != orders.Done {
		t.Error("unblocking has no limit", err, c)
	}
	w.passes(90*time.Minute + time.Second)
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

func TestCutsToHalf(t *testing.T) {
	for _, x := range []struct {
		n, cuts          string
		ya               bool
		phase, remained  string
		keyName, session string
	}{
		{n: "before applying", cuts: "wireless exclusionlist", ya: false, phase: orders.Failed, remained: "free", keyName: "error.controller.not_answering", session: "not_applicable"},
		{n: "already applied", cuts: "wireless exclusionlist", ya: true, phase: orders.Done, remained: "blocked", keyName: "block.detail.not_dropped", session: "failed"},
		{n: "on exit", cuts: "end", ya: true, phase: orders.Done, remained: "blocked", keyName: "block.detail.not_dropped", session: "failed"},
		{n: "on eject", cuts: "wireless client", ya: false, phase: orders.Done, remained: "blocked", keyName: "block.detail.not_dropped", session: "failed"},
		{n: "on entering", cuts: "configure terminal", ya: true, phase: orders.Failed, remained: "free", keyName: "error.controller.not_answering", session: "not_applicable"},
	} {
		t.Run(x.n, func(t *testing.T) {
			w := withWifi(t)
			w.e.Con(func(e *fakeewc.Controller) { e.Cuts, e.AlreadyCuts = x.cuts, x.ya })
			c, err := w.asks("block", tablet)
			if err != nil || c.Phase != x.phase || c.Remained != x.remained || c.Texts["detail"].Key != x.keyName || c.Session != x.session {
				t.Errorf("%v %+v", err, c)
			}
			n := 0
			for _, o := range w.e.Orders() {
				if strings.HasPrefix(o, "wireless exclusionlist") {
					n++
				}
			}
			if n > 1 {
				t.Error("repeated", w.e.Orders())
			}
		})
	}
}

// It could not be read back: it is unknown, and nothing else is said.
func TestWithoutReadOfRound(t *testing.T) {
	w := withWifi(t)
	open := w.b.open
	n := 0
	w.b.open = func(ctx context.Context, c controller.Config) (*controller.Session, error) {
		if n++; n > 2 { // the list before, the change, and no more
			return nil, controller.ErrNotAnswers
		}
		return open(ctx, c)
	}
	w.e.Con(func(e *fakeewc.Controller) { e.Cuts, e.AlreadyCuts = "wireless exclusionlist", true })
	c, err := w.asks("block", tablet)
	if err != nil || c.Phase != orders.Review || c.Remained != "unknown" || c.Texts["detail"].Key != "block.detail.unknown" {
		t.Fatalf("%v %+v", err, c)
	}
	v := w.b.View(context.Background(), true)
	if v.State != "not_answering" || v.Excluded == nil || v.Read == nil {
		t.Errorf("the last read stays: %+v", v)
	}
}

func TestDeafAndRejection(t *testing.T) {
	w := withWifi(t)
	w.e.Set("0000.5e00.530b", fakeewc.Row{Description: "Neighbor", Reason: "Manually excluded", Subtracts: "N/A"})
	w.e.Con(func(e *fakeewc.Controller) { e.Deaf = true })
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "free" || c.Texts["detail"].Key != "block.detail.not_applied" {
		t.Errorf("%v %+v", err, c)
	}
	if c, err := w.asks("unblock", "00:00:5e:00:53:0b"); err != nil || c.Phase != orders.Failed || c.Remained != "blocked" || c.Texts["detail"].Key != "block.detail.still_there" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *fakeewc.Controller) {
		e.Deaf = false
		e.Denies["wireless exclusionlist"] = "% Authorization failed."
	})
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "free" || c.Texts["detail"].Key != "error.controller.rejects" || c.Session != "not_applicable" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *fakeewc.Controller) { clear(e.Denies); e.Denies["wireless client"] = "% Invalid input" })
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done || c.Remained != "blocked" || c.Session != "failed" {
		t.Errorf("%v %+v", err, c)
	}
}

// Another device at its address: it does not authenticate, and what was known stays with its time.
func TestChangeOfFingerprint(t *testing.T) {
	w := withWifi(t)
	w.e.Set(inPoint, fakeewc.Row{Description: "x", Reason: "Manually excluded", Subtracts: "N/A"})
	w.b.View(context.Background(), true)
	other, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	w.b.c.Address = other.Dir
	w.passes(2 * time.Minute)
	v := w.b.View(context.Background(), true)
	if v.State != "fingerprint" || len(*v.Excluded) != 1 || !v.Read.Equal(w.now().Add(-2*time.Minute)) {
		t.Fatalf("%+v", v)
	}
	_, err = w.asks("unblock", tablet)
	w.failure(err, "error.controller.fingerprint")
	other.Con(func(e *fakeewc.Controller) {
		if e.Entered != 0 || len(e.Said) != 0 {
			t.Error("it authenticated or sent something")
		}
	})
}

// At most one read per minute, even if it fails and even if many are watching.
func TestNotInsists(t *testing.T) {
	w := withWifi(t)
	w.e.Con(func(e *fakeewc.Controller) { e.Out = "something odd\n" })
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			if v := w.b.View(context.Background(), true); v.State != "unreadable" || v.Excluded != nil {
				t.Errorf("%+v", v)
			}
		})
	}
	g.Wait()
	w.e.Con(func(e *fakeewc.Controller) {
		if e.Connected != 1 {
			t.Error(e.Connected)
		}
	})
	w.passes(time.Minute)
	w.b.View(context.Background(), true)
	w.e.Con(func(e *fakeewc.Controller) {
		if e.Connected != 2 {
			t.Error(e.Connected)
		}
	})
}

// The executor shut down halfway: on return it writes and reads nothing, and it is left for review.
func TestRestartToHalf(t *testing.T) {
	w := withWifi(t)
	id := ids.New()
	j := `{"id":"` + id + `","action":"block","mac":"` + tablet + `","phase":"in_progress","start":"2026-12-01T17:59:00Z","end":null,"detail":""}`
	if err := os.WriteFile(w.c.Journal, []byte("\x00\x00basura\n"+j+"\n{\"id\":"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.starts()
	c, err := w.b.State(id)
	if err != nil || c.Phase != orders.Review || c.Remained != "unknown" {
		t.Fatalf("%v %+v", err, c)
	}
	w.starts()
	if c, err := w.b.State(id); err != nil || c.Phase != orders.Review || !c.End.Equal(w.now()) {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *fakeewc.Controller) {
		if e.Connected != 0 {
			t.Error("opened a connection at startup")
		}
	})
	// the controller restarted: what was not saved is gone, and it shows
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done {
		t.Fatal(err, c)
	}
	w.e.Restart()
	w.passes(time.Minute)
	if v := w.b.View(context.Background(), true); len(*v.Excluded) != 0 {
		t.Error(*v.Excluded)
	}
}

// It became untouchable while connecting.
func TestUntouchableOfLastHour(t *testing.T) {
	w := withWifi(t)
	w.b.View(context.Background(), true)
	open := w.b.open
	w.b.open = func(ctx context.Context, c controller.Config) (*controller.Session, error) {
		if err := os.WriteFile(w.c.Untouchables(), []byte(`[{"mac":"`+tablet+`","name":"Nancy","why":"suya"}]`), 0o600); err != nil {
			t.Error(err)
		}
		return open(ctx, c)
	}
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Failed || c.Texts["detail"].Key != "error.block.untouchable" || len(w.e.Orders()) != 0 {
		t.Errorf("%v %+v", err, c)
	}
}

// Being excluded for a while is not being blocked.
func TestExcludedNotBlockedIs(t *testing.T) {
	w := withWifi(t)
	w.e.Set(inPoint, fakeewc.Row{Reason: "Wrong PSK", Subtracts: "58"})
	w.e.Con(func(e *fakeewc.Controller) { e.Deaf = true })
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "free" {
		t.Errorf("%v %+v", err, c)
	}
}

func TestOneToTime(t *testing.T) {
	w := withWifi(t)
	w.b.View(context.Background(), true)
	if !w.b.turn.TryLock() {
		t.Fatal()
	}
	_, err := w.asks("block", tablet)
	w.failure(err, "error.block.busy")
	w.b.turn.Unlock()
	w.c.Journal = t.TempDir() // it cannot be written there
	w.b.c.Journal = w.c.Journal
	_, err = w.asks("block", tablet)
	w.failure(err, "error.executor.not_recorded")
	if l := w.e.Orders(); len(l) != 0 {
		t.Error(l)
	}
}

// move: a copy of the folder without that file.
func move(t *testing.T, d, sin string) string {
	t.Helper()
	n := t.TempDir()
	l, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x.Name() != sin {
			b, err := os.ReadFile(filepath.Join(d, x.Name()))
			if err != nil || os.WriteFile(filepath.Join(n, x.Name()), b, 0o600) != nil {
				t.Fatal(err)
			}
		}
	}
	return n
}

// Mutation of blocks.go: the limit is checked again once the turn is held. Here someone else's blocks land between validating and
// taking the turn (while the PIN is checked).
func TestLimitOtherTimeWithTurn(t *testing.T) {
	w := withWifi(t)
	w.b.guard.now = func() time.Time {
		w.b.mu.Lock()
		for i := range byHour {
			id := ids.New()
			w.b.done[id] = &orders.WifiChange{ID: id, Action: orders.BlockClient, MAC: fmt.Sprintf("00:00:5e:00:53:%02x", i), Phase: orders.Done, Start: w.now()}
		}
		w.b.mu.Unlock()
		return w.now()
	}
	_, err := w.asks("block", tablet)
	w.failure(err, "error.block.limit")
}
