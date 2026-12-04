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
func TestArrancaConLoMinimo(t *testing.T) {
	d := t.TempDir()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	escucha := l.Addr().String()
	l.Close()
	llave := filepath.Join(d, "llave")
	os.WriteFile(llave, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := config{Escucha: escucha, Hosts: []string{"tonatiuh.local"}, Datos: filepath.Join(d, "datos"), Ancla: filepath.Join(d, "ancla.json"), Interno: filepath.Join(d, "n.sock")}
	cfg.Recolector.Socket, cfg.Recolector.Llave = filepath.Join(d, "r.sock"), llave
	cfg.Ejecutor.Socket, cfg.Ejecutor.Llave = filepath.Join(d, "e.sock"), llave
	n, err := abrir(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	termino := make(chan error, 1)
	go func() { termino <- n.atender(cfg) }()
	q, _ := http.NewRequest("GET", "http://"+escucha+"/api/v1/viva", nil)
	q.Host = "tonatiuh.local"
	for fin := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-termino:
			t.Fatal("no arrancó:", err)
		default:
		}
		if w, err := http.DefaultClient.Do(q); err == nil && w.StatusCode == 200 {
			break
		}
		if time.Now().After(fin) {
			t.Fatal("no contesta")
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.Datos, "primer-arranque.txt")); err != nil {
		t.Fatal("sin cuentas, el asistente espera con su código", err)
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt) // arranque.Contexto termina con SIGINT
	select {
	case <-termino:
	case <-time.After(30 * time.Second):
		t.Fatal("no terminó")
	}
}
