package server

import (
	"os"

	"encoding/json"
	"go.yaml.in/yaml/v4"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/wsd"
)

// An rtsp or onvif stream is enrolled and read back with its own fields; a Tapo one comes out as today (no path, port or profile).
func TestEnrollOfGenericCamera(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct {
		Id      string
		Streams []map[string]any
	}
	b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Patio", "type": "camera",
		"streams": []map[string]any{{"type": "rtsp", "channel": nil, "secret": "missing", "path": "/stream1", "port": 8554}}}}, &e)
	if len(e.Streams) != 1 || e.Streams[0]["path"] != "/stream1" || e.Streams[0]["port"] != float64(8554) {
		t.Fatalf("%+v", e)
	}
	b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Pasillo", "type": "camera",
		"streams": []map[string]any{{"type": "onvif", "channel": nil, "secret": "missing", "profile": "perfil_2"}}}}, &e)
	if e.Streams[0]["profile"] != "perfil_2" {
		t.Fatalf("%+v", e)
	}
	w := b.ask(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Garaje", "type": "camera",
		"streams": []map[string]any{{"type": "tapo", "channel": nil, "secret": "missing"}}}})
	var x struct{ Streams []json.RawMessage }
	json.Unmarshal(w.Body.Bytes(), &x)
	if w.Code != 201 || len(x.Streams) != 1 || strings.Contains(string(x.Streams[0]), "path") || strings.Contains(string(x.Streams[0]), "profile") {
		t.Fatal(w.Code, w.Body)
	}
}

// Testing a camera: only a home IP; what the collector answers, with its reason in two languages; the password does not come back.
func TestTestCamera(t *testing.T) {
	b := newBench(t)
	b.fill()
	body := func(ip string) map[string]any {
		return map[string]any{"ip": ip, "type": "onvif", "user": "viewer", "password": "secreto-camara-prueba"}
	}
	for _, ip := range []string{"8.8.8.8", "10.9.9.9", "127.0.0.1", "192.0.2.0", "192.0.2.255"} {
		if w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "admin", body: body(ip)}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.camera.ip_outside") {
			t.Errorf("%s: %d %s", ip, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "admin", body: map[string]any{"ip": "192.0.2.40", "type": "rtsp", "path": "/s?pwd=x", "user": "u", "password": "c"}}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.device.path_with_secret") {
		t.Error(w.Code, w.Body)
	}
	if len(b.re.testedOne) != 0 {
		t.Fatal("it tested outside the home or with the password in the path", b.re.testedOne)
	}
	b.re.test = home.Result{Reason: "credential", Profiles: []home.TestProfile{}, Basic: true}
	var r struct {
		Ok, Basic bool
		Reason    *string
		Texts     map[string]struct{ Key string }
	}
	w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "admin", body: body("192.0.2.40")})
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || r.Ok || !r.Basic || r.Reason == nil || *r.Reason != "The camera rejected the user or password" || r.Texts["reason"].Key != "camera.test.credential" {
		t.Fatal(w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "secreto-camara-prueba") || len(b.re.testedOne) != 1 || b.re.testedOne[0].Password != "secreto-camara-prueba" {
		t.Fatal(w.Body, b.re.testedOne)
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "viewer", body: body("192.0.2.40")}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// Every reason a camera test can give has its text, the same as the catalog's (basic_unencrypted was missing: reason null, no text).
func TestEveryCameraTestReasonHasItsText(t *testing.T) {
	d, err := os.ReadFile("../../../contract/texts/en.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var en map[string]any
	if err := yaml.Unmarshal(d, &en); err != nil {
		t.Fatal(err)
	}
	n := 0
	for k, v := range en {
		if r, ok := strings.CutPrefix(k, "camera.test."); ok {
			n++
			if testReasons[r] != v {
				t.Errorf("%s: %q, the catalog says %q", r, testReasons[r], v)
			}
		}
	}
	if n != len(testReasons) || testReasons["basic_unencrypted"] == "" {
		t.Fatal(n, len(testReasons))
	}
	b := newBench(t)
	b.fill()
	b.re.test = home.Result{Reason: "basic_unencrypted", Profiles: []home.TestProfile{}, Basic: true}
	var r struct {
		Reason *string
		Texts  map[string]struct{ Key string }
	}
	w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "admin", body: map[string]any{"ip": "192.0.2.40", "type": "onvif", "user": "u", "password": "c"}})
	json.Unmarshal(w.Body.Bytes(), &r)
	if r.Reason == nil || r.Texts["reason"].Key != "camera.test.basic_unencrypted" {
		t.Fatal(w.Body)
	}
}

// One test at a time in the whole home.
func TestTestAToTime(t *testing.T) {
	b := newBench(t)
	b.fill()
	underTest.Lock()
	defer underTest.Unlock()
	w := b.ask(req{method: "POST", rpath: "/api/v1/cameras/test", role: "admin", body: map[string]any{"ip": "192.0.2.40", "type": "onvif", "user": "u", "password": "c"}})
	if w.Code != 429 || !strings.Contains(w.Body.String(), "error.camera.test_one") {
		t.Fatal(w.Code, w.Body)
	}
}

// Discover only proposes: each one says whether it already is a device (by its IP or its MAC).
func TestDiscoveredCameras(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Patio", "type": "camera",
		"interfaces": []any{map[string]any{"mac": mac(70), "ipMode": "fixed", "expectedIp": "192.0.2.40"}}}}, &e)
	now := time.Now().UTC().Truncate(time.Second)
	b.re.wsd = wsd.Result{Asked: now, Cameras: []wsd.Camera{{IP: "192.0.2.40", Port: 80, Name: "Camara patio", Seen: now}, {IP: "192.0.2.41", Port: 8000, Hardware: "IPC-EJ", Seen: now}}}
	for _, p := range []req{{method: "GET", rpath: "/api/v1/cameras/discovered", role: "admin"}, {method: "POST", rpath: "/api/v1/cameras/discover", role: "admin"}} {
		var r struct {
			When *time.Time
			Data []struct {
				Ip, Mac, Name, Hardware, Device *string
				Port                            int
			}
		}
		b.good(p, &r)
		if r.When == nil || !r.When.Equal(now) || len(r.Data) != 2 || *r.Data[0].Device != e.Id || *r.Data[0].Name != "Camara patio" || r.Data[0].Hardware != nil ||
			r.Data[1].Device != nil || r.Data[1].Port != 8000 || *r.Data[1].Hardware != "IPC-EJ" {
			t.Errorf("%s: %+v", p.rpath, r)
		}
	}
	b.re.wsd = wsd.Result{}
	var r struct {
		When *time.Time
		Data []any
	}
	b.good(req{method: "GET", rpath: "/api/v1/cameras/discovered", role: "admin"}, &r)
	if r.When != nil || r.Data == nil {
		t.Errorf("%+v", r)
	}
}
