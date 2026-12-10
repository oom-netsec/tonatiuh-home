package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/wsd"
)

// A new installation, nothing imported: there is no prefix in the inventory, and the home network is the subnet discovery reports. An
// imported prefix still wins.
func TestNetworkOfHomeWithoutImport(t *testing.T) {
	b := newBench(t)
	now := time.Now().UTC()
	b.re.wsd = wsd.Result{Asked: now, Cameras: []wsd.Camera{{IP: "192.0.2.40", Port: 80, Seen: now}, {IP: "198.51.100.5", Port: 80, Seen: now}}}
	discovered := func() string {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/cameras/discovered", role: "admin"})
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	test := func(ip string) bool { // is it refused for being outside the home?
		t.Helper()
		w := b.ask(req{method: "POST", rpath: prefix + "/cameras/test", role: "admin", body: map[string]any{"ip": ip, "type": "onvif", "user": "viewer", "password": "secreto-camara-prueba"}})
		return strings.Contains(w.Body.String(), "error.camera.ip_outside")
	}
	if s := discovered(); strings.Contains(s, "192.0.2.40") {
		t.Fatal("with no known network, none:", s)
	}
	b.batch(reading.ObservedSet, reading.ObservedData{Network: "192.0.2.0/24", Devices: []reading.Observed{}}, 0)
	if s := discovered(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("those in discovery's subnet, and only those:", s)
	}
	if !test("198.51.100.5") || test("192.0.2.40") {
		t.Fatal("only what is in the subnet is tested")
	}
	for _, bad := range []string{"0.0.0.0/0", "basura", ""} { // a useless one doesn't erase the good one
		b.batch(reading.ObservedSet, reading.ObservedData{Network: bad, Devices: []reading.Observed{}}, 0)
	}
	if s := discovered(); !strings.Contains(s, "192.0.2.40") {
		t.Fatal("the last good one stayed:", s)
	}
	b.fill() // imports the network: the inventory's wins
	b.batch(reading.ObservedSet, reading.ObservedData{Network: "198.51.100.0/24", Devices: []reading.Observed{}}, 0)
	if s := discovered(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("the imported prefix wins:", s)
	}
}

// From 0.1 to 0.2: the settings file was in the data folder; if the settings folder has none, it is copied (0640, the collector reads
// it by group), noted in the audit log, and the old one stays. Only once.
func TestSettingsFrom01MoveToTheirFolder(t *testing.T) {
	b := newBench(t)
	old, newer := filepath.Join(b.data, SettingsFile), filepath.Join(b.settings, SettingsFile)
	os.WriteFile(old, []byte(`{"language":"en","speed":false}`), 0o600)
	if err := b.s.MoveSettings(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := os.ReadFile(newer)
	i, _ := os.Stat(newer)
	if err != nil || string(d) != `{"language":"en","speed":false}` || i.Mode().Perm() != 0o640 {
		t.Fatal(string(d), err, i)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("the old one stays")
	}
	os.WriteFile(old, []byte(`{"language":"es"}`), 0o600)
	if err := b.s.MoveSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(newer); string(d) != `{"language":"en","speed":false}` {
		t.Fatal("with settings in their folder, it is not touched:", string(d))
	}
	a, _ := b.bit.Page(ctx, 0, 50)
	n := 0
	for _, x := range a {
		if x.What == "settings moved" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("one audit entry:", n)
	}
}
