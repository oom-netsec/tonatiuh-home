package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
)

// A key other than the main one's doesn't exist and never falls back to it (above all when writing).
func TestOtherSwitchStillNotExists(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	before := len(b.ej.requested)
	b.ej.mu.Unlock()
	for _, p := range []req{
		{method: "GET", rpath: "/api/v1/network/switch?switch=sotano", role: "viewer"},
		{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9?switch=sotano", role: "viewer"},
		{method: "GET", rpath: "/api/v1/actions?switch=sotano", role: "admin"},
		{method: "POST", rpath: "/api/v1/actions", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
	} {
		w := b.ask(p)
		if w.Code != 404 || code(w) != "not_found" || !strings.Contains(w.Body.String(), "error.switch.not_found") {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	for _, x := range b.ej.requested[before:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("it reached the executor:", x)
		}
	}
	b.ej.mu.Unlock()
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/switch?switch=switch", role: "viewer"}); w.Code != 200 {
		t.Error(w.Code, w.Body)
	}
}

// Another switch is read and shown like the main one; it isn't written to (no writing configured).
func TestOtherSwitchReadsAndNotWrites(t *testing.T) {
	b := newBench(t)
	b.fill()
	model := "MU-3P"
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Model: &model, Unknowns: []string{"clear_text", "poe"}, VLANs: []int{1, 20}, Ports: []reading.Port{{Port: "Gi0/9", State: "up", Mbps: 1000, Description: "bodega"}}}, 0)
	var l []struct {
		Key, Name, Source string
		Main, Writes      bool
		Device            *string
		Ports             *int
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switches", role: "wall"}, &l)
	if len(l) != 2 || l[0].Key != "switch" || !l[0].Main || l[0].Source != "switch" || !l[0].Writes ||
		l[1].Key != "sotano" || l[1].Main || l[1].Source != "sw-sotano" || l[1].Writes || l[1].Device != nil || l[1].Name != "sotano" || l[1].Ports == nil || *l[1].Ports != 1 {
		t.Fatalf("%+v", l)
	}
	var sw struct {
		Ports       []struct{ Port, Description string }
		Vlans       []int
		Model, Name *string
		Unknowns    []string
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch?switch=sotano", role: "viewer"}, &sw)
	if sw.Model == nil || *sw.Model != "MU-3P" || sw.Name != nil || !slices.Equal(sw.Unknowns, []string{"clear_text", "poe"}) || len(sw.Ports) != 1 || sw.Ports[0].Port != "Gi0/9" || sw.Ports[0].Description != "bodega" || !slices.Equal(sw.Vlans, []int{1, 20}) {
		t.Fatalf("%+v", sw)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9?switch=sotano", role: "viewer"}, nil)
	var disp []struct {
		Port    *string
		Actions []string
		WhyNot  *string
		Texts   map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/actions?switch=sotano", role: "admin"}, &disp)
	if len(disp) != 1 || *disp[0].Port != "Gi0/9" || len(disp[0].Actions) != 0 || disp[0].WhyNot == nil || disp[0].Texts["whyNot"].Key != "action.why_not.no_write_access" {
		t.Fatalf("%+v", disp)
	}
	var pl struct {
		Templates []struct {
			WhyNot *string
			Texts  map[string]struct{ Key string }
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/templates?switch=sotano", role: "admin"}, &pl)
	for _, x := range pl.Templates {
		if x.WhyNot == nil || x.Texts["whyNot"].Key != "action.why_not.no_write_access" {
			t.Errorf("%+v", x)
		}
	}
	b.ej.mu.Lock()
	before := len(b.ej.requested)
	b.ej.mu.Unlock()
	for _, p := range []req{
		{method: "POST", rpath: "/api/v1/actions", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "POST", rpath: "/api/v1/scheduledChanges", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9", "switch": "sotano", "when": map[string]any{"type": "once", "date": "2030-01-01", "hour": "03:00"}}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "POST", rpath: "/api/v1/network/switch/ports/Gi0%2F9/plan?switch=sotano", role: "admin", body: map[string]any{"template": "pc", "fingerprint": "x"}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/dryRun?switch=sotano&template=pc", role: "admin"},
	} {
		if w := b.ask(p); w.Code != 409 || code(w) != "no_write_access" || !strings.Contains(w.Body.String(), "error.switch.no_write_access") {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	if len(b.ej.requested) != before {
		t.Error("it reached the executor:", b.ej.requested[before:])
	}
	b.ej.mu.Unlock()
}

// With a single switch, the list is just the main one.
func TestWithAOnlySwitchListMainIs(t *testing.T) {
	b := newBench(t)
	b.fill()
	var l []struct{ Key string }
	b.good(req{method: "GET", rpath: "/api/v1/network/switches", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Key != "switch" {
		t.Fatal(l)
	}
}

// Where a MAC is and the port events of another switch: with its name and key; the port, as it is.
func TestOtherSwitchInWhereAndInEvents(t *testing.T) {
	b := newBench(t)
	b.fill()
	newOne := "00:00:5e:00:53:7e"
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Ports: []reading.Port{{Port: "Gi0/9", State: "up", MACs: []reading.MACPort{{MAC: newOne}}}}}, time.Minute)
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Ports: []reading.Port{{Port: "Gi0/9", State: "down", MACs: []reading.MACPort{{MAC: newOne}}}}}, 0)
	var pa []struct{ Mac, Where string }
	b.good(req{method: "GET", rpath: "/api/v1/devices/pending", role: "admin"}, &pa)
	i := slices.IndexFunc(pa, func(x struct{ Mac, Where string }) bool { return x.Mac == newOne })
	if i < 0 || pa[i].Where != "sotano Gi0/9" {
		t.Fatalf("%+v", pa)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Data []struct {
			Type, Object string
			Switch       *string
			To           *string
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/events", role: "viewer"}, &ev)
	var port, mac bool
	for _, e := range ev.Data {
		if e.Type == "port" && e.Object == "Gi0/9" && e.Switch != nil && *e.Switch == "sotano" {
			port = true
		}
		if e.Type == "new_mac" && e.Object == newOne && e.To != nil && *e.To == "sotano Gi0/9" {
			mac = true
		}
	}
	if !port || !mac {
		t.Errorf("%+v", ev.Data)
	}
}

// Another switch the executor writes to (batch B): its actions, its protected ports (with the link), and the action goes to it.
func TestOtherSwitchWithWrite(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.others = []string{"sotano"}
	b.ej.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up"}, {Port: "Gi0/24", State: "up"}}}, 0)
	b.s.Actions.Refresh()
	var l []struct {
		Key    string
		Writes bool
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switches", role: "admin"}, &l)
	if len(l) != 2 || !l[1].Writes {
		t.Fatalf("%+v", l)
	}
	var disp []struct {
		Port    *string
		Actions []string
		WhyNot  *string
		Texts   map[string]struct {
			Key  string
			Data map[string]string
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/actions?switch=sotano", role: "admin"}, &disp)
	if len(disp) != 3 || disp[1].Port == nil || *disp[1].Port != "Gi0/9" || !slices.Equal(disp[1].Actions, []string{"off"}) || disp[1].WhyNot != nil ||
		disp[2].Texts["warning"].Key != "action.protected.switch_link" || disp[2].Texts["warning"].Data["name"] != "main.home" {
		t.Fatalf("%+v", disp)
	}
	var sw struct {
		Ports []struct {
			Port      string
			Protected *struct{ Warning string }
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch?switch=sotano", role: "viewer"}, &sw)
	if sw.Ports[1].Port != "Gi0/24" || sw.Ports[1].Protected == nil || sw.Ports[1].Protected.Warning != "Link to main.home" {
		t.Fatalf("%+v", sw)
	}
	var e struct{ Id, Switch, Port string }
	if w := b.ask(req{method: "POST", rpath: "/api/v1/actions", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	} else if json.Unmarshal(w.Body.Bytes(), &e); e.Switch != "sotano" || e.Port != "Gi0/9" {
		t.Fatal(w.Body)
	}
	var x struct{ Switch, Port string }
	b.good(req{method: "GET", rpath: "/api/v1/actions/" + e.Id, role: "admin"}, &x)
	if x.Switch != "sotano" || x.Port != "Gi0/9" {
		t.Errorf("%+v", x)
	}
}

// Plans and dry runs are still only on the main switch: on another writable switch they are refused and nothing goes to the executor.
func TestOtherSwitchOnlyActions(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.others = []string{"sotano"}
	b.ej.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up"}}}, 0)
	b.s.Actions.Refresh()
	b.ej.mu.Lock()
	before := len(b.ej.requested)
	b.ej.mu.Unlock()
	for _, p := range []req{
		{method: "POST", rpath: "/api/v1/network/switch/ports/Gi0%2F9/plan?switch=sotano", role: "admin", body: map[string]any{"template": "pc", "fingerprint": "x"}, cab: map[string]string{"X-Pin": pin}},
		{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F9/dryRun?switch=sotano&template=pc", role: "admin"},
	} {
		if w := b.ask(p); w.Code != 409 || code(w) != "actions_only" {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	for _, x := range b.ej.requested[before:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("it reached the executor:", x)
		}
	}
	b.ej.mu.Unlock()
}

// A scheduled change on another writable switch: the permission carries its key, and so does the scheduled change.
func TestOtherSwitchScheduled(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.others = []string{"sotano"}
	b.ej.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up"}}}, 0)
	b.s.Actions.Refresh()
	when := map[string]any{"type": "once", "date": b.now().Add(48 * time.Hour).In(b.s.c.Timezone).Format("2006-01-02"), "hour": "03:00"}
	w := b.ask(req{method: "POST", rpath: "/api/v1/scheduledChanges", role: "admin", body: map[string]any{"action": "off", "port": "Gi0/9", "switch": "sotano", "when": when}, cab: map[string]string{"X-Pin": pin}})
	var x struct{ Switch, Port string }
	if json.Unmarshal(w.Body.Bytes(), &x); w.Code != 201 || x.Switch != "sotano" || x.Port != "Gi0/9" {
		t.Fatal(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	ok := slices.ContainsFunc(b.ej.permissions, func(p orders.Permission) bool { return p.Switch == "sotano" && p.Port == "Gi0/9" })
	b.ej.mu.Unlock()
	if !ok {
		t.Error("the permission didn't carry its switch")
	}
	var l struct {
		Data []struct{ Switch, Port string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/scheduledChanges", role: "admin"}, &l)
	if len(l.Data) != 1 || l.Data[0].Switch != "sotano" {
		t.Errorf("%+v", l)
	}
}

// B19: the dry run of a scheduled change looks at the actions of the switch asked for, not the main one's.
func TestSimulateScheduledInOtherSwitch(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.others = []string{"sotano"}
	b.ej.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up"}, {Port: "Gi0/24", State: "up"}}}, 0)
	b.s.Actions.Refresh()
	var r struct {
		Warning, WhyNot *string
	}
	b.good(req{method: "GET", rpath: "/api/v1/scheduledChanges/simulate?switch=sotano&port=Gi0/24&hour=04:00&action=off&type=weekly&days=monday", role: "admin"}, &r)
	if r.Warning == nil || *r.Warning != "Link to main.home" || r.WhyNot == nil {
		t.Fatalf("%+v", r)
	}
}

// Verification 0.4 (C7): a port whose state or speed the switch did not give reads null, not «down» or 0.
func TestUnknownPortStateIsNull(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Ports: []reading.Port{{Port: "ge1"}, {Port: "ge2", State: "up", SpeedUnknown: true}}}, 0)
	var sw struct {
		Ports []struct {
			Port  string
			State *string
			Mbps  *int
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch?switch=sotano", role: "viewer"}, &sw)
	if len(sw.Ports) != 2 || sw.Ports[0].State != nil || sw.Ports[0].Mbps != nil || *sw.Ports[1].State != "up" || sw.Ports[1].Mbps != nil {
		t.Fatalf("%+v", sw.Ports)
	}
}
