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
	sock, llave := filepath.Join(d, "e.sock"), filepath.Join(d, "llave")
	os.WriteFile(llave, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := filepath.Join(d, "ejecutor.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "llave": "`+llave+`", "diario": "`+filepath.Join(d, "acciones.jsonl")+`"}`), 0o600) // sin pin: va junto al diario
	c, ctx, _ := lanzar(t, cfg, sock, llave)
	var salud map[string]bool
	c.Pedir(ctx, "GET", "/salud", nil, &salud)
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
	if i, err := os.Stat(filepath.Join(d, "pin.env")); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal("sin «pin» en la configuración, el archivo va junto al diario", err)
	}
}

// Un switch a medias (sin lan, sin protegidos o sin credenciales SNMP) no detiene al ejecutor: arranca sin switch y lo dice.
func TestSwitchAMedias(t *testing.T) {
	for _, extra := range []string{`"switch": "192.0.2.2"`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"]`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"], "protegidos": "/no/existe.json"`, `"bambu": {"servidor": "otro.example:8883"}`, `"ewc": {"direccion": "192.0.2.3:22"}`} {
		d := t.TempDir()
		sock, llave := filepath.Join(d, "e.sock"), filepath.Join(d, "llave")
		os.WriteFile(llave, []byte(strings.Repeat("k", 32)), 0o600)
		cfg := filepath.Join(d, "ejecutor.json")
		os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "llave": "`+llave+`", "diario": "`+filepath.Join(d, "acciones.jsonl")+`", `+extra+`}`), 0o600)
		c, ctx, termino := lanzar(t, cfg, sock, llave)
		var sw []string
		if err := c.Pedir(ctx, "GET", "/switches", nil, &sw); err != nil || len(sw) != 0 {
			t.Error(extra, sw, err)
		}
		_ = termino
	}
}


// lanzar el ejecutor con esa configuración y esperar a que conteste. Cada uno escucha en su socket; se quedan hasta que acaba el proceso.
func lanzar(t *testing.T, cfg, sock, llave string) (*firma.Cliente, context.Context, chan error) {
	t.Helper()
	termino := make(chan error, 1)
	go func() { termino <- correr(cfg, slog.New(slog.DiscardHandler)) }()
	l, _ := firma.LeerLlave(llave)
	c := firma.NuevoCliente(sock, l)
	ctx, fin := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(fin)
	for c.Pedir(ctx, "GET", "/salud", nil, &map[string]bool{}) != nil {
		select {
		case err := <-termino:
			t.Fatal("no arrancó:", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return c, ctx, termino
}
