package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

const (
	cdpOid       = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6" // index ifIndex.n
	fdbOid       = ".1.3.6.1.2.1.17.4.3.1.2"       // index MAC in decimal → bridge port
	bridgeOid    = ".1.3.6.1.2.1.17.1.4.1.2"       // bridge port → ifIndex
	recordS      = 10                              // how long what is going to drop takes to drop: before that, what is behind looks as it was
	planLinkS    = 60
	maxNeighborS = 300
	maxPlans     = 50
	planLimit    = 15 * time.Minute
	readLasts    = 15 * time.Minute // how long the read configuration is good for deciding
	roundLimit   = 5 * time.Minute  // how long reverting keeps trying while the switch does not answer
	maxWait      = time.Minute      // between attempts
	final        = 4                // times recording the outcome is tried
)

var (
	errNotApplied = errors.New("the switch didn't keep the requested value")
	errForeign    = errors.New("it is no longer as the plan left it")
	errIndex      = errors.New("the index now belongs to another port")
	errJournal    = errors.New("it could not be recorded")
)

// noTemplates: ports where templates never apply (contract/templates.yaml, "forbidden").
var noTemplates = templates.All.Forbidden

// RunPlan accepts a plan (or says why not) and runs it apart, like an action.
func (a *Actions) RunPlan(ctx context.Context, o orders.Plan) (orders.PlanState, error) {
	var nothing orders.PlanState
	if !ids.Valid(o.ID) {
		return nothing, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	vs, err := a.validatePlan(ctx, o)
	if err != nil {
		return nothing, err
	}
	if err := a.guard.Verify(o.PIN); err != nil {
		return nothing, err
	}
	if err := ctx.Err(); err != nil {
		return nothing, err
	}
	if !a.turn.TryLock() {
		return nothing, a.busy()
	}
	e, err := a.preparePlan(ctx, o, vs)
	if err == nil {
		if err = a.recordPlan(e, true); err != nil {
			a.log.Error("plans journal", "error", err)
			err = fault.NotAvailable("executor", "The action couldn't be recorded: nothing was done").T("error.executor.not_recorded").Con(map[string]any{"reason": "journal"})
		}
	}
	if err != nil {
		a.turn.Unlock()
		return nothing, err
	}
	a.setProgress(&orders.State{ID: e.ID, Action: vs[0].action, Port: &e.Port, Start: e.Start, LastsS: e.LastsS})
	archive := clone(e)
	a.active.Go(func() {
		defer a.turn.Unlock()
		defer a.setProgress(nil)
		c, end := context.WithTimeout(context.WithoutCancel(ctx), planLimit)
		defer end()
		a.runPlan(c, e, o, vs[0].p)
	})
	return archive, nil
}

// validatePlan: every change as the action it is, and reverting it must not touch anything protected either.
func (a *Actions) validatePlan(ctx context.Context, o orders.Plan) (vs []validated, err error) {
	if slices.Contains(noTemplates, o.Port) {
		return nil, fault.Forbidden("port", "Templates are not applied on %s", o.Port).T("error.plan.port", "port", o.Port)
	}
	if len(o.Changes) == 0 {
		return nil, fault.Conflict("nothing", "There is nothing to apply: it is all in place").T("error.plan.nothing")
	}
	can, location := orders.ActionsPlan[o.Part], -1
	for _, c := range o.Changes {
		i := slices.Index(can, c.Action) // only those of that part, each once and in its order
		if i <= location {
			return nil, fault.Invalid("action", "Unknown action").T("error.action.unknown")
		}
		location = i
		v, err := a.validate(ctx, orders.Action{Action: c.Action, Port: &o.Port, Value: c.Value, Origin: o.Origin, Confirmed: o.Confirmed})
		if err != nil {
			return nil, err
		}
		if c.Action == "vlan" {
			v.value = strconv.Itoa(v.vlan)
		}
		round := orders.Action{Action: orders.Reverse(c.Action, c.Si), Port: &o.Port, Origin: o.Origin, Confirmed: o.Confirmed}
		if c.Value != nil || c.Action == "description" || c.Action == "vlan" { // what reverting would write, always validated
			round.Value = &c.Si
		}
		if _, err := a.validate(ctx, round); err != nil { // what could not be reverted is not done
			return nil, err
		}
		vs = append(vs, v)
	}
	if o.Part == orders.ApplyPart { // the same as the core, but with what this service read from the switch
		blk, err := a.live(o.Port)
		if err != nil {
			return nil, err
		}
		if templates.Unknown(blk) != "" {
			return nil, fault.Forbidden("not_recognized", "Port with configuration I do not recognize: %s", "…").T("error.plan.not_recognized", "line", "…") // the line may hold a secret: the core shows it, masked
		}
	}
	return vs, nil
}

// live: the port's lines in the configuration this service read recently, with no change of its own since then.
func (a *Actions) live(port string) ([]string, error) {
	a.mu.Lock()
	v := a.readItem
	ok := v.lines != nil && a.now().Sub(v.when) <= readLasts && v.time == a.changes && a.progress == nil
	a.mu.Unlock()
	if ok {
		if b, there := templates.Block(v.lines, port); there {
			return b, nil
		}
	}
	return nil, fault.Conflict("no_config", "Applying needs the dry run with the configuration read now").T("error.plan.not_live")
}

// readItem from the switch: what runs, when, and how many changes there were when reading started.
type readItem struct {
	lines []string
	when  time.Time
	time  int
}

func (a *Actions) time() int { a.mu.Lock(); defer a.mu.Unlock(); return a.changes }

// Read remembers what runs, to decide with it. time: how many changes there were before asking for it.
func (a *Actions) Read(d []byte, time int) {
	r := strings.Split(strings.ReplaceAll(string(d), "\r", ""), "\n")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readItem = readItem{r, a.now(), time}
}

// preparePlan reads how everything is. If something is not as in the dry run, nothing is done.
func (a *Actions) preparePlan(ctx context.Context, o orders.Plan, vs []validated) (*orders.PlanState, error) {
	e := &orders.PlanState{ID: o.ID, Port: o.Port, Phase: orders.InProgress, Step: "applying", Start: a.now().UTC(), Writes: []orders.PlanWrite{}}
	if a.c.other() {
		e.Switch = a.c.Key
	}
	if o.Part == orders.RevertPart { // each thing is checked when reverted: how it is does not matter here
		for i, c := range o.Changes {
			v := vs[i].value
			e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: c.Si, Want: orders.Target(c.Action, &v), State: orders.UnknownKnows, When: e.Start})
			e.LastsS += 2 * max(1, lastsS[c.Action])
		}
		return e, nil
	}
	if err := a.sameIndex(ctx, vs[0].p); err != nil {
		if errors.Is(err, errIndex) {
			return nil, fault.Conflict("change", "The port is no longer as it was in the dry run: run it again").T("error.plan.change")
		}
		return nil, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	for i, c := range o.Changes {
		today, err := a.value(ctx, vs[i].p, c.Action)
		if err != nil {
			return nil, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
		}
		if today != c.Si {
			return nil, fault.Conflict("change", "The port is no longer as it was in the dry run: run it again").T("error.plan.change")
		}
		v := vs[i].value
		e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: today, Want: orders.Target(c.Action, &v), State: orders.Pending, When: e.Start})
		e.LastsS += max(1, lastsS[c.Action])
	}
	if falls(e) && o.Neighbor == nil && !slices.ContainsFunc(o.Changes, func(c orders.PlanChange) bool { return c.Action == "off" }) {
		x, err := a.e.Read(ctx, operOid+"."+vs[0].p.ifIndex)
		if err != nil {
			return nil, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
		}
		if x.Num == 1 { // there is something behind that the dry run did not see
			return nil, fault.Conflict("change", "The port is no longer as it was in the dry run: run it again").T("error.plan.change")
		}
	}
	if falls(e) && o.Neighbor != nil {
		e.LastsS += recordS + planLinkS
		if o.Neighbor.Type != "link" {
			e.LastsS += neighborWait(o)
		}
	}
	return e, nil
}

func neighborWait(o orders.Plan) int { return min(max(o.NeighborS, 0), maxNeighborS) }

// falls: can any change bring down what is behind?
func falls(e *orders.PlanState) bool {
	return slices.ContainsFunc(e.Done, func(h orders.PlanDone) bool { return h.Action != "description" })
}

func (a *Actions) sameIndex(ctx context.Context, p port) error {
	name, err := a.e.Read(ctx, nameOid+"."+p.ifIndex)
	if err != nil {
		return err
	}
	if name.Text != p.Name {
		return fmt.Errorf("%w: %s is not %s", errIndex, p.ifIndex, p.Name)
	}
	return nil
}

// value: today's value of what that action changes.
func (a *Actions) value(ctx context.Context, p port, action string) (string, error) {
	switch action {
	case "description":
		x, err := a.e.Read(ctx, aliasOid+"."+p.ifIndex)
		return x.Text, err
	case "vlan":
		x, err := a.e.Read(ctx, vlanOid+"."+p.ifIndex)
		return strconv.FormatInt(x.Num, 10), err
	}
	oid := adminOid + "." + p.ifIndex
	if strings.HasPrefix(action, "poe_") {
		oid = fmt.Sprintf("%s.1.%d", poeOid, p.n)
	}
	x, err := a.e.Read(ctx, oid)
	if err == nil && x.Num != 1 && x.Num != 2 {
		err = errors.New("its state is unknown")
	}
	return poeState[x.Num], err // 1 on, 2 off, the administrative one too
}

func (a *Actions) runPlan(ctx context.Context, e *orders.PlanState, o orders.Plan, p port) {
	defer func() {
		if x := recover(); x != nil {
			a.log.Error("plan interrupted", "plan", e.ID, "error", fmt.Sprint(x))
			a.revertPlan(e, p, end{"internal error: check the port's status", texts.T("action.failed.internal"), fmt.Sprint(x)})
		}
	}()
	if o.Part == orders.RevertPart {
		a.revertPlan(e, p, end{"everything was undone", texts.T("plan_state.reverted"), ""})
		return
	}
	for i := range e.Done {
		h := &e.Done[i]
		e.Line, e.Step = h.Line, "applying"
		if h.Action == "on" {
			e.Step = "turningOn"
		}
		err := a.mark(e, h, orders.Tried) // nothing is touched without recording it first
		if err == nil {
			if err = a.writePlan(ctx, e, p, h.Action, h.Want); err == nil {
				err = a.mark(e, h, orders.Remained)
			}
		}
		if err != nil {
			a.revertPlan(e, p, why(h.Action, err))
			return
		}
	}
	e.Line = ""
	if o.Neighbor != nil && falls(e) { // even if the link was down at the start: the dry run saw it
		if n, who, good := a.waitBehind(ctx, e, o, p); !good {
			a.revertPlan(e, p, end{fmt.Sprintf("%s did not come back in %d s: everything was undone", who, n), texts.T("plan_state.undone.neighbor", "neighbor", who, "n", n), ""})
			return
		}
	}
	a.finishPlan(e, orders.Done, "it matches the dry run", texts.T("plan_state.done"), "")
}

// why says what really happened.
func why(action string, err error) end {
	switch {
	case errors.Is(err, errJournal):
		return end{"it could not be recorded: everything was undone", texts.T("plan_state.undone.not_recorded"), err.Error()}
	case answered(err) || errors.Is(err, errForeign) || errors.Is(err, errIndex):
		return end{fmt.Sprintf("“%s” did not take: everything was undone", orders.Name(action)), texts.T("plan_state.undone.not_applied", "action", action), err.Error()}
	}
	return end{"the switch did not answer: everything was undone", texts.T("plan_state.undone.no_answer"), err.Error()}
}

type end struct {
	detail string
	t      texts.Text
	raw    string
}

// writePlan writes a value, reads it back and records it.
func (a *Actions) writePlan(ctx context.Context, e *orders.PlanState, p port, action, want string) error {
	v := validated{action: action, p: p, value: want}
	if action == "vlan" {
		n, err := strconv.Atoi(want)
		if err != nil || n <= 0 { // " 10" is not VLAN 0
			return fmt.Errorf("invalid VLAN %q: %w", want, errForeign)
		}
		v.vlan = n
	}
	before, err := a.value(ctx, p, action)
	if err != nil {
		return err
	}
	if action == "description" && !ascii64(before) { // it could not be restored
		return fmt.Errorf("today's description could not be restored: %w", errForeign)
	}
	start := a.now().UTC()
	r := a.run(ctx, v)
	if !r.ok && r.err == nil {
		r.err = errNotApplied
	}
	today, errL := a.value(ctx, p, action) // what counts is what was read, not what was answered
	e.Writes = append(e.Writes, orders.PlanWrite{Action: action, Before: before, After: today, OK: errL == nil && today == want, Start: start, When: a.now().UTC()})
	if errL != nil {
		return errors.Join(r.err, errL)
	}
	switch {
	case today == want:
		return nil
	case r.err != nil:
		return r.err
	}
	return errNotApplied
}

func ascii64(t string) bool {
	return len(t) <= 64 && strings.IndexFunc(t, func(r rune) bool { return r < 32 || r > 126 }) < 0
}

// waitBehind for what was there to come back: the link and, if recognized, the neighbor.
func (a *Actions) waitBehind(ctx context.Context, e *orders.PlanState, o orders.Plan, p port) (n int, who string, good bool) {
	e.Step = "waiting_for_link"
	a.viewPlan(e)
	a.wait(ctx, recordS*time.Second)
	until := func(s int, f func() bool) bool {
		for i := 0; ; i += 2 {
			if f() {
				return true
			}
			if i >= s || ctx.Err() != nil {
				return false
			}
			a.wait(ctx, 2*time.Second)
		}
	}
	if !until(planLinkS, func() bool { x, err := a.e.Read(ctx, operOid+"."+p.ifIndex); return err == nil && x.Num == 1 }) {
		return planLinkS, o.Neighbor.Name, false
	}
	if o.Neighbor.Type == "link" {
		return 0, "", true
	}
	e.Step = "waiting_for_neighbor"
	a.viewPlan(e)
	n = neighborWait(o)
	return n, o.Neighbor.Name, until(n, func() bool { return a.isThere(ctx, *o.Neighbor, p) })
}

func (a *Actions) isThere(ctx context.Context, v orders.Neighbor, p port) bool {
	if v.Type == "cdp" {
		t, err := a.e.Table(ctx, cdpOid+"."+p.ifIndex)
		if err != nil {
			return false
		}
		for _, x := range t {
			if x.Text == v.MAC || x.Text == v.Name {
				return true
			}
		}
		return false
	}
	b := strings.Split(v.MAC, ":")
	oid := fdbOid
	for _, x := range b {
		k, err := strconv.ParseUint(x, 16, 8)
		if err != nil || len(b) != 6 {
			return false
		}
		oid += "." + strconv.FormatUint(k, 10)
	}
	x, err := a.e.Read(ctx, oid)
	if err != nil || x.Num == 0 {
		return false
	}
	y, err := a.e.Read(ctx, fmt.Sprintf("%s.%d", bridgeOid, x.Num))
	return err == nil && strconv.FormatInt(y.Num, 10) == p.ifIndex
}

// revertPlan puts everything back as it was, from last to first. Only what is still as this plan left it: what someone else changed is
// not touched. While the switch does not answer it keeps trying for a while; then it says what is unknown.
func (a *Actions) revertPlan(e *orders.PlanState, p port, f end) {
	ctx, closeFn := context.WithTimeout(context.Background(), planLimit) // even if the plan ran out of time
	defer closeFn()
	e.Step, e.Line = "undoing", ""
	a.viewPlan(e)
	touched := len(e.Writes) > 0
	bad, raw, doubt, index := "", f.raw, false, false
	until := a.now().Add(roundLimit)
	for i := len(e.Done) - 1; i >= 0; i-- {
		h := &e.Done[i]
		if h.State == orders.Pending || h.State == orders.Returned {
			continue
		}
		if err := a.insist(ctx, until, func() error { return a.revertOne(ctx, e, p, h) }); err != nil {
			bad, raw = h.Action, strings.TrimPrefix(raw+"; "+err.Error(), "; ")
			doubt = doubt || h.State == orders.UnknownKnows
			index = index || errors.Is(err, errIndex)
			a.log.Error("plan not reverted", "plan", e.ID, "action", h.Action, "error", err)
		}
		h.When = a.now().UTC()
		if err := a.recordPlan(e, true); err != nil {
			a.log.Error("plans journal", "error", err)
			a.viewPlan(e)
		}
	}
	switch {
	case index:
		a.finishPlan(e, orders.Review, "the port changed its index on the switch: nothing more was written, check it", texts.T("plan_state.review.index"), raw)
	case doubt:
		a.finishPlan(e, orders.Review, "the switch did not answer: its state is not known, check the port", texts.T("plan_state.review.no_answer"), raw)
	case bad != "":
		a.finishPlan(e, orders.Failed, fmt.Sprintf("“%s” could not be undone: check the port", orders.Name(bad)), texts.T("plan_state.failed", "action", bad), raw)
	case !touched && len(e.Writes) == 0 && f.t.Key != "plan_state.reverted":
		a.finishPlan(e, orders.Undone, "nothing was touched", texts.T("plan_state.untouched"), raw)
	default:
		a.finishPlan(e, orders.Undone, f.detail, f.t, raw)
	}
}

// insist while there is no connection. A "no" from the switch is tried three times; what someone else changed, or an index that now belongs to another port, not at all.
func (a *Actions) insist(ctx context.Context, until time.Time, f func() error) error {
	waitTime, noes := 2*time.Second, 0
	for {
		err := f()
		if err == nil || errors.Is(err, errForeign) || errors.Is(err, errIndex) {
			return err
		}
		if answered(err) {
			if noes++; noes == 3 {
				return err
			}
		}
		if !a.now().Add(waitTime).Before(until) || ctx.Err() != nil {
			return err
		}
		a.wait(ctx, waitTime)
		waitTime = min(2*waitTime, maxWait)
	}
}

// answered: the switch said no, or it was read as not applied.
func answered(err error) bool {
	return errors.Is(err, snmp.ErrRejected) || errors.Is(err, errNotApplied)
}

// revertOne. Its state is what is really known: the last thing read, or that it is unknown.
func (a *Actions) revertOne(ctx context.Context, e *orders.PlanState, p port, h *orders.PlanDone) error {
	before := h.State
	h.State, h.Read = orders.UnknownKnows, nil
	if err := a.sameIndex(ctx, p); err != nil {
		return err
	}
	today, err := a.value(ctx, p, h.Action)
	if err != nil {
		return err
	}
	switch today {
	case h.Before:
		h.State = orders.Returned
		if before == orders.Tried && !slices.ContainsFunc(e.Writes, func(w orders.PlanWrite) bool { return w.Action == h.Action && w.OK }) {
			h.State = orders.NotApplied // it never took
		}
		return nil
	case h.Want:
		h.State = orders.Remained // until reverted, that is how it is
	default:
		h.State, h.Read = orders.Different, &today
		return fmt.Errorf("%s: %w", h.Action, errForeign)
	}
	err = a.writePlan(ctx, e, p, orders.Reverse(h.Action, h.Before), h.Before)
	if err == nil {
		h.State = orders.Returned
	} else if !answered(err) {
		h.State = orders.UnknownKnows // it was sent and the result is unknown
	}
	return err
}

// cut: the ones left halfway with the service. At startup nothing is written to the switch: say what is known and that it needs checking.
func (a *Actions) cut() {
	for _, id := range a.queue {
		e := clone(a.plans[id])
		if e.Phase != orders.InProgress {
			continue
		}
		for i := range e.Done {
			if h := &e.Done[i]; h.State == orders.Tried {
				h.State = orders.UnknownKnows
			}
		}
		a.closePlan(&e, orders.Review, "it was cut off halfway: check the port", texts.T("plan_state.review.cut"), "")
		if err := a.recordPlan(&e, true); err != nil { // on the next start it will say the same
			a.log.Error("plans journal", "error", err)
		}
	}
}

func (a *Actions) closePlan(e *orders.PlanState, phase, detail string, t texts.Text, raw string) {
	now := a.now().UTC()
	e.Phase, e.Detail, e.Raw, e.Texts, e.End, e.Step, e.Line = phase, detail, raw, texts.Texts{"detail": t}, &now, "", ""
	a.viewPlan(e)
}

func (a *Actions) finishPlan(e *orders.PlanState, phase, detail string, t texts.Text, raw string) {
	a.closePlan(e, phase, detail, t, raw)
	a.mu.Lock()
	a.seen = nil
	a.changes++
	a.mu.Unlock()
	for n, waitTime := 0, time.Second; ; n, waitTime = n+1, 2*waitTime { // without recording the outcome, on return it would not be known that it ended
		err := a.recordPlan(e, true)
		if err == nil {
			return
		}
		a.log.Error("plans journal: outcome not recorded", "plan", e.ID, "phase", phase, "error", err)
		if n == final {
			return
		}
		a.wait(context.Background(), waitTime)
	}
}

func (a *Actions) mark(e *orders.PlanState, h *orders.PlanDone, state string) error {
	before := h.State
	h.State, h.When = state, a.now().UTC()
	err := a.recordPlan(e, true)
	if err != nil {
		if state == orders.Tried { // it is not going to be touched
			h.State = before
		}
		return fmt.Errorf("%w: %w", errJournal, err)
	}
	return nil
}

func (a *Actions) viewPlan(e *orders.PlanState) { _ = a.recordPlan(e, false) }

func clone(e *orders.PlanState) orders.PlanState {
	c := *e
	c.Done, c.Writes = slices.Clone(e.Done), slices.Clone(e.Writes)
	return c
}

// writeJournal appends a line. It starts with a newline: if the previous one was left broken (full disk, power cut), this one does not stick to it.
func (a *Actions) writeJournal(x any) error {
	if a.c.Journal == "" {
		return nil
	}
	j, err := json.Marshal(x)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.c.Journal, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(slices.Concat([]byte("\n"), j, []byte("\n")))
	return errors.Join(err, f.Sync(), f.Close())
}

// recordPlan in the journal (before every write: if the service is cut off, it is known what to revert) and in memory.
func (a *Actions) recordPlan(e *orders.PlanState, write bool) error {
	c := clone(e)
	a.mu.Lock()
	defer a.mu.Unlock()
	if write {
		if err := a.writeJournal(map[string]any{"plan": c}); err != nil {
			return err
		}
	}
	if a.plans[c.ID] == nil {
		if a.queue = append(a.queue, c.ID); len(a.queue) > maxPlans {
			delete(a.plans, a.queue[0])
			a.queue = a.queue[1:]
		}
	}
	a.plans[c.ID] = &c
	return nil
}

// PlanState by its id.
func (a *Actions) PlanState(id string) (orders.PlanState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.plans[id]; e != nil {
		return clone(e), nil
	}
	return orders.PlanState{}, fault.NotFound("That plan does not exist").T("error.plan.not_found")
}
