package recolector

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 1.20: la entrega más grande de cada conector se guarda en el almacén, con desde cuándo se mide: sobrevive a reinicios e instalaciones.
func TestMayorSobreviveAlReinicio(t *testing.T) {
	ahora := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	ruta := filepath.Join(t.TempDir(), "conectores-mayor.json")
	nuevo := func() *Motor {
		m := Nuevo(slog.New(slog.DiscardHandler), false, func() time.Time { return ahora }, nil)
		if err := m.Guardar(ruta); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := nuevo()
	if _, ok := m.MayorKb("c"); ok {
		t.Fatal("sin entregas no hay mayor")
	}
	m.medir("c", 2002)
	desde := ahora
	ahora = ahora.Add(time.Hour)
	m.medir("c", 500) // más chica: no cambia
	m = nuevo()       // reinicio
	if k, ok := m.MayorKb("c"); !ok || k != 2 {
		t.Fatal(k, ok)
	}
	if d, ok := m.MayorDesde("c"); !ok || !d.Equal(desde) {
		t.Fatal(d, ok)
	}
	ahora = ahora.Add(time.Hour)
	m.medir("c", 5000)
	m = nuevo()
	if k, _ := m.MayorKb("c"); k != 5 {
		t.Fatal(k)
	}
	if d, _ := m.MayorDesde("c"); !d.Equal(desde) { // desde cuándo se mide, no cuándo fue la mayor
		t.Fatal(d)
	}
	if l, _ := os.ReadDir(filepath.Dir(ruta)); len(l) != 1 || l[0].Name() != "conectores-mayor.json" { // sin temporales sueltos
		t.Fatal(l)
	}
}
