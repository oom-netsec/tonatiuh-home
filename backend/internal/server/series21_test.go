package server

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/series"
)

const h0 = int64(1_800_000_000) / 3600 * 3600

// forma: «v» por punto con valor, «_» por punto vacío (hueco), con su hora relativa a h0 en segundos.
func shape(r api.Series) (l []string) {
	for _, p := range r.Points {
		x := "v"
		if p.V == nil {
			x = "_"
		}
		l = append(l, x+time.Duration((p.T.Unix()-h0)*int64(time.Second)).String())
	}
	return l
}

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, quiero %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: %v, quiero %v", what, got, want)
		}
	}
}

// Lo no medido al final del rango sale como hueco (un punto vacío), y en medio también, en las cuatro formas de serie: tramos,
// por hora desde tramos, por hora guardada (MetricaHoras) y las tasas de los puertos.
func TestSeriesWithFinalGap(t *testing.T) {
	end := h0 + 3*3600
	r := segments(api.Series{}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}}, h0, end)
	equal(t, "tramos", shape(r), "v0s", "v10m0s", "_11m0s")
	r = byHour(api.Series{PerHour: true}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}, {Since: h0 + 2*3600, Until: h0 + 2*3600 + 60, V: 2}}, h0, end)
	equal(t, "por hora", shape(r), "v0s", "_1h0m0s", "v2h0m0s")
	r = byHour(api.Series{PerHour: true}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}}, h0, end)
	equal(t, "por hora, sin el final", shape(r), "v0s", "_1h0m0s")
	r = savedHours(api.Series{PerHour: true}, []series.Hour{{TS: h0, Avg: 1}, {TS: h0 + 2*3600, Avg: 2}}, nil, h0, h0+5*3600)
	equal(t, "horas guardadas", shape(r), "v0s", "_1h0m0s", "v2h0m0s", "_3h0m0s")
	m := func(ts int64) series.PortSample { return series.PortSample{TS: ts, Seconds: 60, InBps: 5} }
	ent := func(x series.PortSample) float64 { return float64(x.InBps) }
	r = rates(api.Series{}, []series.PortSample{m(h0), m(h0 + 60), m(h0 + 1200)}, ent, h0+3600)
	equal(t, "tasas", shape(r), "v0s", "v1m0s", "_2m0s", "v20m0s", "_21m0s")
	r = rates(api.Series{PerHour: true}, []series.PortSample{m(h0), m(h0 + 2*3600)}, ent, end)
	equal(t, "tasas por hora", shape(r), "v0s", "_1h0m0s", "v2h0m0s")
}

// La hora en curso (que resumirHoras aún no guarda) sale de las crudas; el hueco final solo si de verdad no se midió.
// En las tasas por hora, la hora recién empezada no es hueco si la última muestra es reciente.
func TestHourInProgressNotIsGap(t *testing.T) {
	var saved []series.Hour
	for i := range int64(12) {
		saved = append(saved, series.Hour{TS: h0 + i*3600, Avg: 1})
	}
	end := h0 + 12*3600 + 1800 // 12:30
	r := savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 12*3600, Until: end - 60, V: 5}}, h0, end)
	if f := shape(r); f[len(f)-1] != "v12h0m0s" || len(f) != 13 {
		t.Fatal("con crudas de 12:00 a 12:30:", f)
	}
	r = savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 11*3600, Until: h0 + 11*3600 + 1800, V: 5}}, h0, end)
	if f := shape(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("sin crudas desde 11:30:", f)
	}
	m := func(ts int64) series.PortSample { return series.PortSample{TS: ts, Seconds: 60, InBps: 5} }
	ent := func(x series.PortSample) float64 { return float64(x.InBps) }
	var l []series.PortSample
	for ts := h0 + 11*3600; ts < h0+12*3600; ts += 60 {
		l = append(l, m(ts))
	}
	r = rates(api.Series{PerHour: true}, l, ent, h0+12*3600+30) // 12:00:30, la última muestra a las 11:59
	if f := shape(r); f[len(f)-1] != "v11h0m0s" {
		t.Fatal("la hora recién empezada no es hueco:", f)
	}
	r = rates(api.Series{PerHour: true}, l[:30], ent, h0+12*3600+1800) // sin muestras desde 11:30
	if f := shape(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("sin muestras desde 11:30:", f)
	}
}

// Tras un apagón largo (06:00 a 10:59), a las 12:02 sin guardar aún la 11, la gráfica por hora no une el hueco:
// […v5h, _6h, v11h, v12h].
func TestOutageLengthByHour(t *testing.T) {
	var saved []series.Hour
	for i := range int64(6) {
		saved = append(saved, series.Hour{TS: h0 + i*3600, Avg: 1})
	}
	end := h0 + 12*3600 + 120
	r := savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 11*3600, Until: end - 60, V: 5}}, h0, end)
	f := shape(r)
	equal(t, "apagón", f[len(f)-4:], "v5h0m0s", "_6h0m0s", "v11h0m0s", "v12h0m0s")
}
