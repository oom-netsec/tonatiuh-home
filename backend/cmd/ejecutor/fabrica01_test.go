package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ordenes"
)

// 0.1: con la configuración de fábrica (sin switch, EWC, Bambu ni TFTP) el ejecutor arranca sano; cada escritura dice no_configurado y el
// PIN del primer arranque se fija igual.
func TestArrancaSinAparatos(t *testing.T) {
	d := t.TempDir()
	sock, llave, pin := filepath.Join(d, "e.sock"), filepath.Join(d, "llave"), filepath.Join(d, "pin.env")
	os.WriteFile(llave, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := filepath.Join(d, "ejecutor.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "llave": "`+llave+`", "pin": "`+pin+`", "diario": "`+filepath.Join(d, "acciones.jsonl")+`"}`), 0o600)
	termino := make(chan error, 1)
	go func() { termino <- correr(cfg, slog.New(slog.DiscardHandler)) }()
	l, _ := firma.LeerLlave(llave)
	c := firma.NuevoCliente(sock, l)
	ctx, fin := context.WithTimeout(t.Context(), 5*time.Second)
	defer fin()
	var salud map[string]bool
	for c.Pedir(ctx, "GET", "/salud", nil, &salud) != nil {
		select {
		case err := <-termino:
			t.Fatal("no arrancó:", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if salud["pin"] {
		t.Fatal("sin PIN todavía")
	}
	for _, x := range []struct {
		metodo, ruta string
		datos        any
	}{
		{"POST", "/acciones", ordenes.Accion{ID: "0197a000-0000-7000-8000-000000000001", Accion: "apagar", Puerto: new("Gi0/1"), PIN: "24681357"}},
		{"GET", "/disponibles", nil},
		{"POST", "/wifi", ordenes.Bloqueo{ID: "0197a000-0000-7000-8000-000000000002", Accion: "bloquear", MAC: "00:00:5e:00:53:09", PIN: "24681357", Origen: "192.0.2.9", Confirmado: true}},
		{"POST", "/luz", ordenes.Luz{Encendida: true}},
	} {
		err := c.Pedir(ctx, x.metodo, x.ruta, x.datos, nil)
		if f := fallo.De(err); f == nil || f.HTTP != 503 {
			t.Errorf("%s %s: %v", x.metodo, x.ruta, err)
		}
	}
	var sw []string
	if err := c.Pedir(ctx, "GET", "/switches", nil, &sw); err != nil || len(sw) != 0 {
		t.Error("sin switch no hay a cuál escribir", sw, err)
	}
	if err := c.Pedir(ctx, "POST", "/pin/fijar", ordenes.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Pedir(ctx, "POST", "/pin", ordenes.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal("el PIN fijado vale", err)
	}
}
