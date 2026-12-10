package reports

import (
	"context"
	"fmt"
	"slices"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/texts"
)

const grace = 10 * 60 // s: iPhones put Wi-Fi to sleep with the screen off

// Present says whether a tracked device is at home.
type Present struct {
	Device *inventory.Device
	InHome bool
	Floor  *string
	Where  string
	Texts  texts.Texts
	Seen   *int64
}

// Presence now. Cisco Wi-Fi wins: it tells the floor more precisely.
func (b Base) Presence(clients []reading.Client, ports []reading.Port) []Present {
	cable := map[string]string{}
	for _, p := range ports {
		if p.Neighbor == nil {
			for _, m := range p.MACs {
				cable[m.MAC] = p.Port
			}
		}
	}
	seen := b.S.SeenAll()
	r := []Present{}
	for _, e := range b.Inv.Presence() {
		x, t := Present{Device: e, Where: "outside"}, texts.T("location.outside")
		macs := e.MACs()
		for _, m := range macs {
			if v, there := seen[m]; there && (x.Seen == nil || v.Last > *x.Seen) {
				u := v.Last
				x.Seen = &u
			}
		}
		now := b.now()
		if i := slices.IndexFunc(clients, func(c reading.Client) bool { return slices.Contains(macs, c.MAC) }); i >= 0 {
			x.InHome, x.Floor, x.Where, x.Seen = true, b.Inv.APFloor(clients[i].AP), "AP "+clients[i].AP, &now
			t = texts.T("location.ap", "ap", clients[i].AP)
		} else if i := slices.IndexFunc(macs, func(m string) bool { return cable[m] != "" }); i >= 0 {
			x.InHome, x.Seen, x.Where = true, &now, "switch "+cable[macs[i]]
			t = texts.T("location.switch", "port", cable[macs[i]])
			if b.TplinkPort != "" && cable[macs[i]] == b.TplinkPort { // 0.1: no fixed port; the floor, if known, is the TP-Link's on the floor plan
				x.Where = "TP-Link Wi-Fi"
				t = texts.T("location.wifi_tplink")
			}
		} else if x.Seen != nil && now-*x.Seen <= grace {
			x.InHome, x.Where = true, fmt.Sprintf("seen %d min ago", (now-*x.Seen)/60)
			t = texts.T("location.seen_ago", "ago", (now-*x.Seen)/60*60)
		}
		x.Texts = texts.Texts{"where": t}
		r = append(r, x)
	}
	return r
}

// Band is a stretch of the timeline.
type Band struct {
	Since, Until int64
	InHome       bool
	Floor        *string
}

type interval struct {
	ini, end int64
	floor    *string
	rate     int64 // the grace between this one and the next: the usual one, or the TP-Link's rate
}

// PresenceTimeline returns home / away and floor bands. The switch remembers a MAC for 5 min: where Cisco Wi-Fi sees it, Wi-Fi wins.
func (b Base) PresenceTimeline(ctx context.Context, e *inventory.Device, hours int) ([]Band, error) {
	ini, end := b.now()-int64(hours)*3600, b.now()+1
	var wifi, cable []interval
	var byEWC, byTplink bool
	for _, m := range e.MACs() {
		w, err := b.S.FromClient(ctx, m, ini, end)
		if err != nil {
			return nil, err
		}
		for _, t := range w {
			floor := b.Inv.APFloor(t.AP)
			if t.AP == reading.APTplink { // 0.1: which floor the TP-Link is on is unknown
				floor = nil
				byTplink = true
			} else {
				byEWC = true
			}
			rate := int64(grace)
			if t.AP == reading.APTplink {
				rate = series.TplinkGap
			}
			wifi = append(wifi, interval{max(t.Since, ini), t.Until, floor, rate})
		}
		c, err := b.S.Cable(ctx, m, ini, end)
		if err != nil {
			return nil, err
		}
		for _, t := range c { // over cable the floor is unknown
			cable = append(cable, interval{max(t.Since, ini), t.Until, nil, grace})
		}
	}
	// a gap wherever what sees it did not measure: over Wi-Fi, the EWC and its APs; over cable, the switch. If it uses both, it is
	// enough that one did not measure: there it is unknown where it was.
	var gaps [][2]int64
	for _, x := range []struct {
		uses    bool
		pattern string
	}{{uses: byEWC, pattern: "ap.*"}, {uses: byTplink, pattern: "tplink.*"}, {uses: len(cable) > 0, pattern: "sw.*"}} { // what each reading of the EWC (its APs), the TP-Link and the switch stores
		if !x.uses {
			continue
		}
		h, err := b.S.Gaps(ctx, ini, end, grace, x.pattern)
		if err != nil {
			return nil, err
		}
		gaps = append(gaps, h...)
	}
	return noGaps(bands(slices.Concat(wifi, subtract(cable, wifi))), mergeGaps(gaps)), nil
}

// mergeGaps sorts the gaps and merges the overlapping ones.
func mergeGaps(l [][2]int64) [][2]int64 {
	slices.SortFunc(l, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	var r [][2]int64
	for _, h := range l {
		if n := len(r); n > 0 && h[0] <= r[n-1][1] {
			r[n-1][1] = max(r[n-1][1], h[1])
			continue
		}
		r = append(r, h)
	}
	return r
}

// noGaps: what was not measured is not «away»; those parts of an away band are dropped.
func noGaps(l []Band, gaps [][2]int64) []Band {
	r := []Band{}
	for _, f := range l {
		if f.InHome {
			r = append(r, f)
			continue
		}
		for _, h := range gaps {
			if h[1] <= f.Since || h[0] >= f.Until {
				continue
			}
			if h[0] > f.Since {
				r = append(r, Band{f.Since, h[0], false, nil})
			}
			f.Since = h[1]
		}
		if f.Since < f.Until {
			r = append(r, f)
		}
	}
	return r
}

// subtract removes from cable what Wi-Fi covers, with a minute of margin.
func subtract(cable, wifi []interval) []interval {
	for _, w := range wifi {
		a, z := w.ini-series.EveryReading-30, w.end+series.EveryReading+30
		var r []interval
		for _, c := range cable {
			if z < c.ini || a > c.end {
				r = append(r, c)
				continue
			}
			if c.ini < a {
				r = append(r, interval{c.ini, a, c.floor, c.rate})
			}
			if c.end > z {
				r = append(r, interval{z, c.end, c.floor, c.rate})
			}
		}
		cable = r
	}
	return cable
}

func bands(l []interval) []Band {
	slices.SortStableFunc(l, func(a, b interval) int { return int(a.ini - b.ini) })
	r := []Band{}
	var rate int64 // the last interval's
	for _, x := range l {
		n := len(r)
		if n == 0 {
			r, rate = append(r, Band{x.ini, x.end, true, x.floor}), x.rate
			continue
		}
		u := &r[n-1]
		sameFloor := text(u.Floor) == text(x.floor)
		g := max(grace, rate, x.rate)
		rate = x.rate
		switch {
		case x.ini-u.Until > g:
			r = append(r, Band{u.Until, x.ini, false, nil}, Band{x.ini, x.end, true, x.floor})
		case sameFloor:
			u.Until = max(u.Until, x.end)
		default:
			u.Until = max(u.Until, x.ini)
			r = append(r, Band{u.Until, max(u.Until, x.end), true, x.floor})
		}
	}
	return r
}

// Unidentified returns Wi-Fi clients without a name in the inventory.
func (b Base) Unidentified(clients []reading.Client) []reading.Client {
	r := []reading.Client{}
	for _, c := range clients {
		if b.Inv.Name(c.MAC) == "" {
			r = append(r, c)
		}
	}
	return r
}
