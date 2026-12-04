package importador

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/series"
)

// La base la hace la propia app anterior; luego se importa.

func leerTodo(t *testing.T, r string) []byte {
	t.Helper()
	d, err := os.ReadFile(r)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHistorialHA(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	t0 := time.Now().Unix()/3600*3600 - 5*86400
	ruta := filepath.Join(d, "ha.db")
	x, err := sql.Open("sqlite", ruta)
	if err != nil {
		t.Fatal(err)
	}
	ej := func(q string, a ...any) {
		t.Helper()
		if _, err := x.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ej("CREATE TABLE states_meta (metadata_id INTEGER PRIMARY KEY, entity_id TEXT); CREATE TABLE states (state_id INTEGER PRIMARY KEY, state TEXT, last_updated_ts REAL, metadata_id INTEGER)")
	ej("INSERT INTO states_meta VALUES (1,'binary_sensor.internet_caido'),(2,'sensor.internet_bajada'),(3,'sensor.internet_subida'),(4,'sensor.otra')")
	for _, e := range []struct {
		m     int
		min   float64
		valor any
	}{{1, 0, "off"}, {1, 10.01, "on"}, {1, 34.5, "off"}, {1, 60, "on"}, {1, 61, "unavailable"}, {1, 70, "off"}, {1, 200, "on"}, {2, 17, "95.5"}, {2, 18, "unknown"}, {2, 20, nil}, {2, 257, "90.5"}, {3, 17, "40"}, {3, 257, "-5"}, {4, 17, "7"}} {
		ej("INSERT INTO states (state, last_updated_ts, metadata_id) VALUES (?,?,?)", e.valor, float64(t0)+e.min*60, e.m)
	}
	x.Close()
	op, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Cerrar()
	se, err := base.Abrir(ctx, filepath.Join(d, "s.db"), migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Cerrar()
	log := slog.New(slog.DiscardHandler)
	s, err := series.Abrir(ctx, se, time.Now, log)
	if err != nil {
		t.Fatal(err)
	}
	bit := bitacora.Nueva(op, "", time.Now)
	s.Metricas(t0+257*60+30, map[string]float64{"net.bajada": 90.5}) // ya la tenía la app anterior
	s.Vaciar(ctx, true)
	for range 2 {
		if err := HistorialHA(ctx, ruta, op, s, bit, log); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.Caidas(ctx, 0)
	if err != nil || len(c) != 2 || c[1].Fin-c[1].Inicio != 1470 || c[0].Fin-c[0].Inicio != 60 {
		t.Fatal(c, err)
	}
	b, _ := s.Metrica(ctx, "net.bajada", t0, t0+86400)
	u, _ := s.Metrica(ctx, "net.subida", t0, t0+86400)
	h, _ := s.MetricaHoras(ctx, "net.bajada", t0, t0+86400)
	if len(b) != 2 || b[0].V != 95.5 || len(u) != 1 || len(h) != 1 || h[0].Prom != 95.5 {
		t.Fatal(b, u, h)
	}
	if p, _ := bit.Pagina(ctx, 0, 10); len(p) != 1 {
		t.Fatal(p)
	}
}
