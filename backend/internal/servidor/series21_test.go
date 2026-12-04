package servidor

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/series"
)

const h0 = int64(1_800_000_000) / 3600 * 3600

// forma: «v» por punto con valor, «_» por punto vacío (hueco), con su hora relativa a h0 en segundos.
func forma(r api.Serie) (l []string) {
	for _, p := range r.Puntos {
		x := "v"
		if p.V == nil {
			x = "_"
		}
		l = append(l, x+time.Duration((p.T.Unix()-h0)*int64(time.Second)).String())
	}
	return l
}

func igual(t *testing.T, que string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, quiero %v", que, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: %v, quiero %v", que, got, want)
		}
	}
}

// 1.21: lo no medido al final del rango sale como hueco (un punto vacío), y en medio también, en las cuatro formas de serie: tramos,
// por hora desde tramos, por hora guardada (MetricaHoras) y las tasas de los puertos.
func TestSeriesConHuecoFinal(t *testing.T) {
	fin := h0 + 3*3600
	r := tramos(api.Serie{}, []series.Tramo{{Desde: h0, Hasta: h0 + 600, V: 1}}, h0, fin)
	igual(t, "tramos", forma(r), "v0s", "v10m0s", "_11m0s")
	r = porHora(api.Serie{PorHora: true}, []series.Tramo{{Desde: h0, Hasta: h0 + 600, V: 1}, {Desde: h0 + 2*3600, Hasta: h0 + 2*3600 + 60, V: 2}}, h0, fin)
	igual(t, "por hora", forma(r), "v0s", "_1h0m0s", "v2h0m0s")
	r = porHora(api.Serie{PorHora: true}, []series.Tramo{{Desde: h0, Hasta: h0 + 600, V: 1}}, h0, fin)
	igual(t, "por hora, sin el final", forma(r), "v0s", "_1h0m0s")
	r = horasGuardadas(api.Serie{PorHora: true}, []series.Hora{{TS: h0, Prom: 1}, {TS: h0 + 2*3600, Prom: 2}}, nil, h0, h0+5*3600)
	igual(t, "horas guardadas", forma(r), "v0s", "_1h0m0s", "v2h0m0s", "_3h0m0s")
	m := func(ts int64) series.MuestraPuerto { return series.MuestraPuerto{TS: ts, Segundos: 60, EntradaBps: 5} }
	ent := func(x series.MuestraPuerto) float64 { return float64(x.EntradaBps) }
	r = tasas(api.Serie{}, []series.MuestraPuerto{m(h0), m(h0 + 60), m(h0 + 1200)}, ent, h0+3600)
	igual(t, "tasas", forma(r), "v0s", "v1m0s", "_2m0s", "v20m0s", "_21m0s")
	r = tasas(api.Serie{PorHora: true}, []series.MuestraPuerto{m(h0), m(h0 + 2*3600)}, ent, fin)
	igual(t, "tasas por hora", forma(r), "v0s", "_1h0m0s", "v2h0m0s")
}

// Revisión de 1.21: la hora en curso (que resumirHoras aún no guarda) sale de las crudas; el hueco final solo si de verdad no se midió.
// En las tasas por hora, la hora recién empezada no es hueco si la última muestra es reciente.
func TestHoraEnCursoNoEsHueco(t *testing.T) {
	var guardadas []series.Hora
	for i := range int64(12) {
		guardadas = append(guardadas, series.Hora{TS: h0 + i*3600, Prom: 1})
	}
	fin := h0 + 12*3600 + 1800 // 12:30
	r := horasGuardadas(api.Serie{PorHora: true}, guardadas, []series.Tramo{{Desde: h0 + 12*3600, Hasta: fin - 60, V: 5}}, h0, fin)
	if f := forma(r); f[len(f)-1] != "v12h0m0s" || len(f) != 13 {
		t.Fatal("con crudas de 12:00 a 12:30:", f)
	}
	r = horasGuardadas(api.Serie{PorHora: true}, guardadas, []series.Tramo{{Desde: h0 + 11*3600, Hasta: h0 + 11*3600 + 1800, V: 5}}, h0, fin)
	if f := forma(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("sin crudas desde 11:30:", f)
	}
	m := func(ts int64) series.MuestraPuerto { return series.MuestraPuerto{TS: ts, Segundos: 60, EntradaBps: 5} }
	ent := func(x series.MuestraPuerto) float64 { return float64(x.EntradaBps) }
	var l []series.MuestraPuerto
	for ts := h0 + 11*3600; ts < h0+12*3600; ts += 60 {
		l = append(l, m(ts))
	}
	r = tasas(api.Serie{PorHora: true}, l, ent, h0+12*3600+30) // 12:00:30, la última muestra a las 11:59
	if f := forma(r); f[len(f)-1] != "v11h0m0s" {
		t.Fatal("la hora recién empezada no es hueco:", f)
	}
	r = tasas(api.Serie{PorHora: true}, l[:30], ent, h0+12*3600+1800) // sin muestras desde 11:30
	if f := forma(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("sin muestras desde 11:30:", f)
	}
}

// Revisión de 1.21: tras un apagón largo (06:00 a 10:59), a las 12:02 sin guardar aún la 11, la gráfica por hora no une el hueco:
// […v5h, _6h, v11h, v12h].
func TestApagonLargoPorHora(t *testing.T) {
	var guardadas []series.Hora
	for i := range int64(6) {
		guardadas = append(guardadas, series.Hora{TS: h0 + i*3600, Prom: 1})
	}
	fin := h0 + 12*3600 + 120
	r := horasGuardadas(api.Serie{PorHora: true}, guardadas, []series.Tramo{{Desde: h0 + 11*3600, Hasta: fin - 60, V: 5}}, h0, fin)
	f := forma(r)
	igual(t, "apagón", f[len(f)-4:], "v5h0m0s", "_6h0m0s", "v11h0m0s", "v12h0m0s")
}
