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

// 0.1: with the out-of-the-box configuration (no switch, EWC, Bambu or TFTP) the executor starts healthy; every write says not_configured and
// the first-start PIN is still set.
func TestStartsWithoutDevices(t *testing.T) {
	d := t.TempDir()
	sock, key := filepath.Join(d, "e.sock"), filepath.Join(d, "key")
	os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
	cfg := filepath.Join(d, "executor.json")
	os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "key": "`+key+`", "journal": "`+filepath.Join(d, "actions.jsonl")+`"}`), 0o600) // no pin: it goes next to the journal
	c, ctx, _ := launch(t, cfg, sock, key)
	var health map[string]bool
	c.Request(ctx, "GET", "/health", nil, &health)
	if health["pin"] {
		t.Fatal("no PIN yet")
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
		t.Error("without a switch there is nothing to write to", sw, err)
	}
	if err := c.Request(ctx, "POST", "/pin/set", orders.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Request(ctx, "POST", "/pin", orders.PIN{PIN: "24681357"}, nil); err != nil {
		t.Fatal("the PIN that was set is valid", err)
	}
	if i, err := os.Stat(filepath.Join(d, "pin.env")); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal("without «pin» in the configuration, the file goes next to the journal", err)
	}
}

// A half-set-up switch (no lan, no protected list or no SNMP credentials) does not stop the executor: it starts without a switch and says so.
func TestSwitchToAverages(t *testing.T) {
	for _, extra := range []string{`"switch": "192.0.2.2"`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"]`, `"switch": "192.0.2.2", "lan": ["192.0.2.0/24"], "protected": "/no/existe.json"`, `"bambu": {"server": "otro.example:8883"}`, `"ewc": {"address": "192.0.2.3:22"}`} {
		d := t.TempDir()
		sock, key := filepath.Join(d, "e.sock"), filepath.Join(d, "key")
		os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600)
		cfg := filepath.Join(d, "executor.json")
		os.WriteFile(cfg, []byte(`{"socket": "`+sock+`", "key": "`+key+`", "journal": "`+filepath.Join(d, "actions.jsonl")+`", `+extra+`}`), 0o600)
		c, ctx, term := launch(t, cfg, sock, key)
		var sw []string
		if err := c.Request(ctx, "GET", "/switches", nil, &sw); err != nil || len(sw) != 0 {
			t.Error(extra, sw, err)
		}
		_ = term
	}
}

// launch the executor with that configuration and wait for it to answer. Each listens on its own socket; they stay until the process ends.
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
			t.Fatal("did not start:", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return c, ctx, term
}
