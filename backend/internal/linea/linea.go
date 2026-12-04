// Package linea une lo que se sabe de los cambios de configuración (respaldos, acciones, syslog, inventario) en una sola línea de tiempo. Solo calcula.
package linea

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

const (
	antesDe   = 2 * time.Second  // un CONFIG_I por SNMP es de la acción si llega desde aquí antes de que empiece…
	despuesDe = 10 * time.Second // …hasta aquí después de que acabe
	dentro    = time.Hour        // el aviso sale al dejar «conf t»: uno de hasta esto después pudo cambiar algo antes
	misma     = 5 * time.Minute  // entradas seguidas de la misma persona: una sesión
	efectoEn  = 2 * time.Minute  // lo que tarda en verse un efecto en el puerto
	maxFilas  = 40               // por cambio; lo demás se ve comparando
)

// Fila de una comparación.
type Fila struct {
	T      string
	A, B   *string
	NA, NB *int
}

// Bloque que cambió entre dos respaldos.
type Bloque struct {
	Nombre string // el renglón que lo encabeza; vacío: generales
	Filas  []Fila
}

// Accion hecha. Plan: de qué corrida; vacío si fue suelta.
type Accion struct {
	ID, Accion, Puerto, Antes, Despues, Quien, Desde, Plan, Plantilla string
	Inicio, Fin                                                       time.Time
	Fallo                                                             bool // no acabó bien; pudo haber escrito
}

// Config es un aviso del equipo de que alguien la cambió.
type Config struct {
	Equipo       string
	Cuando       time.Time
	Quien, Desde *string
	SNMP         bool
}

// Respaldo con lo que cambió desde el anterior.
type Respaldo struct {
	Equipo, ID string
	Tomado     time.Time
	Antes      string    // id del anterior; vacío si es el primero
	Igual      time.Time // hasta cuándo se sabe que seguía como el anterior
	Bloques    []Bloque
}

// Visto: a esa hora la configuración era igual al último respaldo.
type Visto struct {
	Equipo string
	Cuando time.Time
}

// Revision del inventario.
type Revision struct {
	ID, Quien, Resumen string
	Cuando             time.Time
}

// Efecto en un puerto.
type Efecto struct {
	N             int64
	Puerto, De, A string
	Cuando        time.Time
}

// Fuentes de todo lo que hay en el lapso, cada una en orden de tiempo.
type Fuentes struct {
	Acciones   []Accion
	Configs    []Config
	Respaldos  []Respaldo
	Vistos     []Visto
	Revisiones []Revision
	Efectos    []Efecto
	Otros      []Cambio  // ya hechos por quien los sabe
	Pi         []string  // desde dónde escribe Tonatiuh; vacío: no se sabe
	LeidoDesde time.Time // antes de esto, el syslog todavía no se lee
}

// Origen de donde salió.
type Origen struct {
	Tipo, Ref string
	Cuando    time.Time
}

// Candidato cuando pudo ser uno de varios.
type Candidato struct {
	Quien, Desde *string
	Cuando       time.Time
}

// NoSe por qué.
type NoSe struct {
	Campo, Motivo string
	T             textos.Texto
}

// Enlazado por hora y puerto.
type Enlazado struct {
	Cuando              time.Time
	Tipo, Puerto, Texto string
	T                   textos.Texto
}

// Cambio de la línea.
type Cambio struct {
	ID, Equipo, Carril, Tipo, Que, Puerto string
	EquipoID                              string // en el inventario; vacío si no aplica
	T                                     textos.Texto
	Cuando                                time.Time
	Hasta                                 *time.Time
	Quien, Desde                          *string
	Origenes                              []Origen
	Candidatos                            []Candidato
	Igual                                 bool
	SinComprobar                          bool // solo lo dice el syslog (1.16)
	Bloques                               []Bloque
	Corta                                 bool
	A, B                                  string
	NoSe                                  []NoSe
	Enlazados                             []Enlazado
	acciones                              []Accion
	sesion, fin                           time.Time // la última entrada, o cuándo acabó
}

// Orden en la línea: uno que solo se sabe que fue «entre» va donde se vio.
func (c Cambio) Orden() time.Time {
	if c.Hasta != nil {
		return *c.Hasta
	}
	return c.Cuando
}

func en(t, desde, hasta time.Time) bool { return !t.Before(desde) && !t.After(hasta) }

func puntero(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func sinSyslog() textos.Texto   { return textos.T("linea.motivo.sin_syslog") }
func noLoDice() textos.Texto    { return textos.T("linea.motivo.no_lo_dice") }
func varios() textos.Texto      { return textos.T("linea.motivo.varios") }
func sinRespaldo() textos.Texto { return textos.T("linea.motivo.sin_respaldo") }

var dicho = map[string]string{"linea.motivo.sin_syslog": "No hay mensaje del switch de ese cambio", "linea.motivo.no_lo_dice": "El mensaje del switch no lo dice", "linea.motivo.varios": "Hubo varios en ese lapso", "linea.motivo.sin_respaldo": "No hubo un respaldo entre medio", "linea.motivo.sin_probar": "Ese renglón no prueba quién fue", "linea.motivo.sin_leer": "Faltan por leer mensajes viejos del switch: vuelve a pedirla"}

func (c *Cambio) noSe(campo string, t textos.Texto) {
	c.NoSe = append(c.NoSe, NoSe{campo, dicho[t.Clave], t})
}

// Unir todo, del más nuevo al más viejo.
func Unir(f Fuentes) []Cambio {
	hechos := deAcciones(f.Acciones)
	var sesiones []Cambio
	for _, x := range f.Configs {
		if x.SNMP && x.Desde != nil && slices.Contains(f.Pi, *x.Desde) && deUna(hechos, x) {
			continue
		}
		if n := len(sesiones); n > 0 {
			u := &sesiones[n-1]
			if u.Equipo == x.Equipo && igual(u.Candidatos[0].Quien, x.Quien) && igual(u.Candidatos[0].Desde, x.Desde) && x.Cuando.Sub(u.sesion) < misma {
				u.sesion = x.Cuando
				u.Origenes = append(u.Origenes, Origen{"syslog", "SYS-5-CONFIG_I", x.Cuando})
				continue
			}
		}
		s := Cambio{ID: fmt.Sprintf("s-%s-%d", x.Equipo, x.Cuando.UnixNano()), Equipo: x.Equipo, Carril: "configuracion", Tipo: "sesion", Cuando: x.Cuando, sesion: x.Cuando, Candidatos: []Candidato{{x.Quien, x.Desde, x.Cuando}}, Origenes: []Origen{{"syslog", "SYS-5-CONFIG_I", x.Cuando}}}
		sesiones = append(sesiones, s)
	}
	var sueltos []Cambio
	for _, r := range f.Respaldos {
		sueltos = append(sueltos, repartir(r, hechos, sesiones, f.LeidoDesde)...)
	}
	for i := range sesiones {
		cerrarSesion(&sesiones[i], f)
	}
	for i := range hechos {
		sinRenglones(&hechos[i])
	}
	l := slices.Concat(hechos, sesiones, sueltos)
	enlazar(l, f)
	for _, r := range f.Revisiones {
		l = append(l, Cambio{ID: "i-" + r.ID, Equipo: "switch", Carril: "otros", Tipo: "inventario", Cuando: r.Cuando, Que: r.Resumen, T: textos.T("linea.enlazado.inventario", "resumen", r.Resumen), Quien: puntero(r.Quien), Origenes: []Origen{{"revision", r.ID, r.Cuando}}})
	}
	for _, e := range f.Efectos {
		t, x := e.texto()
		l = append(l, Cambio{ID: "e-" + strconv.FormatInt(e.N, 10), Equipo: "switch", Carril: "otros", Tipo: "efecto", Cuando: e.Cuando, Que: t, T: x, Puerto: e.Puerto, Origenes: []Origen{{"evento", strconv.FormatInt(e.N, 10), e.Cuando}}})
	}
	l = append(l, f.Otros...)
	for i := range l { // sin autenticación: hasta que algo leído lo confirme (la configuración vista o renglones de un respaldo)
		c := &l[i]
		c.SinComprobar = len(c.Origenes) > 0 && !c.Igual && len(c.Bloques) == 0 && !slices.ContainsFunc(c.Origenes, func(o Origen) bool { return o.Tipo != "syslog" })
	}
	slices.SortStableFunc(l, func(a, b Cambio) int { return cmp.Or(b.Orden().Compare(a.Orden()), cmp.Compare(b.ID, a.ID)) })
	return l
}

func igual(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// deAcciones: cada acción es un cambio; las de una misma corrida de un plan, uno solo. La prueba de cable no cambia nada.
func deAcciones(as []Accion) (l []Cambio) {
	planes := map[string]int{}
	for _, a := range as {
		if a.Accion == "probar_cable" {
			continue
		}
		f := Fila{T: "cambia", A: puntero(a.Antes), B: puntero(a.Despues)}
		filas := []Fila{f}
		switch {
		case f.A == nil:
			f.T = "agrega"
		case f.B == nil:
			f.T = "quita"
		}
		filas[0] = f
		if a.Fallo { // lo que dice que leyó puede no ser lo que quedó
			filas = nil
		}
		if i, hay := planes[a.Plan]; a.Plan != "" && hay {
			l[i].fin, l[i].acciones = a.Fin, append(l[i].acciones, a)
			l[i].Bloques[0].Filas = append(l[i].Bloques[0].Filas, filas...)
			l[i].Origenes = append(l[i].Origenes, Origen{"accion", a.ID, a.Fin})
			continue
		}
		c := Cambio{ID: "a-" + a.ID, Equipo: "switch", Carril: "configuracion", Tipo: "accion", Cuando: a.Fin, sesion: a.Inicio, fin: a.Fin, Quien: puntero(a.Quien), Desde: puntero(a.Desde), Puerto: a.Puerto, Origenes: []Origen{{"accion", a.ID, a.Fin}}}
		switch {
		case a.Accion == "guardar":
			c.Tipo, c.Que, c.T = "guardado", "Se guardó la configuración", textos.T("linea.guardado")
		case a.Plan != "":
			nombre, t := "Para PC", textos.T("plantilla.pc.nombre")
			if a.Plantilla == "ap" {
				nombre, t = "Para AP", textos.T("plantilla.ap.nombre")
			}
			planes[a.Plan] = len(l)
			c.ID, c.Tipo, c.Que, c.T = "p-"+a.Plan, "plan", nombre+" en "+a.Puerto, textos.T("linea.plan", "plantilla", t, "puerto", a.Puerto)
			c.Origenes = append([]Origen{{"plan", a.Plan, a.Fin}}, c.Origenes...)
			c.Bloques = []Bloque{{interfaz(a.Puerto), filas}}
		default:
			c.Que, c.T = ordenes.Nombre(a.Accion)+" en "+a.Puerto, textos.T("linea.accion", "accion", a.Accion, "puerto", a.Puerto)
			c.Bloques = []Bloque{{interfaz(a.Puerto), filas}}
			if a.Fallo {
				c.Que, c.T = c.Que+", que no acabó bien", textos.T("linea.accion_fallo", "accion", a.Accion, "puerto", a.Puerto)
				c.Bloques = nil
			}
		}
		c.acciones = append(c.acciones, a)
		l = append(l, c)
	}
	return l
}

func interfaz(puerto string) string {
	return "interface " + strings.Replace(puerto, "Gi", "GigabitEthernet", 1)
}

var formaInterfaz = regexp.MustCompile(`^interface GigabitEthernet(\d+/\d+)$`)

func puertoDe(bloque string) string {
	if m := formaInterfaz.FindStringSubmatch(bloque); m != nil {
		return "Gi" + m[1]
	}
	return ""
}

// deUna: un aviso por SNMP de la hora de una acción es esa acción.
func deUna(l []Cambio, x Config) bool {
	for i := range l {
		if x.Equipo == l[i].Equipo && en(x.Cuando, l[i].sesion.Add(-antesDe), l[i].fin.Add(despuesDe)) {
			l[i].Origenes = append(l[i].Origenes, Origen{"syslog", "SYS-5-CONFIG_I", x.Cuando})
			return true
		}
	}
	return false
}

// explica: ¿ese renglón es lo que la acción dejó?
func (a Accion) explica(f Fila) bool {
	ver := func(s *string) string {
		if s == nil {
			return ""
		}
		return strings.TrimSpace(*s)
	}
	x, y := ver(f.A), ver(f.B)
	algo := func(p string) bool { return strings.HasPrefix(x, p) || strings.HasPrefix(y, p) }
	switch a.Accion {
	case "descripcion":
		return a.Despues == "" && y == "" && algo("description ") || y == "description "+a.Despues
	case "vlan":
		return y == "switchport access vlan "+a.Despues || y == "" && a.Despues == "1" && algo("switchport access vlan ")
	case "apagar":
		return y == "shutdown"
	case "prender", "bounce":
		return x == "shutdown" && y == "" || y == "no shutdown"
	case "poe_apagar":
		return y == "power inline never"
	case "poe_prender":
		return x == "power inline never" && y != x
	}
	return false
}

// repartir lo que cambió entre dos respaldos. Autor solo si lo prueba lo que hizo Tonatiuh y nadie más pudo; lo que dice el syslog son candidatos.
func repartir(r Respaldo, hechos, sesiones []Cambio, leidoDesde time.Time) (l []Cambio) {
	if r.Antes == "" {
		return nil
	}
	var suyas []int
	for i, s := range sesiones {
		if s.Equipo == r.Equipo && s.sesion.After(r.Igual) && !s.Cuando.After(r.Tomado.Add(dentro)) {
			suyas = append(suyas, i)
		}
	}
	completo := !r.Igual.Before(leidoDesde)
	for n, b := range r.Bloques {
		p := puertoDe(b.Nombre)
		var propias []int // lo que Tonatiuh hizo o intentó en ese puerto
		for i, h := range hechos {
			if p != "" && r.Equipo == "switch" && h.Puerto == p && h.fin.After(r.Igual) && !h.sesion.After(r.Tomado) {
				propias = append(propias, i)
			}
		}
		explica := explican(hechos, propias, b)
		solo := completo && explica && len(suyas) == 0
		if solo && len(propias) == 1 {
			h := &hechos[propias[0]]
			h.A, h.B, h.Bloques = r.Antes, r.ID, []Bloque{b}
			h.Origenes = append(h.Origenes, Origen{"respaldo", r.ID, r.Tomado})
			continue
		}
		hasta := r.Tomado
		c := Cambio{ID: fmt.Sprintf("r-%s-%s-%d-%s", r.Equipo, r.ID, n, limpio(b.Nombre)), Equipo: r.Equipo, Carril: "configuracion", Tipo: "renglones", Cuando: r.Igual, Hasta: &hasta, Puerto: p, Bloques: []Bloque{b}, A: r.Antes, B: r.ID, Origenes: []Origen{{"respaldo", r.ID, r.Tomado}}}
		que := nombreDe(b)
		if solo && mismoQuien(hechos, propias) {
			c.Quien = hechos[propias[0]].Quien
			c.Que, c.T = fmt.Sprintf("Cambió %s, por %s", que, *c.Quien), textos.T("linea.cambio", "que", que, "quien", *c.Quien)
			for _, i := range propias {
				c.Origenes = append(c.Origenes, hechos[i].Origenes[0])
			}
			l = append(l, c)
			continue
		}
		for _, i := range suyas {
			c.Candidatos = append(c.Candidatos, sesiones[i].Candidatos...)
			c.Origenes = append(c.Origenes, sesiones[i].Origenes[0])
		}
		for _, i := range propias {
			if h := hechos[i]; explica || dudosa(h, b) {
				c.Candidatos = append(c.Candidatos, Candidato{h.Quien, h.Desde, h.Cuando})
				c.Origenes = append(c.Origenes, h.Origenes[0])
			}
		}
		k := len(c.Candidatos)
		c.Que, c.T = fmt.Sprintf("Cambió %s; pudo ser uno de %d", que, k), textos.T("linea.uno_de", "que", que, "n", k)
		switch {
		case !completo, k == 0:
			c.Que, c.T = "Cambió "+que+"; no se sabe quién", textos.T("linea.no_se_sabe", "que", que)
			if c.noSe("quien", sinSyslog()); !completo {
				c.NoSe = nil
				c.noSe("quien", textos.T("linea.motivo.sin_leer"))
			}
		case k == 1:
			c.Que = "Cambió " + que + "; hay un candidato, sin probar"
			c.noSe("quien", textos.T("linea.motivo.sin_probar"))
		default:
			c.noSe("quien", varios())
		}
		l = append(l, c)
	}
	return l
}

// clase de lo que una acción cambia: de cada una solo vale la última.
func (a Accion) clase() string {
	switch a.Accion {
	case "apagar", "prender", "bounce":
		return "puerto"
	case "poe_apagar", "poe_prender", "poe_reiniciar":
		return "poe"
	}
	return a.Accion
}

// explican: ¿cada renglón es justo lo que dejó la última acción de su clase, y ninguna falló?
func explican(hechos []Cambio, cuales []int, b Bloque) bool {
	ultima := map[string]Accion{}
	for _, i := range cuales {
		for _, a := range hechos[i].acciones {
			if a.Fallo {
				return false
			}
			if u, hay := ultima[a.clase()]; !hay || !a.Fin.Before(u.Fin) {
				ultima[a.clase()] = a
			}
		}
	}
	for _, f := range b.Filas {
		bien := false
		for _, a := range ultima {
			bien = bien || a.explica(f)
		}
		if !bien {
			return false
		}
	}
	return len(ultima) > 0
}

// dudosa: con sesiones o fallas de por medio, también pudo ser esta. Una que ya no manda y acabó bien, no.
func dudosa(h Cambio, b Bloque) bool {
	for _, a := range h.acciones {
		if a.Fallo {
			return true
		}
		if slices.ContainsFunc(b.Filas, a.explica) {
			return true
		}
	}
	return false
}

func mismoQuien(hechos []Cambio, cuales []int) bool {
	for _, i := range cuales {
		if hechos[i].Quien == nil || !igual(hechos[i].Quien, hechos[cuales[0]].Quien) {
			return false
		}
	}
	return len(cuales) > 0
}

func nombreDe(b Bloque) string {
	if p := puertoDe(b.Nombre); p != "" {
		return p
	}
	if b.Nombre != "" {
		return b.Nombre
	}
	for _, f := range b.Filas { // un renglón general: él mismo
		if x := cmp.Or(f.B, f.A); x != nil {
			return strings.TrimSpace(*x)
		}
	}
	return ""
}

var noSirve = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func limpio(s string) string {
	s = noSirve.ReplaceAllString(s, "-")
	return s[:min(len(s), 60)]
}

// cerrarSesion: alguien dejó «conf t». De qué cambió solo se afirma que quedó igual, y solo con la configuración vista antes de entrar y después de salir.
func cerrarSesion(s *Cambio, f Fuentes) {
	s.noSe("quien", noLoDice())
	if s.Candidatos[0].Quien != nil {
		s.NoSe = nil
		s.noSe("quien", textos.T("linea.motivo.sin_probar"))
	}
	antes, despues, igual := false, time.Time{}, false
	for _, v := range f.Vistos {
		if v.Equipo != s.Equipo {
			continue
		}
		antes = antes || !v.Cuando.After(s.Cuando.Add(-dentro))
		if !v.Cuando.Before(s.sesion) && (despues.IsZero() || v.Cuando.Before(despues)) {
			despues, igual = v.Cuando, true
		}
	}
	for _, r := range f.Respaldos {
		if r.Equipo != s.Equipo {
			continue
		}
		antes = antes || !r.Tomado.After(s.Cuando.Add(-dentro))
		if !r.Tomado.Before(s.sesion) && (despues.IsZero() || !despues.Before(r.Tomado)) {
			despues, igual = r.Tomado, false
		}
		if r.Antes != "" && en(r.Tomado, s.Cuando.Add(-dentro), s.sesion) { // se vio otra cosa mientras pudo estar dentro
			antes = false
		}
	}
	if s.Igual = antes && igual; s.Igual {
		s.Que, s.T = "Se tocó y quedó igual, o se regresó", textos.T("linea.igual")
		return
	}
	if despues.IsZero() {
		s.noSe("bloques", sinRespaldo())
	} else {
		s.noSe("bloques", textos.T("linea.motivo.sin_probar"))
	}
	s.Que, s.T = "Alguien tocó la configuración", textos.T("linea.sesion_alguien")
}

// sinRenglones: lo que una acción dejó se sabe; los renglones, solo con un respaldo después.
func sinRenglones(c *Cambio) {
	if c.B == "" && c.Tipo != "guardado" { // también si lo de después no lo prueba
		c.noSe("bloques", sinRespaldo())
	}
}

func (e Efecto) texto() (string, textos.Texto) {
	return fmt.Sprintf("%s: %s → %s", e.Puerto, e.De, e.A), textos.T("linea.enlazado.puerto", "puerto", e.Puerto, "de", e.De, "a", e.A)
}

// enlazar por hora y puerto. Nunca cuenta como cambio de configuración.
func enlazar(l []Cambio, f Fuentes) {
	for i := range l {
		c := &l[i]
		if c.Hasta != nil || c.Puerto == "" || c.Tipo == "guardado" {
			continue
		}
		desde, hasta := c.Cuando, c.Cuando
		if !c.sesion.IsZero() && c.sesion.Before(desde) {
			desde = c.sesion
		}
		if c.fin.After(hasta) {
			hasta = c.fin
		}
		for _, e := range f.Efectos {
			if e.Puerto == c.Puerto && en(e.Cuando, desde.Add(-antesDe), hasta.Add(efectoEn)) {
				t, x := e.texto()
				c.Enlazados = append(c.Enlazados, Enlazado{e.Cuando, "efecto", e.Puerto, t, x})
			}
		}
	}
	for i := range l {
		n := 0
		for j, b := range l[i].Bloques {
			if n += len(b.Filas); n > maxFilas {
				l[i].Corta = true
				b.Filas = b.Filas[:max(0, len(b.Filas)-(n-maxFilas))]
				l[i].Bloques = append(slices.Clone(l[i].Bloques[:j]), b)
				if len(b.Filas) == 0 {
					l[i].Bloques = l[i].Bloques[:j]
				}
				break
			}
		}
	}
}

// Partir las diferencias por bloque: el renglón sin sangría que las encabeza.
func Partir(filas []Fila, json bool) (l []Bloque) {
	nivel := func(s *string) (string, bool) { // su encabezado, si lo es
		if s == nil || *s == "" {
			return "", false
		}
		if json {
			if m := formaJSON.FindStringSubmatch(*s); m != nil {
				return m[1], true
			}
			return "", false
		}
		return *s, (*s)[0] != ' ' && (*s)[0] != '!'
	}
	var a, b string
	for _, f := range filas {
		x, encA := nivel(f.A)
		y, encB := nivel(f.B)
		if encA {
			a = x
		}
		if encB {
			b = y
		}
		if f.T == "igual" {
			continue
		}
		nombre := b
		if f.B == nil {
			nombre = a
		}
		if (encA || encB) && !json && !strings.HasPrefix(nombre, "interface ") && !strings.HasPrefix(nombre, "line ") && !strings.HasPrefix(nombre, "router ") {
			nombre = "" // general
		}
		if n := len(l); n > 0 && l[n-1].Nombre == nombre {
			l[n-1].Filas = append(l[n-1].Filas, f)
			continue
		}
		l = append(l, Bloque{nombre, []Fila{f}})
	}
	return l
}

var formaJSON = regexp.MustCompile(`^ {1,2}"([^"]+)"`)
