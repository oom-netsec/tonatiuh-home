package live

import (
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// Another switch is stored separately, with its source and its metrics; the main one's does not change.
func TestOtherSwitchKeepsSeparate(t *testing.T) {
	x := newer(t)
	var de []string
	x.v.notices.TrafficOf = func(keyName string, _ time.Time, _ []reading.Port) { de = append(de, keyName) }
	cpu, bps := 7.0, int64(10)
	x.sends("sw-sotano", reading.SwitchData{CPU: &cpu, Ports: []reading.Port{{Port: "Gi0/9", State: "up", InBps: &bps, OutBps: &bps}}})
	f := x.v.Snapshot()
	if f.Switch != nil || f.Others["sotano"].Data == nil || f.Others["sotano"].Data.Ports[0].Port != "Gi0/9" || !f.Others["sotano"].Read.Equal(x.now) {
		t.Fatalf("%+v", f.Others)
	}
	if d, wasRead := f.FromSwitch("sotano"); d == nil || wasRead.IsZero() {
		t.Error("FromSwitch")
	}
	if d, _ := f.FromSwitch("other"); d != nil {
		t.Error("does not exist")
	}
	if !slices.Equal(de, []string{"sotano"}) || slices.Contains(x.av, "traffic") {
		t.Error(de, x.av)
	}
	if c := x.s.Keys(); !slices.Contains(c, "sw-sotano.cpu") || !slices.Contains(c, "sw-sotano.Gi0/9.in") || slices.Contains(c, "sw.cpu") {
		t.Error(c)
	}
	if !slices.ContainsFunc(x.v.Sources(), func(f Source) bool { return f.ID == "sw-sotano" }) {
		t.Error(x.v.Sources())
	}
	if _, err := x.batch("sw-ewc", reading.SwitchData{}, ""); err == nil {
		t.Error("sw-ewc is not a source")
	}
}

// Which switch an inventory device is: with only one of type switch, the main one (as always); with several, by its fixed IP against
// each reading's address. Syslog goes to its key's folder and its health comes from its reading.
func TestKeyOfADeviceSwitch(t *testing.T) {
	ip := func(x string) *string { return &x }
	sw := func(n, i string) *inventory.Device {
		return &inventory.Device{Name: n, Type: "switch", Interfaces: []inventory.Interface{{IPMode: "fixed", ExpectedIP: ip(i)}}}
	}
	hosts := map[string]string{"192.0.2.4": "switch", "192.0.2.50": "sotano"}
	for _, c := range []struct {
		e       *inventory.Device
		several bool
		keyName string
	}{
		{e: sw("Switch", "192.0.2.99"), several: false, keyName: "switch"}, // only one: the main one, even if its IP does not match
		{e: sw("Switch", "192.0.2.4"), several: true, keyName: "switch"},
		{e: sw("Sótano", "192.0.2.50"), several: true, keyName: "sotano"},
		{e: sw("Bodega", "192.0.2.77"), several: true, keyName: ""}, // not read: none
	} {
		if k := deviceKey(c.e, c.several, hosts); k != c.keyName {
			t.Error(c.e.Name, k)
		}
	}
	if n := senderOf(sw("Sótano", "192.0.2.50"), true, hosts); n != "sotano" {
		t.Error(n)
	}
	if n := senderOf(sw("Bodega", "192.0.2.77"), true, hosts); n != "bodega" {
		t.Error(n)
	}
	if n := senderOf(sw("Switch", "192.0.2.99"), false, hosts); n != "switch" {
		t.Error(n)
	}
}

// An ONVIF camera: its orders carry its stream's details, and its version goes to whoever wants it.
func TestVersionOfACamera(t *testing.T) {
	x := newer(t)
	var views []reading.Version
	x.v.notices.Version = func(l []reading.Version) { views = append(views, l...) }
	x.sends(reading.Cameras, []reading.CameraData{{Stream: "f", OK: true, Version: &reading.Version{IP: "192.0.2.5", Model: "IPC-1", Source: reading.ByONVIF, Read: x.now}}})
	if len(views) != 1 || views[0].Model != "IPC-1" {
		t.Fatal(views)
	}
}
