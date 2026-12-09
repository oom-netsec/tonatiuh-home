package reports

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
)

const (
	mergeS     = 900 // caídas a menos de 15 min son el mismo incidente
	marginS    = 180 // qué tan cerca de la caída cuenta lo demás
	lightFixed = 3   // equipos fijos que se van a la vez
)

// PatronConfig es el aviso de que alguien cambió la configuración.
const ConfigPattern = "SYS-5-CONFIG_I"

// PatronesIncidentes son los renglones de syslog que hacen falta.
var IncidentsPatterns = []string{"LINK-3-UPDOWN", "SYS-5-RESTART", "isjoin", ConfigPattern}

var (
	syslogLink = regexp.MustCompile(`Interface GigabitEthernet(\S+), changed state to (up|down)`)
	outsideAp  = regexp.MustCompile(`AP Name: (\S+) .*Disjoin`)
	byConsole  = regexp.MustCompile(`Configured from \S+ by (\S+)(?: on \S+ \(([^)]+)\))?`)
	bySNMP     = regexp.MustCompile(`Configured from (\S+) by snmp`)
)

// Renglon de la línea de tiempo.
type Line struct {
	TS           int64
	Text, Source string
	Texts        texts.Texts `json:"-"`
}

// Incidente con su causa más probable (no es certeza).
type Incident struct {
	Start             int64
	End               *int64
	Cause, Title, Why string
	Timeline          []Line
	Texts             texts.Texts
}

// Accion hecha desde Tonatiuh (bitácora).
type Action struct {
	TS                int64
	Who, Action, Port string
}

// CambioConfig dice quién tocó la configuración del switch o del EWC.
type ConfigChange struct {
	When         time.Time
	Sender, Text string
	Who, Since   *string
}

// CambiosConfig, del más nuevo al más viejo.
func ConfigChanges(messages []syslogd.Message) []ConfigChange {
	r := []ConfigChange{}
	for _, m := range messages {
		if m.Cisco != ConfigPattern {
			continue
		}
		c := ConfigChange{When: m.When().UTC(), Sender: m.Device, Text: m.Text}
		if x := bySNMP.FindStringSubmatch(m.Text); x != nil {
			who := "snmp"
			c.Who, c.Since = &who, &x[1]
		} else if x := byConsole.FindStringSubmatch(m.Text); x != nil {
			c.Who = &x[1]
			if x[2] != "" {
				c.Since = &x[2]
			}
		}
		r = append(r, c)
	}
	slices.SortStableFunc(r, func(a, b ConfigChange) int { return b.When.Compare(a.When) })
	return r
}

type link struct {
	ts          int64
	port, state string
}

type trigger struct {
	ini    int64
	end    *int64
	typ    string // puerto | switch | fijos | ap_fuera | internet
	object string
	macs   map[string]bool
}

type group struct {
	ini int64
	end *int64
	d   []trigger
}

type ctxData struct {
	b       Base
	links   []link
	desc    map[string]string
	aps     map[string]string
	fixed   map[string]*inventory.Device
	actions []Action
	config  []ConfigChange
}

func readMessages(messages []syslogd.Message) (in []link, restarts []int64, outside []link) {
	for _, m := range messages {
		ts := m.When().Unix()
		fromSwitch := m.Device == reading.Main // los de otro switch no son del principal, aunque digan lo mismo
		switch {
		case m.Cisco == "LINK-3-UPDOWN" && !fromSwitch, m.Cisco == "SYS-5-RESTART" && !fromSwitch:
		case m.Cisco == "LINK-3-UPDOWN":
			if x := syslogLink.FindStringSubmatch(m.Text); x != nil {
				state := "abajo"
				if x[2] == "up" {
					state = "arriba"
				}
				in = append(in, link{ts, "Gi" + x[1], state})
			}
		case m.Cisco == "SYS-5-RESTART":
			restarts = append(restarts, ts)
		default:
			if x := outsideAp.FindStringSubmatch(m.Text); x != nil {
				outside = append(outside, link{ts, x[1], ""})
			}
		}
	}
	return
}

// Incidentes de los últimos días, del más nuevo al más viejo. Los segundos exactos salen del syslog; el sondeo cubre lo que el syslog no trajo.
func (b Base) Incidents(ctx context.Context, days int, ports []reading.Port, messages []syslogd.Message, actions []Action) ([]Incident, error) {
	since := b.now() - int64(days)*series.Day
	c := ctxData{b: b, desc: map[string]string{}, aps: map[string]string{}, fixed: b.Inv.Fixed(), actions: actions, config: ConfigChanges(messages)}
	for _, p := range ports {
		if c.desc[p.Port] = p.Description; p.Description == "" {
			c.desc[p.Port] = p.Port
		}
		if p.Neighbor != nil {
			c.aps[p.Port] = p.Neighbor.Name
		}
	}
	var restarts []int64
	var outside []link
	c.links, restarts, outside = readMessages(messages)
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: since, Until: b.now(), Types: []string{"puerto"}, Ascending: true})
	if err != nil {
		return nil, err
	}
	for _, e := range ev {
		de, a := text(e.De), text(e.A)
		if !(de == "arriba" && a == "abajo" || de == "abajo" && a == "arriba") {
			continue
		}
		if !slices.ContainsFunc(c.links, func(x link) bool {
			return x.port == e.Object && x.state == a && x.ts-e.TS <= 120 && e.TS-x.ts <= 120
		}) {
			c.links = append(c.links, link{e.TS, e.Object, a})
		}
	}
	slices.SortStableFunc(c.links, func(x, and link) int { return int(x.ts - and.ts) })
	d, err := c.triggers(ctx, since, restarts, outside)
	if err != nil {
		return nil, err
	}
	groups := groupBy(d)
	r := []Incident{}
	for _, g := range slices.Backward(groups) {
		i, err := c.incident(ctx, g)
		if err != nil {
			return nil, err
		}
		r = append(r, i)
	}
	return r, nil
}

// agrupar los disparadores en incidentes: a menos de juntarS del fin del grupo, o, si el grupo no ha acabado, de su último comienzo
// (uno sin fin no se traga lo de horas después).
func groupBy(d []trigger) []group {
	var groups []group
	last := int64(0)
	for _, x := range d {
		if n := len(groups); n > 0 && (groups[n-1].end == nil && x.ini-last <= mergeS || groups[n-1].end != nil && x.ini-*groups[n-1].end <= mergeS) {
			g := &groups[n-1]
			g.d = append(g.d, x)
			if g.end == nil || x.end == nil {
				g.end = nil
			} else if *x.end > *g.end {
				g.end = x.end
			}
			last = max(last, x.ini)
			continue
		}
		groups = append(groups, group{x.ini, x.end, []trigger{x}})
		last = x.ini
	}
	return groups
}

func (c ctxData) triggers(ctx context.Context, since int64, restarts []int64, outside []link) ([]trigger, error) {
	var d []trigger
	equal := func(t int64) *int64 { return &t }
	for _, e := range c.links {
		if e.state != "abajo" {
			continue
		}
		x := trigger{ini: e.ts, typ: "puerto", object: e.port}
		for _, s := range c.links {
			if s.port == e.port && s.state == "arriba" && s.ts >= e.ts {
				x.end = equal(s.ts)
				break
			}
		}
		d = append(d, x)
	}
	for _, ts := range restarts {
		d = append(d, trigger{ini: ts, end: equal(ts), typ: "switch"})
	}
	ev, err := c.b.S.Events(ctx, series.EventsFilter{Since: since, Until: c.b.now(), Types: []string{"desconecta"}, Ascending: true})
	if err != nil {
		return nil, err
	}
	var bulk []trigger // se van varios equipos fijos a la vez
	for _, e := range ev {
		if c.fixed[e.Object] == nil {
			continue
		}
		if n := len(bulk); n > 0 && e.TS-bulk[n-1].ini <= marginS {
			bulk[n-1].macs[e.Object] = true
		} else {
			bulk = append(bulk, trigger{ini: e.TS, end: equal(e.TS), typ: "fijos", macs: map[string]bool{e.Object: true}})
		}
	}
	for _, m := range bulk {
		if len(m.macs) >= lightFixed {
			d = append(d, m)
		}
	}
	for _, f := range outside {
		d = append(d, trigger{ini: f.ts, end: equal(f.ts), typ: "ap_fuera", object: f.port})
	}
	tr, err := c.b.S.Metric(ctx, "net.proveedor_falla", since, c.b.now()+1)
	if err != nil {
		return nil, err
	}
	for i, t := range tr { // 2 o más lecturas seguidas sin internet y con el módem respondiendo
		if t.V != 1 || t.Until == t.Since {
			continue
		}
		x := trigger{ini: t.Since, typ: "internet"}
		if i+1 < len(tr) {
			x.end = equal(tr[i+1].Since)
		} else if c.b.now()-t.Until > 300 { // dejó de medirse: no se sabe si sigue
			x.end = equal(t.Until)
		}
		d = append(d, x)
	}
	d = slices.DeleteFunc(d, func(x trigger) bool { return x.ini < since })
	slices.SortStableFunc(d, func(x, and trigger) int { return int(x.ini - and.ini) })
	return d, nil
}

func (c ctxData) name(p string) string {
	if d, there := c.desc[p]; there && d != p {
		return d + " (" + p + ")"
	}
	return p
}

// puertos de los que habla un texto, con su descripción si la tienen.
func (c ctxData) ports(l ...string) []texts.Port {
	r := make([]texts.Port, len(l))
	for i, p := range l {
		r[i].Port = p
		if d, there := c.desc[p]; there && d != p {
			r[i].Description = &d
		}
	}
	return r
}

func (c ctxData) names(l []string) string {
	r := make([]string, len(l))
	for i, p := range l {
		r[i] = c.name(p)
	}
	return strings.Join(r, ", ")
}

func (c ctxData) incident(ctx context.Context, g group) (Incident, error) {
	end := c.b.now()
	if g.end != nil {
		end = *g.end
	}
	a, z := g.ini-marginS, end+marginS
	var down, flaps, outside []string
	outages, types, gone := 0, map[string]bool{}, map[string]bool{}
	for _, x := range g.d {
		types[x.typ] = true
		switch x.typ {
		case "puerto":
			outages++
			if !slices.Contains(down, x.object) {
				down = append(down, x.object)
			}
		case "fijos":
			for m := range x.macs {
				gone[m] = true
			}
		case "ap_fuera":
			outside = append(outside, x.object)
		}
	}
	for _, e := range c.links {
		if a <= e.ts && e.ts <= z && e.state == "arriba" && !slices.Contains(down, e.port) {
			flaps = append(flaps, e.port)
		}
	}
	slices.Sort(flaps)
	flaps = slices.Compact(flaps)
	var changes []Action
	for _, x := range c.actions {
		if a <= x.TS && x.TS <= z && slices.Contains(down, x.Port) && slices.Contains([]string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "probar_cable"}, x.Action) {
			changes = append(changes, x)
		}
	}
	apOnly := len(down) > 0 && !slices.ContainsFunc(down, func(p string) bool { return c.aps[p] == "" })
	times := ""
	if outages > 1 {
		times = fmt.Sprintf(" %d veces", outages)
	}
	r := Incident{Start: g.ini, End: g.end, Timeline: []Line{}}
	var tt, tp texts.Text
	switch {
	case types["switch"]:
		r.Cause, r.Title, r.Why = "switch", "Se reinició el switch", "El switch avisó que arrancó de nuevo."
		tt, tp = texts.T("incidente.switch.titulo"), texts.T("incidente.switch.porque")
	case len(changes) > 0:
		r.Cause, r.Title = "cambio", "Cambio hecho desde Tonatiuh en "+c.name(changes[0].Port)
		tt, tp = texts.T("incidente.cambio.titulo", "puerto", c.ports(changes[0].Port)), texts.T("incidente.cambio.porque", "accion", changes[0].Action)
		r.Why = "En la bitácora hay «" + orders.Name(changes[0].Action) + "» en ese puerto a esa hora."
	case apOnly:
		n := make([]string, len(down))
		for i, p := range down {
			n[i] = c.aps[p]
		}
		r.Cause, r.Title, r.Why = "ap", "Se cayó el AP "+strings.Join(n, ", ")+times, "Solo se cayó el puerto del AP: el AP, su PoE o su cable."
		tt, tp = texts.T("incidente.ap.titulo", "aps", n, "n", outages), texts.T("incidente.ap.porque")
	case len(gone) > 0 && len(down) > 0:
		r.Cause, r.Title = "luz", "Probable corte de luz"
		tt, tp = texts.T("incidente.luz.titulo"), texts.T("incidente.luz.porque", "caidos", c.ports(down...), "n", len(gone))
		r.Why = fmt.Sprintf("Se cayó %s y a la vez se fueron %d equipos fijos del Wi-Fi.", c.names(down), len(gone))
	case len(down) == 1:
		r.Cause, r.Title = "puerto", "Se cayó solo "+c.name(down[0])+times
		tt, tp = texts.T("incidente.puerto.titulo", "puerto", c.ports(down[0]), "n", outages), texts.T("incidente.puerto.porque")
		r.Why = "El resto de la red siguió. Lo más probable: ese equipo se reinició o perdió corriente, o su cable falla."
	case len(down) > 0:
		r.Cause, r.Title = "varios", "Se cayeron "+c.names(down)
		tt, tp = texts.T("incidente.varios.titulo", "puertos", c.ports(down...)), texts.T("incidente.varios.porque")
		r.Why = "Varios puertos, pero los equipos fijos del Wi-Fi siguieron: corriente de esos equipos o sus cables."
	case len(gone) > 0:
		r.Cause, r.Title = "fijos", fmt.Sprintf("Se fueron %d equipos fijos del Wi-Fi a la vez", len(gone))
		tt, tp = texts.T("incidente.fijos.titulo", "n", len(gone)), texts.T("incidente.fijos.porque")
		r.Why = "Ningún puerto se cayó: luz en parte de la casa, o un problema del Wi-Fi."
	case types["internet"]:
		r.Cause, r.Title, r.Why = "internet", "Sin internet", "El módem respondía pero internet no: lo más probable es Proveedor."
		tt, tp = texts.T("incidente.internet.titulo"), texts.T("incidente.internet.porque")
	default:
		slices.Sort(outside)
		outside = slices.Compact(outside)
		r.Cause, r.Title = "ap_fuera", "El AP "+strings.Join(outside, ", ")+" se desconectó del EWC"
		tt, tp = texts.T("incidente.ap_fuera.titulo", "aps", outside), texts.T("incidente.ap_fuera.porque")
		r.Why = "Su puerto no se cayó: el AP se reinició o perdió contacto con el controlador."
	}
	if len(flaps) > 0 && len(down) > 0 {
		r.Why += " Después rebotó " + c.names(flaps) + "."
		r.Texts = texts.Texts{"titulo": tt, "porque.0": tp, "porque.1": texts.T("incidente.rebotes", "puertos", c.ports(flaps...))}
	} else {
		r.Texts = texts.Texts{"titulo": tt, "porque": tp}
	}
	return r, c.timeline(ctx, &r, g, a, z, changes)
}

func (c ctxData) timeline(ctx context.Context, r *Incident, g group, a, z int64, changes []Action) error {
	set := func(ts int64, t, f string, x texts.Text) {
		r.Timeline = append(r.Timeline, Line{ts, t, f, texts.Texts{"texto": x}})
	}
	for _, e := range c.links {
		if a <= e.ts && e.ts <= z {
			x := texts.T("incidente.linea.enlace_arriba", "puerto", c.ports(e.port))
			if e.state == "abajo" {
				x = texts.T("incidente.linea.enlace_abajo", "puerto", c.ports(e.port))
			}
			set(e.ts, c.name(e.port)+" "+e.state, "switch", x)
		}
	}
	for _, x := range g.d {
		switch x.typ {
		case "switch":
			set(x.ini, "El switch arrancó", "switch", texts.T("incidente.linea.switch"))
		case "ap_fuera":
			set(x.ini, "El AP "+x.object+" dejó el EWC", "ewc", texts.T("incidente.linea.ap_fuera", "ap", x.object))
		case "internet":
			set(x.ini, "Sin internet, el módem responde", "internet", texts.T("incidente.linea.internet"))
		}
	}
	ev, err := c.b.S.Events(ctx, series.EventsFilter{Since: a, Until: z, Types: []string{"conecta", "desconecta"}, Ascending: true})
	if err != nil {
		return err
	}
	for _, e := range ev {
		if f := c.fixed[e.Object]; f != nil {
			what, x := "volvió", texts.T("incidente.linea.volvio", "equipo", f.Name)
			if e.Type == "desconecta" {
				what, x = "se fue", texts.T("incidente.linea.se_fue", "equipo", f.Name)
			}
			set(e.TS, f.Name+" "+what, "wifi", x)
		}
	}
	for _, m := range c.config {
		if t := m.When.Unix(); a <= t && t <= z {
			who, since, x := "alguien", "", texts.T("incidente.linea.config_alguien", "emisor", m.Sender)
			if m.Who != nil {
				who, x = *m.Who, texts.T("incidente.linea.config", "quien", *m.Who, "emisor", m.Sender)
			}
			if m.Since != nil {
				since = " desde " + *m.Since
				x = texts.T("incidente.linea.config_desde", "quien", who, "emisor", m.Sender, "desde", *m.Since)
			}
			set(t, who+" cambió la configuración de "+m.Sender+since, "syslog", x)
		}
	}
	for _, x := range changes {
		set(x.TS, x.Who+": "+orders.Name(x.Action)+" "+x.Port, "bitácora", texts.T("incidente.linea.accion", "quien", x.Who, "accion", x.Action, "puerto", x.Port))
	}
	slices.SortStableFunc(r.Timeline, func(x, and Line) int { return int(x.TS - and.TS) })
	return nil
}
