package scheduler

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func timezone(t *testing.T, n string) *time.Location {
	z, err := time.LoadLocation(n)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestNext(t *testing.T) {
	fixed, ny := timezone(t, "Etc/GMT+6"), timezone(t, "America/New_York") // ny: los dos cambios de horario
	de := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(s, err)
		}
		return x
	}
	for i, c := range []struct {
		c     When
		z     *time.Location
		since string
		want  string // vacío: ya no hay
	}{
		{When{Type: "una", Date: "2026-12-02", Hour: "04:00"}, fixed, "2026-12-01T18:00:00Z", "2026-12-02T10:00:00Z"},
		{When{Type: "una", Date: "2026-12-02", Hour: "04:00"}, fixed, "2026-12-02T10:00:00Z", ""}, // justo a esa hora ya no es «después»
		{When{Type: "semanal", Hour: "23:30", Days: []string{"lunes"}}, fixed, "2026-12-01T18:00:00Z", "2026-12-08T05:30:00Z"},
		{When{Type: "semanal", Hour: "23:30", Days: []string{"martes", "lunes"}}, fixed, "2026-12-01T18:00:00Z", "2026-12-02T05:30:00Z"},
		{When{Type: "semanal", Hour: "23:30", Days: []string{"martes"}}, fixed, "2026-12-02T05:30:00Z", "2026-12-09T05:30:00Z"},
		{When{Type: "una", Date: "2026-03-08", Hour: "02:30"}, ny, "2026-03-01T00:00:00Z", "2026-03-08T07:00:00Z"},
		{When{Type: "una", Date: "2026-11-01", Hour: "01:30"}, ny, "2026-10-31T00:00:00Z", "2026-11-01T05:30:00Z"},
		{When{Type: "semanal", Hour: "02:30", Days: []string{"domingo"}}, ny, "2026-03-07T00:00:00Z", "2026-03-08T07:00:00Z"},
		{When{Type: "semanal", Hour: "01:30", Days: []string{"domingo"}}, ny, "2026-11-01T05:30:00Z", "2026-11-08T06:30:00Z"}, // la segunda 1:30 no cuenta
	} {
		x, there := c.c.Next(de(c.since), c.z)
		if there != (c.want != "") || there && !x.Equal(de(c.want)) {
			t.Errorf("%d: %v %v, se esperaba %s", i, x, there, c.want)
		}
		if there && (!c.c.Touches(x, c.z) || c.c.Touches(x.Add(time.Minute), c.z) || c.c.Touches(x.Add(-time.Minute), c.z)) {
			t.Errorf("%d: LeToca", i)
		}
	}
}

func TestValid(t *testing.T) {
	for i, c := range []struct {
		c   When
		yes bool
	}{{When{Type: "una", Date: "2026-02-28", Hour: "04:00"}, true}, {When{Type: "una", Date: "2026-02-30", Hour: "04:00"}, false}, {When{Type: "una", Hour: "04:00"}, false}, {When{Type: "una", Date: "2026-02-28", Hour: "4:00"}, false},
		{When{Type: "una", Date: "2026-02-28", Hour: "04:00", Days: []string{"lunes"}}, false}, {When{Type: "semanal", Hour: "04:00"}, false}, {When{Type: "semanal", Hour: "04:00", Days: []string{"lunes", "lunes"}}, false},
		{When{Type: "semanal", Hour: "04:00", Days: []string{"monday"}}, false}, {When{Type: "semanal", Hour: "04:00", Days: []string{"lunes"}, Date: "2026-01-01"}, false}, {When{Type: "diario", Hour: "04:00"}, false}} {
		if c.c.Valid() != c.yes {
			t.Error(i)
		}
	}
	a, b := When{Type: "semanal", Hour: "04:00", Days: []string{"lunes", "martes"}}, When{Type: "semanal", Hour: "04:00", Days: []string{"martes", "lunes"}}
	if !a.Same(b) || a.Same(When{Type: "semanal", Hour: "04:01", Days: b.Days}) {
		t.Error("igual")
	}
}
