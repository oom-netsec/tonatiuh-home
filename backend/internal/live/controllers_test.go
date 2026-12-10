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
	bad := reading.NewNetworkData()
	bad.Clients = append(bad.Clients, reading.NetClient{MAC: "not-a-mac"})
	if _, err := x.batch("mikrotik", bad, ""); err == nil {
		t.Fatal("a client without a valid MAC is refused")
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
}
