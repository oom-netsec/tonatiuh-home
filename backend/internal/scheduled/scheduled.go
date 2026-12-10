// Package programadas lleva la agenda de los cambios programados. El permiso, dado con el PIN, lo guarda el ejecutor: aquí se decide cuándo pedirle que lo
// corra, se revalida lo que solo el núcleo sabe y se cuenta cómo salió. Lo que no se corrió a su hora no se corre después.
package scheduled

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

const (
	Max     = 20
	late    = 2 * time.Minute  // más que esto después de su hora ya no se corre
	jump    = 30 * time.Second // la hora avanzó distinto que el tiempo: saltó
	maxRuns = 200              // por cambio
	maxOld  = 100              // inactivas que se recuerdan
	turnExp = 100 * time.Second
	keyName = "scheduled_change " // en ajustes, con su id: sin tabla nueva, volver a la versión anterior no exige reponer datos
)

// Resultados de una corrida.
const (
	InProgress = "in_progress"
	Done       = "done"
	Failed     = "failed"
	UnknownDid = "not_done"
)

// Corrida de una ocasión.
type Run struct {
	N      int         `json:"n"` // en el orden en que se decidió: la hora puede regresar
	Due    time.Time   `json:"due"`
	When   *time.Time  `json:"when"`
	Result string      `json:"result"`
	Action *string     `json:"action"`
	Reason string      `json:"reason"`
	Texts  texts.Texts `json:"texts,omitempty"`
}

// Cancelada por quién y cuándo.
type Cancelled struct {
	Who  string    `json:"who"`
	When time.Time `json:"when"`
}

// Programada es un cambio y su historia, de la corrida más nueva a la más vieja.
type Scheduled struct {
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Port     string         `json:"port"`
	Switch   string         `json:"switch,omitempty"` // clave, si no es el principal
	Value    *string        `json:"value"`
	When     scheduler.When `json:"when"`
	Timezone string         `json:"timezone"`
	Who      string         `json:"who"`
	Account  string         `json:"account"` // su id: una cuenta nueva con el mismo nombre no hereda nada
	Since    string         `json:"since"`
	Created  time.Time      `json:"created"`
	Active   bool           `json:"active"`
	// PorConfirmar: entró al importar con aviso; no corre ni tiene permiso hasta que el dueño la confirme con PIN.
	ToConfirm bool       `json:"toConfirm,omitempty"`
	Warning   *string    `json:"warning,omitempty"`
	Cancelled *Cancelled `json:"cancelled"`
	Seen      time.Time  `json:"view"` // hasta qué ocasión ya se decidió
	Runs      []Run      `json:"runs"`
}

// interno: el puerto como se guarda en acciones y planes («<clave> <puerto>» si es de otro switch).
func (p Scheduled) internal() string {
	return reading.InternalPort(cmp.Or(p.Switch, reading.Main), p.Port)
}

// Siguiente ocasión; nula si ya no hay.
func (p Scheduled) Next(now time.Time, z *time.Location) *time.Time {
	if !p.Active {
		return nil
	}
	t, there := p.When.Next(now, z)
	if !there {
		return nil
	}
	return &t
}

// Servicio que lleva la agenda.
type Service struct {
	b        *db.Base
	bit      *auditlog.AuditLog
	ac       *actions.Actions
	timezone *time.Location
	now      func() time.Time
	mono     func() time.Duration // tiempo que de verdad pasó, sin mirar la hora
	sync     func() bool          // la hora del sistema es de fiar
	log      *slog.Logger

	IsAdmin func(ctx context.Context, account string) (bool, error)
	Notify  func(Scheduled)

	mu            sync.Mutex // una revisión a la vez
	permissionsMu sync.Mutex // un permiso recién dado y todavía sin guardar no es huérfano
	autMu         sync.Mutex
	knows         bool            // ya se preguntó al ejecutor
	revoked       map[string]bool // los permisos que tiene: si ya no valen
	ran           bool            // ya miró alguna vez la agenda
	wallSegment   time.Time       // la última vez que se miró
	past          time.Duration
	rounds        int
	sleep         func(context.Context, time.Duration)
}

// Nuevo servicio.
func New(b *db.Base, bit *auditlog.AuditLog, ac *actions.Actions, timezone *time.Location, now func() time.Time, sync func() bool, log *slog.Logger) *Service {
	ini := time.Now()
	return &Service{b: b, bit: bit, ac: ac, timezone: timezone, now: now, mono: func() time.Duration { return time.Since(ini) }, sync: sync, log: log, revoked: map[string]bool{}, Notify: func(Scheduled) {},
		sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		}}
}

func (s *Service) read(ctx context.Context, c db.Querier) ([]Scheduled, error) {
	f, err := c.QueryContext(ctx, "SELECT value FROM settings WHERE substr(key, 1, ?) = ?", len(keyName), keyName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := []Scheduled{}
	for f.Next() {
		var t string
		var p Scheduled
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(t), &p); err != nil || p.ID == "" { // una dañada no se corre, ni detiene a las demás
			s.log.Error("programada que no se entiende", "error", err)
			continue
		}
		l = append(l, p)
	}
	slices.SortFunc(l, func(a, b Scheduled) int { return b.Created.Compare(a.Created) })
	return l, f.Err()
}

// Lista de todas, de la más nueva.
func (s *Service) List(ctx context.Context) ([]Scheduled, error) { return s.read(ctx, s.b.Reads()) }

func notFound() error {
	return fault.NotFound("Ese cambio programado no existe").T("error.scheduledChange.not_found")
}

// Una por su id.
func (s *Service) Una(ctx context.Context, id string) (Scheduled, error) {
	l, err := s.List(ctx)
	for _, p := range l {
		if p.ID == id {
			return p, err
		}
	}
	return Scheduled{}, errors.Join(err, notFound())
}

func (s *Service) set(ctx context.Context, tx db.Querier, p Scheduled) error {
	if len(p.Runs) > maxRuns {
		p.Runs = p.Runs[:maxRuns]
	}
	j, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName+p.ID, string(j))
	return err
}

// cambiar una, con sus asientos, si todavía está.
func (s *Service) change(ctx context.Context, id string, f func(*Scheduled) ([]auditlog.AuditEntry, error)) (p Scheduled, err error) {
	err = s.b.Tx(ctx, func(tx db.Querier) error {
		l, err := s.read(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(l, func(x Scheduled) bool { return x.ID == id })
		if i < 0 {
			return notFound()
		}
		p = l[i]
		as, err := f(&p)
		if err != nil {
			return err
		}
		if err := s.set(ctx, tx, p); err != nil {
			return err
		}
		for _, a := range as {
			if err := s.bit.Record(ctx, tx, a); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.Notify(p)
	}
	return p, err
}

func (s *Service) auditEntry(p Scheduled, what string, ok bool, detail string) auditlog.AuditEntry {
	return auditlog.AuditEntry{Who: p.Who, Since: p.Since, What: "scheduled change: " + what, Object: auditlog.Text(p.internal()), Before: nil, After: p.Value, OK: ok, Detail: p.Action + ": " + detail}
}

// Crear una: el ejecutor da el permiso con el PIN.
func (s *Service) Create(ctx context.Context, p Scheduled, pin string, confirmed bool) (Scheduled, error) {
	if !p.When.Valid() {
		return p, fault.Invalid("when", "Falta la fecha o los días").T("error.scheduledChange.when")
	}
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	p.ID, p.Timezone, p.Active, p.Runs = ids.New(), s.timezone.String(), true, []Run{}
	var r orders.Permission
	err := s.ac.Call(ctx, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: orders.Permission{Switch: p.Switch, ID: p.ID, Action: p.Action, Port: p.Port, Value: p.Value, When: p.When, Timezone: p.Timezone, Who: p.Who, Origin: p.Since, Confirmed: confirmed}}, &r)
	if err != nil {
		if errors.Is(err, actions.ErrUnknownKnows) { // si alcanzó a darlo, que no quede sin dueño
			_ = s.ac.Call(ctx, "DELETE", "/permissions/"+p.ID, nil, nil)
		}
		return p, errors.Join(err, s.ac.RecordRejection(ctx, err, p.Who, p.Since, "scheduled change: create", p.internal()))
	}
	p.Created = r.Created
	p.Seen = r.Created
	err = s.b.Tx(context.WithoutCancel(ctx), func(tx db.Querier) error {
		if err := s.prune(ctx, tx); err != nil {
			return err
		}
		if err := s.set(ctx, tx, p); err != nil {
			return err
		}
		return s.bit.Record(ctx, tx, s.auditEntry(p, "create", true, strings.Join(append(append([]string{p.When.Type}, p.When.Days...), strings.TrimSpace(p.When.Date+" "+p.When.Hour), p.Timezone), " ")))
	})
	if err != nil { // sin guardarlo aquí nadie lo correría: se quita el permiso
		return p, errors.Join(err, s.ac.Call(ctx, "DELETE", "/permissions/"+p.ID, nil, nil))
	}
	s.recordPermission(p.ID, true)
	s.Notify(p)
	return p, nil
}

func (s *Service) recordPermission(id string, there bool) {
	s.autMu.Lock()
	defer s.autMu.Unlock()
	if delete(s.revoked, id); there {
		s.revoked[id] = false
	}
}

// SinPermiso: por qué el ejecutor ya no la correría; nulo si la correría, o si todavía no se le pregunta.
func (s *Service) NoPermission(id string) (said string, t *texts.Text) {
	s.autMu.Lock()
	defer s.autMu.Unlock()
	revoked, there := s.revoked[id]
	var m reason
	switch {
	case !s.knows, there && !revoked:
		return "", nil
	case there:
		m = changePin()
	default:
		m = noPermission()
	}
	return m.t, &m.x
}

// podar las inactivas más viejas.
func (s *Service) prune(ctx context.Context, tx db.Querier) error {
	l, err := s.read(ctx, tx)
	if err != nil {
		return err
	}
	n := 0
	for _, p := range l {
		if p.Active {
			continue
		}
		if n++; n > maxOld {
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func finished() error {
	return fault.Conflict("finished", "Ya acabó o se canceló").T("error.scheduledChange.finished")
}

// Cancelar una activa. Primero se quita el permiso: si el ejecutor no contesta, no se dice que se canceló.
func (s *Service) Cancel(ctx context.Context, id, who, since string) error {
	p, err := s.Una(ctx, id)
	if err != nil {
		return err
	}
	if !p.Active && !p.ToConfirm {
		return finished()
	}
	if p.Active {
		if err := s.ac.Call(ctx, "DELETE", "/permissions/"+id, nil, nil); err != nil {
			return err
		}
	}
	_, err = s.change(context.WithoutCancel(ctx), id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		if !p.Active && !p.ToConfirm { // corrió, o alguien la canceló primero
			return nil, finished()
		}
		p.Active, p.ToConfirm, p.Cancelled = false, false, &Cancelled{who, s.now().UTC()}
		a := s.auditEntry(*p, "cancel", true, "la programó "+p.Who)
		a.Who, a.Since = who, since
		return []auditlog.AuditEntry{a}, nil
	})
	if err == nil {
		s.recordPermission(id, false)
	}
	return err
}

func notToConfirm() error {
	return fault.Conflict("not_pending_confirmation", "Esa programada no está por confirmar").T("error.scheduledChange.not_pending_confirmation")
}

// Confirmar una que entró al importar con aviso: el ejecutor da el permiso con el PIN y, sin confirmado, contesta su 428 con el
// aviso. Queda activa a nombre de quien la confirma.
func (s *Service) Confirm(ctx context.Context, id, pin string, confirmed bool, who, account, since string) (Scheduled, error) {
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	p, err := s.Una(ctx, id)
	if err != nil {
		return p, err
	}
	if !p.ToConfirm {
		return p, notToConfirm()
	}
	p.Who, p.Account, p.Since = who, account, since
	x := permission(p)
	x.Confirmed = confirmed
	var r orders.Permission
	if err := s.ac.Call(ctx, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: x}, &r); err != nil {
		if errors.Is(err, actions.ErrUnknownKnows) { // si alcanzó a darlo, que no quede sin dueño
			_ = s.ac.Call(context.WithoutCancel(ctx), "DELETE", "/permissions/"+id, nil, nil)
		}
		return p, errors.Join(err, s.ac.RecordRejection(ctx, err, who, since, "scheduled change: confirm", p.internal()))
	}
	p, err = s.change(context.WithoutCancel(ctx), id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		if !p.ToConfirm { // alguien la canceló mientras
			return nil, notToConfirm()
		}
		p.Active, p.ToConfirm, p.Warning, p.Seen = true, false, nil, r.Created
		p.Who, p.Account, p.Since = who, account, since
		return []auditlog.AuditEntry{s.auditEntry(*p, "confirm", true, "entró al importar")}, nil
	})
	if err != nil { // sin guardarla activa nadie la correría: se quita el permiso
		return p, errors.Join(err, s.ac.Call(context.WithoutCancel(ctx), "DELETE", "/permissions/"+id, nil, nil))
	}
	s.recordPermission(id, true)
	return p, nil
}

// ── la agenda ───────────────────────────────────────────────────────────────

type reason struct {
	t string
	x texts.Text
}

func off() reason {
	return reason{"A esa hora Tonatiuh no estaba corriendo", texts.T("scheduledChange.skipped.off")}
}

func noPermission() reason {
	return reason{"El ejecutor ya no tiene el permiso", texts.T("scheduledChange.skipped.permission")}
}

func changePin() reason {
	return reason{"Cambió el PIN: cancélala y vuelve a programarla", texts.T("scheduledChange.skipped.pin_change")}
}

func busy() reason {
	return reason{"Había otra acción en curso", texts.T("scheduledChange.skipped.busy")}
}

func clock() reason {
	return reason{"La hora del servidor saltó o no era de fiar", texts.T("scheduledChange.skipped.clock")}
}

// Revisar qué toca. Se llama cada pocos segundos. Con la hora sin sincronizar no decide nada: cuando ya sea de fiar, lo que pasó mientras no se corre.
func (s *Service) Review(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, mono := s.now(), s.mono()
	if !s.sync() {
		s.wallSegment = time.Time{}
		return nil
	}
	first := s.wallSegment.IsZero()
	hop := !first && (now.Sub(s.wallSegment)-(mono-s.past)).Abs() > jump
	before, byClock := s.wallSegment, hop || first && s.ran // ya corría y la hora dejó de ser de fiar
	s.ran = true
	s.wallSegment, s.past = now.Round(0), mono
	l, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, p := range l {
		if !p.Active {
			continue
		}
		if err := s.fromA(ctx, p, now, before, first, hop, byClock); err != nil {
			s.log.Error("scheduledChange", "id", p.ID, "error", err)
		}
	}
	if s.rounds++; s.rounds%60 == 1 {
		s.match(ctx)
	}
	return nil
}

// cuadrar quita del ejecutor los permisos que aquí ya nadie usa.
func (s *Service) match(ctx context.Context) {
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	var ps []orders.Permission
	there := map[string]bool{}
	l, err := s.List(ctx)
	if err != nil || s.ac.Call(ctx, "GET", "/permissions", nil, &ps) != nil {
		return
	}
	for _, x := range ps {
		if !slices.ContainsFunc(l, func(p Scheduled) bool { return p.ID == x.ID && p.Active && fromSame(p, x) }) { // el ejecutor corre lo de su permiso
			_ = s.ac.Call(ctx, "DELETE", "/permissions/"+x.ID, nil, nil)
			continue
		}
		there[x.ID] = x.Revoked
	}
	s.autMu.Lock()
	before, knew := s.revoked, s.knows
	s.revoked, s.knows = there, true
	s.autMu.Unlock()
	for _, p := range l { // la pantalla se entera de que hay que volver a autorizarla
		a, was := before[p.ID]
		if z, remains := there[p.ID]; p.Active && knew && (was != remains || a != z) {
			s.Notify(p)
		}
	}
}

func (s *Service) fromA(ctx context.Context, p Scheduled, now, before time.Time, first, hop, byClock bool) error {
	ret := p.Seen.After(now.Add(time.Minute))
	if ret {
		var err error
		if p, err = s.revert(ctx, p.ID, now); err != nil {
			return err
		}
	}
	m := off()
	switch {
	case byClock || ret:
		m = clock()
	case !first:
		m = busy()
	}
	var lost []time.Time
	since := p.Seen
	z := s.timezone // la suya, la de su permiso: si cambia la de la configuración, no se mueve
	if l, err := time.LoadLocation(p.Timezone); err == nil && p.Timezone != "" {
		z = l
	}
	for range 1000 { // una semanal de años atrás se acaba de ver en la siguiente vuelta
		t, there := p.When.Next(since, z)
		if !there || t.After(s.now()) {
			break
		}
		since = t
		switch {
		case slices.ContainsFunc(p.Runs, func(c Run) bool { return c.Due.Equal(t) && c.Result != UnknownDid }): // la hora regresó: esa ya corrió
		case ret || first || hop && t.After(before) || s.now().Sub(t) > late:
			lost = append(lost, t)
		default:
			if err := s.lose(ctx, p.ID, lost, m); err != nil {
				return err
			}
			lost = nil
			if err := s.run(ctx, p.ID, t); err != nil {
				return err
			}
		}
	}
	return s.lose(ctx, p.ID, lost, m)
}

// regresar la agenda cuando la hora, que había saltado adelante, se corrige: se vuelve a lo último que se decidió de verdad, y lo que se dio por perdido de días
// que todavía no llegan deja de contar.
func (s *Service) revert(ctx context.Context, id string, now time.Time) (Scheduled, error) {
	return s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		limit, n := now.Add(time.Minute), len(p.Runs)
		p.Runs = slices.DeleteFunc(p.Runs, func(c Run) bool { return c.Result == UnknownDid && c.Due.After(limit) })
		p.Seen = p.Created
		for _, c := range p.Runs {
			if c.Due.After(p.Seen) && !c.Due.After(now) {
				p.Seen = c.Due
			}
		}
		if p.Seen.After(now) {
			p.Seen = now
		}
		if len(p.Runs) == n { // solo se atrasó un poco
			return nil, nil
		}
		m := clock()
		p.record(Run{Due: now.UTC().Truncate(time.Second), Result: UnknownDid, Reason: m.t, Texts: texts.Texts{"reason": m.x}})
		p.Seen = now // lo de en medio va en ese renglón
		return []auditlog.AuditEntry{s.auditEntry(*p, "no se hizo", false, m.t)}, nil
	})
}

// anotar una corrida, la más nueva primero.
func (p *Scheduled) record(c Run) {
	c.N = 1
	if len(p.Runs) > 0 {
		c.N = p.Runs[0].N + 1
	}
	p.Runs = slices.Insert(p.Runs, 0, c)
}

// perder ocasiones que nadie corrió: no se repiten, y se dice.
func (s *Service) lose(ctx context.Context, id string, l []time.Time, m reason) error {
	if len(l) == 0 {
		return nil
	}
	p, err := s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		for _, t := range l[max(0, len(l)-10):] { // un mes sin luz no llena la historia
			p.record(Run{Due: t, Result: UnknownDid, Reason: m.t, Texts: texts.Texts{"reason": m.x}})
		}
		s.advance(p, l[len(l)-1])
		a := s.auditEntry(*p, "no se hizo", false, m.t)
		if len(l) > 1 {
			a.Detail += " (" + l[0].In(s.timezone).Format("2006-01-02 15:04") + " a " + l[len(l)-1].In(s.timezone).Format("2006-01-02 15:04") + ")"
		}
		return []auditlog.AuditEntry{a}, nil
	})
	if err == nil && !p.Active {
		_ = s.ac.Call(ctx, "DELETE", "/permissions/"+id, nil, nil)
	}
	return err
}

// avanzar: esa ocasión ya se decidió.
func (s *Service) advance(p *Scheduled, t time.Time) {
	p.Seen = t
	if p.When.Type == "once" {
		p.Active = false
	}
}

func (s *Service) run(ctx context.Context, id string, t time.Time) error {
	for n := time.Duration(0); n < turnExp; n += time.Second { // dos a la misma hora van una tras otra
		if c := s.ac.Current(); c == nil || c.Scheduled == "" {
			break
		}
		s.sleep(ctx, time.Second)
	}
	action, now := ids.New(), s.now().UTC()
	p, err := s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) { // antes de pedirla: si el núcleo muere, la ocasión ya se gastó
		if !p.Active { // se canceló mientras esperaba su turno
			return nil, finished()
		}
		p.record(Run{Due: t, When: &now, Result: InProgress, Action: &action})
		s.advance(p, t)
		return nil, nil
	})
	if err != nil {
		return err
	}
	no := func(m reason, result string) error {
		_, err := s.change(context.WithoutCancel(ctx), id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
			for i := range p.Runs {
				if c := &p.Runs[i]; c.Action != nil && *c.Action == action {
					c.Result, c.Reason, c.Texts, c.Action = result, m.t, texts.Texts{"reason": m.x}, nil
				}
			}
			return []auditlog.AuditEntry{s.auditEntry(*p, "no se hizo", false, m.t)}, nil
		})
		return err
	}
	noBase := reason{"No hacía falta o no se podía: Error interno", texts.T("scheduledChange.skipped.state", "reason", texts.T("error.request.internal"))} // Un error de la base no culpa a nadie
	si, err := s.IsAdmin(ctx, p.Account)
	if err != nil {
		return errors.Join(err, no(noBase, UnknownDid))
	}
	if !si {
		return no(reason{"Quien la programó ya no puede cambiar nada", texts.T("scheduledChange.skipped.user")}, UnknownDid)
	}
	plan, err := s.ac.PlanOf(ctx, p.internal())
	if err != nil {
		return errors.Join(err, no(noBase, UnknownDid))
	}
	if plan != nil && plan.Open() {
		return errors.Join(err, no(reason{p.Port + " tiene un plan sin cerrar", texts.T("scheduledChange.skipped.plan", "port", p.Port)}, UnknownDid))
	}
	if s.ac.CurrentPlan() != nil {
		return no(busy(), UnknownDid)
	}
	e, err := s.ac.RunScheduled(ctx, action, id, p.Action, p.internal(), t, p.Who, p.Since)
	if err == nil || e.Phase != "" { // corre, o se está preguntando: lo dice AlCerrar
		return nil
	}
	m, result := why(err, p.Port)
	return no(m, result)
}

// porque no la aceptó el ejecutor.
func why(err error, port string) (reason, string) {
	f := fault.From(err)
	if f == nil || f.Text == nil {
		return reason{"No hacía falta o no se podía: Error interno", texts.T("scheduledChange.skipped.state", "reason", texts.T("error.request.internal"))}, UnknownDid
	}
	switch {
	case f.HTTP == 403:
		return reason{port + " ahora está protegido", texts.T("scheduledChange.skipped.protected", "port", port)}, UnknownDid
	case f.Code == "busy":
		return busy(), UnknownDid
	case f.Code == "clock":
		return clock(), UnknownDid
	case f.Code == "gastada", f.HTTP == 404:
		return noPermission(), UnknownDid
	case f.Text.Key == "error.executor.no_pin":
		return reason{"Ya no hay PIN configurado en el ejecutor", texts.T("scheduledChange.skipped.pin")}, UnknownDid
	case f.Code == "change":
		return reason{f.Message, *f.Text}, UnknownDid
	case f.HTTP == 502:
		return reason{"El switch no contestó: no se insiste", texts.T("scheduledChange.failed.no_answer")}, Failed
	}
	p := f.Public()
	return reason{"No hacía falta o no se podía: " + p.Message, texts.T("scheduledChange.skipped.state", "reason", *p.Text)}, UnknownDid
}

// Cerrada una acción: si era de un programado, se apunta cómo salió.
func (s *Service) Closed(e orders.State) {
	if e.Scheduled == "" {
		return
	}
	_, err := s.change(context.Background(), e.Scheduled, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		for i := range p.Runs {
			c := &p.Runs[i]
			if c.Action == nil || *c.Action != e.ID || c.Result != InProgress {
				continue
			}
			c.Result, c.Reason, c.Texts = Done, "Se hizo", texts.Texts{"reason": texts.T("scheduledChange.done")}
			if e.Phase != orders.Done {
				c.Result, c.Reason, c.Texts = Failed, e.Detail, nil
				if t, there := e.Texts["detail"]; there {
					c.Texts = texts.Texts{"reason": t}
				}
			}
		}
		return nil, nil
	})
	if err != nil {
		s.log.Error("programada: apuntar cómo salió", "id", e.Scheduled, "error", err)
	}
}

// Recuperar tras un reinicio: las que quedaron en curso, o las sigue su acción o no se sabe y se dice. Antes de Acciones.Recuperar.
func (s *Service) Recover(ctx context.Context) error {
	l, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, p := range l {
		for _, c := range p.Runs {
			if c.Result != InProgress || c.Action == nil {
				continue
			}
			if e, err := s.ac.State(ctx, *c.Action); err == nil && e.Phase == orders.InProgress {
				s.ac.FromScheduled(*c.Action, p.ID)
				continue
			}
			e, errE := s.ac.State(ctx, *c.Action)
			if _, err := s.change(ctx, p.ID, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
				for i := range p.Runs {
					x := &p.Runs[i]
					if x.Action == nil || *x.Action != *c.Action {
						continue
					}
					switch {
					case errE != nil: // nunca se llegó a pedir
						m := off()
						x.Result, x.Action, x.Reason, x.Texts = UnknownDid, nil, m.t, texts.Texts{"reason": m.x}
						return []auditlog.AuditEntry{s.auditEntry(*p, "no se hizo", false, m.t)}, nil
					case e.Phase == orders.Done:
						x.Result, x.Reason, x.Texts = Done, "Se hizo", texts.Texts{"reason": texts.T("scheduledChange.done")}
					default:
						x.Result, x.Reason, x.Texts = Failed, e.Detail, nil
					}
				}
				return nil, nil
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// LeerEn: todas, en la transacción de quien llama.
func (s *Service) ReadIn(ctx context.Context, c db.Querier) ([]Scheduled, error) {
	return s.read(ctx, c)
}

// PonerEn guarda una en la transacción de quien llama, sin asiento: lo anota quien importa.
func (s *Service) SetIn(ctx context.Context, tx db.Querier, p Scheduled) error {
	return s.set(ctx, tx, p)
}

// delMismo: el permiso es de lo que dice la programada. Uno de otra cosa con el mismo id (una importación a medias) se quita.
func fromSame(p Scheduled, x orders.Permission) bool {
	value := func(v *string) string {
		if v == nil {
			return "\x00"
		}
		return *v
	}
	return p.Switch == x.Switch && p.Action == x.Action && p.Port == x.Port && value(p.Value) == value(x.Value) && p.When.Same(x.When)
}

func permission(p Scheduled) orders.Permission {
	return orders.Permission{Switch: p.Switch, ID: p.ID, Action: p.Action, Port: p.Port, Value: p.Value, When: p.When, Timezone: p.Timezone, Who: p.Who, Origin: p.Since, Confirmed: true}
}

// Importar: las que salen pierden su permiso y las que entran reciben uno con el PIN (ya vieron el simulacro: van confirmadas); luego guardar,
// con la hora en que el ejecutor dio cada uno. Si algo falla, los permisos regresan como estaban, lo mejor que se puede. Mientras, nadie cuadra.
func (s *Service) Import(ctx context.Context, enter, leave []Scheduled, pin string, save func(dice map[string]time.Time) error) error {
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	var removed []Scheduled
	dice := map[string]time.Time{}
	undo := func() {
		c := context.WithoutCancel(ctx)
		for id := range dice {
			if err := s.ac.Call(c, "DELETE", "/permissions/"+id, nil, nil); err != nil { // cuadrar lo quita después: no es de lo que dice la base
				s.log.Error("importar: no se quitó un permiso nuevo", "scheduledChange", id, "error", err)
			}
		}
		for _, p := range removed {
			var r orders.Permission
			if err := s.ac.Call(c, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: permission(p)}, &r); err != nil {
				s.log.Error("importar: no se regresó un permiso", "scheduledChange", p.ID, "error", err)
			}
		}
	}
	for _, p := range leave {
		if err := s.ac.Call(ctx, "DELETE", "/permissions/"+p.ID, nil, nil); err != nil {
			undo()
			return err
		}
		removed = append(removed, p)
	}
	for _, p := range enter {
		var r orders.Permission
		if err := s.ac.Call(ctx, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: permission(p)}, &r); err != nil {
			if errors.Is(err, actions.ErrUnknownKnows) { // si alcanzó a darlo, que no quede sin dueño
				_ = s.ac.Call(context.WithoutCancel(ctx), "DELETE", "/permissions/"+p.ID, nil, nil)
			}
			undo()
			return errors.Join(err, s.ac.RecordRejection(ctx, err, p.Who, p.Since, "scheduled change: create", p.internal()))
		}
		dice[p.ID] = r.Created
	}
	if err := save(dice); err != nil {
		undo()
		return err
	}
	for _, p := range leave {
		s.recordPermission(p.ID, false)
	}
	for _, p := range enter {
		s.recordPermission(p.ID, true)
	}
	return nil
}
