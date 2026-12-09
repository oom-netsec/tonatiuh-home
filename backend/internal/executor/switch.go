package executor

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

// OIDs que el switch deja escribir (vista CASA-RW) y los de lectura que hacen falta para comprobar.
const (
	nameOid        = ".1.3.6.1.2.1.31.1.1.1.1"
	adminOid       = ".1.3.6.1.2.1.2.2.1.7" // 1 arriba, 2 apagado
	operOid        = ".1.3.6.1.2.1.2.2.1.8"
	aliasOid       = ".1.3.6.1.2.1.31.1.1.1.18"
	vlanOid        = ".1.3.6.1.4.1.9.9.68.1.2.2.1.2"
	vlansOid       = ".1.3.6.1.4.1.9.9.46.1.3.1.1.2"
	trunkOid       = ".1.3.6.1.4.1.9.9.46.1.6.1.1.14"
	modeOid        = ".1.3.6.1.4.1.9.9.46.1.6.1.1.13" // lo configurado: 1 troncal, 2 acceso, 3 y 4 dinámico, 5 troncal sin negociar
	poeOid         = ".1.3.6.1.2.1.105.1.1.1.3"       // 1 prendido, 2 apagado; índice 1.<puerto>
	estPoEOid      = ".1.3.6.1.2.1.105.1.1.1.6"       // existe solo en puertos con PoE
	archiveOid     = ".1.3.6.1.4.1.9.9.96.1.1.1.1"    // ccCopyEntry: 2 protocolo, 3 origen, 4 destino, 5 servidor, 6 archivo, 10 estado, 14 fila
	cableOid       = ".1.3.6.1.4.1.9.9.390.1.2.1.1"   // TDR: 1 acción, 2 estado, 4 hay resultado
	pairCableOid   = ".1.3.6.1.4.1.9.9.390.1.2.2.1"   // por par: 3 largo, 5 falla, 7 unidad, 8 estado
	nameCDPOid     = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6"  // cdpCacheDeviceId, índice <ifIndex>.<n>
	capacityCDPOid = ".1.3.6.1.4.1.9.9.23.1.2.1.1.9"  // cdpCacheCapabilities: 4 bytes; 0x08 = switch

	startArchive, runningArchive   = 3, 4
	successArchive, failureArchive = 3, 4
)

// equipo es lo que el ejecutor necesita del switch; en pruebas, uno simulado por SNMPv3 de verdad.
type device interface {
	Read(context.Context, string) (snmp.Value, error)
	Table(context.Context, string) (map[string]snmp.Value, error)
	Write(context.Context, ...snmp.Change) error
}

type port struct {
	Name       string
	ifIndex    string
	n          int
	trunk, poe bool
	// 1 prendido, 2 apagado, 0 no se sabe
	admin, poeAdmin int64
}

type seen struct {
	ports    map[string]port
	order    []string
	vlans    map[int]bool
	links    map[string]string // puerto → el switch vecino (CDP con capacidad de switch)
	cdp      bool              // se pudo leer la tabla CDP (vacía con puertos arriba no cuenta: la vista no la deja ver)
	readItem time.Time
}

var portShape = regexp.MustCompile(`^Gi(\d+)/(\d+)$`)

func readSeen(ctx context.Context, e device, now time.Time) (*seen, error) {
	var t [7]map[string]snmp.Value
	for i, oid := range []string{nameOid, trunkOid, estPoEOid, vlansOid, adminOid, poeOid, modeOid} {
		var err error
		if t[i], err = e.Table(ctx, oid); err != nil {
			return nil, err
		}
	}
	v := &seen{ports: map[string]port{}, vlans: map[int]bool{}, links: map[string]string{}, readItem: now}
	byN := map[[2]int]string{}
	for idx, x := range t[0] {
		m := portShape.FindStringSubmatch(x.Text)
		if m == nil {
			continue // Vlan1 y Null0 no son puertos
		}
		mod, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		inPoE := fmt.Sprintf("1.%d", n)
		_, poe := t[2][inPoE]
		// shortcut: el grupo PoE 1 es el módulo 0 (Gi0/N); fuera de él no se sabe cuál es su grupo, y Gi1/3 apagaría el de Gi0/3 (B16).
		// Si llega un switch con más módulos, mapear por entPhysical.
		poe = poe && mod == 0
		p := port{x.Text, idx, n, t[1][idx].Num == 1 || t[6][idx].Num == 1 || t[6][idx].Num == 5, poe, t[4][idx].Num, 0}
		if poe {
			p.poeAdmin = t[5][inPoE].Num
		}
		v.ports[x.Text] = p
		byN[[2]int{mod, n}] = x.Text
	}
	for _, k := range slices.SortedFunc(maps.Keys(byN), func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) }) {
		v.order = append(v.order, byN[k])
	}
	if len(v.ports) == 0 {
		return nil, fmt.Errorf("el switch no listó ningún puerto")
	}
	// CDP aparte: si no se deja leer, la vista sirve igual (el principal escribe como siempre); a otro switch no se le escribe (cdp falso)
	names, e1 := e.Table(ctx, nameCDPOid)
	caps, e2 := e.Table(ctx, capacityCDPOid)
	oper, e3 := e.Table(ctx, operOid)
	v.cdp = e1 == nil && e2 == nil && e3 == nil
	if len(caps) == 0 {
		for _, p := range v.ports {
			if oper[p.ifIndex].Num == 1 {
				v.cdp = false
			}
		}
	}
	for i, c := range caps { // un vecino que dice ser switch: el puerto es un enlace entre switches (un AP dice «trans-bridge», no switch)
		if b := []byte(c.Text); len(b) == 4 && b[3]&0x08 != 0 {
			ifIndex, _, _ := strings.Cut(i, ".")
			// Only on a port configured as a trunk (1, or 5 without negotiating): on an access port the «switch» is the port's own
			// device, and saying so must not make its port untouchable (audit 0.3 E3). The operational state is not enough: a dynamic
			// port can be talked into trunking by that same device.
			if p, there := t[0][ifIndex]; there && portShape.MatchString(p.Text) && (t[6][ifIndex].Num == 1 || t[6][ifIndex].Num == 5) {
				v.links[p.Text] = cmp.Or(cdpName(names[i].Text), "otro switch")
			}
		}
	}
	for s, x := range t[3] {
		if n := snmp.Last(s); x.Num == 1 && (n < 1002 || n > 1005) { // 1002–1005: las de token ring que trae todo Cisco
			v.vlans[n] = true
		}
	}
	return v, nil
}

var (
	adminState   = map[int64]string{1: "arriba", 2: "apagado"}
	poeState     = map[int64]string{1: "prendido", 2: "apagado"}
	pairs        = []string{"1-2", "3-6", "4-5", "7-8"}
	pairState    = map[int64]string{2: "bien", 3: "sin terminar", 4: "no se puede medir", 5: "abierto", 6: "en corto", 7: "impedancia mala", 8: "roto", 9: "indeterminado"}
	pairUnit     = map[int64]string{2: "m", 3: "cm", 4: "km"}
	cableFailure = map[int64]string{3: "sin recursos en el switch", 4: "error interno del switch", 5: "ya hay una prueba corriendo", 6: "el puerto está apagado"}
)

// probarCable corre la prueba TDR. No cambia la configuración.
func testCable(ctx context.Context, e device, idx string, wait waiter, limitS int) (bool, string, []texts.Pair, error) {
	if err := e.Write(ctx, snmp.Change{OID: cableOid + ".1." + idx, Value: 1}); err != nil {
		return false, "", nil, err
	}
	term := false
	for range limitS {
		wait(ctx, time.Second)
		v, err := e.Read(ctx, cableOid+".1."+idx)
		if err != nil {
			return false, "", nil, err
		}
		if v.Num != 3 {
			term = true
			break
		}
	}
	if !term {
		return false, "la prueba no terminó a tiempo", nil, nil
	}
	v, err := e.Read(ctx, cableOid+".2."+idx)
	if err != nil {
		return false, "", nil, err
	}
	if v.Num != 1 {
		if t := cableFailure[v.Num]; t != "" {
			return false, t, nil, nil
		}
		return false, "el switch no pudo hacer la prueba", nil, nil
	}
	if v, err = e.Read(ctx, cableOid+".4."+idx); err != nil || v.Num != 1 {
		return false, "el switch no dejó resultado", nil, err
	}
	var t []string
	var pp []texts.Pair
	for i, pins := range pairs {
		var c [9]int64
		for _, n := range []int{3, 5, 7, 8} {
			x, err := e.Read(ctx, fmt.Sprintf("%s.%d.%s.%d", pairCableOid, n, idx, i+1))
			if err != nil {
				return false, "", nil, err
			}
			c[n] = x.Num
		}
		state, location := pairState[c[8]], ""
		if state == "" {
			state = "desconocido"
		}
		p := texts.Pair{Pins: pins, State: state}
		in := func(n int64, is string) {
			d := int(n)
			p.Distance, p.IsDistance = &d, &is
			if u := pairUnit[c[7]]; u != "" {
				p.Unit = &u
			}
		}
		if u := pairUnit[c[7]]; c[8] > 4 && c[5] >= 0 {
			location = fmt.Sprintf(" a %d %s", c[5], u)
			in(c[5], "falla")
		} else if c[3] >= 0 {
			location = fmt.Sprintf(" (%d %s)", c[3], u)
			in(c[3], "largo")
		}
		pp = append(pp, p)
		t = append(t, "par "+pins+" "+state+location)
	}
	return true, strings.Join(t, " · "), pp, nil
}

func archiveColumn(row, n int) string { return fmt.Sprintf("%s.%d.%d", archiveOid, n, row) }

func deleteArchive(ctx context.Context, e device, row int) {
	_ = e.Write(ctx, snmp.Change{OID: archiveColumn(row, 14), Value: 6})
}

// guardarConfig hace running → startup con una fila temporal de ccCopyTable, que se destruye siempre.
func saveConfig(ctx context.Context, e device, row int, wait waiter, limitS int) (string, error) {
	defer deleteArchive(context.WithoutCancel(ctx), e, row)
	if err := e.Write(ctx, snmp.Change{OID: archiveColumn(row, 3), Value: runningArchive}, snmp.Change{OID: archiveColumn(row, 4), Value: startArchive},
		snmp.Change{OID: archiveColumn(row, 14), Value: 4}); err != nil {
		return "", err
	}
	for range limitS {
		v, err := e.Read(ctx, archiveColumn(row, 10))
		if err != nil {
			return "", err
		}
		switch v.Num {
		case successArchive:
			return "", nil
		case failureArchive:
			return "el switch reportó falla al guardar", nil
		}
		wait(ctx, time.Second)
	}
	return "tiempo agotado esperando al switch", nil
}

// nombreCDP: what a neighbor says it is called, without control characters and at most 64 characters (it ends up in messages).
func cdpName(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 64 {
		s = string(r[:64])
	}
	return s
}
