package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

func TestSchedule(t *testing.T) {
	b := newBench(t)
	c := map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}
	p := b.withPIN("POST", "/scheduledChanges", c)
	for role, k := range map[string]int{"viewer": 403, "wall": 403} {
		q := p
		q.role = role
		if w := b.ask(q); w.Code != k {
			t.Error(role, w.Code)
		}
	}
	bad := p
	bad.cab = map[string]string{"X-Pin": "000000"}
	b.ej.pins = 0
	if w := b.ask(bad); w.Code != 401 || b.ej.pins != 1 { // one attempt does not count twice
		t.Error(w.Code, b.ej.pins)
	}
	var x api.ScheduledChange
	b.ej.pins = 0
	if w := b.ask(p); w.Code != 201 || b.ej.pins != 1 || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !x.Active || x.Next == nil || x.Next.Weekday() != time.Monday || x.Who != "admin" || x.WhyNot != nil || x.Last != nil || x.Timezone != "UTC" {
		t.Errorf("%+v", x)
	}
	var l api.ScheduledChanges200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/scheduledChanges", role: "viewer"}, &l)
	if len(l.Data) != 1 || l.Max != 20 {
		t.Errorf("%+v", l)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/scheduledChanges", role: "wall"}); w.Code != 403 {
		t.Error("the wall sees it", w.Code)
	}
	if k, r := b.sessionHow("viewer", "DELETE", "/scheduledChanges/"+x.Id.String(), nil); k != 403 {
		t.Error(k, r)
	}
	if k, r := b.sessionHow("admin", "DELETE", "/scheduledChanges/"+x.Id.String(), nil); k != 204 {
		t.Error(k, r)
	}
	if k, r := b.sessionHow("admin", "DELETE", "/scheduledChanges/"+x.Id.String(), nil); k != 409 {
		t.Error(k, r)
	}
	b.good(req{method: "GET", rpath: "/api/v1/scheduledChanges", role: "admin"}, &l)
	if d := l.Data[0]; d.Active || d.Cancelled == nil || d.Next != nil {
		t.Errorf("%+v", d)
	}
}

func TestSimulateScheduled(t *testing.T) {
	b := newBench(t)
	var r api.SimulateScheduledChange200JSONResponse
	u := "/api/v1/scheduledChanges/simulate?port=Gi0/9&hour=04:00&"
	b.good(req{method: "GET", rpath: u + "action=bounce&type=weekly&days=monday,thursday", role: "admin"}, &r)
	if len(r.Next) != 5 || r.WhyNot != nil || r.Warning != nil {
		t.Errorf("%+v", r)
	}
	b.good(req{method: "GET", rpath: u + "action=vlan&type=weekly&days=monday", role: "admin"}, &r)
	if r.WhyNot == nil || r.Texts == nil {
		t.Errorf("%+v", r)
	}
	for q, k := range map[string]int{
		u + "action=bounce&type=weekly&days=monday,monday":                                              400,
		u + "action=bounce&type=weekly":                                                                 400,
		u + "action=bounce&type=once&date=2020-01-01":                                                   400,
		u + "action=bounce&type=once&date=2099-01-01":                                                   400,
		u + "action=save&type=weekly&days=monday":                                                       400,
		"/api/v1/scheduledChanges/simulate?port=Gi9/9&hour=04:00&action=bounce&type=weekly&days=monday": 404,
	} {
		if w := b.ask(req{method: "GET", rpath: q, role: "admin"}); w.Code != k {
			t.Error(q, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "GET", rpath: u + "action=bounce&type=weekly&days=monday", role: "viewer"}); w.Code != 403 {
		t.Error(w.Code)
	}
	b.ej.mu.Lock()
	defer b.ej.mu.Unlock()
	if s := strings.Join(b.ej.requested, " "); strings.Contains(s, "/permissions") {
		t.Error("simulate asked for something", s)
	}
}

func TestRunsAndHealthOfScheduled(t *testing.T) {
	b := newBench(t)
	p := scheduled.Scheduled{ID: "0197a000-0000-7000-8000-000000000031", Action: "bounce", Port: "Gi0/9", When: scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"monday"}}, Timezone: "UTC", Who: "admin", Active: true, Created: time.Now().UTC()}
	for i := range 5 {
		p.Runs = append(p.Runs, scheduled.Run{N: 5 - i, Due: time.Now().UTC().AddDate(0, 0, -i), Result: scheduled.UnknownDid, Reason: "Tonatiuh was not running at that time", Texts: texts.Texts{"reason": texts.T("scheduled_change.skipped.off")}})
	}
	j, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.op.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES (?,?)", "scheduled_change "+p.ID, string(j))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var v []time.Time
	u := "/api/v1/scheduledChanges/" + p.ID + "/runs?limit=2"
	for c := ""; ; {
		var r api.ScheduledChangeRuns200JSONResponse
		b.good(req{method: "GET", rpath: u + c, role: "viewer"}, &r)
		for _, x := range r.Data {
			v = append(v, x.Due)
		}
		if r.Next == nil {
			break
		}
		c = "&cursor=" + *r.Next
	}
	if len(v) != 5 || !slices.IsSortedFunc(v, func(a, b time.Time) int { return b.Compare(a) }) {
		t.Error(v)
	}
	esta := func() bool {
		l, err := b.s.scheduledFindings(ctx)
		return err == nil && len(l) == 1 && l[0].Texts["what"].Key == "finding.scheduled_change.what"
	}
	if !esta() {
		t.Error("it is not in Health")
	}
	b.passes(8 * 24 * time.Hour)
	if esta() {
		t.Error("still in Health after 8 days")
	}
}

func TestActionWallWithoutScheduled(t *testing.T) {
	b := newBench(t)
	e := orders.State{ID: "0197a000-0000-7000-8000-000000000051", Action: "bounce", Phase: orders.InProgress, Scheduled: "0197a000-0000-7000-8000-000000000052"}
	if b.s.Action(e).ScheduledChange == nil || b.s.WallAction(e).ScheduledChange != nil {
		t.Error("the wall sees the scheduled change, or the others don't")
	}
}

// When the executor would no longer run it, the list says so.
func TestReasonNotWithoutPermission(t *testing.T) {
	b := newBench(t)
	var x api.ScheduledChange
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), &x)
	if err := b.s.Scheduler.Review(ctx); err != nil { // the fake executor keeps no permissions
		t.Fatal(err)
	}
	var l api.ScheduledChanges200JSONResponse
	b.good(req{method: "GET", rpath: prefix + "/scheduledChanges", role: "admin"}, &l)
	if d := l.Data[0]; d.WhyNot == nil || (*d.Texts)["whyNot"].Key != "scheduled_change.skipped.permission" {
		t.Errorf("%+v", d)
	}
}
