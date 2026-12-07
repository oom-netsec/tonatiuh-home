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

	"tonatiuh/backend/internal/descubre"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/wsd"
)

// Lo que contesta WS-Discovery va a la carpeta que lee el recolector: /camaras/descubiertas lo ve sin más.
func TestCamaraONVIFaCamaras(t *testing.T) {
	d := t.TempDir()
	n := 0
	preguntar := func(context.Context) (wsd.Resultado, error) {
		n++
		return wsd.Resultado{Preguntado: time.Now().UTC(), Camaras: []wsd.Camara{{IP: "192.0.2.64", Puerto: 80, Nombre: "Cámara ejemplo"}}}, nil
	}
	if err := atenderPedido(t.Context(), d, preguntar); err != nil || n != 0 {
		t.Fatal("sin «pedir» no se pregunta", err, n)
	}
	os.WriteFile(filepath.Join(d, wsd.Pedir), nil, 0o660)
	if err := atenderPedido(t.Context(), d, preguntar); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	r, err := wsd.Leer(d)
	if err != nil || len(r.Camaras) != 1 || r.Camaras[0].IP != "192.0.2.64" {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(filepath.Join(d, wsd.Pedir)); !os.IsNotExist(err) {
		t.Fatal("el pedido se quita al contestar")
	}
}

// El socket entrega la última vuelta, como lectura.DatosObservados; solo GET.
func TestSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	e := &estado{}
	e.poner([]descubre.Equipo{{IP: "192.0.2.40", MAC: "00:00:5e:00:53:a0", Nombre: "Equipo 1"}}, netip.MustParsePrefix("192.0.2.0/24"), netip.MustParseAddr("192.0.2.1"))
	l, err := escuchar(sock)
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
	var x lectura.DatosObservados
	json.NewDecoder(w.Body).Decode(&x)
	if len(x.Equipos) != 1 || x.Equipos[0].Nombre != "Equipo 1" || x.Red != "192.0.2.0/24" || x.Puerta != "192.0.2.1" { // 0.2: también la subred
		t.Fatal(x)
	}
	if w, _ := c.Post("http://descubridor/observados", "", nil); w.StatusCode != 405 {
		t.Fatal(w.StatusCode)
	}
}
