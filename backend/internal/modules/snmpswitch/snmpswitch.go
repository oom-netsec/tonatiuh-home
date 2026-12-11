// Package snmpswitch reads any switch over SNMP with the standard MIBs only (IF-MIB, BRIDGE/Q-BRIDGE, LLDP, POWER-ETHERNET,
// ENTITY-SENSOR) and the system group and ENTITY-MIB for its name, description and model. Read only: it walks tables, nothing else. What the switch does not publish stays null and is named in Unknowns.
package snmpswitch

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/snmp"
)

const (
	sysDescr      = ".1.3.6.1.2.1.1.1"
	sysUpTime     = ".1.3.6.1.2.1.1.3"
	sysName       = ".1.3.6.1.2.1.1.5"
	entClass      = ".1.3.6.1.2.1.47.1.1.1.1.5" // ENTITY-MIB: 3 = chassis
	entModel      = ".1.3.6.1.2.1.47.1.1.1.1.13"
	ifDescr       = ".1.3.6.1.2.1.2.2.1.2"
	ifType        = ".1.3.6.1.2.1.2.2.1.3"
	ifAdmin       = ".1.3.6.1.2.1.2.2.1.7"
	ifOper        = ".1.3.6.1.2.1.2.2.1.8"
	ifInOctets    = ".1.3.6.1.2.1.2.2.1.10"
	ifInErrors    = ".1.3.6.1.2.1.2.2.1.14"
	ifOutOctets   = ".1.3.6.1.2.1.2.2.1.16"
	ifOutDiscards = ".1.3.6.1.2.1.2.2.1.19"
	ifName        = ".1.3.6.1.2.1.31.1.1.1.1"
	ifHCIn        = ".1.3.6.1.2.1.31.1.1.1.6"
	ifHCOut       = ".1.3.6.1.2.1.31.1.1.1.10"
	ifHighSpeed   = ".1.3.6.1.2.1.31.1.1.1.15"
	ifAlias       = ".1.3.6.1.2.1.31.1.1.1.18"
	basePortIf    = ".1.3.6.1.2.1.17.1.4.1.2"
	fdbPort       = ".1.3.6.1.2.1.17.4.3.1.2" // BRIDGE-MIB: suffix = MAC
	fdbStatus     = ".1.3.6.1.2.1.17.4.3.1.3"
	qFdbPort      = ".1.3.6.1.2.1.17.7.1.2.2.1.2" // Q-BRIDGE: suffix = FDB id + MAC
	qFdbStatus    = ".1.3.6.1.2.1.17.7.1.2.2.1.3"
	lldpRemPort   = ".1.0.8802.1.1.2.1.4.1.1.7" // suffix = timeMark.localPortNum.index
	lldpRemDesc   = ".1.0.8802.1.1.2.1.4.1.1.8"
	lldpRemName   = ".1.0.8802.1.1.2.1.4.1.1.9"
	poeStatus     = ".1.3.6.1.2.1.105.1.1.1.6" // suffix = group.port
	poeClass      = ".1.3.6.1.2.1.105.1.1.1.10"
	poeBudget     = ".1.3.6.1.2.1.105.1.3.1.1.2"
	poeUsed       = ".1.3.6.1.2.1.105.1.3.1.1.4"
	sensorType    = ".1.3.6.1.2.1.99.1.1.1.1"
	sensorScale   = ".1.3.6.1.2.1.99.1.1.1.2" // 9 = units, 8 = milli, 10 = kilo… (powers of 1000)
	sensorPrec    = ".1.3.6.1.2.1.99.1.1.1.3"
	sensorValue   = ".1.3.6.1.2.1.99.1.1.1.4"
	sensorStatus  = ".1.3.6.1.2.1.99.1.1.1.5" // 1 = ok
)

// Tables is the whole list it walks: the closed list of what it asks a switch.
var Tables = []string{sysDescr, sysUpTime, sysName, entClass, entModel, ifDescr, ifType, ifAdmin, ifOper, ifInOctets, ifInErrors, ifOutOctets, ifOutDiscards, ifName, ifHCIn, ifHCOut, ifHighSpeed,
	ifAlias, basePortIf, fdbPort, fdbStatus, qFdbPort, qFdbStatus, lldpRemPort, lldpRemDesc, lldpRemName, poeStatus, poeClass, poeBudget, poeUsed, sensorType,
	sensorScale, sensorPrec, sensorValue, sensorStatus}

var poeState = map[int64]string{1: "off", 2: "searching", 3: "delivering", 4: "failure", 5: "test", 6: "other_fault"} // the same words as cisco-ios

type viewer interface {
	Table(context.Context, string) (map[string]snmp.Value, error)
}

// Data is a switch reading; its Unknowns say what it could not know: counters32 (no 64-bit counters: rates wrap sooner), poe,
// lldp, temperature, model. The very type the core reads (audit 0.4, C1: a wrapper of its own was refused there).
type Data = reading.SwitchData

type counters struct{ in, out, errors, discards int64 }

// Reader keeps the previous reading to compute rates.
type Reader struct {
	l        viewer
	now      func() time.Time
	previous map[int]counters
	at       time.Time
}

// New reader; it does not touch the network until Read.
func New(l viewer, now func() time.Time) *Reader { return &Reader{l: l, now: now} }

// Read once. A table that fails fails the whole reading: half a switch is not a switch with fewer ports.
func (r *Reader) Read(ctx context.Context) (Data, error) {
	c := map[string]map[string]snmp.Value{}
	for _, oid := range Tables {
		v, err := r.l.Table(ctx, oid)
		if err != nil {
			return Data{}, err
		}
		c[oid] = v
	}
	t := r.now()
	d := Data{Unknowns: []string{}}
	d.Ports, d.VLANs, d.ARP = []reading.Port{}, []int{}, map[string]string{}
	unmapped := false // a bridge port missing from a non-empty map: what hangs from it can't be placed
	bridge := func(bp string) int {
		v, there := c[basePortIf][bp]
		if !there && len(c[basePortIf]) > 0 {
			unmapped = true
		}
		return int(v.Num)
	}

	macs := map[int][]reading.MACPort{}
	// Q-BRIDGE first (the FDB id comes before the MAC), then BRIDGE-MIB; each only with its status column: without it the switch's own
	// MAC can't be told from a learned one.
	var port, status map[string]snmp.Value
	skip := 0
	switch {
	case len(c[qFdbPort]) > 0 && len(c[qFdbStatus]) > 0:
		port, status, skip = c[qFdbPort], c[qFdbStatus], 1
	case len(c[fdbPort]) > 0 && len(c[fdbStatus]) > 0:
		port, status = c[fdbPort], c[fdbStatus]
	case len(c[qFdbPort]) > 0 || len(c[fdbPort]) > 0:
		d.Unknowns = append(d.Unknowns, "macs")
	}
	for suf, bp := range port {
		p := strings.Split(suf, ".")
		if len(p) != 6+skip || status[suf].Num != 3 { // 3 = learned; self (4) is the switch itself, mgmt and other are not a device
			continue
		}
		if m := mac(p[skip:]); m != "" {
			ix := bridge(strconv.FormatInt(bp.Num, 10))
			if !slices.ContainsFunc(macs[ix], func(x reading.MACPort) bool { return x.MAC == m }) { // the same MAC in two VLANs
				macs[ix] = append(macs[ix], reading.MACPort{MAC: m})
			}
		}
	}
	neighbors := map[int]*reading.PortNeighbor{}
	for suf, name := range c[lldpRemName] {
		if p := strings.Split(suf, "."); len(p) == 3 {
			neighbors[bridge(p[1])] = &reading.PortNeighbor{Via: "lldp", Name: name.Text, Port: c[lldpRemPort][suf].Text, Platform: c[lldpRemDesc][suf].Text}
		} // shortcut: lldpLocPortNum read as the bridge port (true on the switches seen); map through lldpLocPortTable when one is not
	}
	poe := map[int]*reading.PoE{}
	for suf, st := range c[poeStatus] {
		if p := strings.Split(suf, "."); len(p) == 2 {
			x := &reading.PoE{State: poeState[st.Num]} // Watts stays null: POWER-ETHERNET has no per-port power
			if cl, there := c[poeClass][suf]; there && cl.Num >= 1 {
				k := int(cl.Num - 1)
				x.Class = &k
			}
			if x.State == "" {
				x.State = "?"
			}
			poe[bridge(p[1])] = x
		}
	}

	hc := len(c[ifHCIn]) > 0
	in, out := c[ifHCIn], c[ifHCOut]
	if !hc {
		in, out = c[ifInOctets], c[ifOutOctets]
		d.Unknowns = append(d.Unknowns, "counters32")
	}
	stateUnknown, speedUnknown := false, false
	now := map[int]counters{}
	seconds := t.Sub(r.at).Seconds()
	for k, typ := range c[ifType] {
		if typ.Num != 6 && typ.Num != 117 { // ethernetCsmacd, gigabitEthernet: physical ports; VLANs, loopbacks and LAGs are not
			continue
		}
		ix, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		name := c[ifName][k].Text
		if name == "" {
			name = c[ifDescr][k].Text
		}
		p := reading.Port{Port: name, IfIndex: ix, Description: c[ifAlias][k].Text, MACs: macs[ix], Neighbor: neighbors[ix], PoE: poe[ix]}
		oper, operThere := c[ifOper][k]
		switch { // what the switch did not give is not known (empty), never «down» (verification 0.4, C7)
		case c[ifAdmin][k].Num == 2:
			p.State = "off"
		case !operThere: // neither its state nor so its speed
			stateUnknown, speedUnknown, p.SpeedUnknown = true, true, true
		case oper.Num == 1:
			p.State = "up"
			if s, there := c[ifHighSpeed][k]; there {
				p.Mbps = int(s.Num)
			} else {
				p.SpeedUnknown, speedUnknown = true, true
			}
		default:
			p.State = "down"
		}
		if p.MACs == nil {
			p.MACs = []reading.MACPort{}
		}
		slices.SortFunc(p.MACs, func(a, b reading.MACPort) int { return strings.Compare(a.MAC, b.MAC) })
		i, iok := in[k]
		o, ook := out[k]
		if !iok || !ook { // a counter it did not give is not 0: no rate for that port
			d.Ports = append(d.Ports, p)
			continue
		}
		x := counters{i.Num, o.Num, c[ifInErrors][k].Num, c[ifOutDiscards][k].Num}
		now[ix] = x
		if a, there := r.previous[ix]; there && seconds > 0 {
			y := counters{x.in - a.in, x.out - a.out, x.errors - a.errors, x.discards - a.discards}
			if y.in >= 0 && y.out >= 0 && y.errors >= 0 && y.discards >= 0 { // a counter that went back (reset or 32-bit wrap): no rate this time
				i, o := int64(float64(y.in)*8/seconds+.5), int64(float64(y.out)*8/seconds+.5)
				p.InBps, p.OutBps, p.Errors, p.Discards, p.Seconds = &i, &o, &y.errors, &y.discards, seconds
			}
		}
		d.Ports = append(d.Ports, p)
	}
	if len(d.Ports) == 0 {
		return Data{}, errors.New("the switch listed no ports")
	}
	slices.SortFunc(d.Ports, func(a, b reading.Port) int { return a.IfIndex - b.IfIndex })
	for i := range d.Ports {
		d.Ports[i].N = i + 1
	}
	if v, ok := c[sysUpTime]["0"]; ok {
		x := v.Num / 100
		d.OnS = &x
	}
	d.Name, d.Description = system(c[sysName]), system(c[sysDescr])
	var chassis []string
	for k, x := range c[entClass] {
		if x.Num == 3 {
			chassis = append(chassis, k)
		}
	}
	if len(chassis) == 1 { // with several (a stack) it's not known which is «the» model
		d.Model = system(map[string]snmp.Value{"0": c[entModel][chassis[0]]})
	}
	d.PoEBudgetW, d.PoEUsedW = watts(c[poeBudget]), watts(c[poeUsed])
	for _, k := range slices.Sorted(maps.Keys(c[sensorType])) {
		if x, ok := celsius(c, k); ok { // the first good one, as listed
			d.Temperature = &x
			break
		}
	}
	for k, missing := range map[string]bool{"port_state": stateUnknown, "speed": speedUnknown, "model": d.Model == nil, "poe": len(c[poeStatus]) == 0, "lldp": len(c[lldpRemName]) == 0, "temperature": d.Temperature == nil} {
		if missing {
			d.Unknowns = append(d.Unknowns, k)
		}
	}
	if len(c[basePortIf]) == 0 || unmapped { // MACs, LLDP and PoE that can't be placed on a port
		d.Unknowns = append(d.Unknowns, "bridge")
	}
	slices.Sort(d.Unknowns)
	r.previous, r.at = now, t
	return d, nil
}

// celsius of sensor k: only a celsius sensor (type 8) whose status is ok (or not given), with its scale and a sane precision; a value
// outside -50…150 °C is not believed.
func celsius(c map[string]map[string]snmp.Value, k string) (float64, bool) {
	if c[sensorType][k].Num != 8 {
		return 0, false
	}
	if st, there := c[sensorStatus][k]; there && st.Num != 1 {
		return 0, false
	}
	v, there := c[sensorValue][k]
	prec, scale := c[sensorPrec][k].Num, int64(9)
	if sc, ok := c[sensorScale][k]; ok {
		scale = sc.Num
	}
	if !there || prec < 0 || prec > 9 || scale < 1 || scale > 17 {
		return 0, false
	}
	x := float64(v.Num) * math.Pow(1000, float64(scale-9)) / math.Pow10(int(prec))
	return x, x >= -50 && x <= 150
}

// system: a scalar (.0) the switch says about itself, cleaned; nil if it says nothing.
func system(t map[string]snmp.Value) *string {
	line, _, _ := strings.Cut(strings.ReplaceAll(t["0"].Text, "\r", "\n"), "\n") // a sysDescr may run several lines: the first one
	if r := []rune(strings.TrimSpace(line)); len(r) > 120 {
		line = string(r[:120])
	}
	if x := reading.FromDevice(line); x != "" {
		return &x
	}
	return nil
}

func watts(t map[string]snmp.Value) *float64 {
	if len(t) == 0 {
		return nil
	}
	x := float64(t[slices.Sorted(maps.Keys(t))[0]].Num) // shortcut: the first PSE group; a stack has one per member
	return &x
}

func mac(p []string) string {
	b := make([]byte, 6)
	for i, x := range p {
		n, err := strconv.ParseUint(x, 10, 8)
		if err != nil {
			return ""
		}
		b[i] = byte(n)
	}
	h := hex.EncodeToString(b)
	return h[0:2] + ":" + h[2:4] + ":" + h[4:6] + ":" + h[6:8] + ":" + h[8:10] + ":" + h[10:12]
}
