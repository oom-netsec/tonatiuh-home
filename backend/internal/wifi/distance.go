// Package wifi: distancia calibrada a cada AP, redes vecinas y canal sugerido.
package wifi

import (
	"math"
	"slices"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// Modelo log-distance: RSSI = P0 − 10·n·log10(d / 1 m). P0 y n se calibran por AP con los equipos de lugar conocido.
// El resultado es un anillo, no un punto: la señal varía ±4 dB sin que el equipo se mueva.
const (
	typicalP0, nTypical = -40.0, 3.0
	nMin, nMax          = 1.5, 5.0
	dbMargin            = 4
	minPoints           = 3
)

func distanceCm(rssi, p0, n float64) float64 { return 100 * math.Pow(10, (p0-rssi)/(10*n)) }

func realDistance(a, b inventory.Location, floors []inventory.Floor) (float64, bool) {
	k := func(id string) int {
		return slices.IndexFunc(floors, func(p inventory.Floor) bool { return p.ID == id })
	}
	i, j := k(a.Floor), k(b.Floor)
	if i < 0 || j < 0 {
		return 0, false
	}
	dz := 0.0
	for _, p := range floors[min(i, j):max(i, j)] {
		dz += float64(p.HeightCm)
	}
	return math.Sqrt((a.X-b.X)*(a.X-b.X) + (a.And-b.And)*(a.And-b.And) + dz*dz), true
}

type point struct{ rssi, cm float64 }

// calibrar por mínimos cuadrados sobre x = log10(d / 1 m). Cero puntos = no alcanzó.
func calibrate(pts []point) (p0, n float64, used int) {
	if len(pts) < minPoints {
		return typicalP0, nTypical, 0
	}
	x := make([]float64, len(pts))
	var mx, my float64
	for i, p := range pts {
		x[i] = math.Log10(max(p.cm, 50) / 100)
		mx += x[i] / float64(len(pts))
		my += p.rssi / float64(len(pts))
	}
	var sxx, sxy float64
	for i, p := range pts {
		sxx += (x[i] - mx) * (x[i] - mx)
		sxy += (x[i] - mx) * (p.rssi - my)
	}
	if sxx < 1e-6 { // todos a la misma distancia: no se puede despejar n
		return typicalP0, nTypical, 0
	}
	m := sxy / sxx
	if n = -m / 10; n < nMin || n > nMax {
		return typicalP0, nTypical, 0
	}
	return math.Round((my-m*mx)*100) / 100, math.Round(n*1000) / 1000, len(pts)
}

// APMapa es un AP con su calibración.
type APMap struct {
	AP       string
	Location inventory.Location
	P0, N    float64
	Source   string // propia | casa | tipica
}

// Anillo de distancia de un cliente.
type Ring struct {
	MAC, AP       string
	D, DMin, DMax float64
	Real          *float64
}

// Mapa arma la calibración y los anillos. rssi da la señal a usar de cada cliente (mediana de la última hora, o la de ahora).
func Map(f *inventory.Snapshot, clients []reading.Client, rssi func(reading.Client) float64) ([]APMap, []Ring) {
	fixed := f.Fixed()
	signal, real, byAP := map[string]float64{}, map[string]float64{}, map[string][]point{}
	var all []point
	for _, c := range clients {
		ap := f.FromAP(c.AP)
		if ap == nil || ap.Location == nil {
			continue
		}
		v := rssi(c)
		if v <= reading.NoSignal {
			continue
		}
		signal[c.MAC] = v
		if e := fixed[c.MAC]; e != nil {
			if cm, there := realDistance(*e.Location, *ap.Location, f.Floors); there {
				real[c.MAC] = cm
				p := point{signal[c.MAC], cm}
				byAP[c.AP], all = append(byAP[c.AP], p), append(all, p)
			}
		}
	}
	cp0, cn, cusados := calibrate(all)
	aps, rings := []APMap{}, []Ring{}
	cal := map[string]APMap{}
	for _, e := range f.Current() {
		if e.NetworkRole.AP == nil || e.Location == nil {
			continue
		}
		a := APMap{AP: *e.NetworkRole.AP, Location: *e.Location, Source: "propia"}
		var n int
		if a.P0, a.N, n = calibrate(byAP[a.AP]); n == 0 {
			a.P0, a.N, a.Source = cp0, cn, "tipica"
			if cusados > 0 {
				a.Source = "casa"
			}
		}
		cal[a.AP] = a
		aps = append(aps, a)
	}
	for _, c := range clients {
		r, there := signal[c.MAC]
		a, there2 := cal[c.AP]
		if !there || !there2 {
			continue
		}
		x := Ring{MAC: c.MAC, AP: c.AP, D: math.Round(distanceCm(r, a.P0, a.N)), DMin: math.Round(distanceCm(r+dbMargin, a.P0, a.N)), DMax: math.Round(distanceCm(r-dbMargin, a.P0, a.N))}
		if cm, there := real[c.MAC]; there {
			cm = math.Round(cm)
			x.Real = &cm
		}
		rings = append(rings, x)
	}
	return aps, rings
}

// CalidadSNR: ≥ 25 buena, de 15 a 25 regular, < 15 mala.
func SNRQuality(snr float64) string {
	switch {
	case snr >= 25:
		return "buena"
	case snr >= 15:
		return "regular"
	}
	return "mala"
}

// Peor de dos calidades; vacía si faltan las dos.
func Worst(a, b string) string {
	order := map[string]int{"": 0, "buena": 1, "regular": 2, "mala": 3}
	if order[b] > order[a] {
		return b
	}
	return a
}

// Calidad de una señal: la misma regla de siempre.
func Quality(rssi float64) string {
	switch {
	case rssi >= -67:
		return "buena"
	case rssi >= -75:
		return "regular"
	}
	return "mala"
}
