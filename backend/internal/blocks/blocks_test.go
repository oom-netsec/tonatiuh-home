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
	c    *orders.WifiChange // nulo: no lo conoce
	asks error
	view error
	caps chan struct{} // no contesta hasta que se cierre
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
		or := data.(orders.Block)
		r = orders.WifiChange{ID: or.ID, Action: or.Action, MAC: or.MAC, Phase: orders.InProgress, Start: time.Now().UTC()}
	case strings.HasPrefix(rpath, "/wifi/cambios/"):
		if f.c == nil {
			return fault.NotFound("no")
		}
		c := *f.c
		c.ID = strings.TrimPrefix(rpath, "/wifi/cambios/")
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
	goes     []Change
	list     int
	timeline int
}

func newer(t *testing.T) *bench {
	t.Helper()
	d := t.TempDir()
	op, err := db.Open(t.Context(), filepath.Join(d, "operacion.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	bit := auditlog.New(op, filepath.Join(d, "ancla"), time.Now)
	ctx, end := context.WithCancel(context.Background())
	b := &bench{f: &fake{}, bit: bit}
	log := slog.New(slog.DiscardHandler)
	ac := actions.New(ctx, b.f, op, bit, time.Now, log, func(orders.State) {})
	b.s = New(ctx, op, bit, ac, time.Now, log)
	b.s.Notify = func(c Change) { b.mu.Lock(); b.goes = append(b.goes, c); b.mu.Unlock() }
	b.s.List = func() { b.mu.Lock(); b.list++; b.mu.Unlock() }
	b.s.Timeline = func() { b.mu.Lock(); b.timeline++; b.mu.Unlock() }
	t.Cleanup(func() { end(); b.s.Wait(); ac.Wait(); op.Close() })
	return b
}

func (b *bench) with(f func(*fake)) { b.f.mu.Lock(); f(b.f); b.f.mu.Unlock() }

func (b *bench) changes(t *testing.T) Change {
	t.Helper()
	n := "Tableta"
	c, err := b.s.Change(t.Context(), orders.Block{Action: "bloquear", MAC: "00:00:5e:00:53:09"}, &n, "porque sí", "admin")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestContinuesAndCloses(t *testing.T) {
	b := newer(t)
	b.with(func(f *fake) {
		f.c = &orders.WifiChange{Action: "bloquear", MAC: "00:00:5e:00:53:09", Phase: orders.InProgress, Step: "leyendo"}
	})
	c := b.changes(t)
	time.Sleep(2 * probe)
	if x, err := b.s.One(t.Context(), c.ID); err != nil || x.Step != "leyendo" {
		t.Errorf("%v %+v", err, x)
	}
	end := time.Now().UTC()
	b.with(func(f *fake) {
		f.c = &orders.WifiChange{Action: "bloquear", MAC: "00:00:5e:00:53:09", Phase: orders.Done, Remained: "bloqueado", Detail: "Bloqueado", Raw: "lo crudo 192.0.2.2", End: &end}
	})
	b.s.Wait()
	x, err := b.s.One(t.Context(), c.ID)
	if err != nil || x.Phase != orders.Done || x.Raw != "" || x.Reason != "porque sí" || *x.Name != "Tableta" {
		t.Errorf("%v %+v", err, x)
	}
	if len(b.goes) != 3 || b.goes[2].Raw != "" || b.timeline != 1 {
		t.Errorf("%d %+v", b.timeline, b.goes)
	}
	l, err := b.bit.De(t.Context(), "wifi: bloquear", "00:00:5e:00:53:09", time.Time{})
	if err != nil || len(l) != 2 || !strings.Contains(l[0].Detail+l[1].Detail, "lo crudo") {
		t.Errorf("%v %+v", err, l)
	}
	for _, f := range []string{orders.Done, orders.Review, orders.Failed} {
		x.Phase = f
		if err := b.s.b.Tx(t.Context(), func(tx db.Querier) error { return b.s.set(t.Context(), tx, x) }); err != nil {
			t.Fatal(err)
		}
		e, err := b.s.Between(t.Context(), end.Add(-time.Minute), end.Add(time.Minute))
		if err != nil || (len(e) == 1) != (f != orders.Failed) || f == orders.Review && e[0].T.Key != "linea.bloqueo.revisar" {
			t.Error(f, e, err)
		}
	}
}

// El ejecutor no lo conoce: primero se insiste; después, no se sabe.
func TestNotKnows(t *testing.T) {
	b := newer(t)
	b.s.waitTime = 3 * probe
	c := b.changes(t)
	time.Sleep(probe * 3 / 2)
	if x, _ := b.s.One(t.Context(), c.ID); x.Phase != orders.InProgress {
		t.Error("se rindió antes de tiempo", x)
	}
	b.s.Wait()
	if x, err := b.s.One(t.Context(), c.ID); err != nil || x.Phase != orders.Review || x.Remained != "no_se_sabe" || x.End == nil {
		t.Errorf("%v %+v", err, x)
	}
}

func TestRejectionAndNotKnows(t *testing.T) {
	b := newer(t)
	b.with(func(f *fake) { f.asks = fault.Conflict("ya", "no") })
	if _, err := b.s.Change(t.Context(), orders.Block{Action: "bloquear", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin"); err == nil {
		t.Fatal()
	}
	if l, err := b.s.All(t.Context()); err != nil || len(l) != 0 {
		t.Error("lo negado no queda", l, err)
	}
	b.with(func(f *fake) { f.asks = signing.ErrNoResponse })
	b.s.waitTime = probe
	_, err := b.s.Change(t.Context(), orders.Block{Action: "bloquear", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin")
	if f := fault.De(err); f == nil || f.Text.Key != "error.ejecutor.no_se_sabe" || f.Detail["cambio"] == nil {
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
		b.with(func(f *fake) { f.w = orders.Wifi{State: state, Excluded: l} })
		if _, err := b.s.View(t.Context(), read); err != nil {
			t.Fatal(err)
		}
	}
	watches("listo", &[]orders.Excluded{a, z}, true)
	watches("listo", &[]orders.Excluded{z, a}, true) // el orden no es un cambio
	watches("no_contesta", nil, true)                // ni dejar de saber
	watches("listo", &[]orders.Excluded{a, z}, true)
	if b.list != 0 {
		t.Error(b.list)
	}
	watches("listo", &[]orders.Excluded{a}, true)
	if b.list != 1 {
		t.Error(b.list)
	}
	count := func() int {
		var w strings.Builder
		if err := b.bit.Export(t.Context(), &w); err != nil {
			t.Fatal(err)
		}
		return strings.Count(w.String(), "wifi: huella del controlador")
	}
	watches("huella", nil, false)
	for range 3 {
		watches("huella", nil, true)
	}
	watches("no_contesta", nil, true)
	watches("huella", nil, true)
	if n := count(); n != 1 {
		t.Error("un renglón por cambio", n)
	}
	watches("listo", &[]orders.Excluded{a}, true)
	watches("huella", nil, true)
	if n := count(); n != 2 {
		t.Error(n)
	}
}

// Quien mira no se queda esperando a un aparato.
func TestNotWait(t *testing.T) {
	b := newer(t)
	caps := make(chan struct{})
	b.with(func(f *fake) { f.caps = caps; f.w = orders.Wifi{State: "listo", Excluded: &[]orders.Excluded{}} })
	ini := time.Now()
	_, err := b.s.Recent(t.Context())
	if f := fault.De(err); f == nil || f.HTTP != 503 || time.Since(ini) > 2*time.Second {
		t.Error(err, time.Since(ini))
	}
	close(caps)
	b.s.Wait()
	if b.list != 1 {
		t.Error("al llegar no avisó", b.list)
	}
	b.with(func(f *fake) { f.caps = nil })
	if w, err := b.s.Recent(t.Context()); err != nil || w.State != "listo" || b.list != 1 {
		t.Error(w, err, b.list)
	}
	caps = make(chan struct{})
	b.with(func(f *fake) { f.caps = caps })
	if w, err := b.s.Recent(t.Context()); err != nil || w.State != "listo" {
		t.Error("lo sabido hace poco vale", w, err)
	}
	b.s.now = func() time.Time { return time.Now().Add(time.Hour) }
	if w, err := b.s.Recent(t.Context()); err == nil {
		t.Error("lo viejo no se da por nuevo", w)
	}
	close(caps)
	b.s.Wait()
	b.with(func(f *fake) { f.caps = nil; f.view = fault.Device("x") })
	if _, err := b.s.Recent(t.Context()); fault.De(err) == nil || fault.De(err).HTTP != 503 {
		t.Error(err)
	}
}

func TestLastOnly(t *testing.T) {
	b := newer(t)
	b.with(func(f *fake) { f.asks = errors.New("x") })
	if err := b.s.b.Tx(t.Context(), func(tx db.Querier) error {
		for i := range maximum + 20 {
			c := Change{WifiChange: orders.WifiChange{ID: time.Unix(int64(i), 0).Format("20060102150405"), Phase: orders.Done}}
			if err := b.s.set(t.Context(), tx, c); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(t.Context(), "INSERT INTO ajustes VALUES ('otra cosa', 'x')"); err != nil {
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
