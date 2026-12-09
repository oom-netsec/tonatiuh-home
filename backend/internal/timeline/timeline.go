// Package linea une lo que se sabe de los cambios de configuración (respaldos, acciones, syslog, inventario) en una sola línea de tiempo. Solo calcula.
package timeline

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

const (
	beforeOf = 2 * time.Second  // un CONFIG_I por SNMP es de la acción si llega desde aquí antes de que empiece…
	afterOf  = 10 * time.Second // …hasta aquí después de que acabe
	inside   = time.Hour        // el aviso sale al dejar «conf t»: uno de hasta esto después pudo cambiar algo antes
	same     = 5 * time.Minute  // entradas seguidas de la misma persona: una sesión
	effectIn = 2 * time.Minute  // lo que tarda en verse un efecto en el puerto
	maxRows  = 40               // por cambio; lo demás se ve comparando
)

// Fila de una comparación.
type Row struct {
	T      string
	A, B   *string
	NA, NB *int
}

// Bloque que cambió entre dos respaldos.
type Block struct {
	Name string // el renglón que lo encabeza; vacío: generales
	Rows []Row
}

// Accion hecha. Plan: de qué corrida; vacío si fue suelta.
type Action struct {
	ID, Action, Port, Before, After, Who, Since, Plan, Template string
	Start, End                                                  time.Time
	Failed                                                      bool // no acabó bien; pudo haber escrito
}

// Config es un aviso del equipo de que alguien la cambió.
type Config struct {
	Device     string
	When       time.Time
	Who, Since *string
	SNMP       bool
}

// Respaldo con lo que cambió desde el anterior.
type Backup struct {
	Device, ID string
	Taken      time.Time
	Before     string    // id del anterior; vacío si es el primero
	Same       time.Time // hasta cuándo se sabe que seguía como el anterior
	Blocks     []Block
}

// Visto: a esa hora la configuración era igual al último respaldo.
type Seen struct {
	Device string
	When   time.Time
}

// Revision del inventario.
type Revision struct {
	ID, Who, Summary string
	When             time.Time
}

// Efecto en un puerto.
type Effect struct {
	N           int64
	Port, De, A string
	When        time.Time
}

// Fuentes de todo lo que hay en el lapso, cada una en orden de tiempo.
type Sources struct {
	Actions   []Action
	Configs   []Config
	Backups   []Backup
	SeenAll   []Seen
	Revisions []Revision
	Effects   []Effect
	Others    []Change  // ya hechos por quien los sabe
	Pi        []string  // desde dónde escribe Tonatiuh; vacío: no se sabe
	ReadSince time.Time // antes de esto, el syslog todavía no se lee
}

// Origen de donde salió.
type Origin struct {
	Type, Ref string
	When      time.Time
}

// Candidato cuando pudo ser uno de varios.
type Candidate struct {
	Who, Since *string
	When       time.Time
}

// NoSe por qué.
type Unknown struct {
	Field, Reason string
	T             texts.Text
}

// Enlazado por hora y puerto.
type Linked struct {
	When             time.Time
	Type, Port, Text string
	T                texts.Text
}

// Cambio de la línea.
type Change struct {
	ID, Device, Lane, Type, What, Port string
	DeviceID                           string // en el inventario; vacío si no aplica
	T                                  texts.Text
	When                               time.Time
	Until                              *time.Time
	Who, Since                         *string
	Origins                            []Origin
	Candidates                         []Candidate
	Same                               bool
	NoCheck                            bool // solo lo dice el syslog
	Blocks                             []Block
	Cuts                               bool
	A, B                               string
	Unknown                            []Unknown
	Linked                             []Linked
	actions                            []Action
	session, end                       time.Time // la última entrada, o cuándo acabó
}

// Orden en la línea: uno que solo se sabe que fue «entre» va donde se vio.
func (c Change) Order() time.Time {
	if c.Until != nil {
		return *c.Until
	}
	return c.When
}

func in(t, since, until time.Time) bool { return !t.Before(since) && !t.After(until) }

func pointer(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func noSyslog() texts.Text { return texts.T("linea.motivo.sin_syslog") }
func notSays() texts.Text  { return texts.T("linea.motivo.no_lo_dice") }
func several() texts.Text  { return texts.T("linea.motivo.varios") }
func noBackup() texts.Text { return texts.T("linea.motivo.sin_respaldo") }

var said = map[string]string{"linea.motivo.sin_syslog": "No hay mensaje del switch de ese cambio", "linea.motivo.no_lo_dice": "El mensaje del switch no lo dice", "linea.motivo.varios": "Hubo varios en ese lapso", "linea.motivo.sin_respaldo": "No hubo un respaldo entre medio", "linea.motivo.sin_probar": "Ese renglón no prueba quién fue", "linea.motivo.sin_leer": "Faltan por leer mensajes viejos del switch: vuelve a pedirla"}

func (c *Change) unknown(field string, t texts.Text) {
	c.Unknown = append(c.Unknown, Unknown{field, said[t.Key], t})
}

// Unir todo, del más nuevo al más viejo.
func Join(f Sources) []Change {
	done := fromActions(f.Actions)
	var sessions []Change
	for _, x := range f.Configs {
		if x.SNMP && x.Since != nil && slices.Contains(f.Pi, *x.Since) && fromA(done, x) {
			continue
		}
		if n := len(sessions); n > 0 {
			u := &sessions[n-1]
			if u.Device == x.Device && equal(u.Candidates[0].Who, x.Who) && equal(u.Candidates[0].Since, x.Since) && x.When.Sub(u.session) < same {
				u.session = x.When
				u.Origins = append(u.Origins, Origin{"syslog", "SYS-5-CONFIG_I", x.When})
				continue
			}
		}
		s := Change{ID: fmt.Sprintf("s-%s-%d", x.Device, x.When.UnixNano()), Device: x.Device, Lane: "configuracion", Type: "sesion", When: x.When, session: x.When, Candidates: []Candidate{{x.Who, x.Since, x.When}}, Origins: []Origin{{"syslog", "SYS-5-CONFIG_I", x.When}}}
		sessions = append(sessions, s)
	}
	var loose []Change
	for _, r := range f.Backups {
		loose = append(loose, spread(r, done, sessions, f.ReadSince)...)
	}
	for i := range sessions {
		closeSession(&sessions[i], f)
	}
	for i := range done {
		noLines(&done[i])
	}
	l := slices.Concat(done, sessions, loose)
	link(l, f)
	for _, r := range f.Revisions {
		l = append(l, Change{ID: "i-" + r.ID, Device: "switch", Lane: "otros", Type: "inventario", When: r.When, What: r.Summary, T: texts.T("linea.enlazado.inventario", "resumen", r.Summary), Who: pointer(r.Who), Origins: []Origin{{"revision", r.ID, r.When}}})
	}
	for _, e := range f.Effects {
		t, x := e.text()
		l = append(l, Change{ID: "e-" + strconv.FormatInt(e.N, 10), Device: "switch", Lane: "otros", Type: "efecto", When: e.When, What: t, T: x, Port: e.Port, Origins: []Origin{{"evento", strconv.FormatInt(e.N, 10), e.When}}})
	}
	l = append(l, f.Others...)
	for i := range l { // sin autenticación: hasta que algo leído lo confirme (la configuración vista o renglones de un respaldo)
		c := &l[i]
		c.NoCheck = len(c.Origins) > 0 && !c.Same && len(c.Blocks) == 0 && !slices.ContainsFunc(c.Origins, func(or Origin) bool { return or.Type != "syslog" })
	}
	slices.SortStableFunc(l, func(a, b Change) int { return cmp.Or(b.Order().Compare(a.Order()), cmp.Compare(b.ID, a.ID)) })
	return l
}

func equal(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// deAcciones: cada acción es un cambio; las de una misma corrida de un plan, uno solo. La prueba de cable no cambia nada.
func fromActions(as []Action) (l []Change) {
	plans := map[string]int{}
	for _, a := range as {
		if a.Action == "probar_cable" {
			continue
		}
		f := Row{T: "cambia", A: pointer(a.Before), B: pointer(a.After)}
		rows := []Row{f}
		switch {
		case f.A == nil:
			f.T = "agrega"
		case f.B == nil:
			f.T = "quita"
		}
		rows[0] = f
		if a.Failed { // lo que dice que leyó puede no ser lo que quedó
			rows = nil
		}
		if i, there := plans[a.Plan]; a.Plan != "" && there {
			l[i].end, l[i].actions = a.End, append(l[i].actions, a)
			l[i].Blocks[0].Rows = append(l[i].Blocks[0].Rows, rows...)
			l[i].Origins = append(l[i].Origins, Origin{"accion", a.ID, a.End})
			continue
		}
		c := Change{ID: "a-" + a.ID, Device: "switch", Lane: "configuracion", Type: "accion", When: a.End, session: a.Start, end: a.End, Who: pointer(a.Who), Since: pointer(a.Since), Port: a.Port, Origins: []Origin{{"accion", a.ID, a.End}}}
		switch {
		case a.Action == "guardar":
			c.Type, c.What, c.T = "guardado", "Se guardó la configuración", texts.T("linea.guardado")
		case a.Plan != "":
			name, t := "Para PC", texts.T("plantilla.pc.nombre")
			if a.Template == "ap" {
				name, t = "Para AP", texts.T("plantilla.ap.nombre")
			}
			plans[a.Plan] = len(l)
			c.ID, c.Type, c.What, c.T = "p-"+a.Plan, "plan", name+" en "+a.Port, texts.T("linea.plan", "plantilla", t, "puerto", a.Port)
			c.Origins = append([]Origin{{"plan", a.Plan, a.End}}, c.Origins...)
			c.Blocks = []Block{{iface(a.Port), rows}}
		default:
			c.What, c.T = orders.Name(a.Action)+" en "+a.Port, texts.T("linea.accion", "accion", a.Action, "puerto", a.Port)
			c.Blocks = []Block{{iface(a.Port), rows}}
			if a.Failed {
				c.What, c.T = c.What+", que no acabó bien", texts.T("linea.accion_fallo", "accion", a.Action, "puerto", a.Port)
				c.Blocks = nil
			}
		}
		c.actions = append(c.actions, a)
		l = append(l, c)
	}
	return l
}

func iface(port string) string {
	return "interface " + strings.Replace(port, "Gi", "GigabitEthernet", 1)
}

var interfaceShape = regexp.MustCompile(`^interface GigabitEthernet(\d+/\d+)$`)

func portOf(blk string) string {
	if m := interfaceShape.FindStringSubmatch(blk); m != nil {
		return "Gi" + m[1]
	}
	return ""
}

// deUna: un aviso por SNMP de la hora de una acción es esa acción.
func fromA(l []Change, x Config) bool {
	for i := range l {
		if x.Device == l[i].Device && in(x.When, l[i].session.Add(-beforeOf), l[i].end.Add(afterOf)) {
			l[i].Origins = append(l[i].Origins, Origin{"syslog", "SYS-5-CONFIG_I", x.When})
			return true
		}
	}
	return false
}

// explica: ¿ese renglón es lo que la acción dejó?
func (a Action) explains(f Row) bool {
	view := func(s *string) string {
		if s == nil {
			return ""
		}
		return strings.TrimSpace(*s)
	}
	x, and := view(f.A), view(f.B)
	something := func(p string) bool { return strings.HasPrefix(x, p) || strings.HasPrefix(and, p) }
	switch a.Action {
	case "descripcion":
		return a.After == "" && and == "" && something("description ") || and == "description "+a.After
	case "vlan":
		return and == "switchport access vlan "+a.After || and == "" && a.After == "1" && something("switchport access vlan ")
	case "apagar":
		return and == "shutdown"
	case "prender", "bounce":
		return x == "shutdown" && and == "" || and == "no shutdown"
	case "poe_apagar":
		return and == "power inline never"
	case "poe_prender":
		return x == "power inline never" && and != x
	}
	return false
}

// repartir lo que cambió entre dos respaldos. Autor solo si lo prueba lo que hizo Tonatiuh y nadie más pudo; lo que dice el syslog son candidatos.
func spread(r Backup, done, sessions []Change, readSince time.Time) (l []Change) {
	if r.Before == "" {
		return nil
	}
	var theirs []int
	for i, s := range sessions {
		if s.Device == r.Device && s.session.After(r.Same) && !s.When.After(r.Taken.Add(inside)) {
			theirs = append(theirs, i)
		}
	}
	complete := !r.Same.Before(readSince)
	for n, b := range r.Blocks {
		p := portOf(b.Name)
		var own []int // lo que Tonatiuh hizo o intentó en ese puerto
		for i, h := range done {
			if p != "" && r.Device == "switch" && h.Port == p && h.end.After(r.Same) && !h.session.After(r.Taken) {
				own = append(own, i)
			}
		}
		explains := explain(done, own, b)
		only := complete && explains && len(theirs) == 0
		if only && len(own) == 1 {
			h := &done[own[0]]
			h.A, h.B, h.Blocks = r.Before, r.ID, []Block{b}
			h.Origins = append(h.Origins, Origin{"respaldo", r.ID, r.Taken})
			continue
		}
		until := r.Taken
		c := Change{ID: fmt.Sprintf("r-%s-%s-%d-%s", r.Device, r.ID, n, clean(b.Name)), Device: r.Device, Lane: "configuracion", Type: "renglones", When: r.Same, Until: &until, Port: p, Blocks: []Block{b}, A: r.Before, B: r.ID, Origins: []Origin{{"respaldo", r.ID, r.Taken}}}
		what := nameOf(b)
		if only && sameWho(done, own) {
			c.Who = done[own[0]].Who
			c.What, c.T = fmt.Sprintf("Cambió %s, por %s", what, *c.Who), texts.T("linea.cambio", "que", what, "quien", *c.Who)
			for _, i := range own {
				c.Origins = append(c.Origins, done[i].Origins[0])
			}
			l = append(l, c)
			continue
		}
		for _, i := range theirs {
			c.Candidates = append(c.Candidates, sessions[i].Candidates...)
			c.Origins = append(c.Origins, sessions[i].Origins[0])
		}
		for _, i := range own {
			if h := done[i]; explains || doubtful(h, b) {
				c.Candidates = append(c.Candidates, Candidate{h.Who, h.Since, h.When})
				c.Origins = append(c.Origins, h.Origins[0])
			}
		}
		k := len(c.Candidates)
		c.What, c.T = fmt.Sprintf("Cambió %s; pudo ser uno de %d", what, k), texts.T("linea.uno_de", "que", what, "n", k)
		switch {
		case !complete, k == 0:
			c.What, c.T = "Cambió "+what+"; no se sabe quién", texts.T("linea.no_se_sabe", "que", what)
			if c.unknown("quien", noSyslog()); !complete {
				c.Unknown = nil
				c.unknown("quien", texts.T("linea.motivo.sin_leer"))
			}
		case k == 1:
			c.What = "Cambió " + what + "; hay un candidato, sin probar"
			c.unknown("quien", texts.T("linea.motivo.sin_probar"))
		default:
			c.unknown("quien", several())
		}
		l = append(l, c)
	}
	return l
}

// clase de lo que una acción cambia: de cada una solo vale la última.
func (a Action) class() string {
	switch a.Action {
	case "apagar", "prender", "bounce":
		return "puerto"
	case "poe_apagar", "poe_prender", "poe_reiniciar":
		return "poe"
	}
	return a.Action
}

// explican: ¿cada renglón es justo lo que dejó la última acción de su clase, y ninguna falló?
func explain(done []Change, which []int, b Block) bool {
	last := map[string]Action{}
	for _, i := range which {
		for _, a := range done[i].actions {
			if a.Failed {
				return false
			}
			if u, there := last[a.class()]; !there || !a.End.Before(u.End) {
				last[a.class()] = a
			}
		}
	}
	for _, f := range b.Rows {
		good := false
		for _, a := range last {
			good = good || a.explains(f)
		}
		if !good {
			return false
		}
	}
	return len(last) > 0
}

// dudosa: con sesiones o fallas de por medio, también pudo ser esta. Una que ya no manda y acabó bien, no.
func doubtful(h Change, b Block) bool {
	for _, a := range h.actions {
		if a.Failed {
			return true
		}
		if slices.ContainsFunc(b.Rows, a.explains) {
			return true
		}
	}
	return false
}

func sameWho(done []Change, which []int) bool {
	for _, i := range which {
		if done[i].Who == nil || !equal(done[i].Who, done[which[0]].Who) {
			return false
		}
	}
	return len(which) > 0
}

func nameOf(b Block) string {
	if p := portOf(b.Name); p != "" {
		return p
	}
	if b.Name != "" {
		return b.Name
	}
	for _, f := range b.Rows { // un renglón general: él mismo
		if x := cmp.Or(f.B, f.A); x != nil {
			return strings.TrimSpace(*x)
		}
	}
	return ""
}

var notServes = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func clean(s string) string {
	s = notServes.ReplaceAllString(s, "-")
	return s[:min(len(s), 60)]
}

// cerrarSesion: alguien dejó «conf t». De qué cambió solo se afirma que quedó igual, y solo con la configuración vista antes de entrar y después de salir.
func closeSession(s *Change, f Sources) {
	s.unknown("quien", notSays())
	if s.Candidates[0].Who != nil {
		s.Unknown = nil
		s.unknown("quien", texts.T("linea.motivo.sin_probar"))
	}
	before, after, equal := false, time.Time{}, false
	for _, v := range f.SeenAll {
		if v.Device != s.Device {
			continue
		}
		before = before || !v.When.After(s.When.Add(-inside))
		if !v.When.Before(s.session) && (after.IsZero() || v.When.Before(after)) {
			after, equal = v.When, true
		}
	}
	for _, r := range f.Backups {
		if r.Device != s.Device {
			continue
		}
		before = before || !r.Taken.After(s.When.Add(-inside))
		if !r.Taken.Before(s.session) && (after.IsZero() || !after.Before(r.Taken)) {
			after, equal = r.Taken, false
		}
		if r.Before != "" && in(r.Taken, s.When.Add(-inside), s.session) { // se vio otra cosa mientras pudo estar dentro
			before = false
		}
	}
	if s.Same = before && equal; s.Same {
		s.What, s.T = "Se tocó y quedó igual, o se regresó", texts.T("linea.igual")
		return
	}
	if after.IsZero() {
		s.unknown("bloques", noBackup())
	} else {
		s.unknown("bloques", texts.T("linea.motivo.sin_probar"))
	}
	s.What, s.T = "Alguien tocó la configuración", texts.T("linea.sesion_alguien")
}

// sinRenglones: lo que una acción dejó se sabe; los renglones, solo con un respaldo después.
func noLines(c *Change) {
	if c.B == "" && c.Type != "guardado" { // también si lo de después no lo prueba
		c.unknown("bloques", noBackup())
	}
}

func (e Effect) text() (string, texts.Text) {
	return fmt.Sprintf("%s: %s → %s", e.Port, e.De, e.A), texts.T("linea.enlazado.puerto", "puerto", e.Port, "de", e.De, "a", e.A)
}

// enlazar por hora y puerto. Nunca cuenta como cambio de configuración.
func link(l []Change, f Sources) {
	for i := range l {
		c := &l[i]
		if c.Until != nil || c.Port == "" || c.Type == "guardado" {
			continue
		}
		since, until := c.When, c.When
		if !c.session.IsZero() && c.session.Before(since) {
			since = c.session
		}
		if c.end.After(until) {
			until = c.end
		}
		for _, e := range f.Effects {
			if e.Port == c.Port && in(e.When, since.Add(-beforeOf), until.Add(effectIn)) {
				t, x := e.text()
				c.Linked = append(c.Linked, Linked{e.When, "efecto", e.Port, t, x})
			}
		}
	}
	for i := range l {
		n := 0
		for j, b := range l[i].Blocks {
			if n += len(b.Rows); n > maxRows {
				l[i].Cuts = true
				b.Rows = b.Rows[:max(0, len(b.Rows)-(n-maxRows))]
				l[i].Blocks = append(slices.Clone(l[i].Blocks[:j]), b)
				if len(b.Rows) == 0 {
					l[i].Blocks = l[i].Blocks[:j]
				}
				break
			}
		}
	}
}

// Partir las diferencias por bloque: el renglón sin sangría que las encabeza.
func Split(rows []Row, json bool) (l []Block) {
	level := func(s *string) (string, bool) { // su encabezado, si lo es
		if s == nil || *s == "" {
			return "", false
		}
		if json {
			if m := jsonShape.FindStringSubmatch(*s); m != nil {
				return m[1], true
			}
			return "", false
		}
		return *s, (*s)[0] != ' ' && (*s)[0] != '!'
	}
	var a, b string
	for _, f := range rows {
		x, toEnc := level(f.A)
		and, encB := level(f.B)
		if toEnc {
			a = x
		}
		if encB {
			b = and
		}
		if f.T == "igual" {
			continue
		}
		name := b
		if f.B == nil {
			name = a
		}
		if (toEnc || encB) && !json && !strings.HasPrefix(name, "interface ") && !strings.HasPrefix(name, "line ") && !strings.HasPrefix(name, "router ") {
			name = "" // general
		}
		if n := len(l); n > 0 && l[n-1].Name == name {
			l[n-1].Rows = append(l[n-1].Rows, f)
			continue
		}
		l = append(l, Block{name, []Row{f}})
	}
	return l
}

var jsonShape = regexp.MustCompile(`^ {1,2}"([^"]+)"`)
