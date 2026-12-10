package executor

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

const (
	offWait     = 5 * time.Second // between turning off and on
	maxUploadS  = 60              // how long to wait for the link to come back after a bounce
	maxLinkS    = 8               // how long the link of a port being brought up takes to come up
	noLink      = "on, no link"
	actionLimit = 4 * time.Minute
	currentSeen = time.Minute
	maxStates   = 200
)

type waiter func(context.Context, time.Duration)

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Config is the executor's configuration.
type Config struct {
	Protected string // JSON file: port → {blocks, warning, vpnBlocks}
	Journal   string // JSONL file that keeps every accepted action and its outcome
	LAN, VPN  []netip.Prefix
	// Key of the switch: empty or "switch" is the main one. The main switch's fixed ports do not apply to the others, and without
	// their list (or with an empty one) nothing is written to them; a missing list does not stop the executor.
	Key  string
	Turn *Turn // shared between switches: one action or plan at a time in the whole house; nil, its own
}

// Turn: one action or plan at a time in the whole house, and which one (to say what it is busy with, even on another switch).
type Turn struct {
	sync.Mutex
	mu       sync.Mutex
	progress *orders.State
}

func (t *Turn) set(e *orders.State) { t.mu.Lock(); t.progress = e; t.mu.Unlock() }

func (t *Turn) current() *orders.State { t.mu.Lock(); defer t.mu.Unlock(); return t.progress }

// other: it is a switch that is not the main one.
func (c Config) other() bool { return c.Key != "" && c.Key != "switch" }

// Actions validates, checks the PIN, writes, reads back and remembers the result. One at a time.
type Actions struct {
	c     Config
	e     device
	guard *Guard
	log   *slog.Logger
	now   func() time.Time
	wait  waiter

	turn       *Turn // the action in progress
	mu         sync.Mutex
	progress   *orders.State // which one; nil if none
	seen       *seen
	changes    int // finished actions: a view read before the last one is no longer valid
	states     map[string]*orders.State
	order      []string
	plans      map[string]*orders.PlanState
	queue      []string // their ids, oldest first
	readItem   readItem
	perm       permissions
	permission map[string]bool // for those the view may not allow: what the switch answered
	active     sync.WaitGroup
}

// New actions. Recovers from the journal how the previous ones ended.
func New(c Config, e device, g *Guard, log *slog.Logger, now func() time.Time) (*Actions, error) {
	a := &Actions{c: c, e: e, guard: g, log: log, now: now, wait: sleep, states: map[string]*orders.State{}, permission: map[string]bool{}, plans: map[string]*orders.PlanState{},
		turn: cmp.Or(c.Turn, &Turn{})}
	if _, err := a.protected(); err != nil && !c.other() {
		return nil, err
	}
	if err := a.readJournal(); err != nil {
		return nil, err
	}
	return a, a.readPermissions()
}

// Wait for whatever is in progress to finish (on service shutdown nothing is left halfway).
func (a *Actions) Wait() { a.active.Wait() }

func (a *Actions) protected() (map[string]orders.Protected, error) {
	r := map[string]orders.Protected{}
	d, err := os.ReadFile(a.c.Protected) // reread on every action: editing it needs no restart
	if err == nil {
		x := json.NewDecoder(bytes.NewReader(d))
		x.DisallowUnknownFields() // a typo unprotects nothing
		err = x.Decode(&r)
	}
	for p, x := range r {
		if !portShape.MatchString(p) {
			err = errors.Join(err, fmt.Errorf("unknown port: %s", p))
		}
		for _, acc := range append(slices.Clone(x.Blocks), x.VPNBlocks...) {
			if !slices.Contains(orders.Actions, acc) {
				err = errors.Join(err, fmt.Errorf("%s: unknown action: %s", p, acc))
			}
		}
	}
	if err == nil && a.c.other() && len(r) == 0 {
		err = errors.New("it is empty")
	}
	if err != nil {
		return nil, fmt.Errorf("protected ports: %w", err) // without the list nothing is touched
	}
	return r, nil // 0.1: no fixed ports; each house's protected.json says where internet goes out or the server comes in
}

// rules: protection rules, checking that every named port exists on the switch: a misspelled one (Gi0/01) protects nobody.
func (a *Actions) rules(v *seen) (map[string]orders.Protected, error) {
	r, err := a.protected()
	if err != nil {
		return nil, err
	}
	if a.c.other() && !v.cdp {
		return nil, errNoCDP
	}
	for _, p := range slices.Sorted(maps.Keys(r)) {
		if _, there := v.ports[p]; !there {
			return nil, fmt.Errorf("%s does not exist on the switch", p)
		}
	}
	for p, neighbor := range v.links { // on another switch, always protected, whether the list says so or not; the main one stays as it is
		if !a.c.other() {
			break
		}
		x := r[p]
		x.Blocks = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(linkBlocks), x.Blocks...))))
		x.Link = neighbor
		if x.Warning == "" {
			x.Warning = "Link to " + neighbor
		}
		r[p] = x
	}
	return r, nil
}

// errNoCDP: another switch without its CDP table: which port is the link is unknown, so nothing is written.
var errNoCDP = errors.New("the CDP table could not be read")

// linkBlocks: what could cut a link between switches.
var linkBlocks = []string{"off", "bounce", "poe_off", "poe_restart", "cable_test", "vlan"}

// Protected returns the protected ports as applied now. For the main switch, the list: it does not need the switch. For another
// one, also the links it sees (without them if its switch does not answer).
func (a *Actions) Protected(ctx context.Context) (map[string]orders.Protected, error) {
	if !a.c.other() {
		return a.protected()
	}
	v, err := a.viewSeen(ctx)
	if err != nil {
		return a.protected()
	}
	return a.rules(v)
}

// noList says what is wrong with the list: it shows on the switch screen and in Health, so it gets fixed.
func noList(err error) error {
	if errors.Is(err, errNoCDP) {
		return fault.NotAvailable("executor", "%s", orders.NoCDP).T("error.executor.no_cdp").Con(map[string]any{"reason": "cdp"})
	}
	return fault.NotAvailable("executor", "The protected-ports list isn't valid (%v): nothing will be touched", err).T("error.executor.protected", "reason", err.Error()).Con(map[string]any{"reason": "protected"})
}

func (a *Actions) viewSeen(ctx context.Context) (*seen, error) {
	a.mu.Lock()
	v, changes := a.seen, a.changes
	a.mu.Unlock()
	if v != nil && a.now().Sub(v.readItem) < currentSeen {
		return v, nil
	}
	v, err := readSeen(ctx, a.e, a.now())
	if err != nil {
		return nil, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	a.mu.Lock()
	if changes == a.changes {
		a.seen = v
	}
	a.mu.Unlock()
	return v, nil
}

// Network the origin comes from: lan, vpn or none.
func (a *Actions) Network(origin string) string { return Network(a.c.LAN, a.c.VPN)(origin) }

// Network: which network an origin comes from, without a switch (0.1: the executor starts without devices).
func Network(lan, vpn []netip.Prefix) func(string) string {
	return func(origin string) string {
		ip, err := netip.ParseAddr(origin)
		if err != nil {
			return ""
		}
		inside := func(l []netip.Prefix) bool {
			return slices.ContainsFunc(l, func(p netip.Prefix) bool { return p.Contains(ip.Unmap()) })
		}
		switch {
		case inside(lan):
			return "lan"
		case inside(vpn):
			return "vpn"
		}
		return ""
	}
}

type validated struct {
	action string
	p      port
	value  string
	vlan   int
}

// validate: origin → action and port → protected → value → confirmation.
func (a *Actions) validate(ctx context.Context, o orders.Action) (v validated, err error) {
	v.action = o.Action
	network := a.Network(o.Origin)
	if network == "" {
		return v, fault.Forbidden("origin", "Only from the home network or the VPN").T("error.action.origin")
	}
	if !slices.Contains(orders.Actions, o.Action) {
		return v, fault.Invalid("action", "Unknown action").T("error.action.unknown")
	}
	if o.Action == "save" && o.Port != nil {
		return v, fault.Invalid("port", "“Save” doesn't take a port").T("error.action.save_without_port")
	}
	vis, err := a.viewSeen(ctx)
	if err != nil {
		return v, err
	}
	prot, err := a.rules(vis)
	if err != nil {
		a.log.Error("protected list", "error", err)
		return v, noList(err)
	}
	if o.Action == "save" {
		return v, nil
	}
	if o.Port == nil {
		return v, fault.Invalid("port", "Port missing").T("error.action.missing_port")
	}
	var there bool
	if v.p, there = vis.ports[*o.Port]; !there {
		return v, fault.Invalid("port", "That port doesn't exist").T("error.action.port_not_found")
	}
	rule := prot[v.p.Name]
	if slices.Contains(rule.Blocks, o.Action) {
		return v, fault.Forbidden("protected", "%s is protected against “%s”: %s", v.p.Name, orders.Name(o.Action), rule.Warning).T("error.action.protected", "port", v.p.Name, "action", o.Action, "warning", rule.Warning)
	}
	if network == "vpn" && slices.Contains(rule.VPNBlocks, o.Action) {
		return v, fault.Forbidden("vpn", "You can't run “%s” on %s from the VPN: you'd cut yourself off", orders.Name(o.Action), v.p.Name).T("error.action.vpn", "action", o.Action, "port", v.p.Name)
	}
	if strings.HasPrefix(o.Action, "poe_") && !v.p.poe {
		return v, fault.Invalid("poe", "%s has no PoE", v.p.Name).T("error.action.no_poe", "port", v.p.Name)
	}
	if o.Value != nil {
		v.value = *o.Value
	}
	switch o.Action {
	case "description":
		if len(v.value) > 64 || strings.IndexFunc(v.value, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
			return v, fault.Invalid("value", "Description: up to 64 ASCII characters (no accents)").T("error.action.description", "n", 64)
		}
	case "vlan":
		if v.vlan, err = strconv.Atoi(strings.TrimSpace(v.value)); err != nil {
			return v, fault.Invalid("value", "Invalid VLAN").T("error.action.invalid_vlan")
		}
		if v.p.trunk {
			return v, fault.Invalid("trunk", "%s is a trunk: an access VLAN doesn't apply", v.p.Name).T("error.action.trunk", "port", v.p.Name)
		}
		if !vis.vlans[v.vlan] {
			return v, fault.Invalid("value", "VLAN %d doesn't exist on the switch", v.vlan).T("error.action.vlan_not_found", "vlan", v.vlan)
		}
	}
	if rule.Warning != "" && !o.Confirmed {
		return v, fault.ConfirmMissing("%s", rule.Warning).T("error.action.confirm", "warning", rule.Warning)
	}
	return v, nil
}

// Run accepts an action (or says why not) and runs it apart: if the requester goes away, the action still finishes.
func (a *Actions) Run(ctx context.Context, o orders.Action) (orders.State, error) {
	if !ids.Valid(o.ID) {
		return orders.State{}, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	v, err := a.validate(ctx, o)
	if err != nil {
		return orders.State{}, err
	}
	if err := a.guard.Verify(o.PIN); err != nil {
		return orders.State{}, err
	}
	if err := ctx.Err(); err != nil { // the requester is gone: nothing nobody waits for is done
		return orders.State{}, err
	}
	return a.launch(ctx, o.ID, v)
}

// launch what is already validated and allowed.
func (a *Actions) launch(ctx context.Context, id string, v validated) (orders.State, error) {
	if ctx.Err() != nil { // the requester no longer waits: it is not started
		return orders.State{}, fault.NotAvailable("executor", "The executor isn't responding").T("error.executor.not_answering")
	}
	if !a.turn.TryLock() {
		return orders.State{}, a.busy()
	}
	e := &orders.State{ID: id, Action: v.action, Phase: orders.InProgress, Start: a.now().UTC(), LastsS: max(1, lastsS[v.action])}
	if a.c.other() {
		e.Switch = a.c.Key
	}
	if v.p.Name != "" {
		e.Port = &v.p.Name
	}
	if err := a.remember(e, true); err != nil {
		a.turn.Unlock()
		a.log.Error("action journal", "error", err)
		return orders.State{}, fault.NotAvailable("executor", "The action couldn't be recorded: nothing was done").T("error.executor.not_recorded").Con(map[string]any{"reason": "journal"})
	}
	a.setProgress(e)
	a.active.Go(func() {
		defer a.turn.Unlock()
		defer a.setProgress(nil)
		c, end := context.WithTimeout(context.WithoutCancel(ctx), actionLimit)
		defer end()
		a.finish(e, a.run(c, v))
	})
	return *e, nil
}

func (a *Actions) setProgress(e *orders.State) {
	a.mu.Lock()
	a.progress = e
	a.mu.Unlock()
	if e != nil && a.c.other() && e.Switch == "" {
		x := *e
		x.Switch = a.c.Key
		e = &x
	}
	a.turn.set(e)
}

// step the one in progress is at. Only in memory.
func (a *Actions) step(p string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.progress == nil || a.states[a.progress.ID] == nil { // none, or a plan: it keeps its own
		return
	}
	e := *a.progress // whoever already read it does not see it change
	e.Step = p
	a.progress, a.states[e.ID] = &e, &e
}

// lastsS: the longest each one usually takes, to say how much the one in progress has left.
var lastsS = map[string]int{"bounce": int(offWait/time.Second) + maxUploadS, "save": 60, "cable_test": 30, "poe_restart": int(offWait/time.Second) + 2, "on": maxLinkS,
	"off": 3, "poe_off": 3, "poe_on": 3, "description": 3, "vlan": 3}

// busy says with what.
func (a *Actions) busy() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.progress
	if e == nil { // from another switch, or it is starting or ending
		e = a.turn.current()
	}
	if e == nil {
		return fault.Conflict("busy", "Another action is in progress: try again shortly").T("error.action.busy")
	}
	what, d := orders.Name(e.Action), map[string]any{"id": e.ID, "action": e.Action, "start": e.Start}
	if e.Port != nil {
		what += " on " + *e.Port
		d["port"] = *e.Port
	}
	if mine := a.c.Key; e.Switch != mine && !(e.Switch == "" && !a.c.other()) { // it is from another switch: say which
		what += " of switch " + cmp.Or(e.Switch, "main")
		d["switch"] = cmp.Or(e.Switch, "switch")
	}
	// it is what it usually takes at most, not a promise: with a slow switch it can take longer, and then no estimate is given
	subtracts := max(e.LastsS, 1) - int(a.now().Sub(e.Start)/time.Second)
	if subtracts <= 0 {
		f := fault.Conflict("busy", "Another action is in progress: %s; it's taking longer than usual", what).T("error.action.too_busy_switch", "action", e.Action).Con(d)
		if e.Port != nil {
			f = f.T("error.action.too_busy", "action", e.Action, "port", *e.Port)
		}
		return f
	}
	d["remainingS"] = subtracts
	f := fault.Conflict("busy", "Another action is in progress: %s; it usually finishes within %d s", what, subtracts).T("error.action.busy_with_switch", "action", e.Action, "remaining", subtracts).Con(d)
	if e.Port != nil {
		f = f.T("error.action.busy_with", "action", e.Action, "port", *e.Port, "remaining", subtracts)
	}
	return f
}

type result struct {
	before, after *string
	ok            bool
	detail        string
	pairs         []texts.Pair // from the cable test
	err           error        // if what is said came from one
	raw           string       // and what it said, for the log
}

func (a *Actions) run(ctx context.Context, v validated) (r result) {
	defer func() {
		if x := recover(); x != nil { // no attempt is left without an outcome
			a.log.Error("action interrupted", "action", v.action, "error", fmt.Sprint(x))
			r = result{detail: "internal error: check the port's status"}
		}
	}()
	r, err := a.do(ctx, v)
	if err != nil {
		r.ok, r.detail, r.err, r.raw = false, public(err), err, err.Error()
	}
	if r.ok {
		r.detail = readable(v.action, r)
	}
	return r
}

func view(s *string) string {
	if s == nil || *s == "" {
		return "(empty)"
	}
	return *s
}

// readable says how a successful action left things.
func readable(action string, r result) string {
	switch {
	case action == "save":
		return "configuration saved"
	case action == "bounce" && view(r.after) == noLink:
		return noLink + ", as before"
	case action == "bounce" || action == "poe_restart":
		return "restarted: " + view(r.after)
	case r.before == nil: // cable_test
		return view(r.after)
	case equal(r.before, r.after):
		return "it already was: " + view(r.after)
	}
	return view(r.before) + " → " + view(r.after)
}

func equal(a, b *string) bool { return a != nil && b != nil && *a == *b }

func (a *Actions) finish(e *orders.State, r result) {
	n := *e
	t := a.now().UTC()
	n.End, n.Before, n.After, n.Detail, n.Phase, n.Texts = &t, r.before, r.after, r.detail, orders.Failed, r.byKey(n.Action)
	if r.raw != r.detail {
		n.Raw = r.raw
	}
	if r.ok {
		n.Phase = orders.Done
	}
	a.mu.Lock()
	if errors.Is(r.err, snmp.ErrNoPermission) {
		a.permission[e.Action] = false // only in memory: once the view is fixed, restarting the executor offers it again
	}
	a.seen = nil // the port changed: what applies now is something else
	a.changes++
	a.mu.Unlock()
	if err := a.remember(&n, true); err != nil { // without disk, the outcome at least stays in memory
		a.log.Error("action journal", "error", err)
		_ = a.remember(&n, false)
	}
}

// State of an action by its id.
func (a *Actions) State(id string) (orders.State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.states[id]; e != nil {
		return *e, nil
	}
	return orders.State{}, fault.NotFound("That action doesn't exist").T("error.action.not_found")
}

func (a *Actions) remember(e *orders.State, write bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if write {
		if err := a.writeJournal(e); err != nil {
			return err
		}
	}
	if a.states[e.ID] == nil {
		a.order = append(a.order, e.ID)
		if len(a.order) > maxStates {
			delete(a.states, a.order[0])
			a.order = a.order[1:]
		}
	}
	a.states[e.ID] = e
	if e.Phase == orders.Done {
		a.permission[e.Action] = true
	}
	return nil
}

// readJournal recovers the latest actions. One left "in progress" was cut off with the service: how it ended is unknown.
func (a *Actions) readJournal() error {
	if a.c.Journal == "" {
		return nil
	}
	f, err := os.Open(a.c.Journal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	l := bufio.NewReader(f)
	for end := false; !end; {
		r, err := l.ReadBytes('\n')
		if end = errors.Is(err, io.EOF); err != nil && !end {
			return err
		}
		a.readLine(bytes.Trim(r, "\x00 \r\n")) // a power cut can leave zeros or a broken line: the rest is valid
	}
	for _, e := range a.states {
		if e.Phase == orders.InProgress {
			a.finish(e, result{detail: "the executor restarted without recording the outcome: check the port's status"})
		}
	}
	a.cut()
	return nil
}

const maxLine = 1 << 20

func (a *Actions) readLine(l []byte) {
	if len(l) == 0 || len(l) > maxLine {
		return
	}
	var r struct {
		orders.State
		Plan *orders.PlanState `json:"plan"`
	}
	if json.Unmarshal(l, &r) != nil {
		return
	}
	if r.Plan != nil && r.Plan.ID != "" {
		_ = a.recordPlan(r.Plan, false)
	} else if r.ID != "" {
		_ = a.remember(&r.State, false)
	}
}

func point(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (a *Actions) stateOf(ctx context.Context, oid string, names map[int64]string) (*string, error) {
	v, err := a.e.Read(ctx, oid)
	if err != nil {
		return nil, err
	}
	return point(names[v.Num]), nil
}

func (a *Actions) do(ctx context.Context, v validated) (r result, err error) {
	if v.action == "save" {
		a.step("saving")
		r.detail, err = saveConfig(ctx, a.e, 1000+rand.IntN(9000), a.wait, 60)
		r.ok = err == nil && r.detail == ""
		return r, err
	}
	// the name is confirmed on the switch right before: never write to an index that is now another port
	name, err := a.e.Read(ctx, nameOid+"."+v.p.ifIndex)
	if err != nil {
		return r, err
	}
	if name.Text != v.p.Name {
		t := fmt.Sprintf("index %s is no longer %s: nothing was touched", v.p.ifIndex, v.p.Name)
		return r, said{fmt.Errorf("%w: %s", errIndex, t), t, texts.T("action.failed.index", "index", v.p.ifIndex, "port", v.p.Name)}
	}
	admin, poe := adminOid+"."+v.p.ifIndex, fmt.Sprintf("%s.1.%d", poeOid, v.p.n)
	switch v.action {
	case "cable_test":
		a.step("measuring")
		ok, text, pp, err := testCable(ctx, a.e, v.p.ifIndex, a.wait, 30)
		if ok {
			return result{after: &text, ok: true, pairs: pp}, err
		}
		return result{detail: text}, err
	case "off":
		return a.setPort(ctx, admin, v.p.ifIndex, 2)
	case "on":
		return a.setPort(ctx, admin, v.p.ifIndex, 1)
	case "poe_off":
		a.step("turningOff")
		return a.set(ctx, poe, 2, poeState)
	case "poe_on":
		a.step("turningOn")
		return a.set(ctx, poe, 1, poeState)
	case "bounce":
		return a.bounce(ctx, admin, v.p.ifIndex)
	case "poe_restart":
		return a.restartPoE(ctx, poe)
	case "description":
		oid := aliasOid + "." + v.p.ifIndex
		return a.writeReadAnd(ctx, oid, v.value, func(x snmp.Value) string { return x.Text }, v.value)
	case "vlan":
		oid := vlanOid + "." + v.p.ifIndex
		return a.writeReadAnd(ctx, oid, v.vlan, func(x snmp.Value) string { return strconv.FormatInt(x.Num, 10) }, strconv.Itoa(v.vlan))
	}
	return r, fmt.Errorf("unknown action: %s", v.action)
}

func (a *Actions) writeReadAnd(ctx context.Context, oid string, value any, text func(snmp.Value) string, want string) (r result, err error) {
	x, err := a.e.Read(ctx, oid)
	if err != nil {
		return r, err
	}
	before := text(x)
	r.before = &before
	if err = a.e.Write(ctx, snmp.Change{OID: oid, Value: value}); err != nil {
		return r, err
	}
	if x, err = a.e.Read(ctx, oid); err != nil {
		return r, said{fmt.Errorf("it was written, but could not be verified: %w", err), "it was written, but could not be verified", texts.T("action.failed.unchecked")}
	}
	after := text(x)
	r.after, r.ok = &after, after == want
	if !r.ok {
		r.detail = "the switch didn't keep the requested value"
	}
	return r, nil
}

func (a *Actions) set(ctx context.Context, oid string, value int, names map[int64]string) (result, error) {
	return a.writeReadAnd(ctx, oid, value, func(x snmp.Value) string { return names[x.Num] }, names[int64(value)])
}

// portState is how it really is: on does not mean with link. Nil if it could not be read.
func (a *Actions) portState(ctx context.Context, admin, idx string) (*string, error) {
	r, err := a.stateOf(ctx, admin, adminState)
	if err != nil || r == nil || *r == "off" {
		return r, err
	}
	v, err := a.e.Read(ctx, operOid+"."+idx)
	switch {
	case err != nil:
		return point("on"), nil // the link is unknown
	case v.Num != 1:
		return point(noLink), nil
	}
	return r, nil
}

// setPort brings up or shuts down. The administrative state is what counts; the link is only waited for a little, to say how it ended.
func (a *Actions) setPort(ctx context.Context, admin, idx string, value int) (result, error) {
	before, err := a.portState(ctx, admin, idx)
	if err != nil {
		return result{}, err
	}
	a.step(map[int]string{1: "turningOn", 2: "turningOff"}[value])
	r, err := a.set(ctx, admin, value, adminState)
	r.before = before
	if err != nil || !r.ok || value != 1 {
		return r, err
	}
	for n := 0; ; n++ {
		x, err := a.portState(ctx, admin, idx)
		if err != nil || x == nil {
			r.after = point("on")
			return r, nil // it was already read as on
		}
		r.after = x
		if r.ok = *x != "off"; !r.ok {
			r.detail = "the switch didn't keep the requested value"
			return r, nil
		}
		if *x == "up" || view(before) != "off" || n == maxLinkS {
			return r, nil
		}
		a.step("waiting_for_link")
		a.wait(ctx, time.Second)
	}
}

func (a *Actions) bounce(ctx context.Context, admin, idx string) (r result, err error) {
	if r.before, err = a.portState(ctx, admin, idx); err != nil {
		return r, err
	}
	if view(r.before) == "off" { // a bounce is not for bringing up what someone shut down on purpose
		r.after, r.detail = r.before, "the port is shut down: use “Bring up”"
		return r, nil
	}
	if err := a.offOnAnd(ctx, admin); err != nil {
		r.after = r.before
		return r, err
	}
	noBefore := view(r.before) == noLink // there is no link to wait for
	for range maxUploadS / 2 {
		if noBefore {
			break
		}
		a.step("waiting_for_link")
		if v, err := a.e.Read(ctx, operOid+"."+idx); err == nil && v.Num == 1 {
			r.after, r.ok = point("up"), true
			return r, nil
		}
		a.wait(ctx, 2*time.Second)
	}
	r.after, err = a.portState(ctx, admin, idx)
	switch {
	case err != nil || r.after == nil:
		r.detail = "unknown status: the switch didn't answer the final read"
	case *r.after == "off":
		r.detail = "it stayed down (administratively down)"
	case *r.after == "up", noBefore && *r.after == noLink:
		r.ok = true
	default:
		r.detail = notReturned
	}
	return r, nil
}

func (a *Actions) restartPoE(ctx context.Context, poe string) (r result, err error) {
	if r.before, err = a.stateOf(ctx, poe, poeState); err != nil {
		return r, err
	}
	if err := a.offOnAnd(ctx, poe); err != nil {
		r.after = r.before
		return r, err
	}
	r.after, err = a.stateOf(ctx, poe, poeState)
	switch {
	case err != nil || r.after == nil:
		r.detail = "unknown status: the switch didn't answer the final read"
	case *r.after != "on":
		r.detail = "PoE stayed off"
	default:
		r.ok = true
	}
	return r, nil
}

// offOnAnd: if the "off" gets no answer, the switch may have applied it anyway; wait and turn it on regardless.
// If the switch says no, or it reads as not turned off, it is an error and it is not reported as done.
func (a *Actions) offOnAnd(ctx context.Context, oid string) error {
	ctx = context.WithoutCancel(ctx) // not even the action's time limit cuts between off and on
	a.step("turningOff")
	err := a.e.Write(ctx, snmp.Change{OID: oid, Value: 2})
	if errors.Is(err, snmp.ErrRejected) {
		return err
	}
	if err != nil {
		a.log.Warn("no answer to \"off\"; turning on anyway", "error", err)
	}
	var bad error
	if v, err := a.e.Read(ctx, oid); err == nil && v.Num != 2 {
		bad = errors.New("the switch didn't shut it down: nothing was restarted")
	}
	a.step("waiting")
	a.wait(ctx, offWait)
	a.step("turningOn")
	for n := range 2 { // one retry; if it fails again, the check tells the real state
		if err := a.e.Write(ctx, snmp.Change{OID: oid, Value: 1}); err == nil {
			break
		}
		if n == 0 {
			a.wait(ctx, time.Second)
		}
	}
	return bad
}

// inDoubt: actions that may not be in the switch's write view, and which object they need.
var inDoubt = map[string]string{"cable_test": "ccdTdrIfAction"}

// limited by the switch's view; nil if it is known to be allowed. With the lock held.
func (a *Actions) limited(action string) *orders.Limited {
	seen := inDoubt[action]
	si, knows := a.permission[action]
	if seen == "" || si {
		return nil
	}
	if knows {
		return &orders.Limited{Action: action, State: "rejected", Reason: fmt.Sprintf("The switch rejected “%s”: %s is missing from its write view", orders.Name(action), seen),
			Texts: texts.Texts{"reason": texts.T("action.limited.rejected", "action", action, "view", seen)}}
	}
	return &orders.Limited{Action: action, State: "unchecked", Reason: fmt.Sprintf("It is not known whether the switch allows “%s”: it needs %s in its write view", orders.Name(action), seen),
		Texts: texts.Texts{"reason": texts.T("action.limited.unchecked", "action", action, "view", seen)}}
}

// notApplicable says why an action is not offered; nil if it is. If the port's state is unknown, nothing is hidden.
func (p port) notApplicable(action string, rule orders.Protected, l *orders.Limited) *orders.NotApplicable {
	no := func(reason string, t texts.Text) *orders.NotApplicable {
		return &orders.NotApplicable{Action: action, Reason: reason, Texts: texts.Texts{"reason": t}}
	}
	poe := strings.HasPrefix(action, "poe_")
	switch {
	case poe && !p.poe:
		return no("This port does not supply power", texts.T("action.not_applicable.no_poe"))
	case slices.Contains(rule.Blocks, action):
		return no("Protected: "+rule.Warning, texts.T("action.not_applicable.protected", "warning", rule.Warning))
	case action == "vlan" && p.trunk:
		return no("It is a trunk: its access VLAN does not apply", texts.T("action.not_applicable.trunk"))
	case l != nil && l.State == "rejected":
		return no("The switch rejected it: "+inDoubt[action]+" is missing from its write view", texts.T("action.not_applicable.rejected", "view", inDoubt[action]))
	case action == "off" && p.admin == 2:
		return no("It is already off", texts.T("action.not_applicable.already_off"))
	case (action == "bounce" || action == "cable_test") && p.admin == 2:
		return no("The port is off", texts.T("action.not_applicable.port_off"))
	case action == "on" && p.admin == 1:
		return no("It is already on", texts.T("action.not_applicable.already_on"))
	case (action == "poe_off" || action == "poe_restart") && p.poeAdmin == 2:
		return no("Power is already off", texts.T("action.not_applicable.poe_already_off"))
	case action == "poe_on" && p.poeAdmin == 1:
		return no("Power is already on", texts.T("action.not_applicable.poe_already_on"))
	}
	return nil
}

// Available says what can be done on each port, not counting the PIN.
func (a *Actions) Available(ctx context.Context) ([]orders.Available, error) {
	v, err := a.viewSeen(ctx)
	if err != nil {
		return nil, err
	}
	prot, err := a.rules(v)
	if err != nil && a.c.other() { // without its list, every port without actions and with the reason
		a.log.Error("protected list", "switch", a.c.Key, "error", err)
		por := orders.NoProtected
		if errors.Is(err, errNoCDP) {
			por = orders.NoCDP
		}
		r := []orders.Available{{Actions: []string{}, NotReason: point(por), Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}}}
		for _, n := range v.order {
			r = append(r, orders.Available{Port: point(n), Actions: []string{}, NotReason: point(por), Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}})
		}
		return r, nil
	}
	if err != nil {
		return nil, noList(err)
	}
	var no *string
	if !a.guard.Active() {
		no = point("No PIN is set on the executor")
	}
	r := []orders.Available{{Actions: []string{"save"}, NotReason: no, Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}}}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range v.order {
		p := v.ports[n]
		rule, inList := prot[n]
		d := orders.Available{Port: &p.Name, Actions: []string{}, Warning: point(rule.Warning), NotReason: no, Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}}
		for _, x := range orders.Actions {
			if x == "save" {
				continue
			}
			l := a.limited(x)
			if m := p.notApplicable(x, rule, l); m != nil {
				d.NotApplicable = append(d.NotApplicable, *m)
			} else {
				d.Actions = append(d.Actions, x)
			}
			if l != nil && (l.State == "rejected" || slices.Contains(d.Actions, x)) {
				d.Limited = append(d.Limited, *l)
			}
		}
		if d.Schedulable = schedulable(p, rule, inList, a.limited); len(d.Schedulable) == 0 {
			d.NotSchedulable = point("Nothing is scheduled on " + n + ": it is protected")
		}
		r = append(r, d)
	}
	return r, nil
}
