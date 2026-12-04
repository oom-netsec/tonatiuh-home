// Package wifi: distancia calibrada a cada AP, redes vecinas y canal sugerido.
package wifi

import (
	"math"
	"slices"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

// Modelo log-distance: RSSI = P0 − 10·n·log10(d / 1 m). P0 y n se calibran por AP con los equipos de lugar conocido.
// El resultado es un anillo, no un punto: la señal varía ±4 dB sin que el equipo se mueva.
const (
	p0Tipico, nTipico = -40.0, 3.0
	nMin, nMax        = 1.5, 5.0
	margenDB          = 4
	minPuntos         = 3
)

func distanciaCm(rssi, p0, n float64) float64 { return 100 * math.Pow(10, (p0-rssi)/(10*n)) }

func distanciaReal(a, b inventario.Lugar, pisos []inventario.Piso) (float64, bool) {
	k := func(id string) int {
		return slices.IndexFunc(pisos, func(p inventario.Piso) bool { return p.ID == id })
	}
	i, j := k(a.Piso), k(b.Piso)
	if i < 0 || j < 0 {
		return 0, false
	}
	dz := 0.0
	for _, p := range pisos[min(i, j):max(i, j)] {
		dz += float64(p.AlturaCm)
	}
	return math.Sqrt((a.X-b.X)*(a.X-b.X) + (a.Y-b.Y)*(a.Y-b.Y) + dz*dz), true
}

type punto struct{ rssi, cm float64 }

// calibrar por mínimos cuadrados sobre x = log10(d / 1 m). Cero puntos = no alcanzó.
func calibrar(pts []punto) (p0, n float64, usados int) {
	if len(pts) < minPuntos {
		return p0Tipico, nTipico, 0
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
		return p0Tipico, nTipico, 0
	}
	m := sxy / sxx
	if n = -m / 10; n < nMin || n > nMax {
		return p0Tipico, nTipico, 0
	}
	return math.Round((my-m*mx)*100) / 100, math.Round(n*1000) / 1000, len(pts)
}

// APMapa es un AP con su calibración.
type APMapa struct {
	AP     string
	Lugar  inventario.Lugar
	P0, N  float64
	Fuente string // propia | casa | tipica
}

// Anillo de distancia de un cliente.
type Anillo struct {
	MAC, AP       string
	D, DMin, DMax float64
	Real          *float64
}

// Mapa arma la calibración y los anillos. rssi da la señal a usar de cada cliente (mediana de la última hora, o la de ahora).
func Mapa(f *inventario.Foto, clientes []lectura.Cliente, rssi func(lectura.Cliente) float64) ([]APMapa, []Anillo) {
	fijos := f.Fijos()
	senal, reales, porAP := map[string]float64{}, map[string]float64{}, map[string][]punto{}
	var todos []punto
	for _, c := range clientes {
		ap := f.DeAP(c.AP)
		if ap == nil || ap.Lugar == nil {
			continue
		}
		v := rssi(c)
		if v <= lectura.SinSenal {
			continue
		}
		senal[c.MAC] = v
		if e := fijos[c.MAC]; e != nil {
			if cm, hay := distanciaReal(*e.Lugar, *ap.Lugar, f.Pisos); hay {
				reales[c.MAC] = cm
				p := punto{senal[c.MAC], cm}
				porAP[c.AP], todos = append(porAP[c.AP], p), append(todos, p)
			}
		}
	}
	cp0, cn, cusados := calibrar(todos)
	aps, anillos := []APMapa{}, []Anillo{}
	cal := map[string]APMapa{}
	for _, e := range f.Vigentes() {
		if e.RolRed.AP == nil || e.Lugar == nil {
			continue
		}
		a := APMapa{AP: *e.RolRed.AP, Lugar: *e.Lugar, Fuente: "propia"}
		var n int
		if a.P0, a.N, n = calibrar(porAP[a.AP]); n == 0 {
			a.P0, a.N, a.Fuente = cp0, cn, "tipica"
			if cusados > 0 {
				a.Fuente = "casa"
			}
		}
		cal[a.AP] = a
		aps = append(aps, a)
	}
	for _, c := range clientes {
		r, hay := senal[c.MAC]
		a, hay2 := cal[c.AP]
		if !hay || !hay2 {
			continue
		}
		x := Anillo{MAC: c.MAC, AP: c.AP, D: math.Round(distanciaCm(r, a.P0, a.N)), DMin: math.Round(distanciaCm(r+margenDB, a.P0, a.N)), DMax: math.Round(distanciaCm(r-margenDB, a.P0, a.N))}
		if cm, hay := reales[c.MAC]; hay {
			cm = math.Round(cm)
			x.Real = &cm
		}
		anillos = append(anillos, x)
	}
	return aps, anillos
}

// CalidadSNR (1.17): ≥ 25 buena, de 15 a 25 regular, < 15 mala.
func CalidadSNR(snr float64) string {
	switch {
	case snr >= 25:
		return "buena"
	case snr >= 15:
		return "regular"
	}
	return "mala"
}

// Peor de dos calidades; vacía si faltan las dos.
func Peor(a, b string) string {
	orden := map[string]int{"": 0, "buena": 1, "regular": 2, "mala": 3}
	if orden[b] > orden[a] {
		return b
	}
	return a
}

// Calidad de una señal: la misma regla de siempre.
func Calidad(rssi float64) string {
	switch {
	case rssi >= -67:
		return "buena"
	case rssi >= -75:
		return "regular"
	}
	return "mala"
}
