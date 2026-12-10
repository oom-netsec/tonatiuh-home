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
