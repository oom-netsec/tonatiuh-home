package actions

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"tonatiuh/backend/internal/db"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

func aPlan() Plan {
	v := "PC"
	return Plan{ID: ids.New(), Port: "Gi0/9", Template: "pc", Who: "jefe", Start: time.Now().UTC(), Copy: []string{}, Reverse: []string{},
		Lines: []PlanLine{{Step: templates.Step{ID: "description", Action: "description", Value: &v, Command: "description PC"}, Result: orders.Pending}}}
}

var aChange = func() []orders.PlanChange {
	v := "PC"
	return []orders.PlanChange{{Line: "description", Action: "description", Value: &v}}
}()

func (x *bench) run(p Plan) (Plan, error) {
	return x.a.RunPlan(ctx, Apply, "482913", "jefe", "192.0.2.9", false, func() (Request, error) { return Request{Plan: p, Changes: aChange}, nil })
}

// El núcleo se reinicia con un plan corriendo: lo sigue y lo cierra una sola vez.
func TestRecoveredPlan(t *testing.T) {
	x := newer(t)
	p := aPlan()
	p.Phase, p.Runs = orders.InProgress, &Run{ids.New(), Apply, "jefe", "192.0.2.9"}
	j, _ := json.Marshal(p)
	if err := x.a.exec(ctx, "INSERT INTO settings VALUES (?,?)", planKey+p.Port, string(j)); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	end := orders.PlanState{Phase: orders.Done, Detail: "quedó como el simulacro", Texts: texts.Texts{"detail": texts.T("planState.done")}, End: &now,
		Done: []orders.PlanDone{{Line: "description", Action: "description", Want: "PC", State: orders.Remained, When: now}}, Writes: []orders.PlanWrite{{Action: "description", After: "PC", OK: true, When: now}}}
	x.f.plan = &end
	if err := x.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if v := x.a.CurrentPlan(); v == nil || v.ID != p.ID {
		t.Fatal(v)
	}
	x.a.Wait()
	r, err := x.a.Plan(ctx, p.ID)
	if err != nil || r.Phase != orders.Done || !r.Lines[0].Did || r.Runs != nil || x.a.CurrentPlan() != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if err := x.a.closePlan(ctx, p, end); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := x.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM actions WHERE action = 'description' AND phase = 'done'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Rechazado, el anterior sigue ahí. Sin respuesta, se sigue preguntando.
func TestRejectedPlanNotPreviousDeletes(t *testing.T) {
	x := newer(t)
	before := aPlan()
	before.Phase = orders.Done
	j, _ := json.Marshal(before)
	if err := x.a.exec(ctx, "INSERT INTO settings VALUES (?,?)", planKey+before.Port, string(j)); err != nil {
		t.Fatal(err)
	}
	x.f.err = fault.Conflict("change", "x").T("error.plan.change")
	if _, err := x.run(aPlan()); fault.From(err) == nil || fault.From(err).HTTP != 409 {
		t.Fatal(err)
	}
	if p, err := x.a.PlanOf(ctx, "Gi0/9"); err != nil || p.ID != before.ID {
		t.Fatal(p, err)
	}
	x.f.err = signing.ErrNoResponse
	n := aPlan()
	if _, err := x.run(n); fault.From(err) == nil || fault.From(err).HTTP != 503 {
		t.Fatal(err)
	}
	x.a.Wait() // el ejecutor no lo conoce
	if p, err := x.a.Plan(ctx, n.ID); err != nil || p.Phase != orders.Review {
		t.Fatalf("%+v %v", p, err)
	}
	x.trace(t)
}

// Dos administradores a la vez: mientras uno decide y manda, el otro espera y ve lo que quedó.
func TestPlansOfOneInOne(t *testing.T) {
	x := newer(t)
	now := time.Now().UTC()
	x.f.plan = &orders.PlanState{Phase: orders.InProgress, Start: now}
	var inside, together atomic.Int32
	var busy atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := x.a.RunPlan(ctx, Apply, "482913", "jefe", "192.0.2.9", false, func() (Request, error) {
				if inside.Add(1) > 1 {
					together.Add(1)
				}
				defer inside.Add(-1)
				time.Sleep(20 * time.Millisecond)
				return Request{Plan: aPlan(), Changes: aChange}, nil
			})
			if f := fault.From(err); f != nil && f.Code == "busy" {
				busy.Add(1)
			}
		})
	}
	wg.Wait()
	if together.Load() != 0 || busy.Load() != 7 {
		t.Error(together.Load(), busy.Load())
	}
	x.f.mu.Lock()
	x.f.plan = &orders.PlanState{Phase: orders.Done, End: &now, Detail: "quedó como el simulacro", Texts: texts.Texts{"detail": texts.T("planState.done")}}
	x.f.mu.Unlock()
	x.a.Wait()
}

// El ejecutor no conoce el plan: lo que se le mandó no se sabe si quedó, y se puede regresar; lo demás, no.
func TestPlanThatExecutorNotKnows(t *testing.T) {
	x := newer(t)
	p := aPlan()
	ya := "ya"
	p.Lines = append(p.Lines, PlanLine{Step: templates.Step{ID: "vlan", Action: "vlan", Value: &ya, State: templates.AlreadyIs}, Result: orders.Remained},
		PlanLine{Step: templates.Step{ID: "mode", Manual: true, State: templates.Changes}, Result: orders.Pending}, PlanLine{Step: templates.Step{ID: On, Action: "on", State: templates.Changes}, Result: orders.Pending})
	if _, err := x.run(p); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	r, err := x.a.Plan(ctx, p.ID)
	if err != nil || r.Phase != orders.Review || !r.Open() {
		t.Fatalf("%+v %v", r, err)
	}
	for i, did := range []bool{true, false, false, false} {
		if r.Lines[i].Did != did || (r.Lines[i].Result == orders.UnknownKnows) != did {
			t.Errorf("%+v", r.Lines[i])
		}
	}
	if !strings.Contains(x.trace(t), "accion: descripcion|plan: aplicar: se mandó y no se sabe si quedó") {
		t.Error(x.trace(t))
	}
	if si, err := x.a.NoSave(ctx); err != nil || !si {
		t.Error("sin guardar", si, err)
	}
}

// B15: una fila «plan …» ilegible (disco dañado, edición a mano, versión anterior) se registra y se salta; el núcleo arranca.
func TestUnreadablePlanNotStopsStart(t *testing.T) {
	x := newer(t)
	if err := x.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES ('plan Gi0/9', '{dañado')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}
