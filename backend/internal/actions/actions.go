// Package acciones es el lado del núcleo: manda la orden al ejecutor, sigue su avance, deja rastro y avisa. No tiene credenciales ni PIN.
package actions

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	probe        = 500 * time.Millisecond
	pinLimit     = 15 * time.Second
	requestLimit = 45 * time.Second // valida contra el switch y verifica el PIN
	lightLimit   = 20 * time.Second
	maxMemory    = 200
	espDisp      = 3 * time.Second // lo que el final de una acción espera a la lectura nueva
)

var dispLimit = 15 * time.Second // por switch: el switch puede tardar

const notKnowsDetail = "el ejecutor no sabe cómo terminó: revisa el puerto"

// Ejecutor es el otro lado del socket.
type Executor interface {
	Request(ctx context.Context, method, rpath string, data, destination any) error
}

// Acciones del núcleo.
type Actions struct {
	e      Executor
	b      *db.Base
	bit    *auditlog.AuditLog
	now    func() time.Time
	log    *slog.Logger
	notify func(orders.State)
	active sync.WaitGroup
	ctx    context.Context

	OnClose    func(orders.State) // opcional: cómo acabó cada una, ya guardada
	NotifyPlan func(Plan)         // opcional: cada cambio de un plan de puerto
	Tasks      *tasks.Logging     // opcional: donde se ve la luz mientras se pide

	rounds    atomic.Int64 // planes mandados
	sending   atomic.Bool
	muPlan    sync.Mutex // un plan a la vez se elige, se guarda y se manda
	liveMu    sync.Mutex
	plan      *Plan                   // el plan que corre; nulo si ninguno
	scheduled map[string]string       // acción → cambio programado que la pidió
	progress  *orders.State           // la que el ejecutor dice que corre; nula si ninguna
	recall    map[string]orders.State // textos y duración de las últimas, en memoria: la tabla guarda solo el español
	order     []string

	notKnows time.Duration // cuánto se espera antes de creer que el ejecutor no la recibió

	rejectionMu sync.Mutex
	progressOf  string          // acción que estaba en curso en los últimos rechazos por ocupado
	recorded    map[string]bool // los que ya tienen renglón con esa en curso

	one    sync.Mutex // una lectura a la vez
	mu     sync.Mutex // lo último leído; nunca se tiene mientras se pregunta
	disp   []orders.Available
	prot   map[string]orders.Protected
	dispE  error                 // cómo salió la última lectura
	others map[string]*fromOther // los demás switches a los que escribe el ejecutor
}

// deOtro: lo último leído de otro switch.
type fromOther struct {
	disp  []orders.Available
	prot  map[string]orders.Protected
	dispE error
}

// Nuevas. ctx termina con el servicio.
func New(ctx context.Context, e Executor, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, log *slog.Logger, notify func(orders.State)) *Actions {
	return &Actions{ctx: ctx, e: e, b: b, bit: bit, now: now, log: log, notify: notify, recall: map[string]orders.State{}, scheduled: map[string]string{}, notKnows: requestLimit + 5*time.Second,
		dispE: fault.NotAvailable("ejecutor", "Todavía no se lee el switch").T("error.ejecutor.sin_leer")}
}

// Esperar a los que siguen una acción.
func (a *Actions) Wait() { a.active.Wait() }

func noExecutor(err error) error {
	if errors.Is(err, signing.ErrNoService) || errors.Is(err, signing.ErrNoResponse) {
		return fault.NotAvailable("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if f := fault.De(err); f != nil && strings.HasPrefix(f.Code, "firma") { // su 401 es entre servicios, no del usuario
		return fault.NotAvailable("ejecutor", "El ejecutor no reconoce al núcleo: revisa la llave y el reloj").T("error.ejecutor.no_reconoce")
	}
	return err
}

// PIN verifica con el ejecutor y deja rastro de los fallos. que y objeto dicen para qué se pidió.
func (a *Actions) PIN(ctx context.Context, pin, who, since, what, object string) error {
	// si quien pide corta la conexión, el intento se cuenta y se anota igual
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), pinLimit)
	defer end()
	err := a.e.Request(ctx, "POST", "/pin", orders.PIN{PIN: pin, Origin: since}, nil)
	if err == nil {
		return nil
	}
	return errors.Join(noExecutor(err), a.recordPIN(context.WithoutCancel(ctx), err, who, since, what, object))
}

// FijarPIN del primer arranque (0.1): el ejecutor lo guarda solo si no hay uno.
func (a *Actions) SetPIN(ctx context.Context, pin string) error {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), pinLimit)
	defer end()
	return noExecutor(a.e.Request(ctx, "POST", "/pin/fijar", orders.PIN{PIN: pin}, nil))
}

func (a *Actions) recordPIN(ctx context.Context, err error, who, since, what, object string) error {
	f := fault.De(err)
	if f == nil {
		return nil
	}
	if progress, _ := f.Detail["id"].(string); f.Code == "ocupado" && progress != "" { // el PIN era bueno: repetir lo mismo mientras corre esa acción no dice nada nuevo
		a.rejectionMu.Lock()
		defer a.rejectionMu.Unlock()
		if a.progressOf != progress {
			a.progressOf, a.recorded = progress, map[string]bool{}
		}
		k := strings.Join([]string{who, since, what, object}, "\n")
		if a.recorded[k] {
			return nil
		}
		if e := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(object), Detail: f.Message}); e != nil {
			return e
		}
		a.recorded[k] = true
		return nil
	}
	if e := a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(object), Detail: f.Message}); e != nil {
		return e
	}
	if f.Detail["bloqueo"] == true {
		return a.bit.Append(ctx, auditlog.AuditEntry{Who: who, Since: since, What: "bloqueo", Detail: "acciones bloqueadas 15 min tras 5 PIN incorrectos"})
	}
	return nil
}

// Ejecutar pide una acción. Regresa en cuanto el ejecutor la acepta; el avance llega por el flujo en vivo.
func (a *Actions) Run(ctx context.Context, or orders.Action, who string) (orders.State, error) {
	or.ID = ids.New()
	object := ""
	if or.Port != nil {
		object = clean(*or.Port)
	}
	if or.Switch != "" && or.Switch != reading.Main { // en la tabla y en la bitácora, «<clave> <puerto>»
		object = strings.TrimSpace(or.Switch + " " + object)
	}
	e, err := a.ask(ctx, orders.State{ID: or.ID, Action: clean(or.Action), Port: auditlog.Text(object)}, "/acciones", or, who, or.Origin)
	if err != nil && e.Phase == "" { // rechazada, o no hubo a quién pedirla: todo intento queda en la bitácora
		err = errors.Join(err, a.recordPIN(context.WithoutCancel(ctx), err, who, or.Origin, "accion: "+e.Action, object))
	}
	return e, err
}

// CorrerProgramada pide una que el ejecutor ya tiene permitida. Si no la acepta, no queda nada corriendo (fase vacía).
func (a *Actions) RunScheduled(ctx context.Context, id, permission, action, port string, due time.Time, who, since string) (orders.State, error) {
	a.liveMu.Lock()
	a.scheduled[id] = permission
	a.liveMu.Unlock()
	return a.ask(ctx, orders.State{ID: id, Action: action, Port: &port, Scheduled: permission}, "/permisos/"+permission+"/correr", orders.Occasion{ID: id, Due: due}, who, since)
}

// DeProgramada recuerda qué acción en curso pidió un cambio programado (tras un reinicio).
func (a *Actions) FromScheduled(id, permission string) {
	a.liveMu.Lock()
	a.scheduled[id] = permission
	a.liveMu.Unlock()
}

// Llamar al ejecutor, para quien lleva otra cosa con él (los permisos de los programados).
func (a *Actions) Call(ctx context.Context, method, rpath string, data, destination any) error {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), requestLimit)
	defer end()
	err := a.e.Request(ctx, method, rpath, data, destination)
	if errors.Is(err, signing.ErrNoResponse) {
		return errors.Join(ErrUnknownKnows, noExecutor(err))
	}
	return noExecutor(err)
}

// Preguntar al ejecutor algo que no cambia nada: se corta con ctx.
func (a *Actions) Ask(ctx context.Context, rpath string, destination any) error {
	ctx, end := context.WithTimeout(ctx, requestLimit)
	defer end()
	return noExecutor(a.e.Request(ctx, "GET", rpath, nil, destination))
}

// ErrNoSeSabe si el ejecutor alcanzó a recibirlo.
var ErrUnknownKnows = errors.New("no se sabe si el ejecutor lo recibió")

// AnotarRechazo deja rastro de un permiso que no se dio.
func (a *Actions) RecordRejection(ctx context.Context, err error, who, since, what, object string) error {
	return a.recordPIN(context.WithoutCancel(ctx), err, who, since, what, object)
}

// pedir al ejecutor una acción ya con su id. Fase vacía: no la aceptó.
func (a *Actions) ask(ctx context.Context, e orders.State, rpath string, data any, who, since string) (orders.State, error) {
	// se anota antes de pedirla: si el núcleo muere a la mitad, Recuperar sabe que existió
	e.Phase, e.Start = orders.InProgress, a.now().UTC()
	if err := a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES (?,?,?,?,'',?,?,?)",
		e.ID, e.Action, e.Port, e.Phase, e.Start.Unix(), who, since); err != nil {
		e.Phase = ""
		return e, err
	}
	asks, end := context.WithTimeout(context.WithoutCancel(ctx), requestLimit) // que quien pide se vaya no deja la orden a medias
	defer end()
	scheduled, object := e.Scheduled, e.Port
	err := a.e.Request(asks, "POST", rpath, data, &e)
	e.Scheduled = scheduled
	if errors.Is(err, signing.ErrNoResponse) { // no se sabe si alcanzó a aceptarla: se pregunta
		a.follow(e.ID, who, since)
		return e, fault.NotAvailable("ejecutor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.ejecutor.no_se_sabe").With(map[string]any{"accion": e.ID})
	}
	if err != nil {
		e.Phase = ""
		a.liveMu.Lock()
		delete(a.scheduled, e.ID)
		a.liveMu.Unlock()
		return e, errors.Join(noExecutor(err), a.exec(context.WithoutCancel(ctx), "DELETE FROM acciones WHERE id = ?", e.ID))
	}
	if err := a.bit.Append(context.WithoutCancel(ctx), auditlog.AuditEntry{Who: who, Since: since, What: "accion: " + e.Action, Object: object, OK: true, Detail: "aceptada"}); err != nil {
		a.log.Error("acción aceptada sin anotar", "id", e.ID, "error", err)
	}
	e = a.setProgress(e, who)
	a.follow(e.ID, who, since)
	return e, nil
}

// ponerCurso anota la que corre y avisa si es nueva o cambió de paso.
func (a *Actions) setProgress(e orders.State, who string) orders.State {
	e.Who, e.Raw = who, ""
	a.liveMu.Lock()
	e.Scheduled = a.scheduled[e.ID]
	equal := a.progress != nil && a.progress.ID == e.ID && a.progress.Step == e.Step
	a.progress = &e
	a.liveMu.Unlock()
	if !equal {
		a.notify(e)
	}
	return e
}

// Actual es la acción que corre ahora, para quien entra a media.
func (a *Actions) Current() *orders.State {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	return a.progress
}

// Luz de la impresora 3D por el ejecutor. Se anota antes de pedirla (sin asiento no hay cambio) y otra vez con el resultado.
func (a *Actions) Light(ctx context.Context, on bool, before *bool, who, since, device, name string) (err error) {
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), lightLimit) // que quien pide se vaya no la deja a medias
	defer end()
	mode := func(yes bool) *string {
		if yes {
			return auditlog.Text("encendida")
		}
		return auditlog.Text("apagada")
	}
	x := auditlog.AuditEntry{Who: who, Since: since, What: "luz de la impresora 3D", Object: auditlog.Text(device), After: mode(on), OK: true, Detail: "pedida"}
	if before != nil {
		x.Before = mode(*before)
	}
	if err := a.bit.Append(ctx, x); err != nil {
		return err
	}
	keys := map[bool]string{true: "tarea.luz.encendida", false: "tarea.luz.apagada"}
	tt := texts.Texts{"despues": texts.T(keys[on])}
	if before != nil {
		tt["antes"] = texts.T(keys[*before])
	}
	t := a.Tasks.Start(tasks.Task{Class: tasks.Light, Device: device, Name: name, Who: who, Before: x.Before, After: x.After, Texts: tt})
	defer t.Safe()
	err = a.e.Request(ctx, "POST", "/luz", orders.Light{On: on}, nil)
	x.Detail = "hecha"
	if errors.Is(err, signing.ErrNoResponse) {
		err = fault.NotAvailable("ejecutor", "No se sabe si la luz cambió: revísala").T("error.ejecutor.luz_no_se_sabe")
	} else {
		err = noExecutor(err)
	}
	if err != nil {
		x.OK, x.Detail = false, "falló"
		if f := fault.De(err); f != nil {
			x.Detail = f.Message
		}
	}
	err = errors.Join(err, a.bit.Append(context.WithoutCancel(ctx), x))
	t.Finish(err, *x.After, tt["despues"])
	return err
}

func (a *Actions) exec(ctx context.Context, q string, args ...any) error {
	return a.b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, q, args...); return err })
}

func clean(t string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, t))
	return string(r[:min(len(r), 40)])
}

func (a *Actions) follow(id, who, since string) {
	a.active.Go(func() {
		ctx, start := a.ctx, time.Now()
		for {
			waitTime := probe
			if time.Since(start) > time.Minute {
				waitTime = 10 * time.Second // el ejecutor puede tardar en volver: se sigue preguntando, con calma
			}
			select {
			case <-ctx.Done():
				return // al arrancar de nuevo, Recuperar pregunta cómo terminó
			case <-time.After(waitTime):
			}
			var e orders.State
			if err := a.e.Request(ctx, "GET", "/acciones/"+id, nil, &e); err != nil {
				if f := fault.De(err); f != nil && f.HTTP == 404 && time.Since(start) >= a.notKnows { // antes de eso puede estar formada, esperando el PIN
					e = orders.State{ID: id, Phase: orders.Failed, Detail: notKnowsDetail, Texts: texts.Texts{"detalle": texts.T("accion.fallo.no_sabe")}}
				} else {
					continue
				}
			}
			if e.Phase == orders.InProgress {
				a.setProgress(e, who)
			} else {
				if err := a.closeFn(context.WithoutCancel(ctx), e, who, since); err != nil {
					a.log.Error("cerrar acción", "id", id, "error", err)
					continue
				}
				return
			}
		}
	})
}

func (a *Actions) closeFn(ctx context.Context, e orders.State, who, since string) error {
	t := a.now().UTC()
	if e.End == nil {
		e.End = &t
	}
	if saved, err := a.State(ctx, e.ID); err == nil && e.Action == "" {
		e.Action, e.Port = saved.Action, saved.Port
	}
	object := e.Port
	if e.Switch != "" && e.Switch != reading.Main { // como el «aceptada»: «<clave> <puerto>» (B17)
		p := ""
		if e.Port != nil {
			p = *e.Port
		}
		if !strings.HasPrefix(p, e.Switch+" ") && p != e.Switch {
			or := strings.TrimSpace(e.Switch + " " + p)
			object = &or
		}
	}
	err := a.b.Tx(ctx, func(tx db.Querier) error {
		r, err := tx.ExecContext(ctx, "UPDATE acciones SET fase = ?, antes = ?, despues = ?, detalle = ?, fin = ? WHERE id = ? AND fase = 'en_curso'", e.Phase, e.Before, e.After, e.Detail, e.End.Unix(), e.ID)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return a.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "accion: " + e.Action, Object: object, Before: e.Before, After: e.After, OK: e.Phase == orders.Done, Detail: auditlog.WithRaw(e.Detail, e.Raw)}) // the raw part, admin only (audit 0.3 N2)
	})
	if err != nil {
		return err
	}
	e.Raw = ""
	a.remember(e)
	a.reread()
	a.liveMu.Lock()
	if a.progress != nil && a.progress.ID == e.ID {
		a.progress = nil
	}
	a.liveMu.Unlock()
	if n, err := a.State(ctx, e.ID); err == nil {
		e = n
	}
	a.liveMu.Lock()
	e.Scheduled = a.scheduled[e.ID]
	delete(a.scheduled, e.ID)
	a.liveMu.Unlock()
	a.notify(e)
	if a.OnClose != nil {
		a.OnClose(e)
	}
	return nil
}

// Recuperar sigue las acciones que quedaron en curso cuando el núcleo se apagó.
func (a *Actions) Recover(ctx context.Context) error {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT id, quien, desde FROM acciones WHERE fase = 'en_curso'")
	if err != nil {
		return err
	}
	defer f.Close()
	for f.Next() {
		var id, who, since string
		if err := f.Scan(&id, &who, &since); err != nil {
			return err
		}
		a.follow(id, who, since)
	}
	return errors.Join(f.Err(), a.recoverPlans(ctx))
}

const columns = "id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien"

func scan(f interface{ Scan(...any) error }) (e orders.State, err error) {
	var ini int64
	var end sql.NullInt64
	err = f.Scan(&e.ID, &e.Action, &e.Port, &e.Phase, &e.Before, &e.After, &e.Detail, &ini, &end, &e.Who)
	if e.Port != nil { // la de otro switch se guarda «<clave> <puerto>»
		if c, p, ok := reading.FromOtherSwitch(*e.Port); ok {
			e.Switch, e.Port = c, &p
		}
	}
	e.Start = time.Unix(ini, 0).UTC()
	if end.Valid {
		t := time.Unix(end.Int64, 0).UTC()
		e.End = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fault.NotFound("Esa acción no existe").T("error.accion.no_existe")
	}
	return e, err
}

// Estado de una acción.
func (a *Actions) State(ctx context.Context, id string) (orders.State, error) {
	e, err := scan(a.b.Reads().QueryRowContext(ctx, "SELECT "+columns+" FROM acciones WHERE id = ?", id))
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if e.Phase == orders.InProgress {
		if c := a.progress; c != nil && c.ID == id {
			return *c, err
		}
		return e, err
	}
	m := a.recall[id]
	e.Texts, e.LastsS = m.Texts, m.LastsS
	return e, err
}

func (a *Actions) remember(e orders.State) {
	a.liveMu.Lock()
	defer a.liveMu.Unlock()
	if _, there := a.recall[e.ID]; there {
		return
	}
	if a.order = append(a.order, e.ID); len(a.order) > maxMemory {
		delete(a.recall, a.order[0])
		a.order = a.order[1:]
	}
	a.recall[e.ID] = e
}

// SinGuardar: ¿el último cambio hecho es posterior al último «guardar»? La prueba de cable no cambia la configuración.
// Lo de un plan cuenta aunque no se sepa si quedó.
func (a *Actions) NoSave(ctx context.Context) (bool, error) {
	var x string
	// solo las del principal: las de otro switch van como «<clave> …» (B18)
	// y lo que acabó «no se sabe»: pudo cambiarla
	err := a.b.Reads().QueryRowContext(ctx, `SELECT accion FROM acciones WHERE (fase = 'hecha' OR fase = 'fallo' AND (detalle LIKE ? OR detalle = ?)) AND accion <> 'probar_cable'
		AND (puerto IS NULL OR puerto = '' OR instr(puerto, ' ') = 0 AND instr(puerto, '/') > 0) ORDER BY n DESC LIMIT 1`, planDetail+"%", notKnowsDetail).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && x != "guardar", err
}

// Hechas desde ini, para los incidentes.
func (a *Actions) Done(ctx context.Context, ini int64) ([]reports.Action, error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT fin, quien, accion, COALESCE(puerto, '') FROM acciones WHERE fase = 'hecha' AND fin >= ? ORDER BY n", ini)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []reports.Action
	for f.Next() {
		var x reports.Action
		if err := f.Scan(&x.TS, &x.Who, &x.Action, &x.Port); err != nil {
			return nil, err
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Entre dos momentos, las acabadas (bien o mal), para la línea de tiempo.
func (a *Actions) Between(ctx context.Context, since, until time.Time) ([]timeline.Action, error) {
	f, err := a.b.Reads().QueryContext(ctx, "SELECT id, accion, COALESCE(puerto, ''), COALESCE(antes, ''), COALESCE(despues, ''), detalle, inicio, fin, quien, desde, fase FROM acciones WHERE fase <> 'en_curso' AND fin BETWEEN ? AND ? ORDER BY n", since.Unix(), until.Unix())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []timeline.Action
	for f.Next() {
		var x timeline.Action
		var detail, phase string
		var ini, end int64
		if err := f.Scan(&x.ID, &x.Action, &x.Port, &x.Before, &x.After, &detail, &ini, &end, &x.Who, &x.Since, &phase); err != nil {
			return nil, err
		}
		x.Failed = phase != orders.Done
		x.Start, x.End = time.Unix(ini, 0).UTC(), time.Unix(end, 0).UTC()
		if p := strings.Fields(detail); len(p) == 3 && strings.HasPrefix(detail, planDetail) {
			x.Template, x.Plan = p[1], p[2]
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Disponibles: lo último leído, sin esperar a nadie. Si la última lectura falló, el motivo: la lista no lleva hora y de todos modos no se podría hacer nada.
func (a *Actions) Available() ([]orders.Available, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dispE != nil {
		return nil, a.dispE
	}
	return a.disp, nil
}

// Protegidos: la última lista leída, aunque ahora el ejecutor no conteste.
func (a *Actions) Protected() map[string]orders.Protected {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prot
}

// Refrescar pregunta al ejecutor, que lee el switch. Lo llama el núcleo cada poco y el final de cada acción; nunca quien mira.
func (a *Actions) Refresh() {
	a.one.Lock()
	defer a.one.Unlock()
	ctx, end := context.WithTimeout(a.ctx, dispLimit)
	defer end()
	var (
		disp []orders.Available
		prot map[string]orders.Protected
	)
	errP := a.e.Request(ctx, "GET", "/protegidos", nil, &prot) // no necesita al switch
	err := a.e.Request(ctx, "GET", "/disponibles", nil, &disp)
	var keys []string
	others := map[string]*fromOther{}
	cs, endS := context.WithTimeout(a.ctx, dispLimit)
	defer endS()
	if a.e.Request(cs, "GET", "/switches", nil, &keys) == nil { // un ejecutor viejo no lo tiene: solo el principal
		for _, c := range keys {
			if c == reading.Main {
				continue
			}
			x := &fromOther{}
			cx, xEnd := context.WithTimeout(a.ctx, dispLimit) // cada switch su tiempo: si el principal lo agota, los otros no quedan sin leer
			if e := a.e.Request(cx, "GET", "/protegidos?switch="+c, nil, &x.prot); e != nil {
				x.prot = nil
			}
			x.dispE = noExecutor(a.e.Request(cx, "GET", "/disponibles?switch="+c, nil, &x.disp))
			xEnd()
			others[c] = x
		}
	}
	if a.ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if errP == nil {
		a.prot = prot
	}
	a.disp, a.dispE = disp, noExecutor(err)
	a.others = others
}

// Escriben: los demás switches a los que el ejecutor escribe, en orden.
func (a *Actions) Write() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Sorted(maps.Keys(a.others))
}

// DisponiblesDe otro switch, como Disponibles.
func (a *Actions) AvailableOf(keyName string) ([]orders.Available, error) {
	if keyName == reading.Main {
		return a.Available()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.others[keyName]
	if x == nil {
		return nil, fault.NotAvailable("ejecutor", "Todavía no se lee el switch").T("error.ejecutor.sin_leer")
	}
	if x.dispE != nil {
		return nil, x.dispE
	}
	return x.disp, nil
}

// ProtegidosDe otro switch, como Protegidos.
func (a *Actions) ProtectedOf(keyName string) map[string]orders.Protected {
	if keyName == reading.Main {
		return a.Protected()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if x := a.others[keyName]; x != nil {
		return x.prot
	}
	return nil
}

// releer tras un cambio, para que quien se entere ya vea lo nuevo; si el switch tarda, se sigue sin esperar más.
func (a *Actions) reread() {
	ready := make(chan struct{})
	a.active.Go(func() { a.Refresh(); close(ready) })
	select {
	case <-ready:
	case <-time.After(espDisp):
	}
}
