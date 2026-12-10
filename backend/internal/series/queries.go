package series

import (
	"cmp"
	"context"
	"database/sql"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"tonatiuh/backend/internal/reading"
)

// Segment of a metric: it was V between Since and Until (the last reading).
type Segment struct {
	Since, Until int64
	V            float64
	limit        int64 // where the next one starts; 0 = there is none
}

// Weight is the segment's seconds within [ini, end).
func (t Segment) Weight(ini, end int64) int64 { return weight(t.Since, t.Until, t.limit, ini, end) }

// weight: a reading is worth EveryReading, but never goes past where the next segment starts (B3: readings every 10 s counted six times).
func weight(since, until, limit, ini, end int64) int64 {
	f := min(until+EveryReading, end)
	if limit > 0 {
		f = min(f, limit)
	}
	return max(0, f-max(since, ini))
}

// Value: the Wi-Fi segment as a metric segment with value v, without losing where the next one starts.
func (t WiFiSegment) Value(v float64) Segment {
	return Segment{Since: t.Since, Until: t.Until, V: v, limit: t.limit}
}

// Seconds of the segment within [ini, end).
func (t WiFiSegment) Seconds(ini, end int64) int64 {
	return weight(t.Since, t.Until, t.limit, ini, end)
}

// Metric returns the segments of a key that touch [ini, end).
func (s *Series) Metric(ctx context.Context, keyName string, ini, end int64) ([]Segment, error) {
	r := []Segment{}
	err := every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t Segment
		err := f.Scan(&t.Since, &t.Until, &t.V)
		r = append(r, t)
		return err
	}, "SELECT since, until, value FROM metrics WHERE key = ? AND until >= ? AND since < ? ORDER BY since", keyName, ini, end)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.metrics[keyName]; a != nil && a.since < end && a.until >= ini {
		if n := len(r); n > 0 && r[n-1].Since == a.since {
			r[n-1].Until = a.until
		} else {
			r = append(r, Segment{Since: a.since, Until: a.until, V: a.value})
		}
	}
	for i := 1; i < len(r); i++ {
		r[i-1].limit = r[i].Since
	}
	return r, err
}

// Hour is the summary of one hour.
type Hour struct {
	TS            int64
	Min, Avg, Max float64
	Seconds       int64
}

// HoursMetric returns the hourly summary of a key.
func (s *Series) HoursMetric(ctx context.Context, keyName string, ini, end int64) ([]Hour, error) {
	r := []Hour{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var h Hour
		err := f.Scan(&h.TS, &h.Min, &h.Avg, &h.Max, &h.Seconds)
		r = append(r, h)
		return err
	}, "SELECT ts, min, avg, max, seconds FROM hourly_metrics WHERE key = ? AND ts >= ? AND ts < ? ORDER BY ts", keyName, ini, end)
}

// HoursOf returns, per key, the average and the number of hours with data since ini. pattern uses GLOB.
func (s *Series) HoursOf(ctx context.Context, pattern string, ini int64) (map[string]Hour, error) {
	r := map[string]Hour{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		var h Hour
		err := f.Scan(&k, &h.Avg, &h.Seconds)
		r[k] = h
		return err
	}, "SELECT key, AVG(avg), COUNT(*) FROM hourly_metrics WHERE key GLOB ? AND ts >= ? GROUP BY key", pattern, ini)
}

// Averages weighted by duration, per key, since ini.
func (s *Series) Averages(ctx context.Context, pattern string, ini int64) (map[string]float64, error) {
	r := map[string]float64{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		var v float64
		err := f.Scan(&k, &v)
		r[k] = v
		return err
	}, "SELECT key, SUM(value * (until + ?1 - MAX(since, ?2))) / SUM(until + ?1 - MAX(since, ?2)) FROM metrics WHERE key GLOB ?3 AND until >= ?2 GROUP BY key",
		EveryReading, ini, pattern)
}

// Keys with recent data (in memory), plus those derived from every known port and from whoever is on the Wi-Fi.
func (s *Series) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := []string{}
	for k := range s.metrics {
		r = append(r, k)
	}
	for internal := range s.ports {
		c, p := reading.SplitPort(internal)
		pre := "sw."
		if c != reading.Main {
			pre = "sw-" + c + "."
		}
		r = append(r, pre+p+".in", pre+p+".out", pre+p+".discards")
	}
	for m := range s.wifi {
		r = append(r, "wifi."+m+".rssi")
	}
	sort.Strings(r)
	return r
}

// RatePort splits «sw.Gi0/9.in».
func RatePort(keyName string) (port, direction string, es bool) {
	if m := ratePort.FindStringSubmatch(keyName); m != nil && fromOtherSwitch(keyName) {
		c := m[1]
		if c == "" {
			c = reading.Main
		}
		return reading.InternalPort(c, m[2]), m[3], true
	}
	return "", "", false
}

// SignalClient splits «wifi.<mac>.rssi».
func SignalClient(keyName string) (mac string, es bool) {
	if m := wifiSignal.FindStringSubmatch(keyName); m != nil {
		return m[1], true
	}
	return "", false
}

// PortSample is one minute of a port's traffic, ending at TS.
type PortSample struct {
	Port             string
	TS, Seconds      int64
	InBps, OutBps    int64
	Errors, Discards int64
}

const portColumns = "port, ts, seconds, in_bps, out_bps, errors, discards"

func (s *Series) portSamples(ctx context.Context, q string, a ...any) ([]PortSample, error) {
	r := []PortSample{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var m PortSample
		err := f.Scan(&m.Port, &m.TS, &m.Seconds, &m.InBps, &m.OutBps, &m.Errors, &m.Discards)
		r = append(r, m)
		return err
	}, q, a...)
}

// Port returns a port's traffic in [ini, end).
func (s *Series) Port(ctx context.Context, port string, ini, end int64) ([]PortSample, error) {
	return s.portSamples(ctx, "SELECT "+portColumns+" FROM port_samples WHERE port = ? AND ts >= ? AND ts < ? ORDER BY ts", port, ini, end)
}

// PortsIn returns the latest of each port in (ts-near, ts].
func (s *Series) PortsIn(ctx context.Context, ts, near int64) (map[string]PortSample, error) {
	l, err := s.portSamples(ctx, "SELECT port, MAX(ts), seconds, in_bps, out_bps, errors, discards FROM port_samples WHERE ts <= ? AND ts > ? GROUP BY port", ts, ts-near)
	r := map[string]PortSample{}
	for _, m := range l {
		r[m.Port] = m
	}
	return r, err
}

// PortSum holds a port's totals over a period.
type PortSum struct {
	Port             string
	Errors, Discards int64
	Bytes            int64
}

// PortsSum sums per port in [ini, end), from most to least traffic.
func (s *Series) PortsSum(ctx context.Context, ini, end int64) ([]PortSum, error) {
	r := []PortSum{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x PortSum
		err := f.Scan(&x.Port, &x.Errors, &x.Discards, &x.Bytes)
		r = append(r, x)
		return err
	}, "SELECT port, SUM(errors), SUM(discards), SUM((in_bps + out_bps) * seconds) / 8 AS b FROM port_samples WHERE ts >= ? AND ts < ? GROUP BY port ORDER BY b DESC, port", ini, end)
}

// PortsSpan: from when to when there are samples in [ini, end), and how many seconds the most measured port has; zeros if none.
func (s *Series) PortsSpan(ctx context.Context, ini, end int64) (since, until, seconds int64, err error) {
	err = s.b.Reads().QueryRowContext(ctx, "SELECT COALESCE(MIN(a), 0), COALESCE(MAX(z), 0), COALESCE(MAX(s), 0) FROM (SELECT MIN(ts) a, MAX(ts) z, SUM(seconds) s FROM port_samples WHERE ts >= ? AND ts < ? GROUP BY port)", ini, end).Scan(&since, &until, &seconds)
	return
}

// PortDay is a port's data over one 24 h day; Ago: how many days back, from end.
type PortDay struct {
	Port                             string
	Ago                              int
	Seconds, Errors, Discards, Bytes int64
	Samples                          int
}

// PortsDays of the last days up to end.
func (s *Series) PortsDays(ctx context.Context, days int, end int64) ([]PortDay, error) {
	r := []PortDay{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x PortDay
		err := f.Scan(&x.Port, &x.Ago, &x.Seconds, &x.Errors, &x.Discards, &x.Bytes, &x.Samples)
		r = append(r, x)
		return err
	}, "SELECT port, (?1 - 1 - ts) / 86400 AS hace, SUM(seconds), SUM(errors), SUM(discards), SUM((in_bps + out_bps) * seconds) / 8, COUNT(*) FROM port_samples WHERE ts >= ?2 AND ts < ?1 GROUP BY port, hace ORDER BY port, hace", end, end-int64(days)*Day)
}

const wifiColumns = "mac, since, until, ap, ssid, band, channel, rssi, snr, mbps, ip"

func (s *Series) wifiSegments(ctx context.Context, where string, a ...any) ([]WiFiSegment, error) {
	r := []WiFiSegment{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t WiFiSegment
		err := f.Scan(&t.MAC, &t.Since, &t.Until, &t.AP, &t.SSID, &t.Band, &t.Channel, &t.RSSI, &t.SNR, &t.Mbps, &t.IP)
		r = append(r, t)
		return err
	}, "SELECT "+wifiColumns+" FROM samples WHERE "+where, a...)
}

// withOpen adds what is still only in memory.
func (s *Series) withOpen(r []WiFiSegment, serves func(*WiFiSegment) bool) []WiFiSegment {
	s.mu.Lock()
	defer s.mu.Unlock()
	where := map[string]int{}
	for i, t := range r {
		where[t.MAC] = i // ordered by since: the last one of each MAC remains
	}
	for mac, a := range s.wifi {
		if !serves(a) {
			continue
		}
		if i, there := where[mac]; there && r[i].Since == a.Since {
			r[i].Until = a.Until
		} else {
			r = append(r, *a)
		}
	}
	sig := map[string]int64{} // the next one of each MAC
	for i := len(r) - 1; i >= 0; i-- {
		r[i].limit = sig[r[i].MAC]
		sig[r[i].MAC] = r[i].Since
	}
	return r
}

// FromClient returns the Wi-Fi segments of a MAC that touch [ini, end), in order.
func (s *Series) FromClient(ctx context.Context, mac string, ini, end int64) ([]WiFiSegment, error) {
	r, err := s.wifiSegments(ctx, "mac = ? AND until >= ? AND since < ? ORDER BY since", mac, ini, end)
	return s.withOpen(r, func(t *WiFiSegment) bool { return t.MAC == mac && t.Until >= ini && t.Since < end }), err
}

// ClientsIn returns who was on the Wi-Fi at ts. when is the closest reading; 0 if there is none within near.
func (s *Series) ClientsIn(ctx context.Context, ts, near int64) (clients []WiFiSegment, when int64, err error) {
	r, err := s.wifiSegments(ctx, "since <= ? AND until > ? ORDER BY since", ts, ts-near)
	if err != nil {
		return nil, 0, err
	}
	r = s.withOpen(r, func(t *WiFiSegment) bool { return t.Since <= ts && t.Until > ts-near })
	for _, t := range r {
		when = max(when, min(t.Until, ts))
	}
	last := map[string]WiFiSegment{}
	for _, t := range r {
		if min(t.Until, ts) > when-EveryReading { // those already gone at that reading don't count
			if a, there := last[t.MAC]; !there || t.Since > a.Since {
				last[t.MAC] = t
			}
		}
	}
	clients = []WiFiSegment{}
	for _, t := range last {
		clients = append(clients, t)
	}
	sort.Slice(clients, func(i, j int) bool {
		a, b := clients[i], clients[j]
		return a.AP < b.AP || a.AP == b.AP && (a.RSSI > b.RSSI || a.RSSI == b.RSSI && a.MAC < b.MAC)
	})
	return clients, when, nil
}

// Signal is a MAC's signal over a period.
type Signal struct {
	MAC     string
	Avg     float64
	Seconds int64
}

// Signals summarizes per MAC since ini.
func (s *Series) Signals(ctx context.Context, ini int64) ([]Signal, error) {
	r := []Signal{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x Signal
		err := f.Scan(&x.MAC, &x.Avg, &x.Seconds)
		r = append(r, x)
		return err
	}, `SELECT mac, SUM(rssi * (until + ?1 - MAX(since, ?2))) * 1.0 / SUM(until + ?1 - MAX(since, ?2)), SUM(until + ?1 - MAX(since, ?2))
		FROM samples WHERE until >= ?2 AND rssi > ?3 GROUP BY mac ORDER BY mac`, EveryReading, ini, reading.NoSignal)
}

// InFastBand says which MACs used a band faster than 2.4 GHz since ini. Only a known band counts (reading.Client.KnownBand).
func (s *Series) InFastBand(ctx context.Context, ini int64) (map[string]bool, error) {
	r := map[string]bool{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var mac string
		err := f.Scan(&mac)
		r[mac] = true
		return err
	}, "SELECT DISTINCT mac FROM samples WHERE until >= ? AND (band = '6 GHz' OR band = '5 GHz' AND channel > 0)", ini)
}

// CableSegment is a period in which a MAC was seen on an edge port.
type CableSegment struct {
	Since, Until int64
	Port         string
}

// Cable returns the wired segments of a followed MAC that touch [ini, end).
func (s *Series) Cable(ctx context.Context, mac string, ini, end int64) ([]CableSegment, error) {
	r := []CableSegment{}
	err := every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t CableSegment
		err := f.Scan(&t.Since, &t.Until, &t.Port)
		r = append(r, t)
		return err
	}, "SELECT since, until, port FROM cable_samples WHERE mac = ? AND until >= ? AND since < ? ORDER BY since", mac, ini, end)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.cable[mac]; a != nil && a.until >= ini && a.since < end {
		if n := len(r); n > 0 && r[n-1].Since == a.since {
			r[n-1].Until = a.until
		} else {
			r = append(r, CableSegment{a.since, a.until, a.port})
		}
	}
	return r, err
}

// EventsFilter narrows Events; zero values don't filter.
type EventsFilter struct {
	Since, Until int64
	Types        []string
	Objects      []string
	Before       int64 // cursor: rows before this one
	Limit        int
	Ascending    bool
}

// SavedEvent carries its cursor.
type SavedEvent struct {
	N int64
	Event
}

// Events returns those that match the filter (by default, newest to oldest).
func (s *Series) Events(ctx context.Context, f EventsFilter) ([]SavedEvent, error) {
	where, a := []string{"1"}, []any{}
	si := func(passes bool, q string, v ...any) {
		if passes {
			where, a = append(where, q), append(a, v...)
		}
	}
	si(f.Since > 0, "ts >= ?", f.Since)
	si(f.Until > 0, "ts <= ?", f.Until)
	si(f.Before > 0, "rowid < ?", f.Before)
	for col, l := range map[string][]string{"type": f.Types, "object": f.Objects} {
		if len(l) > 0 {
			v := make([]any, len(l))
			for i, t := range l {
				v[i] = t
			}
			si(true, col+" IN (?"+strings.Repeat(",?", len(v)-1)+")", v...)
		}
	}
	q := "SELECT rowid, ts, type, object, from_value, to_value FROM events WHERE " + strings.Join(where, " AND ") + " ORDER BY rowid"
	if !f.Ascending {
		q += " DESC"
	}
	if f.Limit > 0 {
		q += " LIMIT ?"
		a = append(a, f.Limit)
	}
	r := []SavedEvent{}
	return r, every(ctx, s.b.Reads(), func(x *sql.Rows) error {
		var e SavedEvent
		err := x.Scan(&e.N, &e.TS, &e.Type, &e.Object, &e.From, &e.A)
		r = append(r, e)
		return err
	}, q, a...)
}

// SeenAll returns every MAC known to the network, joining Wi-Fi and cable: the most recent wins. A port of another switch is given with
// that switch's name, outside the lock: naming it queries the inventory.
func (s *Series) SeenAll() map[string]Seen {
	r := s.rawSeenAll()
	s.mu.Lock()
	name := s.name
	s.mu.Unlock()
	for mac, v := range r {
		r[mac] = nameWhere(v, name)
	}
	return r
}

// Seen of one MAC, as in SeenAll, without copying the whole map.
func (s *Series) Seen(mac string) (Seen, bool) {
	s.mu.Lock()
	v, there := s.rawSeen(mac)
	name := s.name
	s.mu.Unlock()
	return nameWhere(v, name), there
}

func nameWhere(v Seen, name func(string) string) Seen {
	if p, ok := strings.CutPrefix(v.Where, "switch "); ok {
		if c, port, ok := reading.FromOtherSwitch(p); ok {
			n := c
			if name != nil {
				n = name(c)
			}
			v.Where = n + " " + port
		}
	}
	return v
}

// Name: what a switch other than the main one is called, to say where a MAC is; without it, its key.
func (s *Series) Name(f func(keyName string) string) {
	s.mu.Lock()
	s.name = f
	s.mu.Unlock()
}

func (s *Series) rawSeenAll() map[string]Seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := make(map[string]Seen, len(s.seen))
	for mac := range s.seen {
		r[mac], _ = s.rawSeen(mac)
	}
	for mac := range s.portMac {
		r[mac], _ = s.rawSeen(mac)
	}
	return r
}

// rawSeen of one MAC, over Wi-Fi and by cable: the most recent wins. With s.mu held.
func (s *Series) rawSeen(mac string) (Seen, bool) {
	var x Seen
	w, hasW := s.seen[mac]
	if hasW {
		x = Seen{mac, w.first, w.last, w.ip, w.location}
	}
	v, hasC := s.portMac[mac]
	if hasC {
		if !hasW {
			x = Seen{MAC: mac, First: v.first}
		}
		x.First = min(x.First, v.first)
		if v.last > x.Last {
			x.Last, x.Where = v.last, "switch "+v.location
			if v.ip != "" {
				x.IP = v.ip
			}
		}
	}
	return x, hasW || hasC
}

// PortOf says on which edge port a MAC was last seen.
func (s *Series) PortOf(mac string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.portMac[mac]
	if v == nil {
		return "", false
	}
	return v.location, true
}

// Now is the store's clock.
func (s *Series) Now() time.Time { return s.now() }

// KeysOf returns the saved keys that match the pattern (GLOB) since ini.
func (s *Series) KeysOf(ctx context.Context, pattern string, ini int64) ([]string, error) {
	r := []string{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		err := f.Scan(&k)
		r = append(r, k)
		return err
	}, "SELECT DISTINCT key FROM metrics WHERE key GLOB ? AND until >= ? ORDER BY key", pattern, ini)
}

// HasRawData says whether an instant is still within what is kept raw.
func HasRawData(ts int64, now time.Time) bool { return ts >= now.Unix()-RawDays*Day }

// State saved for a device.
type State struct {
	State string
	Since int64
}

// States saved for every device.
func (s *Series) States(ctx context.Context) (map[string]State, error) {
	r := map[string]State{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var id string
		var e State
		err := f.Scan(&id, &e.State, &e.Since)
		r[id] = e
		return err
	}, "SELECT device, state, since FROM states")
}

// SetState of a device (written with the next batch).
func (s *Series) SetState(device string, e State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enqueue("INSERT OR REPLACE INTO states VALUES (?,?,?)", device, e.State, e.Since)
}

// Outage of the internet.
type Outage struct{ Start, End int64 }

// SetOutage records a finished outage.
func (s *Series) SetOutage(c Outage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enqueue("INSERT OR REPLACE INTO internet_outages VALUES (?,?)", c.Start, c.End)
}

// Outages of the internet since ini, newest to oldest.
func (s *Series) Outages(ctx context.Context, ini int64) ([]Outage, error) {
	r := []Outage{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var c Outage
		err := f.Scan(&c.Start, &c.End)
		r = append(r, c)
		return err
	}, "SELECT start, end FROM internet_outages WHERE start >= ? ORDER BY start DESC", ini)
}

// Gaps: the stretches of [ini, end) at least minimum s long in which no key of the patterns (GLOB) had a reading, oldest first.
// A reading covers EveryReading after the last one of its segment.
func (s *Series) Gaps(ctx context.Context, ini, end, minimum int64, patterns ...string) ([][2]int64, error) {
	var covers [][2]int64
	for _, p := range patterns {
		ks, err := s.KeysOf(ctx, p, ini)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		for k := range s.metrics { // those not yet written
			if ok, _ := path.Match(p, k); ok && !slices.Contains(ks, k) {
				ks = append(ks, k)
			}
		}
		s.mu.Unlock()
		for _, k := range ks {
			l, err := s.Metric(ctx, k, ini, end)
			if err != nil {
				return nil, err
			}
			for _, t := range l {
				covers = append(covers, [2]int64{t.Since, t.Until + EveryReading})
			}
		}
	}
	slices.SortFunc(covers, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	r, since := [][2]int64{}, ini
	for _, c := range covers {
		if c[0]-since >= minimum {
			r = append(r, [2]int64{since, c[0]})
		}
		since = max(since, c[1])
	}
	if end-since >= minimum {
		r = append(r, [2]int64{since, end})
	}
	return r, nil
}
