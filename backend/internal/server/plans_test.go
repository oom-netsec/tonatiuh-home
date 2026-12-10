package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
)

const head = "version 15.2\nhostname SW\n"

// withPorts: Gi0/5 with an AP, Gi0/9 a PC port turned off and Gi0/8 with something on VLAN 1.
func (b *bench) withPorts(off bool) (config *string) {
	b.t.Helper()
	c := head + "interface GigabitEthernet0/5\n description AP\ninterface GigabitEthernet0/8\n description TV\ninterface GigabitEthernet0/9\n description libre\n shutdown\n!\nend\n"
	source := map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return []byte(c), nil }}
	b.s.Backups = backups.New(b.t.TempDir(), b.op, b.bit, b.now, slog.New(slog.DiscardHandler), source, source)
	b.live("libre", 1, off, 0)
	return &c
}

func (b *bench) live(description string, vlan int, off bool, ago time.Duration) {
	b.t.Helper()
	one := 1
	est := map[bool]string{true: "off", false: "up"}[off]
	d := reading.SwitchData{VLANs: []int{1, 10}, ARP: map[string]string{}, Ports: []reading.Port{
		{Port: "Gi0/11", N: 11, State: "up", VLAN: &one, MACs: []reading.MACPort{}},
		{Port: "Gi0/5", N: 5, Description: "AP", State: "up", VLAN: &one, PoE: &reading.PoE{State: "delivering"}, Neighbor: &reading.PortNeighbor{Name: "NORTE"}, MACs: []reading.MACPort{}},
		{Port: "Gi0/8", N: 8, Description: "TV", State: "up", VLAN: &one, MACs: []reading.MACPort{{MAC: mac(60)}}},
		{Port: "Gi0/9", N: 9, Description: description, State: est, VLAN: &vlan, PoE: &reading.PoE{State: "searching"}, MACs: []reading.MACPort{}},
		{Port: "Gi0/10", N: 10, Description: "trunk", State: "up", Trunk: true, MACs: []reading.MACPort{}}}}
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) passes(d time.Duration) { b.mu.Lock(); b.skew += d; b.mu.Unlock() }

func (b *bench) backup() {
	b.t.Helper()
	b.good(req{method: "POST", rpath: "/api/v1/backups/switch", role: "admin"}, nil)
}

func (b *bench) dryRun(port, q string) (r api.DryRun) {
	b.t.Helper()
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/" + strings.ReplaceAll(port, "/", "%2F") + "/dryRun?" + q, role: "admin"}, &r)
	return r
}

func allRemains(p orders.Plan, e *orders.PlanState) {
	e.Phase, e.Detail, e.Texts, e.Step = orders.Done, "it matches the dry run", texts.Texts{"detail": texts.T("plan_state.done")}, ""
	for _, c := range p.Changes {
		v := orders.Target(c.Action, c.Value)
		e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: c.Si, Want: v, State: orders.Remained, When: time.Now()})
		e.Writes = append(e.Writes, orders.PlanWrite{Action: c.Action, Before: c.Si, After: v, OK: true, When: time.Now()})
	}
}

func (b *bench) withPIN(method, rpath string, body any) req {
	return req{method: method, rpath: "/api/v1" + rpath, role: "admin", body: body, cab: map[string]string{"X-Pin": pin}}
}

// plan waits until the plan ends.
func (b *bench) plan(id string) (p api.PlanState) {
	b.t.Helper()
	for range 100 {
		b.good(req{method: "GET", rpath: "/api/v1/network/plans/" + id, role: "viewer"}, &p)
		if p.Phase != "in_progress" {
			return p
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.t.Fatal("never ends")
	return p
}

func results(p api.PlanState) string {
	var l []string
	for _, r := range p.Lines {
		l = append(l, r.Id+"="+string(r.Result))
	}
	return strings.Join(l, " ")
}

func TestTemplatesPort(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	de := func(port string) string {
		var r api.PortTemplates200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/" + strings.ReplaceAll(port, "/", "%2F") + "/templates", role: "viewer"}, &r)
		var l []string
		for _, p := range r.Templates {
			l = append(l, string(p.Id)+":"+o(p.WhyNot, "yes"))
		}
		return strings.Join(l, " | ")
	}
	for port, want := range map[string]string{
		"Gi0/11": "ap:Templates are not applied on this port | pc:Templates are not applied on this port",
		"Gi0/8":  "ap:This port does not supply power | pc:yes",
		"Gi0/9":  "ap:yes | pc:yes",
		"Gi0/10": "ap:This port does not supply power | pc:It is a trunk: its access VLAN does not apply",
	} {
		if x := de(port); x != want {
			t.Error(port, x)
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates", role: "wall"}); w.Code != 403 {
		t.Error("the wall", w.Code)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F77/templates", role: "admin"}); w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestDryRunOfPort(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	rpath := "/api/v1/network/switch/ports/Gi0%2F9/dryRun?template=pc&description=PC+Oficina&vlan=10"
	if w := b.ask(req{method: "GET", rpath: rpath, role: "admin"}); w.Code != 409 || code(w) != "no_config" {
		t.Fatal(w.Code, w.Body)
	}
	if w := b.ask(req{method: "GET", rpath: rpath + "&read=true", role: "viewer"}); w.Code != 403 {
		t.Fatal("a viewer asked the switch", w.Code)
	}
	b.backup()
	if x := b.dryRun("Gi0/9", "template=pc&description=PC+Oficina&vlan=10&read=false"); x.Fingerprint != nil || x.Origin != "backup" || x.Backup == nil {
		t.Fatalf("with a backup it is only a look: %+v", x)
	}
	m := b.dryRun("Gi0/9", "template=pc&description=PC+Oficina&vlan=10&read=true")
	if m.Fingerprint == nil || m.Origin != "now" || m.Cuts || m.Neighbor != nil || len(m.Lines) != 9 || m.Copy[1] != "interface GigabitEthernet0/9" || len(m.Copy) != 8 {
		t.Fatalf("%+v", m)
	}
	if x := b.dryRun("Gi0/9", "template=pc&description=PC+Oficina&vlan=10&read=true"); *x.Fingerprint != *m.Fingerprint {
		t.Error("the fingerprint changes on its own")
	}
	if x := b.dryRun("Gi0/9", "template=pc&description=Otra&vlan=10&read=true"); *x.Fingerprint == *m.Fingerprint {
		t.Error("the fingerprint ignores the description")
	}
	*c = strings.Replace(*c, " shutdown", " switchport mode access\n shutdown", 1)
	if x := b.dryRun("Gi0/9", "template=pc&description=PC+Oficina&vlan=10&read=true"); x.Origin != "now" || x.Backup != nil || len(x.Copy) != 7 || *x.Fingerprint == *m.Fingerprint {
		t.Fatalf("%+v", x)
	}
	// a live AP: "power inline static" may cut it, so it waits longer
	if x := b.dryRun("Gi0/5", "template=ap&description=AP&read=true"); !x.Cuts || x.WaitS != 300 || x.Neighbor == nil || x.Neighbor.Name != "NORTE" || !slices.Contains(x.Notices, "It may cut power to whatever is connected: on this switch it is not known") {
		t.Fatalf("%+v", x)
	}
	if x := b.dryRun("Gi0/8", "template=pc&description=TV&vlan=1&read=true"); x.Cuts || x.Neighbor.Type != "mac" {
		t.Fatalf("%+v", x)
	}
	for q, want := range map[string]int{"Gi0%2F11/dryRun?template=pc": 403, "Gi0%2F13/dryRun?template=ap": 403, "Gi0%2F10/dryRun?template=pc": 403, "Gi0%2F9/dryRun?template=pc&vlan=77": 400, "Gi0%2F9/dryRun?template=pc&description=%C3%B1": 400, "Gi0%2F77/dryRun?template=pc": 404} {
		if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/" + q, role: "admin"}); w.Code != want {
			t.Error(q, w.Code, w.Body)
		}
	}
}

func TestPlanInteger(t *testing.T) {
	b := newBench(t)
	b.ej.ends = allRemains
	c := b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC+Oficina&vlan=10&read=true")
	body := map[string]any{"template": "pc", "description": "PC Oficina", "vlan": 10, "fingerprint": *m.Fingerprint}
	rpath := "/network/switch/ports/Gi0%2F9/plan"

	bad := map[string]any{"template": "pc", "description": "PC Oficina", "vlan": 1, "fingerprint": *m.Fingerprint}
	if w := b.ask(b.withPIN("POST", rpath, bad)); w.Code != 409 || code(w) != "change" {
		t.Fatal("a VLAN other than the approved one", w.Code, w.Body)
	}
	p := b.withPIN("POST", rpath, body)
	p.cab["X-Pin"] = "000000"
	if w := b.ask(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	var e api.PlanState
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates", role: "admin"}, nil)
	if x, err := b.s.Actions.PlanOf(ctx, "Gi0/9"); err != nil || x != nil {
		t.Fatal("a bad PIN leaves no plan", x, err)
	}
	b.good(b.withPIN("POST", rpath, body), &e)
	if e.Phase != "in_progress" || len(b.ej.plan.Changes) != 3 || *b.ej.plan.Changes[1].Value != "10" || b.ej.plan.Changes[1].Si != "1" || b.ej.plan.Changes[2].Si != "on" {
		t.Fatalf("%+v %+v", e, b.ej.plan)
	}
	q := b.plan(e.Id.String())
	if q.Phase != "done" || results(q) != "description=outcome mode=pending vlan=outcome negotiate=pending poe=outcome storm=pending portfast=pending bpduguard=pending on=pending" || q.Detail != "done; verify what you pasted and turn it on" || !slices.Equal(q.Can, []api.PlanStateCan{"check", "undo", "acceptPlan"}) {
		t.Fatalf("%+v %s", q, results(q))
	}
	if w := b.ask(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/on", map[string]any{})); w.Code != 409 {
		t.Fatal("turned on without verifying", w.Code)
	}
	// pastes all but one
	pasted := " description PC Oficina\n switchport mode access\n switchport access vlan 10\n switchport nonegotiate\n power inline never\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n"
	before := *c
	*c = strings.Replace(before, " description libre\n", pasted, 1)
	check := req{method: "POST", rpath: "/api/v1/network/plans/" + e.Id.String() + "/check", role: "admin"}
	b.good(check, &q)
	if results(q) != "description=outcome mode=outcome vlan=outcome negotiate=outcome poe=outcome storm=outcome portfast=outcome bpduguard=missing on=pending" || !slices.Equal(q.Copy, []string{"configure terminal", "interface GigabitEthernet0/9", "spanning-tree bpduguard enable", "end"}) || slices.Contains(q.Can, "on") {
		t.Fatalf("%+v %s", q, results(q))
	}
	*c = strings.Replace(before, " description libre\n", pasted+" spanning-tree bpduguard enable\n", 1) // right away: what was read a moment ago is no use
	b.good(check, &q)
	if !slices.Contains(q.Can, "on") || len(q.Copy) != 0 {
		t.Fatalf("%+v %s", q, results(q))
	}
	b.good(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/on", map[string]any{}), nil)
	if q = b.plan(e.Id.String()); q.Detail != "it matches the dry run" || !strings.HasSuffix(results(q), "on=outcome") || b.ej.plan.Changes[0].Action != "on" || b.ej.plan.Neighbor != nil {
		t.Fatalf("%+v %s", q, results(q))
	}
	if si, err := b.s.Actions.NoSave(ctx); err != nil || !si {
		t.Error("what was written counts as unsaved", err)
	}
	// undo: last to first
	b.live("PC Oficina", 10, false, 0)
	b.good(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/undo", map[string]any{"confirmed": true}), nil)
	q = b.plan(e.Id.String())
	if !q.Start.After(e.Start) {
		t.Error("the start is the first run's", e.Start, q.Start)
	}
	var l []string
	for _, x := range b.ej.plan.Changes {
		l = append(l, x.Action+" "+o(x.Value, "-")+" was "+x.Si)
	}
	if q.Phase != "undone" || strings.Join(l, ", ") != "off - was on, poe_on - was off, vlan 1 was 10, description libre was PC Oficina" || len(q.Can) != 1 {
		t.Fatalf("%+v %v", q, l)
	}
	// everything is in the audit log
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}, &bit)
	account := map[string]int{}
	for _, a := range bit.Data {
		account[fmt.Sprint(a.What, a.Ok)]++
	}
	if account["plan: applytrue"] != 2 || account["plan: applyfalse"] != 1 || account["action: vlantrue"] != 2 || account["plan: enabletrue"] != 2 || account["plan: undotrue"] != 2 {
		t.Error(account)
	}
}

func TestPlanThatUndid(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		e.Phase, e.Detail, e.Texts, e.Raw = orders.Undone, "PC did not come back in 120 s: everything was undone", texts.Texts{"detail": texts.T("plan_state.undone.neighbor", "neighbor", "PC", "n", 120)}, "crudo 192.0.2.1"
		for i := range e.Done {
			e.Done[i].State = orders.Returned
		}
	}
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	body := map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint}
	if w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", body)); w.Code != 428 {
		t.Fatal("it cuts and didn't ask for “I understand”", w.Code)
	}
	body["confirmed"] = true
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", body), &e)
	q := b.plan(e.Id.String())
	if q.Phase != "undone" || !strings.HasPrefix(results(q), "description=undone") || slices.Contains(q.Can, "undo") {
		t.Fatalf("%+v", q)
	}
	w := b.ask(req{method: "GET", rpath: "/api/v1/network/plans/" + e.Id.String(), role: "viewer"})
	if strings.Contains(w.Body.String(), "raw") {
		t.Error("the raw text leaked")
	}
	// Audit 0.3 N2: the audit log gives the wall and the viewer only the clean part; what the device said is for the admin.
	b.s.Actions.Wait()
	if s := b.ask(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}).Body.String(); !strings.Contains(s, "crudo 192.0.2.1") {
		t.Errorf("the admin sees it all: %.500s", s)
	}
	for _, role := range []string{"viewer", "wall"} {
		if s := b.ask(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: role}).Body.String(); strings.Contains(s, "crudo 192.0.2.1") || !strings.Contains(s, "PC did not come back in 120 s") {
			t.Errorf("%s: %.800s", role, s)
		}
	}
}

// If it couldn't be reverted: each line says what is known, with honest reasons, and it can be retried.
func TestPlanWithoutRevertRetries(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	b.ej.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		if p.Part == orders.RevertPart {
			e.Phase = orders.Undone
			for i := range e.Done {
				e.Done[i].State = orders.Returned
			}
			return
		}
		e.Phase, e.Detail, e.Texts = orders.Failed, "“VLAN” could not be undone: check the port", texts.Texts{"detail": texts.T("plan_state.failed", "action", "vlan")}
		e.Done[0].State, e.Done[1].State, e.Done[2].State = orders.Returned, orders.UnknownKnows, orders.NotApplied
	}
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint}), &e)
	q := b.plan(e.Id.String())
	if q.Phase != "failed" || !strings.Contains(results(q), "description=undone") || !strings.Contains(results(q), "vlan=unknown") || !strings.Contains(results(q), "poe=not_applied") || !slices.Contains(q.Can, "revert") {
		t.Fatalf("%+v %s", q, results(q))
	}
	for _, n := range q.Cannot {
		if n.What == "on" && n.Reason != "Undo it or accept it first" {
			t.Error(n)
		}
	}
	rpath := "/network/plans/" + e.Id.String() + "/revert"
	if w := b.ask(b.withPIN("POST", rpath, map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
	b.good(b.withPIN("POST", rpath, map[string]any{"confirmed": true}), nil)
	q = b.plan(e.Id.String())
	if l := b.ej.plan.Changes; b.ej.plan.Part != orders.RevertPart || len(l) != 1 || l[0].Action != "vlan" || l[0].Si != "1" || *l[0].Value != "10" {
		t.Fatalf("%+v", b.ej.plan)
	}
	if q.Phase != "undone" || !strings.Contains(results(q), "vlan=undone") || slices.Contains(q.Can, "undo") {
		t.Fatalf("%+v %s", q, results(q))
	}
}

// While it runs: the home summary carries it, and the wall gets it without what is written.
func TestPlanInCover(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=SECRETA&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "SECRETA", "fingerprint": *m.Fingerprint}), &e)
	view := func(role string) (api.Summary, string) {
		w := b.ask(req{method: "GET", rpath: "/api/v1/home", role: role})
		var r api.Summary
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, _ := view("viewer"); r.Plan == nil || len(r.Plan.Lines) != 9 || r.Action != nil {
		t.Fatalf("%+v", r.Plan)
	}
	if r, c := view("wall"); r.Plan == nil || len(r.Plan.Lines) != 0 || strings.Contains(c, "SECRETA") {
		t.Fatalf("%+v", r.Plan)
	}
	if w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "SECRETA", "fingerprint": *m.Fingerprint})); w.Code != 409 || code(w) != "busy" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/network/plans/" + e.Id.String() + "/check", role: "admin"}); w.Code != 409 {
		t.Error(w.Code)
	}
	b.ej.mu.Lock()
	b.ej.ends = allRemains
	b.ej.mu.Unlock()
	b.plan(e.Id.String())
	b.s.Actions.Wait()
	if r, _ := view("viewer"); r.Plan != nil {
		t.Error("still on the home summary")
	}
}

// All to paste: nothing to send, but the PIN is asked for and the plan can be verified.
func TestPlanOnlyForPaste(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	m := b.dryRun("Gi0/5", "template=ap&description=AP&read=true")
	p := b.withPIN("POST", "/network/switch/ports/Gi0%2F5/plan", map[string]any{"template": "ap", "description": "AP", "fingerprint": *m.Fingerprint, "confirmed": true})
	p.cab["X-Pin"] = "000000"
	if w := b.ask(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	p.cab["X-Pin"] = pin
	var e api.PlanState
	b.good(p, &e)
	if e.Phase != "done" || b.ej.plan.ID != "" || !slices.Equal(e.Can, []api.PlanStateCan{"check", "acceptPlan"}) || e.Detail != "done; verify what you pasted" {
		t.Fatalf("%+v", e)
	}
}

// Read live and without a backup: that dry run is applied while it is remembered.
func TestPlanReadOfInLive(t *testing.T) {
	b := newBench(t)
	b.ej.ends = allRemains
	b.withPorts(true)
	m := b.dryRun("Gi0/9", "template=pc&description=PC&read=true")
	body := map[string]any{"template": "pc", "description": "PC", "fingerprint": *m.Fingerprint}
	b.passes(fingerprintLasts + time.Minute)
	b.live("libre", 1, true, 0)
	if w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", body)); w.Code != 409 {
		t.Fatal("an old dry run", w.Code)
	}
	b.live("libre", 1, true, 0)
	m = b.dryRun("Gi0/9", "template=pc&description=PC&read=true")
	body["fingerprint"] = *m.Fingerprint
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", body), &e)
	b.plan(e.Id.String())
	b.live("otra", 1, true, 0)
	b.passes(records + time.Minute)
	b.live("otra", 1, true, 0)
	if w := b.ask(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/undo", map[string]any{"confirmed": true})); w.Code != 409 || !strings.Contains(w.Body.String(), "changed after that plan") {
		t.Fatal("the port already changed", w.Code, w.Body)
	}
}
