package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
)

// 0.1: con la configuración de fábrica (sin switch, EWC, Bambu ni TFTP) el ejecutor arranca sano; cada escritura dice no_configurado y el
// PIN del primer arranque se fija igual.
func TestStartsWithoutDevices(t *testing.T) {
	d := t.TempDir()
	sock, key := filepath.Join(d, "e.sock"), filepath.Join(d, "key")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := filepath.Join(d, "executor.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "key": "`+key+`", "diario": "`+filepath.Join(d, "actions.jsonl")+`"}`), 0o600) // sin pin: va junto al diario
	c, ctx, _ := launch(t, cfg, sock, key)
	var health map[string]bool
	c.Request(ctx, "GET", "/health", nil, &health)
	if health["pin"] {
		t.Fatal("sin PIN todavía")
	}
	for _, x := range []struct {
		method, rpath string
		data          any
	}{
		{method: "POST", rpath: "/actions", data: orders.Action{ID: "0197a000-0000-7000-8000-000000000001", Action: "off", Port: new("Gi0/1"), PIN: "24681357"}},
		{method: "GET", rpath: "/available", data: nil},
		{method: "POST", rpath: "/wifi", data: orders.Block{ID: "0197a000-0000-7000-8000-000000000002", Action: "block", MAC: "00:00:5e:00:53:09", PIN: "24681357", Origin: "192.0.2.9", Confirmed: true}},
		{method: "POST", rpath: "/light", data: orders.Light{On: true}},
	} {
		err := c.Request(ctx, x.method, x.rpath, x.data, nil)
		if f := fault.From(err); f == nil || f.HTTP != 503 {
			t.Errorf("%s %s: %v", x.method, x.rpath, err)
		}
	}
	var sw []string
	if err := c.Request(ctx, "GET", "/switches", nil, &sw); err != nil || len(sw) != 0 {
		t.Error("sin switch no hay a cuál escribir", sw, err)
	}
	if err := c.Request(ctx, "POST", "/pin/set", orders.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Request(ctx, "POST", "/pin", orders.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal("el PIN fijado vale", err)
	}
	if i, err := os.Stat(filepath.Join(d, "pin.env")); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal("sin «pin» en la configuración, el archivo va junto al diario", err)
	}
}

// Un switch a medias (sin lan, sin protegidos o sin credenciales SNMP) no detiene al ejecutor: arranca sin switch y lo dice.
func TestSwitchToAverages(t *testing.T) {
	for _, extra := range []string{`"switch": "192.0.2.2"`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"]`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"], "protegidos": "/no/existe.json"`, `"bambu": {"servidor": "otro.example:8883"}`, `"ewc": {"direccion": "192.0.2.3:22"}`} {
		d := t.TempDir()
		sock, key := filepath.Join(d, "e.sock"), filepath.Join(d, "key")
		os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
		cfg := filepath.Join(d, "executor.json")
		os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "key": "`+key+`", "diario": "`+filepath.Join(d, "actions.jsonl")+`", `+extra+`}`), 0o600)
		c, ctx, term := launch(t, cfg, sock, key)
		var sw []string
		if err := c.Request(ctx, "GET", "/switches", nil, &sw); err != nil || len(sw) != 0 {
			t.Error(extra, sw, err)
		}
		_ = term
	}
}

// lanzar el ejecutor con esa configuración y esperar a que conteste. Cada uno escucha en su socket; se quedan hasta que acaba el proceso.
func launch(t *testing.T, cfg, sock, key string) (*signing.Client, context.Context, chan error) {
	t.Helper()
	term := make(chan error, 1)
	go func() { term <- run(cfg, slog.New(slog.DiscardHandler)) }()
	l, _ := signing.ReadKey(key)
	c := signing.NewClient(sock, l)
	ctx, end := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(end)
	for c.Request(ctx, "GET", "/health", nil, &map[string]bool{}) != nil {
		select {
		case err := <-term:
			t.Fatal("no arrancó:", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return c, ctx, term
}
