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

// Which part of a plan runs.
const (
	Apply  = "apply"
	On     = "on"
	Undo   = "undo"
	Revert = "revert" // retry what could not be undone
)

// PlanLine is a step and how it ended.
type PlanLine struct {
	templates.Step
	Result string     `json:"result"`
	Read   *string    `json:"read"`
	When   *time.Time `json:"when"`
	Did    bool       `json:"did"` // Tonatiuh wrote it and it is still there, or it is unknown: this is what gets undone
}

// Plan of a port. The latest of each is kept (settings).
type Plan struct {
	ID        string           `json:"id"`
	Port      string           `json:"port"`
	Template  string           `json:"template"`
	Who       string           `json:"who"`
	Phase     string           `json:"phase"`
	Step      string           `json:"step,omitempty"`
	Line      string           `json:"line,omitempty"`
	Lines     []PlanLine       `json:"lines"`
	Copy      []string         `json:"copy"`
	Reverse   []string         `json:"reverse"`
	Neighbor  *orders.Neighbor `json:"neighbor"`
	NeighborS int              `json:"neighborS"`
	Detail    string           `json:"detail"`
	Texts     texts.Texts      `json:"texts,omitempty"`
	Start     time.Time        `json:"start"`
	End       *time.Time       `json:"end"`
	LastsS    int              `json:"durationS,omitempty"`
	Closed    *time.Time       `json:"closed,omitempty"` // it was accepted
	Checked   *time.Time       `json:"checked"`
	Runs      *Run             `json:"runs,omitempty"`
}

// Run on the executor: its id, which part it is and who asked for it.
type Run struct {
	ID    string `json:"id"`
	Part  string `json:"part"`
	Who   string `json:"who"`
	Since string `json:"since"`
}

func (p Plan) clone() Plan {
	p.Lines = slices.Clone(p.Lines)
	return p
}

const checkedLasts = 10 * time.Minute // what was read longer ago says nothing about now

// PasteMissing: has something that is pasted not been seen on the switch, after applying and recently?
func (p Plan) PasteMissing(now time.Time) bool {
	if !slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Manual }) {
		return false
	}
	return p.Checked == nil || now.Sub(*p.Checked) > checkedLasts || slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Manual && r.Result != orders.Remained })
}

const planDetail = "plan " // in actions, with its template and its run

// Open: there is something to undo or to look at, and nobody has accepted it.
func (p Plan) Open() bool {
	switch p.Phase {
	case orders.InProgress, orders.Failed, orders.Review:
		return p.Closed == nil
	case orders.Done:
		return p.Closed == nil && slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Did })
	}
	return false
}

const planKey = "plan " // in settings, with the port: no new table, so going back to the previous version needs no data restore

func (a *Actions) savePlan(ctx context.Context, c db.Querier, p Plan) error {
	p.Step, p.Line = "", ""
	j, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", planKey+p.Port, string(j))
	return err
}

func (a *Actions) plans(ctx context.Context, where string, args ...any) (l []Plan, err error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT value FROM settings WHERE "+where, args...)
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
		if err := json.Unmarshal([]byte(t), &p); err != nil { // a damaged one stops neither the rest nor the start (B15)
			a.log.Error("unreadable plan", "error", err)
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

// PlanOf a port: the latest; nil if none.
func (a *Actions) PlanOf(ctx context.Context, port string) (*Plan, error) {
	l, err := a.plans(ctx, "key = ?", planKey+port)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// Plan by its id.
func (a *Actions) Plan(ctx context.Context, id string) (Plan, error) {
	l, err := a.plans(ctx, "substr(key, 1, ?) = ?", len(planKey), planKey)
	if err != nil {
		return Plan{}, err
	}
	for _, p := range l {
		if p.ID == id {
			return p, nil
		}
	}
	return Plan{}, fault.NotFound("That plan does not exist").T("error.plan.not_found")
}

// CurrentPlan is the one running now; nil if none.
func (a *Actions) CurrentPlan() *Plan {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if a.plan == nil {
		return nil
	}
	p := a.plan.clone()
	return &p
}

// Request for a part of a plan: what was decided with what was known at that moment.
type Request struct {
	Plan      Plan
	Changes   []orders.PlanChange
	Neighbor  *orders.Neighbor
	NeighborS int
}

// RunPlan saves the plan and sends one of its parts. decide is called under the lock: nothing it looks at changes until it is sent.
// If there is nothing to write (everything is to paste) it only asks for the PIN.
func (a *Actions) RunPlan(ctx context.Context, part, pin, who, since string, confirmed bool, decide func() (Request, error)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	if a.CurrentPlan() != nil { // not even one that writes nothing overrides it
		return Plan{}, fault.Conflict("busy", "Another action is in progress: try again shortly").T("error.action.busy")
	}
	x, err := decide()
	p, changes := x.Plan, x.Changes
	if err != nil {
		return p, err
	}
	what := "plan: " + auditPart(part)
	before, err := a.PlanOf(ctx, p.Port)
	if err != nil {
		return p, err
	}
	if part == Apply && before != nil && before.Open() {
		return p, fault.Conflict("not_closed", "%s has an open plan: undo it, revert it or accept it", p.Port).T("error.plan.not_closed", "port", p.Port).Con(map[string]any{"plan": before.ID})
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
			return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": everything is to paste"})
		})
	}
	p.Start = a.now().UTC() // of this run: whoever joins midway sees how long it has taken
	p.Phase, p.End, p.Detail, p.Texts, p.Runs = orders.InProgress, nil, "", nil, &Run{ids.New(), part, who, since}
	save := func(x Plan) error {
		return a.b.Tx(ctx, func(tx db.Querier) error { return a.savePlan(ctx, tx, x) })
	}
	if err := save(p); err != nil { // before sending it: if the core dies halfway, Recover knows it existed
		return p, err
	}
	a.rounds.Add(1) // from here on, what is read from the switch may be half-done
	a.sending.Store(true)
	defer a.sending.Store(false)
	asks, end := context.WithTimeout(ctx, requestLimit)
	defer end()
	var e orders.PlanState
	err = a.e.Request(asks, "POST", "/plans", orders.Plan{ID: p.Runs.ID, Port: p.Port, Changes: changes, Neighbor: x.Neighbor, NeighborS: x.NeighborS, Part: part, PIN: pin, Origin: since, Confirmed: confirmed}, &e)
	if errors.Is(err, signing.ErrNoResponse) {
		a.setPlan(p)
		a.followPlan(p)
		return p, fault.NotAvailable("executor", "There's no telling whether the executor received it: check its progress before retrying").T("error.executor.unknown").Con(map[string]any{"plan": p.ID})
	}
	if err != nil {
		err = noExecutor(err)
		var e2 error
		if before != nil {
			e2 = save(*before)
		} else {
			e2 = a.exec(ctx, "DELETE FROM settings WHERE key = ?", planKey+p.Port)
		}
		return p, errors.Join(err, e2, a.recordPIN(ctx, err, who, since, what, p.Port))
	}
	if err := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": aceptada"}); err != nil {
		a.log.Error("accepted plan not recorded", "id", p.ID, "error", err)
	}
	p.Step, p.Line, p.LastsS = e.Step, e.Line, e.LastsS
	a.setPlan(p)
	a.followPlan(p)
	return p, nil
}

// setPlan records the running one and notifies if it changed step.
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
			if err := a.e.Request(ctx, "GET", "/plans/"+p.Runs.ID, nil, &e); err != nil {
				if f := fault.From(err); f == nil || f.HTTP != 404 || time.Since(start) < a.notKnows {
					continue
				}
				e = orders.PlanState{Phase: orders.Review, Detail: notKnowsDetail, Texts: texts.Texts{"detail": texts.T("action.failed.outcome_unknown")}}
			}
			if e.Phase == orders.InProgress {
				x := withDone(p.clone(), e)
				x.Step, x.Line, x.LastsS = e.Step, e.Line, cmp.Or(e.LastsS, x.LastsS)
				a.setPlan(x)
				continue
			}
			if err := a.closePlan(context.WithoutCancel(ctx), p.clone(), e); err != nil {
				a.log.Error("closing plan", "id", p.ID, "error", err)
				continue
			}
			return
		}
	})
}

// withDone puts on the lines what the executor says about each one.
func withDone(p Plan, e orders.PlanState) Plan {
	if len(e.Done) == 0 && e.Phase == orders.Review { // not even the executor knows what happened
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
			case p.Runs.Part == Undo: // it was not undone, or it was set again: as it was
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

// ready: Tonatiuh's part finished well; it says what is left.
func (a *Actions) ready(p Plan) Plan {
	p.Phase = orders.Done
	switch {
	case slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.ID == On && r.Result == orders.Pending }):
		p.Detail, p.Texts = "done; verify what you pasted and turn it on", texts.Texts{"detail": texts.T("plan_state.enable_pending")}
	case p.PasteMissing(a.now()):
		p.Detail, p.Texts = "done; verify what you pasted", texts.Texts{"detail": texts.T("plan_state.apply_pending")}
	default:
		p.Detail, p.Texts = "it matches the dry run", texts.Texts{"detail": texts.T("plan_state.done")}
	}
	return p
}

func (a *Actions) closePlan(ctx context.Context, p Plan, e orders.PlanState) error {
	c := *p.Runs
	what := "plan: " + auditPart(c.Part)
	t := a.now().UTC()
	if e.End == nil {
		e.End = &t
	}
	p = withDone(p, e)
	p.End = e.End
	switch {
	case e.Phase == orders.Done && c.Part == Undo:
		p.Phase, p.Detail, p.Texts = orders.Undone, "everything was undone", texts.Texts{"detail": texts.T("plan_state.reverted")}
	case e.Phase == orders.Done:
		p = a.ready(p)
	case e.Phase == orders.Undone && c.Part == Revert:
		p.Phase, p.Detail, p.Texts = orders.Undone, "everything was undone", texts.Texts{"detail": texts.T("plan_state.reverted")}
		if slices.ContainsFunc(p.Lines, func(r PlanLine) bool { return r.Did }) {
			p.Phase = orders.Failed
		}
	case e.Phase == orders.Undone && c.Part == Apply:
		p.Phase, p.Detail, p.Texts = orders.Undone, e.Detail, e.Texts
	case e.Phase == orders.Undone: // turning on or undoing did not stay and the port went back to how the plan had left it
		p.Phase, p.Detail, p.Texts = orders.Done, e.Detail, e.Texts
		if c.Part == On {
			for i := range p.Lines {
				if r := &p.Lines[i]; r.ID == On { // it can be tried again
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
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM settings WHERE key = ? AND value LIKE ?", planKey+p.Port, "%"+c.ID+"%").Scan(&live)
		if errors.Is(err, sql.ErrNoRows) { // already closed
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.savePlan(ctx, tx, p); err != nil {
			return err
		}
		for _, w := range e.Writes { // each one is an action: they count for «unsaved», the incidents and the timeline
			phase := orders.Done
			if !w.OK {
				phase = orders.Failed
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, before, after, detail, start, end, who, since) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				ids.New(), w.Action, p.Port, phase, w.Before, w.After, planDetail+p.Template+" "+c.ID, w.Start.Unix(), w.When.Unix(), c.Who, c.Since); err != nil {
				return err
			}
			if err := a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: "action: " + w.Action, Object: &p.Port, Before: &w.Before, After: &w.After, OK: w.OK, Detail: "plan: " + c.Part}); err != nil {
				return err
			}
		}
		for _, r := range p.Lines { // what was sent and whether it stayed is unknown: it may have changed, and that is recorded
			if r.Action == "" || r.Result != orders.UnknownKnows {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, before, after, detail, start, end, who, since) VALUES (?,?,?,?,?,NULL,?,?,?,?,?)",
				ids.New(), r.Action, p.Port, orders.Failed, r.Si, planDetail+p.Template+" "+c.ID, p.Start.Unix(), p.End.Unix(), c.Who, c.Since); err != nil {
				return err
			}
			if err := a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: "action: " + r.Action, Object: &p.Port, Before: auditlog.Text(r.Si), Detail: "plan: " + c.Part + ": sent, and whether it stayed is unknown"}); err != nil {
				return err
			}
		}
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: what, Object: &p.Port, OK: e.Phase == orders.Done || c.Part == Revert && p.Phase == orders.Undone, Detail: p.Template + ": " + auditlog.WithRaw(cmp.Or(e.Detail, e.Phase), e.Raw)}) // the raw part, admin only (audit 0.3 N2)
	})
	if err != nil {
		return err
	}
	a.liveMu.Lock()
	if a.plan != nil && a.plan.ID == p.ID { // what is read and what can be done change together
		a.plan = nil
	}
	a.liveMu.Unlock()
	a.reread()
	if a.NotifyPlan != nil {
		a.NotifyPlan(p.clone())
	}
	return nil
}

// Changing: something is changing the switch's configuration through a plan, and how many so far. If the number changed, what was read in between is not valid.
func (a *Actions) Changing() (bool, int64) {
	return a.sending.Load() || a.CurrentPlan() != nil, a.rounds.Load()
}

// Close a plan as it is, with the PIN. can looks at it under the lock.
func (a *Actions) Close(ctx context.Context, id, pin, who, since string, can func(Plan) error) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	p, err := a.Plan(ctx, id)
	if err == nil {
		err = can(p)
	}
	const what = "plan: accept"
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
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: &p.Port, OK: true, Detail: p.Template + ": it was «" + p.Phase + "»"})
	})
	if err == nil && a.NotifyPlan != nil {
		a.NotifyPlan(p.clone())
	}
	return p, err
}

// Checked saves what was read for a plan that is not running.
func (a *Actions) Checked(ctx context.Context, id string, changes func(*Plan)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	p, err := a.Plan(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Phase == orders.InProgress {
		return p, fault.Conflict("running", "The plan is still running").T("port_plan.reason.running")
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

// recoverPlans follows those left in progress when the core shut down.
func (a *Actions) recoverPlans(ctx context.Context) error {
	l, err := a.plans(ctx, "substr(key, 1, ?) = ?", len(planKey), planKey)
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

// auditPart: a plan's part as the audit log names it (glossary, value vocabulary: «plan: enable»).
func auditPart(p string) string {
	if p == "on" {
		return "enable"
	}
	return p
}
