package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"tonatiuh/backend/internal/texts/catalog"
)

func TestWarningOfArchives(t *testing.T) {
	rpath := filepath.Join(t.TempDir(), "archives.json")
	const missing = "The copies are encrypted for a single key: backup key 2 is missing"
	for _, c := range []struct{ what, text, exits string }{
		{what: "with warning", text: `{"when": "2026-11-30T03:00:00+00:00", "llaves": 1, "warning": "` + missing + `"}` + "\n", exits: missing},
		{what: "without warning", text: `{"when": "2026-11-30T03:00:00+00:00", "llaves": 2, "warning": ""}`, exits: ""},
		{what: "with a new field and no time", text: `{"warning": "x", "otro": [1]}`, exits: "x"},
		{what: "half written", text: `{"when": "2026-11-30T03:0`, exits: ""},
		{what: "another shape", text: `[1, 2]`, exits: ""},
		{what: "warning that is not text", text: `{"warning": 7}`, exits: ""},
		{what: "empty", text: ``, exits: ""},
		{what: "null", text: `null`, exits: ""},
		{what: "blank", text: `{"warning": " \n\t "}`, exits: ""},
		{what: "with controls and long", text: `{"warning": "a\n\u0000b\u001b` + strings.Repeat("ñ", 5000) + `"}`, exits: "ab" + strings.Repeat("ñ", 298)},
		{what: "huge", text: `{"warning": "x"}` + strings.Repeat(" ", 1<<20), exits: ""},
	} {
		if err := os.WriteFile(rpath, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		l := archivesWarning(rpath, time.UTC)
		if c.exits == "" {
			if len(l) != 0 {
				t.Errorf("%s: %+v", c.what, l)
			}
			continue
		}
		if len(l) != 1 || l[0].What != c.exits || l[0].Level != "review" || l[0].Rule != "archives" || l[0].Object == "" || l[0].Review == "" {
			t.Errorf("%s: %+v", c.what, l)
		} else if con := strings.Contains(l[0].Review, "30/11/2026 03:00"); con != (c.what == "with warning") {
			t.Errorf("%s: the copy's time: %q", c.what, l[0].Review)
		}
	}
	os.Remove(rpath)
	if l := archivesWarning(rpath, time.UTC); len(l) != 0 {
		t.Error("missing", l)
	}
	if err := os.Mkdir(rpath, 0o700); err != nil || len(archivesWarning(rpath, time.UTC)) != 0 {
		t.Error("folder", err)
	}
	os.Remove(rpath)
	if err := syscall.Mkfifo(rpath, 0o600); err != nil {
		t.Fatal(err)
	}
	ready := make(chan int, 1)
	go func() { ready <- len(archivesWarning(rpath, time.UTC)) }()
	select {
	case n := <-ready:
		if n != 0 {
			t.Error("pipe", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a pipe blocks Health")
	}
}

func TestArchivesByKey(t *testing.T) {
	r := filepath.Join(t.TempDir(), "archives.json")
	for _, c := range []string{`{"when":"2026-11-30T03:00:00+00:00","warning":"the key is missing"}`, `{"warning":"the key is missing"}`} {
		os.WriteFile(r, []byte(c), 0o600)
		h := archivesWarning(r, time.UTC)
		if len(h) != 1 || catalog.Same(h[0].Texts, map[string]string{"what": h[0].What, "review": h[0].Review, "object": h[0].Object}) != nil {
			t.Errorf("%+v", h)
		}
	}
}

// What is published without a network filter is a problem, not something to review. Same file and same rules as the archives one.
func TestWarningOfFilter(t *testing.T) {
	d := t.TempDir()
	r := filepath.Join(d, "filter.json")
	if l := notices(d, time.UTC); len(l) != 0 {
		t.Error("missing", l)
	}
	for c, exits := range map[string]string{
		`{"when":"2026-12-01T09:00:00Z","warning":"no network filter"}`: "no network filter",
		`{"warning":"no network filter"}`:                               "no network filter",
		`{"when":"2026-12-01T09:00:00Z","warning":""}`:                  "",
		`{"when":`: "", `[1]`: "", `{"warning":7}`: "", `{"warning":"x"}` + strings.Repeat(" ", 1<<20): "",
	} {
		os.WriteFile(r, []byte(c), 0o644)
		l := notices(d, time.UTC)
		if exits == "" {
			if len(l) != 0 {
				t.Errorf("%.40s: %+v", c, l)
			}
			continue
		}
		if len(l) != 1 || l[0].Level != "problem" || l[0].Rule != "filter" || l[0].What != exits || strings.Contains(l[0].Review, "01/12/2026 09:00") != strings.Contains(c, "when") {
			t.Errorf("%.40s: %+v", c, l)
		} else if err := catalog.Same(l[0].Texts, map[string]string{"what": l[0].What, "review": l[0].Review, "object": l[0].Object}); err != nil {
			t.Error(err)
		}
	}
	os.WriteFile(r, []byte(`{"warning":"no network filter"}`), 0o644)
	os.WriteFile(filepath.Join(d, "archives.json"), []byte(`{"warning":"the key is missing"}`), 0o644)
	if l := notices(d, time.UTC); len(l) != 2 || l[0].Rule != "filter" || l[1].Rule != "archives" || l[1].Level != "review" {
		t.Errorf("%+v", l)
	}
}

// The 8883 certificate (the agents' MQTT) that could not be renewed and expires soon: Release leaves it in mqtt.json.
func TestWarningOfCertificateMqtt(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"when":"2026-12-01T09:00:00Z","warning":"the MQTT certificate expires in 10 days"}`), 0o644)
	l := notices(d, time.UTC)
	if len(l) != 1 || l[0].Rule != "mqtt" || l[0].Level != "review" || l[0].What != "the MQTT certificate expires in 10 days" || !strings.Contains(l[0].Review, "01/12/2026 09:00") {
		t.Fatalf("%+v", l)
	}
	if err := catalog.Same(l[0].Texts, map[string]string{"what": l[0].What, "review": l[0].Review, "object": l[0].Object}); err != nil {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"when":"2026-12-01T09:00:00Z","warning":""}`), 0o644)
	if l := notices(d, time.UTC); len(l) != 0 {
		t.Error(l)
	}
}
