package live

import (
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// Otro switch se guarda aparte, con su fuente y sus métricas; lo del principal no cambia.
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
		t.Error("DeSwitch")
	}
	if d, _ := f.FromSwitch("other"); d != nil {
		t.Error("no existe")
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
		t.Error("sw-ewc no es fuente")
	}
}

// Qué switch es un equipo del inventario: con uno solo de tipo switch, el principal (como siempre); con varios, por su IP fija contra la
// dirección de cada lectura. El syslog va a la carpeta de su clave y su salud sale de su lectura.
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
		{e: sw("Switch", "192.0.2.99"), several: false, keyName: "switch"}, // uno solo: el principal, aunque su IP no case
		{e: sw("Switch", "192.0.2.4"), several: true, keyName: "switch"},
		{e: sw("Sótano", "192.0.2.50"), several: true, keyName: "sotano"},
		{e: sw("Bodega", "192.0.2.77"), several: true, keyName: ""}, // no se lee: de ninguno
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

// Una cámara ONVIF: sus órdenes llevan lo de su flujo, y su versión pasa a quien la quiere.
func TestVersionOfACamera(t *testing.T) {
	x := newer(t)
	var views []reading.Version
	x.v.notices.Version = func(l []reading.Version) { views = append(views, l...) }
	x.sends(reading.Cameras, []reading.CameraData{{Stream: "f", OK: true, Version: &reading.Version{IP: "192.0.2.5", Model: "IPC-1", Source: reading.ByONVIF, Read: x.now}}})
	if len(views) != 1 || views[0].Model != "IPC-1" {
		t.Fatal(views)
	}
}
