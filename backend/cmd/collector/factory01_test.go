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
func TestStartsWithMin(t *testing.T) {
	d := t.TempDir()
	key := filepath.Join(d, "llave")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	sock := filepath.Join(d, "r.sock")
	cfg := filepath.Join(d, "recolector.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "llave": "`+key+`", "nucleo": "`+filepath.Join(d, "n.sock")+`", "almacen": "`+filepath.Join(d, "almacen")+`"}`), 0o600)
	os.MkdirAll(filepath.Join(d, "almacen"), 0o700)
	term := make(chan error, 1)
	go func() { term <- run(cfg, "", slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-term:
			t.Fatal("no arrancó:", err)
		default:
		}
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no escucha")
		}
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt)
	select {
	case <-term:
	case <-time.After(30 * time.Second):
		t.Fatal("no terminó")
	}
}
