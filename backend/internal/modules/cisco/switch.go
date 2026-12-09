// Package cisco lee el switch (SNMPv3) y el EWC (RESTCONF). Solo lectura.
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

// Tablas del switch y quién las usa. Las rápidas se leen siempre; las demás, a lo más una vez por minuto.
var fast = map[string]string{
	"admin":    ".1.3.6.1.2.1.2.2.1.7",     // estado del puerto
	"oper":     ".1.3.6.1.2.1.2.2.1.8",     // estado del puerto
	"mbps":     ".1.3.6.1.2.1.31.1.1.1.15", // pantalla Switch, regla puerto_lento
	"in_oct":   ".1.3.6.1.2.1.31.1.1.1.6",  // tráfico
	"out_oct":  ".1.3.6.1.2.1.31.1.1.1.10", // tráfico
	"in_err":   ".1.3.6.1.2.1.2.2.1.14",    // regla errores
	"out_desc": ".1.3.6.1.2.1.2.2.1.19",    // regla descartes
	"arranque": ".1.3.6.1.2.1.1.3",         // encendido, hace cuánto cambió
	"cambio":   ".1.3.6.1.2.1.2.2.1.9",     // hace cuánto cambió
}

var slow = map[string]string{
	"nombre":          ".1.3.6.1.2.1.31.1.1.1.1",
	"descripcion":     ".1.3.6.1.2.1.31.1.1.1.18",       // pantalla Switch
	"duplex":          ".1.3.6.1.2.1.10.7.2.1.19",       // regla half_duplex
	"vlan":            ".1.3.6.1.4.1.9.9.68.1.2.2.1.2",  // pantalla Switch, acción vlan
	"troncal":         ".1.3.6.1.4.1.9.9.46.1.6.1.1.14", // pantalla Switch
	"fdb_puerto":      ".1.3.6.1.2.1.17.4.3.1.2",        // ¿dónde está? (y la presencia detrás del TP-Link, VLAN 1)
	"fdb_estado":      ".1.3.6.1.2.1.17.4.3.1.3",
	"puente_if":       ".1.3.6.1.2.1.17.1.4.1.2",
	"cdp_id":          ".1.3.6.1.4.1.9.9.23.1.2.1.1.6", // vecino: qué AP cuelga de qué puerto (incidentes)
	"cdp_puerto":      ".1.3.6.1.4.1.9.9.23.1.2.1.1.7",
	"cdp_plataforma":  ".1.3.6.1.4.1.9.9.23.1.2.1.1.8",
	"poe_estado":      ".1.3.6.1.2.1.105.1.1.1.6",       // regla poe_falla
	"poe_clase":       ".1.3.6.1.2.1.105.1.1.1.10",      // pantalla Switch
	"poe_mw":          ".1.3.6.1.4.1.9.9.402.1.2.1.9",   // energía; la .10 es el pico y no se usa
	"poe_presupuesto": ".1.3.6.1.2.1.105.1.3.1.1.2",     // pantalla Switch
	"poe_usado":       ".1.3.6.1.2.1.105.1.3.1.1.4",     // pantalla Switch
	"arp":             ".1.3.6.1.2.1.4.22.1.2",          // IP de lo que va por cable
	"temperatura":     ".1.3.6.1.4.1.9.9.13.1.3.1.3",    // pantalla Switch
	"cpu":             ".1.3.6.1.4.1.9.9.109.1.1.1.1.8", // pantalla Switch
	"vlans":           ".1.3.6.1.4.1.9.9.46.1.3.1.1.2",  // acción vlan
	"stp":             ".1.3.6.1.2.1.17.2.4",            // cambios de STP
}

var (
	poeState = map[int64]string{1: "apagado", 2: "buscando", 3: "entregando", 4: "falla", 5: "prueba", 6: "otra falla"}
	duplex   = map[int64]string{2: "half", 3: "full"}
	giShape  = regexp.MustCompile(`^Gi\d+/(\d+)$`)
)

type tables map[string]map[string]snmp.Value

type viewer interface {
	Table(context.Context, string) (map[string]snmp.Value, error)
}

type counters struct{ in, out, errors, discards int64 }

// Switch recuerda la lectura anterior para sacar tasas.
type Switch struct {
	Host      string // su IP, para saber de quién es lo que dice de sí mismo
	l         viewer
	now       func() time.Time
	base      tables
	baseIn    time.Time
	previous  map[string]counters
	tPrevious time.Time
	view      versionTurn
}

// NuevoSwitch lee por SNMP.
func NewSwitch(l viewer, now func() time.Time) *Switch { return &Switch{l: l, now: now} }

// Leer una vez. Solo con todo leído se calcula: una lectura a medias es un error, no un puerto que desaparece.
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
		return nil, fmt.Errorf("el switch no listó puertos")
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
	and, err := netip.ParseAddr(b)
	return err != nil || and.Less(x)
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
			if largestIP(ip, d.ARP[m]) { // una MAC con varias IP: siempre la misma, la más alta; quien sabe cuál debe tener (el núcleo) elige entre todas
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
	start := first(c["arranque"])
	macs := map[string][]reading.MACPort{}
	for suf, bp := range c["fdb_puerto"] {
		idx := c["puente_if"][strconv.FormatInt(bp.Num, 10)]
		if m := oidMac(suf); m != "" && c["fdb_estado"][suf].Num == 3 && idx.Num > 0 {
			k := strconv.FormatInt(idx.Num, 10)
			macs[k] = append(macs[k], reading.MACPort{MAC: m, IP: d.ARP[m]})
		}
	}
	neighbors := map[string]*reading.CDPNeighbor{}
	for suf, n := range c["cdp_id"] {
		idx, _ := cut(suf)
		neighbors[idx] = &reading.CDPNeighbor{Name: n.Text, Port: c["cdp_puerto"][suf].Text, Platform: c["cdp_plataforma"][suf].Text}
	}
	cont := map[string]counters{}
	for idx, name := range c["nombre"] {
		m := giShape.FindStringSubmatch(name.Text)
		if m == nil {
			continue // Vlan1 y Null0 no son puertos
		}
		n, _ := strconv.Atoi(m[1])
		ifIndex, _ := strconv.Atoi(idx)
		p := reading.Port{Port: name.Text, N: n, IfIndex: ifIndex, Description: c["descripcion"][idx].Text, State: "abajo", Duplex: duplex[c["duplex"][idx].Num],
			Trunk: c["troncal"][idx].Num == 1, Neighbor: neighbors[idx], MACs: macs[idx]}
		switch {
		case c["oper"][idx].Num == 1:
			p.State, p.Mbps = "arriba", int(c["mbps"][idx].Num)
		case c["admin"][idx].Num == 2:
			p.State = "apagado"
		}
		if v, there := c["vlan"][idx]; there {
			x := int(v.Num)
			p.VLAN = &x
		}
		if start != nil && *start > 0 {
			x := max(0, (*start-c["cambio"][idx].Num)/100)
			p.ChangeAgoS = &x
		}
		sort.Slice(p.MACs, func(i, j int) bool { return p.MACs[i].MAC < p.MACs[j].MAC })
		if p.MACs == nil {
			p.MACs = []reading.MACPort{}
		}
		poe := fmt.Sprintf("1.%d", n) // shortcut: un solo switch (grupo PoE 1 = Gi0/N); con pila habría que mapear por entPhysical
		if e, there := c["poe_estado"][poe]; there {
			p.PoE = &reading.PoE{State: poeState[e.Num], Class: int(max(0, c["poe_clase"][poe].Num-1)), Watts: float64((c["poe_mw"][poe].Num+50)/100) / 10}
			if p.PoE.State == "" {
				p.PoE.State = "?"
			}
		}
		x := counters{c["in_oct"][idx].Num, c["out_oct"][idx].Num, c["in_err"][idx].Num, c["out_desc"][idx].Num}
		cont[p.Port] = x
		if a, there := previous[p.Port]; there && seconds > 0 {
			and := counters{x.in - a.in, x.out - a.out, x.errors - a.errors, x.discards - a.discards}
			if and.in >= 0 && and.out >= 0 && and.errors >= 0 && and.discards >= 0 { // contador reiniciado: esta vez no hay tasa
				e, s := int64(float64(and.in)*8/seconds+.5), int64(float64(and.out)*8/seconds+.5)
				p.InBps, p.OutBps, p.Errors, p.Discards, p.Seconds = &e, &s, &and.errors, &and.discards, seconds
			}
		}
		d.Ports = append(d.Ports, p)
	}
	sort.Slice(d.Ports, func(i, j int) bool { return d.Ports[i].N < d.Ports[j].N })
	d.Temperature, d.CPU = floating(first(c["temperatura"])), floating(first(c["cpu"]))
	d.PoEUsedW, d.PoEBudgetW, d.STPChanges = floating(first(c["poe_usado"])), floating(first(c["poe_presupuesto"])), first(c["stp"])
	if start != nil {
		x := *start / 100
		d.OnS = &x
	}
	for suf, v := range c["vlans"] {
		if n := snmp.Last(suf); v.Num == 1 && (n < 1002 || n > 1005) { // 1002–1005: las de token ring que trae todo Cisco
			d.VLANs = append(d.VLANs, n)
		}
	}
	slices.Sort(d.VLANs)
	return d, cont
}
