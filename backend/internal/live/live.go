// Package live receives what the collector reads: it keeps the latest snapshot, feeds the history, works out each device's state and notifies.
package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

const (
	lead       = 2 * time.Minute // a batch from the future is a clock set wrong
	lag        = 2 * time.Hour   // the oldest accepted after a core outage
	late       = 3               // missed readings to go from ok to warning, and twice that to down
	maxLoss    = 5               // %
	maxLatency = 150             // ms
	cpuMax     = 80              // % of the switch
	tempMax    = 70              // °C of the switch
	gapOutage  = 300             // s without readings: the outage ends at the last one that saw it
	minOutage  = 60              // s without internet to count as an outage
	pcQuiet    = 10 * time.Minute
)

// Snapshot is the latest known about everything. It is never modified: each batch makes a new one.
type Snapshot struct {
	Switch        *reading.SwitchData
	ReadSwitch    time.Time
	Others        map[string]OtherSwitch // the other switches by key; the main one is Switch
	WiFi          *reading.WiFiData
	ReadWiFi      time.Time
	Neighbors     []reading.Neighbor
	ReadNeighbors time.Time
	Internet      *reading.InternetData
	Speed         *reading.SpeedData
	SpeedIn       time.Time
	Usage         *reading.UsageData
	PCs           map[string]reading.PCData
	ListenPCs     map[string]time.Time         // since when each one has been listened to without a break
	Agents        map[string]reading.AgentData // by device, for those with a credential; zero Read: it has said nothing
	AgentsSince   time.Time                    // since when the agents have been listened to without a break
	Printer       *reading.PrinterData
	OKPrinter     bool
	Bambu         *reading.BambuData
	Syslog        *reading.SyslogData // what the receiver reports (when it met a CONFIG_I)
	Tplink        *reading.TplinkData // the TP-Link's clients
	TplinkRead    time.Time
	TplinkPort    string    // the switch port it hangs from, inferred; empty: unknown
	TplinkMAC     string    // the TP-Link's own MAC it was inferred from: the TP-Link itself is not «via TP-Link»
	TplinkSince   time.Time // since when the inference holds: what was stored before is not relabelled
	Host          *reading.HostData
	Names         map[string]string // 0.1: MAC → the name the device gave itself (mDNS), from the discoverer's last round
	SeenNetwork   netip.Prefix      // 0.2: the subnet the discoverer reports (the last usable one); with no imported network, the home's
	SeenGateway   netip.Addr        // 0.2: its default gateway; with no devices to monitor, probes measures it
	GatewayProbe  *reading.Probe    // 0.2: the last probes measurement of it; nil if not measured
	Cameras       map[string]reading.CameraData
	Probes        map[string]reading.Probe
	Controllers   map[string]Controller // 0.4: routers and controllers, by connector
}

// Controller reading of a router or controller connector.
type Controller struct {
	Data reading.NetworkData
	Read time.Time
}

// PC of a device, by any of its MACs.
func (f Snapshot) PC(e *inventory.Device) (reading.PCData, bool) {
	for _, m := range e.MACs() {
		if d, there := f.PCs[m]; there {
			return d, true
		}
	}
	return reading.PCData{}, false
}

// Agent of a device: the last thing it said.
func (f Snapshot) Agent(e *inventory.Device) (reading.AgentData, bool) {
	d, there := f.Agents[e.ID]
	return d, there && !d.Read.IsZero()
}

func (f Snapshot) listen(e *inventory.Device) (time.Time, bool) {
	for _, m := range e.MACs() {
		if t, there := f.ListenPCs[m]; there {
			return t, true
		}
	}
	return time.Time{}, false
}

// Clients is the Wi-Fi clients now.
func (f Snapshot) Clients() []reading.Client {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.Clients
}

// APs now.
func (f Snapshot) APs() []reading.AP {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.APs
}

// OtherSwitch is the latest reading of a switch that is not the main one.
type OtherSwitch struct {
	Data *reading.SwitchData
	Read time.Time
}

// FromSwitch is the latest reading of a switch by its key; nil if it has never been read.
func (f Snapshot) FromSwitch(keyName string) (*reading.SwitchData, time.Time) {
	if keyName == reading.Main {
		return f.Switch, f.ReadSwitch
	}
	o := f.Others[keyName]
	return o.Data, o.Read
}

// Ports of the switch now.
func (f Snapshot) Ports() []reading.Port {
	if f.Switch == nil {
		return nil
	}
	return f.Switch.Ports
}

// Source is the state of a collector module.
type Source struct {
	ID       string
	State    string // ok | warning | down
	LastGood *time.Time
	Error    *string
	EveryS   int
	Note     string // 0.2: text key of something worth knowing about a healthy source (source.probes.*, source.syslog.*)
	DataNote []any  // its data, as key/value pairs

	failures int  // consecutive failed readings
	partial  bool // the last one brought data and an error
}

// Notices go out on the live stream.
type Notices struct {
	State   func(device, state string, since time.Time)
	Traffic func(when time.Time, ports []reading.Port)
	// TrafficOf is another switch's traffic; nil: nobody wants it.
	TrafficOf func(keyName string, when time.Time, ports []reading.Port)
	Network   func(series.Event)
	Change    func(what string) // summary, internet, bambu: the home page is recalculated
	Source    func(Source)
	Version   func([]reading.Version) // nil: nobody wants them
}

// LiveHub is the core's in-memory state.
type LiveHub struct {
	s       *series.Series
	inv     func() *inventory.Snapshot
	now     func() time.Time
	log     *slog.Logger
	notices Notices

	mu       sync.RWMutex
	snapshot Snapshot
	sources  map[string]Source
	states   map[string]series.State
	outage   *series.Outage // internet outage in progress: End is the last reading that saw it
	live     bool

	Agents func() []reading.OrderAgent // those with a credential; set before receiving batches
}

// New, with the stored states.
func New(ctx context.Context, s *series.Series, inv func() *inventory.Snapshot, now func() time.Time, log *slog.Logger, a Notices) (*LiveHub, error) {
	e, err := s.States(ctx)
	if err != nil {
		return nil, err
	}
	v := &LiveHub{s: s, inv: inv, now: now, log: log, notices: a, sources: map[string]Source{}, states: e,
		snapshot: Snapshot{PCs: map[string]reading.PCData{}, ListenPCs: map[string]time.Time{}, Cameras: map[string]reading.CameraData{}, Probes: map[string]reading.Probe{}}}
	if v.snapshot.Speed, v.snapshot.SpeedIn, err = lastSpeed(ctx, s, now()); err != nil {
		return nil, err
	}
	l, err := s.Outages(ctx, now().Unix()-series.LengthDays*series.Day)
	if len(l) > 0 { // if it was ongoing when the core stopped, the next reading continues it
		v.outage = &l[0]
	}
	return v, err
}

// lastSpeed stored (the imported one too): it is measured every few hours and a restart does not forget it.
func lastSpeed(ctx context.Context, s *series.Series, now time.Time) (*reading.SpeedData, time.Time, error) {
	var t [2]series.Segment
	for i, k := range []string{"net.download", "net.upload"} {
		l, err := s.Metric(ctx, k, now.Unix()-series.RawDays*series.Day, now.Unix()+1)
		if err != nil || len(l) == 0 {
			return nil, time.Time{}, err
		}
		t[i] = l[len(l)-1]
	}
	return &reading.SpeedData{DownloadMbps: t[0].V, UploadMbps: t[1].V}, time.Unix(t[0].Until, 0).UTC(), nil
}

// Snapshot of now.
func (v *LiveHub) Snapshot() Snapshot { v.mu.RLock(); defer v.mu.RUnlock(); return v.snapshot }

const (
	tplinkMeasured = 17 * time.Minute // the TP-Link round (15 min) plus a margin: older, it no longer says who is there
	currentWifi    = 3 * time.Minute  // the controller's (every minute): older, it no longer says who is there
)

// fromTplink: the TP-Link's Wi-Fi clients (not the wired ones) as history clients, without those the controller sees in
// its current reading: whoever both see belongs to the controller.
func fromTplink(x reading.TplinkData, f Snapshot, now time.Time) []reading.Client {
	r := []reading.Client{}
	for _, c := range x.Clients {
		if y, es := c.Client(now); es && !inEWC(f, c.MAC, now) {
			r = append(r, y)
		}
	}
	return r
}

func inEWC(f Snapshot, mac string, now time.Time) bool {
	return f.WiFi != nil && now.Sub(f.ReadWiFi) <= currentWifi && slices.ContainsFunc(f.WiFi.Clients, func(c reading.Client) bool { return c.MAC == mac })
}

// inOtherController: an earlier controller in reading.Controllers sees mac on its Wi-Fi now. The same client reported by two
// controllers belongs to the first one, so the two rounds don't flip it between APs on every batch (audit 0.4, C10).
func inOtherController(f Snapshot, source, mac string, now time.Time) bool {
	for _, id := range reading.Controllers {
		if id == source {
			return false
		}
		c, there := f.Controllers[id]
		if there && now.Sub(c.Read) <= currentWifi && slices.ContainsFunc(c.Data.Clients, func(x reading.NetClient) bool {
			return x.MAC == mac && x.Wired != nil && !*x.Wired && x.AP != nil
		}) {
			return true
		}
	}
	return false
}

// otherControllerAP: another controller whose fresh reading has mac on its Wi-Fi, and the AP.
func otherControllerAP(f Snapshot, source, mac string, now time.Time) (string, string) {
	for _, id := range reading.Controllers {
		c, there := f.Controllers[id]
		if id == source || !there || now.Sub(c.Read) > currentWifi {
			continue
		}
		for _, x := range c.Data.Clients {
			if x.MAC == mac && x.Wired != nil && !*x.Wired && x.AP != nil {
				return id, *x.AP
			}
		}
	}
	return "", ""
}

// ForgetController: a router or controller connector was removed: its last reading is not current any more (verification 0.4, VK6).
func (v *LiveHub) ForgetController(id string) {
	v.set(func(f *Snapshot) {
		if _, there := f.Controllers[id]; there {
			f.Controllers = maps.Clone(f.Controllers)
			delete(f.Controllers, id)
		}
	})
}

func inTplink(f Snapshot, mac string, now time.Time) bool {
	return f.Tplink != nil && now.Sub(f.TplinkRead) <= tplinkMeasured && slices.ContainsFunc(f.Tplink.Clients, func(c reading.TplinkClient) bool { return c.MAC == mac && !c.Wired })
}

// TplinkPort is the main switch port the TP-Link hangs from; empty if unknown.
func (v *LiveHub) TplinkPort() string { return v.Snapshot().TplinkPort }

// tplinkIn infers the TP-Link's port again from what is in f; if it changed, it holds from when.
func tplinkIn(f *Snapshot, inv *inventory.Snapshot, when time.Time) {
	p, m := inferTplink(f.Switch, f.Tplink, inv)
	if p != f.TplinkPort || m != f.TplinkMAC {
		f.TplinkPort, f.TplinkMAC, f.TplinkSince = p, m, when
	}
}

// inferTplink: the edge port (no CDP neighbor) where the switch sees the MAC of a current inventory device with the TP-Link's
// IP (its fixed IP, or the one ARP gives it), and that MAC; if it cannot be inferred, the configured one. No TP-Link reading, nothing.
func inferTplink(sw *reading.SwitchData, tp *reading.TplinkData, inv *inventory.Snapshot) (port, mac string) {
	if tp == nil || tp.IP == "" {
		return "", ""
	}
	var macs []string
	if inv != nil {
		for _, e := range inv.Devices {
			if e.Stage == inventory.Retired {
				continue
			}
			for _, i := range e.Interfaces {
				if i.MAC != nil && (i.ExpectedIP != nil && *i.ExpectedIP == tp.IP || sw != nil && sw.ARP[*i.MAC] == tp.IP) {
					macs = append(macs, *i.MAC)
				}
			}
		}
	}
	if sw != nil {
		for _, p := range sw.Ports {
			if p.Neighbor != nil {
				continue
			}
			for _, x := range p.MACs {
				if slices.Contains(macs, x.MAC) {
					return p.Port, x.MAC
				}
			}
		}
	}
	if tp.Port != "" && len(macs) > 0 { // the configured one: its MAC, if the inventory knows it, so the TP-Link itself is not «via TP-Link»
		return tp.Port, macs[0]
	}
	return tp.Port, ""
}

// Live: someone is watching.
func (v *LiveHub) Live(si bool) { v.mu.Lock(); v.live = si; v.mu.Unlock() }

// State of a device; unknown if there is nothing to tell.
func (v *LiveHub) State(device string) (string, *time.Time) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	e, there := v.states[device]
	if !there {
		return "unknown", nil
	}
	t := time.Unix(e.Since, 0).UTC()
	return e.State, &t
}

// Sources by name. One that stopped sending shows by itself.
func (v *LiveHub) Sources() []Source {
	v.mu.RLock()
	defer v.mu.RUnlock()
	r := []Source{}
	for _, k := range slices.Sorted(maps.Keys(v.sources)) {
		r = append(r, v.age(v.sources[k]))
	}
	return r
}

// continuous sources say once that they went down (or were rejected) and do not repeat it every interval.
var continuous = []string{reading.Bambu, reading.PC, reading.Syslog, reading.Agents}

func every(s int) time.Duration { return time.Duration(max(s, 30)) * time.Second }

func (v *LiveHub) age(f Source) Source {
	if f.ID == reading.Tplink && f.Error != nil { // Another open session, or ours not yet expired, is a warning; the 2 h lockout and a wrong password, down
		switch *f.Error {
		case reading.TplinkBusy, reading.TplinkOwnSession:
			f.State = "warning"
			return f
		case reading.TplinkBlocked, reading.TplinkPassword, reading.TplinkRejection:
			f.State = "down"
			return f
		}
	}
	if f.LastGood == nil {
		f.State = "down"
		return f
	}
	c := every(f.EveryS)
	switch d := v.now().Sub(*f.LastGood); {
	case d > 2*late*c+time.Minute:
		f.State = "down"
	case d > late*c, f.Error != nil && (f.partial || f.failures > 1 || c > 10*time.Minute || slices.Contains(continuous, f.ID)): // a single failure waits for the next one, if it is soon
		f.State = "warning"
	default:
		f.State, f.Error = "ok", nil // a one-off failure is not news; it stayed in the log
	}
	return f
}

func read[T any](l reading.Batch) (T, error) {
	var x T
	d := json.NewDecoder(bytes.NewReader(l.Data))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		return x, fault.Invalid("data", "Unreadable data from %s", l.Source)
	}
	return x, nil
}

// Receive a batch. What is invalid is rejected with 400 and the collector does not repeat it.
func (v *LiveHub) Receive(ctx context.Context, l reading.Batch) (reading.Orders, error) {
	if _, sw := reading.SwitchKey(l.Source); !sw && !slices.Contains([]string{reading.WiFi, reading.Neighbors, reading.Probes, reading.Internet, reading.Speed, reading.Usage, reading.PC,
		reading.Printer, reading.Host, reading.ObservedSet, reading.Cameras, reading.Syslog, reading.Bambu, reading.Agents, reading.Tplink}, l.Source) &&
		!slices.Contains(reading.Controllers, l.Source) {
		return reading.Orders{}, fault.Invalid("source", "Unknown source")
	}
	if d := v.now().Sub(l.When); d < -lead || d > lag {
		return reading.Orders{}, fault.Invalid("hour", "Batch out of time")
	}
	v.followListen(l)
	if l.WithData() {
		if err := v.apply(l); err != nil {
			return reading.Orders{}, err
		}
	}
	v.recordSource(l)
	v.Watch()
	return v.orders(), ctx.Err()
}

// outPort «192.0.2.9:41234->» of network errors: it changes on every attempt and says nothing.
var outPort = regexp.MustCompile(`\S+:\d+->`)

func (v *LiveHub) recordSource(l reading.Batch) {
	v.mu.Lock()
	before := v.age(v.sources[l.Source])
	f := v.sources[l.Source]
	f.ID, f.EveryS, f.Error = l.Source, l.EveryS, nil
	if l.Error != "" {
		e := []rune(outPort.ReplaceAllString(l.Error, ""))
		t := string(e[:min(len(e), 300)]) // a pinned certificate's fingerprint fits (audit 0.4, C12)
		f.Error = &t
	}
	f.failures++
	if f.partial = l.WithData(); f.partial {
		t := l.When.UTC()
		f.LastGood, f.failures = &t, 0
	}
	v.sources[l.Source] = f
	after := v.age(f)
	v.mu.Unlock()
	if before.ID == "" || before.State != after.State || text(before.Error) != text(after.Error) {
		v.notices.Source(after)
	}
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func one(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (v *LiveHub) set(f func(*Snapshot)) { v.mu.Lock(); f(&v.snapshot); v.mu.Unlock() }

func (v *LiveHub) versions(l []reading.Version) {
	if v.notices.Version != nil && len(l) > 0 {
		v.notices.Version(l)
	}
}

func (v *LiveHub) apply(l reading.Batch) error {
	ts := l.When.Unix()
	var m map[string]float64
	var err error
	if c, sw := reading.SwitchKey(l.Source); sw && c != reading.Main {
		m, err = v.applyOtherSwitch(c, l, ts)
	}
	switch l.Source {
	case reading.Switch:
		m, err = v.applySwitch(l, ts)
	case reading.WiFi:
		m, err = v.applyWiFi(l, ts)
	case reading.ObservedSet:
		var x reading.ObservedData
		if x, err = read[reading.ObservedData](l); err == nil {
			for _, e := range v.s.Discovered(ts, x.Devices) {
				v.notices.Network(e)
			}
			n := map[string]string{}
			for _, o := range x.Devices {
				if o.Name != "" && reading.ValidMAC(o.MAC) {
					n[o.MAC] = o.Name
				}
			}
			network, e := netip.ParsePrefix(x.Network)
			serves := e == nil && network.Addr().Is4() && network.Bits() >= 16 && network.Bits() <= 30
			gateway, e := netip.ParseAddr(x.Gateway)
			v.set(func(f *Snapshot) {
				f.Names = n
				if serves {
					f.SeenNetwork = network.Masked()
				}
				if e == nil && reading.DeviceIP(x.Gateway) {
					f.SeenGateway = gateway
				}
			})
		}
	case reading.Neighbors:
		var x []reading.Neighbor
		if x, err = read[[]reading.Neighbor](l); err == nil {
			for i := range x { // someone else's broadcast name (audit 0.3)
				x[i].SSID = cleanSsid(x[i].SSID)
			}
			v.set(func(f *Snapshot) { f.Neighbors, f.ReadNeighbors = x, l.When })
		}
	case reading.Probes:
		m, err = v.applyProbes(l)
	case reading.Internet:
		m, err = v.applyInternet(l, ts)
	case reading.Speed:
		var x reading.SpeedData
		if x, err = read[reading.SpeedData](l); err == nil {
			v.set(func(f *Snapshot) { f.Speed, f.SpeedIn = &x, l.When })
			m = map[string]float64{"net.download": x.DownloadMbps, "net.upload": x.UploadMbps}
			defer v.notices.Change("internet")
		}
	case reading.Usage:
		var x reading.UsageData
		if x, err = read[reading.UsageData](l); err == nil {
			v.set(func(f *Snapshot) { f.Usage = &x })
			m = map[string]float64{"net.usage_download": x.DownloadBps, "net.usage_upload": x.UploadBps}
			defer v.notices.Change("internet")
		}
	case reading.PC:
		var x reading.PCData
		if x, err = read[reading.PCData](l); err == nil {
			m = v.applyPC(x)
		}
	case reading.Agents:
		var x []reading.AgentData
		if x, err = read[[]reading.AgentData](l); err == nil {
			m = v.applyAgents(x)
		}
	case reading.Printer:
		var x reading.PrinterData
		if x, err = read[reading.PrinterData](l); err == nil {
			defer v.versions(x.Versions)
			x.Versions = nil
			v.set(func(f *Snapshot) { f.Printer = &x })
		}
	case reading.Bambu:
		var x reading.BambuData
		if x, err = read[reading.BambuData](l); err == nil {
			v.set(func(f *Snapshot) { f.Bambu = &x })
			defer v.notices.Change("bambu")
		}
	case reading.Controllers[0], reading.Controllers[1], reading.Controllers[2], reading.Controllers[3], reading.Controllers[4], reading.Controllers[5], reading.Controllers[6]:
		var x reading.NetworkData
		if x, err = read[reading.NetworkData](l); err == nil {
			// a client with a bad MAC is dropped and counted, the others stay (audit 0.4, C9: one bad MAC lost the whole batch)
			x.Clients = slices.DeleteFunc(x.Clients, func(c reading.NetClient) bool {
				_, e := net.ParseMAC(c.MAC)
				bad := e != nil || len(c.MAC) != 17 || c.MAC != strings.ToLower(c.MAC)
				if bad {
					x.DroppedNoMac++
				}
				return bad
			})
			var seen []reading.Observed
			for _, c := range x.Clients { // to «On your network», as discovery's: by MAC, with its IP if it has one
				if c.LeaseOnly { // a DHCP lease is not the device being there now (audit 0.4, C6): it doesn't advance its last seen
					continue
				}
				o := reading.Observed{MAC: c.MAC}
				if c.IP != nil && reading.DeviceIP(*c.IP) {
					o.IP = *c.IP
				}
				seen = append(seen, o)
			}
			for _, e := range v.s.Discovered(ts, seen) {
				v.notices.Network(e)
			}
			var wifi []reading.Client // presence: its own Wi-Fi clients; one the EWC sees now is the EWC's
			f := v.Snapshot()
			for _, c := range x.Clients {
				if c.Wired == nil || *c.Wired || c.AP == nil || inEWC(f, c.MAC, l.When) || inOtherController(f, l.Source, c.MAC, l.When) {
					continue
				}
				y := reading.Client{MAC: c.MAC, AP: reading.ControllerAP(l.Source, *c.AP), RSSI: reading.NoSignal}
				if c.IP != nil {
					y.IP = *c.IP
				}
				if c.Band != nil {
					y.Band = *c.Band
				}
				if c.RSSI != nil {
					y.RSSI = *c.RSSI
				}
				wifi = append(wifi, y)
			}
			// one of its clients that left it and another controller now has: it roamed there, not «disconnected» then «connected»
			// (verification 0.4, VC3)
			for _, c := range f.Controllers[l.Source].Data.Clients {
				if c.Wired == nil || *c.Wired || c.AP == nil || slices.ContainsFunc(x.Clients, func(y reading.NetClient) bool { return y.MAC == c.MAC }) {
					continue
				}
				if id, ap := otherControllerAP(f, l.Source, c.MAC, l.When); id != "" {
					wifi = append(wifi, reading.Client{MAC: c.MAC, AP: reading.ControllerAP(id, ap), RSSI: reading.NoSignal})
				}
			}
			its := func(_, ap string) bool { return strings.HasPrefix(ap, l.Source+"/") }
			for _, e := range v.s.WiFiOf(ts, wifi, its) {
				v.notices.Network(e)
			}
			v.set(func(f *Snapshot) {
				if f.Controllers == nil {
					f.Controllers = map[string]Controller{}
				}
				f.Controllers[l.Source] = Controller{x, l.When}
			})
		}
	case reading.Tplink:
		var x reading.TplinkData
		if x, err = read[reading.TplinkData](l); err == nil {
			inv := v.inv()
			// Into the history, only its own (without those the controller sees now: there the controller wins), and it closes only its own
			for _, e := range v.s.WiFiOf(l.When.Unix(), fromTplink(x, v.Snapshot(), l.When), func(_, ap string) bool { return ap == reading.APTplink }) {
				v.notices.Network(e)
			}
			m = map[string]float64{"tplink.measured": 1} // when the TP-Link was measured: the rest is a gap for its clients
			v.set(func(f *Snapshot) { f.Tplink, f.TplinkRead = &x, l.When; tplinkIn(f, inv, l.When) })
		}
	case reading.Syslog:
		var x reading.SyslogData
		if x, err = read[reading.SyslogData](l); err == nil {
			v.set(func(f *Snapshot) { f.Syslog = &x })
			if x.Foreign+x.Dropped > 0 { // what wasn't stored is said (audit 0.3)
				v.notice(l.Source, "source.syslog.dropped", "foreign", x.Foreign, "dropped", x.Dropped)
			} else {
				v.notice(l.Source, "")
			}
		}
	case reading.Host:
		var x reading.HostData
		if x, err = read[reading.HostData](l); err == nil {
			defer v.versions(x.Versions)
			x.Versions = nil // they go separately: they are not part of this reading
			v.set(func(f *Snapshot) { f.Host = &x })
			m = map[string]float64{}
			if x.Temperature != nil {
				m["host.temperature"] = *x.Temperature
			}
			if x.Undervoltage != nil {
				m["host.undervoltage"] = one(*x.Undervoltage)
			}
		}
	case reading.Cameras:
		var x []reading.CameraData
		if x, err = read[[]reading.CameraData](l); err == nil {
			c := map[string]reading.CameraData{}
			var vs []reading.Version
			for _, k := range x {
				if k.Version != nil { // what it said over ONVIF: to the device record, not to the snapshot
					vs = append(vs, *k.Version)
					k.Version = nil
				}
				c[k.Stream] = k
			}
			v.set(func(f *Snapshot) { f.Cameras = c })
			v.versions(vs)
		}
	}
	if err != nil || len(m) == 0 {
		return err
	}
	if err := v.s.Metrics(ts, m); err != nil { // a programming error, not the batch's
		v.log.Error("metrics", "source", l.Source, "error", err)
	}
	return nil
}

func (v *LiveHub) applySwitch(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.SwitchData](l)
	if err != nil {
		return nil, err
	}
	chooseIPs(&d, v.inv())
	defer v.versions(d.Versions)
	d.Versions = nil
	consecutive := map[string]bool{}
	for _, e := range v.inv().Presence() {
		for _, m := range e.MACs() {
			consecutive[m] = true
		}
	}
	inv := v.inv()
	port, _ := inferTplink(&d, v.Snapshot().Tplink, inv)
	for _, e := range v.s.Switch(ts, d.Ports, port, func(m string) bool { return consecutive[m] }) { // 0.1: no fixed port; the inferred TP-Link one, if any
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) { f.Switch, f.ReadSwitch = &d, l.When; tplinkIn(f, inv, l.When) })
	v.notices.Traffic(l.When, d.Ports)
	m := map[string]float64{}
	for k, x := range map[string]*float64{"sw.temperature": d.Temperature, "sw.cpu": d.CPU, "sw.poe_w": d.PoEUsedW} {
		if x != nil {
			m[k] = *x
		}
	}
	for _, p := range d.Ports {
		if p.PoE != nil {
			if p.PoE.Watts != nil {
				m["sw."+p.Port+".poe_used_w"] = *p.PoE.Watts
			}
		}
	}
	return m, nil
}

// applyOtherSwitch: the same as the main one, with its ports stored as «<key> <port>» and metrics sw-<key>.…; no TP-Link
// port (presence belongs to the main one).
func (v *LiveHub) applyOtherSwitch(keyName string, l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.SwitchData](l)
	if err != nil {
		return nil, err
	}
	chooseIPs(&d, v.inv())
	defer v.versions(d.Versions)
	d.Versions = nil
	internal := make([]reading.Port, len(d.Ports))
	for i, p := range d.Ports {
		p.Port = reading.InternalPort(keyName, p.Port)
		internal[i] = p
	}
	for _, e := range v.s.Switch(ts, internal, "", func(string) bool { return false }) {
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) {
		f.Others = maps.Clone(f.Others)
		if f.Others == nil {
			f.Others = map[string]OtherSwitch{}
		}
		f.Others[keyName] = OtherSwitch{&d, l.When}
	})
	if v.notices.TrafficOf != nil {
		v.notices.TrafficOf(keyName, l.When, d.Ports)
	}
	pre := "sw-" + keyName + "."
	m := map[string]float64{}
	for k, x := range map[string]*float64{"temperature": d.Temperature, "cpu": d.CPU, "poe_w": d.PoEUsedW} {
		if x != nil {
			m[pre+k] = *x
		}
	}
	for _, p := range d.Ports {
		if p.PoE != nil && p.PoE.Watts != nil { // not known is not 0 W
			m[pre+p.Port+".poe_used_w"] = *p.PoE.Watts
		}
	}
	return m, nil
}

// chooseIPs: of the several IPs a MAC may have, the expected one wins if present; what is not the home's belongs to nobody.
func chooseIPs(d *reading.SwitchData, inv *inventory.Snapshot) {
	for m, ip := range d.ARP {
		l := d.IPs[m]
		if len(l) == 0 {
			l = []string{ip}
		}
		l = slices.DeleteFunc(slices.Clone(l), func(x string) bool { return !inv.FromHome(x) })
		delete(d.IPs, m)
		switch expected := inv.Expected(m); {
		case len(l) == 0:
			delete(d.ARP, m)
			continue
		case slices.Contains(l, expected):
			d.ARP[m] = expected
		case !slices.Contains(l, ip):
			d.ARP[m] = l[len(l)-1]
		}
	}
	for i := range d.Ports {
		for j := range d.Ports[i].MACs {
			x := &d.Ports[i].MACs[j]
			if x.IP != "" && !inv.FromHome(x.IP) {
				x.IP = ""
			}
			if ip := d.ARP[x.MAC]; ip != "" {
				x.IP = ip
			}
		}
	}
}

// OtherIP: it is on the network right now, but with a different IP from the expected one.
func (f Snapshot) OtherIP(e *inventory.Device) (other, must string) {
	for _, i := range e.Interfaces {
		if i.MAC == nil || i.ExpectedIP == nil {
			continue
		}
		for _, c := range f.Clients() {
			if c.MAC == *i.MAC && c.IP != "" && c.IP != *i.ExpectedIP {
				return c.IP, *i.ExpectedIP
			}
		}
		for _, p := range f.Ports() { // the ARP table remembers hours; the MAC table, minutes: only the latter says it is there
			for _, m := range p.MACs {
				if m.MAC == *i.MAC && m.IP != "" && m.IP != *i.ExpectedIP {
					return m.IP, *i.ExpectedIP
				}
			}
		}
	}
	return "", ""
}

func (v *LiveHub) applyWiFi(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.WiFiData](l)
	if err != nil {
		return nil, err
	}
	for _, c := range d.Clients {
		if !reading.ValidMAC(c.MAC) {
			return nil, fault.Invalid("data", "Invalid client")
		}
	}
	for i, inv := 0, v.inv(); i < len(d.Clients); i++ {
		if !inv.FromHome(d.Clients[i].IP) {
			d.Clients[i].IP = ""
		}
	}
	defer v.versions(d.Versions)
	d.Versions = nil
	f := v.Snapshot()
	// It closes only its own; whoever left the controller and is now seen by the TP-Link is carried over by the TP-Link round (no exit)
	its := func(mac, ap string) bool {
		return ap != reading.APTplink && !reading.FromController(ap) && !inTplink(f, mac, l.When)
	}
	for _, e := range v.s.WiFiOf(ts, d.Clients, its) {
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) { f.WiFi, f.ReadWiFi = &d, l.When })
	m := map[string]float64{}
	for _, a := range d.APs {
		n := 0
		for _, c := range d.Clients {
			if c.AP == a.Name {
				n++
			}
		}
		k := "ap." + strings.ReplaceAll(a.Name, ".", "-") // the dot separates the parts of the key
		m[k+".clients"] = float64(n)
		for _, r := range a.Radios {
			if r.On && r.ChannelUse != nil && r.Band != "?" {
				m[k+"."+strings.TrimSuffix(r.Band, " GHz")+".channel_utilization"] = float64(*r.ChannelUse)
			}
		}
	}
	return m, nil
}

func (v *LiveHub) applyProbes(l reading.Batch) (map[string]float64, error) {
	d, err := read[[]reading.Probe](l)
	if err != nil {
		return nil, err
	}
	s, m, inv := map[string]reading.Probe{}, map[string]float64{}, v.inv()
	switch {
	case len(d) == 0:
		v.notice(l.Source, "source.probes.nothing")
	case len(d) == 1 && d[0].Device == reading.GatewayProbe:
		v.notice(l.Source, "source.probes.gateway", "ip", v.Snapshot().SeenGateway.String())
	default:
		v.notice(l.Source, "")
	}
	var gateway *reading.Probe
	for _, x := range d {
		if x.Device == reading.GatewayProbe { // like one more target: its loss and its latency
			gateway = &x
			m["net.gateway.loss"] = x.LossPct
			if x.LatencyMs != nil {
				m["net.gateway.latency"] = *x.LatencyMs
			}
			continue
		}
		e := inv.Device(x.Device)
		if e == nil { // deleted while being monitored
			continue
		}
		s[x.Device] = x
		if e.Monitoring.Quality {
			m["eq."+x.Device+".loss"] = x.LossPct
			if x.LatencyMs != nil {
				m["eq."+x.Device+".latency"] = *x.LatencyMs
			}
		}
	}
	before := v.Snapshot().GatewayProbe
	v.set(func(f *Snapshot) { f.Probes, f.GatewayProbe = s, gateway })
	if (before == nil || before.OK) != (gateway == nil || gateway.OK) { // it went down or came back: the home page counts it as a down device
		defer v.notices.Change("summary")
	}
	return m, nil
}

func (v *LiveHub) applyInternet(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.InternetData](l)
	if err != nil {
		return nil, err
	}
	provider := !d.Online && d.Modem
	v.mu.Lock()
	v.snapshot.Internet = &d
	consecutive := v.outage != nil && ts-v.outage.End <= gapOutage // without readings in between, it is unknown whether it went on
	if provider && !consecutive {
		v.outage = &series.Outage{Start: ts, End: ts}
	} else if consecutive && ts > v.outage.End {
		c := series.Outage{Start: v.outage.Start, End: ts}
		if c.End-c.Start >= minOutage {
			v.s.SetOutage(c)
		}
		v.outage = &c
	}
	if !provider {
		v.outage = nil
	}
	v.mu.Unlock()
	m := map[string]float64{"net.internet": one(d.Online), "net.modem": one(d.Modem), "net.provider_outage": one(provider)}
	if d.LatencyMs != nil {
		m["net.latency"] = *d.LatencyMs
	}
	if d.LossPct != nil {
		m["net.loss"] = *d.LossPct
	}
	v.notices.Change("internet")
	return m, nil
}

// followListen cuts the silence count if the PC source was not heard: time without listening is nobody's silence.
func (v *LiveHub) followListen(l reading.Batch) {
	if l.Source != reading.PC && l.Source != reading.Agents {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.sources[l.Source].LastGood
	if !l.WithData() || u != nil && l.When.Sub(*u) > late*every(l.EveryS) {
		if l.Source == reading.PC {
			v.snapshot.ListenPCs = map[string]time.Time{}
		} else {
			v.snapshot.AgentsSince = time.Time{}
		}
	}
}

func (v *LiveHub) agentsList() map[string]reading.OrderAgent {
	r := map[string]reading.OrderAgent{}
	if v.Agents != nil {
		for _, o := range v.Agents() {
			r[o.User] = o
		}
	}
	return r
}

// ForgetAgent: when a device's credential is revoked or created, the last thing the previous agent said belongs to nobody.
func (v *LiveHub) ForgetAgent(device string) {
	v.set(func(f *Snapshot) {
		if _, there := f.Agents[device]; there {
			m := maps.Clone(f.Agents)
			delete(m, device)
			f.Agents = m
		}
	})
}

// applyAgents: only what users with a current credential send, put on the credential's device. CPU and RAM go to the chart like the PCs'.
func (v *LiveHub) applyAgents(l []reading.AgentData) map[string]float64 {
	who, before := v.agentsList(), v.Snapshot().Agents
	newer, m := map[string]reading.AgentData{}, map[string]float64{}
	var vers []reading.Version
	for _, d := range l {
		o, there := who[d.User]
		if !there {
			continue
		}
		eq := o.Device
		d.Device = eq
		if o.Pending || d.Read.Before(o.Since) { // it arrived before the current credential's ack: it may be from the revoked one
			d = reading.AgentData{User: d.User, Device: eq, Dropped: d.Dropped}
		}
		if a, there := before[eq]; there && !o.Pending && !a.Read.Before(o.Since) && !d.Read.After(a.Read) { // nothing new (e.g. the collector restarted): the last one stays, with its count
			a.Dropped = d.Dropped
			newer[eq] = a
			continue
		}
		newer[eq] = d
		if d.Read.IsZero() {
			continue
		}
		if d.CPU != nil {
			m["pc."+eq+".cpu"] = *d.CPU
		}
		if d.RAM != nil {
			m["pc."+eq+".ram"] = *d.RAM
		}
		if d.SO != "" {
			vers = append(vers, reading.Version{SO: d.SO, Source: reading.ByAgent, Read: d.Read, Device: eq})
		}
	}
	v.set(func(f *Snapshot) {
		f.Agents = newer
		if f.AgentsSince.IsZero() {
			f.AgentsSince = v.now()
		}
	})
	v.versions(vers)
	return m
}

// pcForgotten: after this long without publishing, a computer leaves the live maps.
const pcForgotten = 24 * time.Hour

func (v *LiveHub) applyPC(x reading.PCData) map[string]float64 {
	v.set(func(f *Snapshot) {
		if _, there := f.ListenPCs[x.MAC]; !there {
			f.ListenPCs = maps.Clone(f.ListenPCs)
			f.ListenPCs[x.MAC] = v.now()
		}
	})
	if x.Read.IsZero() {
		return nil
	}
	v.set(func(f *Snapshot) {
		f.PCs, f.ListenPCs = maps.Clone(f.PCs), maps.Clone(f.ListenPCs)
		f.PCs[x.MAC] = x
		for m, d := range f.PCs { // one that hasn't said anything in a day leaves (audit 0.3: they stayed forever)
			if x.Read.Sub(d.Read) > pcForgotten {
				delete(f.PCs, m)
				delete(f.ListenPCs, m)
			}
		}
	})
	m := map[string]float64{}
	e := v.inv().FromMAC(x.MAC)
	if e == nil { // not in the inventory yet: nobody to put it on
		return nil
	}
	n := e.ID
	if x.CPU != nil {
		m["pc."+n+".cpu"] = *x.CPU
	}
	if x.RAM != nil {
		m["pc."+n+".ram"] = *x.RAM
	}
	return m
}

// Key is the metric key for a name: lowercase letters, digits and hyphens.
func Key(n string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		}
		return '-'
	}, n)
}

// OutageInProgress of the internet; nil if there is none or it stopped being measured.
func (v *LiveHub) OutageInProgress() *series.Outage {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.outage == nil || v.now().Unix()-v.outage.End > gapOutage {
		return nil
	}
	c := *v.outage
	return &c
}

// IPOf is a device's IP: the expected one, or, without a fixed one, the one observed for its MAC. Being seen on another is a warning, not another address to monitor.
func (v *LiveHub) IPOf(e *inventory.Device) string {
	if ip := e.FixedIP(); ip != "" {
		return ip
	}
	f, seen := v.Snapshot(), v.s.SeenAll()
	for _, m := range e.MACs() {
		for _, c := range f.Clients() {
			if c.MAC == m && c.IP != "" {
				return c.IP
			}
		}
		if f.Switch != nil && f.Switch.ARP[m] != "" {
			return f.Switch.ARP[m]
		}
	}
	for _, m := range e.MACs() {
		if x := seen[m]; x.IP != "" {
			return x.IP
		}
	}
	return ""
}

func (v *LiveHub) orders() reading.Orders {
	v.mu.RLock()
	live := v.live
	v.mu.RUnlock()
	o := reading.Orders{Live: live, Targets: []reading.Target{}, Senders: []reading.Sender{}, Cameras: []reading.Camera{}}
	if v.Agents != nil {
		o.Agents = v.Agents()
	}
	f := v.Snapshot()
	several, hosts := len(f.Others) > 0, switchesHosts(f)
	for _, e := range v.inv().Current() {
		ip := v.IPOf(e)
		if a, err := netip.ParseAddr(ip); err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			continue
		}
		if t := e.Monitoring.Type; t == "ping" || t == "tcp" {
			x := reading.Target{Device: e.ID, IP: ip, Type: t}
			if e.Monitoring.Port != nil {
				x.Port = *e.Monitoring.Port
			}
			o.Targets = append(o.Targets, x)
		}
		if e.NetworkRole.SyslogSender {
			o.Senders = append(o.Senders, reading.Sender{IP: ip, Name: senderOf(e, several, hosts)})
		}
		for _, x := range e.Streams {
			c := reading.Camera{Device: e.ID, IP: ip, Type: x.Type, Stream: Stream(e, x), NoSecret: x.Secret != "set"}
			if x.Channel != nil {
				c.Channel = *x.Channel
			}
			if x.Path != nil { // onvif and rtsp
				c.Path = *x.Path
			}
			if x.Port != nil {
				c.Port = *x.Port
			}
			if x.Profile != nil {
				c.Profile = *x.Profile
			}
			o.Cameras = append(o.Cameras, c)
		}
	}
	if len(o.Targets) == 0 && f.SeenGateway.IsValid() { // 0.2: with no devices to monitor, the network's health is the default gateway
		o.Targets = append(o.Targets, reading.Target{Device: reading.GatewayProbe, IP: f.SeenGateway.String(), Type: "ping"})
	}
	return o
}

// switchesHosts: address of each switch read → its key.
func switchesHosts(f Snapshot) map[string]string {
	r := map[string]string{}
	if f.Switch != nil && f.Switch.Host != "" {
		r[f.Switch.Host] = reading.Main
	}
	for c, o := range f.Others {
		if o.Data != nil && o.Data.Host != "" {
			r[o.Data.Host] = c
		}
	}
	return r
}

// deviceKey: which switch an inventory device is. If only one is read, the main one (as always); if several are read, the one with
// its fixed IP; empty if none.
func deviceKey(e *inventory.Device, several bool, hosts map[string]string) string {
	if !several {
		return reading.Main
	}
	return hosts[e.FixedIP()]
}

// senderOf: the syslog folder; a switch's is its key («switch» for the main one, as always), or its name if it is not read.
func senderOf(e *inventory.Device, several bool, hosts map[string]string) string {
	if e.Type == "switch" {
		if c := deviceKey(e, several, hosts); c != "" {
			return c
		}
		return strings.Trim(Key(e.Name), "-")
	}
	return Sender(e)
}

// Sender is a device's syslog folder: «switch» and «ewc» stay as they always were.
func Sender(e *inventory.Device) string {
	switch e.Type {
	case "switch":
		return "switch"
	case "controller":
		return "ewc"
	}
	return strings.Trim(Key(e.Name), "-")
}

// Stream is the name of a video stream in go2rtc.
func Stream(e *inventory.Device, f inventory.Stream) string {
	if f.Channel != nil {
		return fmt.Sprintf("%s-%d", e.ID, *f.Channel)
	}
	return e.ID
}

// Watch recalculates each device's state and notifies the changes.
func (v *LiveHub) Watch() {
	inv := v.inv()
	f := v.Snapshot()
	sources := map[string]Source{}
	for _, x := range v.Sources() {
		sources[x.ID] = x
	}
	type change struct {
		id string
		e  series.State
	}
	var changes []change
	v.mu.Lock()
	for _, e := range inv.Current() {
		n := stateOf(e, f, sources, v.now())
		if a, there := v.states[e.ID]; !there && n == "unknown" || there && a.State == n {
			continue
		}
		x := series.State{State: n, Since: v.now().Unix()}
		v.states[e.ID] = x
		changes = append(changes, change{e.ID, x})
	}
	v.mu.Unlock()
	for _, c := range changes {
		v.s.SetState(c.id, c.e)
		v.notices.State(c.id, c.e.State, time.Unix(c.e.Since, 0).UTC())
	}
	if len(changes) > 0 {
		v.notices.Change("summary")
	}
}

func stateOf(e *inventory.Device, f Snapshot, sources map[string]Source, now time.Time) string {
	fresh := func(id string) bool { x, there := sources[id]; return there && x.State != "down" }
	off := "down"
	if e.Monitoring.PurposeToTurnsoff {
		off = "warning"
	}
	online := func() string {
		s, there := f.Probes[e.ID]
		switch {
		case !there || !fresh(reading.Probes):
			return "unknown"
		case !s.OK:
			if other, _ := f.OtherIP(e); other != "" {
				return "warning" // it is there, but not where it should be
			}
			return off
		case e.Monitoring.Quality && (s.LossPct > maxLoss || s.LatencyMs != nil && *s.LatencyMs > maxLatency):
			return "warning"
		}
		return "ok"
	}
	if _, has := f.Agents[e.ID]; has && e.Rule() == "online" && e.Monitoring.Type == "source" { // a server with an agent
		return agentState(e, f, fresh(reading.Agents), off, now)
	}
	switch e.Rule() {
	case "fixed":
		return "ok"
	case "internet":
		continues := f.Internet == nil || f.Internet.RecentLossPct == nil || *f.Internet.RecentLossPct > 0 // the percentage takes 10 min to forget an outage; the state, 3
		switch i := f.Internet; {
		case i == nil || !fresh(reading.Internet):
			return "unknown"
		case !i.Online:
			return "down"
		case i.LossPct != nil && *i.LossPct > maxLoss && continues || i.LatencyMs != nil && *i.LatencyMs > maxLatency:
			return "warning"
		}
		return "ok"
	case "switch":
		n := online()
		if n == "down" || n == "unknown" {
			return n
		}
		c := deviceKey(e, len(f.Others) > 0, switchesHosts(f)) // with several, the reading of its own
		if x, _ := f.FromSwitch(c); x == nil || sources[reading.SwitchSource(c)].State == "down" || x.CPU != nil && *x.CPU > cpuMax || x.Temperature != nil && *x.Temperature > tempMax {
			return "warning"
		}
		return n
	case "cameras":
		if !fresh(reading.Cameras) || len(e.Streams) == 0 {
			return "unknown"
		}
		bad := 0
		for _, x := range e.Streams {
			if !f.Cameras[Stream(e, x)].OK {
				bad++
			}
		}
		switch bad {
		case 0:
			return "ok"
		case len(e.Streams):
			return "down"
		}
		return "warning"
	case "computer":
		if n := agentState(e, f, fresh(reading.Agents), off, now); n != "unknown" {
			return n
		}
		x, there := f.PC(e)
		since, listen := f.listen(e)
		switch {
		case !fresh(reading.PC): // with nobody listening, it is unknown
			return "unknown"
		case there && now.Sub(x.Read) <= pcQuiet:
			if x.SSH != nil && !*x.SSH {
				return "warning"
			}
			return "ok"
		case listen && now.Sub(since) > pcQuiet && e.Monitoring.Type != "none":
			return off
		}
		return "unknown"
	case "printer": // never critical
		if n := online(); n != "ok" {
			if n == "unknown" {
				return n
			}
			return "warning"
		}
		if f.Printer == nil || sources[reading.Printer].State == "down" || f.Printer.State == "stopped" {
			return "warning"
		}
		return "ok"
	}
	if t := e.Monitoring.Type; t != "ping" && t != "tcp" {
		return "unknown"
	}
	return online()
}

// agentState: silent longer than pcQuiet while listening, off; a monitored service that is not running, warning.
func agentState(e *inventory.Device, f Snapshot, fresh bool, off string, now time.Time) string {
	d, has := f.Agents[e.ID]
	switch {
	case !has || !fresh:
		return "unknown"
	case !d.Read.IsZero() && now.Sub(d.Read) <= pcQuiet:
		for _, s := range d.Services {
			if !s.Active && slices.Contains(e.Token.Services, s.Name) {
				return "warning"
			}
		}
		return "ok"
	case !f.AgentsSince.IsZero() && now.Sub(f.AgentsSince) > pcQuiet && e.Monitoring.Type != "none":
		return off
	}
	return "unknown"
}

// Forget the state of devices that no longer exist.
func (v *LiveHub) Forget() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	inv := v.inv()
	if inv == nil {
		return errors.New("no inventory")
	}
	for id := range v.states {
		if inv.Device(id) == nil {
			delete(v.states, id)
		}
	}
	return nil
}

// cleanSsid: without control characters or broken UTF-8, and at most 32 bytes, an SSID's limit (whole characters).
func cleanSsid(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	for len(s) > 32 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// notice notes on a source what is worth knowing (the key of its text and its data); before recordSource, the first time it isn't there yet.
func (v *LiveHub) notice(source, keyName string, data ...any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f := v.sources[source]
	f.Note, f.DataNote = keyName, data
	v.sources[source] = f
}
