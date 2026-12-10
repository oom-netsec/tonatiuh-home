package wifi

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"tonatiuh/backend/internal/reading"
)

// Which 2.4 GHz channel gets in the way least. It only suggests: it changes nothing.
var channels24 = []int{1, 6, 11}

const (
	noiseFloor  = -95 // dBm: below this it doesn't get in the way
	ownWeight   = 60  // another own AP on the same channel weighs like a neighbor at -35 dBm: better not to repeat it
	improvement = 0.7 // suggest only if the other channel carries less than 70 %
)

// Neighbor with the own device it resembles, if it belongs to the home.
type Neighbor struct {
	reading.Neighbor
	Own *string
}

// Channel in use by other people's networks.
type Channel struct {
	Band                         string
	Channel, Networks, Strongest int
}

// Suggestion for an AP; a nil Suggested = its own channel is fine.
type Suggestion struct {
	AP        string
	Channel   int
	Suggested *int
	Load      map[int]int
}

// Neighbors summarizes what the APs hear. names: MAC → name in the inventory.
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
		for _, m := range macs { // a home router uses MACs next to its own: the same first 5 octets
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
		for _, c := range channels24 { // with equal load, stay on the current one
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
