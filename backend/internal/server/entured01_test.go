package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	ouilista "tonatiuh/backend/internal/oui"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

// 0.1: "On your network" shows what was seen, in the inventory or not; "Approve all" approves what is pending with its suggested name.
func TestInYouNetworkAndApproveAll(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	newer, old := "00:00:5e:00:53:80", "00:00:5e:00:53:81"
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{old: "192.0.2.81"}, Ports: []reading.Port{
		{Port: "Gi0/7", State: "up", MACs: []reading.MACPort{{MAC: old}}}}}, 0)
	b.passes(time.Hour)
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{newer: "192.0.2.80"}, Ports: []reading.Port{
		{Port: "Gi0/7", State: "up", MACs: []reading.MACPort{{MAC: newer}, {MAC: mac(1)}}}}}, 0)
	var ob []struct {
		Ip, Mac       *string
		Vendor        *string
		SuggestedName *string
		LastSeen      time.Time
		Connected     bool
		InInventory   bool
	}
	for _, role := range []string{"admin", "viewer"} {
		b.good(req{method: "GET", rpath: prefix + "/network/observed", role: role}, &ob)
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/network/observed", role: "wall"}); w.Code != 403 {
		t.Fatal("the wall doesn't see the network's IPs and MACs", w.Code)
	}
	por := map[string]int{}
	for i, x := range ob {
		por[*x.Mac] = i
	}
	for _, m := range []string{newer, old, mac(1)} {
		if _, there := por[m]; !there {
			t.Fatal("missing", m, ob)
		}
	}
	if x := ob[por[newer]]; !x.Connected || x.InInventory || *x.Ip != "192.0.2.80" {
		t.Errorf("new: %+v", x)
	}
	if x := ob[por[old]]; x.Connected {
		t.Errorf("not seen for an hour: %+v", x)
	}
	if x := ob[por[mac(1)]]; !x.InInventory {
		t.Errorf("already in the inventory: %+v", x)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/devices/pending/all", role: "viewer"}); w.Code != 403 {
		t.Fatal("admin only", w.Code)
	}
	var pa []struct{ Mac string }
	b.good(req{method: "GET", rpath: prefix + "/devices/pending", role: "viewer"}, &pa)
	var r struct{ Approved int }
	b.good(req{method: "POST", rpath: prefix + "/devices/pending/all", role: "admin"}, &r)
	if r.Approved != len(pa) || len(pa) < 2 {
		t.Fatal(r, pa)
	}
	if b.good(req{method: "GET", rpath: prefix + "/devices/pending", role: "viewer"}, &pa); len(pa) != 0 {
		t.Fatal("still pending", pa)
	}
	if e := b.s.Inventory.Snapshot().FromMAC(newer); e == nil || e.Name == "" {
		t.Fatal("no name", e)
	}
	if b.good(req{method: "POST", rpath: prefix + "/devices/pending/all", role: "admin"}, &r); r.Approved != 0 {
		t.Fatal("with nothing pending it is 0", r)
	}
	_ = ids
}

// 0.1: what discovery saw goes into "On your network" and pending; the name the device gave wins; otherwise the vendor (OUI).
func TestVendorOui(t *testing.T) {
	b := newBench(t)
	oui := filepath.Join(b.data, "oui.txt")
	os.WriteFile(oui, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	b.s.OUI = ouilista.New(oui)
	b.batch(reading.ObservedSet, reading.ObservedData{Devices: []reading.Observed{{IP: "192.0.2.40", MAC: "00:00:5e:00:53:a0", Name: "Equipo 1"}, {IP: "192.0.2.41", MAC: "00:00:5e:00:53:a1"}}}, 0)
	var ob []struct {
		Mac           string
		Vendor        *string
		SuggestedName *string
		Connected     bool
	}
	b.good(req{method: "GET", rpath: prefix + "/network/observed", role: "viewer"}, &ob)
	n := map[string]string{}
	for _, x := range ob {
		if x.Vendor == nil || *x.Vendor != "Fabricante Ejemplo" || !x.Connected {
			t.Errorf("%+v", x)
		}
		n[x.Mac] = *x.SuggestedName
	}
	if n["00:00:5e:00:53:a0"] != "Equipo 1" || n["00:00:5e:00:53:a1"] != "Fabricante Ejemplo" {
		t.Fatal(n)
	}
	var pa []struct{ Mac, Where string }
	b.good(req{method: "GET", rpath: prefix + "/devices/pending", role: "viewer"}, &pa)
	if len(pa) != 2 || pa[0].Where != series.InNetwork {
		t.Fatal(pa)
	}
}
