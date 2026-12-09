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

// Una cámara rtsp va a go2rtc con su ruta y su puerto, y la viva se toca en ese puerto.
func TestCameraRtsp(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	var touched []int
	c := cameras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		touched = append(touched, p)
		return 0, nil
	})
	a.Set(cameraID, Credential{"u", "secreta"})
	or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.10", Type: "rtsp", Path: "/stream1?x=1", Port: 8554, Stream: cameraID}}}
	x, err := c.Read(ctx, or)
	if err != nil || g.streams[cameraID] != "rtsp://u:secreta@192.0.2.10:8554/stream1?x=1" || !x.([]reading.CameraData)[0].OK || !slices.Equal(touched, []int{8554}) {
		t.Fatal(g.streams, touched, err)
	}
	or.Cameras[0].Port = 0 // sin él, 554
	c.Read(ctx, or)
	if g.streams[cameraID] != "rtsp://u:secreta@192.0.2.10:554/stream1?x=1" {
		t.Fatal(g.streams)
	}
}

// Una cámara onvif: se le pregunta la URL una vez (no en cada repaso de 15 s), con el perfil de menor resolución si no se pide otro;
// sale su versión, y una que falla no estorba a las demás.
func TestCameraOnvif(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Profiles: []fakeonvif.Profile{{Token: "p1", Name: "Principal", Codec: "H264", Width: 1920, Height: 1080}, {Token: "p2", Name: "Sub", Codec: "H264", Width: 640, Height: 360}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	var touched []int
	c := cameras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		touched = append(touched, p)
		return 0, nil
	})
	a.Set(cameraID, Credential{"lector", "secreto-camara-prueba"})
	a.Set(otherID, Credential{"lector", "otra-que-no-es"})
	or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}, {Device: otherID, IP: ip, Type: "onvif", Port: port, Stream: otherID}}}
	x, err := c.Read(ctx, or)
	if err != nil {
		t.Fatal(err)
	}
	d := x.([]reading.CameraData)
	if g.streams[cameraID] != "rtsp://lector:secreto-camara-prueba@"+ip+":554/p2" || !d[0].OK || d[0].Version == nil || d[0].Version.Model != "IPC-1" || d[0].Version.Version != "V2.1" || d[0].Version.Source != "onvif" {
		t.Fatalf("%+v %v", d, g.streams)
	}
	if _, there := g.streams[otherID]; there || d[1].OK { // contraseña mala: sin flujo, y no estorba
		t.Fatal(g.streams, d)
	}
	if !slices.Contains(touched, 554) {
		t.Error("la viva se toca en el puerto de su video", touched)
	}
	before := len(cam.Requested())
	c.Restore(ctx, or)
	c.Read(ctx, or)
	n := 0
	for _, op := range cam.Requested()[before:] {
		if op == "GetStreamUri" {
			n++
		}
	}
	if n > 1 { // la buena no se vuelve a preguntar; la mala, a lo más una vez por lectura
		t.Error(cam.Requested()[before:])
	}
	profile := "p1"
	or.Cameras[0].Profile = profile // cambió en el inventario: se vuelve a preguntar
	c.Read(ctx, or)
	if g.streams[cameraID] != "rtsp://lector:secreto-camara-prueba@"+ip+":554/p1" {
		t.Fatal(g.streams)
	}
}

// Una cámara ONVIF que da su video en un puerto que no es del flujo ni de la lista: sin flujo.
func TestCameraOnvifOddPort(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", Profiles: []fakeonvif.Profile{{Token: "p1", Name: "x", Codec: "H264", Width: 1, Height: 1}},
		URI: func(h, _ string) string { return "rtsp://" + h + ":9999/x" }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	c := cameras(t, g, a, nil, good)
	a.Set(cameraID, Credential{"lector", "c"})
	c.Read(ctx, reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}}})
	if _, there := g.streams[cameraID]; there {
		t.Fatal(g.streams)
	}
	r := RunTest(ctx, Test{IP: ip, Type: "onvif", Port: port, User: "lector", Password: "c"}, []int{port, 9998})
	if r.OK || r.Reason != "otra_direccion" {
		t.Fatalf("%+v", r)
	}
}

// Una cámara ONVIF caída no frena a las demás: se les pregunta a la vez, cada una con su tope.
func TestCamerasOnvifInParallel(t *testing.T) {
	before := limitOnvif
	limitOnvif = 400 * time.Millisecond
	t.Cleanup(func() { limitOnvif = before })
	mute, err := net.Listen("tcp", "127.0.0.1:0") // acepta y no contesta
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mute.Close() })
	_, mp, _ := strings.Cut(mute.Addr().String(), ":")
	pm, _ := strconv.Atoi(mp)
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", Profiles: []fakeonvif.Profile{{Token: "p1", Name: "x", Codec: "H264", Width: 1, Height: 1}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	c := cameras(t, g, a, nil, good)
	const third = "0197a000-0000-7000-8000-000000000003"
	const fourth = "0197a000-0000-7000-8000-000000000004"
	for _, id := range []string{cameraID, otherID, third, fourth} {
		a.Set(id, Credential{"lector", "c"})
	}
	or := reading.Orders{Cameras: []reading.Camera{{Device: otherID, IP: "127.0.0.1", Type: "onvif", Port: pm, Stream: otherID}, {Device: third, IP: "127.0.0.1", Type: "onvif", Port: pm, Stream: third},
		{Device: cameraID, IP: ip, Type: "onvif", Port: port, Stream: cameraID}, {Device: fourth, IP: "192.0.2.12", Type: "tapo", Stream: fourth}}}
	ini := time.Now()
	if _, err := c.Read(ctx, or); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(ini); d > 2*limitOnvif { // dos mudas una tras otra serían 2 topes, más la buena
		t.Error("una tras otra:", d)
	}
	if g.streams[cameraID] == "" || g.streams[fourth] == "" {
		t.Fatal(g.streams)
	}
}

// Si el núcleo dice que la contraseña falta (cambió la IP sin PIN), la guardada no se usa: iría a la dirección nueva.
func TestWithoutSecretNotSavedUses(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	c := cameras(t, g, a, nil, func(context.Context, string, int) (time.Duration, error) { return 0, nil })
	a.Set(cameraID, Credential{"u", "secreta"})
	or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.99", Type: "rtsp", Path: "/stream1", Stream: cameraID, NoSecret: true}}}
	c.Read(ctx, or)
	if strings.Contains(g.streams[cameraID], "secreta") {
		t.Fatal(g.streams)
	}
}
