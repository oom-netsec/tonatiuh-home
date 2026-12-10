// Package wifi: calibrated distance to each AP, neighboring networks and a suggested channel.
package wifi

import (
	"math"
	"slices"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

// Log-distance model: RSSI = P0 − 10·n·log10(d / 1 m). P0 and n are calibrated per AP with the devices whose location is known.
// The result is a ring, not a point: the signal varies ±4 dB without the device moving.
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
	return math.Sqrt((a.X-b.X)*(a.X-b.X) + (a.Y-b.Y)*(a.Y-b.Y) + dz*dz), true
}

type point struct{ rssi, cm float64 }

// calibrate by least squares over x = log10(d / 1 m). Zero points = there weren't enough.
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
	if sxx < 1e-6 { // all at the same distance: n can't be solved for
		return typicalP0, nTypical, 0
	}
	m := sxy / sxx
	if n = -m / 10; n < nMin || n > nMax {
		return typicalP0, nTypical, 0
	}
	return math.Round((my-m*mx)*100) / 100, math.Round(n*1000) / 1000, len(pts)
}

// APMap is an AP with its calibration.
type APMap struct {
	AP       string
	Location inventory.Location
	P0, N    float64
	Source   string // own | home | typical
}

// Ring of distance for a client.
type Ring struct {
	MAC, AP       string
	D, DMin, DMax float64
	Real          *float64
}

// Map builds the calibration and the rings. rssi gives the signal to use for each client (the median of the last hour, or the current one).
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
		a := APMap{AP: *e.NetworkRole.AP, Location: *e.Location, Source: "own"}
		var n int
		if a.P0, a.N, n = calibrate(byAP[a.AP]); n == 0 {
			a.P0, a.N, a.Source = cp0, cn, "typical"
			if cusados > 0 {
				a.Source = "home"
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

// SNRQuality: ≥ 25 good, 15 to 25 regular, < 15 bad.
func SNRQuality(snr float64) string {
	switch {
	case snr >= 25:
		return "good"
	case snr >= 15:
		return "regular"
	}
	return "bad"
}

// Worst of two qualities; empty if both are missing.
func Worst(a, b string) string {
	order := map[string]int{"": 0, "good": 1, "regular": 2, "bad": 3}
	if order[b] > order[a] {
		return b
	}
	return a
}

// Quality of a signal: the same rule as always.
func Quality(rssi float64) string {
	switch {
	case rssi >= -67:
		return "good"
	case rssi >= -75:
		return "regular"
	}
	return "bad"
}
