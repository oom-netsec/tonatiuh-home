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
	{"S1", "alta", "Comunidad SNMP v1 o v2c", "Una comunidad viaja en claro y quien la oiga puede usarla.", "auditoria.s1.titulo", "auditoria.s1.porque", s1},
	{"S2", "alta", "SNMPv3 sin cifrar", "Sin «priv» se puede leer lo que se pide y lo que contesta.", "auditoria.s2.titulo", "auditoria.s2.porque", s2},
	{"S3", "alta", "Escritura SNMP sin lista de acceso", "Cualquiera en la red puede probar esa credencial.", "auditoria.s3.titulo", "auditoria.s3.porque", s3},
	{"S4", "alta", "La vista de escritura alcanza un puerto intocable o todo el equipo", "Quien tenga la credencial podría cortar por donde se llega al servidor o a internet.", "auditoria.s4.titulo", "auditoria.s4.porque", s4},
	{"S5", "alta", "Entrada por Telnet", "La contraseña viaja en claro.", "auditoria.s5.titulo", "auditoria.s5.porque", s5},
	{"S6", "alta", "Entrada remota sin lista de acceso", "Se puede intentar entrar desde cualquier aparato de la casa.", "auditoria.s6.titulo", "auditoria.s6.porque", s6},
	{"S7", "media", "Página web sin cifrar", "La sesión de administración viaja en claro.", "auditoria.s7.titulo", "auditoria.s7.porque", s7},
	{"S8", "alta", "Contraseña en claro o reversible", "Con la configuración en la mano se lee la contraseña.", "auditoria.s8.titulo", "auditoria.s8.porque", s8},
	{"S9", "media", "Contraseña con un cifrado viejo", "El tipo 5 se prueba muy rápido si alguien tiene la configuración.", "auditoria.s9.titulo", "auditoria.s9.porque", s9},
	{"S10", "alta", "Entrada sin usuario", "No se sabe quién entró: todos comparten una contraseña.", "auditoria.s10.titulo", "auditoria.s10.porque", s10},
	{"S11", "media", "Una sesión que nunca se cierra sola", "Con exec-timeout 0 0, una consola abierta se queda abierta.", "auditoria.s11.titulo", "auditoria.s11.porque", s11},
	{"S12", "media", "SSH versión 1 permitido", "Es vulnerable; se fija la versión 2.", "auditoria.s12.titulo", "auditoria.s12.porque", s12},
	{"S13", "media", "Troncal con todas las VLAN", "Una troncal sin lista deja pasar también las que no hacen falta.", "auditoria.s13.titulo", "auditoria.s13.porque", withPorts(s13)},
	{"S14", "media", "Troncal con la VLAN nativa 1", "La VLAN 1 va sin etiqueta por la troncal.", "auditoria.s14.titulo", "auditoria.s14.porque", withPorts(s14)},
	{"S15", "media", "Puerto que negocia si es troncal", "Un aparato podría pedir ser troncal y ver otras VLAN.", "auditoria.s15.titulo", "auditoria.s15.porque", withPorts(s15)},
	{"S16", "baja", "Equipo final sin portfast", "Tarda medio minuto en tener red al conectarse.", "auditoria.s16.titulo", "auditoria.s16.porque", withPorts(s16)},
	{"S17", "alta", "Portfast hacia otro equipo de red", "Ahí un lazo tardaría en detenerse.", "auditoria.s17.titulo", "auditoria.s17.porque", withPorts(s17)},
	{"S18", "media", "Portfast sin protección contra lazos", "Si alguien conecta un switch en ese puerto, no se bloquea.", "auditoria.s18.titulo", "auditoria.s18.porque", withPorts(s18)},
	{"S19", "media", "Puerto libre prendido", "Quien se conecte ahí entra a la red de la casa.", "auditoria.s19.titulo", "auditoria.s19.porque", withPorts(s19)},
	{"S20", "baja", "Puerto en uso sin descripción, o que no dice quién está", "Al fallar cuesta saber qué hay del otro lado.", "auditoria.s20.titulo", "auditoria.s20.porque", withPorts(s20)},
	{"S21", "media", "Sin hora en los mensajes o sin reloj de red", "Los mensajes no se pueden ordenar con lo demás.", "auditoria.s21.titulo", "auditoria.s21.porque", s21},
	{"S22", "media", "Mensajes que no llegan al servidor", "Sin ellos no hay incidentes ni línea de tiempo.", "auditoria.s22.titulo", "auditoria.s22.porque", s22},
	{"S23", "baja", "Sin registro de comandos", "De un cambio hecho por consola solo se sabe que hubo uno.", "auditoria.s23.titulo", "auditoria.s23.porque", s23},
	{"S24", "media", "Lo que corre no es lo que está guardado", "Si se va la luz se pierde lo que no se guardó.", "auditoria.s24.titulo", "auditoria.s24.porque", s24},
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
	Factory       = "auditoria.motivo.fabrica"
	TwoBackups    = "auditoria.motivo.dos_respaldos"
	UnknownSees   = "auditoria.motivo.no_se_ve"
	NotRecognized = "auditoria.motivo.no_reconocido"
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
			if slices.ContainsFunc(a.h[:i], func(or Finding) bool { return or.ID == h.ID }) { // del mismo objeto, otro renglón
				h.ID = h.ID[:min(len(h.ID), 50)] + "_" + cuts(append([]string{h.Block}, h.raw...)...)
			}
			for n := 2; slices.ContainsFunc(a.h[:i], func(or Finding) bool { return or.ID == h.ID }); n++ { // hasta repetido entero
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

var weight = map[string]float64{"alta": 10, "media": 4, "baja": 1}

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

func (b blk) with(p *regexp.Regexp) (r []line) {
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
func (c *config) in(b blk, object, port string, l []line, command ...string) Finding {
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
