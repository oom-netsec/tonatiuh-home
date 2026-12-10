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

// D3. Con un plan sin cerrar no se pone otro, hasta deshacerlo, regresarlo o darlo por bueno.
func TestWithoutCloseNotSetsOther(t *testing.T) {
	for _, how := range []string{orders.Done, orders.Failed, orders.Review} {
		b := newBench(t)
		b.withPorts(true)
		b.backup()
		b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
			allRemains(p, e)
			if how != orders.Done {
				e.Phase, e.Detail, e.Texts = how, "se cortó a la mitad: revisa el puerto", texts.Texts{"detail": texts.T("planState.review.cut")}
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
		rpath := "/network/planes/" + e.Id.String() + "/accept"
		bad := b.withPIN("POST", rpath, nil)
		bad.cab["X-Pin"] = "000000"
		if w := b.ask(bad); w.Code != 401 {
			t.Error(w.Code)
		}
		if _, k, _ := b.apply(10); k != 409 {
			t.Error("un PIN malo lo cerró")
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
			p := b.withPIN("POST", "/network/planes/"+e.Id.String()+"/"+x, map[string]any{"confirmed": true, "anyway": true})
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
			t.Error("sin rastro")
		}
		if _, k, _ := b.apply(10); k != 202 {
			t.Error("cerrado y no deja", k)
		}
	}
}

// M1. Al deshacer se espera a lo que hay ahora, no a lo que había; y lo que cambia decide cuánto.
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
	b.good(b.withPIN("POST", "/network/planes/"+e.Id.String()+"/undo", map[string]any{"confirmed": true}), nil)
	if v := b.ej.plan.Neighbor; v == nil || v.Name != "NORTE" || b.ej.plan.NeighborS != 300 {
		t.Fatalf("%+v", b.ej.plan)
	}
}

// D7. Un renglón que no se conoce se nombra, tapado.
func TestUnknownCappedLine(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n ip ospf message-digest-key 1 md5 muysecreta\n", 1)
	b.backup()
	w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/simulacro?template=ap&description=x", role: "admin"})
	if w.Code != 403 || code(w) != "not_recognized" || strings.Contains(w.Body.String(), "muysecreta") {
		t.Error(w.Code, w.Body)
	}
	w = b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates", role: "viewer"})
	if strings.Contains(w.Body.String(), "muysecreta") || !strings.Contains(w.Body.String(), "no reconozco") {
		t.Error(w.Body)
	}
}

// M1. Aplicar pide el simulacro leído en vivo, y de hace poco.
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
		t.Error("una huella que no salió de leer", k, c)
	}
	b.passes(fingerprintLasts + time.Minute)
	b.live("free", 1, true, 0)
	if k, c := applies(*m.Fingerprint); k != 409 || c != "no_config" {
		t.Error("leído hace mucho", k, c)
	}
	m = b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	b.s.dryRuns.m = nil // el núcleo se reinició
	if k, c := applies(*m.Fingerprint); k != 409 || c != "no_config" {
		t.Error(k, c)
	}
	if b.ej.plan.ID != "" {
		t.Error("llegó al ejecutor")
	}
	m = b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	if k, _ := applies(*m.Fingerprint); k != 202 {
		t.Error(k)
	}
}

// En «revisar» no se deshace: se regresa, y solo lo que se hizo o no se sabe; lo que nunca se intentó, no.
func TestInReviewDoneReturns(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		if p.Part == orders.RevertPart {
			e.Phase = orders.Undone
			return
		}
		e.Phase, e.Detail, e.Texts = orders.Review, "se cortó a la mitad: revisa el puerto", texts.Texts{"detail": texts.T("planState.review.cut")}
		e.Done[1].State, e.Done[2].State, e.Writes = orders.UnknownKnows, orders.Pending, e.Writes[:1]
	}
	e, _, _ := b.apply(10)
	q := b.plan(e.Id.String())
	if !strings.Contains(results(q), "description=outcome") || !strings.Contains(results(q), "vlan=unknown") || !strings.Contains(results(q), "poe=pending") {
		t.Fatal(results(q))
	}
	if w := b.ask(b.withPIN("POST", "/network/planes/"+e.Id.String()+"/undo", map[string]any{"confirmed": true})); w.Code != 409 || slices.Contains(q.Can, "undo") || !slices.Contains(q.Can, "revert") {
		t.Error(w.Code, q.Can)
	}
	// B2. Lo que no se sabe cuenta como posible cambio, y queda en la bitácora
	if si, err := b.s.Actions.NoSave(ctx); err != nil || !si {
		t.Error("sin guardar", si, err)
	}
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}, &bit)
	if !slices.ContainsFunc(bit.Data, func(a api.AuditEntry) bool {
		return a.What == "action: vlan" && !a.Ok && strings.Contains(a.Detail, "no se sabe")
	}) || slices.ContainsFunc(bit.Data, func(a api.AuditEntry) bool { return a.What == "action: poe_off" }) {
		t.Error("auditLog")
	}
	b.good(b.withPIN("POST", "/network/planes/"+e.Id.String()+"/revert", map[string]any{"confirmed": true}), nil)
	var l []string
	for _, c := range b.ej.plan.Changes {
		l = append(l, c.Action)
	}
	if strings.Join(l, " ") != "descripcion vlan" {
		t.Error(l)
	}
	b.plan(e.Id.String())
}
