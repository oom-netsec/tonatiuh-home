// Package series keeps the history: samples as segments, events and their hourly summary (series.db).
// It writes in batches to spare the SD card; open segments live in memory and are extended on disk every few minutes.
package series

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/reading"
)

const (
	Day             = 86400
	RawDays         = 30   // samples
	LengthDays      = 183  // hourly, events and seen: 6 months
	EveryReading    = 60   // s that a single reading stands for
	maxMACs         = 2048 // edge-port MACs that are followed: a flood doesn't grow without end
	maxNewByReading = 64   // new_mac events per reading: a flood doesn't fill the events table
	extendEvery     = 300  // s: how often «until» is written for a segment that stays the same
	maxPending      = 20000
)

// Event is a network event: Wi-Fi (new, connected, disconnected, roaming) or switch (port, speed, poe, new_mac, mac_moved).
type Event struct {
	TS      int64
	Type    string
	Object  string
	From, A *string
}

// Seen is the last time a MAC was seen, over Wi-Fi or by cable (the most recent wins).
type Seen struct {
	MAC         string
	First, Last int64
	IP, Where   string
}

type metricSegment struct {
	keyName                 string
	since, until, persisted int64
	value                   float64
}

// WiFiSegment is a period in which a client stayed the same.
type WiFiSegment struct {
	Since, Until int64
	reading.Client
	persisted int64
	limit     int64 // where the next one of the same MAC starts; 0 = there is none
}

type cableSegment struct {
	mac, port               string
	since, until, persisted int64
}

type portState struct {
	state string
	mbps  int
	poe   *string
}

type seenMac struct {
	location    string
	ip          string
	first, last int64
	persisted   int64
}

type operations func(context.Context, db.Querier) error

// Series is the store. Every method is safe across goroutines.
type Series struct {
	b   *db.Base
	now func() time.Time
	log *slog.Logger

	writes     sync.Mutex // one flush at a time
	mu         sync.Mutex // the memory; never held while the database is written
	pending    []operations
	Discarded  int64 // writes lost to the cap (the database didn't take them in time)
	Impossible int64 // writes dropped because the database can never take them (audit 0.3); s.writes guards it
	metrics    map[string]*metricSegment
	wifi       map[string]*WiFiSegment
	cable      map[string]*cableSegment
	present    map[string]string // MAC → AP
	ports      map[string]portState
	byPort     map[string]*portAcc
	seen       map[string]*seenMac // Wi-Fi
	portMac    map[string]*seenMac // edge ports
	name       func(string) string // name of another switch by its key
	known      func(string) bool   // the MAC belongs to an inventory device: never evicted
	macsLimit  int64               // the last time the MAC cap was reached
	newIn      int64               // reading whose new MACs are being counted
	new        int
}

type portAcc struct {
	seconds         float64
	entrance, out   float64 // bits
	errors, discard int64
	since           int64
}

// Open loads the state that must survive a restart (who was present, how the ports were).
func Open(ctx context.Context, b *db.Base, now func() time.Time, log *slog.Logger) (*Series, error) {
	s := &Series{b: b, now: now, log: log, metrics: map[string]*metricSegment{}, wifi: map[string]*WiFiSegment{}, cable: map[string]*cableSegment{},
		present: map[string]string{}, ports: map[string]portState{}, byPort: map[string]*portAcc{}, seen: map[string]*seenMac{}, portMac: map[string]*seenMac{}}
	loads := []struct {
		q string
		f func(*sql.Rows) error
	}{
		{q: "SELECT mac, ap FROM present", f: func(r *sql.Rows) error {
			var m, ap string
			err := r.Scan(&m, &ap)
			s.present[m] = ap
			return err
		}},
		{q: "SELECT port, state, mbps, poe FROM port_state", f: func(r *sql.Rows) error {
			var p string
			var e portState
			err := r.Scan(&p, &e.state, &e.mbps, &e.poe)
			s.ports[p] = e
			return err
		}},
		{q: "SELECT mac, location, ip, first, last FROM seen", f: func(r *sql.Rows) error { return loadSeen(r, s.seen) }},
		{q: "SELECT mac, port, '', first, last FROM mac_port", f: func(r *sql.Rows) error { return loadSeen(r, s.portMac) }},
	}
	for _, c := range loads {
		if err := every(ctx, b.Reads(), c.f, c.q); err != nil {
			return nil, fmt.Errorf("series: %w", err)
		}
	}
	return s, nil
}

func loadSeen(r *sql.Rows, m map[string]*seenMac) error {
	var mac string
	var v seenMac
	err := r.Scan(&mac, &v.location, &v.ip, &v.first, &v.last)
	if v.persisted = v.last; !reading.DeviceIP(v.ip) { // what was saved before it was filtered
		v.ip = ""
	}
	m[mac] = &v
	return err
}

func every(ctx context.Context, c db.Querier, f func(*sql.Rows) error, q string, a ...any) error {
	rows, err := c.QueryContext(ctx, q, a...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Series) enqueue(q string, a ...any) {
	if len(s.pending) >= maxPending {
		s.pending = s.pending[1:]
		s.Discarded++
	}
	s.pending = append(s.pending, func(ctx context.Context, tx db.Querier) error {
		_, err := tx.ExecContext(ctx, q, a...)
		return err
	})
}

// Metrics records a reading. A key nobody uses is a programming error: it is rejected.
func (s *Series) Metrics(ts int64, values map[string]float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var bad error
	for k, v := range values {
		c, there := classOf(k)
		if !there { // one extra key does not take the others down with it
			bad = errors.Join(bad, fmt.Errorf("metric with no declared use: %s", k))
			continue
		}
		a := s.metrics[k]
		if a != nil && ts <= a.until && a.until-ts <= c.gapS { // a repeated reading, or one that arrived a little late
			continue
		}
		if a != nil && ts < a.until { // the clock came back from being ahead: a new segment, or nothing would be saved until it
			s.closeMetric(a) // caught up (audit 0.3 D3)
			a = nil
		}
		if a != nil && ts-a.until <= c.gapS && c.equal(a.value, v) {
			a.until = ts
			continue
		}
		if a != nil {
			s.closeMetric(a)
		}
		s.metrics[k] = &metricSegment{keyName: k, since: ts, until: ts, persisted: -1, value: v}
	}
	return bad
}

func (s *Series) closeMetric(a *metricSegment) {
	if a.persisted != a.until {
		s.enqueue(metricKeeps, a.keyName, a.since, a.until, a.value)
	}
}

const (
	metricKeeps = "INSERT INTO metrics VALUES (?,?,?,?) ON CONFLICT (key, since) DO UPDATE SET until = excluded.until"
	wifiKeeps   = "INSERT INTO samples VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (mac, since) DO UPDATE SET until = excluded.until"
	cableKeeps  = "INSERT INTO cable_samples VALUES (?,?,?,?) ON CONFLICT (mac, since) DO UPDATE SET until = excluded.until"
	seenKeeps   = "INSERT INTO seen VALUES (?,?,?,?,?) ON CONFLICT (mac) DO UPDATE SET last = excluded.last, ip = excluded.ip, location = excluded.location"
	ptoMacKeeps = "INSERT INTO mac_port VALUES (?,?,?,?) ON CONFLICT (mac) DO UPDATE SET port = excluded.port, last = excluded.last"
)

func (s *Series) event(ev *[]Event, ts int64, typ, object string, de, a *string) {
	e := Event{ts, typ, object, de, a}
	*ev = append(*ev, e)
	s.enqueue("INSERT INTO events VALUES (?,?,?,?,?)", ts, typ, object, de, a)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// continues: the same, with the usual tolerance. What wasn't measured is never joined with what was: a measurement would be invented or lost.
func (t *WiFiSegment) continues(c reading.Client) bool {
	measured := t.WithSignal() == c.WithSignal() && (t.SNR == 0) == (c.SNR == 0) && (t.Mbps == 0) == (c.Mbps == 0)
	return measured && t.AP == c.AP && t.SSID == c.SSID && t.Band == c.Band && t.Channel == c.Channel && t.IP == c.IP && abs(t.RSSI-c.RSSI) <= 3 && abs(t.SNR-c.SNR) <= 5
}

// TplinkGap: the TP-Link is read every 15 min (its pace: the grace and minimum disconnection of its clients); between two readings (plus a margin) its client stays in the same segment.
const TplinkGap = 17 * 60

func gapOf(ap string) int64 {
	if ap == reading.APTplink {
		return TplinkGap
	}
	return normalGap
}

// WiFi records a SUCCESSFUL reading of the EWC (together with the TP-Link's current clients) and returns the events from comparing it with the previous one.
func (s *Series) WiFi(ts int64, clients []reading.Client) []Event {
	return s.WiFiOf(ts, clients, nil)
}

// InNetwork: where something only the discoverer saw is (0.1). It is stored in the series (seen location) and compared, so it keeps its 0.3 value.
const InNetwork = "on the network"

// Discovered (0.1): what the discoverer saw. Something new comes in «on the network»; something already seen over Wi-Fi or on the switch keeps
// its location, and only its last time is stretched (and its IP, if it had none).
func (s *Series) Discovered(ts int64, l []reading.Observed) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	for _, o := range l {
		if !reading.ValidMAC(o.MAC) {
			continue
		}
		v := s.seen[o.MAC]
		if v == nil {
			v = s.portMac[o.MAC]
		}
		if v == nil {
			if len(s.seen) >= maxMACs && !s.evict(s.seen, "seen", ts) { // audit 0.3: it used to stop recording, silently
				continue
			}
			location := InNetwork
			s.event(&ev, ts, "new_mac", o.MAC, nil, &location)
			v = &seenMac{location: InNetwork, first: ts, persisted: -1}
			s.seen[o.MAC] = v
		}
		if v.ip == "" && o.IP != "" {
			v.ip, v.persisted = o.IP, changed(v.persisted)
		}
		v.last = max(v.last, ts)
	}
	return ev
}

// WiFiOf is WiFi from one source (the controller or the TP-Link): it only takes as gone (and closes) the clients that are its own
// (its(mac, ap) with the AP they were on); the other source's are left alone: they neither leave nor stretch. A source that wasn't read
// leaves its own in a gap. A nil its: all of them.
func (s *Series) WiFiOf(ts int64, clients []reading.Client, its func(mac, ap string) bool) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	now := map[string]string{}
	for _, c := range clients {
		now[c.MAC] = c.AP
		v := s.seen[c.MAC]
		if v == nil {
			s.event(&ev, ts, "new", c.MAC, nil, &c.AP)
			v = &seenMac{first: ts, persisted: -1}
			s.seen[c.MAC] = v
		}
		before, was := s.present[c.MAC]
		if !was {
			s.event(&ev, ts, "connected", c.MAC, nil, &c.AP)
			s.enqueue("INSERT OR REPLACE INTO present VALUES (?,?)", c.MAC, c.AP)
		} else if before != c.AP {
			s.event(&ev, ts, "roaming", c.MAC, &before, &c.AP)
			s.enqueue("INSERT OR REPLACE INTO present VALUES (?,?)", c.MAC, c.AP)
		}
		location, ip := "AP "+c.AP, c.IP
		if c.AP == reading.APTplink { // not an AP of the controller
			location = reading.ViaTplink
		}
		if ip == "" {
			ip = v.ip
		}
		if v.location != location || v.ip != ip {
			v.location, v.ip, v.persisted = location, ip, changed(v.persisted)
		}
		v.last = max(v.last, ts)
		t := s.wifi[c.MAC]
		switch {
		case t != nil && ts <= t.Until:
		case t != nil && ts-t.Until <= gapOf(c.AP) && t.continues(c):
			t.Until = ts
		default:
			if t != nil {
				s.closeWiFi(t)
			}
			s.wifi[c.MAC] = &WiFiSegment{Since: ts, Until: ts, Client: c, persisted: -1}
		}
	}
	remain := map[string]string{}
	for mac, ap := range s.present {
		if _, continues := now[mac]; !continues {
			if its != nil && !its(mac, ap) {
				remain[mac] = ap
				continue
			}
			s.event(&ev, ts, "disconnected", mac, &ap, nil)
			s.enqueue("DELETE FROM present WHERE mac = ?", mac)
		}
	}
	for mac, t := range s.wifi {
		if _, continues := now[mac]; !continues {
			if _, remains := remain[mac]; remains {
				continue // the segment is neither closed nor extended: what's in between is a gap
			}
			s.closeWiFi(t)
			delete(s.wifi, mac)
		}
	}
	maps.Copy(now, remain)
	s.present = now
	return ev
}

func (s *Series) closeWiFi(t *WiFiSegment) {
	if t.persisted != t.Until {
		s.enqueue(wifiKeeps, t.MAC, t.Since, t.Until, t.AP, t.SSID, t.Band, t.Channel, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
}

func textSame(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// Switch records a SUCCESSFUL reading of the switch. presence(mac) says which MACs are followed through the TP-Link's port.
func (s *Series) Switch(ts int64, ports []reading.Port, tplinkPort string, presence func(string) bool) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	for _, p := range ports {
		if p.State == "" || p.SpeedUnknown { // what the switch did not say is no change and no speed (verification 0.4, C7)
			if a, was := s.ports[p.Port]; was && p.State == "" {
				p.State, p.Mbps = a.state, a.mbps
			} else if was {
				p.Mbps = a.mbps
			}
		}
		var poe *string
		if p.PoE != nil {
			poe = &p.PoE.State
		}
		a, was := s.ports[p.Port]
		n := portState{p.State, p.Mbps, poe}
		if p.State == "" { // never known yet: nothing to store or compare
		} else if was { // the first reading only sets the starting point
			if a.state != p.State {
				s.event(&ev, ts, "port", p.Port, &a.state, &n.state)
			} else if p.State == "up" && a.mbps != p.Mbps {
				de, aa := fmt.Sprint(a.mbps), fmt.Sprint(p.Mbps)
				s.event(&ev, ts, "speed", p.Port, &de, &aa)
			}
			if poe != nil && !textSame(a.poe, poe) {
				s.event(&ev, ts, "poe", p.Port, a.poe, poe)
			}
		}
		if p.State != "" && (!was || a.state != n.state || a.mbps != n.mbps || !textSame(a.poe, poe)) {
			s.ports[p.Port] = n
			s.enqueue("INSERT OR REPLACE INTO port_state VALUES (?,?,?,?)", p.Port, n.state, n.mbps, n.poe)
		}
		if p.Neighbor == nil { // edge port: here one MAC = one wired device (or one behind the TP-Link)
			for _, m := range p.MACs {
				s.macInPort(&ev, ts, m, p.Port)
			}
		}
		if p.Port == tplinkPort {
			s.inTplink(ts, p, presence)
		}
		s.traffic(ts, p)
	}
	return ev
}

func (s *Series) macInPort(ev *[]Event, ts int64, m reading.MACPort, port string) {
	v := s.portMac[m.MAC]
	if v == nil && len(s.portMac) >= maxMACs && !s.evictMAC(ts) {
		return // all of them belong to the inventory
	}
	if s.newIn != ts {
		s.newIn, s.new = ts, 0
	}
	switch {
	case v == nil:
		if s.new++; s.new <= maxNewByReading {
			s.event(ev, ts, "new_mac", m.MAC, nil, &port)
		}
		v = &seenMac{location: port, first: ts, persisted: -1}
		s.portMac[m.MAC] = v
	case v.location != port:
		de := v.location
		s.event(ev, ts, "mac_moved", m.MAC, &de, &port)
		v.location, v.persisted = port, changed(v.persisted)
	}
	if m.IP != "" {
		v.ip = m.IP
	}
	v.last = max(v.last, ts)
}

// evictMAC: at the cap, the one seen longest ago that isn't an inventory device leaves; that way a flood doesn't blind the
// new-device detector. When the cap was hit is noted, for Health.
func (s *Series) evictMAC(ts int64) bool { return s.evict(s.portMac, "mac_port", ts) }

// evict removes from m (saved in table) the one seen longest ago that isn't an inventory device; the cap is noted for Health.
func (s *Series) evict(m map[string]*seenMac, table string, ts int64) bool {
	s.macsLimit = ts
	old, when := "", int64(0)
	for mac, v := range m {
		if (old == "" || v.last < when) && (s.known == nil || !s.known(mac)) {
			old, when = mac, v.last
		}
	}
	if old == "" {
		return false
	}
	delete(m, old)
	s.enqueue("DELETE FROM "+table+" WHERE mac = ?", old)
	return true
}

// Inventoried: which MACs belong to inventory devices (never evicted when the cap is reached).
func (s *Series) Inventoried(f func(mac string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.known = f
}

// MaxMACs that are followed.
const MaxMACs = maxMACs

// MACsLimit: the last time the cap of followed MACs was reached; 0 if never.
func (s *Series) MACsLimit() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.macsLimit
}

func (s *Series) inTplink(ts int64, p reading.Port, presence func(string) bool) {
	now := map[string]bool{}
	for _, m := range p.MACs {
		if !presence(m.MAC) {
			continue
		}
		now[m.MAC] = true
		t := s.cable[m.MAC]
		switch {
		case t != nil && ts <= t.until:
		case t != nil && ts-t.until <= normalGap && t.port == p.Port:
			t.until = ts
		default:
			s.closeCable(t)
			s.cable[m.MAC] = &cableSegment{m.MAC, p.Port, ts, ts, -1}
		}
	}
	for mac, t := range s.cable {
		if !now[mac] {
			s.closeCable(t)
			delete(s.cable, mac)
		}
	}
}

func (s *Series) closeCable(t *cableSegment) {
	if t != nil && t.persisted != t.until {
		s.enqueue(cableKeeps, t.mac, t.since, t.until, t.port)
	}
}

// traffic gathers readings (live ones arrive every 10 s) up to one minute per row.
func (s *Series) traffic(ts int64, p reading.Port) {
	if p.State != "up" || p.InBps == nil || p.OutBps == nil || p.Seconds <= 0 {
		return
	}
	a := s.byPort[p.Port]
	if a == nil {
		a = &portAcc{}
		s.byPort[p.Port] = a
	}
	a.seconds += p.Seconds
	a.entrance += float64(*p.InBps) * p.Seconds
	a.out += float64(*p.OutBps) * p.Seconds
	if p.Errors != nil {
		a.errors += *p.Errors
	}
	if p.Discards != nil {
		a.discard += *p.Discards
	}
	if a.seconds >= EveryReading-5 {
		s.enqueue("INSERT OR IGNORE INTO port_samples VALUES (?,?,?,?,?,?,?)", p.Port, ts, int64(a.seconds),
			int64(a.entrance/a.seconds), int64(a.out/a.seconds), a.errors, a.discard)
		delete(s.byPort, p.Port)
	}
}

// changed: still to be written (negative), and different from what it was in case the previous value is being written.
func changed(persisted int64) int64 { return min(persisted, 0) - 1 }

// Empty writes what is pending in one transaction. With all=true it also extends the open segments (shutdown, hourly summary).
func (s *Series) Empty(ctx context.Context, all bool) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	s.mu.Lock()
	n, dropped := len(s.pending), s.Discarded
	ops := s.pending[:n:n]
	var done []func()
	adds := func(persisted *int64, until int64, q string, a ...any) {
		if *persisted == until || (!all && *persisted >= 0 && until-*persisted < extendEvery) {
			return
		}
		ops = append(ops, func(ctx context.Context, tx db.Querier) error { _, err := tx.ExecContext(ctx, q, a...); return err })
		before := *persisted
		done = append(done, func() {
			if *persisted == before { // if it changed while being written, it stays pending
				*persisted = until
			}
		})
	}
	for _, t := range s.metrics {
		adds(&t.persisted, t.until, metricKeeps, t.keyName, t.since, t.until, t.value)
	}
	for _, t := range s.wifi {
		adds(&t.persisted, t.Until, wifiKeeps, t.MAC, t.Since, t.Until, t.AP, t.SSID, t.Band, t.Channel, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
	for _, t := range s.cable {
		adds(&t.persisted, t.until, cableKeeps, t.mac, t.since, t.until, t.port)
	}
	for mac, v := range s.seen {
		adds(&v.persisted, v.last, seenKeeps, mac, v.first, v.last, v.ip, v.location)
	}
	for mac, v := range s.portMac {
		adds(&v.persisted, v.last, ptoMacKeeps, mac, v.location, v.first, v.last)
	}
	s.mu.Unlock()
	if len(ops) == 0 {
		return nil
	}
	if err := s.b.Tx(ctx, func(tx db.Querier) error {
		for _, op := range ops {
			if err := op(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("series: %w", err)
		}
		// One write that can never succeed used to block the whole history, again on every try (audit 0.3): one by one, what
		// can't be written is dropped and counted, and the rest is saved.
		for _, op := range ops {
			if err := s.b.Tx(ctx, func(tx db.Querier) error { return op(ctx, tx) }); err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("series: %w", err)
				}
				s.Impossible++
				s.log.Error("series: a write that can't be done was dropped", "error", err)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = slices.Clone(s.pending[max(0, n-int(s.Discarded-dropped)):]) // what came in meanwhile
	for _, f := range done {
		f()
	}
	return nil
}

// Keep summarizes the finished hours and, if the clock can be trusted, prunes what is old.
func (s *Series) Keep(ctx context.Context, goodHour bool) error {
	if err := s.Empty(ctx, true); err != nil {
		return err
	}
	ts := s.now().Unix()
	if err := s.summarizeHours(ctx, ts); err != nil {
		return err
	}
	if !goodHour {
		return nil
	}
	return s.prune(ctx, ts)
}

const hourResume = `INSERT OR REPLACE INTO hourly_metrics
SELECT key, ?1, MIN(value), SUM(value * peso) / SUM(peso), MAX(value), SUM(peso) FROM (
  SELECT key, value, MIN(until + ?3, ?2, COALESCE(sig, ?2)) - MAX(since, ?1) AS peso FROM (
    SELECT key, value, since, until, LEAD(since) OVER (PARTITION BY key ORDER BY since) AS sig
    FROM metrics WHERE until >= ?1 - ?3 AND since < ?2))
WHERE peso > 0 GROUP BY key`

func (s *Series) summarizeHours(ctx context.Context, ts int64) error {
	end := ts / 3600 * 3600
	var last, first sql.NullInt64
	// Only hours before now: one summarized while the clock was ahead must not stop the hours after it (audit 0.3 D3).
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT MAX(ts) FROM hourly_metrics WHERE ts < ?", end).Scan(&last); err != nil {
		return err
	}
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT MIN(since) FROM metrics").Scan(&first); err != nil {
		return err
	}
	if !first.Valid {
		return nil
	}
	ini := first.Int64 / 3600 * 3600
	if last.Valid {
		ini = max(ini, last.Int64) // the last one is recomputed: it may have been left half done
	}
	for h := ini; h < end; h += 3600 {
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, hourResume, h, h+3600, EveryReading)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Series) prune(ctx context.Context, ts int64) error {
	raw, length := ts-RawDays*Day, ts-LengthDays*Day
	s.mu.Lock()
	for _, m := range []map[string]*seenMac{s.seen, s.portMac} {
		for mac, v := range m {
			if v.last < length {
				delete(m, mac)
			}
		}
	}
	s.mu.Unlock()
	for _, p := range []struct {
		q   string
		cut int64
	}{
		{q: "DELETE FROM samples WHERE until < ?", cut: raw}, {q: "DELETE FROM cable_samples WHERE until < ?", cut: raw}, {q: "DELETE FROM metrics WHERE until < ?", cut: raw},
		{q: "DELETE FROM port_samples WHERE ts < ?", cut: raw}, {q: "DELETE FROM hourly_metrics WHERE ts < ?", cut: length}, {q: "DELETE FROM events WHERE ts < ?", cut: length},
		{q: "DELETE FROM internet_outages WHERE start < ?", cut: length}, {q: "DELETE FROM seen WHERE last < ?", cut: length}, {q: "DELETE FROM mac_port WHERE last < ?", cut: length},
	} {
		if err := s.b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, p.q, p.cut); return err }); err != nil {
			return err
		}
	}
	return nil
}
