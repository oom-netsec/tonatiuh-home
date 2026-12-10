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

// 0.1: with a minimal core.json (only what the install sets, no devices) the core starts and answers, even if the collector and the
// executor are not there yet.
func TestStartsWithMin(t *testing.T) {
	d := t.TempDir()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	listen := l.Addr().String()
	l.Close()
	key := filepath.Join(d, "key")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := config{Listen: listen, Hosts: []string{"tonatiuh.local"}, Data: filepath.Join(d, "data"), Anchor: filepath.Join(d, "anchor.json"), Internal: filepath.Join(d, "n.sock")}
	cfg.Collector.Socket, cfg.Collector.Key = filepath.Join(d, "r.sock"), key
	cfg.Executor.Socket, cfg.Executor.Key = filepath.Join(d, "e.sock"), key
	n, err := open(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	term := make(chan error, 1)
	go func() { term <- n.serve(cfg) }()
	q, _ := http.NewRequest("GET", "http://"+listen+"/api/v1/live", nil)
	q.Host = "tonatiuh.local"
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-term:
			t.Fatal("did not start:", err)
		default:
		}
		if w, err := http.DefaultClient.Do(q); err == nil && w.StatusCode == 200 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("does not answer")
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.Data, "first-run.txt")); err != nil {
		t.Fatal("with no accounts, the wizard waits with its code", err)
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt) // bootstrap.Context ends on SIGINT
	select {
	case <-term:
	case <-time.After(30 * time.Second):
		t.Fatal("did not finish")
	}
}
