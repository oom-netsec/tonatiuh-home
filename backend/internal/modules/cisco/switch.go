// Package cisco reads the switch (SNMPv3) and the EWC (RESTCONF). Read only.
package cisco

import (
	"context"
	"encoding/hex"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/snmp"
)

// fast lists the switch tables and who uses them. The fast ones are always read; the others, at most once a minute.
var fast = map[string]string{
	"admin":    ".1.3.6.1.2.1.2.2.1.7",     // port state
	"oper":     ".1.3.6.1.2.1.2.2.1.8",     // port state
	"mbps":     ".1.3.6.1.2.1.31.1.1.1.15", // Switch screen, slow_port rule
	"in_oct":   ".1.3.6.1.2.1.31.1.1.1.6",  // traffic
	"out_oct":  ".1.3.6.1.2.1.31.1.1.1.10", // traffic
	"in_err":   ".1.3.6.1.2.1.2.2.1.14",    // errors rule
	"out_desc": ".1.3.6.1.2.1.2.2.1.19",    // discards rule
	"start":    ".1.3.6.1.2.1.1.3",         // uptime, how long ago it changed
	"change":   ".1.3.6.1.2.1.2.2.1.9",     // how long ago it changed
}

var slow = map[string]string{
	"name":            ".1.3.6.1.2.1.31.1.1.1.1",
	"description":     ".1.3.6.1.2.1.31.1.1.1.18",       // Switch screen
	"duplex":          ".1.3.6.1.2.1.10.7.2.1.19",       // half_duplex rule
	"vlan":            ".1.3.6.1.4.1.9.9.68.1.2.2.1.2",  // Switch screen, vlan action
	"trunk":           ".1.3.6.1.4.1.9.9.46.1.6.1.1.14", // Switch screen
	"fdb_puerto":      ".1.3.6.1.2.1.17.4.3.1.2",        // where is it? (and presence behind the TP-Link, VLAN 1)
	"fdb_estado":      ".1.3.6.1.2.1.17.4.3.1.3",
	"puente_if":       ".1.3.6.1.2.1.17.1.4.1.2",
	"cdp_id":          ".1.3.6.1.4.1.9.9.23.1.2.1.1.6", // neighbor: which AP hangs off which port (incidents)
	"cdp_puerto":      ".1.3.6.1.4.1.9.9.23.1.2.1.1.7",
	"cdp_plataforma":  ".1.3.6.1.4.1.9.9.23.1.2.1.1.8",
	"poe_estado":      ".1.3.6.1.2.1.105.1.1.1.6",       // poe_failure rule
	"poe_clase":       ".1.3.6.1.2.1.105.1.1.1.10",      // Switch screen
	"poe_mw":          ".1.3.6.1.4.1.9.9.402.1.2.1.9",   // power; .10 is the peak and is not used
	"poe_presupuesto": ".1.3.6.1.2.1.105.1.3.1.1.2",     // Switch screen
	"poe_usado":       ".1.3.6.1.2.1.105.1.3.1.1.4",     // Switch screen
	"arp":             ".1.3.6.1.2.1.4.22.1.2",          // IP of what is wired
	"temperature":     ".1.3.6.1.4.1.9.9.13.1.3.1.3",    // Switch screen
	"cpu":             ".1.3.6.1.4.1.9.9.109.1.1.1.1.8", // Switch screen
	"vlans":           ".1.3.6.1.4.1.9.9.46.1.3.1.1.2",  // vlan action
	"stp":             ".1.3.6.1.2.1.17.2.4",            // STP changes
}

var (
	poeState = map[int64]string{1: "off", 2: "searching", 3: "delivering", 4: "failure", 5: "test", 6: "other_fault"}
	duplex   = map[int64]string{2: "half", 3: "full"}
	giShape  = regexp.MustCompile(`^Gi\d+/(\d+)$`)
)

type tables map[string]map[string]snmp.Value

type viewer interface {
	Table(context.Context, string) (map[string]snmp.Value, error)
}

type counters struct{ entrance, out, errors, discards int64 }

// Switch remembers the previous reading to compute rates.
type Switch struct {
	Host      string // its IP, to know whose is what it says about itself
	l         viewer
	now       func() time.Time
	base      tables
	baseIn    time.Time
	previous  map[string]counters
	tPrevious time.Time
	view      versionTurn
}

// NewSwitch reads over SNMP.
func NewSwitch(l viewer, now func() time.Time) *Switch { return &Switch{l: l, now: now} }

// Read once. Computing happens only with everything read: a half reading is an error, not a port that disappears.
func (s *Switch) Read(ctx context.Context, _ reading.Orders) (any, error) {
	t := s.now()
	if s.base == nil || t.Sub(s.baseIn) >= 55*time.Second {
		b, err := s.read(ctx, slow)
		if err != nil {
			return nil, err
		}
		s.base, s.baseIn = b, t
	}
	r, err := s.read(ctx, fast)
	if err != nil {
		return nil, err
	}
	t = s.now()
	c := maps.Clone(s.base)
	maps.Copy(c, r)
	d, n := translate(c, s.previous, t.Sub(s.tPrevious).Seconds())
	d.Host = s.Host
	if len(d.Ports) == 0 {
		return nil, fmt.Errorf("the switch listed no ports")
	}
	s.previous, s.tPrevious = n, t
	d.Versions = s.view.watch(ctx, t, s.version)
	return d, nil
}

func (s *Switch) read(ctx context.Context, what map[string]string) (tables, error) {
	r := tables{}
	for _, k := range slices.Sorted(maps.Keys(what)) {
		v, err := s.l.Table(ctx, what[k])
		if err != nil {
			return nil, err
		}
		r[k] = v
	}
	return r, nil
}

func oidMac(suffix string) string {
	p := strings.Split(suffix, ".")
	if len(p) != 6 {
		return ""
	}
	b := make([]byte, 6)
	for i, x := range p {
		n, err := strconv.ParseUint(x, 10, 8)
		if err != nil {
			return ""
		}
		b[i] = byte(n)
	}
	return macOf(string(b))
}

func macOf(b string) string {
	if len(b) != 6 {
		return ""
	}
	h := hex.EncodeToString([]byte(b))
	return h[0:2] + ":" + h[2:4] + ":" + h[4:6] + ":" + h[6:8] + ":" + h[8:10] + ":" + h[10:12]
}

func first(t map[string]snmp.Value) *int64 {
	k := slices.Sorted(maps.Keys(t))
	if len(k) == 0 {
		return nil
	}
	v := t[k[0]].Num
	return &v
}

func floating(n *int64) *float64 {
	if n == nil {
		return nil
	}
	f := float64(*n)
	return &f
}

func largestIP(a, b string) bool {
	x, err := netip.ParseAddr(a)
	if err != nil {
		return false
	}
	y, err := netip.ParseAddr(b)
	return err != nil || y.Less(x)
}

func cut(s string) (string, string) {
	a, b, _ := strings.Cut(s, ".")
	return a, b
}

func translate(c tables, previous map[string]counters, seconds float64) (reading.SwitchData, map[string]counters) {
	d := reading.SwitchData{ARP: map[string]string{}, VLANs: []int{}, Ports: []reading.Port{}}
	all := map[string][]string{}
	for suf, v := range c["arp"] {
		_, ip := cut(suf)
		if m := macOf(v.Text); m != "" {
			all[m] = append(all[m], ip)
			if largestIP(ip, d.ARP[m]) { // a MAC with several IPs: always the same one, the highest; whoever knows which it should have (the core) picks among them all
				d.ARP[m] = ip
			}
		}
	}
	for m, l := range all {
		if len(l) > 1 {
			slices.Sort(l)
			if d.IPs == nil {
				d.IPs = map[string][]string{}
			}
			d.IPs[m] = l
		}
	}
	start := first(c["start"])
	macs := map[string][]reading.MACPort{}
	for suf, bp := range c["fdb_puerto"] {
		idx := c["puente_if"][strconv.FormatInt(bp.Num, 10)]
		if m := oidMac(suf); m != "" && c["fdb_estado"][suf].Num == 3 && idx.Num > 0 {
			k := strconv.FormatInt(idx.Num, 10)
			macs[k] = append(macs[k], reading.MACPort{MAC: m, IP: d.ARP[m]})
		}
	}
	neighbors := map[string]*reading.PortNeighbor{}
	for suf, n := range c["cdp_id"] {
		idx, _ := cut(suf)
		neighbors[idx] = &reading.PortNeighbor{Via: "cdp", Name: n.Text, Port: c["cdp_puerto"][suf].Text, Platform: c["cdp_plataforma"][suf].Text}
	}
	cont := map[string]counters{}
	for idx, name := range c["name"] {
		m := giShape.FindStringSubmatch(name.Text)
		if m == nil {
			continue // Vlan1 and Null0 are not ports
		}
		n, _ := strconv.Atoi(m[1])
		ifIndex, _ := strconv.Atoi(idx)
		p := reading.Port{Port: name.Text, N: n, IfIndex: ifIndex, Description: c["description"][idx].Text, State: "down", Duplex: duplex[c["duplex"][idx].Num],
			Trunk: c["trunk"][idx].Num == 1, Neighbor: neighbors[idx], MACs: macs[idx]}
		switch {
		case c["oper"][idx].Num == 1:
			p.State, p.Mbps = "up", int(c["mbps"][idx].Num)
		case c["admin"][idx].Num == 2:
			p.State = "off"
		}
		if v, there := c["vlan"][idx]; there {
			x := int(v.Num)
			p.VLAN = &x
		}
		if start != nil && *start > 0 {
			x := max(0, (*start-c["change"][idx].Num)/100)
			p.ChangeAgoS = &x
		}
		sort.Slice(p.MACs, func(i, j int) bool { return p.MACs[i].MAC < p.MACs[j].MAC })
		if p.MACs == nil {
			p.MACs = []reading.MACPort{}
		}
		poe := fmt.Sprintf("1.%d", n) // shortcut: a single switch (PoE group 1 = Gi0/N); a stack would need mapping through entPhysical
		if e, there := c["poe_estado"][poe]; there {
			p.PoE = &reading.PoE{State: poeState[e.Num], Class: int(max(0, c["poe_clase"][poe].Num-1)), Watts: float64((c["poe_mw"][poe].Num+50)/100) / 10}
			if p.PoE.State == "" {
				p.PoE.State = "?"
			}
		}
		x := counters{c["in_oct"][idx].Num, c["out_oct"][idx].Num, c["in_err"][idx].Num, c["out_desc"][idx].Num}
		cont[p.Port] = x
		if a, there := previous[p.Port]; there && seconds > 0 {
			y := counters{x.entrance - a.entrance, x.out - a.out, x.errors - a.errors, x.discards - a.discards}
			if y.entrance >= 0 && y.out >= 0 && y.errors >= 0 && y.discards >= 0 { // counter reset: no rate this time
				e, s := int64(float64(y.entrance)*8/seconds+.5), int64(float64(y.out)*8/seconds+.5)
				p.InBps, p.OutBps, p.Errors, p.Discards, p.Seconds = &e, &s, &y.errors, &y.discards, seconds
			}
		}
		d.Ports = append(d.Ports, p)
	}
	sort.Slice(d.Ports, func(i, j int) bool { return d.Ports[i].N < d.Ports[j].N })
	d.Temperature, d.CPU = floating(first(c["temperature"])), floating(first(c["cpu"]))
	d.PoEUsedW, d.PoEBudgetW, d.STPChanges = floating(first(c["poe_usado"])), floating(first(c["poe_presupuesto"])), first(c["stp"])
	if start != nil {
		x := *start / 100
		d.OnS = &x
	}
	for suf, v := range c["vlans"] {
		if n := snmp.Last(suf); v.Num == 1 && (n < 1002 || n > 1005) { // 1002–1005: the token ring ones every Cisco ships with
			d.VLANs = append(d.VLANs, n)
		}
	}
	slices.Sort(d.VLANs)
	return d, cont
}
