package agenda

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func zona(t *testing.T, n string) *time.Location {
	z, err := time.LoadLocation(n)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestSiguiente(t *testing.T) {
	mx, ny := zona(t, "Etc/GMT+6"), zona(t, "America/New_York")
	de := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(s, err)
		}
		return x
	}
	for i, c := range []struct {
		c      Cuando
		z      *time.Location
		desde  string
		quiero string // vacío: ya no hay
	}{
		{Cuando{Tipo: "una", Fecha: "2026-12-02", Hora: "04:00"}, mx, "2026-12-01T18:00:00Z", "2026-12-02T10:00:00Z"},
		{Cuando{Tipo: "una", Fecha: "2026-12-02", Hora: "04:00"}, mx, "2026-12-02T10:00:00Z", ""}, // justo a esa hora ya no es «después»
		{Cuando{Tipo: "semanal", Hora: "23:30", Dias: []string{"lunes"}}, mx, "2026-12-01T18:00:00Z", "2026-12-08T05:30:00Z"},
		{Cuando{Tipo: "semanal", Hora: "23:30", Dias: []string{"martes", "lunes"}}, mx, "2026-12-01T18:00:00Z", "2026-12-02T05:30:00Z"},
		{Cuando{Tipo: "semanal", Hora: "23:30", Dias: []string{"martes"}}, mx, "2026-12-02T05:30:00Z", "2026-12-09T05:30:00Z"},
		// 2022 fue el último año con horario de verano en México
		{Cuando{Tipo: "una", Fecha: "2022-04-03", Hora: "02:30"}, mx, "2022-04-01T00:00:00Z", "2022-04-03T08:00:00Z"}, // no existe: las 3:00
		{Cuando{Tipo: "una", Fecha: "2022-10-30", Hora: "01:30"}, mx, "2022-10-29T00:00:00Z", "2022-10-30T06:30:00Z"}, // dos veces: la primera
		{Cuando{Tipo: "una", Fecha: "2026-03-08", Hora: "02:30"}, ny, "2026-03-01T00:00:00Z", "2026-03-08T07:00:00Z"},
		{Cuando{Tipo: "una", Fecha: "2026-11-01", Hora: "01:30"}, ny, "2026-10-31T00:00:00Z", "2026-11-01T05:30:00Z"},
		{Cuando{Tipo: "semanal", Hora: "02:30", Dias: []string{"domingo"}}, ny, "2026-03-07T00:00:00Z", "2026-03-08T07:00:00Z"},
		{Cuando{Tipo: "semanal", Hora: "01:30", Dias: []string{"domingo"}}, ny, "2026-11-01T05:30:00Z", "2026-11-08T06:30:00Z"}, // la segunda 1:30 no cuenta
	} {
		x, hay := c.c.Siguiente(de(c.desde), c.z)
		if hay != (c.quiero != "") || hay && !x.Equal(de(c.quiero)) {
			t.Errorf("%d: %v %v, se esperaba %s", i, x, hay, c.quiero)
		}
		if hay && (!c.c.LeToca(x, c.z) || c.c.LeToca(x.Add(time.Minute), c.z) || c.c.LeToca(x.Add(-time.Minute), c.z)) {
			t.Errorf("%d: LeToca", i)
		}
	}
}

func TestValido(t *testing.T) {
	for i, c := range []struct {
		c  Cuando
		si bool
	}{{Cuando{Tipo: "una", Fecha: "2026-02-28", Hora: "04:00"}, true}, {Cuando{Tipo: "una", Fecha: "2026-02-30", Hora: "04:00"}, false}, {Cuando{Tipo: "una", Hora: "04:00"}, false}, {Cuando{Tipo: "una", Fecha: "2026-02-28", Hora: "4:00"}, false},
		{Cuando{Tipo: "una", Fecha: "2026-02-28", Hora: "04:00", Dias: []string{"lunes"}}, false}, {Cuando{Tipo: "semanal", Hora: "04:00"}, false}, {Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"lunes", "lunes"}}, false},
		{Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"monday"}}, false}, {Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"lunes"}, Fecha: "2026-01-01"}, false}, {Cuando{Tipo: "diario", Hora: "04:00"}, false}} {
		if c.c.Valido() != c.si {
			t.Error(i)
		}
	}
	a, b := Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"lunes", "martes"}}, Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"martes", "lunes"}}
	if !a.Igual(b) || a.Igual(Cuando{Tipo: "semanal", Hora: "04:01", Dias: b.Dias}) {
		t.Error("igual")
	}
}
