package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tonatiuh/backend/internal/modules/tplink/faketplink"
)

// collector -tplink-once: logs in, reads, logs out and says how many clients and whether it closed; nothing about the password or
// the clients. It uses the same mark as the module: after a bad password, it does not log in either.
func TestTplinkATime(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "secreta-del-dueño", Clients: []faketplink.Client{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	d := t.TempDir()
	sec := filepath.Join(d, "secrets")
	if err := os.WriteFile(sec, []byte("TPLINK_PASSWORD=secreta-del-dueño\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(d, "collector.json")
	if err := os.WriteFile(cfg, []byte(`{"secrets": "`+sec+`", "store": "`+d+`", "tplink": {"url": "`+a.URL()+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var w strings.Builder
	if err := tplinkATime(cfg, &w); err != nil || w.String() != "certification: none\nclients: 1\nsession closed: yes\n" || a.Entries != 1 || a.Exits != 1 {
		t.Fatalf("%v %q", err, w.String())
	}
	if strings.Contains(w.String(), "secreta") {
		t.Fatal(w.String())
	}
	if err := os.WriteFile(sec, []byte("TPLINK_PASSWORD=mala\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := tplinkATime(cfg, &w); err == nil {
			t.Fatal("with the bad one, no error")
		}
	}
	if n := strings.Count(strings.Join(a.Touched, " "), "form=login"); n != 2 {
		t.Fatal("the bad one was tried more than once:", n)
	}
	if err := tplinkATime(filepath.Join(d, "no-hay"), &w); err == nil {
		t.Fatal("without configuration, no error")
	}
}
