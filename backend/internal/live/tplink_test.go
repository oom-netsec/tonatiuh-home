package live

import (
	"testing"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// The switch port the TP-Link hangs from is not fixed: it is the edge port (no CDP neighbor) where the MAC of a current inventory
// device with the IP of tplink.url is seen (by its fixed IP or by ARP); if it cannot be inferred, tplink.port.
// No TP-Link reading, none (no Gi0/3). If it moves, it follows; Since says since when the inference holds.
func TestPortOfTplink(t *testing.T) {
	x := newer(t)
	hp := mac(7) // the inventory's HP, with fixed IP 192.0.2.7
	sw := reading.SwitchData{Ports: []reading.Port{
		{Port: "Gi0/1", State: "up", Neighbor: &reading.PortNeighbor{Name: "otro-switch"}, MACs: []reading.MACPort{{MAC: hp}}}, // a link: does not count
		{Port: "Gi0/5", State: "up", MACs: []reading.MACPort{{MAC: hp}, {MAC: mac(41)}}}}}
	x.sends(reading.Switch, sw)
	if p := x.v.TplinkPort(); p != "" {
		t.Fatal("no TP-Link reading:", p)
	}
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.7", Clients: []reading.TplinkClient{}})
	f := x.v.Snapshot()
	if p := x.v.TplinkPort(); p != "Gi0/5" || f.TplinkMAC != hp || !f.TplinkSince.Equal(x.now) {
		t.Fatal("by the inventory:", p, f.TplinkMAC, f.TplinkSince)
	}
	since := x.now
	x.now = x.now.Add(60e9)
	x.sends(reading.Switch, sw)
	if f := x.v.Snapshot(); !f.TplinkSince.Equal(since) {
		t.Fatal("since changed without moving:", f.TplinkSince)
	}
	x.now = x.now.Add(60e9)
	x.sends(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up", MACs: []reading.MACPort{{MAC: hp}}}}})
	if f := x.v.Snapshot(); x.v.TplinkPort() != "Gi0/9" || !f.TplinkSince.Equal(x.now) {
		t.Fatal("moved:", x.v.TplinkPort(), f.TplinkSince)
	}
	strange := mac(60) // in ARP with the TP-Link's IP, but not in the inventory: does not count
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.60", Clients: []reading.TplinkClient{}})
	x.sends(reading.Switch, reading.SwitchData{ARP: map[string]string{strange: "192.0.2.60"}, Ports: []reading.Port{{Port: "Gi0/7", State: "up", MACs: []reading.MACPort{{MAC: strange}}}}})
	if p := x.v.TplinkPort(); p != "" {
		t.Fatal("with a MAC not in the inventory:", p)
	}
	dhcp := mac(11) // in the inventory, by DHCP: ARP says it has the IP
	x.sends(reading.Switch, reading.SwitchData{ARP: map[string]string{dhcp: "192.0.2.60"}, Ports: []reading.Port{{Port: "Gi0/8", State: "up", MACs: []reading.MACPort{{MAC: dhcp}}}}})
	if p := x.v.TplinkPort(); p != "Gi0/8" {
		t.Fatal("by the ARP of an inventory device:", p)
	}
	x.sends(reading.Tplink, reading.TplinkData{IP: "192.0.2.99", Port: "Gi0/11", Clients: []reading.TplinkClient{}})
	if p := x.v.TplinkPort(); p != "Gi0/11" {
		t.Fatal("the configured one:", p)
	}
}

// A retired inventory device with the TP-Link's IP does not count.
func TestPortOfTplinkRetiredWithout(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventory.Snapshot{Devices: []*inventory.Device{{ID: "r", Stage: inventory.Retired, Interfaces: []inventory.Interface{{MAC: &m, ExpectedIP: &ip}}}}}
	sw := &reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/4", State: "up", MACs: []reading.MACPort{{MAC: m}}}}}
	if p, _ := inferTplink(sw, &reading.TplinkData{IP: ip}, inv); p != "" {
		t.Fatal(p)
	}
	inv.Devices[0].Stage = inventory.InUse
	if p, mm := inferTplink(sw, &reading.TplinkData{IP: ip}, inv); p != "Gi0/4" || mm != m {
		t.Fatal(p, mm)
	}
}

// With the port from tplink.port (its MAC is not seen on the switch), the TP-Link itself is still not «via TP-Link» if its
// MAC is known from the inventory.
func TestConfiguredPortWithMacOfInventory(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventory.Snapshot{Devices: []*inventory.Device{{ID: "tp", Stage: inventory.InUse, Interfaces: []inventory.Interface{{MAC: &m, ExpectedIP: &ip}}}}}
	if p, mm := inferTplink(&reading.SwitchData{}, &reading.TplinkData{IP: ip, Port: "Gi0/11"}, inv); p != "Gi0/11" || mm != m {
		t.Fatal(p, mm)
	}
}
