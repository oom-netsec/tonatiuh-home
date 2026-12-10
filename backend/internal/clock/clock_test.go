package clock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJumpsOfHour(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "d", "clock.json")
	g := New(r, func() time.Time { return now })
	step := func(d time.Duration) bool {
		t.Helper()
		now = now.Add(d)
		b, err := g.Trusted()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	observes := func() {
		t.Helper()
		for i := range 24 {
			if step(time.Hour) != (i == 23) {
				t.Fatal("se confió antes de un día, o nunca", i)
			}
		}
	}
	if step(0) {
		t.Fatal("recién instalada no se sabe si la hora es buena")
	}
	observes()
	if !step(time.Hour) || !step(47*time.Hour) {
		t.Fatal("apagada dos días es normal")
	}
	if step(200*24*time.Hour) || step(time.Hour) {
		t.Fatal("confió en una hora 200 días adelante")
	}
	g = New(r, func() time.Time { return now }) // ni reiniciando
	if step(time.Hour) {
		t.Fatal()
	}
	if !step(-200 * 24 * time.Hour) { // se corrigió la hora
		t.Fatal("volvió a la hora buena y no poda")
	}
	if step(300 * 24 * time.Hour) { // estuvo apagada de verdad
		t.Fatal()
	}
	observes()
	if step(-10 * 24 * time.Hour) {
		t.Fatal("hacia atrás también es un salto")
	}
	if step(30*time.Hour) || step(30*time.Hour) {
		t.Fatal("con huecos no cuenta como verla avanzar")
	}
	os.WriteFile(r, []byte("{"), 0o600)
	if step(0) {
		t.Fatal("archivo dañado")
	}
}

// Desplegar o reiniciar, aunque sea cada hora, no regresa la cuenta: lo observado está en el archivo. Solo la regresa estar apagada más de 8 h.
func TestRestartNotReturnsAccount(t *testing.T) {
	now := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "clock.json")
	starts := func(d time.Duration) bool { // cada vez es un proceso nuevo
		t.Helper()
		now = now.Add(d)
		b, err := New(r, func() time.Time { return now }).Trusted()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	starts(0)
	for h := 1; h <= 30; h++ {
		if b := starts(time.Hour); b != (h >= 24) {
			t.Fatalf("a las %d h: %v", h, b)
		}
	}
	os.Remove(r)
	starts(0)
	for _, d := range []time.Duration{7 * time.Hour, 7 * time.Hour, 7 * time.Hour} { // despliegues largos
		if starts(d) {
			t.Fatal("antes de tiempo")
		}
	}
	if !starts(3 * time.Hour) {
		t.Fatal("24 h con huecos menores de 8 h")
	}
	os.Remove(r)
	starts(0)
	starts(20 * time.Hour) // apagada: se vuelve a empezar
	if starts(5*time.Hour) || !func() bool { starts(7 * time.Hour); starts(7 * time.Hour); return starts(5 * time.Hour) }() {
		t.Fatal("tras un hueco largo se cuenta desde que volvió")
	}
}
