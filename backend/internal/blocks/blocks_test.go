package blocks

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
)

type fake struct {
	mu   sync.Mutex
	w    orders.Wifi
	c    *orders.WifiChange // nil: it does not know it
	asks error
	view error
	caps chan struct{} // does not answer until closed
}

func (f *fake) Request(_ context.Context, method, rpath string, data, destination any) error {
	f.mu.Lock()
	caps := f.caps
	f.mu.Unlock()
	if caps != nil {
		<-caps
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if rpath == "/wifi" && method == "GET" && f.view != nil {
		return f.view
	}
	var r any = f.w
	switch {
	case method == "POST":
		if f.asks != nil {
			return f.asks
		}
		o := data.(orders.Block)
		r = orders.WifiChange{ID: o.ID, Action: o.Action, MAC: o.MAC, Phase: orders.InProgress, Start: time.Now().UTC()}
	case strings.HasPrefix(rpath, "/wifi/changes/"):
		if f.c == nil {
			return fault.NotFound("no")
		}
		c := *f.c
		c.ID = strings.TrimPrefix(rpath, "/wifi/changes/")
		r = c
	}
	j, _ := json.Marshal(r)
	return json.Unmarshal(j, destination)
}

type bench struct {
	s        *Service
	f        *fake
	bit      *auditlog.AuditLog
	mu       sync.Mutex
	va       []Change
	list     int
	timeline int
}

func newer(t *testing.T) *bench {
	t.Helper()
	d := t.TempDir()
	op, err := db.Open(t.Context(), filepath.Join(d, "operations.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	bit := auditlog.New(op, filepath.Join(d, "anchor"), time.Now)
	ctx, end := context.WithCancel(context.Background())
	b := &bench{f: &fake{}, bit: bit}
	log := slog.New(slog.DiscardHandler)
	ac := actions.New(ctx, b.f, op, bit, time.Now, log, func(orders.State) {})
	b.s = New(ctx, op, bit, ac, time.Now, log)
	b.s.Notify = func(c Change) { b.mu.Lock(); b.va = append(b.va, c); b.mu.Unlock() }
	b.s.List = func() { b.mu.Lock(); b.list++; b.mu.Unlock() }
	b.s.Timeline = func() { b.mu.Lock(); b.timeline++; b.mu.Unlock() }
	t.Cleanup(func() { end(); b.s.Wait(); ac.Wait(); op.Close() })
	return b
}

func (b *bench) con(f func(*fake)) { b.f.mu.Lock(); f(b.f); b.f.mu.Unlock() }

func (b *bench) changes(t *testing.T) Change {
	t.Helper()
	n := "Tableta"
	c, err := b.s.Change(t.Context(), orders.Block{Action: "block", MAC: "00:00:5e:00:53:09"}, &n, "porque sí", "admin")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestContinuesAndCloses(t *testing.T) {
	b := newer(t)
	b.con(func(f *fake) {
		f.c = &orders.WifiChange{Action: "block", MAC: "00:00:5e:00:53:09", Phase: orders.InProgress, Step: "reading"}
	})
	c := b.changes(t)
	time.Sleep(2 * probe)
	if x, err := b.s.One(t.Context(), c.ID); err != nil || x.Step != "reading" {
		t.Errorf("%v %+v", err, x)
	}
	end := time.Now().UTC()
	b.con(func(f *fake) {
		f.c = &orders.WifiChange{Action: "block", MAC: "00:00:5e:00:53:09", Phase: orders.Done, Remained: "blocked", Detail: "Bloqueado", Raw: "lo crudo 192.0.2.2", End: &end}
	})
	b.s.Wait()
	x, err := b.s.One(t.Context(), c.ID)
	if err != nil || x.Phase != orders.Done || x.Raw != "" || x.Reason != "porque sí" || *x.Name != "Tableta" {
		t.Errorf("%v %+v", err, x)
	}
	if len(b.va) != 3 || b.va[2].Raw != "" || b.timeline != 1 {
		t.Errorf("%d %+v", b.timeline, b.va)
	}
	l, err := b.bit.From(t.Context(), "wifi: block", "00:00:5e:00:53:09", time.Time{})
	if err != nil || len(l) != 2 || !strings.Contains(l[0].Detail+l[1].Detail, "lo crudo") {
		t.Errorf("%v %+v", err, l)
	}
	for _, f := range []string{orders.Done, orders.Review, orders.Failed} {
		x.Phase = f
		if err := b.s.b.Tx(t.Context(), func(tx db.Querier) error { return b.s.set(t.Context(), tx, x) }); err != nil {
			t.Fatal(err)
		}
		e, err := b.s.Between(t.Context(), end.Add(-time.Minute), end.Add(time.Minute))
		if err != nil || (len(e) == 1) != (f != orders.Failed) || f == orders.Review && e[0].T.Key != "timeline.block.review" {
			t.Error(f, e, err)
		}
	}
}

// The executor does not know it: first it retries; later, the result is unknown.
func TestNotKnows(t *testing.T) {
	b := newer(t)
	b.s.waitTime = 3 * probe
	c := b.changes(t)
	time.Sleep(probe * 3 / 2)
	if x, _ := b.s.One(t.Context(), c.ID); x.Phase != orders.InProgress {
		t.Error("gave up too early", x)
	}
	b.s.Wait()
	if x, err := b.s.One(t.Context(), c.ID); err != nil || x.Phase != orders.Review || x.Remained != "unknown" || x.End == nil {
		t.Errorf("%v %+v", err, x)
	}
}

func TestRejectionAndNotKnows(t *testing.T) {
	b := newer(t)
	b.con(func(f *fake) { f.asks = fault.Conflict("already", "no") })
	if _, err := b.s.Change(t.Context(), orders.Block{Action: "block", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin"); err == nil {
		t.Fatal()
	}
	if l, err := b.s.All(t.Context()); err != nil || len(l) != 0 {
		t.Error("what was denied does not stay", l, err)
	}
	b.con(func(f *fake) { f.asks = signing.ErrNoResponse })
	b.s.waitTime = probe
	_, err := b.s.Change(t.Context(), orders.Block{Action: "block", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin")
	if f := fault.From(err); f == nil || f.Text.Key != "error.executor.unknown" || f.Detail["change"] == nil {
		t.Error(err)
	}
	b.s.Wait()
	if l, err := b.s.All(t.Context()); err != nil || len(l) != 1 || l[0].Phase != orders.Review {
		t.Error(l, err)
	}
}

func TestListAndFingerprint(t *testing.T) {
	b := newer(t)
	a, z := orders.Excluded{MAC: "00:00:5e:00:53:0a"}, orders.Excluded{MAC: "00:00:5e:00:53:0b"}
	watches := func(state string, l *[]orders.Excluded, read bool) {
		t.Helper()
		b.con(func(f *fake) { f.w = orders.Wifi{State: state, Excluded: l} })
		if _, err := b.s.View(t.Context(), read); err != nil {
			t.Fatal(err)
		}
	}
	watches("ready", &[]orders.Excluded{a, z}, true)
	watches("ready", &[]orders.Excluded{z, a}, true) // the order is not a change
	watches("not_answering", nil, true)              // nor is ceasing to know
	watches("ready", &[]orders.Excluded{a, z}, true)
	if b.list != 0 {
		t.Error(b.list)
	}
	watches("ready", &[]orders.Excluded{a}, true)
	if b.list != 1 {
		t.Error(b.list)
	}
	count := func() int {
		var w strings.Builder
		if err := b.bit.Export(t.Context(), &w); err != nil {
			t.Fatal(err)
		}
		return strings.Count(w.String(), "wifi: controller fingerprint")
	}
	watches("fingerprint", nil, false)
	for range 3 {
		watches("fingerprint", nil, true)
	}
	watches("not_answering", nil, true)
	watches("fingerprint", nil, true)
	if n := count(); n != 1 {
		t.Error("one line per change", n)
	}
	watches("ready", &[]orders.Excluded{a}, true)
	watches("fingerprint", nil, true)
	if n := count(); n != 2 {
		t.Error(n)
	}
}

// A viewer is not left waiting on a device.
func TestNotWait(t *testing.T) {
	b := newer(t)
	caps := make(chan struct{})
	b.con(func(f *fake) { f.caps = caps; f.w = orders.Wifi{State: "ready", Excluded: &[]orders.Excluded{}} })
	ini := time.Now()
	_, err := b.s.Recent(t.Context())
	if f := fault.From(err); f == nil || f.HTTP != 503 || time.Since(ini) > 2*time.Second {
		t.Error(err, time.Since(ini))
	}
	close(caps)
	b.s.Wait()
	if b.list != 1 {
		t.Error("did not notify on arrival", b.list)
	}
	b.con(func(f *fake) { f.caps = nil })
	if w, err := b.s.Recent(t.Context()); err != nil || w.State != "ready" || b.list != 1 {
		t.Error(w, err, b.list)
	}
	caps = make(chan struct{})
	b.con(func(f *fake) { f.caps = caps })
	if w, err := b.s.Recent(t.Context()); err != nil || w.State != "ready" {
		t.Error("what was known recently counts", w, err)
	}
	b.s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if w, err := b.s.Recent(t.Context()); err == nil {
		t.Error("old data is not passed off as new", w)
	}
	close(caps)
	b.s.Wait()
	b.con(func(f *fake) { f.caps = nil; f.view = fault.Device("x") })
	if _, err := b.s.Recent(t.Context()); fault.From(err) == nil || fault.From(err).HTTP != 503 {
		t.Error(err)
	}
}

func TestLastOnly(t *testing.T) {
	b := newer(t)
	b.con(func(f *fake) { f.asks = errors.New("x") })
	if err := b.s.b.Tx(t.Context(), func(tx db.Querier) error {
		for i := range maximum + 20 {
			c := Change{WifiChange: orders.WifiChange{ID: time.Unix(int64(i), 0).Format("20060102150405"), Phase: orders.Done}}
			if err := b.s.set(t.Context(), tx, c); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(t.Context(), "INSERT INTO settings VALUES ('otra cosa', 'x')"); err != nil {
			return err
		}
		return b.s.prune(t.Context(), tx)
	}); err != nil {
		t.Fatal(err)
	}
	l, err := b.s.All(t.Context())
	if err != nil || len(l) != maximum || l[0].ID != time.Unix(maximum+19, 0).Format("20060102150405") {
		t.Error(len(l), err)
	}
}
