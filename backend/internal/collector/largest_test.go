package collector

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// La entrega más grande de cada conector se guarda en el almacén, con desde cuándo se mide: sobrevive a reinicios e instalaciones.
func TestLargestSurvivesToRestart(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	rpath := filepath.Join(t.TempDir(), "connector-largest.json")
	newer := func() *Engine {
		m := New(slog.New(slog.DiscardHandler), false, func() time.Time { return now }, nil)
		if err := m.Save(rpath); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := newer()
	if _, ok := m.LargestKb("c"); ok {
		t.Fatal("sin entregas no hay mayor")
	}
	m.measure("c", 2002)
	since := now
	now = now.Add(time.Hour)
	m.measure("c", 500) // más chica: no cambia
	m = newer()         // reinicio
	if k, ok := m.LargestKb("c"); !ok || k != 2 {
		t.Fatal(k, ok)
	}
	if d, ok := m.LargestSince("c"); !ok || !d.Equal(since) {
		t.Fatal(d, ok)
	}
	now = now.Add(time.Hour)
	m.measure("c", 5000)
	m = newer()
	if k, _ := m.LargestKb("c"); k != 5 {
		t.Fatal(k)
	}
	if d, _ := m.LargestSince("c"); !d.Equal(since) { // desde cuándo se mide, no cuándo fue la mayor
		t.Fatal(d)
	}
	if l, _ := os.ReadDir(filepath.Dir(rpath)); len(l) != 1 || l[0].Name() != "connector-largest.json" { // sin temporales sueltos
		t.Fatal(l)
	}
}
