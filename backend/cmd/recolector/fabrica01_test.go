package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 0.1: con recolector.json mínimo (sin aparatos ni archivo de secretos) el recolector arranca; corren solo los de fábrica.
func TestArrancaConLoMinimo(t *testing.T) {
	d := t.TempDir()
	llave := filepath.Join(d, "llave")
	os.WriteFile(llave, []byte(strings.Repeat("k", 32)), 0o600)
	sock := filepath.Join(d, "r.sock")
	cfg := filepath.Join(d, "recolector.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "llave": "`+llave+`", "nucleo": "`+filepath.Join(d, "n.sock")+`", "almacen": "`+filepath.Join(d, "almacen")+`"}`), 0o600)
	os.MkdirAll(filepath.Join(d, "almacen"), 0o700)
	termino := make(chan error, 1)
	go func() { termino <- correr(cfg, "", slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	for fin := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-termino:
			t.Fatal("no arrancó:", err)
		default:
		}
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(fin) {
			t.Fatal("no escucha")
		}
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt)
	select {
	case <-termino:
	case <-time.After(30 * time.Second):
		t.Fatal("no terminó")
	}
}
