package main

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 0.1: con nucleo.json mínimo (solo lo de la instalación, ningún aparato) el núcleo arranca y contesta, aunque el recolector y el
// ejecutor todavía no estén.
func TestStartsWithMin(t *testing.T) {
	d := t.TempDir()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	listen := l.Addr().String()
	l.Close()
	key := filepath.Join(d, "llave")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := config{Listen: listen, Hosts: []string{"tonatiuh.local"}, Data: filepath.Join(d, "datos"), Anchor: filepath.Join(d, "ancla.json"), Internal: filepath.Join(d, "n.sock")}
	cfg.Collector.Socket, cfg.Collector.Key = filepath.Join(d, "r.sock"), key
	cfg.Executor.Socket, cfg.Executor.Key = filepath.Join(d, "e.sock"), key
	n, err := open(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	term := make(chan error, 1)
	go func() { term <- n.serve(cfg) }()
	q, _ := http.NewRequest("GET", "http://"+listen+"/api/v1/viva", nil)
	q.Host = "tonatiuh.local"
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-term:
			t.Fatal("no arrancó:", err)
		default:
		}
		if w, err := http.DefaultClient.Do(q); err == nil && w.StatusCode == 200 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no contesta")
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.Data, "primer-arranque.txt")); err != nil {
		t.Fatal("sin cuentas, el asistente espera con su código", err)
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt) // arranque.Contexto termina con SIGINT
	select {
	case <-term:
	case <-time.After(30 * time.Second):
		t.Fatal("no terminó")
	}
}
