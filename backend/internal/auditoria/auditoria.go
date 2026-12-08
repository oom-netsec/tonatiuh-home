// Package auditoria revisa una configuración guardada del switch contra una lista cerrada de reglas. No toca equipos.
package auditoria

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
type Regla struct {
	ID, Gravedad, Titulo, Porque, ClaveTitulo, ClavePorque string
	revisar                                                func(*config) respuesta
}

// Reglas, en orden (contrato/textos, auditoria.*).
var Reglas = []Regla{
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
	{"S13", "media", "Troncal con todas las VLAN", "Una troncal sin lista deja pasar también las que no hacen falta.", "auditoria.s13.titulo", "auditoria.s13.porque", conPuertos(s13)},
	{"S14", "media", "Troncal con la VLAN nativa 1", "La VLAN 1 va sin etiqueta por la troncal.", "auditoria.s14.titulo", "auditoria.s14.porque", conPuertos(s14)},
	{"S15", "media", "Puerto que negocia si es troncal", "Un aparato podría pedir ser troncal y ver otras VLAN.", "auditoria.s15.titulo", "auditoria.s15.porque", conPuertos(s15)},
	{"S16", "baja", "Equipo final sin portfast", "Tarda medio minuto en tener red al conectarse.", "auditoria.s16.titulo", "auditoria.s16.porque", conPuertos(s16)},
	{"S17", "alta", "Portfast hacia otro equipo de red", "Ahí un lazo tardaría en detenerse.", "auditoria.s17.titulo", "auditoria.s17.porque", conPuertos(s17)},
	{"S18", "media", "Portfast sin protección contra lazos", "Si alguien conecta un switch en ese puerto, no se bloquea.", "auditoria.s18.titulo", "auditoria.s18.porque", conPuertos(s18)},
	{"S19", "media", "Puerto libre prendido", "Quien se conecte ahí entra a la red de la casa.", "auditoria.s19.titulo", "auditoria.s19.porque", conPuertos(s19)},
	{"S20", "baja", "Puerto en uso sin descripción, o que no dice quién está", "Al fallar cuesta saber qué hay del otro lado.", "auditoria.s20.titulo", "auditoria.s20.porque", conPuertos(s20)},
	{"S21", "media", "Sin hora en los mensajes o sin reloj de red", "Los mensajes no se pueden ordenar con lo demás.", "auditoria.s21.titulo", "auditoria.s21.porque", s21},
	{"S22", "media", "Mensajes que no llegan al servidor", "Sin ellos no hay incidentes ni línea de tiempo.", "auditoria.s22.titulo", "auditoria.s22.porque", s22},
	{"S23", "baja", "Sin registro de comandos", "De un cambio hecho por consola solo se sabe que hubo uno.", "auditoria.s23.titulo", "auditoria.s23.porque", s23},
	{"S24", "media", "Lo que corre no es lo que está guardado", "Si se va la luz se pierde lo que no se guardó.", "auditoria.s24.titulo", "auditoria.s24.porque", s24},
}

// Puerto es lo que se sabe de uno además de su configuración.
type Puerto struct {
	Arriba    bool
	CaidoS    int64 // hace cuánto está sin enlace; 0 si no se sabe
	Final     bool  // hay un solo equipo, y no es de red
	DeRed     bool  // hay otro equipo de red (no un AP)
	EsAP      bool
	Intocable bool
}

// Datos de una revisión. Puertos nulo: no se sabe qué hay conectado.
type Datos struct {
	Renglones, Tapados []string // los mismos, uno a uno; solo los tapados se enseñan
	Puertos            map[string]Puerto
	Pi                 []string // con qué direcciones se llega al servidor; vacío si no se sabe
	// Protegidos: los de protegidos.json, con su ifIndex del switch. Lo que bloquean es lo que una vista de escritura debe excluir.
	Protegidos map[string]Protegido
}

// Protegido: un puerto que la casa no deja tocar (o no del todo).
type Protegido struct {
	IfIndex int      // el del switch; 0 si no se sabe (entonces no se exige nada de él)
	N       int      // el número de puerto (Gi0/N): índice de su PoE
	Bloquea []string // acciones de acciones.yaml
}

// Linea de la configuración, tapada.
type Linea struct {
	N     int
	Texto string
}

// Hallazgo de una regla que no se cumple.
type Hallazgo struct {
	ID, Objeto, Puerto, Bloque string
	Lineas                     []Linea
	Falta                      bool
	Comando                    []string
	Plantilla                  string
	Huella                     string // de los renglones de verdad: si cambian, es otro hallazgo
	crudas                     []string
}

// Resultado de una regla: sin hallazgos y sin motivo, se cumple.
type Resultado struct {
	Regla
	Hallazgos []Hallazgo
	Motivo    string // clave de por qué no se sabe
}

// Por qué no se sabe.
const (
	Fabrica      = "auditoria.motivo.fabrica"
	DosRespaldos = "auditoria.motivo.dos_respaldos"
	NoSeVe       = "auditoria.motivo.no_se_ve"
	NoReconocido = "auditoria.motivo.no_reconocido"
)

type renglon struct {
	n int // desde 0
	t string
}

type bloque struct {
	renglon
	dentro []renglon
}

type config struct {
	d       Datos
	bloques []bloque
}

type respuesta struct {
	h      []Hallazgo
	motivo string
}

func partir(d Datos) *config {
	c := &config{d: d}
	fin := "" // de un aviso: lo que dice dentro no es configuración
	for i, l := range d.Renglones {
		l = strings.TrimRight(l, " \t")
		if fin != "" {
			if strings.Contains(l, fin) {
				fin = ""
			}
			continue
		}
		if m := aviso.FindStringSubmatch(l); m != nil {
			fin = m[1]
			if !strings.HasPrefix(fin, "^") {
				_, n := utf8.DecodeRuneInString(fin)
				fin = fin[:n]
			}
			if strings.Contains(l[strings.Index(l, m[1])+len(fin):], fin) { // abre y cierra en el mismo renglón
				fin = ""
			}
			continue
		}
		switch {
		case strings.TrimSpace(l) == "" || strings.HasPrefix(l, "!"):
		case l[0] == ' ' && len(c.bloques) > 0:
			b := &c.bloques[len(c.bloques)-1]
			b.dentro = append(b.dentro, renglon{i, strings.TrimSpace(l)})
		default:
			c.bloques = append(c.bloques, bloque{renglon: renglon{i, strings.TrimSpace(l)}})
		}
	}
	return c
}

// Revisar todas las reglas.
func Revisar(d Datos) []Resultado {
	c := partir(d)
	var r []Resultado
	for _, x := range Reglas {
		a := x.revisar(c)
		if len(a.h) > maxHallazgos {
			a.h = a.h[:maxHallazgos]
		}
		for i := range a.h {
			h := &a.h[i]
			h.ID = idDe(x.ID, h.Objeto)
			if slices.ContainsFunc(a.h[:i], func(o Hallazgo) bool { return o.ID == h.ID }) { // del mismo objeto, otro renglón
				h.ID = h.ID[:min(len(h.ID), 50)] + "_" + corta(append([]string{h.Bloque}, h.crudas...)...)
			}
			for n := 2; slices.ContainsFunc(a.h[:i], func(o Hallazgo) bool { return o.ID == h.ID }); n++ { // hasta repetido entero
				h.ID = h.ID[:min(len(h.ID), 58)] + "_" + strconv.Itoa(n)
			}
			h.Huella = huella(append(append([]string{h.ID, h.Bloque}, h.crudas...), h.Comando...)...)
			if len(h.Lineas) > maxLineas {
				h.Lineas = h.Lineas[:maxLineas]
			}
		}
		if len(a.h) > 0 {
			a.motivo = ""
		}
		r = append(r, Resultado{x, a.h, a.motivo})
	}
	return r
}

func huella(l ...string) string {
	s := sha256.Sum256([]byte(strings.Join(l, "\n")))
	return hex.EncodeToString(s[:])
}

func corta(l ...string) string { return huella(l...)[:8] }

// idDe un hallazgo: la regla y su objeto. Si el objeto no cabe tal cual, con su huella: dos objetos nunca comparten id.
func idDe(regla, objeto string) string {
	if objeto == "" {
		return regla
	}
	t := strings.NewReplacer("/", "-", " ", "_").Replace(objeto)
	if simple.MatchString(objeto) && len(t) <= 48 {
		return regla + "." + t
	}
	t = forma.ReplaceAllString(t, "_")
	return regla + "." + t[:min(len(t), 48)] + "_" + corta(objeto)
}

var simple = regexp.MustCompile(`^(?:(?:Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)\d+(?:/\d+){1,2}|Po\d+|[A-Za-z0-9 -]+)$`)

const (
	maxHallazgos = 64 // por regla: una configuración rara no llena la memoria ni la pantalla
	maxLineas    = 32 // por hallazgo
)

var aviso = regexp.MustCompile(`^(?:banner \S+|menu \S+ title) (\^.|\S+)`)

var forma = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

var peso = map[string]float64{"alta": 10, "media": 4, "baja": 1}

// Cuenta de lo revisado. Lo que no se sabe y lo silenciado no cuentan. Nota nula: nada que calificar.
func Cuenta(l []Resultado, silenciado func(Hallazgo) bool) (revisadas, cumplen int, nota *int) {
	var bien, todo float64
	for _, r := range l {
		if r.Motivo != "" {
			continue
		}
		revisadas++
		vivos := slices.ContainsFunc(r.Hallazgos, func(h Hallazgo) bool { return !silenciado(h) })
		if len(r.Hallazgos) == 0 {
			cumplen++
			bien += peso[r.Gravedad]
		} else if !vivos {
			continue
		}
		todo += peso[r.Gravedad]
	}
	if todo > 0 {
		n := int(math.Round(100 * bien / todo))
		nota = &n
	}
	return revisadas, cumplen, nota
}

// ── lo que usan las reglas ──────────────────────────────────────────────────

func (c *config) linea(r renglon) Linea {
	t := r.t
	if r.n < len(c.d.Tapados) {
		t = c.d.Tapados[r.n]
	}
	return Linea{r.n + 1, t}
}

func (c *config) lineas(l []renglon) (r []Linea) {
	for _, x := range l {
		r = append(r, c.linea(x))
	}
	return r
}

func crudas(l []renglon) (r []string) {
	for _, x := range l {
		r = append(r, x.t)
	}
	return r
}

// generales que cumplen el patrón.
func (c *config) generales(p *regexp.Regexp) (r []renglon) {
	for _, b := range c.bloques {
		if p.MatchString(b.t) {
			r = append(r, b.renglon)
		}
	}
	return r
}

func (c *config) hay(prefijo string) bool {
	return slices.ContainsFunc(c.bloques, func(b bloque) bool { return b.t == prefijo || strings.HasPrefix(b.t, prefijo+" ") })
}

// que empiezan así.
func (c *config) que(prefijo string) (r []bloque) {
	for _, b := range c.bloques {
		if strings.HasPrefix(b.t, prefijo) {
			r = append(r, b)
		}
	}
	return r
}

func (b bloque) con(p *regexp.Regexp) (r []renglon) {
	for _, x := range b.dentro {
		if p.MatchString(x.t) {
			r = append(r, x)
		}
	}
	return r
}

func (b bloque) dice(t string) bool {
	return slices.ContainsFunc(b.dentro, func(x renglon) bool { return x.t == t || strings.HasPrefix(x.t, t+" ") })
}

// en un bloque: los renglones que fallan, o el bloque mismo si falta algo.
func (c *config) en(b bloque, objeto, puerto string, l []renglon, comando ...string) Hallazgo {
	h := Hallazgo{Objeto: objeto, Puerto: puerto, Bloque: b.t, Lineas: c.lineas(l), Falta: len(l) == 0, Comando: []string{}, crudas: crudas(l)}
	if len(comando) > 0 {
		h.Comando = append([]string{b.t}, comando...)
	}
	return h
}

// general: sin bloque.
func (c *config) general(objeto string, l []renglon, comando ...string) Hallazgo {
	return Hallazgo{Objeto: objeto, Lineas: c.lineas(l), Falta: len(l) == 0, Comando: append([]string{}, comando...), crudas: crudas(l)}
}

// libre: texto que escribió una persona; no configura nada.
var libre = regexp.MustCompile(`^(?:description|remark|\d+ remark|name|title|hostname|alias|banner|snmp-server (?:contact|location|chassis-id)) `)

// todos los renglones que configuran algo, cada uno con su bloque.
func (c *config) todos() (r []puesto) {
	for _, b := range c.bloques {
		if !libre.MatchString(b.t) {
			r = append(r, puesto{b, b.renglon, true})
		}
		for _, x := range b.dentro {
			if !libre.MatchString(x.t) {
				r = append(r, puesto{b, x, false})
			}
		}
	}
	return r
}

type puesto struct {
	b       bloque
	r       renglon
	general bool
}

// fisica: an IOS switch port, by its full or abbreviated name, with or without the stack member (Gi1/0/1). Audit 0.3 D1: only
// GigabitEthernetN/N used to be recognized, and the port rules said «cumple» on any other switch.
var fisica = regexp.MustCompile(`^interface (FastEthernet|GigabitEthernet|TenGigabitEthernet|TwoGigabitEthernet|FiveGigabitEthernet|TwentyFiveGigE|` +
	`FortyGigabitEthernet|HundredGigE|Ethernet|Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)(\d+(?:/\d+){1,2})$`)

// corto: the abbreviation IOS uses for each port type (the one the switch reading uses too).
var corto = map[string]string{"FastEthernet": "Fa", "GigabitEthernet": "Gi", "TenGigabitEthernet": "Te", "TwoGigabitEthernet": "Tw",
	"FiveGigabitEthernet": "Fi", "TwentyFiveGigE": "Twe", "FortyGigabitEthernet": "Fo", "HundredGigE": "Hu", "Ethernet": "Et"}

var agregada = regexp.MustCompile(`^interface Port-channel(\d+)$`)

// virtual: interfaces that are not switch ports (management, routing, app hosting); the port rules don't look at them.
var virtual = regexp.MustCompile(`^interface (Vlan|Loopback|Tunnel|Null|BDI|Dialer|Virtual-|NVI|Bluetooth|AppGigabitEthernet|Async|Group-Async)`)

// desconocidas: interfaces that look like ports but whose name isn't recognized. With any of them, the port rules can't say «cumple».
func (c *config) desconocidas() (r []string) {
	for _, b := range c.bloques {
		if strings.HasPrefix(b.t, "interface ") && !fisica.MatchString(b.t) && !agregada.MatchString(b.t) && !virtual.MatchString(b.t) {
			r = append(r, b.t)
		}
	}
	return r
}

// conPuertos: a port rule that, with unrecognized interfaces and nothing found, says «no se sabe» instead of «cumple».
func conPuertos(f func(*config) respuesta) func(*config) respuesta {
	return func(c *config) respuesta {
		r := f(c)
		if len(r.h) == 0 && len(c.desconocidas()) > 0 {
			r.motivo = NoReconocido
		}
		return r
	}
}

type interfaz struct {
	bloque
	puerto string
}

func (c *config) interfaces() (r []interfaz) {
	for _, b := range c.bloques {
		if m := agregada.FindStringSubmatch(b.t); m != nil {
			r = append(r, interfaz{b, "Po" + m[1]})
		}
		if m := fisica.FindStringSubmatch(b.t); m != nil {
			r = append(r, interfaz{b, cmp.Or(corto[m[1]], m[1]) + m[2]})
		}
	}
	return r
}

func (i interfaz) troncal() bool { return i.dice("switchport mode trunk") }
