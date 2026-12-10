package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // time zone even if the image does not ship it

	hora "tonatiuh/backend/internal/clock"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduler"
)

// Scheduled changes. Here the permission given with the PIN is stored, never the PIN. The core keeps the schedule; this service only runs
// something if the permission exists, it sees for itself that it is time, and that occasion has not been used.
const (
	maxPermissions = 20
	hourMargin     = 5 * time.Minute
)

// warningOnly: the only thing scheduled on a port with a warning, because it restores itself.
var warningOnly = []string{"bounce", "poe_restart"}

type permissions struct {
	mu      sync.Mutex
	l       []orders.Permission
	sync    func() bool // nil: the system's
	failure error       // the file cannot be understood: nothing is run or scheduled
}

func (a *Actions) permissionsPath() string {
	if a.c.Journal == "" {
		return ""
	}
	if a.c.other() { // each switch its own
		return filepath.Join(filepath.Dir(a.c.Journal), "scheduled-"+a.c.Key+".json")
	}
	return filepath.Join(filepath.Dir(a.c.Journal), "scheduledChanges.json")
}

func (a *Actions) readPermissions() error {
	d, err := os.ReadFile(a.permissionsPath())
	if errors.Is(err, os.ErrNotExist) || a.permissionsPath() == "" {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(d, &a.perm.l)
	}
	for i, p := range a.perm.l {
		if !ids.Valid(p.ID) || slices.ContainsFunc(a.perm.l[:i], func(o orders.Permission) bool { return o.ID == p.ID }) {
			err = errors.Join(err, fmt.Errorf("repeated permission or missing id: %q", p.ID))
		}
	}
	if err != nil { // damaged does not take the rest down: it stays without scheduled changes until someone looks at it
		a.perm.l, a.perm.failure = nil, err
		a.log.Error("scheduledChanges", "error", err)
		return nil
	}
	a.revoke()
	return nil
}

// revoke the ones given with another PIN. Forever: going back to the old PIN does not revive them.
func (a *Actions) revoke() {
	l, change := slices.Clone(a.perm.l), false
	for i := range l {
		if h := a.guard.Fingerprint(); h != "" && l[i].Fingerprint != h && !l[i].Revoked {
			l[i].Revoked, change = true, true
		}
	}
	if !change {
		return
	}
	if err := a.savePermissions(l); err != nil { // it is compared again when its time comes
		a.log.Error("scheduledChanges", "error", err)
	}
}

// save all of them at once, or none. With the lock held.
func (a *Actions) savePermissions(l []orders.Permission) error {
	if a.perm.failure != nil {
		return a.perm.failure
	}
	rpath := a.permissionsPath()
	if rpath == "" {
		return errors.New("nowhere to save")
	}
	j, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(rpath), ".scheduled-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), rpath)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if d, err := os.Open(filepath.Dir(rpath)); err == nil { // so the rename also survives a power cut
		_ = errors.Join(d.Sync(), d.Close())
	}
	a.perm.l = l
	return nil
}

func noSave(err error) error {
	return fault.NotAvailable("executor", "The action couldn't be recorded: nothing was done").T("error.executor.not_recorded").Con(map[string]any{"reason": "journal"})
}

func (a *Actions) goodHour() bool {
	if a.perm.sync != nil {
		return a.perm.sync()
	}
	return hora.Synced()
}

func noClock() error {
	return fault.Conflict("clock", "The server clock cannot be trusted yet: try later").T("error.scheduled_change.clock")
}

// schedulable on a port: by what it is, not by how it is now.
func schedulable(p port, rule orders.Protected, inList bool, limited func(string) *orders.Limited) []string {
	r := []string{}
	if slices.Contains(noTemplates, p.Name) || len(rule.Blocks) > 0 || len(rule.VPNBlocks) > 0 {
		return r
	}
	for _, x := range orders.Actions {
		l := limited(x)
		switch {
		case x == "save", strings.HasPrefix(x, "poe_") && !p.poe, x == "vlan" && p.trunk, l != nil && l.State == "rejected":
		case inList && !slices.Contains(warningOnly, x):
		default:
			r = append(r, x)
		}
	}
	return r
}

func notSchedulable(p string) error {
	return fault.Forbidden("port", "Nothing is scheduled on %s: it is protected", p).T("error.scheduled_change.port", "port", p)
}

// canScheduled says whether that port and action can be scheduled, and what would run.
func (a *Actions) canScheduled(ctx context.Context, p orders.Permission) (v validated, rule orders.Protected, inList bool, err error) {
	v, err = a.validate(ctx, orders.Action{Action: p.Action, Port: &p.Port, Value: p.Value, Origin: p.Origin, Confirmed: true})
	if err != nil {
		return v, rule, inList, err
	}
	vis, err := a.viewSeen(ctx)
	if err != nil {
		return v, rule, inList, err
	}
	prot, err := a.rules(vis)
	if err != nil {
		return v, rule, inList, noList(err)
	}
	rule, inList = prot[p.Port]
	a.mu.Lock()
	l := schedulable(v.p, rule, inList, a.limited)
	a.mu.Unlock()
	if !slices.Contains(l, p.Action) {
		return v, rule, inList, notSchedulable(p.Port)
	}
	return v, rule, inList, nil
}

// Allow grants the permission, with the PIN.
func (a *Actions) Allow(ctx context.Context, o orders.NewPermission) (orders.Permission, error) {
	p := o.Permission
	z, err := time.LoadLocation(p.Timezone)
	if !ids.Valid(p.ID) || err != nil || p.Who == "" {
		return p, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	if !p.When.Valid() {
		return p, fault.Invalid("when", "The date or the days are missing").T("error.scheduled_change.when")
	}
	if !a.goodHour() {
		return p, fault.NotAvailable("clock", "The server clock cannot be trusted yet: try later").T("error.scheduled_change.clock")
	}
	now := a.now().UTC()
	sig, there := p.When.Next(now, z)
	if !there {
		return p, fault.Invalid("when", "That time has already passed").T("error.scheduled_change.past")
	}
	if sig.Sub(now) > scheduler.MaxDays*24*time.Hour {
		return p, fault.Invalid("when", "At most %d days ahead", scheduler.MaxDays).T("error.scheduled_change.far", "n", scheduler.MaxDays)
	}
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return p, err
	}
	if rule.Warning != "" && !p.Confirmed {
		return p, fault.ConfirmMissing("%s", rule.Warning).T("error.action.confirm", "warning", rule.Warning)
	}
	if p.Description, err = a.value(ctx, v.p, "description"); err != nil {
		return p, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	if err := a.guard.Verify(o.PIN); err != nil {
		return p, err
	}
	p.Created, p.Last, p.InList, p.Warning, p.Fingerprint, p.Revoked = now, time.Time{}, inList, rule.Warning, a.guard.Fingerprint(), false
	if p.Switch = ""; a.c.other() {
		p.Switch = a.c.Key
	}
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	live := 0
	for _, x := range a.perm.l {
		if x.Revoked && x.ID != p.ID {
			continue
		}
		live++
		if x.ID == p.ID || x.Action == p.Action && x.Port == p.Port && x.When.Same(p.When) && textOf(x.Value) == textOf(p.Value) {
			return p, fault.Conflict("same", "There is already one like it").T("error.scheduled_change.same")
		}
	}
	if live >= maxPermissions {
		return p, fault.Conflict("limit", "There are already %d active: cancel one", maxPermissions).T("error.scheduled_change.limit", "n", maxPermissions)
	}
	if err := a.savePermissions(append(slices.Clone(a.perm.l), p)); err != nil {
		a.log.Error("scheduledChanges", "error", err)
		return p, noSave(err)
	}
	p.Fingerprint = ""
	return p, nil
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Permissions lists the permissions there are.
func (a *Actions) Permissions() []orders.Permission {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	l := append([]orders.Permission{}, a.perm.l...)
	for i := range l {
		l[i].Revoked, l[i].Fingerprint = l[i].Revoked || l[i].Fingerprint != a.guard.Fingerprint(), ""
	}
	return l
}

// Remove a permission. If it is no longer there, it does not run either: not an error.
func (a *Actions) Remove(id string) error {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	if err := a.savePermissions(slices.DeleteFunc(slices.Clone(a.perm.l), func(p orders.Permission) bool { return p.ID == id })); err != nil {
		a.log.Error("scheduledChanges", "error", err)
		return noSave(err)
	}
	return nil
}

// use the occasion: it is recorded before trying it, so it never runs twice.
func (a *Actions) spend(id string, o orders.Occasion) (orders.Permission, error) {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	i := slices.IndexFunc(a.perm.l, func(p orders.Permission) bool { return p.ID == id })
	if i < 0 {
		return orders.Permission{}, fault.NotFound("That scheduled change does not exist").T("error.scheduled_change.not_found")
	}
	p, now := a.perm.l[i], a.now()
	z, err := time.LoadLocation(p.Timezone)
	if err != nil || !a.goodHour() || now.Sub(o.Due).Abs() > hourMargin || !p.When.Touches(o.Due, z) || !o.Due.After(p.Created) {
		return p, noClock()
	}
	if !o.Due.After(p.Last) {
		return p, fault.Conflict("spent", "It already ended or was cancelled").T("error.scheduled_change.finished")
	}
	l := slices.Clone(a.perm.l)
	if l[i].Last = o.Due.UTC(); p.When.Type == "once" {
		l = slices.Delete(l, i, i+1)
	}
	if err := a.savePermissions(l); err != nil {
		a.log.Error("scheduledChanges", "error", err)
		return p, noSave(err)
	}
	return p, nil
}

// RunPermission at its time. Everything is validated again; what does not pass is not repeated: the occasion is already used.
func (a *Actions) RunPermission(ctx context.Context, id string, o orders.Occasion) (orders.State, error) {
	var nothing orders.State
	if !ids.Valid(o.ID) {
		return nothing, fault.Invalid("id", "Action ID missing").T("error.action.missing_id")
	}
	p, err := a.spend(id, o)
	if err != nil {
		return nothing, err
	}
	if !a.guard.Active() {
		return nothing, fault.NotAvailable("executor", "No PIN is set on the executor: actions are disabled").T("error.executor.no_pin").Con(map[string]any{"reason": "no_pin"})
	}
	if p.Revoked || p.Fingerprint != a.guard.Fingerprint() {
		return nothing, fault.Conflict("change", "The PIN changed: cancel it and schedule it again").T("scheduled_change.skipped.pin_change")
	}
	a.mu.Lock()
	a.seen = nil // at its time, what was seen before does not count
	a.mu.Unlock()
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return nothing, err
	}
	if inList != p.InList || rule.Warning != p.Warning { // it is not what was accepted when scheduling
		return nothing, fault.Conflict("change", "The notice on %s changed: schedule it again", p.Port).T("scheduled_change.skipped.warning", "port", p.Port)
	}
	if err := a.sameIndex(ctx, v.p); errors.Is(err, errIndex) {
		return nothing, fault.Conflict("change", "%s is no longer the one that was scheduled: its description changed", p.Port).T("scheduled_change.skipped.change", "port", p.Port)
	} else if err != nil {
		return nothing, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	today, err := a.value(ctx, v.p, "description")
	if err != nil {
		return nothing, fault.Device("The switch isn't responding: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	if today != p.Description && (p.Action != "description" || today != v.value) { // its own from last week does not count as a change
		return nothing, fault.Conflict("change", "%s is no longer the one that was scheduled: its description changed", p.Port).T("scheduled_change.skipped.change", "port", p.Port)
	}
	a.mu.Lock()
	l := a.limited(p.Action)
	a.mu.Unlock()
	if n := v.p.notApplicable(p.Action, orders.Protected{}, l); n != nil {
		f := fault.Conflict("not_applicable", "%s", n.Reason).T("action.not_applicable.already_off")
		t := n.Texts["reason"]
		f.Text = &t
		return nothing, f
	}
	e, err := a.launch(ctx, o.ID, v)
	if err != nil {
		return nothing, err
	}
	a.log.Info("cambio programado", "id", id, "action", p.Action, "port", p.Port, "who", p.Who, "due", fmt.Sprint(o.Due))
	return e, nil
}
