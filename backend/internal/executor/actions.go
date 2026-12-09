package executor

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/texts"
)

const (
	offWait     = 5 * time.Second // entre apagar y prender
	maxUploadS  = 60              // cuánto se espera a que vuelva el enlace tras un bounce
	maxLinkS    = 8               // cuánto tarda en subir el enlace de un puerto que se prende
	noLink      = "prendido, sin enlace"
	actionLimit = 4 * time.Minute
	currentSeen = time.Minute
	maxStates   = 200
)

type waiter func(context.Context, time.Duration)

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Config del ejecutor.
type Config struct {
	Protected string // archivo JSON: puerto → {bloquea, aviso, vpnBloquea}
	Journal   string // archivo JSONL donde queda cada acción aceptada y su final
	LAN, VPN  []netip.Prefix
	// Clave del switch: vacía o «switch» es el principal. A los demás no les tocan los fijos del principal, y sin su lista (o
	// vacía) no se les escribe nada; que falte no detiene al ejecutor.
	Key  string
	Turn *Turn // compartido entre switches: una acción o un plan a la vez en toda la casa; nulo, el suyo
}

// Turno: una acción o un plan a la vez en toda la casa, y cuál es (para decir con qué está ocupado, aunque sea de otro switch).
type Turn struct {
	sync.Mutex
	mu       sync.Mutex
	progress *orders.State
}

func (t *Turn) set(e *orders.State) { t.mu.Lock(); t.progress = e; t.mu.Unlock() }

func (t *Turn) current() *orders.State { t.mu.Lock(); defer t.mu.Unlock(); return t.progress }

// otro: es un switch que no es el principal.
func (c Config) other() bool { return c.Key != "" && c.Key != "switch" }

// Acciones valida, verifica el PIN, escribe, lee de vuelta y recuerda el resultado. Una a la vez.
type Actions struct {
	c     Config
	e     device
	guard *Guard
	log   *slog.Logger
	now   func() time.Time
	wait  waiter

	turn       *Turn // la acción en curso
	mu         sync.Mutex
	progress   *orders.State // cuál es; nulo si ninguna
	seen       *seen
	changes    int // acciones terminadas: una vista leída antes de la última ya no vale
	states     map[string]*orders.State
	order      []string
	plans      map[string]*orders.PlanState
	queue      []string // sus ids, del más viejo
	readItem   readItem
	perm       permissions
	permission map[string]bool // de las que no se sabe si la vista deja: lo que contestó el switch
	active     sync.WaitGroup
}

// Nuevas acciones. Recupera del diario cómo terminaron las anteriores.
func New(c Config, e device, g *Guard, log *slog.Logger, now func() time.Time) (*Actions, error) {
	a := &Actions{c: c, e: e, guard: g, log: log, now: now, wait: sleep, states: map[string]*orders.State{}, permission: map[string]bool{}, plans: map[string]*orders.PlanState{},
		turn: cmp.Or(c.Turn, &Turn{})}
	if _, err := a.protected(); err != nil && !c.other() {
		return nil, err
	}
	if err := a.readJournal(); err != nil {
		return nil, err
	}
	return a, a.readPermissions()
}

// Esperar a que termine lo que esté en curso (al apagar el servicio nada queda a medias).
func (a *Actions) Wait() { a.active.Wait() }

func (a *Actions) protected() (map[string]orders.Protected, error) {
	r := map[string]orders.Protected{}
	d, err := os.ReadFile(a.c.Protected) // se relee en cada acción: editarlo no pide reiniciar
	if err == nil {
		x := json.NewDecoder(bytes.NewReader(d))
		x.DisallowUnknownFields() // un error de dedo no desprotege nada
		err = x.Decode(&r)
	}
	for p, x := range r {
		if !portShape.MatchString(p) {
			err = errors.Join(err, fmt.Errorf("puerto desconocido: %s", p))
		}
		for _, acc := range append(slices.Clone(x.Blocks), x.VPNBlocks...) {
			if !slices.Contains(orders.Actions, acc) {
				err = errors.Join(err, fmt.Errorf("%s: acción desconocida: %s", p, acc))
			}
		}
	}
	if err == nil && a.c.other() && len(r) == 0 {
		err = errors.New("está vacía")
	}
	if err != nil {
		return nil, fmt.Errorf("puertos protegidos: %w", err) // sin la lista no se toca nada
	}
	return r, nil // 0.1: sin puertos fijos; por dónde sale internet o llega el servidor lo dice protegidos.json de cada casa
}

// reglas de protección, comprobando que cada puerto nombrado exista en el switch: uno mal escrito (Gi0/01) no protege a nadie.
func (a *Actions) rules(v *seen) (map[string]orders.Protected, error) {
	r, err := a.protected()
	if err != nil {
		return nil, err
	}
	if a.c.other() && !v.cdp {
		return nil, errNoCDP
	}
	for _, p := range slices.Sorted(maps.Keys(r)) {
		if _, there := v.ports[p]; !there {
			return nil, fmt.Errorf("%s no existe en el switch", p)
		}
	}
	for p, neighbor := range v.links { // en otro switch, protegido siempre, lo diga o no la lista; el principal queda como hoy
		if !a.c.other() {
			break
		}
		x := r[p]
		x.Blocks = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(linkBlocks), x.Blocks...))))
		x.Link = neighbor
		if x.Warning == "" {
			x.Warning = "Enlace con " + neighbor
		}
		r[p] = x
	}
	return r, nil
}

// errSinCDP: otro switch sin su tabla CDP: no se sabe cuál puerto es el enlace, y no se escribe.
var errNoCDP = errors.New("no se pudo leer la tabla CDP")

// bloqueaEnlace: lo que podría cortar un enlace entre switches.
var linkBlocks = []string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "probar_cable", "vlan"}

// Protegidos como se aplican ahora. Del principal, la lista: no necesita al switch. De otro, también los enlaces que se ven
// (si su switch no contesta, sin ellos).
func (a *Actions) Protected(ctx context.Context) (map[string]orders.Protected, error) {
	if !a.c.other() {
		return a.protected()
	}
	v, err := a.viewSeen(ctx)
	if err != nil {
		return a.protected()
	}
	return a.rules(v)
}

// sinLista dice qué está mal en la lista: se ve en la pantalla del switch y en Salud, para que se corrija.
func noList(err error) error {
	if errors.Is(err, errNoCDP) {
		return fault.NotAvailable("ejecutor", "%s", orders.NoCDP).T("error.ejecutor.sin_cdp").With(map[string]any{"motivo": "cdp"})
	}
	return fault.NotAvailable("ejecutor", "La lista de puertos protegidos no sirve (%v): no se toca nada", err).T("error.ejecutor.protegidos", "motivo", err.Error()).With(map[string]any{"motivo": "protegidos"})
}

func (a *Actions) viewSeen(ctx context.Context) (*seen, error) {
	a.mu.Lock()
	v, changes := a.seen, a.changes
	a.mu.Unlock()
	if v != nil && a.now().Sub(v.readItem) < currentSeen {
		return v, nil
	}
	v, err := readSeen(ctx, a.e, a.now())
	if err != nil {
		return nil, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	a.mu.Lock()
	if changes == a.changes {
		a.seen = v
	}
	a.mu.Unlock()
	return v, nil
}

// Red de la que viene: lan, vpn o ninguna.
func (a *Actions) Network(origin string) string { return Network(a.c.LAN, a.c.VPN)(origin) }

// Red: de qué red viene un origen, sin switch (0.1: el ejecutor arranca sin aparatos).
func Network(lan, vpn []netip.Prefix) func(string) string {
	return func(origin string) string {
		ip, err := netip.ParseAddr(origin)
		if err != nil {
			return ""
		}
		inside := func(l []netip.Prefix) bool {
			return slices.ContainsFunc(l, func(p netip.Prefix) bool { return p.Contains(ip.Unmap()) })
		}
		switch {
		case inside(lan):
			return "lan"
		case inside(vpn):
			return "vpn"
		}
		return ""
	}
}

type validated struct {
	action string
	p      port
	value  string
	vlan   int
}

// validar: origen → acción y puerto → protegido → valor → confirmación.
func (a *Actions) validate(ctx context.Context, or orders.Action) (v validated, err error) {
	v.action = or.Action
	network := a.Network(or.Origin)
	if network == "" {
		return v, fault.Forbidden("origen", "Solo desde la red de la casa o la VPN").T("error.accion.origen")
	}
	if !slices.Contains(orders.Actions, or.Action) {
		return v, fault.Invalid("accion", "Acción desconocida").T("error.accion.desconocida")
	}
	if or.Action == "guardar" && or.Port != nil {
		return v, fault.Invalid("puerto", "«guardar» no lleva puerto").T("error.accion.guardar_sin_puerto")
	}
	vis, err := a.viewSeen(ctx)
	if err != nil {
		return v, err
	}
	prot, err := a.rules(vis)
	if err != nil {
		a.log.Error("lista de protegidos", "error", err)
		return v, noList(err)
	}
	if or.Action == "guardar" {
		return v, nil
	}
	if or.Port == nil {
		return v, fault.Invalid("puerto", "Falta el puerto").T("error.accion.falta_puerto")
	}
	var there bool
	if v.p, there = vis.ports[*or.Port]; !there {
		return v, fault.Invalid("puerto", "Puerto inexistente").T("error.accion.puerto_inexistente")
	}
	rule := prot[v.p.Name]
	if slices.Contains(rule.Blocks, or.Action) {
		return v, fault.Forbidden("protegido", "%s está protegido para «%s»: %s", v.p.Name, orders.Name(or.Action), rule.Warning).T("error.accion.protegido", "puerto", v.p.Name, "accion", or.Action, "aviso", rule.Warning)
	}
	if network == "vpn" && slices.Contains(rule.VPNBlocks, or.Action) {
		return v, fault.Forbidden("vpn", "Desde la VPN no se puede «%s» %s: te cortarías a ti mismo", orders.Name(or.Action), v.p.Name).T("error.accion.vpn", "accion", or.Action, "puerto", v.p.Name)
	}
	if strings.HasPrefix(or.Action, "poe_") && !v.p.poe {
		return v, fault.Invalid("poe", "%s no tiene PoE", v.p.Name).T("error.accion.sin_poe", "puerto", v.p.Name)
	}
	if or.Value != nil {
		v.value = *or.Value
	}
	switch or.Action {
	case "descripcion":
		if len(v.value) > 64 || strings.IndexFunc(v.value, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
			return v, fault.Invalid("valor", "Descripción: hasta 64 caracteres ASCII (sin acentos)").T("error.accion.descripcion", "n", 64)
		}
	case "vlan":
		if v.vlan, err = strconv.Atoi(strings.TrimSpace(v.value)); err != nil {
			return v, fault.Invalid("valor", "VLAN inválida").T("error.accion.vlan_invalida")
		}
		if v.p.trunk {
			return v, fault.Invalid("troncal", "%s es troncal: su VLAN de acceso no aplica", v.p.Name).T("error.accion.troncal", "puerto", v.p.Name)
		}
		if !vis.vlans[v.vlan] {
			return v, fault.Invalid("valor", "La VLAN %d no existe en el switch", v.vlan).T("error.accion.vlan_no_existe", "vlan", v.vlan)
		}
	}
	if rule.Warning != "" && !or.Confirmed {
		return v, fault.ConfirmMissing("%s", rule.Warning).T("error.accion.confirmar", "aviso", rule.Warning)
	}
	return v, nil
}

// Ejecutar acepta una acción (o dice por qué no) y la corre aparte: si quien pidió se va, la acción termina igual.
func (a *Actions) Run(ctx context.Context, or orders.Action) (orders.State, error) {
	if !ids.Valid(or.ID) {
		return orders.State{}, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	v, err := a.validate(ctx, or)
	if err != nil {
		return orders.State{}, err
	}
	if err := a.guard.Verify(or.PIN); err != nil {
		return orders.State{}, err
	}
	if err := ctx.Err(); err != nil { // quien pidió ya no está: no se hace algo que nadie espera
		return orders.State{}, err
	}
	return a.launch(ctx, or.ID, v)
}

// lanzar lo ya validado y permitido.
func (a *Actions) launch(ctx context.Context, id string, v validated) (orders.State, error) {
	if ctx.Err() != nil { // quien la pidió ya no espera: no se empieza
		return orders.State{}, fault.NotAvailable("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if !a.turn.TryLock() {
		return orders.State{}, a.busy()
	}
	e := &orders.State{ID: id, Action: v.action, Phase: orders.InProgress, Start: a.now().UTC(), LastsS: max(1, lastsS[v.action])}
	if a.c.other() {
		e.Switch = a.c.Key
	}
	if v.p.Name != "" {
		e.Port = &v.p.Name
	}
	if err := a.remember(e, true); err != nil {
		a.turn.Unlock()
		a.log.Error("diario de acciones", "error", err)
		return orders.State{}, fault.NotAvailable("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").With(map[string]any{"motivo": "diario"})
	}
	a.setProgress(e)
	a.active.Go(func() {
		defer a.turn.Unlock()
		defer a.setProgress(nil)
		c, end := context.WithTimeout(context.WithoutCancel(ctx), actionLimit)
		defer end()
		a.finish(e, a.run(c, v))
	})
	return *e, nil
}

func (a *Actions) setProgress(e *orders.State) {
	a.mu.Lock()
	a.progress = e
	a.mu.Unlock()
	if e != nil && a.c.other() && e.Switch == "" {
		x := *e
		x.Switch = a.c.Key
		e = &x
	}
	a.turn.set(e)
}

// paso en que va la que está en curso. Solo en memoria.
func (a *Actions) step(p string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.progress == nil || a.states[a.progress.ID] == nil { // ninguna, o un plan: lleva los suyos
		return
	}
	e := *a.progress // quien ya lo leyó no lo ve cambiar
	e.Step = p
	a.progress, a.states[e.ID] = &e, &e
}

// duraS: lo más que suele tardar cada una, para decir cuánto le queda a la que está en curso.
var lastsS = map[string]int{"bounce": int(offWait/time.Second) + maxUploadS, "guardar": 60, "probar_cable": 30, "poe_reiniciar": int(offWait/time.Second) + 2, "prender": maxLinkS,
	"apagar": 3, "poe_apagar": 3, "poe_prender": 3, "descripcion": 3, "vlan": 3}

// ocupado dice con qué.
func (a *Actions) busy() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.progress
	if e == nil { // de otro switch, o está entrando o saliendo
		e = a.turn.current()
	}
	if e == nil {
		return fault.Conflict("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	what, d := orders.Name(e.Action), map[string]any{"id": e.ID, "accion": e.Action, "inicio": e.Start}
	if e.Port != nil {
		what += " en " + *e.Port
		d["puerto"] = *e.Port
	}
	if mine := a.c.Key; e.Switch != mine && !(e.Switch == "" && !a.c.other()) { // es de otro switch: se dice de cuál
		what += " del switch " + cmp.Or(e.Switch, "principal")
		d["switch"] = cmp.Or(e.Switch, "switch")
	}
	// es lo que suele tardar como mucho, no una promesa: con el switch lento puede ser más, y entonces no se estima
	subtracts := max(e.LastsS, 1) - int(a.now().Sub(e.Start)/time.Second)
	if subtracts <= 0 {
		f := fault.Conflict("ocupado", "Hay otra acción en curso: %s; ya tardó más de lo normal", what).T("error.accion.ocupado_de_mas_switch", "accion", e.Action).With(d)
		if e.Port != nil {
			f = f.T("error.accion.ocupado_de_mas", "accion", e.Action, "puerto", *e.Port)
		}
		return f
	}
	d["restanteS"] = subtracts
	f := fault.Conflict("ocupado", "Hay otra acción en curso: %s; suele acabar en menos de %d s", what, subtracts).T("error.accion.ocupado_con_switch", "accion", e.Action, "restante", subtracts).With(d)
	if e.Port != nil {
		f = f.T("error.accion.ocupado_con", "accion", e.Action, "puerto", *e.Port, "restante", subtracts)
	}
	return f
}

type result struct {
	before, after *string
	ok            bool
	detail        string
	pairs         []texts.Pair // de la prueba de cable
	err           error        // si lo que se dice salió de uno
	raw           string       // y lo que dijo, para la bitácora
}

func (a *Actions) run(ctx context.Context, v validated) (r result) {
	defer func() {
		if x := recover(); x != nil { // ningún intento se queda sin final
			a.log.Error("acción interrumpida", "accion", v.action, "error", fmt.Sprint(x))
			r = result{detail: "error interno: revisa el estado del puerto"}
		}
	}()
	r, err := a.do(ctx, v)
	if err != nil {
		r.ok, r.detail, r.err, r.raw = false, public(err), err, err.Error()
	}
	if r.ok {
		r.detail = readable(v.action, r)
	}
	return r
}

func view(s *string) string {
	if s == nil || *s == "" {
		return "(vacía)"
	}
	return *s
}

// legible dice qué quedó de lo que salió bien.
func readable(action string, r result) string {
	switch {
	case action == "guardar":
		return "configuración guardada"
	case action == "bounce" && view(r.after) == noLink:
		return noLink + ", como antes"
	case action == "bounce" || action == "poe_reiniciar":
		return "reiniciado: " + view(r.after)
	case r.before == nil: // probar_cable
		return view(r.after)
	case equal(r.before, r.after):
		return "ya estaba: " + view(r.after)
	}
	return view(r.before) + " → " + view(r.after)
}

func equal(a, b *string) bool { return a != nil && b != nil && *a == *b }

func (a *Actions) finish(e *orders.State, r result) {
	n := *e
	t := a.now().UTC()
	n.End, n.Before, n.After, n.Detail, n.Phase, n.Texts = &t, r.before, r.after, r.detail, orders.Failed, r.byKey(n.Action)
	if r.raw != r.detail {
		n.Raw = r.raw
	}
	if r.ok {
		n.Phase = orders.Done
	}
	a.mu.Lock()
	if errors.Is(r.err, snmp.ErrNoPermission) {
		a.permission[e.Action] = false // solo en memoria: al corregir la vista, reiniciar el ejecutor la vuelve a ofrecer
	}
	a.seen = nil // el puerto cambió: lo que aplica ahora es otra cosa
	a.changes++
	a.mu.Unlock()
	if err := a.remember(&n, true); err != nil { // sin disco, el final al menos queda en memoria
		a.log.Error("diario de acciones", "error", err)
		_ = a.remember(&n, false)
	}
}

// Estado de una acción por su id.
func (a *Actions) State(id string) (orders.State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.states[id]; e != nil {
		return *e, nil
	}
	return orders.State{}, fault.NotFound("Esa acción no existe").T("error.accion.no_existe")
}

func (a *Actions) remember(e *orders.State, write bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if write {
		if err := a.writeJournal(e); err != nil {
			return err
		}
	}
	if a.states[e.ID] == nil {
		a.order = append(a.order, e.ID)
		if len(a.order) > maxStates {
			delete(a.states, a.order[0])
			a.order = a.order[1:]
		}
	}
	a.states[e.ID] = e
	if e.Phase == orders.Done {
		a.permission[e.Action] = true
	}
	return nil
}

// leerDiario recupera las últimas acciones. Una que quedó «en curso» se cortó con el servicio: no se sabe cómo terminó.
func (a *Actions) readJournal() error {
	if a.c.Journal == "" {
		return nil
	}
	f, err := os.Open(a.c.Journal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	l := bufio.NewReader(f)
	for end := false; !end; {
		r, err := l.ReadBytes('\n')
		if end = errors.Is(err, io.EOF); err != nil && !end {
			return err
		}
		a.readLine(bytes.Trim(r, "\x00 \r\n")) // un corte de luz puede dejar ceros o un renglón partido: lo demás vale
	}
	for _, e := range a.states {
		if e.Phase == orders.InProgress {
			a.finish(e, result{detail: "el ejecutor se reinició sin anotar el final: revisa el estado del puerto"})
		}
	}
	a.cut()
	return nil
}

const maxLine = 1 << 20

func (a *Actions) readLine(l []byte) {
	if len(l) == 0 || len(l) > maxLine {
		return
	}
	var r struct {
		orders.State
		Plan *orders.PlanState `json:"plan"`
	}
	if json.Unmarshal(l, &r) != nil {
		return
	}
	if r.Plan != nil && r.Plan.ID != "" {
		_ = a.recordPlan(r.Plan, false)
	} else if r.ID != "" {
		_ = a.remember(&r.State, false)
	}
}

func point(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (a *Actions) stateOf(ctx context.Context, oid string, names map[int64]string) (*string, error) {
	v, err := a.e.Read(ctx, oid)
	if err != nil {
		return nil, err
	}
	return point(names[v.Num]), nil
}

func (a *Actions) do(ctx context.Context, v validated) (r result, err error) {
	if v.action == "guardar" {
		a.step("guardando")
		r.detail, err = saveConfig(ctx, a.e, 1000+rand.IntN(9000), a.wait, 60)
		r.ok = err == nil && r.detail == ""
		return r, err
	}
	// el nombre se confirma en el switch justo antes: nunca se escribe en un índice que ya es otro puerto
	name, err := a.e.Read(ctx, nameOid+"."+v.p.ifIndex)
	if err != nil {
		return r, err
	}
	if name.Text != v.p.Name {
		t := fmt.Sprintf("el índice %s ya no es %s: no se tocó nada", v.p.ifIndex, v.p.Name)
		return r, said{fmt.Errorf("%w: %s", errIndex, t), t, texts.T("accion.fallo.indice", "indice", v.p.ifIndex, "puerto", v.p.Name)}
	}
	admin, poe := adminOid+"."+v.p.ifIndex, fmt.Sprintf("%s.1.%d", poeOid, v.p.n)
	switch v.action {
	case "probar_cable":
		a.step("midiendo")
		ok, text, pp, err := testCable(ctx, a.e, v.p.ifIndex, a.wait, 30)
		if ok {
			return result{after: &text, ok: true, pairs: pp}, err
		}
		return result{detail: text}, err
	case "apagar":
		return a.setPort(ctx, admin, v.p.ifIndex, 2)
	case "prender":
		return a.setPort(ctx, admin, v.p.ifIndex, 1)
	case "poe_apagar":
		a.step("apagando")
		return a.set(ctx, poe, 2, poeState)
	case "poe_prender":
		a.step("prendiendo")
		return a.set(ctx, poe, 1, poeState)
	case "bounce":
		return a.bounce(ctx, admin, v.p.ifIndex)
	case "poe_reiniciar":
		return a.restartPoE(ctx, poe)
	case "descripcion":
		oid := aliasOid + "." + v.p.ifIndex
		return a.writeReadAnd(ctx, oid, v.value, func(x snmp.Value) string { return x.Text }, v.value)
	case "vlan":
		oid := vlanOid + "." + v.p.ifIndex
		return a.writeReadAnd(ctx, oid, v.vlan, func(x snmp.Value) string { return strconv.FormatInt(x.Num, 10) }, strconv.Itoa(v.vlan))
	}
	return r, fmt.Errorf("acción desconocida: %s", v.action)
}

func (a *Actions) writeReadAnd(ctx context.Context, oid string, value any, text func(snmp.Value) string, want string) (r result, err error) {
	x, err := a.e.Read(ctx, oid)
	if err != nil {
		return r, err
	}
	before := text(x)
	r.before = &before
	if err = a.e.Write(ctx, snmp.Change{OID: oid, Value: value}); err != nil {
		return r, err
	}
	if x, err = a.e.Read(ctx, oid); err != nil {
		return r, said{fmt.Errorf("se escribió, pero no se pudo comprobar: %w", err), "se escribió, pero no se pudo comprobar", texts.T("accion.fallo.sin_comprobar")}
	}
	after := text(x)
	r.after, r.ok = &after, after == want
	if !r.ok {
		r.detail = "el switch no dejó el valor pedido"
	}
	return r, nil
}

func (a *Actions) set(ctx context.Context, oid string, value int, names map[int64]string) (result, error) {
	return a.writeReadAnd(ctx, oid, value, func(x snmp.Value) string { return names[x.Num] }, names[int64(value)])
}

// estadoPuerto es cómo está de verdad: prendido no quiere decir con enlace. Nulo si no se pudo leer.
func (a *Actions) portState(ctx context.Context, admin, idx string) (*string, error) {
	r, err := a.stateOf(ctx, admin, adminState)
	if err != nil || r == nil || *r == "apagado" {
		return r, err
	}
	v, err := a.e.Read(ctx, operOid+"."+idx)
	switch {
	case err != nil:
		return point("prendido"), nil // del enlace no se sabe
	case v.Num != 1:
		return point(noLink), nil
	}
	return r, nil
}

// ponerPuerto prende o apaga. Vale lo administrativo; el enlace solo se espera un poco, para decir cómo quedó.
func (a *Actions) setPort(ctx context.Context, admin, idx string, value int) (result, error) {
	before, err := a.portState(ctx, admin, idx)
	if err != nil {
		return result{}, err
	}
	a.step(map[int]string{1: "prendiendo", 2: "apagando"}[value])
	r, err := a.set(ctx, admin, value, adminState)
	r.before = before
	if err != nil || !r.ok || value != 1 {
		return r, err
	}
	for n := 0; ; n++ {
		x, err := a.portState(ctx, admin, idx)
		if err != nil || x == nil {
			r.after = point("prendido")
			return r, nil // ya se leyó que quedó prendido
		}
		r.after = x
		if r.ok = *x != "apagado"; !r.ok {
			r.detail = "el switch no dejó el valor pedido"
			return r, nil
		}
		if *x == "arriba" || view(before) != "apagado" || n == maxLinkS {
			return r, nil
		}
		a.step("esperando_enlace")
		a.wait(ctx, time.Second)
	}
}

func (a *Actions) bounce(ctx context.Context, admin, idx string) (r result, err error) {
	if r.before, err = a.portState(ctx, admin, idx); err != nil {
		return r, err
	}
	if view(r.before) == "apagado" { // un bounce no es para prender lo que alguien apagó a propósito
		r.after, r.detail = r.before, "el puerto está apagado: usa «prender»"
		return r, nil
	}
	if err := a.offOnAnd(ctx, admin); err != nil {
		r.after = r.before
		return r, err
	}
	noBefore := view(r.before) == noLink // no hay enlace que esperar
	for range maxUploadS / 2 {
		if noBefore {
			break
		}
		a.step("esperando_enlace")
		if v, err := a.e.Read(ctx, operOid+"."+idx); err == nil && v.Num == 1 {
			r.after, r.ok = point("arriba"), true
			return r, nil
		}
		a.wait(ctx, 2*time.Second)
	}
	r.after, err = a.portState(ctx, admin, idx)
	switch {
	case err != nil || r.after == nil:
		r.detail = "estado desconocido: el switch no respondió a la lectura final"
	case *r.after == "apagado":
		r.detail = "quedó abajo (apagado administrativamente)"
	case *r.after == "arriba", noBefore && *r.after == noLink:
		r.ok = true
	default:
		r.detail = notReturned
	}
	return r, nil
}

func (a *Actions) restartPoE(ctx context.Context, poe string) (r result, err error) {
	if r.before, err = a.stateOf(ctx, poe, poeState); err != nil {
		return r, err
	}
	if err := a.offOnAnd(ctx, poe); err != nil {
		r.after = r.before
		return r, err
	}
	r.after, err = a.stateOf(ctx, poe, poeState)
	switch {
	case err != nil || r.after == nil:
		r.detail = "estado desconocido: el switch no respondió a la lectura final"
	case *r.after != "prendido":
		r.detail = "el PoE quedó apagado"
	default:
		r.ok = true
	}
	return r, nil
}

// apagarYPrender: si el «apagar» no contesta, el switch pudo haberlo aplicado igual; se espera y se prende de todos modos.
// Si el switch dice que no, o se lee que no se apagó, es un error y no se dice que se hizo.
func (a *Actions) offOnAnd(ctx context.Context, oid string) error {
	ctx = context.WithoutCancel(ctx) // ni el tope de la acción corta entre apagar y prender
	a.step("apagando")
	err := a.e.Write(ctx, snmp.Change{OID: oid, Value: 2})
	if errors.Is(err, snmp.ErrRejected) {
		return err
	}
	if err != nil {
		a.log.Warn("«apagar» sin respuesta; se prende de todos modos", "error", err)
	}
	var bad error
	if v, err := a.e.Read(ctx, oid); err == nil && v.Num != 2 {
		bad = errors.New("el switch no apagó: no se reinició nada")
	}
	a.step("esperando")
	a.wait(ctx, offWait)
	a.step("prendiendo")
	for n := range 2 { // un reintento; si vuelve a fallar, la verificación dice el estado real
		if err := a.e.Write(ctx, snmp.Change{OID: oid, Value: 1}); err == nil {
			break
		}
		if n == 0 {
			a.wait(ctx, time.Second)
		}
	}
	return bad
}

// enDuda: las que quizá no están en la vista de escritura del switch, y qué objeto necesitan.
var inDoubt = map[string]string{"probar_cable": "ccdTdrIfAction"}

// limitada por la vista del switch; nula si se sabe que sí. Con el candado.
func (a *Actions) limited(action string) *orders.Limited {
	seen := inDoubt[action]
	yes, knows := a.permission[action]
	if seen == "" || yes {
		return nil
	}
	if knows {
		return &orders.Limited{Action: action, State: "rechazada", Reason: fmt.Sprintf("El switch rechazó «%s»: falta %s en su vista de escritura", orders.Name(action), seen),
			Texts: texts.Texts{"motivo": texts.T("accion.limitada.rechazada", "accion", action, "vista", seen)}}
	}
	return &orders.Limited{Action: action, State: "sin_comprobar", Reason: fmt.Sprintf("No se sabe si el switch permite «%s»: necesita %s en su vista de escritura", orders.Name(action), seen),
		Texts: texts.Texts{"motivo": texts.T("accion.limitada.sin_comprobar", "accion", action, "vista", seen)}}
}

// noAplica dice por qué una acción no se ofrece; nulo si sí. Si no se sabe cómo está el puerto, no se esconde nada.
func (p port) notApplicable(action string, rule orders.Protected, l *orders.Limited) *orders.NotApplicable {
	not := func(reason string, t texts.Text) *orders.NotApplicable {
		return &orders.NotApplicable{Action: action, Reason: reason, Texts: texts.Texts{"motivo": t}}
	}
	poe := strings.HasPrefix(action, "poe_")
	switch {
	case poe && !p.poe:
		return not("Este puerto no da energía", texts.T("accion.no_aplica.sin_poe"))
	case slices.Contains(rule.Blocks, action):
		return not("Protegido: "+rule.Warning, texts.T("accion.no_aplica.protegido", "aviso", rule.Warning))
	case action == "vlan" && p.trunk:
		return not("Es troncal: su VLAN de acceso no aplica", texts.T("accion.no_aplica.troncal"))
	case l != nil && l.State == "rechazada":
		return not("El switch la rechazó: falta "+inDoubt[action]+" en su vista de escritura", texts.T("accion.no_aplica.rechazada", "vista", inDoubt[action]))
	case action == "apagar" && p.admin == 2:
		return not("Ya está apagado", texts.T("accion.no_aplica.ya_apagado"))
	case (action == "bounce" || action == "probar_cable") && p.admin == 2:
		return not("El puerto está apagado", texts.T("accion.no_aplica.puerto_apagado"))
	case action == "prender" && p.admin == 1:
		return not("Ya está prendido", texts.T("accion.no_aplica.ya_prendido"))
	case (action == "poe_apagar" || action == "poe_reiniciar") && p.poeAdmin == 2:
		return not("La energía ya está apagada", texts.T("accion.no_aplica.poe_ya_apagado"))
	case action == "poe_prender" && p.poeAdmin == 1:
		return not("La energía ya está prendida", texts.T("accion.no_aplica.poe_ya_prendido"))
	}
	return nil
}

// Disponibles dice qué se puede hacer en cada puerto, sin contar el PIN.
func (a *Actions) Available(ctx context.Context) ([]orders.Available, error) {
	v, err := a.viewSeen(ctx)
	if err != nil {
		return nil, err
	}
	prot, err := a.rules(v)
	if err != nil && a.c.other() { // sin su lista, cada puerto sin acciones y con por qué
		a.log.Error("lista de protegidos", "switch", a.c.Key, "error", err)
		por := orders.NoProtected
		if errors.Is(err, errNoCDP) {
			por = orders.NoCDP
		}
		r := []orders.Available{{Actions: []string{}, NotReason: point(por), Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}}}
		for _, n := range v.order {
			r = append(r, orders.Available{Port: point(n), Actions: []string{}, NotReason: point(por), Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}})
		}
		return r, nil
	}
	if err != nil {
		return nil, noList(err)
	}
	var not *string
	if !a.guard.Active() {
		not = point("No hay PIN configurado en el ejecutor")
	}
	r := []orders.Available{{Actions: []string{"guardar"}, NotReason: not, Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}, Schedulable: []string{}}}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range v.order {
		p := v.ports[n]
		rule, inList := prot[n]
		d := orders.Available{Port: &p.Name, Actions: []string{}, Warning: point(rule.Warning), NotReason: not, Limited: []orders.Limited{}, NotApplicable: []orders.NotApplicable{}}
		for _, x := range orders.Actions {
			if x == "guardar" {
				continue
			}
			l := a.limited(x)
			if m := p.notApplicable(x, rule, l); m != nil {
				d.NotApplicable = append(d.NotApplicable, *m)
			} else {
				d.Actions = append(d.Actions, x)
			}
			if l != nil && (l.State == "rechazada" || slices.Contains(d.Actions, x)) {
				d.Limited = append(d.Limited, *l)
			}
		}
		if d.Schedulable = schedulable(p, rule, inList, a.limited); len(d.Schedulable) == 0 {
			d.NotSchedulable = point("En " + n + " no se programa nada: está protegido")
		}
		r = append(r, d)
	}
	return r, nil
}
