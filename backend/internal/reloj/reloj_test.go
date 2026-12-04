package reloj

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaltosDeHora(t *testing.T) {
	ahora := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "d", "reloj.json")
	g := Nueva(r, func() time.Time { return ahora })
	paso := func(d time.Duration) bool {
		t.Helper()
		ahora = ahora.Add(d)
		b, err := g.Confiable()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	observa := func() {
		t.Helper()
		for i := range 24 {
			if paso(time.Hour) != (i == 23) {
				t.Fatal("se confió antes de un día, o nunca", i)
			}
		}
	}
	if paso(0) {
		t.Fatal("recién instalada no se sabe si la hora es buena")
	}
	observa()
	if !paso(time.Hour) || !paso(47*time.Hour) {
		t.Fatal("apagada dos días es normal")
	}
	if paso(200*24*time.Hour) || paso(time.Hour) {
		t.Fatal("confió en una hora 200 días adelante")
	}
	g = Nueva(r, func() time.Time { return ahora }) // ni reiniciando
	if paso(time.Hour) {
		t.Fatal()
	}
	if !paso(-200 * 24 * time.Hour) { // se corrigió la hora
		t.Fatal("volvió a la hora buena y no poda")
	}
	if paso(300 * 24 * time.Hour) { // estuvo apagada de verdad
		t.Fatal()
	}
	observa()
	if paso(-10 * 24 * time.Hour) {
		t.Fatal("hacia atrás también es un salto")
	}
	if paso(30*time.Hour) || paso(30*time.Hour) {
		t.Fatal("con huecos no cuenta como verla avanzar")
	}
	os.WriteFile(r, []byte("{"), 0o600)
	if paso(0) {
		t.Fatal("archivo dañado")
	}
}

// Desplegar o reiniciar, aunque sea cada hora, no regresa la cuenta: lo observado está en el archivo. Solo la regresa estar apagada más de 8 h.
func TestReiniciarNoRegresaLaCuenta(t *testing.T) {
	ahora := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "reloj.json")
	arranca := func(d time.Duration) bool { // cada vez es un proceso nuevo
		t.Helper()
		ahora = ahora.Add(d)
		b, err := Nueva(r, func() time.Time { return ahora }).Confiable()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	arranca(0)
	for h := 1; h <= 30; h++ {
		if b := arranca(time.Hour); b != (h >= 24) {
			t.Fatalf("a las %d h: %v", h, b)
		}
	}
	os.Remove(r)
	arranca(0)
	for _, d := range []time.Duration{7 * time.Hour, 7 * time.Hour, 7 * time.Hour} { // despliegues largos
		if arranca(d) {
			t.Fatal("antes de tiempo")
		}
	}
	if !arranca(3 * time.Hour) {
		t.Fatal("24 h con huecos menores de 8 h")
	}
	os.Remove(r)
	arranca(0)
	arranca(20 * time.Hour) // apagada: se vuelve a empezar
	if arranca(5*time.Hour) || !func() bool { arranca(7 * time.Hour); arranca(7 * time.Hour); return arranca(5 * time.Hour) }() {
		t.Fatal("tras un hueco largo se cuenta desde que volvió")
	}
}
