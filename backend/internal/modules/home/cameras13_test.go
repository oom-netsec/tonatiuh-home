package home

import (
	"context"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/onvif/fakeonvif"
	"tonatiuh/backend/internal/reading"
)

// An rtsp camera goes to go2rtc with its path and port, and liveness is checked on that port.
func TestCameraRtsp(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "cameras")}
	var touched []int
	c := cameras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		touched = append(touched, p)
		return 0, nil
	})
	a.Set(cameraID, Credential{"u", "secreta"})
	o := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.10", Type: "rtsp", Path: "/stream1?x=1", Port: 8554, Stream: cameraID}}}
	x, err := c.Read(ctx, o)
	if err != nil || g.streams[cameraID] != "rtsp://u:secreta@192.0.2.10:8554/stream1?x=1" || !x.([]reading.CameraData)[0].OK || !slices.Equal(touched, []int{8554}) {
		t.Fatal(g.streams, touched, err)
	}
	o.Cameras[0].Port = 0 // without it, 554
	c.Read(ctx, o)
	if g.streams[cameraID] != "rtsp://u:secreta@192.0.2.10:554/stream1?x=1" {
		t.Fatal(g.streams)
	}
}

// An onvif camera: its URL is asked once (not on every 15 s pass), with the lowest-resolution profile unless another is requested;
// its version comes out, and a failing one doesn't get in the way of the others.
func TestCameraOnvif(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "viewer", Password: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Profiles: []fakeonvif.Profile{{Token: "p1", Name: "Principal", Codec: "H264", Width: 1920, Height: 1080}, {Token: "p2", Name: "Sub", Codec: "H264", Width: 640, Height: 360}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "cameras")}
	var touched []int
	c := cameras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		touched = append(touched, p)
		return 0, nil
	})
	a.Set(cameraID, Credential{"viewer", "secreto-camara-prueba"})
	a.Set(otherID, Credential{"viewer", "otra-que-no-es"})
	o := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}, {Device: otherID, IP: ip, Type: "onvif", Port: port, Stream: otherID}}}
	x, err := c.Read(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	d := x.([]reading.CameraData)
	if g.streams[cameraID] != "rtsp://viewer:secreto-camara-prueba@"+ip+":554/p2" || !d[0].OK || d[0].Version == nil || d[0].Version.Model != "IPC-1" || d[0].Version.Version != "V2.1" || d[0].Version.Source != "onvif" {
		t.Fatalf("%+v %v", d, g.streams)
	}
	if _, there := g.streams[otherID]; there || d[1].OK { // bad password: no stream, and it doesn't get in the way
		t.Fatal(g.streams, d)
	}
	if !slices.Contains(touched, 554) {
		t.Error("liveness is checked on its video port", touched)
	}
	before := len(cam.Requested())
	c.Restore(ctx, o)
	c.Read(ctx, o)
	n := 0
	for _, op := range cam.Requested()[before:] {
		if op == "GetStreamUri" {
			n++
		}
	}
	if n > 1 { // the good one isn't asked again; the bad one, at most once per reading
		t.Error(cam.Requested()[before:])
	}
	profile := "p1"
	o.Cameras[0].Profile = profile // changed in the inventory: asked again
	c.Read(ctx, o)
	if g.streams[cameraID] != "rtsp://viewer:secreto-camara-prueba@"+ip+":554/p1" {
		t.Fatal(g.streams)
	}
}

// An ONVIF camera that gives its video on a port that is neither the stream's nor in the list: no stream.
func TestCameraOnvifOddPort(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "viewer", Password: "c", Profiles: []fakeonvif.Profile{{Token: "p1", Name: "x", Codec: "H264", Width: 1, Height: 1}},
		URI: func(h, _ string) string { return "rtsp://" + h + ":9999/x" }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "cameras")}
	c := cameras(t, g, a, nil, good)
	a.Set(cameraID, Credential{"viewer", "c"})
	c.Read(ctx, reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}}})
	if _, there := g.streams[cameraID]; there {
		t.Fatal(g.streams)
	}
	r := RunTest(ctx, Test{IP: ip, Type: "onvif", Port: port, User: "viewer", Password: "c"}, []int{port, 9998})
	if r.OK || r.Reason != "other_address" {
		t.Fatalf("%+v", r)
	}
}

// A down ONVIF camera doesn't hold up the others: they are asked at once, each with its own limit.
func TestCamerasOnvifInParallel(t *testing.T) {
	before := limitOnvif
	limitOnvif = 400 * time.Millisecond
	t.Cleanup(func() { limitOnvif = before })
	mute, err := net.Listen("tcp", "127.0.0.1:0") // accepts and doesn't answer
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mute.Close() })
	_, mp, _ := strings.Cut(mute.Addr().String(), ":")
	pm, _ := strconv.Atoi(mp)
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "viewer", Password: "c", Profiles: []fakeonvif.Profile{{Token: "p1", Name: "x", Codec: "H264", Width: 1, Height: 1}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "cameras")}
	c := cameras(t, g, a, nil, good)
	const third = "0197a000-0000-7000-8000-000000000003"
	const fourth = "0197a000-0000-7000-8000-000000000004"
	for _, id := range []string{cameraID, otherID, third, fourth} {
		a.Set(id, Credential{"viewer", "c"})
	}
	o := reading.Orders{Cameras: []reading.Camera{{Device: otherID, IP: "127.0.0.1", Type: "onvif", Port: pm, Stream: otherID}, {Device: third, IP: "127.0.0.1", Type: "onvif", Port: pm, Stream: third},
		{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}, {Device: fourth, IP: "192.0.2.12", Type: "tapo", Stream: fourth}}}
	ini := time.Now()
	if _, err := c.Read(ctx, o); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(ini); d > 2*limitOnvif { // two mute ones in a row would be 2 limits, plus the good one
		t.Error("one after another:", d)
	}
	if g.streams[cameraID] == "" || g.streams[fourth] == "" {
		t.Fatal(g.streams)
	}
}

// If the core says the password is missing (the IP changed without a PIN), the saved one isn't used: it would go to the new address.
func TestWithoutSecretNotSavedUses(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "cameras")}
	c := cameras(t, g, a, nil, func(context.Context, string, int) (time.Duration, error) { return 0, nil })
	a.Set(cameraID, Credential{"u", "secreta"})
	o := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.99", Type: "rtsp", Path: "/stream1", Stream: cameraID, NoSecret: true}}}
	c.Read(ctx, o)
	if strings.Contains(g.streams[cameraID], "secreta") {
		t.Fatal(g.streams)
	}
}
