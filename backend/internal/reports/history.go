package reports

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

// Record is the record of a device or a MAC.
type Record struct {
	First, Last       int64
	Minutes           int
	ByAP, ByBand      map[string]int
	SSIDs, IPs, Ports []string
	Signal            *struct{ Min, Avg, Max float64 }
	ByHour            [24]int
	Jumps, Exits      int
}

// Record builds the record of some MACs (a device's, or one not in the inventory): where it lives, at what hours it is around, its signal, its roams and the IPs it has used. Nil if it has never been seen.
func (b Base) Record(ctx context.Context, macs []string, days int) (*Record, error) {
	ini, end := b.now()-int64(days)*series.Day, b.now()+1
	r := &Record{ByAP: map[string]int{}, ByBand: map[string]int{}, SSIDs: []string{}, IPs: []string{}, Ports: []string{}}
	seen := b.S.SeenAll()
	seg, band, ssid, ips, hour := map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}, [24]int64{}
	var total, sum float64
	for _, m := range macs {
		v, there := seen[m]
		if !there {
			continue
		}
		if r.First == 0 || v.First < r.First {
			r.First = v.First
		}
		r.Last = max(r.Last, v.Last)
		if p, there := b.S.PortOf(m); there && !slices.Contains(r.Ports, p) {
			r.Ports = append(r.Ports, p)
		}
		tr, err := b.S.FromClient(ctx, m, ini, end)
		if err != nil {
			return nil, err
		}
		for _, t := range tr {
			s := t.Seconds(ini, end+series.EveryReading)
			seg[t.AP] += s
			if b := t.KnownBand(); b != "" {
				band[b] += s
			}
			if t.SSID != "" {
				ssid[t.SSID] += s
			}
			if t.IP != "" {
				ips[t.IP] = max(ips[t.IP], t.Until)
			}
			if x := float64(t.RSSI); t.WithSignal() {
				if r.Signal == nil {
					r.Signal = &struct{ Min, Avg, Max float64 }{Min: x, Avg: 0, Max: x}
				}
				r.Signal.Min, r.Signal.Max = min(r.Signal.Min, x), max(r.Signal.Max, x)
				total, sum = total+float64(s), sum+float64(s)*x
			}
			b.byHours(max(t.Since, ini), min(t.Until+series.EveryReading, end+series.EveryReading), &hour)
		}
		ev, err := b.S.Events(ctx, series.EventsFilter{Since: ini, Objects: []string{m}, Types: []string{"roaming", "disconnected"}})
		if err != nil {
			return nil, err
		}
		for _, x := range ev {
			if x.Type == "roaming" {
				r.Jumps++
			} else {
				r.Exits++
			}
		}
	}
	if r.Last == 0 {
		return nil, nil
	}
	if r.Signal != nil {
		r.Signal.Avg = math.Round(sum / total)
	}
	for k, s := range seg {
		r.ByAP[k] = int(s / 60)
		r.Minutes += int(s / 60)
	}
	for k, s := range band {
		r.ByBand[k] = int(s / 60)
	}
	for i, s := range hour {
		r.ByHour[i] = int(s / 60)
	}
	r.SSIDs = byValue(ssid)
	if r.IPs = byValue(ips); len(r.IPs) > 10 {
		r.IPs = r.IPs[:10]
	}
	return r, nil
}

func (b Base) byHours(ini, end int64, hour *[24]int64) {
	for ini < end {
		t := time.Unix(ini, 0).In(b.Timezone)
		sig := min(end, ini-ini%900+900) // by quarter hours: works in any time zone
		hour[t.Hour()] += sig - ini
		ini = sig
	}
}

func byValue(m map[string]int64) []string {
	r := []string{}
	for k := range m {
		r = append(r, k)
	}
	slices.SortFunc(r, func(x, y string) int { return cmp.Or(cmp.Compare(m[y], m[x]), cmp.Compare(x, y)) })
	return r
}

// Day summarizes a local day.
type Day struct {
	Date                     string
	MaxClients               int
	MaxHour                  *string
	New, Jumps, PortsOutages int
	Top                      []series.PortSum
	MinPresence              map[string]int
}

// Statistics of the last days, from today backward. Raw data lasts 30 days: older days come out as zero.
func (b Base) Statistics(ctx context.Context, days int) ([]Day, error) {
	r := []Day{}
	for i := range days {
		d, err := b.aDay(ctx, b.Today.In(b.Timezone).AddDate(0, 0, -i))
		if err != nil {
			return nil, err
		}
		r = append(r, d)
	}
	return r, nil
}

func (b Base) aDay(ctx context.Context, t time.Time) (Day, error) {
	ini, end := b.day(t)
	d := Day{Date: t.Format("2006-01-02"), Top: []series.PortSum{}, MinPresence: map[string]int{}}
	n, when, err := b.peak(ctx, ini, end)
	if err != nil {
		return d, err
	}
	if n > 0 {
		h := time.Unix(when, 0).In(b.Timezone).Format("15:04")
		d.MaxClients, d.MaxHour = n, &h
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: ini, Until: end - 1, Types: []string{"new", "roaming", "port"}})
	if err != nil {
		return d, err
	}
	for _, e := range ev {
		switch {
		case e.Type == "new":
			d.New++
		case e.Type == "roaming":
			d.Jumps++
		case text(e.A) == "down":
			d.PortsOutages++
		}
	}
	top, err := b.S.PortsSum(ctx, ini, end)
	if err != nil {
		return d, err
	}
	for _, x := range top {
		if x.Bytes > 0 && len(d.Top) < 5 {
			d.Top = append(d.Top, x)
		}
	}
	for _, e := range b.Inv.Presence() {
		m, err := b.presentMinutes(ctx, e, ini, end)
		if err != nil {
			return d, err
		}
		if m > 0 {
			d.MinPresence[e.Name] += m
		}
	}
	return d, nil
}

// peak of Wi-Fi clients, adding up all the APs.
func (b Base) peak(ctx context.Context, ini, end int64) (int, int64, error) {
	keys, err := b.S.KeysOf(ctx, "ap.*.clients", ini)
	if err != nil {
		return 0, 0, err
	}
	for _, k := range b.S.Keys() {
		if len(k) > 12 && k[:3] == "ap." && k[len(k)-9:] == ".clients" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	type step struct {
		ts int64
		v  float64
	}
	var steps []step
	for _, k := range keys {
		tr, err := b.S.Metric(ctx, k, ini, end)
		if err != nil {
			return 0, 0, err
		}
		for _, t := range tr {
			steps = append(steps, step{max(t.Since, ini), t.V}, step{min(t.Until+series.EveryReading, end), -t.V})
		}
	}
	slices.SortStableFunc(steps, func(a, b step) int { return cmp.Or(cmp.Compare(a.ts, b.ts), cmp.Compare(a.v, b.v)) }) // what ends goes first
	var v, best float64
	var when int64
	for i, p := range steps {
		v += p.v
		if (i+1 == len(steps) || steps[i+1].ts > p.ts) && v > best {
			best, when = v, p.ts
		}
	}
	return int(best + .5), when, nil
}

func (b Base) presentMinutes(ctx context.Context, e *inventory.Device, ini, end int64) (int, error) {
	var l []interval
	for _, m := range e.MACs() {
		w, err := b.S.FromClient(ctx, m, ini, end)
		if err != nil {
			return 0, err
		}
		for _, t := range w {
			l = append(l, interval{ini: max(t.Since, ini), end: min(t.Until+series.EveryReading, end)})
		}
		c, err := b.S.Cable(ctx, m, ini, end)
		if err != nil {
			return 0, err
		}
		for _, t := range c {
			l = append(l, interval{ini: max(t.Since, ini), end: min(t.Until+series.EveryReading, end)})
		}
	}
	slices.SortFunc(l, func(a, b interval) int { return cmp.Compare(a.ini, b.ini) })
	var seg, until int64
	for _, x := range l { // union: a minute seen over Wi-Fi and over cable counts once
		a := max(x.ini, until)
		if x.end > a {
			seg += x.end - a
			until = x.end
		}
	}
	return int(seg / 60), nil
}

// Period is the internet quality over a day or a month. ByProvider = no internet with the modem answering; InHome = not even the modem answered.
type Period struct {
	Name                                    string
	Minutes, NoInternet, ByProvider, InHome int
	Availability                            float64
	Latency, Download, Upload               *float64
}

type accumulated struct{ sum, seg map[string]float64 }

func (a accumulated) more(keyName string, v, seg float64) {
	a.sum[keyName] += v * seg
	a.seg[keyName] += seg
}

func (a accumulated) avg(keyName string) *float64 {
	if a.seg[keyName] == 0 {
		return nil
	}
	v := round(a.sum[keyName]/a.seg[keyName], 10)
	return &v
}

func (a accumulated) period(name string) (Period, bool) {
	s := a.seg["net.internet"]
	if s == 0 {
		return Period{}, false
	}
	p := Period{Name: name, Minutes: int(math.Round(s / 60)), NoInternet: int(math.Round((s - a.sum["net.internet"]) / 60)), ByProvider: int(math.Round(a.sum["net.provider_outage"] / 60)),
		Availability: round(100*a.sum["net.internet"]/s, 100), Latency: a.avg("net.latency"), Download: a.avg("net.download"), Upload: a.avg("net.upload")}
	p.InHome = max(0, p.NoInternet-p.ByProvider)
	return p, true
}

var providerKeys = []string{"net.internet", "net.provider_outage", "net.latency", "net.download", "net.upload"}

// Provider returns quality by day (30 days, raw) and by month (6 months, hourly), newest to oldest.
func (b Base) Provider(ctx context.Context) (days, months []Period, err error) {
	ini := b.now() - series.RawDays*series.Day
	byDay, byMonth := map[string]accumulated{}, map[string]accumulated{}
	segments, hours := map[string][]series.Segment{}, map[string][]series.Hour{}
	for _, k := range providerKeys {
		tr, err := b.S.Metric(ctx, k, ini, b.now()+1)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tr {
			a, z := max(t.Since, ini), t.Until+series.EveryReading
			for a < z { // a segment may cross midnight
				d := time.Unix(a, 0)
				_, end := b.day(d)
				cut := min(z, end)
				de(byDay, d.In(b.Timezone).Format("2006-01-02")).more(k, t.V, float64(cut-a))
				a = cut
			}
		}
		h, err := b.S.HoursMetric(ctx, k, b.now()-series.LengthDays*series.Day, b.now())
		if err != nil {
			return nil, nil, err
		}
		for _, x := range h {
			de(byMonth, time.Unix(x.TS, 0).In(b.Timezone).Format("2006-01")).more(k, x.Avg, float64(x.Seconds))
		}
		segments[k], hours[k] = tr, h
	}
	outages, err := b.S.Outages(ctx, b.now()-series.LengthDays*series.Day)
	if err != nil {
		return nil, nil, err
	}
	// Saved outages (also those imported from HA) count even if the local measurement did not see them, and only once: the same as internet says.
	b.outagesInDays(outages, ini, segments, byDay)
	b.outagesByHour(outages, hours, byMonth, "2006-01")
	return periods(byDay), periods(byMonth), nil
}

func de(m map[string]accumulated, k string) accumulated {
	if _, there := m[k]; !there {
		m[k] = accumulated{map[string]float64{}, map[string]float64{}}
	}
	return m[k]
}

// noMeasure: a day with an outage and no measurement at all counts whole: whoever saved the outage was watching.
func (b Base) noMeasure(a accumulated, ini, end int64) {
	a.more("net.internet", 1, float64(min(end, b.now())-ini))
}

func (b Base) outagesInDays(l []series.Outage, since int64, segments map[string][]series.Segment, byDay map[string]accumulated) {
	measured, full := map[string]bool{}, map[string]bool{}
	for k, a := range byDay {
		measured[k] = a.seg["net.internet"] > 0
	}
	cruce := func(keyName string, a, z int64) (seg, sum float64) {
		for _, t := range segments[keyName] {
			if x := float64(min(z, t.Until+series.EveryReading) - max(a, t.Since)); x > 0 {
				seg, sum = seg+x, sum+x*t.V
			}
		}
		return
	}
	for _, c := range l {
		for a := max(c.Start, since); a < c.End; {
			ini, end := b.day(time.Unix(a, 0))
			z := min(c.End, end)
			k := time.Unix(a, 0).In(b.Timezone).Format("2006-01-02")
			d := de(byDay, k)
			lasts := float64(z - a)
			seg, good := cruce("net.internet", a, z)
			if !measured[k] {
				if !full[k] {
					b.noMeasure(d, ini, end)
					full[k] = true
				}
				seg, good = lasts, lasts
			}
			_, provider := cruce("net.provider_outage", a, z)
			d.seg["net.internet"] += max(0, lasts-seg)
			d.sum["net.internet"] -= good
			d.sum["net.provider_outage"] += max(0, lasts-provider)
			a = z
		}
	}
}

// outagesByHour adds the outages to the hourly measurements, grouped by day or by month depending on the format.
func (b Base) outagesByHour(l []series.Outage, hours map[string][]series.Hour, por map[string]accumulated, format string) {
	day := func(ts int64) string { return time.Unix(ts, 0).In(b.Timezone).Format("2006-01-02") }
	measured, full, network, provider := map[string]bool{}, map[string]bool{}, map[int64]series.Hour{}, map[int64]float64{}
	for _, h := range hours["net.internet"] {
		measured[day(h.TS)], network[h.TS] = true, h
	}
	for _, h := range hours["net.provider_outage"] {
		provider[h.TS] = h.Avg * float64(h.Seconds)
	}
	// what was down, per hour and per local day: in a zone with a half-hour offset an hour straddles midnight, and each part goes
	// to its own day (verification 0.4: Asia/Kolkata caught it)
	type slice struct {
		h   int64  // the hour's start (UTC)
		day string // local day
	}
	down, length, at := map[slice]float64{}, map[slice]float64{}, map[slice]time.Time{}
	for _, c := range l {
		for a := c.Start; a < c.End; {
			h := a - a%3600
			_, midnight := b.day(time.Unix(a, 0))
			z := min(c.End, h+3600, midnight)
			k := slice{h, day(a)}
			down[k] += float64(z - a)
			if length[k] == 0 { // how much of the hour this day has, and a moment of it
				ini, end := b.day(time.Unix(a, 0))
				length[k], at[k] = float64(min(h+3600, end)-max(h, ini)), time.Unix(a, 0)
			}
			a = z
		}
	}
	for k, s := range down {
		share, t := length[k]/3600, at[k]
		m, x := de(por, t.In(b.Timezone).Format(format)), network[k.h]
		missing := max(0, s-(1-x.Avg)*float64(x.Seconds)*share) // what that hour's measurement did not already count
		free := max(0, (3600-float64(x.Seconds))*share)
		if !measured[k.day] {
			if !full[k.day] {
				ini, end := b.day(t)
				b.noMeasure(m, ini, end)
				full[k.day] = true
			}
			free = 0
		}
		m.seg["net.internet"] += min(missing, free)
		m.sum["net.internet"] -= max(0, missing-free)
		m.sum["net.provider_outage"] += max(0, s-provider[k.h]*share)
	}
}

func periods(m map[string]accumulated) []Period {
	r := []Period{}
	for k, a := range m {
		if p, there := a.period(k); there {
			r = append(r, p)
		}
	}
	slices.SortFunc(r, func(a, b Period) int { return cmp.Compare(b.Name, a.Name) })
	return r
}

// PoEPort is the power of a port.
type PoEPort struct {
	Port, Description string
	Watts, KWhMonth   float64
}

// Power is what the switch delivers over PoE: hourly average over the last 30 days.
// gaps: stretches without a switch reading, which do not count as zero.
func (b Base) Power(ctx context.Context, ports []reading.Port) (total PoEPort, hours int, list []PoEPort, gaps [][2]int64, err error) {
	ini := b.now() - series.RawDays*series.Day
	if gaps, err = b.S.Gaps(ctx, ini, b.now()+1, grace, "sw.poe_w"); err != nil {
		return
	}
	h, err := b.S.HoursOf(ctx, "sw.Gi*.poe_used_w", ini)
	if err != nil {
		return
	}
	list = []PoEPort{}
	var w float64
	month := func(w float64) float64 { return round(w*24*30/1000, 10) }
	for k, x := range h {
		hours = max(hours, int(x.Seconds))
		w += x.Avg
		if x.Avg == 0 {
			continue
		}
		n := k[len("sw.") : len(k)-len(".poe_used_w")]
		e := PoEPort{Port: n, Watts: round(x.Avg, 10), KWhMonth: month(x.Avg)}
		if p := portOf(ports, n); p != nil {
			e.Description = p.Description
		}
		list = append(list, e)
	}
	slices.SortFunc(list, func(a, b PoEPort) int {
		return cmp.Or(cmp.Compare(b.Watts, a.Watts), cmp.Compare(a.Port, b.Port))
	})
	return PoEPort{Watts: round(w, 10), KWhMonth: month(w)}, hours, list, gaps, nil
}

// SnapshotPort is a port at a moment.
type SnapshotPort struct {
	Port, Description, State string
	Mbps                     int
	Entrance, Out            *int64
}

const near = 150 // s: without a reading this close, nothing is made up

// Snapshot of the network at a moment: clients (30 days) and ports (the current state, undoing their events).
func (b Base) Snapshot(ctx context.Context, ts int64, ports []reading.Port) (clients []series.WiFiSegment, when int64, exits []SnapshotPort, err error) {
	if clients, when, err = b.S.ClientsIn(ctx, ts, near); err != nil {
		return
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: ts + 1, Types: []string{"port", "speed"}, Ascending: true})
	if err != nil {
		return
	}
	before := map[string]string{} // value just before its first later event
	for _, e := range ev {
		if k := e.Type + e.Object; before[k] == "" {
			before[k] = text(e.From)
		}
	}
	tr, err := b.S.PortsIn(ctx, ts, near)
	if err != nil {
		return
	}
	exits = []SnapshotPort{}
	if len(tr) == 0 { // no switch reading nearby: do not make up how they were
		return
	}
	for _, p := range ports {
		x := SnapshotPort{Port: p.Port, Description: p.Description, State: p.State}
		if v := before["port"+p.Port]; v != "" {
			x.State = v
		}
		if x.State == "up" {
			x.Mbps = p.Mbps
			if v, e := strconv.Atoi(before["speed"+p.Port]); e == nil && v > 0 {
				x.Mbps = v
			}
			if t, there := tr[p.Port]; there {
				x.Entrance, x.Out = &t.InBps, &t.OutBps
			}
		}
		exits = append(exits, x)
	}
	return
}
