package reports

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

var background = context.Background()

type history struct {
	t *testing.T
	b *db.Base
	Base
}

// withHistory: 2026-12-20 12:00 in Asia/Kolkata (+05:30), with one fixed device.
func withHistory(t *testing.T) *history {
	t.Helper()
	z, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 12, 20, 12, 0, 0, 0, z)
	clock := func() time.Time { return today }
	d := t.TempDir()
	open := func(n string, m fs.FS) *db.Base {
		x, err := db.Open(background, filepath.Join(d, n), m, clock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { x.Close() })
		return x
	}
	b, op := open("s.db", migrations.Series), open("o.db", migrations.Operations)
	inv, err := inventory.Open(background, op, auditlog.New(op, "", clock), clock, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	mac := "00:00:5e:00:53:e5"
	fixed := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000005", Name: "Fijo", Type: "other", Icon: "other", Stage: inventory.InUse, Monitoring: inventory.Monitoring{Type: "none"},
		Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000005", MAC: &mac, IPMode: "dhcp"}}, Location: &inventory.Location{Floor: "pb", X: 1, Y: 1}, NetworkRole: inventory.NetworkRole{FixedPoint: true}}
	if err := inv.Import(background, inventory.Actor{Who: "p", Since: "127.0.0.1"}, inventory.Import{Devices: []*inventory.Device{fixed}, Network: inventory.Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: inventory.Diagram{ID: "p", Title: "x", Nodes: []inventory.Node{}, Groups: []inventory.Group{}},
		Floors: []inventory.Floor{{ID: "pb", Title: "x", HeightCm: 260, Walls: [][]float64{}, Rooms: []inventory.Room{}}}}); err != nil {
		t.Fatal(err)
	}
	s, err := series.Open(background, b, clock, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return &history{t, b, Base{S: s, Inv: inv.Snapshot(), Timezone: z, Today: today}}
}

func (h *history) sql(q string, a ...any) {
	h.t.Helper()
	if err := h.b.Tx(background, func(tx db.Querier) error { _, err := tx.ExecContext(background, q, a...); return err }); err != nil {
		h.t.Fatal(err)
	}
}

// hours of a metric, one per hour, in [ini, end).
func (h *history) hours(keyName string, v float64, ini, end time.Time) {
	for t := ini.Unix(); t < end.Unix(); t += 3600 {
		h.sql("INSERT INTO hourly_metrics VALUES (?,?,?,?,?,3600)", keyName, t, v, v, v)
	}
}

func nothing(string) string { return "" }

func TestMonthlyReport(t *testing.T) {
	h := withHistory(t)
	z := h.Timezone
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, z)
	dic := time.Date(2026, 12, 1, 0, 0, 0, 0, z)
	h.hours("net.internet", 1, nov, h.Today)
	h.hours("net.provider_outage", 0, nov, h.Today)
	h.hours("net.usage_download", 8e6, nov.AddDate(0, 0, 10), dic) // 3.6 GB per hour, from the 11th
	h.hours("sw.poe_w", 50, nov, dic)
	c := nov.Add(50 * time.Hour)
	h.sql("INSERT INTO internet_outages VALUES (?,?)", c.Unix(), c.Unix()+1800)
	h.sql("INSERT INTO internet_outages VALUES (?,?)", dic.Unix()-600, dic.Unix()+600) // starts in November
	h.sql("INSERT INTO port_samples VALUES ('X1',?,60,8000000,0,0,0)", h.Today.Unix()-100)
	ms, err := h.Months(background)
	if err != nil || len(ms) != 2 || ms[0].Month != "2026-12" || ms[0].Complete || !ms[1].Complete || !ms[1].Since.Equal(nov) {
		t.Fatalf("%+v %v", ms, err)
	}
	r, err := h.Monthly(background, ms[1], nothing, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Days) != 30 || r.Days[0].Date != "2026-11-01" || *r.Days[0].Availability != 100 || *r.Days[2].NoInternet != 30 || r.Days[0].DownloadGb != nil || *r.Days[10].DownloadGb != 86.4 {
		t.Errorf("%+v", r.Days[:3])
	}
	if r.OutagesTotal != 2 || r.Outages[0].Minutes != 30 || r.Internet.NoInternet != 40 || r.Internet.ByProvider != 40 || r.Internet.InHome != 0 {
		t.Errorf("%+v %+v", r.Outages, r.Internet)
	}
	if *r.Download != 1728 || r.Upload != nil || *r.KWh != 36 {
		t.Error(*r.Download, r.Upload, *r.KWh)
	}
	keyName := func(c Coverage) string { return c.Texts["reason"].Key }
	if r.CInternet.Pct != 100 || r.CInternet.Reason != nil || keyName(r.CUsage) != "report.coverage.before" || r.CUsage.Pct != 66 {
		t.Errorf("%+v %+v", r.CInternet, r.CUsage)
	}
	if keyName(r.CPorts) != "report.coverage.pruned" {
		t.Errorf("%+v", r.CPorts)
	}
	r, err = h.Monthly(background, ms[0], nothing, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Days) != 31 || r.Days[25].Availability != nil || keyName(r.CInternet) != "report.coverage.in_progress" || keyName(r.CKWh) != "report.coverage.nothing" || r.KWh != nil {
		t.Errorf("%+v %+v", r.CInternet, r.CKWh)
	}
	if len(r.Ports) != 1 || r.Ports[0].GB != 0.06 || r.OutagesTotal != 0 {
		t.Errorf("%+v", r.Ports)
	}
}

// port samples: one per day from since to until days ago, each worth a whole day.
func (h *history) port(p string, since, until int, errors int) {
	for d := since; d <= until; d++ {
		h.sql("INSERT INTO port_samples VALUES (?,?,86400,1000,1000,?,0)", p, h.Today.Unix()-int64(d)*86400-43200, errors)
	}
}

func search(l []Trend, what, port string) *Trend {
	i := slices.IndexFunc(l, func(t Trend) bool { return t.What == what && t.Port != nil && *t.Port == port })
	if i < 0 {
		return nil
	}
	return &l[i]
}

func TestTrendsOfPorts(t *testing.T) {
	h := withHistory(t)
	var ps []reading.Port
	for _, p := range []string{"X1", "X2", "X3", "X4", "X5"} {
		ps = append(ps, reading.Port{Port: p, State: "up", Mbps: 100, Description: "d" + p})
	}
	h.port("X1", 0, 2, 900)
	h.port("X1", 3, 29, 1)
	h.port("X2", 0, 6, 0) // it got fixed
	h.port("X2", 7, 29, 500)
	h.port("X3", 0, 29, 3) // steady
	h.port("X4", 0, 12, 0) // little history
	n := func(s string) *string { return &s }
	h.sql("INSERT INTO events VALUES (?,'speed','X1',?,?)", h.Today.Unix()-6*86400, n("1000"), n("100"))
	h.sql("INSERT INTO events VALUES (?,'mac_moved','00:00:5e:00:53:e1','X9','X1')", h.Today.Unix()-86400)
	hour := func(d int) time.Time { return h.Today.AddDate(0, 0, -d).UTC() }
	good, bad := "par 1-2 ok (10 m) · par 3-6 ok (10 m)", "par 1-2 ok (10 m) · par 3-6 open a 4 m"
	l, sin, err := h.Trends(background, ps, map[string]string{"X1": "e1"}, []Test{{"X1", good, hour(5)}, {"X1", bad, hour(1)}, {"X2", bad, hour(3)}, {"X3", good, hour(3)}, {"X3", "par 1-2 no se puede medir · par 3-6 bien", hour(1)}}, []DoneIn{{"X1", h.Today.Unix() - 100}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ what, port, verdict string }{{what: "errors", port: "X1", verdict: "degrades"}, {what: "errors", port: "X2", verdict: "improvement"}, {what: "errors", port: "X3", verdict: "stable"}, {what: "discards", port: "X1", verdict: "stable"}, {what: "speed", port: "X1", verdict: "degrades"}, {what: "speed", port: "X3", verdict: "stable"}, {what: "cable", port: "X1", verdict: "degrades"}, {what: "cable", port: "X3", verdict: "stable"}} {
		x := search(l, c.what, c.port)
		if x == nil || x.Verdict != c.verdict || x.Texts["reason"].Key == "" || x.Texts["rule"].Key == "" {
			t.Errorf("%v %+v", c, x)
		}
	}
	x := search(l, "errors", "X1")
	if x.Trust != "high" || x.Since == nil || !x.Since.Equal(hour(3)) || len(x.CanBe) != 3 || x.Texts["possible.2"].Key != "trend.maybe.action" || *x.Device != "e1" || x.Review == nil {
		t.Errorf("%+v", x)
	}
	if v := search(l, "speed", "X1"); len(v.Changes) != 1 || *v.Before.Value != 1000 || *v.Now.Value != 100 {
		t.Errorf("%+v", v)
	}
	if l[0].Verdict != "degrades" {
		t.Error("what degrades goes first")
	}
	lacking := map[string]int{}
	for _, s := range sin {
		lacking[s.What+" "+*s.Port] = s.Missing
	}
	if lacking["errors X4"] != 8 || lacking["cable X2"] != 1 || search(l, "errors", "X4") != nil {
		t.Error(lacking)
	}
	if fmt.Sprint(search(l, "errors", "X5")) != "<nil>" || lacking["errors X5"] != 0 {
		t.Error("no opinion on a port with nobody on it")
	}
}

func TestTrendOfSignal(t *testing.T) {
	h := withHistory(t)
	mac := "00:00:5e:00:53:e5"
	for d := range 30 {
		rssi, ap := -50, "Norte"
		if d < 7 {
			rssi, ap = -63, "Sur"
		}
		f := h.Today.Unix() - int64(d)*86400
		h.sql("INSERT INTO samples VALUES (?,?,?,?,'r','5 GHz',36,?,30,300,'')", mac, f-80000, f-100, ap, rssi)
	}
	l, sin, err := h.Trends(background, nil, nil, nil, nil)
	if err != nil || len(l) != 1 || len(sin) != 0 {
		t.Fatalf("%+v %+v %v", l, sin, err)
	}
	if x := l[0]; x.Verdict != "degrades" || *x.Before.Value != -50 || *x.Now.Value != -63 || x.Object.Object != "client" || len(x.CanBe) != 1 || x.Texts["possible.0"].Key != "trend.maybe.ap" || x.Trust != "high" || x.Series == nil {
		t.Errorf("%+v", x)
	}
}

func TestOutagesOfDevices(t *testing.T) {
	h := withHistory(t)
	ini := time.Date(2026, 12, 1, 0, 0, 0, 0, h.Timezone)
	m := Month{Month: "2026-12", Ini: ini.Unix(), End: ini.AddDate(0, 1, 0).Unix(), Since: ini}
	e := func(min int, typ, object string, de, a any) {
		h.sql("INSERT INTO events VALUES (?,?,?,?,?)", ini.Unix()+int64(min)*60, typ, object, de, a)
	}
	mac := "00:00:5e:00:53:e5"
	e(10, "disconnected", mac, "Norte", nil)
	e(25, "connected", mac, nil, "Norte")
	e(30, "port", "X1", "up", "down")
	e(40, "port", "X1", "down", "up")
	e(50, "port", "X2", "up", "down") // nobody on it
	id := h.Inv.Current()[0].ID
	l, err := h.devicesOutages(background, m, map[string]string{"X1": id})
	if err != nil || len(l) != 1 || l[0].Outages != 2 || l[0].Minutes != 25 {
		t.Errorf("%+v %v", l, err)
	}
}

// What was not measured does not come out as 0 or as 100.
func TestReportNotInvents(t *testing.T) {
	h := withHistory(t)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, h.Timezone)
	h.hours("net.internet", 1, nov.AddDate(0, 0, 10), nov.AddDate(0, 1, 0))
	c := nov.Add(50 * time.Hour) // imported: that day nothing was measured here
	h.sql("INSERT INTO internet_outages VALUES (?,?)", c.Unix(), c.Unix()+1800)
	h.hours("sw.cpu", 10, nov.AddDate(0, 0, 25), nov.AddDate(0, 1, 0))
	ms, err := h.Months(background)
	if err != nil {
		t.Fatal(err)
	}
	r, err := h.Monthly(background, ms[0], nothing, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := r.Days[2]; d.Availability != nil || d.NoInternet != nil {
		t.Errorf("%v %v", *d.Availability, *d.NoInternet)
	}
	if r.Internet.Minutes != 20*24*60 || r.Provider || !r.Measured {
		t.Errorf("%+v", r.Internet)
	}
	if r.CInternet.Pct != 66 || r.CEvents.Pct != 16 { // the switch is only known from the 26th
		t.Error(r.CInternet.Pct, r.CEvents.Pct)
	}
	// two distant samples are not a measured month
	dic := time.Date(2026, 12, 1, 0, 0, 0, 0, h.Timezone)
	h.sql("INSERT INTO port_samples VALUES ('X1',?,60,1,0,0,0), ('X1',?,60,1,0,0,0)", dic.Unix()+60, h.Today.Unix()-60)
	h.hours("net.internet", 1, dic, h.Today)
	if ms, err = h.Months(background); err != nil {
		t.Fatal(err)
	}
	if r, err = h.Monthly(background, ms[0], nothing, nil); err != nil || r.CPorts.Pct != 0 || r.CPorts.Since == nil {
		t.Errorf("%+v %v", r.CPorts, err)
	}
}

// B13: what was not measured (collector stopped, no reading) is not «away»: it is not a band. Only what was measured without the device.
func TestPresenceWithGaps(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	hr := func(x float64) int64 { return now - int64(x*3600) }
	tel := "00:00:5e:00:53:31"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO samples VALUES (?,?,?,'Norte','home','5',36,-50,30,400,'192.0.2.31')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), now}} { // the collector stopped in between
		h.sql("INSERT INTO metrics VALUES ('ap.Norte.clients',?,?,3)", m[0], m[1])
	}
	e := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000031", Name: "Tel", Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000031", MAC: &tel}}}
	l, err := h.PresenceTimeline(background, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var outside []Band
	for _, f := range l {
		if !f.InHome {
			outside = append(outside, f)
			if f.Until > hr(3.5)+series.EveryReading && f.Since < hr(2.5) {
				t.Errorf("away without measuring: %+v", f)
			}
		}
	}
	if len(outside) != 2 || outside[0].Since != hr(4) || outside[1].Until != hr(2) {
		t.Fatalf("what was measured is away: %+v", l)
	}
}

// B13: power reports its gaps; they are not zeros.
func TestPowerWithGaps(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	h.sql("INSERT INTO metrics VALUES ('sw.poe_w',?,?,40)", now-10*3600, now-6*3600)
	h.sql("INSERT INTO metrics VALUES ('sw.poe_w',?,?,40)", now-2*3600, now)
	_, _, _, gaps, err := h.Power(background, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 2 || gaps[1] != [2]int64{now - 6*3600 + series.EveryReading, now - 2*3600} || gaps[0][1] != now-10*3600 {
		t.Fatalf("%v", gaps)
	}
}

// Minor: a snapshot of a moment without a nearby switch reading does not make up ports «up» with their Mbps.
func TestSnapshotWithoutReadingNotInvents(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	p := []reading.Port{{Port: "Gi0/9", State: "up", Mbps: 1000}}
	_, _, exits, err := h.Snapshot(background, now-3*3600, p)
	if err != nil || len(exits) != 0 {
		t.Fatalf("%+v %v", exits, err)
	}
	h.sql("INSERT INTO port_samples VALUES ('Gi0/9',?,60,8000,8000,0,0)", now-3*3600)
	if _, _, exits, err = h.Snapshot(background, now-3*3600, p); err != nil || len(exits) != 1 || exits[0].Mbps != 1000 {
		t.Fatalf("with a reading it does: %+v %v", exits, err)
	}
}

// If the tracked-MAC limit was reached in the last 24 h, Health says so.
func TestHealthWarnsLimitOfMacs(t *testing.T) {
	h := withHistory(t)
	l, err := h.Health(background, nil, nil, nil, nil)
	if err != nil || slices.ContainsFunc(l, func(x Finding) bool { return x.Rule == "mac_limit" }) {
		t.Fatal("no limit, no warning", l, err)
	}
	h.S.Inventoried(func(string) bool { return false })
	for i := range 2049 {
		h.S.Switch(h.Today.Unix()-100+int64(i%2), []reading.Port{{Port: "Gi0/5", State: "up", MACs: []reading.MACPort{{MAC: fmt.Sprintf("00:00:5e:00:%02x:%02x", i/256, i%256)}}}}, "Gi0/3", func(string) bool { return false })
	}
	if l, err = h.Health(background, nil, nil, nil, nil); err != nil || !slices.ContainsFunc(l, func(x Finding) bool { return x.Rule == "mac_limit" }) {
		t.Fatal("did not warn about the limit", l, err)
	}
}

// A Wi-Fi device has a gap when the EWC or the APs did not measure, even if the switch did.
func TestPresenceWifiWithDownEwc(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	hr := func(x float64) int64 { return now - int64(x*3600) }
	tel := "00:00:5e:00:53:32"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO samples VALUES (?,?,?,'Norte','home','5',36,-50,30,400,'192.0.2.32')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), now}} { // the EWC did not answer in between
		h.sql("INSERT INTO metrics VALUES ('ap.Norte.clients',?,?,3)", m[0], m[1])
	}
	h.sql("INSERT INTO metrics VALUES ('sw.cpu',?,?,5)", hr(6), now) // the switch, fine the whole time
	e := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000032", Name: "Tel", Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000032", MAC: &tel}}}
	l, err := h.PresenceTimeline(background, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range l {
		if !f.InHome && f.Until > hr(3.5)+series.EveryReading && f.Since < hr(2.5) {
			t.Fatalf("away without Wi-Fi measuring: %+v", l)
		}
	}
}

// A cable-only device has a gap when its switch did not measure, even if Wi-Fi did.
func TestPresenceCableWithSwitchWithoutMeasure(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	hr := func(x float64) int64 { return now - int64(x*3600) }
	pc := "00:00:5e:00:53:33"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO cable_samples VALUES (?,?,?,'Gi0/3')", pc, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), now}} { // the switch did not answer in between
		h.sql("INSERT INTO metrics VALUES ('sw.poe_w',?,?,40)", m[0], m[1])
	}
	h.sql("INSERT INTO metrics VALUES ('ap.Norte.clients',?,?,3)", hr(6), now) // Wi-Fi, fine the whole time
	e := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000033", Name: "PC", Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000033", MAC: &pc}}}
	l, err := h.PresenceTimeline(background, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var outside int
	for _, f := range l {
		if !f.InHome {
			outside++
			if f.Until > hr(3.5)+series.EveryReading && f.Since < hr(2.5) {
				t.Fatalf("away without the switch measuring: %+v", l)
			}
		}
	}
	if outside == 0 {
		t.Fatalf("what was measured is away: %+v", l)
	}
}

// The presence timeline of someone on the TP-Link uses the TP-Link's gaps (tplink.measured), not the controller's; and its floor
// is unknown.
func TestPresenceWithGapsOfTplink(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	hr := func(x float64) int64 { return now - int64(x*3600) }
	tel := "00:00:5e:00:53:32"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO samples VALUES (?,?,?,'TP-Link','home','5',0,-100,0,72,'192.0.2.32')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), now}} { // the TP-Link was not read in between; the controller, never
		h.sql("INSERT INTO metrics VALUES ('tplink.measured',?,?,1)", m[0], m[1])
	}
	h.sql("INSERT INTO metrics VALUES ('ap.Norte.clients',?,?,3)", hr(6), hr(4.5)) // the controller stopped measuring: not a TP-Link gap
	e := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000032", Name: "Lap", Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000032", MAC: &tel}}}
	l, err := h.PresenceTimeline(background, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var outside []Band
	for _, f := range l {
		if !f.InHome {
			outside = append(outside, f)
		} else if f.Floor != nil { // 0.1: the TP-Link's floor is unknown
			t.Errorf("floor: %+v", f)
		}
	}
	if len(outside) != 2 || outside[0].Since != hr(4) || outside[1].Until != hr(2) {
		t.Fatalf("%+v", l)
	}
}

// In TP-Link segments the grace is its rate (17 min): moving from 5 to 2.4 GHz between two rounds is not «away».
func TestPresenceTplinkWithItsRate(t *testing.T) {
	h := withHistory(t)
	now := h.Today.Unix()
	hr := func(x float64) int64 { return now - int64(x*3600) }
	tel := "00:00:5e:00:53:33"
	h.sql("INSERT INTO samples VALUES (?,?,?,'TP-Link','home','5',0,-100,0,72,'192.0.2.33')", tel, hr(3), hr(2))
	h.sql("INSERT INTO samples VALUES (?,?,?,'TP-Link','home','2.4',0,-100,0,72,'192.0.2.33')", tel, hr(2)+900, hr(1))
	h.sql("INSERT INTO metrics VALUES ('tplink.measured',?,?,1)", hr(4), now)
	e := &inventory.Device{ID: "0197a000-0000-7000-8000-000000000033", Name: "Tel", Interfaces: []inventory.Interface{{ID: "0197a000-0000-7000-9000-000000000033", MAC: &tel}}}
	l, err := h.PresenceTimeline(background, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range l {
		if !f.InHome && f.Since >= hr(2) && f.Until <= hr(2)+900 {
			t.Fatalf("away between two TP-Link rounds: %+v", l)
		}
	}
}
