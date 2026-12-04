package wifi

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"tonatiuh/backend/internal/lectura"
)

// Qué canal de 2.4 GHz estorba menos. Solo sugiere: no cambia nada.
var canales24 = []int{1, 6, 11}

const (
	pisoRuido  = -95 // dBm: por debajo no estorba
	pesoPropio = 60  // otro AP propio en el mismo canal pesa como un vecino a -35 dBm: no conviene repetirlo
	mejora     = 0.7 // sugerir solo si el otro canal carga menos del 70 %
)

// Vecino con el equipo propio al que se parece, si es de la casa.
type Vecino struct {
	lectura.Vecino
	Propio *string
}

// Canal en uso por redes ajenas.
type Canal struct {
	Banda                   string
	Canal, Redes, MasFuerte int
}

// Sugerencia para un AP; Sugerido nulo = el suyo está bien.
type Sugerencia struct {
	AP       string
	Canal    int
	Sugerido *int
	Carga    map[int]int
}

// Vecinos resume lo que oyen los APs. nombres: MAC → nombre del inventario.
func Vecinos(v []lectura.Vecino, aps []lectura.AP, nombres map[string]string) ([]Vecino, []Canal, []Sugerencia) {
	r := []Vecino{}
	type llave struct {
		banda string
		canal int
	}
	canales := map[llave]*Canal{}
	macs := slices.Sorted(maps.Keys(nombres))
	for _, x := range v {
		n := Vecino{Vecino: x}
		for _, m := range macs { // un router de la casa usa MAC vecinas a la suya: mismos 5 primeros octetos
			if len(m) == 17 && len(x.MAC) == 17 && m[:14] == x.MAC[:14] && nombres[m] != "" {
				s := nombres[m]
				n.Propio = &s
				break
			}
		}
		r = append(r, n)
		k := llave{x.Banda, x.Canal}
		if canales[k] == nil {
			canales[k] = &Canal{Banda: x.Banda, Canal: x.Canal, MasFuerte: -100}
		}
		canales[k].Redes++
		canales[k].MasFuerte = max(canales[k].MasFuerte, x.RSSI)
	}
	slices.SortStableFunc(r, func(a, b Vecino) int { return cmp.Compare(b.RSSI, a.RSSI) })
	c := []Canal{}
	for _, x := range canales {
		c = append(c, *x)
	}
	slices.SortFunc(c, func(a, b Canal) int { return cmp.Or(cmp.Compare(a.Banda, b.Banda), cmp.Compare(a.Canal, b.Canal)) })
	return r, c, sugerir(v, aps)
}

func cerca(a, b int) bool { return a-b < 5 && b-a < 5 }

func sugerir(v []lectura.Vecino, aps []lectura.AP) []Sugerencia {
	usados := map[string]int{}
	for _, a := range aps {
		for _, r := range a.Radios {
			if r.Banda == "2.4 GHz" && r.Encendido && r.Canal != nil && *r.Canal != 0 {
				usados[a.Nombre] = *r.Canal
			}
		}
	}
	s := []Sugerencia{}
	for _, ap := range slices.Sorted(maps.Keys(usados)) {
		actual := usados[ap]
		x := Sugerencia{AP: ap, Canal: actual, Carga: map[int]int{}}
		total := 0
		for _, c := range canales24 {
			for _, n := range v {
				if n.AP == ap && n.Banda == "2.4 GHz" && cerca(n.Canal, c) {
					x.Carga[c] += max(0, n.RSSI-pisoRuido)
				}
			}
			for otro, k := range usados {
				if otro != ap && cerca(k, c) {
					x.Carga[c] += pesoPropio
				}
			}
			x.Carga[c] += 0
			total += x.Carga[c]
		}
		mejor, menos := 0, math.MaxInt
		for _, c := range canales24 { // a igual carga, quedarse en el actual
			if x.Carga[c] < menos || x.Carga[c] == menos && c == actual {
				mejor, menos = c, x.Carga[c]
			}
		}
		de, hay := x.Carga[actual]
		if !hay {
			de = total
		}
		if mejor != actual && float64(menos) < mejora*float64(de) {
			x.Sugerido = &mejor
		}
		s = append(s, x)
	}
	return s
}
