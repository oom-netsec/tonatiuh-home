package actions

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

// Qué parte de un plan corre.
const (
	Apply  = "aplicar"
	On     = "prender"
	Undo   = "deshacer"
	Revert = "regresar" // insistir con lo que no se pudo regresar
)

// RenglonPlan es un paso y cómo quedó.
type PlanLine struct {
	templates.Step
	Result string     `json:"resultado"`
	Read   *string    `json:"leido"`
	When   *time.Time `json:"cuando"`
	Did    bool       `json:"hizo"` // lo escribió Tonatiuh y sigue, o no se sabe: es lo que se regresa
}

// Plan de un puerto. Se guarda el último de cada uno (ajustes).
type Plan struct {
	ID        string           `json:"id"`
	Port      string           `json:"puerto"`
	Template  string           `json:"plantilla"`
	Who       string           `json:"quien"`
	Phase     string           `json:"fase"`
	Step      string           `json:"paso,omitempty"`
	Line      string           `json:"renglon,omitempty"`
	Lines     []PlanLine       `json:"renglones"`
	Copy      []string         `json:"copiar"`
	Reverse   []string         `json:"inverso"`
	Neighbor  *orders.Neighbor `json:"vecino"`
	NeighborS int              `json:"vecinoS"`
	Detail    string           `json:"detalle"`
	Texts     texts.Texts      `json:"textos,omitempty"`
	Start     time.Time        `json:"inicio"`
	End       *time.Time       `json:"fin"`
	LastsS    int              `json:"duraS,omitempty"`
	Closed    *time.Time       `json:"cerrado,omitempty"` // se dio por bueno
	Checked   *time.Time       `json:"comprobado"`
	Runs      *Run             `json:"corre,omitempty"`
}

// Corrida en el ejecutor: su id, qué parte es y quién la pidió.
type Run struct {
	ID    string `json:"id"`
	Part  string `json:"parte"`
	Who   string `json:"quien"`
	Since string `json:"desde"`
}

func (p Plan) clone() Plan {
	p.Lines = slices.Clone(p.Lines)
	return p
}

const checkedLasts = 10 * time.Minute // lo leído hace más no dice cómo está ahora

// FaltaPegar: ¿algo de lo que se pega no se ha visto en el switch, después de aplicar y hace poco?
func (p Plan) PasteMissing(now time.Time) bool {
	if !slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Manual }) {
		return false
	}
	return p.Checked == nil || now.Sub(*p.Checked) > checkedLasts || slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Manual && r.Result != orders.Remained })
}

const planDetail = "plan " // en acciones, con su plantilla y su corrida

// Abierto: hay algo que regresar o que mirar, y nadie lo ha dado por bueno.
func (p Plan) Open() bool {
	switch p.Phase {
	case orders.InProgress, orders.Failed, orders.Review:
		return p.Closed == nil
	case orders.Done:
		return p.Closed == nil && slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Did })
	}
	return false
}

const planKey = "plan " // en ajustes, con el puerto: sin tabla nueva, volver a la versión anterior no exige reponer datos

func (a *Actions) savePlan(ctx context.Context, c db.Querier, p Plan) error {
	p.Step, p.Line = "", ""
	j, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", planKey+p.Port, string(j))
	return err
}

func (a *Actions) plans(ctx context.Context, where string, args ...any) (l []Plan, err error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT valor FROM ajustes WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var t string
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		var p Plan
		if err := json.Unmarshal([]byte(t), &p); err != nil { // uno dañado no detiene a los demás ni el arranque (B15)
			a.log.Error("plan que no se entiende", "error", err)
			continue
		}
		a.liveMu.Lock()
		if v := a.plan; v != nil && v.ID == p.ID {
			p.Step, p.Line = v.Step, v.Line
		}
		a.liveMu.Unlock()
		l = append(l, p)
	}
	return l, f.Err()
}

// PlanDe un puerto: el último; nulo si ninguno.
func (a *Actions) PlanOf(ctx context.Context, port string) (*Plan, error) {
	l, err := a.plans(ctx, "clave = ?", planKey+port)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// Plan por su id.
func (a *Actions) Plan(ctx context.Context, id string) (Plan, error) {
	l, err := a.plans(ctx, "substr(clave, 1, ?) = ?", len(planKey), planKey)
	if err != nil {
		return Plan{}, err
	}
	for _, p := range l {
		if p.ID == id {
			return p, nil
		}
	}
	return Plan{}, fault.NotFound("Ese plan no existe").T("error.plan.no_existe")
}

// PlanActual es el que corre ahora; nulo si ninguno.
func (a *Actions) CurrentPlan() *Plan {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if a.plan == nil {
		return nil
	}
	p := a.plan.clone()
	return &p
}

// Pedido de una parte de un plan: lo que se decidió con lo de ese momento.
type Request struct {
	Plan      Plan
	Changes   []orders.PlanChange
	Neighbor  *orders.Neighbor
	NeighborS int
}

// CorrerPlan guarda el plan y manda una de sus partes. decidir se llama con el candado puesto: nada de lo que mira cambia hasta mandarlo.
// Si no hay nada que escribir (todo es para pegar) solo pide el PIN.
func (a *Actions) RunPlan(ctx context.Context, part, pin, who, since string, confirmed bool, decide func() (Request, error)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	if a.CurrentPlan() != nil { // ni uno que no escribe nada lo pisa
		return Plan{}, fault.Conflict("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	x, err := decide()
	p, changes := x.Plan, x.Changes
	if err != nil {
		return p, err
	}
	what := "plan: " + part
	before, err := a.PlanOf(ctx, p.Port)
	if err != nil {
		return p, err
	}
	if part == Apply && before != nil && before.Open() {
		return p, fault.Conflict("sin_cerrar", "%s tiene un plan sin cerrar: deshazlo, regrésalo o dalo por bueno", p.Port).T("error.plan.sin_cerrar", "puerto", p.Port).With(map[string]any{"plan": before.ID})
	}
	if len(changes) == 0 {
		if err := a.PIN(ctx, pin, who, since, what, p.Port); err != nil {
			return p, err
		}
		t := a.now().UTC()
		p.End = &t
		p = a.ready(p)
		return p, a.b.Tx(ctx, func(tx db.Querier) error {
			if err := a.savePlan(ctx, tx, p); err != nil {
				return err
			}
			return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": todo es para pegar"})
		})
	}
	p.Start = a.now().UTC() // de esta corrida: quien entra a media ve cuánto lleva
	p.Phase, p.End, p.Detail, p.Texts, p.Runs = orders.InProgress, nil, "", nil, &Run{ids.New(), part, who, since}
	save := func(x Plan) error {
		return a.b.Tx(ctx, func(tx db.Querier) error { return a.savePlan(ctx, tx, x) })
	}
	if err := save(p); err != nil { // antes de mandarlo: si el núcleo muere a la mitad, Recuperar sabe que existió
		return p, err
	}
	a.rounds.Add(1) // desde aquí, lo que se lea del switch puede ser a medias
	a.sending.Store(true)
	defer a.sending.Store(false)
	asks, end := context.WithTimeout(ctx, requestLimit)
	defer end()
	var e orders.PlanState
	err = a.e.Request(asks, "POST", "/planes", orders.Plan{ID: p.Runs.ID, Port: p.Port, Changes: changes, Neighbor: x.Neighbor, NeighborS: x.NeighborS, Part: part, PIN: pin, Origin: since, Confirmed: confirmed}, &e)
	if errors.Is(err, signing.ErrNoResponse) {
		a.setPlan(p)
		a.followPlan(p)
		return p, fault.NotAvailable("ejecutor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.ejecutor.no_se_sabe").With(map[string]any{"plan": p.ID})
	}
	if err != nil {
		err = noExecutor(err)
		var e2 error
		if before != nil {
			e2 = save(*before)
		} else {
			e2 = a.exec(ctx, "DELETE FROM ajustes WHERE clave = ?", planKey+p.Port)
		}
		return p, errors.Join(err, e2, a.recordPIN(ctx, err, who, since, what, p.Port))
	}
	if err := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": aceptada"}); err != nil {
		a.log.Error("plan aceptado sin anotar", "id", p.ID, "error", err)
	}
	p.Step, p.Line, p.LastsS = e.Step, e.Line, e.LastsS
	a.setPlan(p)
	a.followPlan(p)
	return p, nil
}

// ponerPlan anota el que corre y avisa si cambió de paso.
func (a *Actions) setPlan(p Plan) {
	p = p.clone()
	a.liveMu.Lock()
	equal := a.plan != nil && a.plan.ID == p.ID && a.plan.Step == p.Step && a.plan.Line == p.Line
	a.plan = &p
	a.liveMu.Unlock()
	if !equal && a.NotifyPlan != nil {
		a.NotifyPlan(p)
	}
}

func (a *Actions) followPlan(p Plan) {
	p = p.clone()
	a.active.Go(func() {
		ctx, start := a.ctx, time.Now()
		for {
			waitTime := probe
			if time.Since(start) > 10*time.Minute {
				waitTime = 10 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitTime):
			}
			var e orders.PlanState
			if err := a.e.Request(ctx, "GET", "/planes/"+p.Runs.ID, nil, &e); err != nil {
				if f := fault.De(err); f == nil || f.HTTP != 404 || time.Since(start) < a.notKnows {
					continue
				}
				e = orders.PlanState{Phase: orders.Review, Detail: "el ejecutor no sabe cómo terminó: revisa el puerto", Texts: texts.Texts{"detalle": texts.T("accion.fallo.no_sabe")}}
			}
			if e.Phase == orders.InProgress {
				x := withDone(p.clone(), e)
				x.Step, x.Line, x.LastsS = e.Step, e.Line, cmp.Or(e.LastsS, x.LastsS)
				a.setPlan(x)
				continue
			}
			if err := a.closePlan(context.WithoutCancel(ctx), p.clone(), e); err != nil {
				a.log.Error("cerrar plan", "id", p.ID, "error", err)
				continue
			}
			return
		}
	})
}

// conHechos pone en los renglones lo que el ejecutor dice de cada uno.
func withDone(p Plan, e orders.PlanState) Plan {
	if len(e.Done) == 0 && e.Phase == orders.Review { // ni el ejecutor sabe qué pasó
		for i := range p.Lines {
			if r := &p.Lines[i]; r.Action != "" && (r.Did || p.Runs.Part == Apply && r.State != templates.AlreadyIs && r.ID != On || p.Runs.Part == On && r.ID == On) {
				r.Result, r.Did = orders.UnknownKnows, true
			}
		}
	}
	for _, h := range e.Done {
		for i := range p.Lines {
			r := &p.Lines[i]
			if r.ID != h.Line {
				continue
			}
			t := h.When.UTC()
			switch {
			case h.State == orders.UnknownKnows || h.State == orders.Different:
				r.Result, r.Read, r.When, r.Did = h.State, h.Read, &t, true
			case p.Runs.Part == Undo && h.State == orders.Remained:
				r.Result, r.Read, r.When, r.Did = orders.Returned, nil, &t, false
			case p.Runs.Part == Undo: // no se regresó, o se volvió a dejar: como estaba
			case p.Runs.Part == Revert && h.State != orders.Remained:
				r.Result, r.Read, r.When, r.Did = orders.Returned, nil, &t, false
			case h.State == orders.Remained:
				r.Result, r.When, r.Did = orders.Remained, &t, h.Before != h.Want
			case h.State == orders.Tried:
				r.Result, r.When = orders.Pending, nil
			default:
				r.Result, r.When, r.Did = h.State, &t, false
			}
			if h.State == orders.Pending {
				r.When = nil
			}
		}
	}
	return p
}

// listo: terminó bien lo de Tonatiuh; dice qué falta.
func (a *Actions) ready(p Plan) Plan {
	p.Phase = orders.Done
	switch {
	case slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.ID == On && r.Result == orders.Pending }):
		p.Detail, p.Texts = "listo; falta comprobar lo pegado y prender", texts.Texts{"detalle": texts.T("planestado.falta_prender")}
	case p.PasteMissing(a.now()):
		p.Detail, p.Texts = "listo; falta comprobar lo pegado", texts.Texts{"detalle": texts.T("planestado.falta_pegar")}
	default:
		p.Detail, p.Texts = "quedó como el simulacro", texts.Texts{"detalle": texts.T("planestado.hecha")}
	}
	return p
}

func (a *Actions) closePlan(ctx context.Context, p Plan, e orders.PlanState) error {
	c := *p.Runs
	what := "plan: " + c.Part
	t := a.now().UTC()
	if e.End == nil {
		e.End = &t
	}
	p = withDone(p, e)
	p.End = e.End
	switch {
	case e.Phase == orders.Done && c.Part == Undo:
		p.Phase, p.Detail, p.Texts = orders.Undone, "se regresó todo", texts.Texts{"detalle": texts.T("planestado.regresada")}
	case e.Phase == orders.Done:
		p = a.ready(p)
	case e.Phase == orders.Undone && c.Part == Revert:
		p.Phase, p.Detail, p.Texts = orders.Undone, "se regresó todo", texts.Texts{"detalle": texts.T("planestado.regresada")}
		if slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Did }) {
			p.Phase = orders.Failed
		}
	case e.Phase == orders.Undone && c.Part == Apply:
		p.Phase, p.Detail, p.Texts = orders.Undone, e.Detail, e.Texts
	case e.Phase == orders.Undone: // prender o deshacer no quedó y el puerto volvió a como el plan lo había dejado
		p.Phase, p.Detail, p.Texts = orders.Done, e.Detail, e.Texts
		if c.Part == On {
			for i := range p.Lines {
				if r := &p.Lines[i]; r.ID == On { // se puede volver a intentar
					r.Did = false
				}
			}
		}
	case e.Phase == orders.Review:
		p.Phase, p.Detail, p.Texts = orders.Review, e.Detail, e.Texts
	default:
		p.Phase, p.Detail, p.Texts = orders.Failed, e.Detail, e.Texts
	}
	p.Step, p.Line, p.Runs = "", "", nil
	err := a.b.Tx(ctx, func(tx db.Querier) error {
		var live int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM ajustes WHERE clave = ? AND valor LIKE ?", planKey+p.Port, "%"+c.ID+"%").Scan(&live)
		if errors.Is(err, sql.ErrNoRows) { // ya se cerró
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.savePlan(ctx, tx, p); err != nil {
			return err
		}
		for _, w := range e.Writes { // cada una es una acción: cuentan para «sin guardar», los incidentes y la línea de tiempo
			phase := orders.Done
			if !w.OK {
				phase = orders.Failed
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				ids.New(), w.Action, p.Port, phase, w.Before, w.After, planDetail+p.Template+" "+c.ID, w.Start.Unix(), w.When.Unix(), c.Who, c.Since); err != nil {
				return err
			}
			if err := a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: "accion: " + w.Action, Object: &p.Port, Before: &w.Before, After: &w.After, OK: w.OK, Detail: "plan: " + c.Part}); err != nil {
				return err
			}
		}
		for _, r := range p.Lines { // lo que se mandó y no se sabe si quedó: pudo cambiar, y queda dicho
			if r.Action == "" || r.Result != orders.UnknownKnows {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,NULL,?,?,?,?,?)",
				ids.New(), r.Action, p.Port, orders.Failed, r.Yes, planDetail+p.Template+" "+c.ID, p.Start.Unix(), p.End.Unix(), c.Who, c.Since); err != nil {
				return err
			}
			if err := a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: "accion: " + r.Action, Object: &p.Port, Before: auditlog.Text(r.Yes), Detail: "plan: " + c.Part + ": se mandó y no se sabe si quedó"}); err != nil {
				return err
			}
		}
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: what, Object: &p.Port, OK: e.Phase == orders.Done || c.Part == Revert && p.Phase == orders.Undone, Detail: p.Template + ": " + auditlog.WithRaw(cmp.Or(e.Detail, e.Phase), e.Raw)}) // the raw part, admin only (audit 0.3 N2)
	})
	if err != nil {
		return err
	}
	a.liveMu.Lock()
	if a.plan != nil && a.plan.ID == p.ID { // lo que se lee y lo que se puede hacer cambian juntos
		a.plan = nil
	}
	a.liveMu.Unlock()
	a.reread()
	if a.NotifyPlan != nil {
		a.NotifyPlan(p.clone())
	}
	return nil
}

// Cambiando: algo le está cambiando la configuración al switch por un plan, y cuántos van. Si el número cambió, lo leído entre medio no vale.
func (a *Actions) Changing() (bool, int64) {
	return a.sending.Load() || a.CurrentPlan() != nil, a.rounds.Load()
}

// Cerrar un plan como está, con el PIN. puede lo mira con el candado puesto.
func (a *Actions) Close(ctx context.Context, id, pin, who, since string, can func(Plan) error) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	p, err := a.Plan(ctx, id)
	if err == nil {
		err = can(p)
	}
	const what = "plan: dar por bueno"
	if err == nil {
		err = a.PIN(ctx, pin, who, since, what, p.Port)
	}
	if err != nil {
		return p, err
	}
	t := a.now().UTC()
	p.Closed = &t
	err = a.b.Tx(ctx, func(tx db.Querier) error {
		if err := a.savePlan(ctx, tx, p); err != nil {
			return err
		}
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": estaba en «" + p.Phase + "»"})
	})
	if err == nil && a.NotifyPlan != nil {
		a.NotifyPlan(p.clone())
	}
	return p, err
}

// Comprobado guarda lo que se leyó de un plan que no corre.
func (a *Actions) Checked(ctx context.Context, id string, changes func(*Plan)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	p, err := a.Plan(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Phase == orders.InProgress {
		return p, fault.Conflict("corre", "El plan todavía corre").T("planpuerto.motivo.corre")
	}
	changes(&p)
	if p.Phase == orders.Done {
		p = a.ready(p)
	}
	err = a.b.Tx(ctx, func(tx db.Querier) error { return a.savePlan(ctx, tx, p) })
	if err == nil && a.NotifyPlan != nil {
		a.NotifyPlan(p.clone())
	}
	return p, err
}

// recuperarPlanes sigue los que quedaron en curso cuando el núcleo se apagó.
func (a *Actions) recoverPlans(ctx context.Context) error {
	l, err := a.plans(ctx, "substr(clave, 1, ?) = ?", len(planKey), planKey)
	if err != nil {
		return err
	}
	for _, p := range l {
		if p.Phase == orders.InProgress && p.Runs != nil {
			a.setPlan(p)
			a.followPlan(p)
		}
	}
	return nil
}
