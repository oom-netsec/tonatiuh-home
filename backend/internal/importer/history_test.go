package importer

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/series"
)

// The database is made the way the previous app makes it; then it is imported.

func readAll(t *testing.T, r string) []byte {
	t.Helper()
	d, err := os.ReadFile(r)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHistoryHa(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	t0 := time.Now().Unix()/3600*3600 - 5*86400
	rpath := filepath.Join(d, "ha.db")
	x, err := sql.Open("sqlite", rpath)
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
		value any
	}{{m: 1, min: 0, value: "off"}, {m: 1, min: 10.01, value: "on"}, {m: 1, min: 34.5, value: "off"}, {m: 1, min: 60, value: "on"}, {m: 1, min: 61, value: "unavailable"}, {m: 1, min: 70, value: "off"}, {m: 1, min: 200, value: "on"}, {m: 2, min: 17, value: "95.5"}, {m: 2, min: 18, value: "unknown"}, {m: 2, min: 20, value: nil}, {m: 2, min: 257, value: "90.5"}, {m: 3, min: 17, value: "40"}, {m: 3, min: 257, value: "-5"}, {m: 4, min: 17, value: "7"}} {
		ej("INSERT INTO states (state, last_updated_ts, metadata_id) VALUES (?,?,?)", e.value, float64(t0)+e.min*60, e.m)
	}
	x.Close()
	op, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Close()
	se, err := db.Open(ctx, filepath.Join(d, "s.db"), migrations.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	log := slog.New(slog.DiscardHandler)
	s, err := series.Open(ctx, se, time.Now, log)
	if err != nil {
		t.Fatal(err)
	}
	bit := auditlog.New(op, "", time.Now)
	s.Metrics(t0+257*60+30, map[string]float64{"net.download": 90.5}) // the previous app already had it
	s.Empty(ctx, true)
	for range 2 {
		if err := HAHistory(ctx, rpath, op, s, bit, log); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.Outages(ctx, 0)
	if err != nil || len(c) != 2 || c[1].End-c[1].Start != 1470 || c[0].End-c[0].Start != 60 {
		t.Fatal(c, err)
	}
	b, _ := s.Metric(ctx, "net.download", t0, t0+86400)
	u, _ := s.Metric(ctx, "net.upload", t0, t0+86400)
	h, _ := s.HoursMetric(ctx, "net.download", t0, t0+86400)
	if len(b) != 2 || b[0].V != 95.5 || len(u) != 1 || len(h) != 1 || h[0].Avg != 95.5 {
		t.Fatal(b, u, h)
	}
	if p, _ := bit.Page(ctx, 0, 10); len(p) != 1 {
		t.Fatal(p)
	}
}
