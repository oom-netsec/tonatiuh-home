package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/discover"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/wsd"
)

// Lo que contesta WS-Discovery va a la carpeta que lee el recolector: /camaras/descubiertas lo ve sin más.
func TestCameraOnviFaCameras(t *testing.T) {
	d := t.TempDir()
	n := 0
	ask := func(context.Context) (wsd.Result, error) {
		n++
		return wsd.Result{Asked: time.Now().UTC(), Cameras: []wsd.Camera{{IP: "192.0.2.64", Port: 80, Name: "Cámara ejemplo"}}}, nil
	}
	if err := serveRequest(t.Context(), d, ask); err != nil || n != 0 {
		t.Fatal("sin «pedir» no se pregunta", err, n)
	}
	os.WriteFile(filepath.Join(d, wsd.Request), nil, 0o660)
	if err := serveRequest(t.Context(), d, ask); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	r, err := wsd.Read(d)
	if err != nil || len(r.Cameras) != 1 || r.Cameras[0].IP != "192.0.2.64" {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(filepath.Join(d, wsd.Request)); !os.IsNotExist(err) {
		t.Fatal("el pedido se quita al contestar")
	}
}

// El socket entrega la última vuelta, como lectura.DatosObservados; solo GET.
func TestSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	e := &state{}
	e.set([]discover.Device{{IP: "192.0.2.40", MAC: "00:00:5e:00:53:a0", Name: "Equipo 1"}}, netip.MustParsePrefix("192.0.2.0/24"), netip.MustParseAddr("192.0.2.1"))
	l, err := listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(l, e)
	defer l.Close()
	if i, _ := os.Stat(sock); i.Mode().Perm() != 0o660 {
		t.Fatal(i.Mode())
	}
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	w, err := c.Get("http://descubridor/observados")
	if err != nil {
		t.Fatal(err)
	}
	var x reading.ObservedData
	json.NewDecoder(w.Body).Decode(&x)
	if len(x.Devices) != 1 || x.Devices[0].Name != "Equipo 1" || x.Network != "192.0.2.0/24" || x.Gateway != "192.0.2.1" { // 0.2: también la subred
		t.Fatal(x)
	}
	if w, _ := c.Post("http://descubridor/observados", "", nil); w.StatusCode != 405 {
		t.Fatal(w.StatusCode)
	}
}
