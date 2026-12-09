package wifi

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"tonatiuh/backend/internal/reading"
)

// Qué canal de 2.4 GHz estorba menos. Solo sugiere: no cambia nada.
var channels24 = []int{1, 6, 11}

const (
	noiseFloor  = -95 // dBm: por debajo no estorba
	ownWeight   = 60  // otro AP propio en el mismo canal pesa como un vecino a -35 dBm: no conviene repetirlo
	improvement = 0.7 // sugerir solo si el otro canal carga menos del 70 %
)

// Vecino con el equipo propio al que se parece, si es de la casa.
type Neighbor struct {
	reading.Neighbor
	Own *string
}

// Canal en uso por redes ajenas.
type Channel struct {
	Band                         string
	Channel, Networks, Strongest int
}

// Sugerencia para un AP; Sugerido nulo = el suyo está bien.
type Suggestion struct {
	AP        string
	Channel   int
	Suggested *int
	Load      map[int]int
}

// Vecinos resume lo que oyen los APs. nombres: MAC → nombre del inventario.
func Neighbors(v []reading.Neighbor, aps []reading.AP, names map[string]string) ([]Neighbor, []Channel, []Suggestion) {
	r := []Neighbor{}
	type key struct {
		band    string
		channel int
	}
	channels := map[key]*Channel{}
	macs := slices.Sorted(maps.Keys(names))
	for _, x := range v {
		n := Neighbor{Neighbor: x}
		for _, m := range macs { // un router de la casa usa MAC vecinas a la suya: mismos 5 primeros octetos
			if len(m) == 17 && len(x.MAC) == 17 && m[:14] == x.MAC[:14] && names[m] != "" {
				s := names[m]
				n.Own = &s
				break
			}
		}
		r = append(r, n)
		k := key{x.Band, x.Channel}
		if channels[k] == nil {
			channels[k] = &Channel{Band: x.Band, Channel: x.Channel, Strongest: -100}
		}
		channels[k].Networks++
		channels[k].Strongest = max(channels[k].Strongest, x.RSSI)
	}
	slices.SortStableFunc(r, func(a, b Neighbor) int { return cmp.Compare(b.RSSI, a.RSSI) })
	c := []Channel{}
	for _, x := range channels {
		c = append(c, *x)
	}
	slices.SortFunc(c, func(a, b Channel) int { return cmp.Or(cmp.Compare(a.Band, b.Band), cmp.Compare(a.Channel, b.Channel)) })
	return r, c, suggest(v, aps)
}

func near(a, b int) bool { return a-b < 5 && b-a < 5 }

func suggest(v []reading.Neighbor, aps []reading.AP) []Suggestion {
	used := map[string]int{}
	for _, a := range aps {
		for _, r := range a.Radios {
			if r.Band == "2.4 GHz" && r.On && r.Channel != nil && *r.Channel != 0 {
				used[a.Name] = *r.Channel
			}
		}
	}
	s := []Suggestion{}
	for _, ap := range slices.Sorted(maps.Keys(used)) {
		current := used[ap]
		x := Suggestion{AP: ap, Channel: current, Load: map[int]int{}}
		total := 0
		for _, c := range channels24 {
			for _, n := range v {
				if n.AP == ap && n.Band == "2.4 GHz" && near(n.Channel, c) {
					x.Load[c] += max(0, n.RSSI-noiseFloor)
				}
			}
			for other, k := range used {
				if other != ap && near(k, c) {
					x.Load[c] += ownWeight
				}
			}
			x.Load[c] += 0
			total += x.Load[c]
		}
		best, less := 0, math.MaxInt
		for _, c := range channels24 { // a igual carga, quedarse en el actual
			if x.Load[c] < less || x.Load[c] == less && c == current {
				best, less = c, x.Load[c]
			}
		}
		de, there := x.Load[current]
		if !there {
			de = total
		}
		if best != current && float64(less) < improvement*float64(de) {
			x.Suggested = &best
		}
		s = append(s, x)
	}
	return s
}
