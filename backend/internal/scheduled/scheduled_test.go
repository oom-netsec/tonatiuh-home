package scheduled

import (
	"context"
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
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts/catalog"
)

func init() { catalog.Watch() }

var ctx = context.Background()

type executor struct {
	mu          sync.Mutex
	permissions map[string]orders.Permission
	ran         []time.Time
	err         error // a correr
	down        error
	noKnow      bool   // lo recibe y no contesta
	phase       string // cómo va lo que corrió
	now         func() time.Time
}

func (e *executor) Request(_ context.Context, method, rpath string, data, destination any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down != nil {
		return e.down
	}
	switch x := data.(type) {
	case orders.NewPermission:
		x.Created = e.now().UTC()
		e.permissions[x.ID] = x.Permission
		if e.noKnow {
			return signing.ErrNoResponse
		}
		*destination.(*orders.Permission) = x.Permission
		return nil
	case orders.Occasion:
		id := strings.TrimSuffix(strings.TrimPrefix(rpath, "/permissions/"), "/run")
		p, there := e.permissions[id]
		if !there {
			return fault.NotFound("Ese cambio programado no existe").T("error.scheduledChange.not_found")
		}
		if e.err != nil {
			return e.err
		}
		e.ran = append(e.ran, x.Due)
		*destination.(*orders.State) = orders.State{ID: x.ID, Action: p.Action, Port: &p.Port, Phase: orders.InProgress, Start: e.now()}
		return nil
	}
	if x, es := data.(orders.Plan); es {
		*destination.(*orders.PlanState) = orders.PlanState{ID: x.ID, Port: x.Port, Phase: orders.InProgress, Start: e.now()}
		return nil
	}
	if method == "DELETE" {
		delete(e.permissions, strings.TrimPrefix(rpath, "/permissions/"))
		return nil
	}
	switch d := destination.(type) {
	case *[]orders.Permission:
		for _, p := range e.permissions {
			*d = append(*d, p)
		}
	case *orders.PlanState:
		*d = orders.PlanState{ID: strings.TrimPrefix(rpath, "/plans/"), Port: "Gi0/8", Phase: orders.InProgress}
	case *orders.State:
		*d = orders.State{ID: strings.TrimPrefix(rpath, "/actions/"), Action: "bounce", Phase: e.phase, Detail: "quedó abajo"}
	}
	return nil
}

type bench struct {
	t    *testing.T
	s    *Service
	e    *executor
	b    *db.Base
	bit  *auditlog.AuditLog
	mu   sync.Mutex
	hour time.Time
	mono time.Duration
	sync bool
	adm  func(string) bool
	av   int
}

func (x *bench) now() time.Time { x.mu.Lock(); defer x.mu.Unlock(); return x.hour }

// pasa el tiempo de verdad, revisando cada 5 s como el núcleo.
func (x *bench) passes(d time.Duration) {
	x.t.Helper()
	for ; d > 0; d -= 5 * time.Second {
		x.mu.Lock()
		x.hour, x.mono = x.hour.Add(5*time.Second), x.mono+5*time.Second
		x.mu.Unlock()
		x.review()
	}
}

func (x *bench) review() {
	x.t.Helper()
	if err := x.s.Review(ctx); err != nil {
		x.t.Fatal(err)
	}
}

// salta la hora sin que pase el tiempo.
func (x *bench) skips(d time.Duration) { x.mu.Lock(); x.hour = x.hour.Add(d); x.mu.Unlock() }

var timezone, _ = time.LoadLocation("Etc/GMT+6")

func newer(t *testing.T) *bench {
	t.Helper()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	x := &bench{t: t, b: b, hour: time.Date(2026, 12, 2, 9, 59, 0, 0, time.UTC), sync: true, adm: func(c string) bool { return c == "id-jefe" }, bit: auditlog.New(b, "", time.Now)} // un minuto antes de las 4:00
	x.e = &executor{permissions: map[string]orders.Permission{}, phase: orders.Done, now: x.now}
	x.starts()
	t.Cleanup(func() { b.Close() })
	return x
}

// arranca un núcleo nuevo con la misma base.
func (x *bench) starts() {
	c, end := context.WithCancel(ctx)
	ac := actions.New(c, x.e, x.b, x.bit, x.now, slog.New(slog.DiscardHandler), func(orders.State) {})
	x.t.Cleanup(func() { end(); ac.Wait() })
	x.s = New(x.b, x.bit, ac, timezone, x.now, func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.sync }, slog.New(slog.DiscardHandler))
	x.s.mono = func() time.Duration { x.mu.Lock(); defer x.mu.Unlock(); return x.mono }
	x.s.sleep = func(context.Context, time.Duration) { time.Sleep(5 * time.Millisecond) }
	x.s.IsAdmin = func(_ context.Context, c string) (bool, error) { return x.adm(c), nil }
	x.s.Notify = func(Scheduled) { x.mu.Lock(); x.av++; x.mu.Unlock() }
	ac.OnClose = x.s.Closed
}

func (x *bench) create(c scheduler.When) string {
	x.t.Helper()
	p, err := x.s.Create(ctx, Scheduled{Action: "bounce", Port: "Gi0/9", When: c, Who: "jefe", Account: "id-jefe", Since: "192.0.2.9"}, "482913", true)
	if err != nil {
		x.t.Fatal(err)
	}
	return p.ID
}

func (x *bench) one(id string) Scheduled {
	x.t.Helper()
	p, err := x.s.Una(ctx, id)
	if err != nil {
		x.t.Fatal(err)
	}
	return p
}

// ultima corrida: resultado y clave del motivo.
func (x *bench) last(id string) string {
	x.t.Helper()
	p := x.one(id)
	if len(p.Runs) == 0 {
		return ""
	}
	return p.Runs[0].Result + " " + p.Runs[0].Texts["reason"].Key
}

func (x *bench) waitTime(id, want string) {
	x.t.Helper()
	for range 400 {
		if x.last(id) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	x.t.Fatalf("%q, quería %q", x.last(id), want)
}

func (x *bench) trace() string {
	p, err := x.bit.Page(ctx, 0, 100)
	if err != nil {
		x.t.Fatal(err)
	}
	var s strings.Builder
	for _, a := range p {
		s.WriteString(a.Who + "|" + a.What + "|" + a.Detail + "\n")
	}
	if strings.Contains(s.String(), "482913") {
		x.t.Fatal("el PIN quedó en la bitácora")
	}
	return s.String()
}

var (
	wings4   = scheduler.When{Type: "once", Date: "2026-12-02", Hour: "04:00"}
	everyDay = scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}}
	inPoint  = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	notOff   = "no_se_hizo programada.no.apagado"
	notClock = "no_se_hizo programada.no.reloj"
)

func TestRunsToItsHourATime(t *testing.T) {
	x := newer(t)
	id := x.create(wings4)
	x.passes(50 * time.Second)
	if x.last(id) != "" {
		t.Fatal("antes de tiempo")
	}
	x.passes(3 * time.Minute)
	x.waitTime(id, "hecha programada.hecha")
	x.passes(5 * time.Minute)
	p := x.one(id)
	if len(x.e.ran) != 1 || !x.e.ran[0].Equal(inPoint) || p.Active || len(p.Runs) != 1 || p.Runs[0].Action == nil {
		t.Fatalf("%v %+v", x.e.ran, p)
	}
	if r := x.trace(); !strings.Contains(r, "jefe|programada: crear") || !strings.Contains(r, "jefe|accion: bounce|aceptada") {
		t.Error(r)
	}
	if x.av < 3 {
		t.Error("sin avisar", x.av)
	}
}

func TestFailedNotRepeats(t *testing.T) {
	x := newer(t)
	x.e.phase = orders.Failed
	id := x.create(wings4)
	x.passes(2 * time.Minute)
	x.waitTime(id, "fallo ")
	x.passes(2 * time.Minute)
	if len(x.e.ran) != 1 || x.one(id).Runs[0].Reason != "quedó abajo" {
		t.Error(x.e.ran, x.one(id).Runs)
	}
}

func TestClockThatSkipsNotFires(t *testing.T) {
	x := newer(t)
	id, d := x.create(wings4), x.create(everyDay)
	x.passes(10 * time.Second)
	x.skips(90 * time.Second) // cae justo después de su hora: dentro del margen, pero saltó
	x.passes(time.Minute)
	if x.last(id) != notClock || x.last(d) != notClock || len(x.e.ran) != 0 {
		t.Fatal(x.last(id), x.last(d), x.e.ran)
	}
	x.skips(72 * time.Hour)
	x.passes(time.Minute)
	if n := len(x.one(d).Runs); n != 4 || len(x.e.ran) != 0 {
		t.Error(n, x.e.ran)
	}
	if !strings.Contains(x.trace(), "jefe|programada: no se hizo") {
		t.Error("sin rastro")
	}
}

func TestClockThatReturnsNotRepeats(t *testing.T) {
	x := newer(t)
	d := x.create(everyDay)
	x.passes(2 * time.Minute)
	x.waitTime(d, "hecha programada.hecha")
	x.skips(-10 * time.Minute)
	x.passes(20 * time.Minute)
	if len(x.e.ran) != 1 || len(x.one(d).Runs) != 1 {
		t.Error(x.e.ran, x.one(d).Runs)
	}
	x.mu.Lock()
	x.hour, x.mono = x.hour.Add(23*time.Hour+48*time.Minute), x.mono+23*time.Hour+48*time.Minute
	x.mu.Unlock()
	x.passes(3 * time.Minute) // y al otro día sí
	x.until(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.ran) == 2 })
}

func (x *bench) until(f func() bool) {
	x.t.Helper()
	for range 400 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	x.t.Fatal("no llegó")
}

func TestHourWithoutSync(t *testing.T) {
	x := newer(t)
	d := x.create(everyDay)
	x.passes(5 * time.Second)
	x.sync = false
	x.passes(90 * time.Second)
	if x.last(d) != "" {
		t.Fatal("decidió con la hora sin sincronizar")
	}
	x.sync = true
	x.passes(10 * time.Second)
	if x.last(d) != notClock || len(x.e.ran) != 0 {
		t.Error(x.last(d), x.e.ran)
	}
}

func TestOffPiToItsHour(t *testing.T) {
	x := newer(t)
	id, d := x.create(wings4), x.create(everyDay)
	x.passes(5 * time.Second)
	x.skips(70 * time.Second) // dentro del margen: igual no se corre lo de antes de arrancar
	x.starts()
	x.review()
	if x.last(id) != notOff || x.last(d) != notOff || len(x.e.ran) != 0 || x.one(id).Active || !x.one(d).Active {
		t.Fatal(x.last(id), x.last(d), x.e.ran)
	}
	x.e.mu.Lock()
	defer x.e.mu.Unlock()
	if _, remains := x.e.permissions[id]; remains || len(x.e.permissions) != 1 {
		t.Error("el permiso de la que ya pasó sigue")
	}
}

func TestDeathToHalf(t *testing.T) {
	for name, c := range map[string]struct {
		phase string // de la acción guardada; vacía: nunca se pidió
		want  string
	}{"sin pedir": {phase: "", want: notOff}, "ya hecha": {phase: orders.Done, want: "hecha programada.hecha"}, "running": {phase: orders.InProgress, want: "hecha programada.hecha"}} {
		t.Run(name, func(t *testing.T) {
			x := newer(t)
			id, action := x.create(wings4), "0197a000-0000-7000-8000-000000000009"
			if _, err := x.s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
				p.Runs = []Run{{Due: inPoint, Result: InProgress, Action: &action}}
				x.s.advance(p, inPoint)
				return nil, nil
			}); err != nil {
				t.Fatal(err)
			}
			if c.phase != "" {
				if err := x.b.Tx(ctx, func(tx db.Querier) error {
					_, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES (?,'bounce','Gi0/9',?,'',?,'jefe','')", action, c.phase, x.now().Unix())
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			x.skips(time.Minute)
			x.starts()
			if err := x.s.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			if err := x.s.ac.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			x.waitTime(id, c.want)
			x.passes(time.Minute)
			if len(x.e.ran) != 0 {
				t.Error("se repitió")
			}
		})
	}
}

func TestRevalidates(t *testing.T) {
	for name, c := range map[string]struct {
		f    func(*bench)
		want string
	}{
		"ya no es admin": {f: func(x *bench) { x.adm = func(string) bool { return false } }, want: "no_se_hizo programada.no.usuario"},
		"protected": {f: func(x *bench) {
			x.e.err = fault.Forbidden("port", "x").T("error.scheduledChange.port", "port", "Gi0/9")
		}, want: "no_se_hizo programada.no.protegido"},
		"cambió": {f: func(x *bench) {
			x.e.err = fault.Conflict("change", "x").T("scheduledChange.skipped.change", "port", "Gi0/9")
		}, want: "no_se_hizo programada.no.cambio"},
		"busy":               {f: func(x *bench) { x.e.err = fault.Conflict("busy", "x").T("error.action.missing_port") }, want: "no_se_hizo programada.no.ocupado"},
		"sin PIN":            {f: func(x *bench) { x.e.err = fault.NotAvailable("executor", "x").T("error.executor.no_pin") }, want: "no_se_hizo programada.no.pin"},
		"reloj del ejecutor": {f: func(x *bench) { x.e.err = fault.Conflict("clock", "x").T("error.scheduledChange.clock") }, want: notClock},
		"sin permiso":        {f: func(x *bench) { clear(x.e.permissions) }, want: "no_se_hizo programada.no.permiso"},
		"switch mudo":        {f: func(x *bench) { x.e.err = fault.Device("x").T("error.switch.not_answering", "reason", "x") }, want: "fallo programada.fallo.sin_contestar"},
		"sin PoE":            {f: func(x *bench) { x.e.err = fault.Invalid("port", "x").T("error.action.no_poe", "port", "Gi0/9") }, want: "no_se_hizo programada.no.estado"},
		"ejecutor caído":     {f: func(x *bench) { x.e.down = signing.ErrNoService }, want: "no_se_hizo programada.no.estado"},
		"PIN cambiado":       {f: func(x *bench) { x.e.err = fault.Conflict("change", "x").T("scheduledChange.skipped.pin_change") }, want: "no_se_hizo programada.no.pin_cambio"},
		"plan corriendo en otro puerto": {f: func(x *bench) {
			v := "PC"
			if _, err := x.s.ac.RunPlan(ctx, actions.Apply, "482913", "jefe", "192.0.2.9", false, func() (actions.Request, error) {
				return actions.Request{Plan: actions.Plan{ID: ids.New(), Port: "Gi0/8", Template: "pc", Who: "jefe", Start: x.now(), Copy: []string{}, Reverse: []string{},
					Lines: []actions.PlanLine{{Step: templates.Step{ID: "description", Action: "description", Value: &v, Command: "description PC"}, Result: orders.Pending}}},
					Changes: []orders.PlanChange{{Line: "description", Action: "description", Value: &v}}}, nil
			}); err != nil {
				x.t.Fatal(err)
			}
		}, want: "no_se_hizo programada.no.ocupado"},
		"plan abierto": {f: func(x *bench) {
			_ = x.b.Tx(ctx, func(tx db.Querier) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES ('plan Gi0/9', '{\"phase\":\"in_progress\",\"port\":\"Gi0/9\"}')")
				return err
			})
		}, want: "no_se_hizo programada.no.plan"},
	} {
		t.Run(name, func(t *testing.T) {
			x := newer(t)
			id := x.create(wings4)
			x.passes(5 * time.Second)
			c.f(x)
			x.passes(3 * time.Minute)
			if x.last(id) != c.want || len(x.e.ran) != 0 || len(x.one(id).Runs) != 1 {
				t.Error(x.one(id).Runs)
			}
			if !strings.Contains(x.trace(), "jefe|programada: no se hizo") {
				t.Error("sin rastro")
			}
		})
	}
}

// La segunda espera a que acabe la primera; si se cancela mientras, no corre.
func TestTwoSameToHour(t *testing.T) {
	x := newer(t)
	x.e.phase = orders.InProgress
	var inQueue []int
	x.s.sleep = func(context.Context, time.Duration) {
		x.e.mu.Lock()
		inQueue = append(inQueue, len(x.e.ran))
		x.e.phase = orders.Done
		x.e.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	a := x.create(wings4)
	b := x.create(scheduler.When{Type: "once", Date: "2026-12-02", Hour: "04:00"})
	x.passes(3 * time.Minute)
	x.waitTime(a, "hecha programada.hecha")
	x.waitTime(b, "hecha programada.hecha")
	if len(inQueue) == 0 || inQueue[0] != 1 {
		t.Error("la segunda no esperó", inQueue)
	}
}

func TestCancelledInQueue(t *testing.T) {
	x := newer(t)
	x.e.phase = orders.InProgress
	a, b := x.create(wings4), x.create(wings4)
	x.s.sleep = func(context.Context, time.Duration) {
		x.e.mu.Lock()
		x.e.phase = orders.Done
		x.e.mu.Unlock()
		for _, id := range []string{a, b} { // la que está formada
			if p := x.one(id); p.Active && len(p.Runs) == 0 {
				if err := x.s.Cancel(ctx, id, "other", ""); err != nil {
					x.t.Error(err)
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	x.passes(2 * time.Minute)
	x.until(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.ran) == 1 })
	if len(x.one(a).Runs)+len(x.one(b).Runs) != 1 {
		t.Error(x.one(a).Runs, x.one(b).Runs)
	}
}

// La hora salta dos años y se corrige: la agenda vuelve, y lo dice.
func TestHugeJumpAndReturn(t *testing.T) {
	x := newer(t)
	d := x.create(everyDay)
	x.passes(10 * time.Second)
	two := (2*365*24 + 3) * time.Hour
	x.skips(two)
	x.passes(time.Minute)
	x.skips(-two)
	x.passes(5 * time.Second)
	p := x.one(d)
	if p.Seen.After(x.now()) || len(p.Runs) != 1 || x.last(d) != notClock || p.Runs[0].Due.After(x.now()) {
		t.Fatalf("%+v", p)
	}
	x.starts() // y queda guardado
	x.mu.Lock()
	x.hour, x.mono = x.hour.Add(23*time.Hour+50*time.Minute), 0
	x.mu.Unlock()
	x.review()
	x.passes(15 * time.Minute)
	x.until(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.ran) == 1 })
	if len(x.one(d).Runs) > 3 {
		t.Error(x.one(d).Runs)
	}
}

// Al regresar la hora, la ocasión que acaba de pasar tampoco se corre.
func TestExactReturnsAfterOfItsHour(t *testing.T) {
	x := newer(t)
	d := x.create(everyDay)
	x.passes(5 * time.Second)
	x.skips(48 * time.Hour)
	x.passes(5 * time.Second)
	x.skips(-48*time.Hour + 90*time.Second) // 4:00:40
	x.passes(time.Minute)
	if len(x.e.ran) != 0 || x.last(d) != notClock {
		t.Error(x.e.ran, x.one(d).Runs)
	}
}

func TestLateNotRuns(t *testing.T) {
	x := newer(t)
	id := x.create(wings4)
	x.passes(5 * time.Second)
	x.mu.Lock() // el núcleo se atoró: pasó el tiempo de verdad, sin que nadie mirara
	x.hour, x.mono = x.hour.Add(4*time.Minute), x.mono+4*time.Minute
	x.mu.Unlock()
	x.review()
	if x.last(id) != "no_se_hizo programada.no.ocupado" || len(x.e.ran) != 0 {
		t.Error(x.last(id))
	}
	if len(x.e.permissions) != 0 {
		t.Error("el permiso de la que se perdió sigue")
	}
}

func TestCreateToHalfNotLeavesPermission(t *testing.T) {
	x := newer(t)
	p := Scheduled{Action: "bounce", Port: "Gi0/9", When: wings4, Who: "jefe", Account: "id-jefe"}
	x.e.noKnow = true
	if _, err := x.s.Create(ctx, p, "482913", true); err == nil || len(x.e.permissions) != 0 {
		t.Fatal("no se supo si se dio", err, x.e.permissions)
	}
	x.e.noKnow = false
	if err := x.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "CREATE TRIGGER lleno BEFORE INSERT ON settings WHEN NEW.key LIKE 'scheduled_change %' BEGIN SELECT RAISE(ABORT, 'disco lleno'); END")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.s.Create(ctx, p, "482913", true); err == nil || len(x.e.permissions) != 0 {
		t.Fatal("la base falló y quedó el permiso", err, x.e.permissions)
	}
	if l, _ := x.s.List(ctx); len(l) != 0 {
		t.Error(l)
	}
}

func TestDamagedRowNotStopsScheduler(t *testing.T) {
	x := newer(t)
	id := x.create(wings4)
	if err := x.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES ('programada rota', '{\"id\":'), ('programada vacia', '{}')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	x.passes(2 * time.Minute)
	x.waitTime(id, "hecha programada.hecha")
}

func TestRevokedPermissionSays(t *testing.T) {
	x := newer(t)
	d := x.create(everyDay)
	if _, m := x.s.NoPermission(d); m != nil {
		t.Fatal("todavía no se pregunta")
	}
	x.passes(5 * time.Second)
	if _, m := x.s.NoPermission(d); m != nil {
		t.Fatal(m)
	}
	av := x.av
	p := x.e.permissions[d]
	p.Revoked = true
	x.e.permissions[d] = p
	x.s.match(ctx)
	if _, m := x.s.NoPermission(d); m == nil || m.Key != "scheduledChange.skipped.pin_change" || x.av != av+1 {
		t.Error(m, x.av)
	}
	delete(x.e.permissions, d)
	x.s.match(ctx)
	if _, m := x.s.NoPermission(d); m == nil || m.Key != "scheduledChange.skipped.permission" {
		t.Error(m)
	}
	if r := x.trace(); !strings.Contains(r, "semanal domingo lunes") || !strings.Contains(r, "Etc/GMT+6") {
		t.Error("bitácora sin días o zona", r)
	}
}

func TestCancel(t *testing.T) {
	x := newer(t)
	id := x.create(wings4)
	x.e.down = signing.ErrNoService
	if x.s.Cancel(ctx, id, "other", "192.0.2.8") == nil || !x.one(id).Active {
		t.Fatal("sin ejecutor no se canceló nada")
	}
	x.e.down = nil
	if err := x.s.Cancel(ctx, id, "other", "192.0.2.8"); err != nil {
		t.Fatal(err)
	}
	if f := fault.From(x.s.Cancel(ctx, id, "other", "")); f == nil || f.HTTP != 409 {
		t.Error("dos veces")
	}
	x.passes(3 * time.Minute)
	if p := x.one(id); p.Cancelled.Who != "other" || len(p.Runs) != 0 || len(x.e.ran) != 0 || len(x.e.permissions) != 0 || !strings.Contains(x.trace(), "otro|programada: cancelar") {
		t.Error(p)
	}
	if f := fault.From(x.s.Cancel(ctx, "nada", "other", "")); f == nil || f.HTTP != 404 {
		t.Error("no existe")
	}
}

func TestOrphanPermission(t *testing.T) {
	x := newer(t)
	id := x.create(everyDay)
	x.e.permissions["huerfano"] = orders.Permission{ID: "huerfano"}
	x.passes(5 * time.Second)
	if len(x.e.permissions) != 1 || x.e.permissions[id].ID == "" {
		t.Error(x.e.permissions)
	}
}

func TestDifferentPermissionRemoves(t *testing.T) {
	x := newer(t)
	id := x.create(everyDay)
	p := x.e.permissions[id]
	p.Action = "off" // quedó de otra: el ejecutor correría lo que dice su permiso, no lo de aquí
	x.e.permissions[id] = p
	x.s.match(ctx)
	if _, remains := x.e.permissions[id]; remains {
		t.Fatal("el permiso distinto se quita")
	}
	if _, m := x.s.NoPermission(id); m == nil || m.Key != "scheduledChange.skipped.permission" {
		t.Error(m)
	}
}

// Una por confirmar no corre ni cuadra un permiso; se puede cancelar (sin permiso que quitar) y ya no se confirma.
func TestByConfirmNotRunsAndCancels(t *testing.T) {
	x := newer(t)
	warning := "Se cae el AP"
	p := Scheduled{ID: "0197a000-0000-7000-8000-0000000000f7", Action: "bounce", Port: "Gi0/9", When: everyDay,
		Timezone: timezone.String(), Who: "jefe", Account: "id-jefe", Since: "192.0.2.9", Created: x.now(), Seen: x.now(), ToConfirm: true, Warning: &warning, Runs: []Run{}}
	if err := x.b.Tx(ctx, func(tx db.Querier) error { return x.s.SetIn(ctx, tx, p) }); err != nil {
		t.Fatal(err)
	}
	x.passes(2 * time.Minute) // le tocaba a las 4:00
	if len(x.e.ran) != 0 || len(x.one(p.ID).Runs) != 0 {
		t.Fatal("corrió sin confirmar", x.e.ran)
	}
	if err := x.s.Cancel(ctx, p.ID, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if c := x.one(p.ID); c.ToConfirm || c.Active || c.Cancelled == nil {
		t.Fatalf("%+v", c)
	}
	if _, err := x.s.Confirm(ctx, p.ID, "482913", true, "jefe", "id-jefe", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "not_pending_confirmation" {
		t.Fatal(err)
	}
	if len(x.e.permissions) != 0 {
		t.Fatal(x.e.permissions)
	}
}

// Menor: si cambia la zona de la configuración, cada programada sigue en la suya (la que tiene su permiso): no corre a otra hora
// ni se dan todas por perdidas.
func TestChangeOfTimezoneNotMovesScheduled(t *testing.T) {
	x := newer(t)
	id := x.create(wings4) // las 4:00 en la Ciudad de México = 10:00 UTC
	x.s.timezone = time.UTC
	x.passes(4 * time.Minute)
	x.waitTime(id, "hecha programada.hecha")
	if len(x.e.ran) != 1 || !x.e.ran[0].Equal(inPoint) {
		t.Fatal(x.e.ran)
	}
}

// Menor: un error de la base al revisar quién la programó no se anota como «ya no puede cambiar nada».
func TestErrorOfBaseNotIsThatAlreadyNotCan(t *testing.T) {
	x := newer(t)
	id := x.create(wings4)
	x.s.IsAdmin = func(context.Context, string) (bool, error) { return false, errors.New("base ocupada") }
	x.passes(4 * time.Minute)
	if u := x.last(id); u != "no_se_hizo programada.no.estado" {
		t.Fatal(u)
	}
}

// Confirmar una que no está por confirmar se niega sin llegar al ejecutor: la activa conserva su permiso.
func TestConfirmActiveANotTouchesToExecutor(t *testing.T) {
	x := newer(t)
	id := x.create(everyDay)
	if _, err := x.s.Confirm(ctx, id, "482913", true, "jefe", "id-jefe", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "not_pending_confirmation" {
		t.Fatal(err)
	}
	x.e.mu.Lock()
	_, there := x.e.permissions[id]
	x.e.mu.Unlock()
	if !there {
		t.Fatal("le quitó el permiso a la activa")
	}
}
