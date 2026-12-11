package snmpswitch

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/snmp"
)

type tables map[string]map[string]snmp.Value

func (t tables) Table(_ context.Context, oid string) (map[string]snmp.Value, error) {
	if t["fail"] != nil {
		return nil, errors.New("timeout")
	}
	return t[oid], nil
}

func n(x int64) snmp.Value  { return snmp.Value{Num: x, IsNum: true} }
func s(x string) snmp.Value { return snmp.Value{Text: x} }

// A made-up 3-port switch of no particular brand: port 1 up with a phone (PoE) and an LLDP neighbour, port 2 down, port 3 shut; a VLAN interface.
func device() tables {
	return tables{
		sysUpTime:     {"0": n(360000)},
		sysName:       {"0": s("closet")},
		sysDescr:      {"0": s("Made-up 3-port switch, firmware 1.0\r\nCopyright nobody")},
		entClass:      {"1": n(3), "2": n(10), "3": n(10)}, // one chassis and its ports
		entModel:      {"1": s("MU-3P"), "2": s(""), "3": s("")},
		ifType:        {"1": n(6), "2": n(6), "3": n(6), "100": n(53)},
		ifName:        {"1": s("ge1"), "2": s("ge2"), "3": s(""), "100": s("vlan1")},
		ifDescr:       {"1": s("Port 1"), "2": s("Port 2"), "3": s("Port 3"), "100": s("VLAN 1")},
		ifAlias:       {"1": s("desk"), "2": s(""), "3": s("")},
		ifAdmin:       {"1": n(1), "2": n(1), "3": n(2)},
		ifOper:        {"1": n(1), "2": n(2), "3": n(2)},
		ifHighSpeed:   {"1": n(1000), "2": n(0), "3": n(0)},
		ifHCIn:        {"1": n(1000), "2": n(0), "3": n(0)},
		ifHCOut:       {"1": n(2000), "2": n(0), "3": n(0)},
		ifInErrors:    {"1": n(0), "2": n(0), "3": n(0)},
		ifOutDiscards: {"1": n(0), "2": n(0), "3": n(0)},
		basePortIf:    {"1": n(1), "2": n(2), "3": n(3)},
		qFdbPort:      {"1.0.0.94.0.83.1": n(1), "1.0.0.94.0.83.2": n(1), "1.0.0.94.0.83.9": n(2)},
		qFdbStatus:    {"1.0.0.94.0.83.1": n(3), "1.0.0.94.0.83.2": n(3), "1.0.0.94.0.83.9": n(4)}, // 4 = self: the switch's own MAC
		lldpRemName:   {"0.1.1": s("ap-hall")},
		lldpRemPort:   {"0.1.1": s("eth0")},
		lldpRemDesc:   {"0.1.1": s("Made-up AP")},
		poeStatus:     {"1.1": n(3), "1.2": n(2)},
		poeClass:      {"1.1": n(3), "1.2": n(1)},
		poeBudget:     {"1": n(60)},
		poeUsed:       {"1": n(7)},
		sensorType:    {"1001": n(8), "1002": n(5)},
		sensorValue:   {"1001": n(415), "1002": n(3)},
		sensorPrec:    {"1001": n(1), "1002": n(0)},
	}
}

func TestReadsStandardMIBs(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d := device()
	r := New(d, func() time.Time { return now })
	x, err := r.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Ports) != 3 || x.Ports[0].Port != "ge1" || x.Ports[2].Port != "Port 3" || x.Ports[0].Description != "desk" || x.Ports[0].IfIndex != 1 || x.Ports[0].N != 1 {
		t.Fatalf("%+v", x.Ports)
	}
	if p := x.Ports; p[0].State != "up" || p[0].Mbps != 1000 || p[1].State != "down" || p[2].State != "off" || p[0].InBps != nil {
		t.Fatalf("%+v", p) // no rate on the first reading
	}
	if m := x.Ports[0].MACs; len(m) != 2 || m[0].MAC != "00:00:5e:00:53:01" || len(x.Ports[1].MACs) != 0 {
		t.Fatalf("learned only: %+v / %+v", m, x.Ports[1].MACs)
	}
	if nb := x.Ports[0].Neighbor; nb == nil || nb.Via != "lldp" || nb.Name != "ap-hall" || nb.Port != "eth0" || nb.Platform != "Made-up AP" {
		t.Fatalf("%+v", nb)
	}
	if p := x.Ports[0].PoE; p == nil || p.State != "delivering" || p.Class == nil || *p.Class != 2 || p.Watts != nil || x.Ports[1].PoE == nil || x.Ports[1].PoE.State != "searching" || x.Ports[2].PoE != nil {
		t.Fatalf("%+v %+v", p, x.Ports[1].PoE)
	}
	if *x.PoEBudgetW != 60 || *x.PoEUsedW != 7 || *x.Temperature != 41.5 || *x.OnS != 3600 || x.CPU != nil {
		t.Fatalf("%v %v %v %v", *x.PoEBudgetW, *x.PoEUsedW, *x.Temperature, *x.OnS)
	}
	if x.Name == nil || *x.Name != "closet" || *x.Model != "MU-3P" || *x.Description != "Made-up 3-port switch, firmware 1.0" { // audit 0.4 (D8)
		t.Fatalf("%v %v %v", x.Name, x.Model, x.Description)
	}
	// 10 s later: rates from the 64-bit counters
	now = now.Add(10 * time.Second)
	d[ifHCIn]["1"], d[ifHCOut]["1"] = n(1000+12500), n(2000+1250)
	x, _ = r.Read(context.Background())
	if p := x.Ports[0]; p.InBps == nil || *p.InBps != 10000 || *p.OutBps != 1000 || *p.Errors != 0 || p.Seconds != 10 {
		t.Fatalf("%+v", p)
	}
	// a reset counter gives no rate, never a negative one
	now = now.Add(10 * time.Second)
	d[ifHCIn]["1"] = n(5)
	if x, _ = r.Read(context.Background()); x.Ports[0].InBps != nil {
		t.Fatal(*x.Ports[0].InBps)
	}
}

// Without Q-BRIDGE the plain BRIDGE-MIB table is used; without 64-bit counters, the 32-bit ones; what is not published stays null.
func TestFallsBackAndSaysNothingItDoesNotKnow(t *testing.T) {
	d := device()
	d[fdbPort], d[fdbStatus] = map[string]snmp.Value{}, map[string]snmp.Value{}
	for k := range d[qFdbPort] { // dot1dTpFdb has no FDB id: the suffix is the MAC alone
		d[fdbPort][k[2:]], d[fdbStatus][k[2:]] = d[qFdbPort][k], d[qFdbStatus][k]
	}
	d[qFdbPort], d[qFdbStatus] = nil, nil
	d[ifInOctets], d[ifOutOctets], d[ifHCIn], d[ifHCOut] = d[ifHCIn], d[ifHCOut], nil, nil
	d[entClass]["2"] = n(3) // two chassis (a stack): which one is «the» model is not known
	for _, k := range []string{poeStatus, poeClass, poeBudget, poeUsed, sensorType, sensorValue, sensorPrec, lldpRemName, sysName} {
		d[k] = nil
	}
	x, err := New(d, time.Now).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Ports[0].MACs) != 2 || x.Ports[0].PoE != nil || x.Ports[0].Neighbor != nil || x.Temperature != nil || x.PoEBudgetW != nil || x.PoEUsedW != nil || x.Name != nil || x.Model != nil {
		t.Fatalf("%+v", x)
	}
	if !slices.Contains(x.Unknowns, "counters32") || !slices.Contains(x.Unknowns, "poe") || !slices.Contains(x.Unknowns, "lldp") || !slices.Contains(x.Unknowns, "temperature") || !slices.Contains(x.Unknowns, "model") {
		t.Fatal(x.Unknowns)
	}
}

// Audit 0.4 (C7, C8): what the switch did not publish, or published in another unit, is not shown as a fact.
func TestWhatItDoesNotPublishIsNotAFact(t *testing.T) {
	d := device()
	d[sensorScale] = map[string]snmp.Value{"1001": n(8)} // milli: 41500 is 41.5 °C
	d[sensorValue]["1001"], d[sensorPrec]["1001"] = n(41500), n(0)
	x, err := New(d, time.Now).Read(context.Background())
	if err != nil || x.Temperature == nil || *x.Temperature != 41.5 {
		t.Fatal(x.Temperature, err)
	}
	for name, change := range map[string]func(tables){
		"unavailable": func(d tables) { d[sensorStatus] = map[string]snmp.Value{"1001": n(2)}; d[sensorValue]["1001"] = n(0) },
		"precision":   func(d tables) { d[sensorPrec]["1001"] = n(-400) }, // hostile: +Inf would lose the whole reading
		"absurd":      func(d tables) { d[sensorValue]["1001"], d[sensorPrec]["1001"] = n(41500), n(0) },
	} {
		d := device()
		change(d)
		x, err := New(d, time.Now).Read(context.Background())
		if err != nil || x.Temperature != nil || !slices.Contains(x.Unknowns, "temperature") {
			t.Errorf("%s: %v %v", name, x.Temperature, err)
		}
	}
	d = device()
	d[ifOper], d[ifHighSpeed], d[basePortIf], d[poeClass] = nil, nil, nil, nil
	delete(d[ifHCIn], "2")
	x, _ = New(d, time.Now).Read(context.Background())
	for _, u := range []string{"port_state", "speed", "bridge"} {
		if !slices.Contains(x.Unknowns, u) {
			t.Errorf("%s not said: %v", u, x.Unknowns)
		}
	}
	d = device()
	d[qFdbStatus] = nil // a Q-BRIDGE port column without its status, and no BRIDGE-MIB: the MACs can't be trusted
	if x, _ = New(d, time.Now).Read(context.Background()); !slices.Contains(x.Unknowns, "macs") || len(x.Ports[0].MACs) != 0 {
		t.Errorf("%v %v", x.Unknowns, x.Ports[0].MACs)
	}
	d = device()
	d[poeClass] = nil
	if x, _ = New(d, time.Now).Read(context.Background()); x.Ports[0].PoE == nil || x.Ports[0].PoE.Class != nil {
		t.Errorf("class not given is null: %+v", x.Ports[0].PoE)
	}
	d = device()
	r := New(d, time.Now) // a counter missing for a port on one reading gives no rate, not a jump from 0
	r.Read(context.Background())
	delete(d[ifHCIn], "1")
	if x, _ = r.Read(context.Background()); x.Ports[0].InBps != nil {
		t.Error(*x.Ports[0].InBps)
	}
}

// Verification 0.4 (C7): without ifOperStatus or ifHighSpeed (or without a port's row) a port's state and speed are not known —
// null and said — never «down» or 0 Mb/s; a bridge port with no ifIndex in a non-empty map is said too.
func TestPortStateAndSpeedNotKnown(t *testing.T) {
	d := device()
	d[ifOper], d[ifHighSpeed] = nil, nil
	x, _ := New(d, time.Now).Read(context.Background())
	for _, p := range x.Ports {
		if p.Port == "Port 3" {
			if p.State != "off" { // admin down is known
				t.Errorf("%+v", p)
			}
			continue
		}
		if p.State != "" || !p.SpeedUnknown {
			t.Errorf("%s: %q %v", p.Port, p.State, p.SpeedUnknown)
		}
	}
	d = device()
	delete(d[ifOper], "2")                                                        // one port without its row
	delete(d[ifHighSpeed], "1")                                                   // an up port without its speed
	d[qFdbPort]["1.0.0.94.0.83.7"], d[qFdbStatus]["1.0.0.94.0.83.7"] = n(9), n(3) // bridge port 9: not in the map
	x, _ = New(d, time.Now).Read(context.Background())
	if x.Ports[1].State != "" || x.Ports[0].State != "up" || !x.Ports[0].SpeedUnknown || x.Ports[0].Mbps != 0 {
		t.Fatalf("%+v", x.Ports)
	}
	for _, u := range []string{"port_state", "speed", "bridge"} {
		if !slices.Contains(x.Unknowns, u) {
			t.Errorf("%s not said: %v", u, x.Unknowns)
		}
	}
}

func TestErrorsAreErrors(t *testing.T) {
	if _, err := New(tables{"fail": {}}, time.Now).Read(context.Background()); err == nil {
		t.Fatal("a timeout is a failed reading, not an empty switch")
	}
	if _, err := New(tables{}, time.Now).Read(context.Background()); err == nil {
		t.Fatal("no ports: error")
	}
}
