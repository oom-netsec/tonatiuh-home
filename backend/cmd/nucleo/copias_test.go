package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"tonatiuh/backend/internal/textos/catalogo"
)

func TestAvisoDeLasCopias(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "copias.json")
	const falta = "Las copias van cifradas para una sola llave: falta la llave de la Pi 2"
	for _, c := range []struct{ que, texto, sale string }{
		{"con aviso", `{"cuando": "2026-11-30T03:00:00+00:00", "llaves": 1, "aviso": "` + falta + `"}` + "\n", falta},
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
		if err := os.WriteFile(ruta, []byte(c.texto), 0o600); err != nil {
			t.Fatal(err)
		}
		l := avisoCopias(ruta, time.UTC)
		if c.sale == "" {
			if len(l) != 0 {
				t.Errorf("%s: %+v", c.que, l)
			}
			continue
		}
		if len(l) != 1 || l[0].Que != c.sale || l[0].Nivel != "revisar" || l[0].Regla != "copias" || l[0].Objeto == "" || l[0].Revisar == "" {
			t.Errorf("%s: %+v", c.que, l)
		} else if con := strings.Contains(l[0].Revisar, "30/11/2026 03:00"); con != (c.que == "con aviso") {
			t.Errorf("%s: la hora de la copia: %q", c.que, l[0].Revisar)
		}
	}
	os.Remove(ruta)
	if l := avisoCopias(ruta, time.UTC); len(l) != 0 {
		t.Error("ausente", l)
	}
	if err := os.Mkdir(ruta, 0o700); err != nil || len(avisoCopias(ruta, time.UTC)) != 0 {
		t.Error("carpeta", err)
	}
	os.Remove(ruta)
	if err := syscall.Mkfifo(ruta, 0o600); err != nil {
		t.Fatal(err)
	}
	listo := make(chan int, 1)
	go func() { listo <- len(avisoCopias(ruta, time.UTC)) }()
	select {
	case n := <-listo:
		if n != 0 {
			t.Error("tubería", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("una tubería detiene Salud")
	}
}

func TestCopiasPorClave(t *testing.T) {
	r := filepath.Join(t.TempDir(), "copias.json")
	for _, c := range []string{`{"cuando":"2026-11-30T03:00:00+00:00","aviso":"falta la llave"}`, `{"aviso":"falta la llave"}`} {
		os.WriteFile(r, []byte(c), 0o600)
		h := avisoCopias(r, time.UTC)
		if len(h) != 1 || catalogo.Mismos(h[0].Textos, map[string]string{"que": h[0].Que, "revisar": h[0].Revisar, "objeto": h[0].Objeto}) != nil {
			t.Errorf("%+v", h)
		}
	}
}

// Lo publicado sin filtro por red es un problema, no algo por revisar. Mismo archivo y mismas reglas que el de las copias.
func TestAvisoDelFiltro(t *testing.T) {
	d := t.TempDir()
	r := filepath.Join(d, "filtro.json")
	if l := avisos(d, time.UTC); len(l) != 0 {
		t.Error("ausente", l)
	}
	for c, sale := range map[string]string{
		`{"cuando":"2026-12-01T09:00:00Z","aviso":"sin filtro de red"}`: "sin filtro de red",
		`{"aviso":"sin filtro de red"}`:                                 "sin filtro de red",
		`{"cuando":"2026-12-01T09:00:00Z","aviso":""}`:                  "",
		`{"cuando":`: "", `[1]`: "", `{"aviso":7}`: "", `{"aviso":"x"}` + strings.Repeat(" ", 1<<20): "",
	} {
		os.WriteFile(r, []byte(c), 0o644)
		l := avisos(d, time.UTC)
		if sale == "" {
			if len(l) != 0 {
				t.Errorf("%.40s: %+v", c, l)
			}
			continue
		}
		if len(l) != 1 || l[0].Nivel != "problema" || l[0].Regla != "filtro" || l[0].Que != sale || strings.Contains(l[0].Revisar, "01/12/2026 09:00") != strings.Contains(c, "cuando") {
			t.Errorf("%.40s: %+v", c, l)
		} else if err := catalogo.Mismos(l[0].Textos, map[string]string{"que": l[0].Que, "revisar": l[0].Revisar, "objeto": l[0].Objeto}); err != nil {
			t.Error(err)
		}
	}
	os.WriteFile(r, []byte(`{"aviso":"sin filtro de red"}`), 0o644)
	os.WriteFile(filepath.Join(d, "copias.json"), []byte(`{"aviso":"falta la llave"}`), 0o644)
	if l := avisos(d, time.UTC); len(l) != 2 || l[0].Regla != "filtro" || l[1].Regla != "copias" || l[1].Nivel != "revisar" {
		t.Errorf("%+v", l)
	}
}

// El certificado de 8883 (MQTT de los agentes) que no se pudo renovar y vence pronto: lo deja dicho Release en mqtt.json (1.14).
func TestAvisoDelCertificadoMQTT(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"cuando":"2026-12-01T09:00:00Z","aviso":"el certificado del MQTT vence en 10 días"}`), 0o644)
	l := avisos(d, time.UTC)
	if len(l) != 1 || l[0].Regla != "mqtt" || l[0].Nivel != "revisar" || l[0].Que != "el certificado del MQTT vence en 10 días" || !strings.Contains(l[0].Revisar, "01/12/2026 09:00") {
		t.Fatalf("%+v", l)
	}
	if err := catalogo.Mismos(l[0].Textos, map[string]string{"que": l[0].Que, "revisar": l[0].Revisar, "objeto": l[0].Objeto}); err != nil {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(d, "mqtt.json"), []byte(`{"cuando":"2026-12-01T09:00:00Z","aviso":""}`), 0o644)
	if l := avisos(d, time.UTC); len(l) != 0 {
		t.Error(l)
	}
}
