// Package actions is the core's side: it sends the order to the executor, follows its progress, leaves a trace and notifies. It holds no credentials and no PIN.
package actions

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	probe        = 500 * time.Millisecond
	pinLimit     = 15 * time.Second
	requestLimit = 45 * time.Second // validates against the switch and checks the PIN
	lightLimit   = 20 * time.Second
	maxMemory    = 200
	espDisp      = 3 * time.Second // how long the end of an action waits for the new reading
)

var dispLimit = 15 * time.Second // per switch: the switch may be slow

const notKnowsDetail = "the executor doesn't know how it ended: check the port"

// notKnowsDetailV03 is how rows written before 0.4 say it (the actions table keeps the detail as it was written).
const notKnowsDetailV03 = "el ejecutor no sabe cómo terminó: revisa el puerto"

// Executor is the other side of the socket.
type Executor interface {
	Request(ctx context.Context, method, rpath string, data, destination any) error
}

// Actions of the core.
type Actions struct {
	e      Executor
	b      *db.Base
	bit    *auditlog.AuditLog
	now    func() time.Time
	log    *slog.Logger
	notify func(orders.State)
	active sync.WaitGroup
	ctx    context.Context

	OnClose    func(orders.State) // optional: how each one ended, already saved
	NotifyPlan func(Plan)         // optional: every change of a port plan
	Tasks      *tasks.Logging     // optional: where the light shows while it is requested

	rounds    atomic.Int64 // plans sent
	sending   atomic.Bool
	muPlan    sync.Mutex // one plan at a time is chosen, saved and sent
	liveMu    sync.Mutex
	plan      *Plan                   // the running plan; nil if none
	scheduled map[string]string       // action → scheduled change that asked for it
	progress  *orders.State           // the one the executor says is running; nil if none
	recall    map[string]orders.State // texts and duration of the latest ones, in memory: the table keeps only the plain detail
	order     []string

	notKnows time.Duration // how long to wait before believing the executor did not receive it

	rejectionMu sync.Mutex
	progressOf  string          // action that was in progress in the latest busy rejections
	recorded    map[string]bool // those that already have an audit line with that one in progress

	one    sync.Mutex // one read at a time
	mu     sync.Mutex // the latest read; never held while asking
	disp   []orders.Available
	prot   map[string]orders.Protected
	dispE  error                 // how the latest read went
	others map[string]*fromOther // the other switches the executor writes to
}

// fromOther: the latest read from another switch.
type fromOther struct {
	disp  []orders.Available
	prot  map[string]orders.Protected
	dispE error
}

// New actions. ctx ends with the service.
func New(ctx context.Context, e Executor, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, log *slog.Logger, notify func(orders.State)) *Actions {
	return &Actions{ctx: ctx, e: e, b: b, bit: bit, now: now, log: log, notify: notify, recall: map[string]orders.State{}, scheduled: map[string]string{}, notKnows: requestLimit + 5*time.Second,
		dispE: fault.NotAvailable("executor", "The switch hasn't been read yet").T("error.executor.not_read")}
}

// Wait for those following an action.
func (a *Actions) Wait() { a.active.Wait() }

func noExecutor(err error) error {
	if errors.Is(err, signing.ErrNoService) || errors.Is(err, signing.ErrNoResponse) {
		return fault.NotAvailable("executor", "The executor isn't responding").T("error.executor.not_answering")
	}
	if f := fault.From(err); f != nil && strings.HasPrefix(f.Code, "signature") { // its 401 is between services, not the user's
		return fault.NotAvailable("executor", "The executor doesn't recognize the core: check the key and the clock").T("error.executor.not_recognized")
	}
	return err
}

// PIN checks with the executor and leaves a trace of failures. what and object say what it was asked for.
func (a *Actions) PIN(ctx context.Context, pin, who, since, what, object string) error {
	// if the requester drops the connection, the attempt is still counted and recorded
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), pinLimit)
	defer end()
	err := a.e.Request(ctx, "POST", "/pin", orders.PIN{PIN: pin, Origin: since}, nil)
	if err == nil {
		return nil
	}
	return errors.Join(noExecutor(err), a.recordPIN(context.WithoutCancel(ctx), err, who, since, what, object))
}

// SetPIN of the first start (0.1): the executor saves it only if there is none.
func (a *Actions) SetPIN(ctx context.Context, pin string) error {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), pinLimit)
	defer end()
	return noExecutor(a.e.Request(ctx, "POST", "/pin/set", orders.PIN{PIN: pin}, nil))
}

func (a *Actions) recordPIN(ctx context.Context, err error, who, since, what, object string) error {
	f := fault.From(err)
	if f == nil {
		return nil
	}
	if progress, _ := f.Detail["id"].(string); f.Code == "busy" && progress != "" { // the PIN was right: repeating the same while that action runs says nothing new
		a.rejectionMu.Lock()
		defer a.rejectionMu.Unlock()
		if a.progressOf != progress {
			a.progressOf, a.recorded = progress, map[string]bool{}
		}
		k := strings.Join([]string{who, since, what, object}, "\n")
		if a.recorded[k] {
			return nil
		}
		if e := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(object), Detail: f.Message}); e != nil {
			return e
		}
		a.recorded[k] = true
		return nil
	}
	if e := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(object), Detail: f.Message}); e != nil {
		return e
	}
	if f.Detail["block"] == true {
		return a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: "block", Detail: "actions locked for 15 min after 5 wrong PINs"})
	}
	return nil
}

// Run asks for an action. It returns as soon as the executor accepts it; progress arrives through the live stream.
func (a *Actions) Run(ctx context.Context, o orders.Action, who string) (orders.State, error) {
	o.ID = ids.New()
	object := ""
	if o.Port != nil {
		object = clean(*o.Port)
	}
	if o.Switch != "" && o.Switch != reading.Main { // in the table and in the audit log, «<key> <port>»
		object = strings.TrimSpace(o.Switch + " " + object)
	}
	e, err := a.ask(ctx, orders.State{ID: o.ID, Action: clean(o.Action), Port: auditlog.Text(object)}, "/actions", o, who, o.Origin)
	if err != nil && e.Phase == "" { // rejected, or nobody to ask: every attempt stays in the audit log
		err = errors.Join(err, a.recordPIN(context.WithoutCancel(ctx), err, who, o.Origin, "action: "+e.Action, object))
	}
	return e, err
}

// RunScheduled asks for one the executor already has a permission for. If it does not accept it, nothing is left running (empty phase).
func (a *Actions) RunScheduled(ctx context.Context, id, permission, action, port string, due time.Time, who, since string) (orders.State, error) {
	a.liveMu.Lock()
	a.scheduled[id] = permission
	a.liveMu.Unlock()
	return a.ask(ctx, orders.State{ID: id, Action: action, Port: &port, Scheduled: permission}, "/permissions/"+permission+"/run", orders.Occasion{ID: id, Due: due}, who, since)
}

// FromScheduled remembers which action in progress was asked for by a scheduled change (after a restart).
func (a *Actions) FromScheduled(id, permission string) {
	a.liveMu.Lock()
	a.scheduled[id] = permission
	a.liveMu.Unlock()
}

// Call the executor, for whoever handles something else with it (the permissions of scheduled changes).
func (a *Actions) Call(ctx context.Context, method, rpath string, data, destination any) error {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), requestLimit)
	defer end()
	err := a.e.Request(ctx, method, rpath, data, destination)
	if errors.Is(err, signing.ErrNoResponse) {
		return errors.Join(ErrUnknownKnows, noExecutor(err))
	}
	return noExecutor(err)
}

// Ask the executor something that changes nothing: cancelled with ctx.
func (a *Actions) Ask(ctx context.Context, rpath string, destination any) error {
	ctx, end := context.WithTimeout(ctx, requestLimit)
	defer end()
	return noExecutor(a.e.Request(ctx, "GET", rpath, nil, destination))
}

// ErrUnknownKnows: whether the executor managed to receive it is unknown.
var ErrUnknownKnows = errors.New("there's no telling whether the executor received it")

// RecordRejection leaves a trace of a permission that was not given.
func (a *Actions) RecordRejection(ctx context.Context, err error, who, since, what, object string) error {
	return a.recordPIN(context.WithoutCancel(ctx), err, who, since, what, object)
}

// ask the executor for an action that already has its id. Empty phase: it did not accept it.
func (a *Actions) ask(ctx context.Context, e orders.State, rpath string, data any, who, since string) (orders.State, error) {
	// recorded before asking: if the core dies halfway, Recover knows it existed
	e.Phase, e.Start = orders.InProgress, a.now().UTC()
	if err := a.exec(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES (?,?,?,?,'',?,?,?)",
		e.ID, e.Action, e.Port, e.Phase, e.Start.Unix(), who, since); err != nil {
		e.Phase = ""
		return e, err
	}
	asks, end := context.WithTimeout(context.WithoutCancel(ctx), requestLimit) // the requester leaving does not leave the order half-done
	defer end()
	scheduled, object := e.Scheduled, e.Port
	err := a.e.Request(asks, "POST", rpath, data, &e)
	e.Scheduled = scheduled
	if errors.Is(err, signing.ErrNoResponse) { // unknown whether it managed to accept it: ask
		a.follow(e.ID, who, since)
		return e, fault.NotAvailable("executor", "There's no telling whether the executor received it: check its progress before retrying").T("error.executor.unknown").Con(map[string]any{"action": e.ID})
	}
	if err != nil {
		e.Phase = ""
		a.liveMu.Lock()
		delete(a.scheduled, e.ID)
		a.liveMu.Unlock()
		return e, errors.Join(noExecutor(err), a.exec(context.WithoutCancel(ctx), "DELETE FROM actions WHERE id = ?", e.ID))
	}
	if err := a.bit.Append(context.WithoutCancel(ctx), auditlog.AuditEntry{Who: who, Since: since, What: "action: " + e.Action, Object: object, OK: true, Detail: "accepted"}); err != nil {
		a.log.Error("accepted action not recorded", "id", e.ID, "error", err)
	}
	e = a.setProgress(e, who)
	a.follow(e.ID, who, since)
	return e, nil
}

// setProgress records the running one and notifies if it is new or changed step.
func (a *Actions) setProgress(e orders.State, who string) orders.State {
	e.Who, e.Raw = who, ""
	a.liveMu.Lock()
	e.Scheduled = a.scheduled[e.ID]
	equal := a.progress != nil && a.progress.ID == e.ID && a.progress.Step == e.Step
	a.progress = &e
	a.liveMu.Unlock()
	if !equal {
		a.notify(e)
	}
	return e
}

// Current is the action running now, for whoever joins midway.
func (a *Actions) Current() *orders.State {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	return a.progress
}

// Light of the 3D printer through the executor. Recorded before asking (no audit entry, no change) and again with the result.
func (a *Actions) Light(ctx context.Context, on bool, before *bool, who, since, device, name string) (err error) {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), lightLimit) // the requester leaving does not leave it half-done
	defer end()
	mode := func(si bool) *string {
		if si {
			return auditlog.Text("on")
		}
		return auditlog.Text("off")
	}
	x := auditlog.AuditEntry{Who: who, Since: since, What: "3D printer light", Object: auditlog.Text(device), After: mode(on), OK: true, Detail: "requested"}
	if before != nil {
		x.Before = mode(*before)
	}
	if err := a.bit.Append(ctx, x); err != nil {
		return err
	}
	keys := map[bool]string{true: "task.light.on", false: "task.light.off"}
	tt := texts.Texts{"after": texts.T(keys[on])}
	if before != nil {
		tt["before"] = texts.T(keys[*before])
	}
	t := a.Tasks.Start(tasks.Task{Class: tasks.Light, Device: device, Name: name, Who: who, Before: x.Before, After: x.After, Texts: tt})
	defer t.Safe()
	err = a.e.Request(ctx, "POST", "/light", orders.Light{On: on}, nil)
	x.Detail = "done"
	if errors.Is(err, signing.ErrNoResponse) {
		err = fault.NotAvailable("executor", "There's no telling whether the light changed: check it").T("error.executor.light_unknown")
	} else {
		err = noExecutor(err)
	}
	if err != nil {
		x.OK, x.Detail = false, "failed"
		if f := fault.From(err); f != nil {
			x.Detail = f.Message
		}
	}
	err = errors.Join(err, a.bit.Append(context.WithoutCancel(ctx), x))
	t.Finish(err, *x.After, tt["after"])
	return err
}

func (a *Actions) exec(ctx context.Context, q string, args ...any) error {
	return a.b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, q, args...); return err })
}

func clean(t string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, t))
	return string(r[:min(len(r), 40)])
}

func (a *Actions) follow(id, who, since string) {
	a.active.Go(func() {
		ctx, start := a.ctx, time.Now()
		for {
			waitTime := probe
			if time.Since(start) > time.Minute {
				waitTime = 10 * time.Second // the executor may take a while to come back: keep asking, calmly
			}
			select {
			case <-ctx.Done():
				return // on the next start, Recover asks how it ended
			case <-time.After(waitTime):
			}
			var e orders.State
			if err := a.e.Request(ctx, "GET", "/actions/"+id, nil, &e); err != nil {
				if f := fault.From(err); f != nil && f.HTTP == 404 && time.Since(start) >= a.notKnows { // before that it may be queued, waiting for the PIN
					e = orders.State{ID: id, Phase: orders.Failed, Detail: notKnowsDetail, Texts: texts.Texts{"detail": texts.T("action.failed.outcome_unknown")}}
				} else {
					continue
				}
			}
			if e.Phase == orders.InProgress {
				a.setProgress(e, who)
			} else {
				if err := a.closeFn(context.WithoutCancel(ctx), e, who, since); err != nil {
					a.log.Error("closing action", "id", id, "error", err)
					continue
				}
				return
			}
		}
	})
}

func (a *Actions) closeFn(ctx context.Context, e orders.State, who, since string) error {
	t := a.now().UTC()
	if e.End == nil {
		e.End = &t
	}
	if saved, err := a.State(ctx, e.ID); err == nil && e.Action == "" {
		e.Action, e.Port = saved.Action, saved.Port
	}
	object := e.Port
	if e.Switch != "" && e.Switch != reading.Main { // like the «accepted» one: «<key> <port>» (B17)
		p := ""
		if e.Port != nil {
			p = *e.Port
		}
		if !strings.HasPrefix(p, e.Switch+" ") && p != e.Switch {
			o := strings.TrimSpace(e.Switch + " " + p)
			object = &o
		}
	}
	err := a.b.Tx(ctx, func(tx db.Querier) error {
		r, err := tx.ExecContext(ctx, "UPDATE actions SET phase = ?, before = ?, after = ?, detail = ?, end = ? WHERE id = ? AND phase = 'in_progress'", e.Phase, e.Before, e.After, e.Detail, e.End.Unix(), e.ID)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "action: " + e.Action, Object: object, Before: e.Before, After: e.After, OK: e.Phase == orders.Done, Detail: auditlog.WithRaw(e.Detail, e.Raw)}) // the raw part, admin only (audit 0.3 N2)
	})
	if err != nil {
		return err
	}
	e.Raw = ""
	a.remember(e)
	a.reread()
	a.liveMu.Lock()
	if a.progress != nil && a.progress.ID == e.ID {
		a.progress = nil
	}
	a.liveMu.Unlock()
	if n, err := a.State(ctx, e.ID); err == nil {
		e = n
	}
	a.liveMu.Lock()
	e.Scheduled = a.scheduled[e.ID]
	delete(a.scheduled, e.ID)
	a.liveMu.Unlock()
	a.notify(e)
	if a.OnClose != nil {
		a.OnClose(e)
	}
	return nil
}

// Recover follows the actions left in progress when the core shut down.
func (a *Actions) Recover(ctx context.Context) error {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT id, who, since FROM actions WHERE phase = 'in_progress'")
	if err != nil {
		return err
	}
	defer f.Close()
	for f.Next() {
		var id, who, since string
		if err := f.Scan(&id, &who, &since); err != nil {
			return err
		}
		a.follow(id, who, since)
	}
	return errors.Join(f.Err(), a.recoverPlans(ctx))
}

const columns = "id, action, port, phase, before, after, detail, start, end, who"

func scan(f interface{ Scan(...any) error }) (e orders.State, err error) {
	var ini int64
	var end sql.NullInt64
	err = f.Scan(&e.ID, &e.Action, &e.Port, &e.Phase, &e.Before, &e.After, &e.Detail, &ini, &end, &e.Who)
	if e.Port != nil { // another switch's is stored as «<key> <port>»
		if c, p, ok := reading.FromOtherSwitch(*e.Port); ok {
			e.Switch, e.Port = c, &p
		}
	}
	e.Start = time.Unix(ini, 0).UTC()
	if end.Valid {
		t := time.Unix(end.Int64, 0).UTC()
		e.End = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fault.NotFound("That action doesn't exist").T("error.action.not_found")
	}
	return e, err
}

// State of an action.
func (a *Actions) State(ctx context.Context, id string) (orders.State, error) {
	e, err := scan(a.b.Reads().QueryRowContext(ctx, "SELECT "+columns+" FROM actions WHERE id = ?", id))
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if e.Phase == orders.InProgress {
		if c := a.progress; c != nil && c.ID == id {
			return *c, err
		}
		return e, err
	}
	m := a.recall[id]
	e.Texts, e.LastsS = m.Texts, m.LastsS
	return e, err
}

func (a *Actions) remember(e orders.State) {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if _, there := a.recall[e.ID]; there {
		return
	}
	if a.order = append(a.order, e.ID); len(a.order) > maxMemory {
		delete(a.recall, a.order[0])
		a.order = a.order[1:]
	}
	a.recall[e.ID] = e
}

// NoSave: is the last change made later than the last «save»? The cable test does not change the configuration.
// A plan's change counts even if whether it stayed is unknown.
func (a *Actions) NoSave(ctx context.Context) (bool, error) {
	var x string
	// only the main switch's: another switch's go as «<key> …» (B18)
	// and what ended «unknown»: it may have changed it
	err := a.b.Reads().QueryRowContext(ctx, `SELECT action FROM actions WHERE (phase = 'done' OR phase = 'failed' AND (detail LIKE ? OR detail IN (?, ?))) AND action <> 'cable_test'
		AND (port IS NULL OR port = '' OR instr(port, ' ') = 0 AND instr(port, '/') > 0) ORDER BY n DESC LIMIT 1`, planDetail+"%", notKnowsDetail, notKnowsDetailV03).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && x != "save", err
}

// Done since ini, for the incidents.
func (a *Actions) Done(ctx context.Context, ini int64) ([]reports.Action, error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT end, who, action, COALESCE(port, '') FROM actions WHERE phase = 'done' AND end >= ? ORDER BY n", ini)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []reports.Action
	for f.Next() {
		var x reports.Action
		if err := f.Scan(&x.TS, &x.Who, &x.Action, &x.Port); err != nil {
			return nil, err
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Between two moments, the finished ones (well or not), for the timeline.
func (a *Actions) Between(ctx context.Context, since, until time.Time) ([]timeline.Action, error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT id, action, COALESCE(port, ''), COALESCE(before, ''), COALESCE(after, ''), detail, start, end, who, since, phase FROM actions WHERE phase <> 'in_progress' AND end BETWEEN ? AND ? ORDER BY n", since.Unix(), until.Unix())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []timeline.Action
	for f.Next() {
		var x timeline.Action
		var detail, phase string
		var ini, end int64
		if err := f.Scan(&x.ID, &x.Action, &x.Port, &x.Before, &x.After, &detail, &ini, &end, &x.Who, &x.Since, &phase); err != nil {
			return nil, err
		}
		x.Failed = phase != orders.Done
		x.Start, x.End = time.Unix(ini, 0).UTC(), time.Unix(end, 0).UTC()
		if p := strings.Fields(detail); len(p) == 3 && strings.HasPrefix(detail, planDetail) {
			x.Template, x.Plan = p[1], p[2]
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Available: the latest read, without waiting for anyone. If the latest read failed, the reason: the list carries no time and nothing could be done anyway.
func (a *Actions) Available() ([]orders.Available, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dispE != nil {
		return nil, a.dispE
	}
	return a.disp, nil
}

// Protected: the latest list read, even if the executor does not answer now.
func (a *Actions) Protected() map[string]orders.Protected {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prot
}

// Refresh asks the executor, which reads the switch. The core calls it every so often and at the end of each action; never a viewer.
func (a *Actions) Refresh() {
	a.one.Lock()
	defer a.one.Unlock()
	ctx, end := context.WithTimeout(a.ctx, dispLimit)
	defer end()
	var (
		disp []orders.Available
		prot map[string]orders.Protected
	)
	errP := a.e.Request(ctx, "GET", "/protected", nil, &prot) // does not need the switch
	err := a.e.Request(ctx, "GET", "/available", nil, &disp)
	var keys []string
	others := map[string]*fromOther{}
	cs, endS := context.WithTimeout(a.ctx, dispLimit)
	defer endS()
	if a.e.Request(cs, "GET", "/switches", nil, &keys) == nil { // an old executor does not have it: only the main one
		for _, c := range keys {
			if c == reading.Main {
				continue
			}
			x := &fromOther{}
			cx, xEnd := context.WithTimeout(a.ctx, dispLimit) // each switch its own time: if the main one uses it up, the others are still read
			if e := a.e.Request(cx, "GET", "/protected?switch="+c, nil, &x.prot); e != nil {
				x.prot = nil
			}
			x.dispE = noExecutor(a.e.Request(cx, "GET", "/available?switch="+c, nil, &x.disp))
			xEnd()
			others[c] = x
		}
	}
	if a.ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if errP == nil {
		a.prot = prot
	}
	a.disp, a.dispE = disp, noExecutor(err)
	a.others = others
}

// Write: the other switches the executor writes to, in order.
func (a *Actions) Write() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Sorted(maps.Keys(a.others))
}

// AvailableOf another switch, like Available.
func (a *Actions) AvailableOf(keyName string) ([]orders.Available, error) {
	if keyName == reading.Main {
		return a.Available()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.others[keyName]
	if x == nil {
		return nil, fault.NotAvailable("executor", "The switch hasn't been read yet").T("error.executor.not_read")
	}
	if x.dispE != nil {
		return nil, x.dispE
	}
	return x.disp, nil
}

// ProtectedOf another switch, like Protected.
func (a *Actions) ProtectedOf(keyName string) map[string]orders.Protected {
	if keyName == reading.Main {
		return a.Protected()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if x := a.others[keyName]; x != nil {
		return x.prot
	}
	return nil
}

// reread after a change, so whoever learns of it already sees the new state; if the switch is slow, go on without waiting longer.
func (a *Actions) reread() {
	ready := make(chan struct{})
	a.active.Go(func() { a.Refresh(); close(ready) })
	select {
	case <-ready:
	case <-time.After(espDisp):
	}
}
