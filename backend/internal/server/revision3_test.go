package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

func (b *bench) apply(vlan int) (api.PlanState, int, string) {
	b.t.Helper()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": vlan, "fingerprint": *m.Fingerprint, "confirmed": true}))
	var e api.PlanState
	if w.Code == 202 {
		passJSON(b.t, w.Body.Bytes(), &e)
	}
	return e, w.Code, code(w)
}

// D3. With an unclosed plan no other is started, until it is undone, reverted or accepted.
func TestWithoutCloseNotSetsOther(t *testing.T) {
	for _, how := range []string{orders.Done, orders.Failed, orders.Review} {
		b := newBench(t)
		b.withPorts(true)
		b.backup()
		b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
			allRemains(p, e)
			if how != orders.Done {
				e.Phase, e.Detail, e.Texts = how, "it was cut off halfway: check the port", texts.Texts{"detail": texts.T("plan_state.review.cut")}
				e.Done[1].State = orders.UnknownKnows
			}
		}
		e, k, _ := b.apply(10)
		if k != 202 {
			t.Fatal(k)
		}
		q := b.plan(e.Id.String())
		if string(q.Phase) != how {
			t.Fatalf("%+v", q)
		}
		if _, k, c := b.apply(10); k != 409 || c != "not_closed" {
			t.Error(how, k, c)
		}
		rpath := "/network/plans/" + e.Id.String() + "/accept"
		bad := b.withPIN("POST", rpath, nil)
		bad.cab["X-Pin"] = "000000"
		if w := b.ask(bad); w.Code != 401 {
			t.Error(w.Code)
		}
		if _, k, _ := b.apply(10); k != 409 {
			t.Error("a bad PIN closed it")
		}
		if w := b.ask(req{method: "POST", rpath: "/api/v1" + rpath, role: "viewer", cab: map[string]string{"X-Pin": pin}}); w.Code != 403 {
			t.Error(w.Code)
		}
		n := len(b.ej.plan.Changes)
		b.good(b.withPIN("POST", rpath, nil), &q)
		if q.Closed == nil || len(q.Can) != 0 || len(b.ej.plan.Changes) != n {
			t.Errorf("%+v", q)
		}
		for _, x := range []string{"undo", "revert", "on", "accept"} {
			p := b.withPIN("POST", "/network/plans/"+e.Id.String()+"/"+x, map[string]any{"confirmed": true, "anyway": true})
			if x == "accept" {
				p.body = nil
			} else if x != "on" {
				p.body = map[string]any{"confirmed": true}
			}
			if w := b.ask(p); w.Code != 409 {
				t.Error(x, w.Code, w.Body)
			}
		}
		var bit struct{ Data []api.AuditEntry }
		b.good(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}, &bit)
		if !slices.ContainsFunc(bit.Data, func(a api.AuditEntry) bool { return a.What == "plan: accept" && a.Ok }) {
			t.Error("no trace")
		}
		if _, k, _ := b.apply(10); k != 202 {
			t.Error("closed and still blocks", k)
		}
	}
}

// M1. Undoing waits for what is there now, not what was there; and what changes decides how long.
func TestUndoRecalculatesWait(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	b.ej.ends = allRemains
	e, _, _ := b.apply(10)
	if b.ej.plan.Neighbor != nil || b.ej.plan.NeighborS != 0 {
		t.Fatalf("%+v", b.ej.plan)
	}
	b.plan(e.Id.String())
	b.ninePort(withAP)
	b.good(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/undo", map[string]any{"confirmed": true}), nil)
	if v := b.ej.plan.Neighbor; v == nil || v.Name != "NORTE" || b.ej.plan.NeighborS != 300 {
		t.Fatalf("%+v", b.ej.plan)
	}
}

// D7. An unknown line is named, masked.
func TestUnknownCappedLine(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n ip ospf message-digest-key 1 md5 muysecreta\n", 1)
	b.backup()
	w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/dryRun?template=ap&description=x", role: "admin"})
	if w.Code != 403 || code(w) != "not_recognized" || strings.Contains(w.Body.String(), "muysecreta") {
		t.Error(w.Code, w.Body)
	}
	w = b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates", role: "viewer"})
	if strings.Contains(w.Body.String(), "muysecreta") || !strings.Contains(w.Body.String(), "do not recognize") {
		t.Error(w.Body)
	}
}

// M1. Applying needs a dry run read live, and recent.
func TestApplyAsksLive(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	applies := func(fingerprint string) (int, string) {
		w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": fingerprint, "confirmed": true}))
		return w.Code, code(w)
	}
	if k, c := applies(strings.Repeat("a", 64)); k != 409 || c != "no_config" {
		t.Error("a fingerprint that didn't come from reading", k, c)
	}
	b.passes(fingerprintLasts + time.Minute)
	b.live("free", 1, true, 0)
	if k, c := applies(*m.Fingerprint); k != 409 || c != "no_config" {
		t.Error("read long ago", k, c)
	}
	m = b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	b.s.dryRuns.m = nil // the core restarted
	if k, c := applies(*m.Fingerprint); k != 409 || c != "no_config" {
		t.Error(k, c)
	}
	if b.ej.plan.ID != "" {
		t.Error("it reached the executor")
	}
	m = b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	if k, _ := applies(*m.Fingerprint); k != 202 {
		t.Error(k)
	}
}

// In "review" there is no undo: it is reverted, and only what was done or is unknown; never what wasn't attempted.
func TestInReviewDoneReturns(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		if p.Part == orders.RevertPart {
			e.Phase = orders.Undone
			return
		}
		e.Phase, e.Detail, e.Texts = orders.Review, "it was cut off halfway: check the port", texts.Texts{"detail": texts.T("plan_state.review.cut")}
		e.Done[1].State, e.Done[2].State, e.Writes = orders.UnknownKnows, orders.Pending, e.Writes[:1]
	}
	e, _, _ := b.apply(10)
	q := b.plan(e.Id.String())
	if !strings.Contains(results(q), "description=outcome") || !strings.Contains(results(q), "vlan=unknown") || !strings.Contains(results(q), "poe=pending") {
		t.Fatal(results(q))
	}
	if w := b.ask(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/undo", map[string]any{"confirmed": true})); w.Code != 409 || slices.Contains(q.Can, "undo") || !slices.Contains(q.Can, "revert") {
		t.Error(w.Code, q.Can)
	}
	// B2. What is unknown counts as a possible change, and stays in the audit log
	if si, err := b.s.Actions.NoSave(ctx); err != nil || !si {
		t.Error("unsaved", si, err)
	}
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}, &bit)
	if !slices.ContainsFunc(bit.Data, func(a api.AuditEntry) bool {
		return a.What == "action: vlan" && !a.Ok && strings.Contains(a.Detail, "is unknown")
	}) || slices.ContainsFunc(bit.Data, func(a api.AuditEntry) bool { return a.What == "action: poe_off" }) {
		t.Error("auditLog")
	}
	b.good(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/revert", map[string]any{"confirmed": true}), nil)
	var l []string
	for _, c := range b.ej.plan.Changes {
		l = append(l, c.Action)
	}
	if strings.Join(l, " ") != "description vlan" {
		t.Error(l)
	}
	b.plan(e.Id.String())
}
