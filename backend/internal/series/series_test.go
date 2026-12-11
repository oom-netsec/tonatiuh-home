package series

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/reading"
)

var ctx = context.Background()

const t0 = int64(1_800_000_000) / 3600 * 3600

func newOne(t *testing.T) (*Series, func() *Series, *int64) {
	t.Helper()
	rpath, now := filepath.Join(t.TempDir(), "s.db"), t0
	b, err := db.Open(ctx, rpath, migrations.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	clock := func() time.Time { return time.Unix(now, 0) }
	open := func() *Series {
		s, err := Open(ctx, b, clock, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return open(), open, &now
}

func rows(t *testing.T, s *Series, table string) (n int) {
	t.Helper()
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMetricKeepsOnlyIfChanges(t *testing.T) {
	s, _, _ := newOne(t)
	for i := range int64(60) {
		v := 20.0
		if i >= 30 {
			v = 30
		}
		if err := s.Metrics(t0+i*60, map[string]float64{"sw.cpu": v + float64(i%2)}); err != nil {
			t.Fatal(err)
		}
		if err := s.Empty(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := rows(t, s, "metrics"); n != 2 {
		t.Fatalf("rows=%d", n)
	}
	m, err := s.Metric(ctx, "sw.cpu", t0, t0+3600)
	want := []Segment{{t0, t0 + 29*60, 20, t0 + 30*60}, {t0 + 30*60, t0 + 59*60, 30, 0}}
	if err != nil || !reflect.DeepEqual(m, want) {
		t.Fatalf("%v %v", m, err)
	}
	for range 20 {
		if err := s.Metrics(t0+7200, map[string]float64{"sw.inventada": 1, "sw.temperature": 5}); err == nil {
			t.Fatal("accepted a metric nobody uses")
		}
		if m, _ := s.Metric(ctx, "sw.temperature", t0+7200, t0+7300); len(m) != 1 {
			t.Fatal("one extra key took the others down with it")
		}
	}
}

func TestGapCutsSegment(t *testing.T) {
	s, _, _ := newOne(t)
	for _, ts := range []int64{t0, t0 + 60, t0 + 60 + 600} {
		s.Metrics(ts, map[string]float64{"sw.cpu": 5})
	}
	m, _ := s.Metric(ctx, "sw.cpu", t0, t0+3600)
	s.Empty(ctx, true)
	m2, _ := s.Metric(ctx, "sw.cpu", t0, t0+3600)
	if len(m2) != 2 || m2[0].Until != t0+60 {
		t.Fatalf("%v %v", m, m2)
	}
}

func TestExtendWritesFewTimes(t *testing.T) {
	s, _, _ := newOne(t)
	writes := 0
	for i := range int64(60) {
		s.Metrics(t0+i*60, map[string]float64{"sw.cpu": 5})
		a := s.metrics["sw.cpu"].persisted
		s.Empty(ctx, false)
		if s.metrics["sw.cpu"].persisted != a {
			writes++
		}
	}
	if writes > 12 {
		t.Fatalf("%d writes in an hour with no changes", writes)
	}
}

func client(mac, ap string, rssi int) reading.Client {
	return reading.Client{MAC: mac, AP: ap, SSID: "network", Band: "5 GHz", Channel: 36, RSSI: rssi, SNR: 30, Mbps: 300, IP: "192.0.2.10"}
}

const a1, a2 = "00:00:5e:00:53:01", "00:00:5e:00:53:02"

func types(e []Event) (r []string) {
	for _, x := range e {
		r = append(r, x.Type)
	}
	return r
}

func TestEventsWifiAndRestart(t *testing.T) {
	s, open, _ := newOne(t)
	waitTime := func(e []Event, w ...string) {
		t.Helper()
		if !reflect.DeepEqual(types(e), w) {
			t.Fatalf("%v, expected %v", types(e), w)
		}
	}
	waitTime(s.WiFi(t0, []reading.Client{client(a1, "Norte", -50)}), "new", "connected")
	waitTime(s.WiFi(t0+60, []reading.Client{client(a1, "Norte", -52)}))
	waitTime(s.WiFi(t0+120, []reading.Client{client(a1, "Sur", -60)}), "roaming")
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	s = open() // restart: no «new» or «connected» is invented
	waitTime(s.WiFi(t0+180, []reading.Client{client(a1, "Sur", -60)}))
	waitTime(s.WiFi(t0+240, nil), "disconnected")
	waitTime(s.WiFi(t0+300, []reading.Client{client(a1, "Sur", -60)}), "connected")
	s.Empty(ctx, true)
	ev, err := s.Events(ctx, EventsFilter{Objects: []string{a1}, Limit: 2})
	if err != nil || len(ev) != 2 || ev[0].Type != "connected" || ev[1].Type != "disconnected" {
		t.Fatalf("%v %v", ev, err)
	}
	ev, _ = s.Events(ctx, EventsFilter{Objects: []string{a1}, Before: ev[1].N, Limit: 10})
	if len(ev) != 3 || ev[0].Type != "roaming" {
		t.Fatalf("%v", ev)
	}
}

func TestClientsIn(t *testing.T) {
	s, _, _ := newOne(t)
	for i := range int64(10) {
		c := []reading.Client{client(a1, "Norte", -50)}
		if i < 5 {
			c = append(c, client(a2, "Sur", -70))
		}
		s.WiFi(t0+i*60, c)
	}
	for _, saved := range []bool{false, true} {
		if saved {
			s.Empty(ctx, true)
		} else {
			s.Empty(ctx, false)
		}
		c, when, err := s.ClientsIn(ctx, t0+3*60+10, 150)
		if err != nil || len(c) != 2 || when != t0+3*60+10 && when != t0+3*60 {
			t.Fatalf("%v %d %v", c, when-t0, err)
		}
		c, _, _ = s.ClientsIn(ctx, t0+8*60, 150)
		if len(c) != 1 || c[0].MAC != a1 {
			t.Fatalf("%v", c)
		}
		if c, when, _ := s.ClientsIn(ctx, t0+3600, 150); len(c) != 0 || when != 0 {
			t.Fatal("invented clients with no nearby reading")
		}
	}
	m, _ := s.FromClient(ctx, a1, t0, t0+3600)
	var seg int64
	for _, x := range m {
		seg += x.Seconds(t0, t0+3600)
	}
	if seg != 600 {
		t.Fatalf("10 readings are 10 minutes, not %d s", seg)
	}
}

func integer(n int64) *int64 { return &n }

func TestEventsSwitch(t *testing.T) {
	s, open, _ := newOne(t)
	p := func(state string, mbps int, poe string, macs ...string) reading.Port {
		r := reading.Port{Port: "Gi0/9", State: state, Mbps: mbps, PoE: &reading.PoE{State: poe}, Seconds: 60, InBps: integer(800), OutBps: integer(1600), Errors: integer(1), Discards: integer(2)}
		for _, m := range macs {
			r.MACs = append(r.MACs, reading.MACPort{MAC: m, IP: "192.0.2.7"})
		}
		return r
	}
	no := func(string) bool { return false }
	if e := s.Switch(t0, []reading.Port{p("up", 1000, "delivering")}, "Gi0/3", no); len(e) != 0 {
		t.Fatal("the first reading only sets the starting point", e)
	}
	e := s.Switch(t0+60, []reading.Port{p("up", 100, "delivering", a1)}, "Gi0/3", no)
	if !reflect.DeepEqual(types(e), []string{"speed", "new_mac"}) || *e[0].From != "1000" {
		t.Fatal(types(e))
	}
	s.Empty(ctx, true)
	s = open()
	e = s.Switch(t0+120, []reading.Port{p("down", 0, "searching")}, "Gi0/3", no)
	if !reflect.DeepEqual(types(e), []string{"port", "poe"}) {
		t.Fatal(types(e))
	}
	s.Empty(ctx, true)
	sum, err := s.PortsSum(ctx, t0, t0+3600)
	if err != nil || len(sum) != 1 || sum[0].Errors != 2 || sum[0].Bytes != 2400*120/8 {
		t.Fatalf("%+v %v", sum, err)
	}
	if v := s.SeenAll()[a1]; v.Where != "switch Gi0/9" {
		t.Fatalf("%+v", v)
	}
}

func TestInLiveFullNotSd(t *testing.T) {
	s, _, _ := newOne(t)
	for i := range int64(60) { // 10 min reading every 10 s
		s.Switch(t0+i*10, []reading.Port{{Port: "Gi0/9", State: "up", Seconds: 10, InBps: integer(100), OutBps: integer(0)}}, "", func(string) bool { return false })
	}
	s.Empty(ctx, true)
	if n := rows(t, s, "port_samples"); n != 10 {
		t.Fatalf("rows=%d", n)
	}
}

func TestByHourAndRetention(t *testing.T) {
	s, _, now := newOne(t)
	for i := range int64(120) {
		v := 10.0
		if i >= 30 {
			v = 50
		}
		s.Metrics(t0+i*60, map[string]float64{"sw.cpu": v})
	}
	s.WiFi(t0, []reading.Client{client(a1, "Norte", -50)})
	s.WiFi(t0+60, nil)
	*now = t0 + 7300
	for range 2 { // repeating it doesn't duplicate
		if err := s.Keep(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.HoursMetric(ctx, "sw.cpu", t0, t0+7200)
	if err != nil || len(h) != 2 || h[0].Min != 10 || h[0].Max != 50 || math.Abs(h[0].Avg-30) > .01 || h[0].Seconds != 3600 {
		t.Fatalf("%+v %v", h, err)
	}
	*now = t0 + 31*Day
	s.Keep(ctx, false)
	if rows(t, s, "metrics") == 0 || rows(t, s, "samples") == 0 {
		t.Fatal("pruned without trusting the clock")
	}
	s.Keep(ctx, true)
	if rows(t, s, "metrics") != 0 || rows(t, s, "samples") != 0 || rows(t, s, "hourly_metrics") != 2 || rows(t, s, "events") != 3 {
		t.Fatal("30 days raw, 6 months the rest")
	}
	*now = t0 + 184*Day
	s.Keep(ctx, true)
	if rows(t, s, "hourly_metrics") != 0 || rows(t, s, "events") != 0 || rows(t, s, "seen") != 0 || len(s.SeenAll()) != 0 {
		t.Fatal("went past 6 months")
	}
}

func TestWeightedAverages(t *testing.T) {
	s, _, _ := newOne(t)
	for i := range int64(10) {
		v := 0.0
		if i == 9 {
			v = 100
		}
		s.Metrics(t0+i*60, map[string]float64{"ap.Norte.5.channel_utilization": v})
	}
	s.Empty(ctx, true)
	p, err := s.Averages(ctx, "ap.*.channel_utilization", t0)
	if err != nil || p["ap.Norte.5.channel_utilization"] != 10 {
		t.Fatalf("%v %v", p, err)
	}
	if u, _ := Unit("sw.Gi0/9.in"); u != "bit/s" {
		t.Fatal(u)
	}
}

func TestBusyBaseNotLosesNorGrows(t *testing.T) {
	s, _, _ := newOne(t)
	s.Metrics(t0, map[string]float64{"sw.cpu": 1})
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if s.Empty(cancelled, true) == nil {
		t.Fatal("didn't fail")
	}
	if err := s.Empty(ctx, true); err != nil || rows(t, s, "metrics") != 1 {
		t.Fatal("what couldn't be written was lost", err)
	}
	for i := range int64(maxPending + 10) {
		s.mu.Lock()
		s.enqueue("SELECT ?", i)
		s.mu.Unlock()
	}
	if len(s.pending) != maxPending || s.Discarded != 10 {
		t.Fatal(len(s.pending), s.Discarded)
	}
}

// Whoever reads or receives doesn't wait for the SD card: while another write holds the database, memory stays free, and what comes in then isn't lost.
func TestWriteNotStopsToThatRead(t *testing.T) {
	s, _, _ := newOne(t)
	mac := "00:00:5e:00:53:01"
	view := func(ts int64, port string) {
		s.Switch(ts, []reading.Port{{Port: port, State: "up", Mbps: 1000, MACs: []reading.MACPort{{MAC: mac}}}}, "", func(string) bool { return false })
	}
	view(t0, "Gi0/1")
	busy, release := make(chan struct{}), make(chan struct{})
	go s.b.Tx(ctx, func(db.Querier) error { close(busy); <-release; return nil })
	<-busy
	emptied := make(chan error, 1)
	go func() { emptied <- s.Empty(ctx, true) }()
	time.Sleep(100 * time.Millisecond) // already waiting for the database
	wasRead := make(chan struct{})
	go func() { s.SeenAll(); view(t0, "Gi0/2"); close(wasRead) }()
	select {
	case <-wasRead:
	case <-time.After(2 * time.Second):
		t.Error("reading waited for the write")
	}
	close(release)
	if err := <-emptied; err != nil {
		t.Fatal(err)
	}
	<-wasRead
	if err := s.Empty(ctx, false); err != nil {
		t.Fatal(err)
	}
	var p string
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT port FROM mac_port WHERE mac = ?", mac).Scan(&p); err != nil || p != "Gi0/2" {
		t.Error("the change that came in during the write wasn't saved", p, err)
	}
}

func TestKeysThatLeaveSavedOf(t *testing.T) {
	s, _, clock := newOne(t)
	for i := range int64(3) {
		*clock += 60
		s.Switch(*clock, []reading.Port{{Port: "Gi0/5", State: "up", InBps: integer(1), OutBps: integer(1), Errors: integer(0), Discards: integer(10 * i), Seconds: 60}}, "", func(string) bool { return false })
		s.WiFi(*clock, []reading.Client{client("00:00:5e:00:53:01", "Norte", -50)})
	}
	for k, u := range map[string]string{"sw.Gi0/5.discards": "packets/h", "wifi.00:00:5e:00:53:01.rssi": "dBm", "host.undervoltage": "0/1"} {
		if x, there := Unit(k); !there || x != u {
			t.Error(k, x, there)
		}
	}
	for _, k := range []string{"wifi.x.rssi", "wifi.00:00:5E:00:53:01.rssi", "sw.Gi0/5.otro"} {
		if _, there := Unit(k); there {
			t.Error(k)
		}
	}
	for _, k := range []string{"sw.Gi0/5.discards", "wifi.00:00:5e:00:53:01.rssi"} {
		if !slices.Contains(s.Keys(), k) {
			t.Error("not offered", k, s.Keys())
		}
	}
	before := len(s.metrics)
	if err := s.Empty(ctx, true); err != nil || len(s.metrics) != before || rows(t, s, "metrics") != 0 {
		t.Error("they come from what is already saved: not one more row", err)
	}
}

// What wasn't measured doesn't lower the signal average or count as time on a band.
func TestSignalsWithoutMeasurement(t *testing.T) {
	s, _, clock := newOne(t)
	const a, b = "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	for _, v := range []int{-100, -50, -50} {
		*clock += 60
		s.WiFi(*clock, []reading.Client{client(a, "Norte", v), client(b, "Norte", -100)})
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	l, err := s.Signals(ctx, t0)
	if err != nil || len(l) != 1 || l[0].MAC != a || l[0].Avg != -50 {
		t.Fatalf("%+v %v", l, err)
	}
}

// What wasn't measured is never joined with what was, either way: a measurement is neither invented nor lost.
func TestMeasuredNotNotJoins(t *testing.T) {
	base := reading.Client{MAC: "00:00:5e:00:53:01", AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -97, SNR: 4, Mbps: 100}
	con := func(f func(*reading.Client)) reading.Client { c := base; f(&c); return c }
	for what, p := range map[string][2]reading.Client{
		"rssi": {con(func(c *reading.Client) { c.RSSI = reading.NoSignal }), base},
		"snr":  {con(func(c *reading.Client) { c.SNR = 0 }), base},
		"mbps": {con(func(c *reading.Client) { c.Mbps = 0 }), base},
	} {
		for _, l := range [][2]reading.Client{p, {p[1], p[0]}} {
			s, _, clock := newOne(t)
			for _, c := range l {
				*clock += 60
				s.WiFi(*clock, []reading.Client{c})
			}
			if err := s.Empty(ctx, true); err != nil {
				t.Fatal(err)
			}
			tr, err := s.FromClient(ctx, base.MAC, t0, *clock+1)
			if err != nil || len(tr) != 2 {
				t.Errorf("%s: %d segments %v", what, len(tr), err)
			}
		}
	}
	s, _, clock := newOne(t)
	for _, c := range []reading.Client{base, con(func(c *reading.Client) { c.RSSI, c.SNR, c.Mbps = -95, 6, 80 })} {
		*clock += 60
		s.WiFi(*clock, []reading.Client{c})
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if tr, _ := s.FromClient(ctx, base.MAC, t0, *clock+1); len(tr) != 1 {
		t.Error("what is similar and measured is joined", len(tr))
	}
}

// Only a known band counts as faster; a missing signal doesn't erase the band.
func TestFastBand(t *testing.T) {
	s, _, clock := newOne(t)
	m := func(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
	*clock += 60
	s.WiFi(*clock, []reading.Client{
		{MAC: m(1), AP: "N", Band: "5 GHz", RSSI: -60},                           // by default, no channel
		{MAC: m(2), AP: "N", RSSI: -60},                                          // from the history: empty
		{MAC: m(3), AP: "N", Band: "2.4 GHz", Channel: 6, RSSI: -60},             //
		{MAC: m(4), AP: "N", Band: "5 GHz", Channel: 36, RSSI: reading.NoSignal}, // yes
		{MAC: m(5), AP: "N", Band: "6 GHz", RSSI: -60},                           // yes: it comes from the radio type
		{MAC: m(6), AP: "N", Band: "?", Channel: 36, RSSI: -60}})
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	r, err := s.InFastBand(ctx, t0)
	if err != nil || !reflect.DeepEqual(r, map[string]bool{m(4): true, m(5): true}) {
		t.Fatal(r, err)
	}
}

// B3: with readings closer together than EveryReading (switch every 10 s, Wi-Fi every 30 s), a segment can't go past the next one:
// an hour never adds up to more than 3600 s.
func TestConsecutiveReadingsNotInflateHour(t *testing.T) {
	s, _, now := newOne(t)
	for i := range int64(360) {
		s.Metrics(t0+i*10, map[string]float64{"sw.cpu": float64(10 + 80*(i%2))})
	}
	for i := range int64(120) {
		ap := "Norte"
		if i%2 == 1 {
			ap = "Sur"
		}
		s.WiFi(t0+i*30, []reading.Client{client(a1, ap, -50)})
	}
	*now = t0 + 3700
	if err := s.Keep(ctx, true); err != nil {
		t.Fatal(err)
	}
	if h, err := s.HoursMetric(ctx, "sw.cpu", t0, t0+3600); err != nil || len(h) != 1 || h[0].Seconds > 3600 {
		t.Fatalf("hour: %+v %v", h, err)
	}
	tr, err := s.Metric(ctx, "sw.cpu", t0, t0+3600)
	var sum int64
	for _, x := range tr {
		sum += x.Weight(t0, t0+3600)
	}
	if err != nil || sum > 3600 {
		t.Fatalf("segments: %d s %v", sum, err)
	}
	w, err := s.FromClient(ctx, a1, t0, t0+3600)
	sum = 0
	for _, x := range w {
		sum += x.Seconds(t0, t0+3600)
	}
	if err != nil || sum > 3600 {
		t.Fatalf("wifi: %d s %v", sum, err)
	}
}

// B6: a flood of MACs on an edge port doesn't create an entry and an event for each one without end.
func TestFloodOfMacsWithLimit(t *testing.T) {
	s, _, _ := newOne(t)
	s.Switch(t0, []reading.Port{{Port: "Gi0/5", State: "up"}}, "Gi0/3", func(string) bool { return false })
	var new int
	for l := range int64(20) {
		p := reading.Port{Port: "Gi0/5", State: "up"}
		for i := range 1000 {
			p.MACs = append(p.MACs, reading.MACPort{MAC: fmt.Sprintf("00:00:5e:%02x:%02x:%02x", l, i/256, i%256)})
		}
		for _, e := range s.Switch(t0+60*(l+1), []reading.Port{p}, "Gi0/3", func(string) bool { return false }) {
			if e.Type == "new_mac" {
				new++
			}
		}
	}
	if len(s.portMac) > maxMACs || new > 20*maxNewByReading {
		t.Fatal(len(s.portMac), new)
	}
}

// Reaching the cap doesn't blind the detector. The one seen longest ago leaves (never an inventory one), the new one
// comes in, and when the cap was hit is noted.
func TestLimitOfMacsEvictsOldMore(t *testing.T) {
	s, _, _ := newOne(t)
	known := "00:00:5e:00:53:c0"
	s.Inventoried(func(m string) bool { return m == known })
	no := func(string) bool { return false }
	reads := func(ts int64, macs ...string) []Event {
		p := reading.Port{Port: "Gi0/5", State: "up"}
		for _, m := range macs {
			p.MACs = append(p.MACs, reading.MACPort{MAC: m})
		}
		return s.Switch(ts, []reading.Port{p}, "Gi0/3", no)
	}
	reads(t0)
	reads(t0+1, known) // the inventory one, the first of all
	for i := range maxMACs - 1 {
		reads(t0+2+int64(i), fmt.Sprintf("00:00:5e:00:%02x:%02x", i/256, i%256))
	}
	if s.MACsLimit() != 0 {
		t.Fatal("not at the cap yet")
	}
	newOne := "00:00:5e:00:53:c1"
	ev := reads(t0+5000, newOne)
	if !slices.ContainsFunc(ev, func(e Event) bool { return e.Type == "new_mac" && e.Object == newOne }) {
		t.Fatal("the new one wasn't seen:", ev)
	}
	if s.portMac[newOne] == nil || s.portMac[known] == nil || s.portMac["00:00:5e:00:53:c2"] != nil || len(s.portMac) > maxMACs {
		t.Fatal("the oldest one that isn't in the inventory didn't leave", len(s.portMac))
	}
	if s.MACsLimit() != t0+5000 {
		t.Fatal(s.MACsLimit())
	}
}

// Audit 0.3 D3: a while with the clock ahead left an hourly summary in the future, and once the clock was right again no new hour was
// summarized until it caught up (300 minutes later: no rows; the 6-month reports stopped getting data).
func TestSummaryByHourAfterAheadClock(t *testing.T) {
	s, _, now := newOne(t)
	*now = t0 + 10*3600 // clock 10 h ahead
	s.Metrics(*now, map[string]float64{"sw.cpu": 99})
	*now += 3700
	if err := s.Keep(ctx, false); err != nil {
		t.Fatal(err)
	}
	*now = t0 + 3*3600 // fixed: the right time again
	for i := range int64(120) {
		s.Metrics(*now+i*60, map[string]float64{"sw.cpu": 20})
	}
	*now += 3*3600 + 100
	if err := s.Keep(ctx, false); err != nil {
		t.Fatal(err)
	}
	h, err := s.HoursMetric(ctx, "sw.cpu", t0+3*3600, t0+5*3600)
	if err != nil || len(h) != 2 || h[0].Avg != 20 {
		t.Fatalf("the hours after the clock came back are summarized: %+v %v", h, err)
	}
}

// Audit 0.3: Empty was all or nothing: one write that can never succeed blocked the whole history, again on every try. Now the
// batch is retried one by one; what can't be written is dropped and counted, and the rest is saved.
func TestEmptyNotStallsWithAImpossible(t *testing.T) {
	s, _, _ := newOne(t)
	s.Metrics(t0, map[string]float64{"sw.cpu": 5})
	s.mu.Lock()
	s.enqueue("INSERT INTO no_existe VALUES (1)")
	s.mu.Unlock()
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if rows(t, s, "metrics") != 1 || s.Impossible != 1 {
		t.Fatal("the rest is saved and the impossible one is counted:", rows(t, s, "metrics"), s.Impossible)
	}
	s.Metrics(t0+3600, map[string]float64{"sw.cpu": 50})
	if err := s.Empty(ctx, true); err != nil || rows(t, s, "metrics") != 2 {
		t.Fatal("and it doesn't come back:", err)
	}
}

// Audit 0.3: past 2048 MACs, what the discoverer saw stopped being recorded without saying so. Now the oldest one that isn't an
// inventory device leaves (like the switch's edge MACs) and Health is told (MACsLimit).
func TestSeenToLimitEvictsAndWarns(t *testing.T) {
	s, _, _ := newOne(t)
	macOf := func(i int) string { return fmt.Sprintf("00:00:5e:%02x:%02x:%02x", i>>16, (i>>8)&0xff, i&0xff) }
	s.Inventoried(func(m string) bool { return m == macOf(0) })
	for i := range maxMACs {
		s.Discovered(t0+int64(i), []reading.Observed{{IP: "192.0.2.10", MAC: macOf(i)}})
	}
	if s.MACsLimit() != 0 {
		t.Fatal("not at the limit yet")
	}
	ev := s.Discovered(t0+5000, []reading.Observed{{IP: "192.0.2.11", MAC: macOf(maxMACs)}})
	if len(ev) != 1 || ev[0].Type != "new_mac" || s.MACsLimit() == 0 {
		t.Fatal("the new one enters and the limit is said:", ev, s.MACsLimit())
	}
	s.mu.Lock()
	_, inv := s.seen[macOf(0)]
	_, old := s.seen[macOf(1)]
	n := len(s.seen)
	s.mu.Unlock()
	if !inv || old || n != maxMACs {
		t.Fatal("the oldest one that isn't in the inventory leaves:", inv, old, n)
	}
}

// Verification 0.4 (C7): a port whose state or speed the switch did not give is not a change: no «port» or «speed» event, and an
// unknown state is never stored.
func TestUnknownPortStateIsNoChange(t *testing.T) {
	s, _, _ := newOne(t)
	no := func(string) bool { return false }
	s.Switch(1, []reading.Port{{Port: "ge1", State: "up", Mbps: 1000}}, "", no)
	ev := s.Switch(2, []reading.Port{{Port: "ge1"}, {Port: "ge2"}}, "", no)
	ev = append(ev, s.Switch(3, []reading.Port{{Port: "ge1", State: "up", SpeedUnknown: true}}, "", no)...)
	if len(ev) != 0 {
		t.Fatal(ev)
	}
}
