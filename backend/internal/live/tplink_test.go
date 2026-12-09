package live

import (
	"testing"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// El puerto del switch donde cuelga el TP-Link no va fijo: es el puerto de orilla (sin vecino CDP) donde se ve la
// MAC de un equipo vigente del inventario con la IP de tplink.url (por su IP fija o por la ARP); si no se deduce, el de tplink.puerto.
// Sin lectura del TP-Link, ninguno (nada de Gi0/3). Si se mueve, lo sigue; Desde dice desde cuándo vale lo deducido.
func TestPortOfTplink(t *testing.T) {
	x := newer(t)
	hp := mac(7) // la HP del inventario, con la IP fija 192.0.2.7
	sw := reading.SwitchData{Ports: []reading.Port{
		{Port: "Gi0/1", State: "arriba", Neighbor: &reading.CDPNeighbor{Name: "otro-switch"}, MACs: []reading.MACPort{{MAC: hp}}}, // un enlace: no cuenta
		{Port: "Gi0/5", State: "arriba", MACs: []reading.MACPort{{MAC: hp}, {MAC: mac(41)}}}}}
	x.sends(reading.Switch, sw)
	if p := x.v.TplinkPort(); p != "" {
		t.Fatal("sin lectura del TP-Link:", p)
	}
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.7", Clients: []reading.TplinkClient{}})
	f := x.v.Snapshot()
	if p := x.v.TplinkPort(); p != "Gi0/5" || f.TplinkMAC != hp || !f.TplinkSince.Equal(x.now) {
		t.Fatal("por el inventario:", p, f.TplinkMAC, f.TplinkSince)
	}
	since := x.now
	x.now = x.now.Add(60e9)
	x.sends(reading.Switch, sw)
	if f := x.v.Snapshot(); !f.TplinkSince.Equal(since) {
		t.Fatal("sin moverse cambió el desde:", f.TplinkSince)
	}
	x.now = x.now.Add(60e9)
	x.sends(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", MACs: []reading.MACPort{{MAC: hp}}}}})
	if f := x.v.Snapshot(); x.v.TplinkPort() != "Gi0/9" || !f.TplinkSince.Equal(x.now) {
		t.Fatal("movido:", x.v.TplinkPort(), f.TplinkSince)
	}
	strange := mac(60) // en la ARP con la IP del TP-Link, pero no es del inventario: no cuenta
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.60", Clients: []reading.TplinkClient{}})
	x.sends(reading.Switch, reading.SwitchData{ARP: map[string]string{strange: "192.0.2.60"}, Ports: []reading.Port{{Port: "Gi0/7", State: "arriba", MACs: []reading.MACPort{{MAC: strange}}}}})
	if p := x.v.TplinkPort(); p != "" {
		t.Fatal("con una MAC que no es del inventario:", p)
	}
	dhcp := mac(11) // del inventario, por DHCP: la ARP dice que tiene la IP
	x.sends(reading.Switch, reading.SwitchData{ARP: map[string]string{dhcp: "192.0.2.60"}, Ports: []reading.Port{{Port: "Gi0/8", State: "arriba", MACs: []reading.MACPort{{MAC: dhcp}}}}})
	if p := x.v.TplinkPort(); p != "Gi0/8" {
		t.Fatal("por la ARP de uno del inventario:", p)
	}
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.99", Port: "Gi0/11", Clients: []reading.TplinkClient{}})
	if p := x.v.TplinkPort(); p != "Gi0/11" {
		t.Fatal("el configurado:", p)
	}
}

// Un equipo retirado del inventario con la IP del TP-Link no cuenta.
func TestPortOfTplinkRetiredWithout(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventory.Snapshot{Devices: []*inventory.Device{{ID: "r", Stage: inventory.Retired, Interfaces: []inventory.Interface{{MAC: &m, ExpectedIP: &ip}}}}}
	sw := &reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/4", State: "arriba", MACs: []reading.MACPort{{MAC: m}}}}}
	if p, _ := inferTplink(sw, &reading.TplinkData{IP: ip}, inv); p != "" {
		t.Fatal(p)
	}
	inv.Devices[0].Stage = inventory.InUse
	if p, mm := inferTplink(sw, &reading.TplinkData{IP: ip}, inv); p != "Gi0/4" || mm != m {
		t.Fatal(p, mm)
	}
}

// Con el puerto de tplink.puerto (no se ve su MAC en el switch), el propio TP-Link sigue sin salir «vía TP-Link» si su
// MAC se conoce por el inventario.
func TestConfiguredPortWithMacOfInventory(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventory.Snapshot{Devices: []*inventory.Device{{ID: "tp", Stage: inventory.InUse, Interfaces: []inventory.Interface{{MAC: &m, ExpectedIP: &ip}}}}}
	if p, mm := inferTplink(&reading.SwitchData{}, &reading.TplinkData{IP: ip, Port: "Gi0/11"}, inv); p != "Gi0/11" || mm != m {
		t.Fatal(p, mm)
	}
}
