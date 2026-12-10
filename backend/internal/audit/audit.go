// Package auditoria revisa una configuración guardada del switch contra una lista cerrada de reglas. No toca equipos.
package audit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Regla y qué la revisa.
type Rule struct {
	ID, Severity, Title, Why, TitleKey, WhyKey string
	review                                     func(*config) response
}

// Reglas, en orden (contrato/textos, auditoria.*).
var Rules = []Rule{
	{"S1", "high", "Comunidad SNMP v1 o v2c", "Una comunidad viaja en claro y quien la oiga puede usarla.", "audit.s1.title", "audit.s1.why", s1},
	{"S2", "high", "SNMPv3 sin cifrar", "Sin «priv» se puede leer lo que se pide y lo que contesta.", "audit.s2.title", "audit.s2.why", s2},
	{"S3", "high", "Escritura SNMP sin lista de acceso", "Cualquiera en la red puede probar esa credencial.", "audit.s3.title", "audit.s3.why", s3},
	{"S4", "high", "La vista de escritura alcanza un puerto intocable o todo el equipo", "Quien tenga la credencial podría cortar por donde se llega al servidor o a internet.", "audit.s4.title", "audit.s4.why", s4},
	{"S5", "high", "Entrada por Telnet", "La contraseña viaja en claro.", "audit.s5.title", "audit.s5.why", s5},
	{"S6", "high", "Entrada remota sin lista de acceso", "Se puede intentar entrar desde cualquier aparato de la casa.", "audit.s6.title", "audit.s6.why", s6},
	{"S7", "medium", "Página web sin cifrar", "La sesión de administración viaja en claro.", "audit.s7.title", "audit.s7.why", s7},
	{"S8", "high", "Contraseña en claro o reversible", "Con la configuración en la mano se lee la contraseña.", "audit.s8.title", "audit.s8.why", s8},
	{"S9", "medium", "Contraseña con un cifrado viejo", "El tipo 5 se prueba muy rápido si alguien tiene la configuración.", "audit.s9.title", "audit.s9.why", s9},
	{"S10", "high", "Entrada sin usuario", "No se sabe quién entró: todos comparten una contraseña.", "audit.s10.title", "audit.s10.why", s10},
	{"S11", "medium", "Una sesión que nunca se cierra sola", "Con exec-timeout 0 0, una consola abierta se queda abierta.", "audit.s11.title", "audit.s11.why", s11},
	{"S12", "medium", "SSH versión 1 permitido", "Es vulnerable; se fija la versión 2.", "audit.s12.title", "audit.s12.why", s12},
	{"S13", "medium", "Troncal con todas las VLAN", "Una troncal sin lista deja pasar también las que no hacen falta.", "audit.s13.title", "audit.s13.why", withPorts(s13)},
	{"S14", "medium", "Troncal con la VLAN nativa 1", "La VLAN 1 va sin etiqueta por la troncal.", "audit.s14.title", "audit.s14.why", withPorts(s14)},
	{"S15", "medium", "Puerto que negocia si es troncal", "Un aparato podría pedir ser troncal y ver otras VLAN.", "audit.s15.title", "audit.s15.why", withPorts(s15)},
	{"S16", "low", "Equipo final sin portfast", "Tarda medio minuto en tener red al conectarse.", "audit.s16.title", "audit.s16.why", withPorts(s16)},
	{"S17", "high", "Portfast hacia otro equipo de red", "Ahí un lazo tardaría en detenerse.", "audit.s17.title", "audit.s17.why", withPorts(s17)},
	{"S18", "medium", "Portfast sin protección contra lazos", "Si alguien conecta un switch en ese puerto, no se bloquea.", "audit.s18.title", "audit.s18.why", withPorts(s18)},
	{"S19", "medium", "Puerto libre prendido", "Quien se conecte ahí entra a la red de la casa.", "audit.s19.title", "audit.s19.why", withPorts(s19)},
	{"S20", "low", "Puerto en uso sin descripción, o que no dice quién está", "Al fallar cuesta saber qué hay del otro lado.", "audit.s20.title", "audit.s20.why", withPorts(s20)},
	{"S21", "medium", "Sin hora en los mensajes o sin reloj de red", "Los mensajes no se pueden ordenar con lo demás.", "audit.s21.title", "audit.s21.why", s21},
	{"S22", "medium", "Mensajes que no llegan al servidor", "Sin ellos no hay incidentes ni línea de tiempo.", "audit.s22.title", "audit.s22.why", s22},
	{"S23", "low", "Sin registro de comandos", "De un cambio hecho por consola solo se sabe que hubo uno.", "audit.s23.title", "audit.s23.why", s23},
	{"S24", "medium", "Lo que corre no es lo que está guardado", "Si se va la luz se pierde lo que no se guardó.", "audit.s24.title", "audit.s24.why", s24},
}

// Puerto es lo que se sabe de uno además de su configuración.
type Port struct {
	Up          bool
	DownS       int64 // hace cuánto está sin enlace; 0 si no se sabe
	Final       bool  // hay un solo equipo, y no es de red
	FromNetwork bool  // hay otro equipo de red (no un AP)
	IsAP        bool
	Untouchable bool
}

// Datos de una revisión. Puertos nulo: no se sabe qué hay conectado.
type Data struct {
	Lines, Capped []string // los mismos, uno a uno; solo los tapados se enseñan
	Ports         map[string]Port
	Pi            []string // con qué direcciones se llega al servidor; vacío si no se sabe
	// Protegidos: los de protegidos.json, con su ifIndex del switch. Lo que bloquean es lo que una vista de escritura debe excluir.
	Protected map[string]Protected
}

// Protegido: un puerto que la casa no deja tocar (o no del todo).
type Protected struct {
	IfIndex int      // el del switch; 0 si no se sabe (entonces no se exige nada de él)
	N       int      // el número de puerto (Gi0/N): índice de su PoE
	Blocks  []string // acciones de acciones.yaml
}

// Linea de la configuración, tapada.
type Timeline struct {
	N    int
	Text string
}

// Hallazgo de una regla que no se cumple.
type Finding struct {
	ID, Object, Port, Block string
	Lines                   []Timeline
	Missing                 bool
	Command                 []string
	Template                string
	Fingerprint             string // de los renglones de verdad: si cambian, es otro hallazgo
	raw                     []string
}

// Resultado de una regla: sin hallazgos y sin motivo, se cumple.
type Result struct {
	Rule
	Findings []Finding
	Reason   string // clave de por qué no se sabe
}

// Por qué no se sabe.
const (
	Factory       = "audit.reason.factory"
	TwoBackups    = "audit.reason.two_backups"
	UnknownSees   = "audit.reason.not_visible"
	NotRecognized = "audit.reason.not_recognized"
)

type line struct {
	n int // desde 0
	t string
}

type blk struct {
	line
	inside []line
}

type config struct {
	d      Data
	blocks []blk
}

type response struct {
	h      []Finding
	reason string
}

func split(d Data) *config {
	c := &config{d: d}
	end := "" // de un aviso: lo que dice dentro no es configuración
	for i, l := range d.Lines {
		l = strings.TrimRight(l, " \t")
		if end != "" {
			if strings.Contains(l, end) {
				end = ""
			}
			continue
		}
		if m := warning.FindStringSubmatch(l); m != nil {
			end = m[1]
			if !strings.HasPrefix(end, "^") {
				_, n := utf8.DecodeRuneInString(end)
				end = end[:n]
			}
			if strings.Contains(l[strings.Index(l, m[1])+len(end):], end) { // abre y cierra en el mismo renglón
				end = ""
			}
			continue
		}
		switch {
		case strings.TrimSpace(l) == "" || strings.HasPrefix(l, "!"):
		case l[0] == ' ' && len(c.blocks) > 0:
			b := &c.blocks[len(c.blocks)-1]
			b.inside = append(b.inside, line{i, strings.TrimSpace(l)})
		default:
			c.blocks = append(c.blocks, blk{line: line{i, strings.TrimSpace(l)}})
		}
	}
	return c
}

// Revisar todas las reglas.
func Review(d Data) []Result {
	c := split(d)
	var r []Result
	for _, x := range Rules {
		a := x.review(c)
		if len(a.h) > maxFindings {
			a.h = a.h[:maxFindings]
		}
		for i := range a.h {
			h := &a.h[i]
			h.ID = idOf(x.ID, h.Object)
			if slices.ContainsFunc(a.h[:i], func(o Finding) bool { return o.ID == h.ID }) { // del mismo objeto, otro renglón
				h.ID = h.ID[:min(len(h.ID), 50)] + "_" + cuts(append([]string{h.Block}, h.raw...)...)
			}
			for n := 2; slices.ContainsFunc(a.h[:i], func(o Finding) bool { return o.ID == h.ID }); n++ { // hasta repetido entero
				h.ID = h.ID[:min(len(h.ID), 58)] + "_" + strconv.Itoa(n)
			}
			h.Fingerprint = fingerprint(append(append([]string{h.ID, h.Block}, h.raw...), h.Command...)...)
			if len(h.Lines) > maxLines {
				h.Lines = h.Lines[:maxLines]
			}
		}
		if len(a.h) > 0 {
			a.reason = ""
		}
		r = append(r, Result{x, a.h, a.reason})
	}
	return r
}

func fingerprint(l ...string) string {
	s := sha256.Sum256([]byte(strings.Join(l, "\n")))
	return hex.EncodeToString(s[:])
}

func cuts(l ...string) string { return fingerprint(l...)[:8] }

// idDe un hallazgo: la regla y su objeto. Si el objeto no cabe tal cual, con su huella: dos objetos nunca comparten id.
func idOf(rule, object string) string {
	if object == "" {
		return rule
	}
	t := strings.NewReplacer("/", "-", " ", "_").Replace(object)
	if simple.MatchString(object) && len(t) <= 48 {
		return rule + "." + t
	}
	t = shape.ReplaceAllString(t, "_")
	return rule + "." + t[:min(len(t), 48)] + "_" + cuts(object)
}

var simple = regexp.MustCompile(`^(?:(?:Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)\d+(?:/\d+){1,2}|Po\d+|[A-Za-z0-9 -]+)$`)

const (
	maxFindings = 64 // por regla: una configuración rara no llena la memoria ni la pantalla
	maxLines    = 32 // por hallazgo
)

var warning = regexp.MustCompile(`^(?:banner \S+|menu \S+ title) (\^.|\S+)`)

var shape = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

var weight = map[string]float64{"high": 10, "medium": 4, "low": 1}

// Cuenta de lo revisado. Lo que no se sabe y lo silenciado no cuentan. Nota nula: nada que calificar.
func Account(l []Result, silenced func(Finding) bool) (reviewed, pass int, note *int) {
	var good, all float64
	for _, r := range l {
		if r.Reason != "" {
			continue
		}
		reviewed++
		live := slices.ContainsFunc(r.Findings, func(h Finding) bool { return !silenced(h) })
		if len(r.Findings) == 0 {
			pass++
			good += weight[r.Severity]
		} else if !live {
			continue
		}
		all += weight[r.Severity]
	}
	if all > 0 {
		n := int(math.Round(100 * good / all))
		note = &n
	}
	return reviewed, pass, note
}

// ── lo que usan las reglas ──────────────────────────────────────────────────

func (c *config) timeline(r line) Timeline {
	t := r.t
	if r.n < len(c.d.Capped) {
		t = c.d.Capped[r.n]
	}
	return Timeline{r.n + 1, t}
}

func (c *config) lines(l []line) (r []Timeline) {
	for _, x := range l {
		r = append(r, c.timeline(x))
	}
	return r
}

func raw(l []line) (r []string) {
	for _, x := range l {
		r = append(r, x.t)
	}
	return r
}

// generales que cumplen el patrón.
func (c *config) globals(p *regexp.Regexp) (r []line) {
	for _, b := range c.blocks {
		if p.MatchString(b.t) {
			r = append(r, b.line)
		}
	}
	return r
}

func (c *config) there(prefix string) bool {
	return slices.ContainsFunc(c.blocks, func(b blk) bool { return b.t == prefix || strings.HasPrefix(b.t, prefix+" ") })
}

// que empiezan así.
func (c *config) what(prefix string) (r []blk) {
	for _, b := range c.blocks {
		if strings.HasPrefix(b.t, prefix) {
			r = append(r, b)
		}
	}
	return r
}

func (b blk) con(p *regexp.Regexp) (r []line) {
	for _, x := range b.inside {
		if p.MatchString(x.t) {
			r = append(r, x)
		}
	}
	return r
}

func (b blk) says(t string) bool {
	return slices.ContainsFunc(b.inside, func(x line) bool { return x.t == t || strings.HasPrefix(x.t, t+" ") })
}

// en un bloque: los renglones que fallan, o el bloque mismo si falta algo.
func (c *config) en(b blk, object, port string, l []line, command ...string) Finding {
	h := Finding{Object: object, Port: port, Block: b.t, Lines: c.lines(l), Missing: len(l) == 0, Command: []string{}, raw: raw(l)}
	if len(command) > 0 {
		h.Command = append([]string{b.t}, command...)
	}
	return h
}

// general: sin bloque.
func (c *config) general(object string, l []line, command ...string) Finding {
	return Finding{Object: object, Lines: c.lines(l), Missing: len(l) == 0, Command: append([]string{}, command...), raw: raw(l)}
}

// libre: texto que escribió una persona; no configura nada.
var free = regexp.MustCompile(`^(?:description|remark|\d+ remark|name|title|hostname|alias|banner|snmp-server (?:contact|location|chassis-id)) `)

// todos los renglones que configuran algo, cada uno con su bloque.
func (c *config) all() (r []assigned) {
	for _, b := range c.blocks {
		if !free.MatchString(b.t) {
			r = append(r, assigned{b, b.line, true})
		}
		for _, x := range b.inside {
			if !free.MatchString(x.t) {
				r = append(r, assigned{b, x, false})
			}
		}
	}
	return r
}

type assigned struct {
	b       blk
	r       line
	general bool
}

// fisica: an IOS switch port, by its full or abbreviated name, with or without the stack member (Gi1/0/1). Audit 0.3 D1: only
// GigabitEthernetN/N used to be recognized, and the port rules said «cumple» on any other switch.
var physical = regexp.MustCompile(`^interface (FastEthernet|GigabitEthernet|TenGigabitEthernet|TwoGigabitEthernet|FiveGigabitEthernet|TwentyFiveGigE|` +
	`FortyGigabitEthernet|HundredGigE|Ethernet|Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)(\d+(?:/\d+){1,2})$`)

// corto: the abbreviation IOS uses for each port type (the one the switch reading uses too).
var short = map[string]string{"FastEthernet": "Fa", "GigabitEthernet": "Gi", "TenGigabitEthernet": "Te", "TwoGigabitEthernet": "Tw",
	"FiveGigabitEthernet": "Fi", "TwentyFiveGigE": "Twe", "FortyGigabitEthernet": "Fo", "HundredGigE": "Hu", "Ethernet": "Et"}

var added = regexp.MustCompile(`^interface Port-channel(\d+)$`)

// virtual: interfaces that are not switch ports (management, routing, app hosting); the port rules don't look at them.
var virtual = regexp.MustCompile(`^interface (Vlan|Loopback|Tunnel|Null|BDI|Dialer|Virtual-|NVI|Bluetooth|AppGigabitEthernet|Async|Group-Async)`)

// desconocidas: interfaces that look like ports but whose name isn't recognized. With any of them, the port rules can't say «cumple».
func (c *config) unknown() (r []string) {
	for _, b := range c.blocks {
		if strings.HasPrefix(b.t, "interface ") && !physical.MatchString(b.t) && !added.MatchString(b.t) && !virtual.MatchString(b.t) {
			r = append(r, b.t)
		}
	}
	return r
}

// conPuertos: a port rule that, with unrecognized interfaces and nothing found, says «no se sabe» instead of «cumple».
func withPorts(f func(*config) response) func(*config) response {
	return func(c *config) response {
		r := f(c)
		if len(r.h) == 0 && len(c.unknown()) > 0 {
			r.reason = NotRecognized
		}
		return r
	}
}

type iface struct {
	blk
	port string
}

func (c *config) interfaces() (r []iface) {
	for _, b := range c.blocks {
		if m := added.FindStringSubmatch(b.t); m != nil {
			r = append(r, iface{b, "Po" + m[1]})
		}
		if m := physical.FindStringSubmatch(b.t); m != nil {
			r = append(r, iface{b, cmp.Or(short[m[1]], m[1]) + m[2]})
		}
	}
	return r
}

func (i iface) trunk() bool { return i.says("switchport mode trunk") }
