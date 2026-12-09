package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

const (
	cdpOid       = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6" // índice ifIndex.n
	fdbOid       = ".1.3.6.1.2.1.17.4.3.1.2"       // índice MAC en decimal → puerto de puente
	bridgeOid    = ".1.3.6.1.2.1.17.1.4.1.2"       // puerto de puente → ifIndex
	recordS      = 10                              // lo que tarda en caerse lo que se va a caer: antes, lo de detrás se ve como estaba
	planLinkS    = 60
	maxNeighborS = 300
	maxPlans     = 50
	planLimit    = 15 * time.Minute
	readLasts    = 15 * time.Minute // lo que sirve la configuración leída para decidir
	roundLimit   = 5 * time.Minute  // lo que se insiste en regresar mientras el switch no contesta
	maxWait      = time.Minute      // entre intento e intento
	final        = 4                // veces que se intenta anotar el final
)

var (
	errNotApplied = errors.New("el switch no dejó el valor pedido")
	errForeign    = errors.New("ya no está como el plan lo dejó")
	errIndex      = errors.New("el índice ya es de otro puerto")
	errJournal    = errors.New("no se pudo anotar")
)

// sinPlantillas: puertos en los que nunca (contrato/plantillas.yaml, «prohibidos»).
var noTemplates = templates.All.Forbidden

// EjecutarPlan acepta un plan (o dice por qué no) y lo corre aparte, como una acción.
func (a *Actions) RunPlan(ctx context.Context, or orders.Plan) (orders.PlanState, error) {
	var nothing orders.PlanState
	if !ids.Valid(or.ID) {
		return nothing, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	vs, err := a.validatePlan(ctx, or)
	if err != nil {
		return nothing, err
	}
	if err := a.guard.Verify(or.PIN); err != nil {
		return nothing, err
	}
	if err := ctx.Err(); err != nil {
		return nothing, err
	}
	if !a.turn.TryLock() {
		return nothing, a.busy()
	}
	e, err := a.preparePlan(ctx, or, vs)
	if err == nil {
		if err = a.recordPlan(e, true); err != nil {
			a.log.Error("diario de planes", "error", err)
			err = fault.NotAvailable("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").With(map[string]any{"motivo": "diario"})
		}
	}
	if err != nil {
		a.turn.Unlock()
		return nothing, err
	}
	a.setProgress(&orders.State{ID: e.ID, Action: vs[0].action, Port: &e.Port, Start: e.Start, LastsS: e.LastsS})
	archive := clone(e)
	a.active.Go(func() {
		defer a.turn.Unlock()
		defer a.setProgress(nil)
		c, end := context.WithTimeout(context.WithoutCancel(ctx), planLimit)
		defer end()
		a.runPlan(c, e, or, vs[0].p)
	})
	return archive, nil
}

// validarPlan: cada cambio como la acción que es, y que regresarlo tampoco toque algo protegido.
func (a *Actions) validatePlan(ctx context.Context, or orders.Plan) (vs []validated, err error) {
	if slices.Contains(noTemplates, or.Port) {
		return nil, fault.Forbidden("puerto", "En %s no se aplican plantillas", or.Port).T("error.plan.puerto", "puerto", or.Port)
	}
	if len(or.Changes) == 0 {
		return nil, fault.Conflict("nada", "No hay nada que aplicar: ya está todo").T("error.plan.nada")
	}
	can, location := orders.ActionsPlan[or.Part], -1
	for _, c := range or.Changes {
		i := slices.Index(can, c.Action) // solo las de esa parte, cada una una vez y en su orden
		if i <= location {
			return nil, fault.Invalid("accion", "Acción desconocida").T("error.accion.desconocida")
		}
		location = i
		v, err := a.validate(ctx, orders.Action{Action: c.Action, Port: &or.Port, Value: c.Value, Origin: or.Origin, Confirmed: or.Confirmed})
		if err != nil {
			return nil, err
		}
		if c.Action == "vlan" {
			v.value = strconv.Itoa(v.vlan)
		}
		round := orders.Action{Action: orders.Reverse(c.Action, c.Yes), Port: &or.Port, Origin: or.Origin, Confirmed: or.Confirmed}
		if c.Value != nil || c.Action == "descripcion" || c.Action == "vlan" { // lo que se escribiría al regresar, siempre validado
			round.Value = &c.Yes
		}
		if _, err := a.validate(ctx, round); err != nil { // lo que no se podría regresar, no se hace
			return nil, err
		}
		vs = append(vs, v)
	}
	if or.Part == orders.ApplyPart { // lo mismo que el núcleo, pero con lo que este servicio leyó del switch
		blk, err := a.live(or.Port)
		if err != nil {
			return nil, err
		}
		if templates.Unknown(blk) != "" {
			return nil, fault.Forbidden("no_reconozco", "Puerto con configuración que no reconozco: %s", "…").T("error.plan.no_reconozco", "renglon", "…") // el renglón puede traer un secreto: lo enseña el núcleo, tapado
		}
	}
	return vs, nil
}

// vivo: los renglones del puerto en la configuración que este servicio leyó hace poco, sin ningún cambio suyo desde entonces.
func (a *Actions) live(port string) ([]string, error) {
	a.mu.Lock()
	v := a.readItem
	ok := v.lines != nil && a.now().Sub(v.when) <= readLasts && v.time == a.changes && a.progress == nil
	a.mu.Unlock()
	if ok {
		if b, there := templates.Block(v.lines, port); there {
			return b, nil
		}
	}
	return nil, fault.Conflict("sin_config", "Para aplicar hace falta el simulacro con la configuración leída ahora").T("error.plan.sin_vivo")
}

// leida del switch: lo que corre, cuándo y cuántos cambios iban al empezar a leer.
type readItem struct {
	lines []string
	when  time.Time
	time  int
}

func (a *Actions) time() int { a.mu.Lock(); defer a.mu.Unlock(); return a.changes }

// Leida recuerda lo que corre, para decidir con ello. vez: cuántos cambios iban antes de pedirla.
func (a *Actions) Read(d []byte, time int) {
	r := strings.Split(strings.ReplaceAll(string(d), "\r", ""), "\n")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readItem = readItem{r, a.now(), time}
}

// prepararPlan lee cómo está cada cosa. Si algo no está como en el simulacro, no se hace nada.
func (a *Actions) preparePlan(ctx context.Context, or orders.Plan, vs []validated) (*orders.PlanState, error) {
	e := &orders.PlanState{ID: or.ID, Port: or.Port, Phase: orders.InProgress, Step: "aplicando", Start: a.now().UTC(), Writes: []orders.PlanWrite{}}
	if a.c.other() {
		e.Switch = a.c.Key
	}
	if or.Part == orders.RevertPart { // cada cosa se mira al regresarla: aquí no importa cómo esté
		for i, c := range or.Changes {
			v := vs[i].value
			e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: c.Yes, Want: orders.Target(c.Action, &v), State: orders.UnknownKnows, When: e.Start})
			e.LastsS += 2 * max(1, lastsS[c.Action])
		}
		return e, nil
	}
	if err := a.sameIndex(ctx, vs[0].p); err != nil {
		if errors.Is(err, errIndex) {
			return nil, fault.Conflict("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
		return nil, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	for i, c := range or.Changes {
		today, err := a.value(ctx, vs[i].p, c.Action)
		if err != nil {
			return nil, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
		}
		if today != c.Yes {
			return nil, fault.Conflict("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
		v := vs[i].value
		e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: today, Want: orders.Target(c.Action, &v), State: orders.Pending, When: e.Start})
		e.LastsS += max(1, lastsS[c.Action])
	}
	if falls(e) && or.Neighbor == nil && !slices.ContainsFunc(or.Changes, func(c orders.PlanChange) bool { return c.Action == "apagar" }) {
		x, err := a.e.Read(ctx, operOid+"."+vs[0].p.ifIndex)
		if err != nil {
			return nil, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
		}
		if x.Num == 1 { // hay algo detrás que el simulacro no vio
			return nil, fault.Conflict("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
	}
	if falls(e) && or.Neighbor != nil {
		e.LastsS += recordS + planLinkS
		if or.Neighbor.Type != "enlace" {
			e.LastsS += neighborWait(or)
		}
	}
	return e, nil
}

func neighborWait(or orders.Plan) int { return min(max(or.NeighborS, 0), maxNeighborS) }

// seCae: ¿algún cambio puede tirar lo que hay detrás?
func falls(e *orders.PlanState) bool {
	return slices.ContainsFunc(e.Done, func(h orders.PlanDone) bool { return h.Action != "descripcion" })
}

func (a *Actions) sameIndex(ctx context.Context, p port) error {
	name, err := a.e.Read(ctx, nameOid+"."+p.ifIndex)
	if err != nil {
		return err
	}
	if name.Text != p.Name {
		return fmt.Errorf("%w: %s no es %s", errIndex, p.ifIndex, p.Name)
	}
	return nil
}

// valor de hoy de lo que esa acción cambia.
func (a *Actions) value(ctx context.Context, p port, action string) (string, error) {
	switch action {
	case "descripcion":
		x, err := a.e.Read(ctx, aliasOid+"."+p.ifIndex)
		return x.Text, err
	case "vlan":
		x, err := a.e.Read(ctx, vlanOid+"."+p.ifIndex)
		return strconv.FormatInt(x.Num, 10), err
	}
	oid := adminOid + "." + p.ifIndex
	if strings.HasPrefix(action, "poe_") {
		oid = fmt.Sprintf("%s.1.%d", poeOid, p.n)
	}
	x, err := a.e.Read(ctx, oid)
	if err == nil && x.Num != 1 && x.Num != 2 {
		err = errors.New("no se sabe cómo está")
	}
	return poeState[x.Num], err // 1 prendido, 2 apagado, también lo administrativo
}

func (a *Actions) runPlan(ctx context.Context, e *orders.PlanState, or orders.Plan, p port) {
	defer func() {
		if x := recover(); x != nil {
			a.log.Error("plan interrumpido", "plan", e.ID, "error", fmt.Sprint(x))
			a.revertPlan(e, p, end{"error interno: revisa el estado del puerto", texts.T("accion.fallo.interno"), fmt.Sprint(x)})
		}
	}()
	if or.Part == orders.RevertPart {
		a.revertPlan(e, p, end{"se regresó todo", texts.T("planestado.regresada"), ""})
		return
	}
	for i := range e.Done {
		h := &e.Done[i]
		e.Line, e.Step = h.Line, "aplicando"
		if h.Action == "prender" {
			e.Step = "prendiendo"
		}
		err := a.mark(e, h, orders.Tried) // sin dejarlo escrito no se toca
		if err == nil {
			if err = a.writePlan(ctx, e, p, h.Action, h.Want); err == nil {
				err = a.mark(e, h, orders.Remained)
			}
		}
		if err != nil {
			a.revertPlan(e, p, why(h.Action, err))
			return
		}
	}
	e.Line = ""
	if or.Neighbor != nil && falls(e) { // aunque el enlace estuviera caído al empezar: el simulacro lo vio
		if n, who, good := a.waitBehind(ctx, e, or, p); !good {
			a.revertPlan(e, p, end{fmt.Sprintf("%s no volvió en %d s: se regresó todo", who, n), texts.T("planestado.deshecha.vecino", "vecino", who, "n", n), ""})
			return
		}
	}
	a.finishPlan(e, orders.Done, "quedó como el simulacro", texts.T("planestado.hecha"), "")
}

// porque dice de verdad qué pasó.
func why(action string, err error) end {
	switch {
	case errors.Is(err, errJournal):
		return end{"no se pudo anotar: se regresó todo", texts.T("planestado.deshecha.sin_anotar"), err.Error()}
	case answered(err) || errors.Is(err, errForeign) || errors.Is(err, errIndex):
		return end{fmt.Sprintf("«%s» no quedó: se regresó todo", orders.Name(action)), texts.T("planestado.deshecha.no_quedo", "accion", action), err.Error()}
	}
	return end{"el switch no contestó: se regresó todo", texts.T("planestado.deshecha.sin_contestar"), err.Error()}
}

type end struct {
	detail string
	t      texts.Text
	raw    string
}

// escribirPlan escribe un valor, lo lee de vuelta y lo deja dicho.
func (a *Actions) writePlan(ctx context.Context, e *orders.PlanState, p port, action, want string) error {
	v := validated{action: action, p: p, value: want}
	if action == "vlan" {
		n, err := strconv.Atoi(want)
		if err != nil || n <= 0 { // « 10» no es la VLAN 0
			return fmt.Errorf("VLAN inválida %q: %w", want, errForeign)
		}
		v.vlan = n
	}
	before, err := a.value(ctx, p, action)
	if err != nil {
		return err
	}
	if action == "descripcion" && !ascii64(before) { // no se podría reponer
		return fmt.Errorf("la descripción de hoy no se podría reponer: %w", errForeign)
	}
	start := a.now().UTC()
	r := a.run(ctx, v)
	if !r.ok && r.err == nil {
		r.err = errNotApplied
	}
	today, errL := a.value(ctx, p, action) // lo que vale es lo leído, no lo contestado
	e.Writes = append(e.Writes, orders.PlanWrite{Action: action, Before: before, After: today, OK: errL == nil && today == want, Start: start, When: a.now().UTC()})
	if errL != nil {
		return errors.Join(r.err, errL)
	}
	switch {
	case today == want:
		return nil
	case r.err != nil:
		return r.err
	}
	return errNotApplied
}

func ascii64(t string) bool {
	return len(t) <= 64 && strings.IndexFunc(t, func(r rune) bool { return r < 32 || r > 126 }) < 0
}

// esperarDetras a que vuelva lo que había: el enlace y, si se reconoce, el vecino.
func (a *Actions) waitBehind(ctx context.Context, e *orders.PlanState, or orders.Plan, p port) (n int, who string, good bool) {
	e.Step = "esperando_enlace"
	a.viewPlan(e)
	a.wait(ctx, recordS*time.Second)
	until := func(s int, f func() bool) bool {
		for i := 0; ; i += 2 {
			if f() {
				return true
			}
			if i >= s || ctx.Err() != nil {
				return false
			}
			a.wait(ctx, 2*time.Second)
		}
	}
	if !until(planLinkS, func() bool { x, err := a.e.Read(ctx, operOid+"."+p.ifIndex); return err == nil && x.Num == 1 }) {
		return planLinkS, or.Neighbor.Name, false
	}
	if or.Neighbor.Type == "enlace" {
		return 0, "", true
	}
	e.Step = "esperando_vecino"
	a.viewPlan(e)
	n = neighborWait(or)
	return n, or.Neighbor.Name, until(n, func() bool { return a.isThere(ctx, *or.Neighbor, p) })
}

func (a *Actions) isThere(ctx context.Context, v orders.Neighbor, p port) bool {
	if v.Type == "cdp" {
		t, err := a.e.Table(ctx, cdpOid+"."+p.ifIndex)
		if err != nil {
			return false
		}
		for _, x := range t {
			if x.Text == v.MAC || x.Text == v.Name {
				return true
			}
		}
		return false
	}
	b := strings.Split(v.MAC, ":")
	oid := fdbOid
	for _, x := range b {
		k, err := strconv.ParseUint(x, 16, 8)
		if err != nil || len(b) != 6 {
			return false
		}
		oid += "." + strconv.FormatUint(k, 10)
	}
	x, err := a.e.Read(ctx, oid)
	if err != nil || x.Num == 0 {
		return false
	}
	and, err := a.e.Read(ctx, fmt.Sprintf("%s.%d", bridgeOid, x.Num))
	return err == nil && strconv.FormatInt(and.Num, 10) == p.ifIndex
}

// regresarPlan deja cada cosa como estaba, de la última a la primera. Solo lo que sigue como este plan lo dejó: lo que alguien más cambió no se toca.
// Mientras el switch no conteste insiste un rato; después dice qué no se sabe.
func (a *Actions) revertPlan(e *orders.PlanState, p port, f end) {
	ctx, closeFn := context.WithTimeout(context.Background(), planLimit) // aunque al plan se le haya acabado el tiempo
	defer closeFn()
	e.Step, e.Line = "deshaciendo", ""
	a.viewPlan(e)
	touched := len(e.Writes) > 0
	bad, raw, doubt, index := "", f.raw, false, false
	until := a.now().Add(roundLimit)
	for i := len(e.Done) - 1; i >= 0; i-- {
		h := &e.Done[i]
		if h.State == orders.Pending || h.State == orders.Returned {
			continue
		}
		if err := a.insist(ctx, until, func() error { return a.revertOne(ctx, e, p, h) }); err != nil {
			bad, raw = h.Action, strings.TrimPrefix(raw+"; "+err.Error(), "; ")
			doubt = doubt || h.State == orders.UnknownKnows
			index = index || errors.Is(err, errIndex)
			a.log.Error("plan sin regresar", "plan", e.ID, "accion", h.Action, "error", err)
		}
		h.When = a.now().UTC()
		if err := a.recordPlan(e, true); err != nil {
			a.log.Error("diario de planes", "error", err)
			a.viewPlan(e)
		}
	}
	switch {
	case index:
		a.finishPlan(e, orders.Review, "el puerto cambió de índice en el switch: no se escribió más, revísalo", texts.T("planestado.revisar.indice"), raw)
	case doubt:
		a.finishPlan(e, orders.Review, "el switch no contestó: no se sabe cómo quedó, revisa el puerto", texts.T("planestado.revisar.sin_contestar"), raw)
	case bad != "":
		a.finishPlan(e, orders.Failed, fmt.Sprintf("«%s» no se pudo regresar: mira el puerto", orders.Name(bad)), texts.T("planestado.fallo", "accion", bad), raw)
	case !touched && len(e.Writes) == 0 && f.t.Key != "planestado.regresada":
		a.finishPlan(e, orders.Undone, "no se tocó nada", texts.T("planestado.sin_tocar"), raw)
	default:
		a.finishPlan(e, orders.Undone, f.detail, f.t, raw)
	}
}

// insistir mientras no haya conexión. Un «no» del switch se intenta tres veces; lo que alguien más cambió, o un índice que ya es de otro puerto, ninguna.
func (a *Actions) insist(ctx context.Context, until time.Time, f func() error) error {
	waitTime, noes := 2*time.Second, 0
	for {
		err := f()
		if err == nil || errors.Is(err, errForeign) || errors.Is(err, errIndex) {
			return err
		}
		if answered(err) {
			if noes++; noes == 3 {
				return err
			}
		}
		if !a.now().Add(waitTime).Before(until) || ctx.Err() != nil {
			return err
		}
		a.wait(ctx, waitTime)
		waitTime = min(2*waitTime, maxWait)
	}
}

// contesto: el switch dijo que no, o se leyó que no quedó.
func answered(err error) bool {
	return errors.Is(err, snmp.ErrRejected) || errors.Is(err, errNotApplied)
}

// regresarUno. Su estado es lo que de verdad se sabe: lo último que se leyó, o que no se sabe.
func (a *Actions) revertOne(ctx context.Context, e *orders.PlanState, p port, h *orders.PlanDone) error {
	before := h.State
	h.State, h.Read = orders.UnknownKnows, nil
	if err := a.sameIndex(ctx, p); err != nil {
		return err
	}
	today, err := a.value(ctx, p, h.Action)
	if err != nil {
		return err
	}
	switch today {
	case h.Before:
		h.State = orders.Returned
		if before == orders.Tried && !slices.ContainsFunc(e.Writes, func(w orders.PlanWrite) bool { return w.Action == h.Action && w.OK }) {
			h.State = orders.NotApplied // nunca llegó a quedar
		}
		return nil
	case h.Want:
		h.State = orders.Remained // mientras no se regrese, así está
	default:
		h.State, h.Read = orders.Different, &today
		return fmt.Errorf("%s: %w", h.Action, errForeign)
	}
	err = a.writePlan(ctx, e, p, orders.Reverse(h.Action, h.Before), h.Before)
	if err == nil {
		h.State = orders.Returned
	} else if !answered(err) {
		h.State = orders.UnknownKnows // se mandó y no se sabe
	}
	return err
}

// cortados: los que quedaron a la mitad con el servicio. Al arrancar no se escribe nada en el switch: se dice lo que se sabe y que hay que mirar.
func (a *Actions) cut() {
	for _, id := range a.queue {
		e := clone(a.plans[id])
		if e.Phase != orders.InProgress {
			continue
		}
		for i := range e.Done {
			if h := &e.Done[i]; h.State == orders.Tried {
				h.State = orders.UnknownKnows
			}
		}
		a.closePlan(&e, orders.Review, "se cortó a la mitad: revisa el puerto", texts.T("planestado.revisar.cortado"), "")
		if err := a.recordPlan(&e, true); err != nil { // al volver a arrancar dirá lo mismo
			a.log.Error("diario de planes", "error", err)
		}
	}
}

func (a *Actions) closePlan(e *orders.PlanState, phase, detail string, t texts.Text, raw string) {
	now := a.now().UTC()
	e.Phase, e.Detail, e.Raw, e.Texts, e.End, e.Step, e.Line = phase, detail, raw, texts.Texts{"detalle": t}, &now, "", ""
	a.viewPlan(e)
}

func (a *Actions) finishPlan(e *orders.PlanState, phase, detail string, t texts.Text, raw string) {
	a.closePlan(e, phase, detail, t, raw)
	a.mu.Lock()
	a.seen = nil
	a.changes++
	a.mu.Unlock()
	for n, waitTime := 0, time.Second; ; n, waitTime = n+1, 2*waitTime { // sin anotar el final, al volver no se sabría que acabó
		err := a.recordPlan(e, true)
		if err == nil {
			return
		}
		a.log.Error("diario de planes: final sin anotar", "plan", e.ID, "fase", phase, "error", err)
		if n == final {
			return
		}
		a.wait(context.Background(), waitTime)
	}
}

func (a *Actions) mark(e *orders.PlanState, h *orders.PlanDone, state string) error {
	before := h.State
	h.State, h.When = state, a.now().UTC()
	err := a.recordPlan(e, true)
	if err != nil {
		if state == orders.Tried { // no se va a tocar
			h.State = before
		}
		return fmt.Errorf("%w: %w", errJournal, err)
	}
	return nil
}

func (a *Actions) viewPlan(e *orders.PlanState) { _ = a.recordPlan(e, false) }

func clone(e *orders.PlanState) orders.PlanState {
	c := *e
	c.Done, c.Writes = slices.Clone(e.Done), slices.Clone(e.Writes)
	return c
}

// escribirDiario agrega un renglón. Empieza con salto: si el anterior quedó partido (disco lleno, corte de luz), este no se le pega.
func (a *Actions) writeJournal(x any) error {
	if a.c.Journal == "" {
		return nil
	}
	j, err := json.Marshal(x)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.c.Journal, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(slices.Concat([]byte("\n"), j, []byte("\n")))
	return errors.Join(err, f.Sync(), f.Close())
}

// anotarPlan en el diario (antes de cada escritura: si el servicio se corta, se sabe qué regresar) y en memoria.
func (a *Actions) recordPlan(e *orders.PlanState, write bool) error {
	c := clone(e)
	a.mu.Lock()
	defer a.mu.Unlock()
	if write {
		if err := a.writeJournal(map[string]any{"plan": c}); err != nil {
			return err
		}
	}
	if a.plans[c.ID] == nil {
		if a.queue = append(a.queue, c.ID); len(a.queue) > maxPlans {
			delete(a.plans, a.queue[0])
			a.queue = a.queue[1:]
		}
	}
	a.plans[c.ID] = &c
	return nil
}

// EstadoPlan por su id.
func (a *Actions) PlanState(id string) (orders.PlanState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.plans[id]; e != nil {
		return clone(e), nil
	}
	return orders.PlanState{}, fault.NotFound("Ese plan no existe").T("error.plan.no_existe")
}
