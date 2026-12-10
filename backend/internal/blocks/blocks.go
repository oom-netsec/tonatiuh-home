// Package bloqueos es el lado del núcleo de bloquear en el Wi-Fi: pide el cambio al ejecutor, lo sigue, deja rastro y avisa. Quien decide y escribe es el ejecutor.
package blocks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	keyName   = "block " // en ajustes, con su id: sin tabla nueva
	maximum   = 200      // los que se recuerdan
	probe     = 500 * time.Millisecond
	notKnows  = 50 * time.Second        // cuánto se espera antes de creer que el ejecutor no lo recibió
	patience  = 1500 * time.Millisecond // lo que espera quien mira
	readLimit = 45 * time.Second
	current   = 2 * time.Minute // lo que vale lo sabido si ahora tarda
)

// SoloAdmin separa, en el detalle de un asiento, lo que dijo el controlador (con sus direcciones).
const AdminOnly = auditlog.AdminOnly

// Cambio con lo que solo sabe el núcleo.
type Change struct {
	orders.WifiChange
	Name   *string `json:"name"`
	Reason string  `json:"reason"`
	Who    string  `json:"who"`
	Since  string  `json:"since"`
}

// Servicio de bloqueos.
type Service struct {
	ctx context.Context
	b   *db.Base
	bit *auditlog.AuditLog
	ac  *actions.Actions
	now func() time.Time
	log *slog.Logger

	Notify   func(Change) // cada cambio de paso
	List     func()       // cambió la lista leída del controlador
	Timeline func()       // hay algo nuevo en la línea de tiempo

	live        sync.WaitGroup
	mu          sync.Mutex
	runs        map[string]Change
	list        *string // la última leída, para saber si cambió
	knows       *orders.Wifi
	known       time.Time
	bad         error
	asks        chan struct{} // se cierra al contestar; nulo: nadie pregunta
	sin         bool          // a alguien se le contestó sin esperar
	fingerprint bool          // la última vez la huella no era
	waitTime    time.Duration
}

// Nuevo servicio.
func New(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, ac *actions.Actions, now func() time.Time, log *slog.Logger) *Service {
	return &Service{ctx: ctx, b: b, bit: bit, ac: ac, now: now, log: log, Notify: func(Change) {}, List: func() {}, Timeline: func() {}, runs: map[string]Change{}, waitTime: notKnows}
}

// Esperar a los que siguen un cambio.
func (s *Service) Wait() { s.live.Wait() }

// Ver lo que dice el ejecutor. Sin leer, no le pregunta nada al controlador.
func (s *Service) View(ctx context.Context, read bool) (w orders.Wifi, err error) {
	rpath := "/wifi"
	if !read {
		rpath += "/set"
	}
	if err := s.ac.Ask(ctx, rpath, &w); err != nil || !read {
		return w, err
	}
	s.watch(ctx, w)
	return w, nil
}

// Reciente es lo último que se supo. Pregunta aparte y espera poco: ninguna lectura se queda esperando a un aparato. Lo que llegue después, con el evento.
func (s *Service) Recent(ctx context.Context) (orders.Wifi, error) {
	s.mu.Lock()
	if s.asks == nil {
		ready := make(chan struct{})
		s.asks = ready
		s.live.Go(func() {
			c, end := context.WithTimeout(s.ctx, readLimit)
			defer end()
			_, err := s.View(c, true)
			s.mu.Lock()
			s.bad, s.asks = err, nil
			sin := s.sin
			s.sin = false
			s.mu.Unlock()
			close(ready)
			if sin && err == nil {
				s.List()
			}
		})
	}
	ready := s.asks
	s.mu.Unlock()
	t := time.NewTimer(patience)
	defer t.Stop()
	late := false
	select {
	case <-ready:
	case <-ctx.Done():
		return orders.Wifi{}, ctx.Err()
	case <-t.C:
		late = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sin = s.sin || late && s.asks != nil
	if s.knows != nil && (!late && s.bad == nil || late && s.now().Sub(s.known) < current) {
		return *s.knows, nil
	}
	if f := fault.From(s.bad); f != nil && f.HTTP == 503 {
		return orders.Wifi{}, f
	}
	if late && s.bad == nil {
		return orders.Wifi{}, fault.NotAvailable("no_data", "Aún no hay lectura del Wi-Fi").T("error.no_data.wifi")
	}
	return orders.Wifi{}, fault.NotAvailable("executor", "El ejecutor no contesta").T("error.executor.not_answering")
}

// mirar si la lista o la huella cambiaron.
func (s *Service) watch(ctx context.Context, w orders.Wifi) {
	var now *string
	if w.Excluded != nil {
		l := slices.Clone(*w.Excluded)
		slices.SortFunc(l, func(a, b orders.Excluded) int { return cmp.Compare(a.MAC, b.MAC) })
		j, _ := json.Marshal(l)
		t := string(j)
		now = &t
	}
	s.mu.Lock()
	s.knows, s.known = &w, s.now()
	other := s.list != nil && now != nil && *s.list != *now
	if now != nil {
		s.list = now
	}
	bad := w.State == orders.FingerprintWifi
	newOne := bad && !s.fingerprint
	if bad || w.State == orders.ReadyWifi {
		s.fingerprint = bad
	}
	s.mu.Unlock()
	if other {
		s.List()
	}
	if newOne {
		if err := s.bit.Append(context.WithoutCancel(ctx), auditlog.AuditEntry{Who: "system", What: "wifi: controller fingerprint", Detail: "La huella SSH del controlador no es la guardada: no se le manda nada"}); err != nil {
			s.log.Error("huella del controlador sin anotar", "error", err)
		}
	}
}

// Cambiar pide uno. Regresa en cuanto el ejecutor lo acepta.
func (s *Service) Change(ctx context.Context, o orders.Block, name *string, reason, who string) (Change, error) {
	o.ID = ids.New()
	c := Change{WifiChange: orders.WifiChange{ID: o.ID, Action: o.Action, MAC: o.MAC, Phase: orders.InProgress, Start: s.now().UTC()}, Name: name, Reason: reason, Who: who, Since: o.Origin}
	// se anota antes de pedirlo: si el núcleo muere a la mitad, se sabe que existió
	if err := s.b.Tx(ctx, func(tx db.Querier) error {
		if err := s.set(ctx, tx, c); err != nil {
			return err
		}
		return s.prune(ctx, tx)
	}); err != nil {
		return c, err
	}
	x := orders.WifiChange{}
	err := s.ac.Call(ctx, "POST", "/wifi", o, &x)
	ctx = context.WithoutCancel(ctx)
	if errors.Is(err, actions.ErrUnknownKnows) { // pudo aceptarlo: se pregunta
		s.follow(c)
		return c, fault.NotAvailable("executor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.executor.unknown").Con(map[string]any{"change": c.ID})
	}
	if err != nil {
		return c, errors.Join(err, s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+c.ID)
			return err
		}))
	}
	c.WifiChange = x
	if err := s.bit.Append(ctx, s.auditEntry(c, true, "accepted")); err != nil {
		s.log.Error("bloqueo aceptado sin anotar", "id", c.ID, "error", err)
	}
	s.passes(c)
	s.follow(c)
	return c, nil
}

func (s *Service) auditEntry(c Change, ok bool, detail string) auditlog.AuditEntry {
	if c.Name != nil {
		detail += " · " + *c.Name
	}
	if c.Reason != "" {
		detail += " · motivo: " + c.Reason
	}
	return auditlog.AuditEntry{Who: c.Who, Since: c.Since, What: "wifi: " + c.Action, Object: auditlog.Text(c.MAC), OK: ok, Detail: detail}
}

func (s *Service) set(ctx context.Context, tx db.Querier, c Change) error {
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName+c.ID, string(j))
	return err
}

// podar los más viejos: el id lleva la hora.
func (s *Service) prune(ctx context.Context, tx db.Querier) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE substr(key, 1, ?) = ? AND key NOT IN (SELECT key FROM settings WHERE substr(key, 1, ?) = ? ORDER BY key DESC LIMIT ?)", len(keyName), keyName, len(keyName), keyName, maximum)
	return err
}

// Todos los que se recuerdan, del más nuevo.
func (s *Service) All(ctx context.Context) ([]Change, error) {
	f, err := s.b.Reads().QueryContext(ctx, "SELECT value FROM settings WHERE substr(key, 1, ?) = ? ORDER BY key DESC", len(keyName), keyName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := []Change{}
	for f.Next() {
		var t string
		var c Change
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(t), &c); err != nil || c.ID == "" { // uno dañado no detiene a los demás
			s.log.Error("bloqueo que no se entiende", "error", err)
			continue
		}
		l = append(l, c)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range l {
		if c, there := s.runs[l[i].ID]; there { // el paso en que va solo está en memoria
			l[i] = c
		}
	}
	return l, f.Err()
}

// Uno por su id.
func (s *Service) One(ctx context.Context, id string) (Change, error) {
	l, err := s.All(ctx)
	for _, c := range l {
		if c.ID == id {
			return c, err
		}
	}
	return Change{}, errors.Join(err, fault.NotFound("Ese cambio no existe").T("error.block.not_found"))
}

// pasa: anota en qué va y avisa si es nuevo.
func (s *Service) passes(c Change) {
	c.Raw = ""
	s.mu.Lock()
	before, there := s.runs[c.ID]
	s.runs[c.ID] = c
	s.mu.Unlock()
	if !there || before.Step != c.Step {
		s.Notify(c)
	}
}

func (s *Service) follow(c Change) {
	s.live.Go(func() {
		ctx, start := s.ctx, time.Now()
		for {
			waitTime := probe
			if time.Since(start) > 3*time.Minute {
				waitTime = 10 * time.Second // el ejecutor puede tardar en volver
			}
			select {
			case <-ctx.Done():
				return // al arrancar de nuevo, Recuperar pregunta cómo terminó
			case <-time.After(waitTime):
			}
			x := orders.WifiChange{}
			if err := s.ac.Ask(ctx, "/wifi/changes/"+c.ID, &x); err != nil {
				f := fault.From(err)
				if f == nil || f.HTTP != 404 || time.Since(start) < s.waitTime {
					continue
				}
				t := s.now().UTC() // el ejecutor anota antes de hacer nada: si no lo conoce, no se hizo, o perdió su diario
				x = c.WifiChange
				x.Phase, x.Step, x.Remained, x.Session, x.End, x.Detail = orders.Review, "", orders.StayedUnknownKnows, "not_applicable", &t, "Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista"
				x.Texts = texts.Texts{"detail": texts.T("block.detail.unknown")}
			}
			c.WifiChange = x
			if x.Phase == orders.InProgress {
				s.passes(c)
				continue
			}
			if err := s.closeFn(context.WithoutCancel(ctx), c); err != nil {
				s.log.Error("cerrar bloqueo", "id", c.ID, "error", err)
				continue
			}
			return
		}
	})
}

func (s *Service) closeFn(ctx context.Context, c Change) error {
	raw := c.Raw
	c.Raw = ""
	a := s.auditEntry(c, c.Phase == orders.Done, c.Detail)
	if raw != "" && raw != c.Detail { // lo que dijo el aparato va al final: quien no administra no lo ve
		a.Detail += AdminOnly + raw
	}
	a.After = auditlog.Text(c.Remained)
	if err := s.b.Tx(ctx, func(tx db.Querier) error {
		if err := s.set(ctx, tx, c); err != nil {
			return err
		}
		return s.bit.Record(ctx, tx, a)
	}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.runs, c.ID)
	s.mu.Unlock()
	s.Notify(c)
	if _, err := s.View(ctx, true); err != nil { // lo que el ejecutor acaba de leer
		s.log.Warn("lista del controlador Wi-Fi", "error", err)
	}
	s.Timeline()
	return nil
}

// Recuperar sigue los que quedaron en curso cuando el núcleo se apagó.
func (s *Service) Recover(ctx context.Context) error {
	l, err := s.All(ctx)
	for _, c := range l {
		if c.Phase == orders.InProgress {
			s.follow(c)
		}
	}
	return err
}

// Entre dos momentos, para la línea de tiempo: lo que cambió, o no se sabe si cambió.
func (s *Service) Between(ctx context.Context, since, until time.Time) ([]timeline.Change, error) {
	l, err := s.All(ctx)
	var r []timeline.Change
	for _, c := range l {
		if c.End == nil || c.End.Before(since) || c.End.After(until) || c.Phase != orders.Done && c.Phase != orders.Review {
			continue
		}
		name := c.MAC
		if c.Name != nil {
			name = *c.Name
		}
		who, since := c.Who, c.Since
		x := timeline.Change{ID: "b-" + c.ID, Device: "ewc", Lane: "configuration", Type: "action", When: *c.End, Who: &who, Since: &since, Origins: []timeline.Origin{{Type: "action", Ref: c.ID, When: *c.End}}}
		switch {
		case c.Phase == orders.Review:
			x.What, x.T = "Quiso cambiar un bloqueo del Wi-Fi y no se sabe cómo quedó: "+name, texts.T("timeline.block.review", "name", name)
		case c.Action == orders.BlockClient:
			x.What, x.T = "Bloqueó en el Wi-Fi: "+name, texts.T("timeline.block.block", "name", name)
		default:
			x.What, x.T = "Desbloqueó en el Wi-Fi: "+name, texts.T("timeline.block.unblock", "name", name)
		}
		r = append(r, x)
	}
	return r, err
}
