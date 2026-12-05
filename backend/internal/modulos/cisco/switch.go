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

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/snmp"
)

// Tablas del switch y quién las usa. Las rápidas se leen siempre; las demás, a lo más una vez por minuto.
var rapidas = map[string]string{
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

var lentas = map[string]string{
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
	estadoPoE = map[int64]string{1: "apagado", 2: "buscando", 3: "entregando", 4: "falla", 5: "prueba", 6: "otra falla"}
	duplex    = map[int64]string{2: "half", 3: "full"}
	formaGi   = regexp.MustCompile(`^Gi\d+/(\d+)$`)
)

type tablas map[string]map[string]snmp.Valor

type lector interface {
	Tabla(context.Context, string) (map[string]snmp.Valor, error)
}

type contadores struct{ entrada, salida, errores, descartes int64 }

// Switch recuerda la lectura anterior para sacar tasas.
type Switch struct {
	Host    string // su IP, para saber de quién es lo que dice de sí mismo
	l       lector
	ahora   func() time.Time
	base    tablas
	baseEn  time.Time
	previo  map[string]contadores
	previoT time.Time
	ver     turnoVersion
}

// NuevoSwitch lee por SNMP.
func NuevoSwitch(l lector, ahora func() time.Time) *Switch { return &Switch{l: l, ahora: ahora} }

// Leer una vez. Solo con todo leído se calcula: una lectura a medias es un error, no un puerto que desaparece.
func (s *Switch) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	t := s.ahora()
	if s.base == nil || t.Sub(s.baseEn) >= 55*time.Second {
		b, err := s.leer(ctx, lentas)
		if err != nil {
			return nil, err
		}
		s.base, s.baseEn = b, t
	}
	r, err := s.leer(ctx, rapidas)
	if err != nil {
		return nil, err
	}
	t = s.ahora()
	c := maps.Clone(s.base)
	maps.Copy(c, r)
	d, n := traducir(c, s.previo, t.Sub(s.previoT).Seconds())
	d.Host = s.Host
	if len(d.Puertos) == 0 {
		return nil, fmt.Errorf("el switch no listó puertos")
	}
	s.previo, s.previoT = n, t
	d.Versiones = s.ver.mirar(ctx, t, s.version)
	return d, nil
}

func (s *Switch) leer(ctx context.Context, que map[string]string) (tablas, error) {
	r := tablas{}
	for _, k := range slices.Sorted(maps.Keys(que)) {
		v, err := s.l.Tabla(ctx, que[k])
		if err != nil {
			return nil, err
		}
		r[k] = v
	}
	return r, nil
}

func macDeOID(sufijo string) string {
	p := strings.Split(sufijo, ".")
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
	return macDe(string(b))
}

func macDe(b string) string {
	if len(b) != 6 {
		return ""
	}
	h := hex.EncodeToString([]byte(b))
	return h[0:2] + ":" + h[2:4] + ":" + h[4:6] + ":" + h[6:8] + ":" + h[8:10] + ":" + h[10:12]
}

func primero(t map[string]snmp.Valor) *int64 {
	k := slices.Sorted(maps.Keys(t))
	if len(k) == 0 {
		return nil
	}
	v := t[k[0]].Num
	return &v
}

func flotante(n *int64) *float64 {
	if n == nil {
		return nil
	}
	f := float64(*n)
	return &f
}

func mayorIP(a, b string) bool {
	x, err := netip.ParseAddr(a)
	if err != nil {
		return false
	}
	y, err := netip.ParseAddr(b)
	return err != nil || y.Less(x)
}

func cortar(s string) (string, string) {
	a, b, _ := strings.Cut(s, ".")
	return a, b
}

func traducir(c tablas, previo map[string]contadores, segundos float64) (lectura.DatosSwitch, map[string]contadores) {
	d := lectura.DatosSwitch{ARP: map[string]string{}, VLANs: []int{}, Puertos: []lectura.Puerto{}}
	todas := map[string][]string{}
	for suf, v := range c["arp"] {
		_, ip := cortar(suf)
		if m := macDe(v.Texto); m != "" {
			todas[m] = append(todas[m], ip)
			if mayorIP(ip, d.ARP[m]) { // una MAC con varias IP: siempre la misma, la más alta; quien sabe cuál debe tener (el núcleo) elige entre todas
				d.ARP[m] = ip
			}
		}
	}
	for m, l := range todas {
		if len(l) > 1 {
			slices.Sort(l)
			if d.IPs == nil {
				d.IPs = map[string][]string{}
			}
			d.IPs[m] = l
		}
	}
	arranque := primero(c["arranque"])
	macs := map[string][]lectura.MACPuerto{}
	for suf, bp := range c["fdb_puerto"] {
		idx := c["puente_if"][strconv.FormatInt(bp.Num, 10)]
		if m := macDeOID(suf); m != "" && c["fdb_estado"][suf].Num == 3 && idx.Num > 0 {
			k := strconv.FormatInt(idx.Num, 10)
			macs[k] = append(macs[k], lectura.MACPuerto{MAC: m, IP: d.ARP[m]})
		}
	}
	vecinos := map[string]*lectura.VecinoCDP{}
	for suf, n := range c["cdp_id"] {
		idx, _ := cortar(suf)
		vecinos[idx] = &lectura.VecinoCDP{Nombre: n.Texto, Puerto: c["cdp_puerto"][suf].Texto, Plataforma: c["cdp_plataforma"][suf].Texto}
	}
	cont := map[string]contadores{}
	for idx, nombre := range c["nombre"] {
		m := formaGi.FindStringSubmatch(nombre.Texto)
		if m == nil {
			continue // Vlan1 y Null0 no son puertos
		}
		n, _ := strconv.Atoi(m[1])
		ifIndex, _ := strconv.Atoi(idx)
		p := lectura.Puerto{Puerto: nombre.Texto, N: n, IfIndex: ifIndex, Descripcion: c["descripcion"][idx].Texto, Estado: "abajo", Duplex: duplex[c["duplex"][idx].Num],
			Troncal: c["troncal"][idx].Num == 1, Vecino: vecinos[idx], MACs: macs[idx]}
		switch {
		case c["oper"][idx].Num == 1:
			p.Estado, p.Mbps = "arriba", int(c["mbps"][idx].Num)
		case c["admin"][idx].Num == 2:
			p.Estado = "apagado"
		}
		if v, hay := c["vlan"][idx]; hay {
			x := int(v.Num)
			p.VLAN = &x
		}
		if arranque != nil && *arranque > 0 {
			x := max(0, (*arranque-c["cambio"][idx].Num)/100)
			p.CambioHaceS = &x
		}
		sort.Slice(p.MACs, func(i, j int) bool { return p.MACs[i].MAC < p.MACs[j].MAC })
		if p.MACs == nil {
			p.MACs = []lectura.MACPuerto{}
		}
		poe := fmt.Sprintf("1.%d", n) // shortcut: un solo switch (grupo PoE 1 = Gi0/N); con pila habría que mapear por entPhysical
		if e, hay := c["poe_estado"][poe]; hay {
			p.PoE = &lectura.PoE{Estado: estadoPoE[e.Num], Clase: int(max(0, c["poe_clase"][poe].Num-1)), Watts: float64((c["poe_mw"][poe].Num+50)/100) / 10}
			if p.PoE.Estado == "" {
				p.PoE.Estado = "?"
			}
		}
		x := contadores{c["in_oct"][idx].Num, c["out_oct"][idx].Num, c["in_err"][idx].Num, c["out_desc"][idx].Num}
		cont[p.Puerto] = x
		if a, hay := previo[p.Puerto]; hay && segundos > 0 {
			y := contadores{x.entrada - a.entrada, x.salida - a.salida, x.errores - a.errores, x.descartes - a.descartes}
			if y.entrada >= 0 && y.salida >= 0 && y.errores >= 0 && y.descartes >= 0 { // contador reiniciado: esta vez no hay tasa
				e, s := int64(float64(y.entrada)*8/segundos+.5), int64(float64(y.salida)*8/segundos+.5)
				p.EntradaBps, p.SalidaBps, p.Errores, p.Descartes, p.Segundos = &e, &s, &y.errores, &y.descartes, segundos
			}
		}
		d.Puertos = append(d.Puertos, p)
	}
	sort.Slice(d.Puertos, func(i, j int) bool { return d.Puertos[i].N < d.Puertos[j].N })
	d.Temperatura, d.CPU = flotante(primero(c["temperatura"])), flotante(primero(c["cpu"]))
	d.PoEUsadoW, d.PoEPresupW, d.STPCambios = flotante(primero(c["poe_usado"])), flotante(primero(c["poe_presupuesto"])), primero(c["stp"])
	if arranque != nil {
		x := *arranque / 100
		d.EncendidoS = &x
	}
	for suf, v := range c["vlans"] {
		if n := snmp.Ultimo(suf); v.Num == 1 && (n < 1002 || n > 1005) { // 1002–1005: las de token ring que trae todo Cisco
			d.VLANs = append(d.VLANs, n)
		}
	}
	slices.Sort(d.VLANs)
	return d, cont
}
