package ejecutor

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
	"tonatiuh/backend/internal/textos"
)

// OIDs que el switch deja escribir (vista CASA-RW) y los de lectura que hacen falta para comprobar.
const (
	oidNombre       = ".1.3.6.1.2.1.31.1.1.1.1"
	oidAdmin        = ".1.3.6.1.2.1.2.2.1.7" // 1 arriba, 2 apagado
	oidOper         = ".1.3.6.1.2.1.2.2.1.8"
	oidAlias        = ".1.3.6.1.2.1.31.1.1.1.18"
	oidVLAN         = ".1.3.6.1.4.1.9.9.68.1.2.2.1.2"
	oidVLANs        = ".1.3.6.1.4.1.9.9.46.1.3.1.1.2"
	oidTroncal      = ".1.3.6.1.4.1.9.9.46.1.6.1.1.14"
	oidModo         = ".1.3.6.1.4.1.9.9.46.1.6.1.1.13" // lo configurado: 1 troncal, 2 acceso, 3 y 4 dinámico, 5 troncal sin negociar
	oidPoE          = ".1.3.6.1.2.1.105.1.1.1.3"       // 1 prendido, 2 apagado; índice 1.<puerto>
	oidPoEEst       = ".1.3.6.1.2.1.105.1.1.1.6"       // existe solo en puertos con PoE
	oidCopia        = ".1.3.6.1.4.1.9.9.96.1.1.1.1"    // ccCopyEntry: 2 protocolo, 3 origen, 4 destino, 5 servidor, 6 archivo, 10 estado, 14 fila
	oidCable        = ".1.3.6.1.4.1.9.9.390.1.2.1.1"   // TDR: 1 acción, 2 estado, 4 hay resultado
	oidCablePar     = ".1.3.6.1.4.1.9.9.390.1.2.2.1"   // por par: 3 largo, 5 falla, 7 unidad, 8 estado
	oidCDPNombre    = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6"  // cdpCacheDeviceId, índice <ifIndex>.<n>
	oidCDPCapacidad = ".1.3.6.1.4.1.9.9.23.1.2.1.1.9"  // cdpCacheCapabilities: 4 bytes; 0x08 = switch

	copiaArranque, copiaCorriendo = 3, 4
	copiaExito, copiaFalla        = 3, 4
)

// equipo es lo que el ejecutor necesita del switch; en pruebas, uno simulado por SNMPv3 de verdad.
type equipo interface {
	Leer(context.Context, string) (snmp.Valor, error)
	Tabla(context.Context, string) (map[string]snmp.Valor, error)
	Escribir(context.Context, ...snmp.Cambio) error
}

type puerto struct {
	Nombre       string
	ifIndex      string
	n            int
	troncal, poe bool
	// 1 prendido, 2 apagado, 0 no se sabe
	admin, poeAdmin int64
}

type vista struct {
	puertos map[string]puerto
	orden   []string
	vlans   map[int]bool
	enlaces map[string]string // puerto → el switch vecino (CDP con capacidad de switch)
	cdp     bool              // se pudo leer la tabla CDP (vacía con puertos arriba no cuenta: la vista no la deja ver)
	leida   time.Time
}

var formaPuerto = regexp.MustCompile(`^Gi(\d+)/(\d+)$`)

func leerVista(ctx context.Context, e equipo, ahora time.Time) (*vista, error) {
	var t [7]map[string]snmp.Valor
	for i, oid := range []string{oidNombre, oidTroncal, oidPoEEst, oidVLANs, oidAdmin, oidPoE, oidModo} {
		var err error
		if t[i], err = e.Tabla(ctx, oid); err != nil {
			return nil, err
		}
	}
	v := &vista{puertos: map[string]puerto{}, vlans: map[int]bool{}, enlaces: map[string]string{}, leida: ahora}
	porN := map[[2]int]string{}
	for idx, x := range t[0] {
		m := formaPuerto.FindStringSubmatch(x.Texto)
		if m == nil {
			continue // Vlan1 y Null0 no son puertos
		}
		mod, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		enPoE := fmt.Sprintf("1.%d", n)
		_, poe := t[2][enPoE]
		// shortcut: el grupo PoE 1 es el módulo 0 (Gi0/N); fuera de él no se sabe cuál es su grupo, y Gi1/3 apagaría el de Gi0/3 (B16).
		// Si llega un switch con más módulos, mapear por entPhysical.
		poe = poe && mod == 0
		p := puerto{x.Texto, idx, n, t[1][idx].Num == 1 || t[6][idx].Num == 1 || t[6][idx].Num == 5, poe, t[4][idx].Num, 0}
		if poe {
			p.poeAdmin = t[5][enPoE].Num
		}
		v.puertos[x.Texto] = p
		porN[[2]int{mod, n}] = x.Texto
	}
	for _, k := range slices.SortedFunc(maps.Keys(porN), func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) }) {
		v.orden = append(v.orden, porN[k])
	}
	if len(v.puertos) == 0 {
		return nil, fmt.Errorf("el switch no listó ningún puerto")
	}
	// CDP aparte: si no se deja leer, la vista sirve igual (el principal escribe como siempre); a otro switch no se le escribe (cdp falso)
	nombres, e1 := e.Tabla(ctx, oidCDPNombre)
	caps, e2 := e.Tabla(ctx, oidCDPCapacidad)
	oper, e3 := e.Tabla(ctx, oidOper)
	v.cdp = e1 == nil && e2 == nil && e3 == nil
	if len(caps) == 0 {
		for _, p := range v.puertos {
			if oper[p.ifIndex].Num == 1 {
				v.cdp = false
			}
		}
	}
	for i, c := range caps { // un vecino que dice ser switch: el puerto es un enlace entre switches (un AP dice «trans-bridge», no switch)
		if b := []byte(c.Texto); len(b) == 4 && b[3]&0x08 != 0 {
			ifIndex, _, _ := strings.Cut(i, ".")
			// Only on a port configured as a trunk (1, or 5 without negotiating): on an access port the «switch» is the port's own
			// device, and saying so must not make its port untouchable (audit 0.3 E3). The operational state is not enough: a dynamic
			// port can be talked into trunking by that same device.
			if p, hay := t[0][ifIndex]; hay && formaPuerto.MatchString(p.Texto) && (t[6][ifIndex].Num == 1 || t[6][ifIndex].Num == 5) {
				v.enlaces[p.Texto] = cmp.Or(nombreCDP(nombres[i].Texto), "otro switch")
			}
		}
	}
	for s, x := range t[3] {
		if n := snmp.Ultimo(s); x.Num == 1 && (n < 1002 || n > 1005) { // 1002–1005: las de token ring que trae todo Cisco
			v.vlans[n] = true
		}
	}
	return v, nil
}

var (
	estadoAdmin = map[int64]string{1: "arriba", 2: "apagado"}
	estadoPoE   = map[int64]string{1: "prendido", 2: "apagado"}
	pares       = []string{"1-2", "3-6", "4-5", "7-8"}
	estadoPar   = map[int64]string{2: "bien", 3: "sin terminar", 4: "no se puede medir", 5: "abierto", 6: "en corto", 7: "impedancia mala", 8: "roto", 9: "indeterminado"}
	unidadPar   = map[int64]string{2: "m", 3: "cm", 4: "km"}
	fallaCable  = map[int64]string{3: "sin recursos en el switch", 4: "error interno del switch", 5: "ya hay una prueba corriendo", 6: "el puerto está apagado"}
)

// probarCable corre la prueba TDR. No cambia la configuración.
func probarCable(ctx context.Context, e equipo, idx string, esperar esperador, limiteS int) (bool, string, []textos.Par, error) {
	if err := e.Escribir(ctx, snmp.Cambio{OID: oidCable + ".1." + idx, Valor: 1}); err != nil {
		return false, "", nil, err
	}
	termino := false
	for range limiteS {
		esperar(ctx, time.Second)
		v, err := e.Leer(ctx, oidCable+".1."+idx)
		if err != nil {
			return false, "", nil, err
		}
		if v.Num != 3 {
			termino = true
			break
		}
	}
	if !termino {
		return false, "la prueba no terminó a tiempo", nil, nil
	}
	v, err := e.Leer(ctx, oidCable+".2."+idx)
	if err != nil {
		return false, "", nil, err
	}
	if v.Num != 1 {
		if t := fallaCable[v.Num]; t != "" {
			return false, t, nil, nil
		}
		return false, "el switch no pudo hacer la prueba", nil, nil
	}
	if v, err = e.Leer(ctx, oidCable+".4."+idx); err != nil || v.Num != 1 {
		return false, "el switch no dejó resultado", nil, err
	}
	var t []string
	var pp []textos.Par
	for i, pines := range pares {
		var c [9]int64
		for _, n := range []int{3, 5, 7, 8} {
			x, err := e.Leer(ctx, fmt.Sprintf("%s.%d.%s.%d", oidCablePar, n, idx, i+1))
			if err != nil {
				return false, "", nil, err
			}
			c[n] = x.Num
		}
		estado, lugar := estadoPar[c[8]], ""
		if estado == "" {
			estado = "desconocido"
		}
		p := textos.Par{Pines: pines, Estado: estado}
		en := func(n int64, es string) {
			d := int(n)
			p.Distancia, p.DistanciaEs = &d, &es
			if u := unidadPar[c[7]]; u != "" {
				p.Unidad = &u
			}
		}
		if u := unidadPar[c[7]]; c[8] > 4 && c[5] >= 0 {
			lugar = fmt.Sprintf(" a %d %s", c[5], u)
			en(c[5], "falla")
		} else if c[3] >= 0 {
			lugar = fmt.Sprintf(" (%d %s)", c[3], u)
			en(c[3], "largo")
		}
		pp = append(pp, p)
		t = append(t, "par "+pines+" "+estado+lugar)
	}
	return true, strings.Join(t, " · "), pp, nil
}

func columnaCopia(fila, n int) string { return fmt.Sprintf("%s.%d.%d", oidCopia, n, fila) }

func borrarCopia(ctx context.Context, e equipo, fila int) {
	_ = e.Escribir(ctx, snmp.Cambio{OID: columnaCopia(fila, 14), Valor: 6})
}

// guardarConfig hace running → startup con una fila temporal de ccCopyTable, que se destruye siempre.
func guardarConfig(ctx context.Context, e equipo, fila int, esperar esperador, limiteS int) (string, error) {
	defer borrarCopia(context.WithoutCancel(ctx), e, fila)
	if err := e.Escribir(ctx, snmp.Cambio{OID: columnaCopia(fila, 3), Valor: copiaCorriendo}, snmp.Cambio{OID: columnaCopia(fila, 4), Valor: copiaArranque},
		snmp.Cambio{OID: columnaCopia(fila, 14), Valor: 4}); err != nil {
		return "", err
	}
	for range limiteS {
		v, err := e.Leer(ctx, columnaCopia(fila, 10))
		if err != nil {
			return "", err
		}
		switch v.Num {
		case copiaExito:
			return "", nil
		case copiaFalla:
			return "el switch reportó falla al guardar", nil
		}
		esperar(ctx, time.Second)
	}
	return "tiempo agotado esperando al switch", nil
}

// nombreCDP: what a neighbor says it is called, without control characters and at most 64 characters (it ends up in messages).
func nombreCDP(s string) string {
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
