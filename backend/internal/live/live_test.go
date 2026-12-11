package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
func id(n int) string  { return fmt.Sprintf("0197a000-0000-7000-8000-%012d", n) }

type bench struct {
	t    *testing.T
	v    *LiveHub
	s    *series.Series
	now  time.Time
	av   []string
	open func() *LiveHub
}

func f(v float64) *float64 { return &v }

var f64 = f

func newer(t *testing.T) *bench {
	t.Helper()
	x := &bench{t: t, now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return x.now }
	d := t.TempDir()
	o, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Open(ctx, filepath.Join(d, "s.db"), migrations.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { o.Close(); b.Close() })
	inv, err := inventory.Open(ctx, o, auditlog.New(o, "", clock), clock, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	var eq []*inventory.Device
	n := 0
	adds := func(name, typ, watch, rule, ip string, turnsoff, quality bool) *inventory.Device {
		n++
		m := mac(n)
		e := &inventory.Device{ID: id(n), Name: name, Type: typ, Icon: typ, Stage: inventory.InUse, Monitoring: inventory.Monitoring{Type: watch, PurposeToTurnsoff: turnsoff, Quality: quality},
			Interfaces: []inventory.Interface{{ID: id(100 + n), MAC: &m, IPMode: "dhcp"}}}
		if rule != "" {
			e.NetworkRole.Rule = &rule
		}
		if ip != "" {
			e.Interfaces[0].IPMode, e.Interfaces[0].ExpectedIP = "fixed", &ip
		}
		eq = append(eq, e)
		return e
	}
	adds("Simple", "tv", "ping", "", "192.0.2.1", false, false)           // 1
	adds("Apagable", "tv", "ping", "", "192.0.2.2", true, false)          // 2
	adds("Calidad", "modem", "ping", "", "192.0.2.3", false, true)        // 3
	adds("Switch", "switch", "ping", "switch", "192.0.2.4", false, false) // 4
	k := 1
	adds("Cámara", "dvr", "source", "cameras", "192.0.2.5", false, false).Streams = []inventory.Stream{{Type: "dahua", Channel: &k, Secret: "set"}, {Type: "dahua", Channel: func() *int { k := 2; return &k }()}} // 5
	adds("PC", "computer", "source", "computer", "", false, false)                                                                                                                                                 // 6
	adds("HP", "printer", "ping", "printer", "192.0.2.7", false, false)                                                                                                                                            // 7
	adds("Pi", "server", "none", "fixed", "", false, false)                                                                                                                                                        // 8
	adds("Internet", "internet", "source", "internet", "", false, false)                                                                                                                                           // 9
	adds("Nada", "iot", "none", "", "", false, false)                                                                                                                                                              // 10
	adds("DHCP", "tv", "ping", "", "", false, false)                                                                                                                                                               // 11
	e := adds("EWC", "controller", "ping", "", "192.0.2.12", false, false)                                                                                                                                         // 12
	e.NetworkRole.SyslogSender = true
	adds("Lazo", "tv", "ping", "", "127.0.0.1", false, false) // 13: it never monitors itself
	if err := inv.Import(ctx, inventory.Actor{}, inventory.Import{Devices: eq, Network: inventory.Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: inventory.Diagram{ID: "main"}}); err != nil {
		t.Fatal(err)
	}
	if x.s, err = series.Open(ctx, b, clock, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	x.open = func() *LiveHub {
		v, err := New(ctx, x.s, inv.Snapshot, clock, slog.New(slog.DiscardHandler), Notices{
			State:   func(e, s string, _ time.Time) { x.av = append(x.av, "state "+e[len(e)-2:]+" "+s) },
			Traffic: func(time.Time, []reading.Port) { x.av = append(x.av, "traffic") }, Network: func(e series.Event) { x.av = append(x.av, e.Type) },
			Change: func(q string) { x.av = append(x.av, "change "+q) }, Source: func(y Source) { x.av = append(x.av, "source "+y.ID+" "+y.State) }})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x.v = x.open()
	return x
}

func (x *bench) batch(source string, d any, e string) (reading.Orders, error) {
	j, _ := json.Marshal(d)
	if e != "" {
		j = nil
	}
	return x.v.Receive(ctx, reading.Batch{Source: source, When: x.now, EveryS: 60, Data: j, Error: e})
}

func (x *bench) sends(source string, d any) reading.Orders {
	x.t.Helper()
	o, err := x.batch(source, d, "")
	if err != nil {
		x.t.Fatal(source, err)
	}
	return o
}

func (x *bench) es(n int, w string) {
	x.t.Helper()
	if e, _ := x.v.State(id(n)); e != w {
		x.t.Errorf("device %d: %s, expected %s", n, e, w)
	}
}

func probe(n int, ok bool, ms, loss float64) reading.Probe {
	s := reading.Probe{Device: id(n), OK: ok, LossPct: loss}
	if ok {
		s.LatencyMs = f(ms)
	}
	return s
}

func TestStates(t *testing.T) {
	x := newer(t)
	for n := range 10 {
		if n+1 != 8 {
			x.es(n+1, "unknown") // without data, it does not invent that it went down
		}
	}
	x.sends(reading.Probes, []reading.Probe{probe(1, true, 1, 0), probe(2, false, 0, 100), probe(3, true, 200, 0), probe(4, true, 1, 0), probe(7, true, 1, 0)})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(20), Temperature: f(50)})
	x.sends(reading.Printer, reading.PrinterData{State: "list"})
	x.sends(reading.Cameras, []reading.CameraData{{Stream: id(5) + "-1", OK: true}, {Stream: id(5) + "-2"}})
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f(1), Read: x.now})
	x.sends(reading.Internet, reading.InternetData{Online: true, Modem: true, LatencyMs: f(10), LossPct: f(0)})
	for n, w := range map[int]string{1: "ok", 2: "warning", 3: "warning", 4: "ok", 5: "warning", 6: "ok", 7: "ok", 8: "ok", 9: "ok", 10: "unknown"} {
		x.es(n, w)
	}
	x.sends(reading.Probes, []reading.Probe{probe(1, false, 0, 100), probe(3, true, 5, 33), probe(4, true, 1, 0), probe(7, false, 0, 100)})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(90)})
	x.sends(reading.Cameras, []reading.CameraData{})
	x.sends(reading.Internet, reading.InternetData{Modem: true})
	for n, w := range map[int]string{1: "down", 3: "warning", 4: "warning", 5: "down", 7: "warning", 9: "down"} {
		x.es(n, w)
	}
	x.sends(reading.Probes, []reading.Probe{probe(4, false, 0, 100)})
	x.es(4, "down")
	x.now = x.now.Add(11 * time.Minute)
	x.v.Watch()
	x.es(1, "unknown") // probes stopped arriving: it is no longer known
	x.es(6, "unknown") // and nobody listens to the PC anymore
	for range 11 {
		x.sends(reading.PC, reading.PCData{MAC: mac(6)})
		x.now = x.now.Add(time.Minute)
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6)})
	x.es(6, "down")
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	v := x.open() // the state and its «since» survive a restart
	if e, d := v.State(id(6)); e != "down" || d == nil || !d.Equal(x.now) {
		t.Fatal(e, d)
	}
}

// After restarting with the PC off: once the wait is over it is down, or warning if it is turned off on purpose. With nobody listening, it is unknown.
func TestOffComputerSinceStart(t *testing.T) {
	x := newer(t)
	quiet := reading.PCData{MAC: mac(6)}
	for range 9 {
		x.sends(reading.PC, quiet)
		x.es(6, "unknown")
		x.now = x.now.Add(time.Minute)
	}
	x.now = x.now.Add(2 * time.Minute)
	x.sends(reading.PC, quiet)
	x.es(6, "down")
	if _, there := x.v.Snapshot().PC(x.v.inv().Device(id(6))); there {
		t.Error("there is no data to show")
	}
	e := x.v.inv().Device(id(6))
	f, fu := x.v.Snapshot(), map[string]Source{reading.PC: {State: "ok"}}
	tolerated, alone := *e, *e
	tolerated.Monitoring.PurposeToTurnsoff = true
	alone.Monitoring.Type = "none"
	if n := stateOf(&tolerated, f, fu, x.now); n != "warning" {
		t.Error("turned off on purpose:", n)
	}
	if n := stateOf(&alone, f, fu, x.now); n != "unknown" {
		t.Error("not monitored:", n)
	}
	if n := stateOf(e, f, map[string]Source{reading.PC: {State: "down"}}, x.now); n != "unknown" {
		t.Error("nobody listens:", n)
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.es(6, "ok")
	x.sends(reading.PC, quiet)
	if d, there := x.v.Snapshot().PC(e); !there || d.CPU == nil {
		t.Error("going quiet for a while does not erase the last thing it said")
	}
	x.es(6, "ok")
}

// Added in the interface (no rule) and monitored by its source: its state comes from what it reports. With ping, from the ping.
func TestComputerWithoutRuleHasState(t *testing.T) {
	x := newer(t)
	e := *x.v.inv().Device(id(6))
	e.NetworkRole.Rule = nil
	fu := map[string]Source{reading.PC: {State: "ok"}, reading.Probes: {State: "ok"}}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	es := func(what, w string) {
		t.Helper()
		if n := stateOf(&e, x.v.Snapshot(), fu, x.now); n != w {
			t.Errorf("%s: %s, expected %s", what, n, w)
		}
	}
	es("reported", "ok")
	x.now = x.now.Add(11 * time.Minute)
	es("went quiet", "down")
	e.Monitoring.Type = "ping"
	x.sends(reading.Probes, []reading.Probe{probe(6, true, 1, 0)})
	es("by ping", "ok")
	other := "online"
	e.Monitoring.Type, e.NetworkRole.Rule = "source", &other
	es("with another rule", "unknown")
}

// The PC talks, goes quiet and the broker is lost too: with nobody listening it is unknown, and when it returns the clock starts over.
func TestComputerAndDownBroker(t *testing.T) {
	x := newer(t)
	quiet := reading.PCData{MAC: mac(6)}
	pass := func(n int, silence bool) {
		for range n {
			x.now = x.now.Add(time.Minute)
			if silence {
				x.sends(reading.PC, quiet)
			} else {
				x.v.Watch()
			}
		}
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.es(6, "ok")
	pass(11, true)
	x.es(6, "down") // it was talking, is listened to and is silent
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	pass(20, false)
	x.es(6, "unknown") // the one that went down is the broker
	pass(1, true)
	x.es(6, "unknown") // the broker is back: the wait is not over yet
	pass(9, true)
	x.es(6, "unknown")
	pass(2, true)
	x.es(6, "down")
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.es(6, "ok")
}

// Silent since 12:00 and the broker down for 8 hours: time without listening does not count as silence.
func TestSilenceAccountOnlyListening(t *testing.T) {
	for what, cut := range map[string]func(*bench){
		"no batches":     func(x *bench) { x.now = x.now.Add(8 * time.Hour) },
		"with its error": func(x *bench) { x.now = x.now.Add(2 * time.Minute); x.batch(reading.PC, nil, "no connection") },
	} {
		x := newer(t)
		quiet := reading.PCData{MAC: mac(6)}
		for range 9 {
			x.sends(reading.PC, quiet)
			x.now = x.now.Add(time.Minute)
		}
		cut(x)
		for k := range 11 {
			x.now = x.now.Add(time.Minute)
			x.sends(reading.PC, quiet)
			if e, _ := x.v.State(id(6)); e != "unknown" {
				t.Fatalf("%s, minute %d: %s", what, k, e)
			}
		}
		x.now = x.now.Add(time.Minute)
		x.sends(reading.PC, quiet)
		x.es(6, "down")
	}
}

// Not monitored is never down, even if it talked before.
func TestComputerWithoutWatch(t *testing.T) {
	x := newer(t)
	e := *x.v.inv().Device(id(6))
	e.Monitoring.Type = "none"
	x.sends(reading.PC, reading.PCData{MAC: mac(6), Read: x.now})
	x.now = x.now.Add(time.Hour)
	if n := stateOf(&e, x.v.Snapshot(), map[string]Source{reading.PC: {State: "ok"}}, x.now); n != "unknown" {
		t.Error(n)
	}
}

// It talks, but cannot be understood: it is alive, and the source says what is wrong.
func TestUnreadableComputer(t *testing.T) {
	x := newer(t)
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	for range 30 {
		x.now = x.now.Add(time.Minute)
		j, _ := json.Marshal(reading.PCData{MAC: mac(6), Read: x.now})
		if _, err := x.v.Receive(ctx, reading.Batch{Source: reading.PC, When: x.now, EveryS: 60, Data: j, Error: "unreadable state"}); err != nil {
			t.Fatal(err)
		}
	}
	x.es(6, "ok")
	if y := x.v.Sources()[0]; y.State != "warning" || y.Error == nil || *y.Error != "unreadable state" {
		t.Errorf("%+v", y)
	}
	if d, _ := x.v.Snapshot().PC(x.v.inv().Device(id(6))); d.CPU != nil || !d.Read.Equal(x.now) {
		t.Errorf("%+v", d)
	}
}

// The outgoing port changes on every attempt: it is not new news.
func TestSourceNotRepeatsByPort(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	x.av = nil
	for _, e := range []string{"read tcp 192.0.2.9:41234->192.0.2.1:1883: i/o timeout", "read tcp 192.0.2.9:55001->192.0.2.1:1883: i/o timeout", "read udp [2001:db8::9]:5000->[2001:db8::1]:53: i/o timeout", "read udp [2001:db8::9]:5001->[2001:db8::1]:53: i/o timeout"} {
		x.batch(reading.Host, nil, e)
	}
	n := 0
	for _, a := range x.av {
		if strings.HasPrefix(a, "source host") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d notices", n)
	}
	if y := x.v.Sources()[0]; *y.Error != "read udp [2001:db8::1]:53: i/o timeout" {
		t.Error(*y.Error)
	}
}

// The percentage remembers 10 min; the state, only the recent part.
func TestInternetRecoversSoon(t *testing.T) {
	x := newer(t)
	for _, p := range []struct {
		ten, ya float64
		w       string
	}{{ten: 0, ya: 0, w: "ok"}, {ten: 10, ya: 33.3, w: "warning"}, {ten: 10, ya: 0, w: "ok"}, {ten: 3.3, ya: 11.1, w: "ok"}, {ten: 6.7, ya: 11.1, w: "warning"}} {
		x.sends(reading.Internet, map[string]any{"online": true, "modem": true, "latencyMs": 10, "lossPct": p.ten, "recentLossPct": p.ya})
		x.es(9, p.w)
	}
}

func TestVoltageOfHost(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	if slices.Contains(x.s.Keys(), "host.undervoltage") {
		t.Error("what could not be read is not a zero")
	}
	x.sends(reading.Host, reading.HostData{Undervoltage: new(true)})
	if l, err := x.s.Metric(ctx, "host.undervoltage", x.now.Unix()-10, x.now.Unix()+10); err != nil || len(l) != 1 || l[0].V != 1 {
		t.Error(l, err)
	}
}

func TestSources(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	if _, err := x.batch(reading.Switch, nil, "SNMP: no answer"); err != nil {
		t.Fatal(err)
	}
	state := func() (r []string) {
		for _, y := range x.v.Sources() {
			r = append(r, y.ID+" "+y.State)
		}
		return
	}
	if e := state(); !slices.Equal(e, []string{"host ok", "switch down"}) {
		t.Fatal(e)
	}
	if x.v.Snapshot().Switch != nil {
		t.Fatal("an error is not an empty reading")
	}
	x.now = x.now.Add(4 * time.Minute)
	x.batch(reading.Host, nil, "failed")
	if e := state(); e[0] != "host warning" {
		t.Fatal(e)
	}
	x.now = x.now.Add(10 * time.Minute)
	if e := state(); e[0] != "host down" {
		t.Fatal(e)
	}
}

// Whoever watches the page learns why it fails, even if the state stays the same.
func TestSourceWarnsIfChangesError(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	notices := func() (n int) {
		for _, a := range x.av {
			if strings.HasPrefix(a, "source host") {
				n++
			}
		}
		return
	}
	for i, p := range []struct {
		error string
		n     int
	}{{error: "no connection", n: 1}, {error: "no connection", n: 2}, {error: "rejected", n: 3}, {error: "rejected", n: 3}} {
		if _, err := x.batch(reading.Host, nil, p.error); err != nil {
			t.Fatal(err)
		}
		if n := notices(); n != p.n {
			t.Errorf("step %d (%s): %d notices, expected %d", i, p.error, n, p.n)
		}
	}
}

func TestInvalidRejects(t *testing.T) {
	x := newer(t)
	for i, l := range []reading.Batch{{Source: "otra", When: x.now}, {Source: reading.Host, When: x.now.Add(time.Hour)}, {Source: reading.Host, When: x.now.Add(-3 * time.Hour)},
		{Source: reading.Host, When: x.now, Data: []byte(`{"deMas":1}`)}, {Source: reading.Host, When: x.now, Data: []byte(`x`)}, {Source: reading.Host, When: x.now},
		{Source: reading.WiFi, When: x.now, Data: []byte(`{"clients":[{"mac":"x","ap":"N"}],"aps":[]}`)}} {
		if _, err := x.v.Receive(ctx, l); fault.From(err) == nil || fault.From(err).HTTP != 400 {
			t.Error(i, err)
		}
	}
}

func TestOrders(t *testing.T) {
	x := newer(t)
	x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(11), IP: "192.0.2.111", AP: "N"}, {MAC: mac(1), IP: "192.0.2.99", AP: "N"}}})
	x.v.Live(true)
	o := x.sends(reading.Host, reading.HostData{})
	ip := map[string]string{}
	for _, y := range o.Targets {
		ip[y.Device] = y.IP
	}
	if ip[id(11)] != "192.0.2.111" || ip[id(1)] != "192.0.2.1" || ip[id(2)] != "192.0.2.2" {
		t.Fatal("without a fixed IP it is monitored where it is now; with one, at the expected one", ip)
	}
	if _, there := ip[id(13)]; there || len(ip) != 7 || !o.Live {
		t.Fatal(ip)
	}
	if len(o.Senders) != 1 || o.Senders[0] != (reading.Sender{IP: "192.0.2.12", Name: "ewc"}) {
		t.Fatal(o.Senders)
	}
	if len(o.Cameras) != 2 || o.Cameras[1].Stream != id(5)+"-2" || o.Cameras[1].Channel != 2 {
		t.Fatal(o.Cameras)
	}
	if o.Cameras[0].NoSecret || !o.Cameras[1].NoSecret { // Without the password set, the collector does not use the stored one
		t.Fatal("noSecret:", o.Cameras)
	}
}

func TestOutagesOfInternet(t *testing.T) {
	x := newer(t)
	step := func(en, modem bool) {
		x.sends(reading.Internet, reading.InternetData{Online: en, Modem: modem})
		x.now = x.now.Add(time.Minute)
	}
	step(true, true)
	step(false, true)
	if x.v.OutageInProgress() == nil {
		t.Fatal("one is in progress")
	}
	step(false, true)
	step(false, true)
	step(true, true)
	step(false, false) // not even the modem: it is not the provider's
	step(true, true)
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	c, err := x.s.Outages(ctx, 0)
	if err != nil || len(c) != 1 || c[0].End-c[0].Start != 180 || x.v.OutageInProgress() != nil {
		t.Fatal(c, err)
	}
	step(false, true) // one bad reading and then hours without a collector: not an outage of hours
	x.now = x.now.Add(5 * time.Hour)
	if x.v.OutageInProgress() != nil {
		t.Fatal("it stopped being measured: unknown")
	}
	step(true, true)
	for range 60 {
		step(false, true)
	}
	x.s.Empty(ctx, true)
	x.v = x.open() // the core restarts in the middle of an outage
	for range 59 {
		step(false, true)
	}
	step(true, true)
	x.s.Empty(ctx, true)
	if c, _ = x.s.Outages(ctx, 0); len(c) != 2 || c[0].End-c[0].Start != 119*60 {
		t.Fatal(c)
	}
}

func TestMetricsAndNotices(t *testing.T) {
	x := newer(t)
	n := func(v int64) *int64 { return &v }
	u := 40
	x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), AP: "N"}}, APs: []reading.AP{{Name: "N", Radios: []reading.Radio{{Band: "5 GHz", On: true, ChannelUse: &u}, {Band: "2.4 GHz"}}}}})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(1), Ports: []reading.Port{{Port: "Gi0/9", State: "up", InBps: n(1), OutBps: n(2), Seconds: 60, PoE: &reading.PoE{State: "delivering", Watts: f(9)}}}})
	x.sends(reading.Usage, reading.UsageData{DownloadBps: 1})
	x.sends(reading.Speed, reading.SpeedData{DownloadMbps: 1})
	x.sends(reading.Probes, []reading.Probe{probe(3, true, 5, 0), {Device: "delete", OK: true}})
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f(1), RAM: f(2), Read: x.now})
	k := x.s.Keys()
	for _, w := range []string{"ap.N.clients", "ap.N.5.channel_utilization", "sw.cpu", "sw.Gi0/9.poe_used_w", "sw.Gi0/9.in", "net.usage_download", "net.download", "eq." + id(3) + ".latency", "pc." + id(6) + ".cpu"} {
		if !slices.Contains(k, w) {
			t.Error("missing", w)
		}
	}
	for _, w := range []string{"traffic", "new", "connected", "change internet", "change summary", "source ewc ok", "state 03 ok"} {
		if !slices.Contains(x.av, w) {
			t.Error("did not notify", w, x.av)
		}
	}
}

// With two IPs on the same MAC (or an old one) the expected one is monitored; being seen only on another is a warning, never down.
func TestExpectedIpSends(t *testing.T) {
	x := newer(t)
	sw := func(port bool, ips ...string) map[string]any {
		d := map[string]any{"vlans": []int{}, "ports": []any{}, "arp": map[string]string{mac(1): ips[len(ips)-1]}}
		if port {
			d["ports"] = []reading.Port{{Port: "Gi0/1", N: 1, State: "up", MACs: []reading.MACPort{{MAC: mac(1), IP: ips[len(ips)-1]}}}}
		}
		if len(ips) > 1 {
			d["ips"] = map[string][]string{mac(1): ips}
		}
		return d
	}
	watches := func(what string, o reading.Orders) {
		t.Helper()
		for _, y := range o.Targets {
			if y.Device == id(1) && y.IP != "192.0.2.1" {
				t.Error(what, y.IP)
			}
		}
	}
	watches("only the other is seen", x.sends(reading.Switch, sw(true, "192.0.2.155")))
	x.sends(reading.Probes, []reading.Probe{{Device: id(1)}})
	x.es(1, "warning")
	x.sends(reading.Switch, sw(false, "192.0.2.155")) // the ARP table remembers hours: it does not prove it is there
	x.es(1, "down")
	watches("has both", x.sends(reading.Switch, sw(true, "192.0.2.1", "192.0.2.155")))
	if f := x.v.Snapshot(); f.Switch.ARP[mac(1)] != "192.0.2.1" || f.Switch.Ports[0].MACs[0].IP != "192.0.2.1" {
		t.Error(f.Switch.ARP, f.Switch.Ports)
	}
	x.es(1, "down") // it is on its own and does not answer
	x.sends(reading.Probes, []reading.Probe{{Device: id(1), OK: true}})
	x.es(1, "ok")
}

// The one made up without DHCP, a multicast one and one from another network are nobody's IP, nor do they overwrite the good one.
func TestIpImpossible(t *testing.T) {
	x := newer(t)
	e := x.v.inv().Device(id(11))
	con := func(ip string) string {
		x.now = x.now.Add(time.Minute)
		x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(11), IP: ip, AP: "Norte"}}})
		return x.v.IPOf(e)
	}
	for _, ip := range []string{"192.0.2.69", "169.254.81.24", "224.0.0.5", "198.51.100.7", "0.0.0.0", "fe80::1", ""} {
		if r := con(ip); r != "192.0.2.69" {
			t.Error(ip, r)
		}
	}
	x.sends(reading.Switch, map[string]any{"vlans": []int{}, "ports": []any{}, "arp": map[string]string{mac(11): "169.254.81.24"}})
	if r := x.v.IPOf(e); r != "192.0.2.69" || x.s.SeenAll()[mac(11)].IP != "192.0.2.69" {
		t.Error("ARP", r)
	}
}

func TestSpeedSurvivesToARestart(t *testing.T) {
	x := newer(t)
	if x.v.Snapshot().Speed != nil {
		t.Fatal()
	}
	x.sends(reading.Speed, reading.SpeedData{DownloadMbps: 300, UploadMbps: 90})
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if f := x.open().Snapshot(); f.Speed == nil || f.Speed.DownloadMbps != 300 || f.Speed.UploadMbps != 90 || !f.SpeedIn.Equal(x.now) {
		t.Fatalf("%+v %v", f.Speed, f.SpeedIn)
	}
}

// An isolated failure does not change the source's color; two in a row, or a partial reading, do.
func TestAIsolatedFailedNotIsWarning(t *testing.T) {
	x := newer(t)
	es := func(what, w string) {
		t.Helper()
		for _, f := range x.v.Sources() {
			if f.ID == reading.Usage && f.State != w {
				t.Errorf("%s: %s", what, f.State)
			}
		}
	}
	failure := func() { x.now = x.now.Add(time.Minute); x.batch(reading.Usage, nil, "EOF") }
	failure()
	es("never read", "down")
	x.sends(reading.Usage, reading.UsageData{})
	failure()
	es("once", "ok")
	failure()
	es("two in a row", "warning")
	x.now = x.now.Add(time.Minute)
	x.sends(reading.Usage, reading.UsageData{})
	es("recovered", "ok")
	j, _ := json.Marshal(reading.UsageData{})
	x.v.Receive(ctx, reading.Batch{Source: reading.Usage, When: x.now, EveryS: 60, Data: j, Error: "partial"})
	es("partial", "warning")
	x.sends(reading.Usage, reading.UsageData{})
	x.v.Receive(ctx, reading.Batch{Source: reading.Usage, When: x.now, EveryS: 4 * 3600, Error: "EOF"})
	es("the next one is hours away", "warning")
	x.sends(reading.Bambu, reading.BambuData{})
	x.batch(reading.Bambu, nil, "rejected")
	if y := x.v.Sources()[0]; y.ID != reading.Bambu || y.State != "warning" || y.Error == nil {
		t.Errorf("does not repeat it: %+v", y)
	}
}

// Audit 0.3: a neighbor network's name is whatever someone else broadcasts: it arrives without control characters and at most 32
// bytes (an SSID's limit) before it is stored or shown.
func TestSsidCleanNeighbor(t *testing.T) {
	x := newer(t)
	x.sends(reading.Neighbors, []reading.Neighbor{{MAC: mac(50), SSID: "red\n\x1b[2Jajena" + strings.Repeat("x", 40), RSSI: -60, AP: "Norte", Band: "2.4 GHz", Channel: 6}})
	v := x.v.Snapshot().Neighbors
	if len(v) != 1 || strings.ContainsAny(v[0].SSID, "\n\x1b") || len(v[0].SSID) > 32 || !strings.HasPrefix(v[0].SSID, "red[2Jajena") {
		t.Fatalf("%+v", v)
	}
}

// Audit 0.3: the computers' maps were never emptied: a MAC that stops publishing (the block changed, the computer is gone) stayed
// forever. After a day without saying anything, it leaves.
func TestPcsThatAlreadyNotTalkLeave(t *testing.T) {
	x := newer(t)
	x.sends(reading.PC, reading.PCData{MAC: mac(60), CPU: new(1.0), Read: x.now})
	x.now = x.now.Add(25 * time.Hour)
	x.sends(reading.PC, reading.PCData{MAC: mac(61), CPU: new(2.0), Read: x.now})
	f := x.v.Snapshot()
	if _, there := f.PCs[mac(60)]; there || len(f.PCs) != 1 {
		t.Fatalf("%+v", f.PCs)
	}
	if _, there := f.ListenPCs[mac(60)]; there {
		t.Fatalf("%+v", f.ListenPCs)
	}
}
