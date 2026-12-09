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
	rpath := filepath.Join(t.TempDir(), "copias.json")
	const missing = "Las copias van cifradas para una sola llave: falta la llave de respaldo 2"
	for _, c := range []struct{ what, text, exits string }{
		{"con aviso", `{"cuando": "2026-11-30T03:00:00+00:00", "llaves": 1, "aviso": "` + missing + `"}` + "\n", missing},
		{"sin aviso", `{"cuando": "2026-11-30T03:00:00+00:00", "llaves": 2, "aviso": ""}`, ""},
		{"con un campo nuevo y sin hora", `{"aviso": "x", "otro": [1]}`, "x"},
		{"a medias", `{"cuando": "2026-11-30T03:0`, ""},
		{"otra forma", `[1, 2]`, ""},
		{"aviso que no es texto", `{"aviso": 7}`, ""},
		{"vacío", ``, ""},
		{"nulo", `null`, ""},
		{"en blanco", `{"aviso": " \n\t "}`, ""},
		{"con controles y largo", `{"aviso": "a\n\u0000b\u001b` + strings.Repeat("ñ", 5000) + `"}`, "ab" + strings.Repeat("ñ", 298)},
		{"enorme", `{"aviso": "x"}` + strings.Repeat(" ", 1<<20), ""},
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
		if len(l) != 1 || l[0].What != c.exits || l[0].Level != "revisar" || l[0].Rule != "copias" || l[0].Object == "" || l[0].Review == "" {
			t.Errorf("%s: %+v", c.what, l)
		} else if with := strings.Contains(l[0].Review, "30/11/2026 03:00"); with != (c.what == "con aviso") {
			t.Errorf("%s: la hora de la copia: %q", c.what, l[0].Review)
		}
	}
	os.Remove(rpath)
	if l := archivesWarning(rpath, time.UTC); len(l) != 0 {
		t.Error("ausente", l)
	}
	if err := os.Mkdir(rpath, 0o700); err != nil || len(archivesWarning(rpath, time.UTC)) != 0 {
		t.Error("carpeta", err)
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
			t.Error("tubería", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("una tubería detiene Salud")
	}
}

func TestArchivesByKey(t *testing.T) {
	r := filepath.Join(t.TempDir(), "copias.json")
	for _, c := range []string{`{"cuando":"2026-11-30T03:00:00+00:00","aviso":"falta la llave"}`, `{"aviso":"falta la llave"}`} {
		os.WriteFile(r, []byte(c), 0o600)
		h := archivesWarning(r, time.UTC)
		if len(h) != 1 || catalog.Same(h[0].Texts, map[string]string{"que": h[0].What, "revisar": h[0].Review, "objeto": h[0].Object}) != nil {
			t.Errorf("%+v", h)
		}
	}
}

// Lo publicado sin filtro por red es un problema, no algo por revisar. Mismo archivo y mismas reglas que el de las copias.
func TestWarningOfFilter(t *testing.T) {
	d := t.TempDir()
	r := filepath.Join(d, "filtro.json")
	if l := notices(d, time.UTC); len(l) != 0 {
		t.Error("ausente", l)
	}
	for c, exits := range map[string]string{
		`{"cuando":"2026-12-01T09:00:00Z","aviso":"sin filtro de red"}`: "sin filtro de red",
		`{"aviso":"sin filtro de red"}`:                                 "sin filtro de red",
		`{"cuando":"2026-12-01T09:00:00Z","aviso":""}`:                  "",
		`{"cuando":`: "", `[1]`: "", `{"aviso":7}`: "", `{"aviso":"x"}` + strings.Repeat(" ", 1<<20): "",
	} {
		os.WriteFile(r, []byte(c), 0o644)
		l := notices(d, time.UTC)
		if exits == "" {
			if len(l) != 0 {
				t.Errorf("%.40s: %+v", c, l)
			}
			continue
		}
		if len(l) != 1 || l[0].Level != "problema" || l[0].Rule != "filtro" || l[0].What != exits || strings.Contains(l[0].Review, "01/12/2026 09:00") != strings.Contains(c, "cuando") {
			t.Errorf("%.40s: %+v", c, l)
		} else if err := catalog.Same(l[0].Texts, map[string]string{"que": l[0].What, "revisar": l[0].Review, "objeto": l[0].Object}); err != nil {
			t.Error(err)
		}
	}
	os.WriteFile(r, []byte(`{"aviso":"sin filtro de red"}`), 0o644)
	os.WriteFile(filepath.Join(d, "copias.json"), []byte(`{"aviso":"falta la llave"}`), 0o644)
	if l := notices(d, time.UTC); len(l) != 2 || l[0].Rule != "filtro" || l[1].Rule != "copias" || l[1].Level != "revisar" {
		t.Errorf("%+v", l)
	}
}

// El certificado de 8883 (MQTT de los agentes) que no se pudo renovar y vence pronto: lo deja dicho Release en mqtt.json.
func TestWarningOfCertificateMqtt(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"cuando":"2026-12-01T09:00:00Z","aviso":"el certificado del MQTT vence en 10 días"}`), 0o644)
	l := notices(d, time.UTC)
	if len(l) != 1 || l[0].Rule != "mqtt" || l[0].Level != "revisar" || l[0].What != "el certificado del MQTT vence en 10 días" || !strings.Contains(l[0].Review, "01/12/2026 09:00") {
		t.Fatalf("%+v", l)
	}
	if err := catalog.Same(l[0].Texts, map[string]string{"que": l[0].What, "revisar": l[0].Review, "objeto": l[0].Object}); err != nil {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"cuando":"2026-12-01T09:00:00Z","aviso":""}`), 0o644)
	if l := notices(d, time.UTC); len(l) != 0 {
		t.Error(l)
	}
}
