// Package blocks is the core's side of blocking on the Wi-Fi: it asks the executor for the change, follows it, leaves a trace and notifies. The executor decides and writes.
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
	keyName   = "block " // in settings, with its id: no new table
	maximum   = 200      // how many are remembered
	probe     = 500 * time.Millisecond
	notKnows  = 50 * time.Second        // how long to wait before believing the executor did not receive it
	patience  = 1500 * time.Millisecond // how long a viewer waits
	readLimit = 45 * time.Second
	current   = 2 * time.Minute // how long what is known stays valid if a read is slow now
)

// AdminOnly separates, in the detail of an audit entry, what the controller said (with its addresses).
const AdminOnly = auditlog.AdminOnly

// Change with what only the core knows.
type Change struct {
	orders.WifiChange
	Name   *string `json:"name"`
	Reason string  `json:"reason"`
	Who    string  `json:"who"`
	Since  string  `json:"since"`
}

// Service of blocks.
type Service struct {
	ctx context.Context
	b   *db.Base
	bit *auditlog.AuditLog
	ac  *actions.Actions
	now func() time.Time
	log *slog.Logger

	Notify   func(Change) // every step change
	List     func()       // the list read from the controller changed
	Timeline func()       // there is something new on the timeline

	live        sync.WaitGroup
	mu          sync.Mutex
	runs        map[string]Change
	list        *string // the last one read, to know whether it changed
	knows       *orders.Wifi
	known       time.Time
	bad         error
	asks        chan struct{} // closed on answering; nil: nobody is asking
	sin         bool          // someone got an answer without waiting
	fingerprint bool          // last time the fingerprint did not match
	waitTime    time.Duration
}

// New service.
func New(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, ac *actions.Actions, now func() time.Time, log *slog.Logger) *Service {
	return &Service{ctx: ctx, b: b, bit: bit, ac: ac, now: now, log: log, Notify: func(Change) {}, List: func() {}, Timeline: func() {}, runs: map[string]Change{}, waitTime: notKnows}
}

// Wait for those following a change.
func (s *Service) Wait() { s.live.Wait() }

// View what the executor says. Without read, it asks the controller nothing.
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

// Recent is the latest that was known. It asks separately and waits briefly: no read is left waiting on a device. What arrives later comes with the event.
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
		return orders.Wifi{}, fault.NotAvailable("no_data", "There's no Wi-Fi reading yet").T("error.no_data.wifi")
	}
	return orders.Wifi{}, fault.NotAvailable("executor", "The executor isn't responding").T("error.executor.not_answering")
}

// watch whether the list or the fingerprint changed.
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
		if err := s.bit.Append(context.WithoutCancel(ctx), auditlog.AuditEntry{Who: "system", What: "wifi: controller fingerprint", Detail: "The controller's SSH fingerprint is not the saved one: nothing is sent to it"}); err != nil {
			s.log.Error("controller fingerprint not recorded", "error", err)
		}
	}
}

// Change asks for one. It returns as soon as the executor accepts it.
func (s *Service) Change(ctx context.Context, o orders.Block, name *string, reason, who string) (Change, error) {
	o.ID = ids.New()
	c := Change{WifiChange: orders.WifiChange{ID: o.ID, Action: o.Action, MAC: o.MAC, Phase: orders.InProgress, Start: s.now().UTC()}, Name: name, Reason: reason, Who: who, Since: o.Origin}
	// recorded before asking: if the core dies halfway, it is known to have existed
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
	if errors.Is(err, actions.ErrUnknownKnows) { // it may have accepted it: ask
		s.follow(c)
		return c, fault.NotAvailable("executor", "There's no telling whether the executor received it: check its progress before retrying").T("error.executor.unknown").Con(map[string]any{"change": c.ID})
	}
	if err != nil {
		return c, errors.Join(err, s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+c.ID)
			return err
		}))
	}
	c.WifiChange = x
	if err := s.bit.Append(ctx, s.auditEntry(c, true, "accepted")); err != nil {
		s.log.Error("accepted block not recorded", "id", c.ID, "error", err)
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
		detail += " · reason: " + c.Reason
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

// prune the oldest: the id carries the time.
func (s *Service) prune(ctx context.Context, tx db.Querier) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE substr(key, 1, ?) = ? AND key NOT IN (SELECT key FROM settings WHERE substr(key, 1, ?) = ? ORDER BY key DESC LIMIT ?)", len(keyName), keyName, len(keyName), keyName, maximum)
	return err
}

// All that are remembered, newest first.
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
		if err := json.Unmarshal([]byte(t), &c); err != nil || c.ID == "" { // a damaged one does not stop the rest
			s.log.Error("unreadable block", "error", err)
			continue
		}
		l = append(l, c)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range l {
		if c, there := s.runs[l[i].ID]; there { // the current step is only in memory
			l[i] = c
		}
	}
	return l, f.Err()
}

// One by its id.
func (s *Service) One(ctx context.Context, id string) (Change, error) {
	l, err := s.All(ctx)
	for _, c := range l {
		if c.ID == id {
			return c, err
		}
	}
	return Change{}, errors.Join(err, fault.NotFound("That change does not exist").T("error.block.not_found"))
}

// passes records where it is and notifies if that is new.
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
				waitTime = 10 * time.Second // the executor may take a while to come back
			}
			select {
			case <-ctx.Done():
				return // on the next start, Recover asks how it ended
			case <-time.After(waitTime):
			}
			x := orders.WifiChange{}
			if err := s.ac.Ask(ctx, "/wifi/changes/"+c.ID, &x); err != nil {
				f := fault.From(err)
				if f == nil || f.HTTP != 404 || time.Since(start) < s.waitTime {
					continue
				}
				t := s.now().UTC() // the executor records before doing anything: if it does not know it, it was not done, or it lost its journal
				x = c.WifiChange
				x.Phase, x.Step, x.Remained, x.Session, x.End, x.Detail = orders.Review, "", orders.StayedUnknownKnows, "not_applicable", &t, "It was cut halfway: the result is unknown. Read the list again"
				x.Texts = texts.Texts{"detail": texts.T("block.detail.unknown")}
			}
			c.WifiChange = x
			if x.Phase == orders.InProgress {
				s.passes(c)
				continue
			}
			if err := s.closeFn(context.WithoutCancel(ctx), c); err != nil {
				s.log.Error("closing block", "id", c.ID, "error", err)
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
	if raw != "" && raw != c.Detail { // what the device said goes at the end: non-admins do not see it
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
	if _, err := s.View(ctx, true); err != nil { // what the executor just read
		s.log.Warn("Wi-Fi controller list", "error", err)
	}
	s.Timeline()
	return nil
}

// Recover follows those left in progress when the core shut down.
func (s *Service) Recover(ctx context.Context) error {
	l, err := s.All(ctx)
	for _, c := range l {
		if c.Phase == orders.InProgress {
			s.follow(c)
		}
	}
	return err
}

// Between two moments, for the timeline: what changed, or might have changed.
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
			x.What, x.T = "Tried to change a Wi-Fi block and the result is unknown: "+name, texts.T("timeline.block.review", "name", name)
		case c.Action == orders.BlockClient:
			x.What, x.T = "Blocked on Wi-Fi: "+name, texts.T("timeline.block.block", "name", name)
		default:
			x.What, x.T = "Unblocked on Wi-Fi: "+name, texts.T("timeline.block.unblock", "name", name)
		}
		r = append(r, x)
	}
	return r, err
}
