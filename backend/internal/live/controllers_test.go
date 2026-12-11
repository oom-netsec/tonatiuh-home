package live

import (
	"slices"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// 0.4: a router or controller reading is kept by its connector, with when it was read; a client with no MAC never gets here.
func TestControllerReadingKept(t *testing.T) {
	x := newer(t)
	ip := "192.0.2.21"
	d := reading.NewNetworkData()
	d.Clients = append(d.Clients, reading.NetClient{MAC: "00:00:5e:00:53:21", IP: &ip})
	x.sends("openwrt", d)
	c, ok := x.v.Snapshot().Controllers["openwrt"]
	if !ok || len(c.Data.Clients) != 1 || !c.Read.Equal(x.now) {
		t.Fatalf("%+v", c)
	}
	if !slices.Contains(x.av, "new_mac") { // its clients go to «On your network», as discovery's
		t.Fatal(x.av)
	}
	bad := reading.NewNetworkData() // audit 0.4 (C9): a client with a bad MAC is dropped and counted; the good ones stay
	bad.Clients = append(bad.Clients, reading.NetClient{MAC: "zz:zz:zz:zz:zz:zz"}, reading.NetClient{MAC: "00:00:5e:00:53:23"})
	x.sends("mikrotik", bad)
	if c := x.v.Snapshot().Controllers["mikrotik"]; len(c.Data.Clients) != 1 || c.Data.DroppedNoMac != 1 {
		t.Fatalf("%+v", c)
	}
	if _, err := x.batch("routeros", d, ""); err == nil {
		t.Fatal("not a source")
	}
}

// A controller's Wi-Fi clients are presence, like the EWC's and the TP-Link's: each source closes only its own.
func TestControllerWiFiIsPresence(t *testing.T) {
	x := newer(t)
	no, band, rssi, ap := false, "5 GHz", -58, "phy1-ap0"
	wifi := reading.NetClient{MAC: "00:00:5e:00:53:21", Wired: &no, Band: &band, RSSI: &rssi, AP: &ap}
	lease := reading.NetClient{MAC: "00:00:5e:00:53:22", LeaseOnly: true}
	d := reading.NewNetworkData()
	d.Clients = []reading.NetClient{wifi, lease}
	x.sends("openwrt", d)
	if !slices.Contains(x.av, "connected") {
		t.Fatal(x.av)
	}
	x.av = nil
	x.sends("ewc", reading.WiFiData{Clients: []reading.Client{}}) // the controller's round does not close what OpenWrt sees
	if slices.Contains(x.av, "disconnected") {
		t.Fatal(x.av)
	}
	d.Clients = []reading.NetClient{lease}
	x.sends("openwrt", d) // gone from OpenWrt's own round: it left
	if !slices.Contains(x.av, "disconnected") {
		t.Fatal(x.av)
	}
	if _, seen := x.s.Seen("00:00:5e:00:53:22"); seen { // audit 0.4 (C6): a lease alone is not «seen now»
		t.Fatal("a DHCP lease advanced its last seen")
	}
}

// Audit 0.4 (C10): the same Wi-Fi client seen by two controllers belongs to the first one; the other's rounds don't flip it, and
// the EWC still wins over both.
func TestTwoControllersDoNotFlipAClient(t *testing.T) {
	x := newer(t)
	no := false
	at := func(ap string) reading.NetworkData {
		d := reading.NewNetworkData()
		d.Clients = []reading.NetClient{{MAC: "00:00:5e:00:53:31", Wired: &no, AP: &ap}}
		return d
	}
	x.sends("openwrt", at("hall"))
	x.av = nil
	for range 3 {
		x.sends("mikrotik", at("cap1"))
		x.sends("openwrt", at("hall"))
	}
	if slices.Contains(x.av, "roaming") {
		t.Fatal(x.av)
	}
	x.sends("ewc", reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:31", AP: "North", RSSI: -50}}}) // the EWC wins over both
	x.av = nil
	for range 2 {
		x.sends("openwrt", at("hall"))
		x.sends("ewc", reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:31", AP: "North", RSSI: -50}}})
	}
	if slices.Contains(x.av, "roaming") {
		t.Fatal("EWC versus a controller:", x.av)
	}
}

// Verification 0.4 (VC1): a controller read that failed delivers only its error: the last reading stays, its Wi-Fi clients are not
// «disconnected», and the source goes warning and then down like any other.
func TestFailedControllerReadKeepsTheLastOne(t *testing.T) {
	x := newer(t)
	no, ap := false, "hall"
	d := reading.NewNetworkData()
	d.Clients = []reading.NetClient{{MAC: "00:00:5e:00:53:41", Wired: &no, AP: &ap}}
	x.sends("openwrt", d)
	x.av = nil
	for range 3 {
		if _, err := x.batch("openwrt", nil, "openwrt: dial tcp: connection refused"); err != nil {
			t.Fatal(err)
		}
	}
	if slices.Contains(x.av, "disconnected") {
		t.Fatal(x.av)
	}
	if c := x.v.Snapshot().Controllers["openwrt"]; len(c.Data.Clients) != 1 {
		t.Fatalf("%+v", c)
	}
}

// Verification 0.4 (VC3): a client that really roams from an earlier controller to a later one is «roaming», not «disconnected»
// then «connected».
func TestRoamsBetweenControllers(t *testing.T) {
	x := newer(t)
	no := false
	at := func(ap string) reading.NetworkData {
		d := reading.NewNetworkData()
		d.Clients = []reading.NetClient{{MAC: "00:00:5e:00:53:51", Wired: &no, AP: &ap}}
		return d
	}
	x.sends("openwrt", at("hall"))
	x.av = nil
	x.sends("mikrotik", at("cap1"))              // it got there; openwrt's last reading still lists it
	x.sends("openwrt", reading.NewNetworkData()) // openwrt no longer has it
	x.sends("mikrotik", at("cap1"))
	if slices.Contains(x.av, "disconnected") || !slices.Contains(x.av, "roaming") {
		t.Fatal(x.av)
	}
}
