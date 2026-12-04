package informes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
)

const (
	juntarS  = 900 // caídas a menos de 15 min son el mismo incidente
	margenS  = 180 // qué tan cerca de la caída cuenta lo demás
	fijosLuz = 3   // equipos fijos que se van a la vez
)

// PatronConfig es el aviso de que alguien cambió la configuración.
const PatronConfig = "SYS-5-CONFIG_I"

// PatronesIncidentes son los renglones de syslog que hacen falta.
var PatronesIncidentes = []string{"LINK-3-UPDOWN", "SYS-5-RESTART", "isjoin", PatronConfig}

var (
	enlaceSyslog = regexp.MustCompile(`Interface GigabitEthernet(\S+), changed state to (up|down)`)
	apFuera      = regexp.MustCompile(`AP Name: (\S+) .*Disjoin`)
	porConsola   = regexp.MustCompile(`Configured from \S+ by (\S+)(?: on \S+ \(([^)]+)\))?`)
	porSNMP      = regexp.MustCompile(`Configured from (\S+) by snmp`)
)

// Renglon de la línea de tiempo.
type Renglon struct {
	TS            int64
	Texto, Fuente string
	Textos        textos.Textos `json:"-"`
}

// Incidente con su causa más probable (no es certeza).
type Incidente struct {
	Inicio                int64
	Fin                   *int64
	Causa, Titulo, Porque string
	Linea                 []Renglon
	Textos                textos.Textos
}

// Accion hecha desde Tonatiuh (bitácora).
type Accion struct {
	TS                    int64
	Quien, Accion, Puerto string
}

// CambioConfig dice quién tocó la configuración del switch o del EWC.
type CambioConfig struct {
	Cuando        time.Time
	Emisor, Texto string
	Quien, Desde  *string
}

// CambiosConfig, del más nuevo al más viejo.
func CambiosConfig(mensajes []syslogred.Mensaje) []CambioConfig {
	r := []CambioConfig{}
	for _, m := range mensajes {
		if m.Cisco != PatronConfig {
			continue
		}
		c := CambioConfig{Cuando: m.Cuando().UTC(), Emisor: m.Equipo, Texto: m.Texto}
		if x := porSNMP.FindStringSubmatch(m.Texto); x != nil {
			quien := "snmp"
			c.Quien, c.Desde = &quien, &x[1]
		} else if x := porConsola.FindStringSubmatch(m.Texto); x != nil {
			c.Quien = &x[1]
			if x[2] != "" {
				c.Desde = &x[2]
			}
		}
		r = append(r, c)
	}
	slices.SortStableFunc(r, func(a, b CambioConfig) int { return b.Cuando.Compare(a.Cuando) })
	return r
}

type enlace struct {
	ts             int64
	puerto, estado string
}

type disparador struct {
	ini    int64
	fin    *int64
	tipo   string // puerto | switch | fijos | ap_fuera | internet
	objeto string
	macs   map[string]bool
}

type grupo struct {
	ini int64
	fin *int64
	d   []disparador
}

type contexto struct {
	b        Base
	enlaces  []enlace
	desc     map[string]string
	aps      map[string]string
	fijos    map[string]*inventario.Equipo
	acciones []Accion
	config   []CambioConfig
}

func leerMensajes(mensajes []syslogred.Mensaje) (en []enlace, reinicios []int64, fuera []enlace) {
	for _, m := range mensajes {
		ts := m.Cuando().Unix()
		delSwitch := m.Equipo == lectura.Principal // los de otro switch no son del principal, aunque digan lo mismo (1.12)
		switch {
		case m.Cisco == "LINK-3-UPDOWN" && !delSwitch, m.Cisco == "SYS-5-RESTART" && !delSwitch:
		case m.Cisco == "LINK-3-UPDOWN":
			if x := enlaceSyslog.FindStringSubmatch(m.Texto); x != nil {
				estado := "abajo"
				if x[2] == "up" {
					estado = "arriba"
				}
				en = append(en, enlace{ts, "Gi" + x[1], estado})
			}
		case m.Cisco == "SYS-5-RESTART":
			reinicios = append(reinicios, ts)
		default:
			if x := apFuera.FindStringSubmatch(m.Texto); x != nil {
				fuera = append(fuera, enlace{ts, x[1], ""})
			}
		}
	}
	return
}

// Incidentes de los últimos días, del más nuevo al más viejo. Los segundos exactos salen del syslog; el sondeo cubre lo que el syslog no trajo.
func (b Base) Incidentes(ctx context.Context, dias int, puertos []lectura.Puerto, mensajes []syslogred.Mensaje, acciones []Accion) ([]Incidente, error) {
	desde := b.ahora() - int64(dias)*series.Dia
	c := contexto{b: b, desc: map[string]string{}, aps: map[string]string{}, fijos: b.Inv.Fijos(), acciones: acciones, config: CambiosConfig(mensajes)}
	for _, p := range puertos {
		if c.desc[p.Puerto] = p.Descripcion; p.Descripcion == "" {
			c.desc[p.Puerto] = p.Puerto
		}
		if p.Vecino != nil {
			c.aps[p.Puerto] = p.Vecino.Nombre
		}
	}
	var reinicios []int64
	var fuera []enlace
	c.enlaces, reinicios, fuera = leerMensajes(mensajes)
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: desde, Hasta: b.ahora(), Tipos: []string{"puerto"}, Ascendente: true})
	if err != nil {
		return nil, err
	}
	for _, e := range ev {
		de, a := texto(e.De), texto(e.A)
		if !(de == "arriba" && a == "abajo" || de == "abajo" && a == "arriba") {
			continue
		}
		if !slices.ContainsFunc(c.enlaces, func(x enlace) bool {
			return x.puerto == e.Objeto && x.estado == a && x.ts-e.TS <= 120 && e.TS-x.ts <= 120
		}) {
			c.enlaces = append(c.enlaces, enlace{e.TS, e.Objeto, a})
		}
	}
	slices.SortStableFunc(c.enlaces, func(x, y enlace) int { return int(x.ts - y.ts) })
	d, err := c.disparadores(ctx, desde, reinicios, fuera)
	if err != nil {
		return nil, err
	}
	grupos := agrupar(d)
	r := []Incidente{}
	for _, g := range slices.Backward(grupos) {
		i, err := c.incidente(ctx, g)
		if err != nil {
			return nil, err
		}
		r = append(r, i)
	}
	return r, nil
}

// agrupar los disparadores en incidentes: a menos de juntarS del fin del grupo, o, si el grupo no ha acabado, de su último comienzo
// (1.16: uno sin fin no se traga lo de horas después).
func agrupar(d []disparador) []grupo {
	var grupos []grupo
	ultimo := int64(0)
	for _, x := range d {
		if n := len(grupos); n > 0 && (grupos[n-1].fin == nil && x.ini-ultimo <= juntarS || grupos[n-1].fin != nil && x.ini-*grupos[n-1].fin <= juntarS) {
			g := &grupos[n-1]
			g.d = append(g.d, x)
			if g.fin == nil || x.fin == nil {
				g.fin = nil
			} else if *x.fin > *g.fin {
				g.fin = x.fin
			}
			ultimo = max(ultimo, x.ini)
			continue
		}
		grupos = append(grupos, grupo{x.ini, x.fin, []disparador{x}})
		ultimo = x.ini
	}
	return grupos
}

func (c contexto) disparadores(ctx context.Context, desde int64, reinicios []int64, fuera []enlace) ([]disparador, error) {
	var d []disparador
	igual := func(t int64) *int64 { return &t }
	for _, e := range c.enlaces {
		if e.estado != "abajo" {
			continue
		}
		x := disparador{ini: e.ts, tipo: "puerto", objeto: e.puerto}
		for _, s := range c.enlaces {
			if s.puerto == e.puerto && s.estado == "arriba" && s.ts >= e.ts {
				x.fin = igual(s.ts)
				break
			}
		}
		d = append(d, x)
	}
	for _, ts := range reinicios {
		d = append(d, disparador{ini: ts, fin: igual(ts), tipo: "switch"})
	}
	ev, err := c.b.S.Eventos(ctx, series.FiltroEventos{Desde: desde, Hasta: c.b.ahora(), Tipos: []string{"desconecta"}, Ascendente: true})
	if err != nil {
		return nil, err
	}
	var masivas []disparador // se van varios equipos fijos a la vez
	for _, e := range ev {
		if c.fijos[e.Objeto] == nil {
			continue
		}
		if n := len(masivas); n > 0 && e.TS-masivas[n-1].ini <= margenS {
			masivas[n-1].macs[e.Objeto] = true
		} else {
			masivas = append(masivas, disparador{ini: e.TS, fin: igual(e.TS), tipo: "fijos", macs: map[string]bool{e.Objeto: true}})
		}
	}
	for _, m := range masivas {
		if len(m.macs) >= fijosLuz {
			d = append(d, m)
		}
	}
	for _, f := range fuera {
		d = append(d, disparador{ini: f.ts, fin: igual(f.ts), tipo: "ap_fuera", objeto: f.puerto})
	}
	tr, err := c.b.S.Metrica(ctx, "net.proveedor_falla", desde, c.b.ahora()+1)
	if err != nil {
		return nil, err
	}
	for i, t := range tr { // 2 o más lecturas seguidas sin internet y con el módem respondiendo
		if t.V != 1 || t.Hasta == t.Desde {
			continue
		}
		x := disparador{ini: t.Desde, tipo: "internet"}
		if i+1 < len(tr) {
			x.fin = igual(tr[i+1].Desde)
		} else if c.b.ahora()-t.Hasta > 300 { // dejó de medirse: no se sabe si sigue
			x.fin = igual(t.Hasta)
		}
		d = append(d, x)
	}
	d = slices.DeleteFunc(d, func(x disparador) bool { return x.ini < desde })
	slices.SortStableFunc(d, func(x, y disparador) int { return int(x.ini - y.ini) })
	return d, nil
}

func (c contexto) nombre(p string) string {
	if d, hay := c.desc[p]; hay && d != p {
		return d + " (" + p + ")"
	}
	return p
}

// puertos de los que habla un texto, con su descripción si la tienen.
func (c contexto) puertos(l ...string) []textos.Puerto {
	r := make([]textos.Puerto, len(l))
	for i, p := range l {
		r[i].Puerto = p
		if d, hay := c.desc[p]; hay && d != p {
			r[i].Descripcion = &d
		}
	}
	return r
}

func (c contexto) nombres(l []string) string {
	r := make([]string, len(l))
	for i, p := range l {
		r[i] = c.nombre(p)
	}
	return strings.Join(r, ", ")
}

func (c contexto) incidente(ctx context.Context, g grupo) (Incidente, error) {
	fin := c.b.ahora()
	if g.fin != nil {
		fin = *g.fin
	}
	a, z := g.ini-margenS, fin+margenS
	var caidos, rebotes, fuera []string
	caidas, tipos, idos := 0, map[string]bool{}, map[string]bool{}
	for _, x := range g.d {
		tipos[x.tipo] = true
		switch x.tipo {
		case "puerto":
			caidas++
			if !slices.Contains(caidos, x.objeto) {
				caidos = append(caidos, x.objeto)
			}
		case "fijos":
			for m := range x.macs {
				idos[m] = true
			}
		case "ap_fuera":
			fuera = append(fuera, x.objeto)
		}
	}
	for _, e := range c.enlaces {
		if a <= e.ts && e.ts <= z && e.estado == "arriba" && !slices.Contains(caidos, e.puerto) {
			rebotes = append(rebotes, e.puerto)
		}
	}
	slices.Sort(rebotes)
	rebotes = slices.Compact(rebotes)
	var cambios []Accion
	for _, x := range c.acciones {
		if a <= x.TS && x.TS <= z && slices.Contains(caidos, x.Puerto) && slices.Contains([]string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "probar_cable"}, x.Accion) {
			cambios = append(cambios, x)
		}
	}
	soloAP := len(caidos) > 0 && !slices.ContainsFunc(caidos, func(p string) bool { return c.aps[p] == "" })
	veces := ""
	if caidas > 1 {
		veces = fmt.Sprintf(" %d veces", caidas)
	}
	r := Incidente{Inicio: g.ini, Fin: g.fin, Linea: []Renglon{}}
	var tt, tp textos.Texto
	switch {
	case tipos["switch"]:
		r.Causa, r.Titulo, r.Porque = "switch", "Se reinició el switch", "El switch avisó que arrancó de nuevo."
		tt, tp = textos.T("incidente.switch.titulo"), textos.T("incidente.switch.porque")
	case len(cambios) > 0:
		r.Causa, r.Titulo = "cambio", "Cambio hecho desde Tonatiuh en "+c.nombre(cambios[0].Puerto)
		tt, tp = textos.T("incidente.cambio.titulo", "puerto", c.puertos(cambios[0].Puerto)), textos.T("incidente.cambio.porque", "accion", cambios[0].Accion)
		r.Porque = "En la bitácora hay «" + ordenes.Nombre(cambios[0].Accion) + "» en ese puerto a esa hora."
	case soloAP:
		n := make([]string, len(caidos))
		for i, p := range caidos {
			n[i] = c.aps[p]
		}
		r.Causa, r.Titulo, r.Porque = "ap", "Se cayó el AP "+strings.Join(n, ", ")+veces, "Solo se cayó el puerto del AP: el AP, su PoE o su cable."
		tt, tp = textos.T("incidente.ap.titulo", "aps", n, "n", caidas), textos.T("incidente.ap.porque")
	case len(idos) > 0 && len(caidos) > 0:
		r.Causa, r.Titulo = "luz", "Probable corte de luz"
		tt, tp = textos.T("incidente.luz.titulo"), textos.T("incidente.luz.porque", "caidos", c.puertos(caidos...), "n", len(idos))
		r.Porque = fmt.Sprintf("Se cayó %s y a la vez se fueron %d equipos fijos del Wi-Fi.", c.nombres(caidos), len(idos))
	case len(caidos) == 1:
		r.Causa, r.Titulo = "puerto", "Se cayó solo "+c.nombre(caidos[0])+veces
		tt, tp = textos.T("incidente.puerto.titulo", "puerto", c.puertos(caidos[0]), "n", caidas), textos.T("incidente.puerto.porque")
		r.Porque = "El resto de la red siguió. Lo más probable: ese equipo se reinició o perdió corriente, o su cable falla."
	case len(caidos) > 0:
		r.Causa, r.Titulo = "varios", "Se cayeron "+c.nombres(caidos)
		tt, tp = textos.T("incidente.varios.titulo", "puertos", c.puertos(caidos...)), textos.T("incidente.varios.porque")
		r.Porque = "Varios puertos, pero los equipos fijos del Wi-Fi siguieron: corriente de esos equipos o sus cables."
	case len(idos) > 0:
		r.Causa, r.Titulo = "fijos", fmt.Sprintf("Se fueron %d equipos fijos del Wi-Fi a la vez", len(idos))
		tt, tp = textos.T("incidente.fijos.titulo", "n", len(idos)), textos.T("incidente.fijos.porque")
		r.Porque = "Ningún puerto se cayó: luz en parte de la casa, o un problema del Wi-Fi."
	case tipos["internet"]:
		r.Causa, r.Titulo, r.Porque = "internet", "Sin internet", "El módem respondía pero internet no: lo más probable es Proveedor."
		tt, tp = textos.T("incidente.internet.titulo"), textos.T("incidente.internet.porque")
	default:
		slices.Sort(fuera)
		fuera = slices.Compact(fuera)
		r.Causa, r.Titulo = "ap_fuera", "El AP "+strings.Join(fuera, ", ")+" se desconectó del EWC"
		tt, tp = textos.T("incidente.ap_fuera.titulo", "aps", fuera), textos.T("incidente.ap_fuera.porque")
		r.Porque = "Su puerto no se cayó: el AP se reinició o perdió contacto con el controlador."
	}
	if len(rebotes) > 0 && len(caidos) > 0 {
		r.Porque += " Después rebotó " + c.nombres(rebotes) + "."
		r.Textos = textos.Textos{"titulo": tt, "porque.0": tp, "porque.1": textos.T("incidente.rebotes", "puertos", c.puertos(rebotes...))}
	} else {
		r.Textos = textos.Textos{"titulo": tt, "porque": tp}
	}
	return r, c.linea(ctx, &r, g, a, z, cambios)
}

func (c contexto) linea(ctx context.Context, r *Incidente, g grupo, a, z int64, cambios []Accion) error {
	pon := func(ts int64, t, f string, x textos.Texto) {
		r.Linea = append(r.Linea, Renglon{ts, t, f, textos.Textos{"texto": x}})
	}
	for _, e := range c.enlaces {
		if a <= e.ts && e.ts <= z {
			x := textos.T("incidente.linea.enlace_arriba", "puerto", c.puertos(e.puerto))
			if e.estado == "abajo" {
				x = textos.T("incidente.linea.enlace_abajo", "puerto", c.puertos(e.puerto))
			}
			pon(e.ts, c.nombre(e.puerto)+" "+e.estado, "switch", x)
		}
	}
	for _, x := range g.d {
		switch x.tipo {
		case "switch":
			pon(x.ini, "El switch arrancó", "switch", textos.T("incidente.linea.switch"))
		case "ap_fuera":
			pon(x.ini, "El AP "+x.objeto+" dejó el EWC", "ewc", textos.T("incidente.linea.ap_fuera", "ap", x.objeto))
		case "internet":
			pon(x.ini, "Sin internet, el módem responde", "internet", textos.T("incidente.linea.internet"))
		}
	}
	ev, err := c.b.S.Eventos(ctx, series.FiltroEventos{Desde: a, Hasta: z, Tipos: []string{"conecta", "desconecta"}, Ascendente: true})
	if err != nil {
		return err
	}
	for _, e := range ev {
		if f := c.fijos[e.Objeto]; f != nil {
			que, x := "volvió", textos.T("incidente.linea.volvio", "equipo", f.Nombre)
			if e.Tipo == "desconecta" {
				que, x = "se fue", textos.T("incidente.linea.se_fue", "equipo", f.Nombre)
			}
			pon(e.TS, f.Nombre+" "+que, "wifi", x)
		}
	}
	for _, m := range c.config {
		if t := m.Cuando.Unix(); a <= t && t <= z {
			quien, desde, x := "alguien", "", textos.T("incidente.linea.config_alguien", "emisor", m.Emisor)
			if m.Quien != nil {
				quien, x = *m.Quien, textos.T("incidente.linea.config", "quien", *m.Quien, "emisor", m.Emisor)
			}
			if m.Desde != nil {
				desde = " desde " + *m.Desde
				x = textos.T("incidente.linea.config_desde", "quien", quien, "emisor", m.Emisor, "desde", *m.Desde)
			}
			pon(t, quien+" cambió la configuración de "+m.Emisor+desde, "syslog", x)
		}
	}
	for _, x := range cambios {
		pon(x.TS, x.Quien+": "+ordenes.Nombre(x.Accion)+" "+x.Puerto, "bitácora", textos.T("incidente.linea.accion", "quien", x.Quien, "accion", x.Accion, "puerto", x.Puerto))
	}
	slices.SortStableFunc(r.Linea, func(x, y Renglon) int { return int(x.TS - y.TS) })
	return nil
}
