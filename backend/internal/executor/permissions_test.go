package executor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/snmp"
)

// withClock: the bench at 2026-12-01 18:00 UTC, with the clock synced.
func withClock(t *testing.T) *bench {
	b := newBench(t)
	b.clock.t = time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	b.a.perm.sync = func() bool { return true }
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/8":{"blocks":["vlan"]},"Gi0/7":{"blocks":["off"]},"Gi0/9":{"warning":"AP de la sala"},"Gi0/16":{"blocks":["vlan"]}}`), 0o600)
	return b
}

// tomorrow at 4:00 house time is 10:00 UTC.
func permission(action, port string) orders.NewPermission {
	return orders.NewPermission{PIN: pin, Permission: orders.Permission{ID: ids.New(), Action: action, Port: port, When: scheduler.When{Type: "once", Date: "2026-12-02", Hour: "15:30"}, Timezone: "Asia/Kolkata", Who: "jefe", Origin: lan}}
}

var fourWings = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func (b *bench) runPermission(id string, due time.Time) (orders.State, error) {
	b.t.Helper()
	o := orders.Occasion{ID: ids.New(), Due: due}
	if _, err := b.a.RunPermission(ctx, id, o); err != nil {
		return orders.State{}, err
	}
	b.a.Wait()
	return b.a.State(o.ID)
}

func TestAllow(t *testing.T) {
	b := withClock(t)
	for name, c := range map[string]struct {
		f    func(*orders.NewPermission)
		http int
	}{
		"Gi0/8":             {f: func(p *orders.NewPermission) { p.Port, p.Confirmed = "Gi0/8", true }, http: 403},
		"Gi0/7":             {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/7", "poe_on", true }, http: 403},
		"something blocked": {f: func(p *orders.NewPermission) { p.Port = "Gi0/16" }, http: 403},
		"warning: off":      {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "off", true }, http: 403},
		"warning: vlan":     {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "description", true }, http: 403},
		"unread warning":    {f: func(p *orders.NewPermission) { p.Port = "Gi0/9" }, http: 428},
		"save":              {f: func(p *orders.NewPermission) { p.Action = "save" }, http: 400},
		"does not exist":    {f: func(p *orders.NewPermission) { p.Action = "plan" }, http: 400},
		"wrong PIN":         {f: func(p *orders.NewPermission) { p.PIN = "000000" }, http: 401},
		"already past":      {f: func(p *orders.NewPermission) { p.When.Date = "2026-12-01"; p.When.Hour = "12:00" }, http: 400},
		"too far":           {f: func(p *orders.NewPermission) { p.When.Date = "2028-01-01" }, http: 400},
		"no hour":           {f: func(p *orders.NewPermission) { p.When.Hour = "" }, http: 400},
		"timezone":          {f: func(p *orders.NewPermission) { p.Timezone = "Marte/Olimpo" }, http: 400},
		"from outside":      {f: func(p *orders.NewPermission) { p.Origin = "203.0.113.9" }, http: 403},
		"missing VLAN":      {f: func(p *orders.NewPermission) { p.Action, p.Value = "vlan", text("77") }, http: 400},
		"no clock":          {f: func(p *orders.NewPermission) { b.a.perm.sync = func() bool { return false } }, http: 503},
	} {
		b.a.perm.sync = func() bool { return true }
		p := permission("bounce", "Gi0/5")
		c.f(&p)
		if _, err := b.a.Allow(ctx, p); code(err) != c.http {
			t.Error(name, err)
		}
	}
	if l := b.a.Permissions(); len(l) != 0 || len(b.ag.Writes()) != 0 {
		t.Fatal(l)
	}
	b.a.perm.sync = func() bool { return true }
	p := permission("bounce", "Gi0/9")
	p.Confirmed = true
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.ID = ids.New()
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.From(err).Code != "same" {
		t.Error(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "scheduledChanges.json"))
	if i, _ := os.Stat(filepath.Join(b.dir, "scheduledChanges.json")); strings.Contains(string(d), pin) || i.Mode().Perm() != 0o600 {
		t.Error("the PIN was stored, or the file mode is wrong", i.Mode())
	}
	for n := 1; n < maxPermissions; n++ {
		p := permission("bounce", "Gi0/5")
		p.When.Hour = fmt.Sprintf("05:%02d", n)
		if _, err := b.a.Allow(ctx, p); err != nil {
			t.Fatal(n, err)
		}
	}
	p = permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.From(err).Code != "limit" {
		t.Error(err)
	}
	b.restart()
	if len(b.a.Permissions()) != maxPermissions {
		t.Error("they do not survive a restart")
	}
}

func TestRunPermission(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	sin := func(what string, due time.Time, http int) {
		t.Helper()
		if _, err := b.runPermission(p.ID, due); code(err) != http || len(b.ag.Writes()) != 0 {
			t.Fatal(what, err, b.ag.Writes())
		}
	}
	sin("before its time", fourWings, 409)
	b.clock.t = fourWings.Add(-hourMargin - time.Second)
	sin("not yet", fourWings, 409)
	b.clock.t = fourWings.Add(hourMargin + time.Second)
	sin("already past", fourWings, 409)
	b.clock.t = fourWings.Add(2 * time.Second)
	sin("at another time", fourWings.Add(time.Second), 409)
	b.a.perm.sync = func() bool { return false }
	sin("no trustworthy clock", fourWings, 409)
	b.a.perm.sync = func() bool { return true }
	if _, err := b.runPermission(ids.New(), fourWings); code(err) != 404 {
		t.Fatal("no permission", err)
	}
	if e, err := b.runPermission(p.ID, fourWings); err != nil || e.Phase != orders.Done || e.Action != "bounce" {
		t.Fatal(e, err)
	}
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 404 || len(b.en(adminOid+"."+idx(5))) != 2 {
		t.Fatal("it ran twice", err)
	}
}

// Weekly: each occasion once, even if the service restarts or the clock goes back.
func TestWeeklyRun(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	p.When = scheduler.When{Type: "weekly", Hour: "15:30", Days: []string{"wednesday"}}
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	for week := range 2 {
		touches := fourWings.AddDate(0, 0, 7*week)
		b.clock.t = touches.Add(time.Second)
		if e, err := b.runPermission(p.ID, touches); err != nil || e.Phase != orders.Done {
			t.Fatal(e, err)
		}
		b.restart()
		b.a.perm.sync = func() bool { return true }
		if _, err := b.runPermission(p.ID, touches); code(err) != 409 {
			t.Fatal("again after a restart", err)
		}
	}
	b.clock.t = fourWings.Add(time.Second) // the clock went back a week
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || len(b.en(adminOid+"."+idx(5))) != 4 {
		t.Fatal("the clock went back and it repeated it", err)
	}
	if err := b.a.Remove(p.ID); err != nil || len(b.a.Permissions()) != 0 {
		t.Fatal(err)
	}
	if err := b.a.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
}

// At its time everything is validated again, and the occasion is used anyway.
func TestRevalidatesToHour(t *testing.T) {
	for name, c := range map[string]struct {
		action  string
		passes  func(*bench)
		http    int
		keyName string
	}{
		"now protected": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"blocks":["vlan"],"warning":"x"}}`), 0o600)
		}, http: 403, keyName: "error.scheduled_change.port"},
		"now with a warning": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"warning":"AP"}}`), 0o600)
		}, http: 409, keyName: "scheduled_change.skipped.warning"},
		"now on the list": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{}}`), 0o600)
		}, http: 409, keyName: "scheduled_change.skipped.warning"},
		"other PIN":           {action: "bounce", passes: func(b *bench) { b.otherPIN() }, http: 409, keyName: "scheduled_change.skipped.pin_change"},
		"index changes":       {action: "bounce", passes: func(b *bench) { b.a.e = otherName{b.a.e, nameOid + "." + idx(5)} }, http: 409, keyName: "scheduled_change.skipped.change"},
		"foreign description": {action: "description", passes: func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "someone else changed it") }, http: 409, keyName: "scheduled_change.skipped.change"},
		"damaged list":        {action: "bounce", passes: func(b *bench) { os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{`), 0o600) }, http: 503, keyName: "error.executor.protected"},
		"other description":   {action: "bounce", passes: func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "TV") }, http: 409, keyName: "scheduled_change.skipped.change"},
		"other index":         {action: "bounce", passes: func(b *bench) { b.ag.Set(nameOid+"."+idx(5), "Gi0/6") }, http: 400, keyName: "error.action.port_not_found"},
		"already off":         {action: "off", passes: func(b *bench) { b.ag.Set(adminOid+"."+idx(5), 2) }, http: 409, keyName: "action.not_applicable.already_off"},
		"no longer powered":   {action: "poe_off", passes: func(b *bench) { b.ag.Set(poeOid+".1.5", 2) }, http: 409, keyName: "action.not_applicable.poe_already_off"},
		"now a trunk":         {action: "vlan", passes: func(b *bench) { b.ag.Set(modeOid+"."+idx(5), 1) }, http: 400, keyName: "error.action.trunk"},
		"no PIN":              {action: "bounce", passes: func(b *bench) { b.a.guard.hash = nil }, http: 503, keyName: "error.executor.no_pin"},
		"silent switch":       {action: "bounce", passes: func(b *bench) { b.ag.Mute(true) }, http: 502, keyName: "error.switch.not_answering"},
		"another action runs": {action: "bounce", passes: func(b *bench) { b.a.turn.Lock() }, http: 409, keyName: "error.action.busy"},
	} {
		t.Run(name, func(t *testing.T) {
			b := withClock(t)
			p := permission(c.action, "Gi0/5")
			if c.action == "vlan" {
				p.Value = text("10")
			} else if c.action == "description" {
				p.Value = text("new")
			}
			if _, err := b.a.Allow(ctx, p); err != nil {
				t.Fatal(err)
			}
			b.clock.t = fourWings.Add(time.Second)
			if _, err := b.a.Available(ctx); err != nil { // what was just seen does not count either
				t.Fatal(err)
			}
			c.passes(b)
			if _, err := b.runPermission(p.ID, fourWings); code(err) != c.http || fault.From(err).Text.Key != c.keyName {
				t.Fatal(err)
			}
			b.ag.Mute(false)
			if len(b.ag.Writes()) != 0 || len(b.a.Permissions()) != 0 {
				t.Fatal("it wrote, or it can be repeated", b.ag.Writes(), b.a.Permissions())
			}
		})
	}
}

// If using it cannot be recorded, it does not run; and a damaged file neither runs nor loses anything.
func TestPermissionsInDisk(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	b.clock.t = fourWings
	b.a.c.Journal = filepath.Join(b.dir, "no", "room")
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 503 || len(b.ag.Writes()) != 0 || len(b.a.Permissions()) != 1 {
		t.Fatal(err)
	}
	rpath := filepath.Join(b.dir, "scheduledChanges.json")
	os.WriteFile(rpath, []byte(`[{"id":`), 0o600)
	b.restart()
	b.a.perm.sync = func() bool { return true }
	b.clock.t = fourWings.Add(-time.Hour)
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); code(err) != 503 || fault.From(err).Text.Key != "error.executor.not_recorded" {
		t.Fatal(err)
	}
	if err := b.a.Remove(p.ID); code(err) != 503 {
		t.Fatal(err)
	}
	b.clock.t = fourWings
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 404 {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(rpath); string(d) != `[{"id":` {
		t.Error("overwrote the damaged file")
	}
	b.good(req{action: "description", value: text("x")}) // the rest goes on
}

func TestSchedulableByPort(t *testing.T) {
	b := withClock(t)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/8":{"blocks":["vlan"]},"Gi0/7":{"blocks":["off"]},"Gi0/9":{"warning":"AP de la sala"},"Gi0/16":{"blocks":["vlan"]}}`), 0o600)
	d, err := b.a.Available(ctx)
	if err != nil {
		t.Fatal(err)
	}
	de := map[string]string{}
	for _, x := range d {
		if x.Port != nil {
			de[*x.Port] = strings.Join(x.Schedulable, " ")
			if (x.NotSchedulable == nil) != (len(x.Schedulable) > 0) {
				t.Error(*x.Port)
			}
		}
	}
	all := slices.DeleteFunc(slices.Clone(orders.Actions), func(a string) bool { return a == "save" })
	for p, want := range map[string]string{"Gi0/8": "", "Gi0/7": "", "Gi0/16": "", "Gi0/9": "bounce poe_restart", "Gi0/5": strings.Join(all, " ")} {
		if de[p] != want {
			t.Errorf("%s: %q", p, de[p])
		}
	}
	b.ag.Set(adminOid+"."+idx(5), 2) // off today: maybe not tomorrow
	b.clock.passes(2 * currentSeen)
	if d, _ = b.a.Available(ctx); !slices.Contains(d[1].Schedulable, "off") {
		t.Error(d[1])
	}
}

// otherName: the index changes port right after the list is read.
type otherName struct {
	device
	oid string
}

func (o otherName) Read(ctx context.Context, oid string) (snmp.Value, error) {
	v, err := o.device.Read(ctx, oid)
	if oid == o.oid {
		v.Text = "Gi0/6"
	}
	return v, err
}

// otherPIN: the same file, with another salt.
func (b *bench) otherPIN() {
	h, err := hashWith("739164", []byte("fedcba9876543210"), 1000)
	if err != nil {
		b.t.Fatal(err)
	}
	rpath := filepath.Join(b.dir, "other.env")
	if err := os.WriteFile(rpath, []byte("PIN_HASH="+h+"\n"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	b.a.guard = NewGuard(rpath, b.clock.now)
}

func TestChangePinRevokes(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	r, err := b.a.Allow(ctx, p)
	if err != nil || r.Fingerprint != "" || r.Revoked {
		t.Fatal(r, err)
	}
	before := b.a.guard
	b.otherPIN()
	if l := b.a.Permissions(); !l[0].Revoked || l[0].Fingerprint != "" {
		t.Fatal(l)
	}
	b.a.perm.mu.Lock()
	b.a.revoke() // what it does at startup
	b.a.perm.mu.Unlock()
	b.a.guard = before // going back to the old one does not revive it
	b.clock.t = fourWings
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || fault.From(err).Text.Key != "scheduled_change.skipped.pin_change" || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
	// a revoked one does not get in the new one's way
	b = withClock(t)
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	b.a.perm.l[0].Revoked = true
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	// starting with another PIN, they are revoked on disk
	b.a.perm.l[1].Fingerprint = "other"
	if err := b.a.savePermissions(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if !b.a.perm.l[1].Revoked {
		t.Fatal("not revoked at startup")
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "scheduledChanges.json")); strings.Count(string(d), `"revoked":true`) != 2 {
		t.Fatal(string(d))
	}
	// a file with the same id twice is not used
	b.a.perm.l[1].ID = b.a.perm.l[0].ID
	if err := b.a.savePermissions(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if b.a.perm.failure == nil || len(b.a.Permissions()) != 0 {
		t.Fatal("repeated ids")
	}
}

// What the executor sets is not up to the requester, and an id is not used twice.
func TestPermissionWithoutTraps(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	p.Created, p.Last, p.InList, p.Warning, p.Fingerprint, p.Description = time.Time{}, fourWings.AddDate(-1, 0, 0), true, "x", "y", "z"
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	if x := b.a.perm.l[0]; !x.Created.Equal(b.clock.t) || !x.Last.IsZero() || x.InList || x.Warning != "" || x.Fingerprint != b.a.guard.Fingerprint() || x.Description == "z" {
		t.Fatalf("%+v", x)
	}
	p.When.Hour = "05:00"
	if _, err := b.a.Allow(ctx, p); code(err) != 409 {
		t.Fatal("the same id", err)
	}
	// an occasion before the permission was given is not its own, even within the margin
	q := permission("bounce", "Gi0/5")
	q.When = scheduler.When{Type: "weekly", Hour: "15:30", Days: []string{"wednesday"}}
	b.clock.t = fourWings.Add(time.Minute)
	if _, err := b.a.Allow(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.runPermission(q.ID, fourWings); code(err) != 409 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
	// blocked only from the VPN: not that either
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"vpnBlocks":["off"]}}`), 0o600)
	q = permission("bounce", "Gi0/5")
	q.When.Date = "2026-12-05"
	if _, err := b.a.Allow(ctx, q); code(err) != 403 {
		t.Fatal(err)
	}
}

// Accepted warning: if it is the same it runs; if it changed, it does not.
func TestAcceptedWarning(t *testing.T) {
	for _, c := range []struct {
		after string
		runs  bool
	}{{after: `{"Gi0/9":{"warning":"AP de la sala"}}`, runs: true}, {after: `{"Gi0/9":{"warning":"AP y cámaras"}}`, runs: false}, {after: `{"Gi0/9":{}}`, runs: false}, {after: `{}`, runs: false}} {
		b := withClock(t)
		p := permission("bounce", "Gi0/9")
		p.Confirmed = true
		if _, err := b.a.Allow(ctx, p); err != nil {
			t.Fatal(err)
		}
		b.clock.t = fourWings
		os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(c.after), 0o600)
		e, err := b.runPermission(p.ID, fourWings)
		if c.runs && (err != nil || e.Phase != orders.Done) || !c.runs && (code(err) != 409 || len(b.ag.Writes()) != 0) {
			t.Error(c.after, e, err)
		}
	}
	b := withClock(t) // on the list, without a warning: the same as with one, without "I understand"
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{}}`), 0o600)
	if _, err := b.a.Allow(ctx, permission("off", "Gi0/5")); code(err) != 403 {
		t.Error(err)
	}
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Error(err)
	}
}

// The weekly description does not get in its own way.
func TestWeeklyDescription(t *testing.T) {
	b := withClock(t)
	p := permission("description", "Gi0/5")
	p.Value = text("at night")
	p.When = scheduler.When{Type: "weekly", Hour: "15:30", Days: []string{"wednesday"}}
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	for week := range 2 {
		touches := fourWings.AddDate(0, 0, 7*week)
		b.clock.t = touches
		if e, err := b.runPermission(p.ID, touches); err != nil || e.Phase != orders.Done {
			t.Fatal(week, e, err)
		}
	}
}

// The requester no longer waits: nothing is started.
func TestWithoutNobodyThatWaitsNotThrows(t *testing.T) {
	b := withClock(t)
	c, end := context.WithCancel(ctx)
	end()
	if _, err := b.a.launch(c, ids.New(), validated{action: "bounce"}); code(err) != 503 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
}
