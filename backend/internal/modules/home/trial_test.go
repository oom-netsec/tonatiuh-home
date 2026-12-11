package home

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/onvif/fakeonvif"
)

// Testing a camera before adding it: it reads what would be read, without saving anything; only to the allowed ports.
func TestTestCamera(t *testing.T) {
	video, _ := fakeRtsp(t, "viewer", "secreto-camara-prueba")
	vh, vp, _ := net.SplitHostPort(video)
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "viewer", Password: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Profiles: []fakeonvif.Profile{{Token: "p1", Name: "Principal", Codec: "H264", Width: 1920, Height: 1080}, {Token: "p2", Name: "Sub", Codec: "H264", Width: 640, Height: 360}},
		URI:      func(string, string) string { return "rtsp://" + vh + ":" + vp + "/sub" }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	onvifP, _ := strconv.Atoi(p)
	videoP, _ := strconv.Atoi(vp)
	ports := []int{onvifP, videoP}
	r := RunTest(ctx, Test{IP: ip, Type: "onvif", Port: onvifP, User: "viewer", Password: "secreto-camara-prueba"}, ports)
	if !r.OK || r.Model != "IPC-1" || r.Version != "V2.1" || r.Serial != "EJ01" || len(r.Profiles) != 2 || r.Chosen != "p2" || r.Codec != "H264" || r.Reason != "" {
		t.Fatalf("%+v", r)
	}
	r = RunTest(ctx, Test{IP: ip, Type: "onvif", Port: onvifP, User: "viewer", Password: "otra"}, ports)
	if r.OK || r.Reason != "credential" {
		t.Fatalf("%+v", r)
	}
	r = RunTest(ctx, Test{IP: ip, Type: "onvif", Port: onvifP, User: "viewer", Password: "secreto-camara-prueba"}, []int{onvifP}) // its video, on a port not allowed
	if r.OK || r.Reason != "other_address" {
		t.Fatalf("%+v", r)
	}
	rpath := "/sub"
	r = RunTest(ctx, Test{IP: vh, Type: "rtsp", Port: videoP, Path: &rpath, User: "viewer", Password: "secreto-camara-prueba"}, ports)
	if !r.OK || r.Codec != "H264" || r.Model != "" {
		t.Fatalf("%+v", r)
	}
	for _, kind := range []string{"tapo", "dahua"} { // audit 0.4 (D4): the same stream the camera module sets up, on its port (554 if none)
		if r = RunTest(ctx, Test{IP: vh, Type: kind, Port: videoP, Channel: 2, User: "viewer", Password: "secreto-camara-prueba"}, ports); !r.OK || r.Codec != "H264" {
			t.Fatalf("%s: %+v", kind, r)
		}
	}
	if r = RunTest(ctx, Test{IP: vh, Type: "dahua", Port: videoP, Channel: 33, User: "viewer", Password: "x"}, ports); r.OK || r.Reason != "not_understood" {
		t.Fatalf("%+v", r)
	}
	if testPath("tapo", 0) != "/stream2" || testPath("dahua", 0) != "/cam/realmonitor?channel=1&subtype=1" || testPath("dahua", 3) != "/cam/realmonitor?channel=3&subtype=1" {
		t.Fatal(testPath("dahua", 0))
	}
	r = RunTest(ctx, Test{IP: vh, Type: "rtsp", Port: 9, Path: &rpath, User: "viewer", Password: "x"}, ports) // port not allowed: not tried
	if r.OK || r.Reason != "other_address" {
		t.Fatalf("%+v", r)
	}
	for _, bad := range []string{"a\"b", "a\nb", ""} {
		if r := RunTest(ctx, Test{IP: vh, Type: "rtsp", Port: videoP, Path: &rpath, User: bad, Password: "x"}, ports); r.OK || r.Reason != "not_understood" {
			t.Errorf("%q: %+v", bad, r)
		}
	}
	// at most 10 s in total, even if the camera never answers
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	_, mp, _ := net.SplitHostPort(l.Addr().String())
	mute, _ := strconv.Atoi(mp)
	ini := time.Now()
	ctx2, end := context.WithTimeout(ctx, 300*time.Millisecond)
	defer end()
	if r := RunTest(ctx2, Test{IP: "127.0.0.1", Type: "onvif", Port: mute, User: "u", Password: "c"}, []int{mute}); r.OK || r.Reason != "not_answering" || time.Since(ini) > 2*time.Second {
		t.Errorf("%+v %v", r, time.Since(ini))
	}
	if TestLimit != 10*time.Second {
		t.Error(TestLimit)
	}
}

// The test travels from the core to the collector as JSON: the password has to arrive as it is (a logging.Secret would arrive hidden).
func TestTestCarriesPassword(t *testing.T) {
	d, _ := json.Marshal(Test{IP: "192.0.2.1", Type: "onvif", User: "u", Password: "secreto-camara-prueba"})
	var p Test
	if json.Unmarshal(d, &p); p.Password != "secreto-camara-prueba" {
		t.Fatal(string(d))
	}
}

// A hostile device that returns the password in what it says about itself and in the URI: what the test answers doesn't carry it.
func TestTestAgainstHostileA(t *testing.T) {
	const keyName = "secreto-camara-hostil"
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "viewer", Password: keyName, Info: [4]string{keyName, "modelo " + keyName, keyName, keyName},
		Profiles: []fakeonvif.Profile{{Token: keyName, Name: keyName, Codec: keyName, Width: 1, Height: 1}},
		URI:      func(h, _ string) string { return "rtsp://viewer:" + keyName + "@" + h + ":554/" + keyName }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	n, _ := strconv.Atoi(p)
	r := RunTest(ctx, Test{IP: ip, Type: "onvif", Port: n, User: "viewer", Password: keyName}, []int{n, 554})
	d, _ := json.Marshal(r)
	if strings.Contains(string(d), keyName) {
		t.Fatal(string(d))
	}
	if r.Reason != "other_address" || r.Vendor != "‹hidden›" { // a URI with user and password is not accepted
		t.Fatalf("%+v", r)
	}
}
