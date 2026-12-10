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

// 0.1: with a minimal collector.json (no devices and no secrets file) the collector starts; only the factory-default ones run.
func TestStartsWithMin(t *testing.T) {
	d := t.TempDir()
	key := filepath.Join(d, "key")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	sock := filepath.Join(d, "r.sock")
	cfg := filepath.Join(d, "collector.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "key": "`+key+`", "core": "`+filepath.Join(d, "n.sock")+`", "store": "`+filepath.Join(d, "store")+`"}`), 0o600)
	os.MkdirAll(filepath.Join(d, "store"), 0o700)
	term := make(chan error, 1)
	go func() { term <- run(cfg, "", slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		select {
		case err := <-term:
			t.Fatal("did not start:", err)
		default:
		}
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not listening")
		}
	}
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt)
	select {
	case <-term:
	case <-time.After(30 * time.Second):
		t.Fatal("did not stop")
	}
}
