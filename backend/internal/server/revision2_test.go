package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
)

// ninePort changes only Gi0/9 in the snapshot.
func (b *bench) ninePort(changes func(*reading.Port)) {
	b.t.Helper()
	d := *b.v.Snapshot().Switch
	d.Ports = append([]reading.Port{}, d.Ports...)
	for i := range d.Ports {
		if d.Ports[i].Port == "Gi0/9" {
			changes(&d.Ports[i])
		}
	}
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
		b.t.Fatal(err)
	}
}

func withAP(p *reading.Port) { p.State, p.Neighbor = "up", &reading.PortNeighbor{Name: "NORTE"} }

func passJSON(t *testing.T, j []byte, x any) {
	t.Helper()
	if err := json.Unmarshal(j, x); err != nil {
		t.Fatal(err)
	}
}

// 1. What is behind the port changed after the dry run read live: the old one isn't applied.
func TestAppearedSomethingAfterDryRun(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.ninePort(func(p *reading.Port) { p.State = "down" })
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	b.ninePort(withAP)
	for _, si := range []bool{false, true} {
		w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint, "confirmed": si}))
		if w.Code != 409 || code(w) != "change" {
			t.Errorf("confirmed %v: %d %s", si, w.Code, w.Body)
		}
	}
	if b.ej.plan.ID != "" {
		t.Error("it reached the executor")
	}
}

// 2. What is pasted and came from an old backup doesn't count as verified; and verifying expires.
func TestOnRequiresCheckOfTruth(t *testing.T) {
	b := newBench(t)
	b.ej.ends = allRemains
	c := b.withPorts(true)
	pasted := " description libre\n switchport mode access\n switchport nonegotiate\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n spanning-tree bpduguard enable\n"
	*c = strings.Replace(*c, " description libre\n", pasted, 1)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint}), &e)
	q := b.plan(e.Id.String())
	if !strings.Contains(results(q), "mode=pending") {
		t.Error("a backup doesn't verify:", results(q))
	}
	on := b.withPIN("POST", "/network/plans/"+e.Id.String()+"/on", map[string]any{})
	if w := b.ask(on); w.Code != 409 || code(w) != "missing_check" {
		t.Error("turned on without verifying", w.Code)
	}
	*c = strings.Replace(*c, " description libre\n", " description PC\n switchport access vlan 10\n power inline never\n", 1)
	check := req{method: "POST", rpath: "/api/v1/network/plans/" + e.Id.String() + "/check", role: "admin"}
	b.good(check, &q)
	if !strings.Contains(strings.Join(can(q), " "), "on") {
		t.Fatal(results(q))
	}
	b.passes(11 * time.Minute)
	if w := b.ask(on); w.Code != 409 || code(w) != "missing_check" {
		t.Error("what was verified a while ago is no use", w.Code)
	}
	b.good(check, nil)
	b.good(on, nil)
	b.plan(e.Id.String())
}

func can(q api.PlanState) (l []string) {
	for _, x := range q.Can {
		l = append(l, string(x))
	}
	return l
}

// 3. An "all to paste" one doesn't step on the one running.
func TestPlanForPasteNotOverwritesToThatRuns(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint, "confirmed": true}), &e)
	m = b.dryRun("Gi0/9", "template=ap&description=free&read=true")
	if w := b.ask(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "ap", "description": "free", "fingerprint": *m.Fingerprint, "confirmed": true})); w.Code != 409 || code(w) != "busy" {
		t.Error(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	b.ej.ends = allRemains
	b.ej.mu.Unlock()
	if q := b.plan(e.Id.String()); q.Template != "pc" || !strings.Contains(strings.Join(can(q), " "), "undo") {
		t.Errorf("%+v", q)
	}
}

// 10. A trunk by configuration, even if it doesn't look like one while off.
func TestConfiguredTrunkNotCarriesTemplateOfPc(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n switchport mode trunk\n", 1)
	b.backup()
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/dryRun?template=pc&description=PC", role: "admin"}); w.Code != 403 || code(w) != "not_recognized" || !strings.Contains(w.Body.String(), "switchport mode trunk") {
		t.Error(w.Code, w.Body)
	}
	var r api.PortTemplates200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates", role: "admin"}, &r)
	if r.Templates[1].WhyNot == nil {
		t.Error("offered on a trunk")
	}
}

// 8. Silencing a community doesn't silence one added later.
func TestBoundSilenceToLines(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(false)
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community una RO\n", 1)
	b.backup()
	rpath := "/api/v1/operations/audit/switch/S1/silence"
	b.good(req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"reason": "la usa el NAS"}}, nil)
	mute := func() bool {
		var r api.Audit200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/operations/audit", role: "admin"}, &r)
		for _, h := range r[0].Findings {
			if h.Id == "S1" {
				return h.Silenced != nil
			}
		}
		t.Fatal("no S1")
		return false
	}
	if !mute() {
		t.Fatal("not silenced")
	}
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community otra RW\n", 1)
	b.passes(time.Minute)
	b.backup()
	if mute() {
		t.Error("a new community was born silenced")
	}
}

// Minor: undoing what cuts asks for "I understand".
func TestUndoAsksUnderstood(t *testing.T) {
	b := newBench(t)
	b.ej.ends = allRemains
	b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint}), &e)
	b.plan(e.Id.String())
	if w := b.ask(b.withPIN("POST", "/network/plans/"+e.Id.String()+"/undo", map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
}

// Minor: a description that couldn't be restored over SNMP is pasted by hand, with its real reverse.
func TestThatNotCouldRevertApplies(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description Cámara\n power inline static max 15400\n switchport access vlan 20\n", 1)
	b.live("Cámara", 20, true, 0)
	b.backup()
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	for _, r := range m.Lines {
		if (r.Id == "description" || r.Id == "poe" || r.Id == "vlan") && r.DoneBy != "manual" {
			t.Error(r.Id, r.DoneBy)
		}
	}
	for _, x := range []string{"description Cámara", "power inline static max 15400", "switchport access vlan 20"} {
		if !strings.Contains(strings.Join(m.Reverse, "|"), x) {
			t.Error(x, m.Reverse)
		}
	}
}

// With an old snapshot nothing is claimed.
func TestOldSnapshotNotSimula(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	b.passes(time.Hour)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/dryRun?template=pc&description=PC", role: "admin"}); w.Code != 503 {
		t.Error(w.Code)
	}
}

// A cursor from the future: it never goes past "until".
func TestTimelineCursorFuture(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/timeline?cursor=9223372036854775807~", role: "viewer"}); w.Code != 200 && w.Code != 400 {
		t.Error(w.Code)
	}
	r := b.timeline("cursor=9000000000000000000~&until=2026-01-01T00:00:00Z")
	if len(r.Data) != 0 {
		t.Error(say(r))
	}
}

var _ = orders.InProgress
