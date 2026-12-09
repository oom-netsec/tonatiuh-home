package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	ouilista "tonatiuh/backend/internal/oui"

	"tonatiuh/backend/internal/reading"
)

// 0.1: «En tu red» enseña lo visto, esté o no en el inventario; «Aprobar todos» pasa lo pendiente con su nombre sugerido.
func TestInYouNetworkAndApproveAll(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	newer, old := "00:00:5e:00:53:80", "00:00:5e:00:53:81"
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{old: "192.0.2.81"}, Ports: []reading.Port{
		{Port: "Gi0/7", State: "arriba", MACs: []reading.MACPort{{MAC: old}}}}}, 0)
	b.passes(time.Hour)
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{newer: "192.0.2.80"}, Ports: []reading.Port{
		{Port: "Gi0/7", State: "arriba", MACs: []reading.MACPort{{MAC: newer}, {MAC: mac(1)}}}}}, 0)
	var ob []struct {
		Ip, Mac       *string
		Vendor        *string
		SuggestedName *string
		LastSeen      time.Time
		Connected     bool
		InInventory   bool
	}
	for _, role := range []string{"admin", "lector"} {
		b.good(req{method: "GET", rpath: prefix + "/red/observados", role: role}, &ob)
	}
	if w := b.ask(req{method: "GET", rpath: prefix + "/red/observados", role: "pared"}); w.Code != 403 {
		t.Fatal("la pared no ve las IP y MAC de la red", w.Code)
	}
	por := map[string]int{}
	for i, x := range ob {
		por[*x.Mac] = i
	}
	for _, m := range []string{newer, old, mac(1)} {
		if _, there := por[m]; !there {
			t.Fatal("falta", m, ob)
		}
	}
	if x := ob[por[newer]]; !x.Connected || x.InInventory || *x.Ip != "192.0.2.80" {
		t.Errorf("nuevo: %+v", x)
	}
	if x := ob[por[old]]; x.Connected {
		t.Errorf("hace una hora que no se ve: %+v", x)
	}
	if x := ob[por[mac(1)]]; !x.InInventory {
		t.Errorf("ya es del inventario: %+v", x)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/equipos/por-aprobar/todos", role: "lector"}); w.Code != 403 {
		t.Fatal("solo admin", w.Code)
	}
	var pa []struct{ Mac string }
	b.good(req{method: "GET", rpath: prefix + "/equipos/por-aprobar", role: "lector"}, &pa)
	var r struct{ Approved int }
	b.good(req{method: "POST", rpath: prefix + "/equipos/por-aprobar/todos", role: "admin"}, &r)
	if r.Approved != len(pa) || len(pa) < 2 {
		t.Fatal(r, pa)
	}
	if b.good(req{method: "GET", rpath: prefix + "/equipos/por-aprobar", role: "lector"}, &pa); len(pa) != 0 {
		t.Fatal("quedó pendiente", pa)
	}
	if e := b.s.Inventory.Snapshot().FromMAC(newer); e == nil || e.Name == "" {
		t.Fatal("sin nombre", e)
	}
	if b.good(req{method: "POST", rpath: prefix + "/equipos/por-aprobar/todos", role: "admin"}, &r); r.Approved != 0 {
		t.Fatal("sin pendientes son 0", r)
	}
	_ = ids
}

// 0.1: lo que vio el descubridor entra a «En tu red» y a por aprobar; el nombre que dijo el aparato gana; si no, el fabricante (OUI).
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
	b.good(req{method: "GET", rpath: prefix + "/red/observados", role: "lector"}, &ob)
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
	b.good(req{method: "GET", rpath: prefix + "/equipos/por-aprobar", role: "lector"}, &pa)
	if len(pa) != 2 || pa[0].Where != "en la red" {
		t.Fatal(pa)
	}
}
