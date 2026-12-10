package server

import (
	"testing"

	"tonatiuh/backend/internal/devices"
)

// 0.4: the supported-device catalog, read only, for whoever is signed in; an upcoming connector shows as not available.
func TestSupportedDevices(t *testing.T) {
	b := newBench(t)
	var l []struct {
		Id, Brand, Connector, Guide string
		Available                   bool
		Models, Sees, Misses, Steps []string
		Verified                    *struct{ Level, TestedOn, Tonatiuh string }
		Texts                       map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/connectors/devices", role: "viewer"}, &l)
	if len(l) != len(devices.List()) || l[0].Id != devices.List()[0].ID {
		t.Fatal(len(l))
	}
	by := map[string]int{}
	for i, x := range l {
		by[x.Id] = i
	}
	if x := l[by["cisco_ewc"]]; !x.Available || x.Connector != "cisco-ewc" || x.Verified != nil || x.Texts["misses.0"].Key != "device.cisco_ewc.misses.0" || x.Texts["steps.2"].Key != "device.cisco_ewc.steps.2" || len(x.Steps) != 3 {
		t.Errorf("%+v", x)
	}
	if x := l[by["openwrt"]]; x.Available || x.Verified != nil {
		t.Errorf("upcoming: %+v", x)
	}
	if x := l[by["upnp_modem"]]; x.Verified == nil || x.Verified.Level != "hardware" || x.Verified.Tonatiuh == "" {
		t.Errorf("%+v", x)
	}
	if r := b.ask(req{method: "GET", rpath: "/api/v1/connectors/devices"}); r.Code != 401 {
		t.Fatal(r.Code)
	}
	if r := b.ask(req{method: "PUT", rpath: "/api/v1/connectors/devices", role: "admin"}); r.Code != 405 && r.Code != 404 {
		t.Fatal("read only", r.Code)
	}
}
