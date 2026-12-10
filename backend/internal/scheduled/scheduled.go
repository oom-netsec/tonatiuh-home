// Package scheduled keeps the agenda of scheduled changes. The permission, given with the PIN, is held by the executor: here we decide when to ask it
// to run, revalidate what only the core knows and record how it went. What did not run at its time is not run later.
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
	late    = 2 * time.Minute  // later than this after its time, it is no longer run
	jump    = 30 * time.Second // the clock moved differently from real time: it jumped
	maxRuns = 200              // per change
	maxOld  = 100              // inactive ones that are remembered
	turnExp = 100 * time.Second
	keyName = "scheduled_change " // in settings, with its id: no new table, so going back to the previous version needs no data restore
)

// Results of a run.
const (
	InProgress = "in_progress"
	Done       = "done"
	Failed     = "failed"
	UnknownDid = "not_done"
)

// Run is the run of one occasion.
type Run struct {
	N      int         `json:"n"` // in the order it was decided: the clock can go back
	Due    time.Time   `json:"due"`
	When   *time.Time  `json:"when"`
	Result string      `json:"result"`
	Action *string     `json:"action"`
	Reason string      `json:"reason"`
	Texts  texts.Texts `json:"texts,omitempty"`
}

// Cancelled says by whom and when.
type Cancelled struct {
	Who  string    `json:"who"`
	When time.Time `json:"when"`
}

// Scheduled is a change and its history, from the newest run to the oldest.
type Scheduled struct {
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Port     string         `json:"port"`
	Switch   string         `json:"switch,omitempty"` // its key, if it is not the main one
	Value    *string        `json:"value"`
	When     scheduler.When `json:"when"`
	Timezone string         `json:"timezone"`
	Who      string         `json:"who"`
	Account  string         `json:"account"` // its id: a new account with the same name inherits nothing
	Since    string         `json:"since"`
	Created  time.Time      `json:"created"`
	Active   bool           `json:"active"`
	// ToConfirm: it came in through an import with a warning; it does not run nor hold a permission until the owner confirms it with the PIN.
	ToConfirm bool       `json:"toConfirm,omitempty"`
	Warning   *string    `json:"warning,omitempty"`
	Cancelled *Cancelled `json:"cancelled"`
	Seen      time.Time  `json:"view"` // up to which occasion it is already decided
	Runs      []Run      `json:"runs"`
}

// internal: the port as stored in actions and plans («<key> <port>» if it belongs to another switch).
func (p Scheduled) internal() string {
	return reading.InternalPort(cmp.Or(p.Switch, reading.Main), p.Port)
}

// Next occasion; nil if there is none left.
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

// Service keeps the agenda.
type Service struct {
	b        *db.Base
	bit      *auditlog.AuditLog
	ac       *actions.Actions
	timezone *time.Location
	now      func() time.Time
	mono     func() time.Duration // time that really passed, regardless of the clock
	sync     func() bool          // the system clock can be trusted
	log      *slog.Logger

	IsAdmin func(ctx context.Context, account string) (bool, error)
	Notify  func(Scheduled)

	mu            sync.Mutex // one review at a time
	permissionsMu sync.Mutex // a permission just given and not yet saved is not an orphan
	autMu         sync.Mutex
	knows         bool            // the executor has already been asked
	revoked       map[string]bool // the permissions it holds: whether they are no longer valid
	ran           bool            // it has looked at the agenda at least once
	wallSegment   time.Time       // the last time it looked
	past          time.Duration
	rounds        int
	sleep         func(context.Context, time.Duration)
}

// New returns a service.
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
		if err := json.Unmarshal([]byte(t), &p); err != nil || p.ID == "" { // a damaged one is not run, nor does it stop the others
			s.log.Error("unreadable scheduled change", "error", err)
			continue
		}
		l = append(l, p)
	}
	slices.SortFunc(l, func(a, b Scheduled) int { return b.Created.Compare(a.Created) })
	return l, f.Err()
}

// List returns all of them, newest first.
func (s *Service) List(ctx context.Context) ([]Scheduled, error) { return s.read(ctx, s.b.Reads()) }

func notFound() error {
	return fault.NotFound("That scheduled change does not exist").T("error.scheduled_change.not_found")
}

// Una returns one by its id.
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

// change edits one, with its audit entries, if it still exists.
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

// Create adds one: the executor gives the permission with the PIN.
func (s *Service) Create(ctx context.Context, p Scheduled, pin string, confirmed bool) (Scheduled, error) {
	if !p.When.Valid() {
		return p, fault.Invalid("when", "The date or the days are missing").T("error.scheduled_change.when")
	}
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	p.ID, p.Timezone, p.Active, p.Runs = ids.New(), s.timezone.String(), true, []Run{}
	var r orders.Permission
	err := s.ac.Call(ctx, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: orders.Permission{Switch: p.Switch, ID: p.ID, Action: p.Action, Port: p.Port, Value: p.Value, When: p.When, Timezone: p.Timezone, Who: p.Who, Origin: p.Since, Confirmed: confirmed}}, &r)
	if err != nil {
		if errors.Is(err, actions.ErrUnknownKnows) { // if it managed to give it, it must not be left without an owner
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
	if err != nil { // not saved here, nobody would run it: the permission is removed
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

// NoPermission says why the executor would no longer run it; nil if it would, or if it has not been asked yet.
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

// prune removes the oldest inactive ones.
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
	return fault.Conflict("finished", "It already ended or was cancelled").T("error.scheduled_change.finished")
}

// Cancel cancels an active one. The permission is removed first: if the executor does not answer, it is not reported as cancelled.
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
		if !p.Active && !p.ToConfirm { // it ran, or someone cancelled it first
			return nil, finished()
		}
		p.Active, p.ToConfirm, p.Cancelled = false, false, &Cancelled{who, s.now().UTC()}
		a := s.auditEntry(*p, "cancel", true, "scheduled by "+p.Who)
		a.Who, a.Since = who, since
		return []auditlog.AuditEntry{a}, nil
	})
	if err == nil {
		s.recordPermission(id, false)
	}
	return err
}

func notToConfirm() error {
	return fault.Conflict("not_pending_confirmation", "That scheduled change is not waiting for confirmation").T("error.scheduled_change.not_pending_confirmation")
}

// Confirm confirms one that came in through an import with a warning: the executor gives the permission with the PIN and, without
// confirmed, answers its 428 with the warning. It becomes active in the name of whoever confirms it.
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
		if errors.Is(err, actions.ErrUnknownKnows) { // if it managed to give it, it must not be left without an owner
			_ = s.ac.Call(context.WithoutCancel(ctx), "DELETE", "/permissions/"+id, nil, nil)
		}
		return p, errors.Join(err, s.ac.RecordRejection(ctx, err, who, since, "scheduled change: confirm", p.internal()))
	}
	p, err = s.change(context.WithoutCancel(ctx), id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		if !p.ToConfirm { // someone cancelled it meanwhile
			return nil, notToConfirm()
		}
		p.Active, p.ToConfirm, p.Warning, p.Seen = true, false, nil, r.Created
		p.Who, p.Account, p.Since = who, account, since
		return []auditlog.AuditEntry{s.auditEntry(*p, "confirm", true, "came in through an import")}, nil
	})
	if err != nil { // not saved as active, nobody would run it: the permission is removed
		return p, errors.Join(err, s.ac.Call(context.WithoutCancel(ctx), "DELETE", "/permissions/"+id, nil, nil))
	}
	s.recordPermission(id, true)
	return p, nil
}

// ── the agenda ───────────────────────────────────────────────────────────────

type reason struct {
	t string
	x texts.Text
}

func off() reason {
	return reason{"Tonatiuh was not running at that time", texts.T("scheduled_change.skipped.off")}
}

func noPermission() reason {
	return reason{"The executor no longer holds the permission", texts.T("scheduled_change.skipped.permission")}
}

func changePin() reason {
	return reason{"The PIN changed: cancel it and schedule it again", texts.T("scheduled_change.skipped.pin_change")}
}

func busy() reason {
	return reason{"Another action was running", texts.T("scheduled_change.skipped.busy")}
}

func clock() reason {
	return reason{"The server clock jumped or could not be trusted", texts.T("scheduled_change.skipped.clock")}
}

// Review checks what is due. It is called every few seconds. With the clock not synchronized it decides nothing: once it can be trusted, what passed meanwhile is not run.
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
	before, byClock := s.wallSegment, hop || first && s.ran // it was already running and the clock stopped being trustworthy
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

// match removes from the executor the permissions nobody here uses any more.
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
		if !slices.ContainsFunc(l, func(p Scheduled) bool { return p.ID == x.ID && p.Active && fromSame(p, x) }) { // the executor runs what its permission says
			_ = s.ac.Call(ctx, "DELETE", "/permissions/"+x.ID, nil, nil)
			continue
		}
		there[x.ID] = x.Revoked
	}
	s.autMu.Lock()
	before, knew := s.revoked, s.knows
	s.revoked, s.knows = there, true
	s.autMu.Unlock()
	for _, p := range l { // the screen learns it has to be authorized again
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
	z := s.timezone // its own, the one of its permission: if the configured one changes, it does not move
	if l, err := time.LoadLocation(p.Timezone); err == nil && p.Timezone != "" {
		z = l
	}
	for range 1000 { // a weekly one from years ago finishes on the next round
		t, there := p.When.Next(since, z)
		if !there || t.After(s.now()) {
			break
		}
		since = t
		switch {
		case slices.ContainsFunc(p.Runs, func(c Run) bool { return c.Due.Equal(t) && c.Result != UnknownDid }): // the clock went back: that one already ran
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

// revert moves the agenda back when the clock, which had jumped ahead, is corrected: it returns to the last occasion really decided, and what was
// given up as lost on days that have not come yet stops counting.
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
		if len(p.Runs) == n { // it only went back a little
			return nil, nil
		}
		m := clock()
		p.record(Run{Due: now.UTC().Truncate(time.Second), Result: UnknownDid, Reason: m.t, Texts: texts.Texts{"reason": m.x}})
		p.Seen = now // what lies in between goes in that row
		return []auditlog.AuditEntry{s.auditEntry(*p, "not done", false, m.t)}, nil
	})
}

// record adds a run, newest first.
func (p *Scheduled) record(c Run) {
	c.N = 1
	if len(p.Runs) > 0 {
		c.N = p.Runs[0].N + 1
	}
	p.Runs = slices.Insert(p.Runs, 0, c)
}

// lose gives up occasions nobody ran: they are not repeated, and it is said.
func (s *Service) lose(ctx context.Context, id string, l []time.Time, m reason) error {
	if len(l) == 0 {
		return nil
	}
	p, err := s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) {
		for _, t := range l[max(0, len(l)-10):] { // a month without power does not fill the history
			p.record(Run{Due: t, Result: UnknownDid, Reason: m.t, Texts: texts.Texts{"reason": m.x}})
		}
		s.advance(p, l[len(l)-1])
		a := s.auditEntry(*p, "not done", false, m.t)
		if len(l) > 1 {
			a.Detail += " (" + l[0].In(s.timezone).Format("2006-01-02 15:04") + " to " + l[len(l)-1].In(s.timezone).Format("2006-01-02 15:04") + ")"
		}
		return []auditlog.AuditEntry{a}, nil
	})
	if err == nil && !p.Active {
		_ = s.ac.Call(ctx, "DELETE", "/permissions/"+id, nil, nil)
	}
	return err
}

// advance: that occasion is already decided.
func (s *Service) advance(p *Scheduled, t time.Time) {
	p.Seen = t
	if p.When.Type == "once" {
		p.Active = false
	}
}

func (s *Service) run(ctx context.Context, id string, t time.Time) error {
	for n := time.Duration(0); n < turnExp; n += time.Second { // two at the same time go one after the other
		if c := s.ac.Current(); c == nil || c.Scheduled == "" {
			break
		}
		s.sleep(ctx, time.Second)
	}
	action, now := ids.New(), s.now().UTC()
	p, err := s.change(ctx, id, func(p *Scheduled) ([]auditlog.AuditEntry, error) { // before requesting it: if the core dies, the occasion is already spent
		if !p.Active { // it was cancelled while waiting for its turn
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
			return []auditlog.AuditEntry{s.auditEntry(*p, "not done", false, m.t)}, nil
		})
		return err
	}
	noBase := reason{"Not needed or not possible: Internal error", texts.T("scheduled_change.skipped.state", "reason", texts.T("error.request.internal"))} // a database error blames nobody
	si, err := s.IsAdmin(ctx, p.Account)
	if err != nil {
		return errors.Join(err, no(noBase, UnknownDid))
	}
	if !si {
		return no(reason{"Whoever scheduled it can no longer change anything", texts.T("scheduled_change.skipped.user")}, UnknownDid)
	}
	plan, err := s.ac.PlanOf(ctx, p.internal())
	if err != nil {
		return errors.Join(err, no(noBase, UnknownDid))
	}
	if plan != nil && plan.Open() {
		return errors.Join(err, no(reason{p.Port + " has an open plan", texts.T("scheduled_change.skipped.plan", "port", p.Port)}, UnknownDid))
	}
	if s.ac.CurrentPlan() != nil {
		return no(busy(), UnknownDid)
	}
	e, err := s.ac.RunScheduled(ctx, action, id, p.Action, p.internal(), t, p.Who, p.Since)
	if err == nil || e.Phase != "" { // it runs, or is being asked: Closed reports it
		return nil
	}
	m, result := why(err, p.Port)
	return no(m, result)
}

// why the executor did not accept it.
func why(err error, port string) (reason, string) {
	f := fault.From(err)
	if f == nil || f.Text == nil {
		return reason{"Not needed or not possible: Internal error", texts.T("scheduled_change.skipped.state", "reason", texts.T("error.request.internal"))}, UnknownDid
	}
	switch {
	case f.HTTP == 403:
		return reason{port + " is protected now", texts.T("scheduled_change.skipped.protected", "port", port)}, UnknownDid
	case f.Code == "busy":
		return busy(), UnknownDid
	case f.Code == "clock":
		return clock(), UnknownDid
	case f.Code == "spent", f.HTTP == 404:
		return noPermission(), UnknownDid
	case f.Text.Key == "error.executor.no_pin":
		return reason{"The executor has no PIN configured any more", texts.T("scheduled_change.skipped.pin")}, UnknownDid
	case f.Code == "change":
		return reason{f.Message, *f.Text}, UnknownDid
	case f.HTTP == 502:
		return reason{"The switch did not answer: it is not retried", texts.T("scheduled_change.failed.no_answer")}, Failed
	}
	p := f.Public()
	return reason{"Not needed or not possible: " + p.Message, texts.T("scheduled_change.skipped.state", "reason", *p.Text)}, UnknownDid
}

// Closed is called when an action closes: if it belonged to a scheduled change, how it went is recorded.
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
			c.Result, c.Reason, c.Texts = Done, "Done", texts.Texts{"reason": texts.T("scheduled_change.done")}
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
		s.log.Error("scheduled change: recording how it went", "id", e.Scheduled, "error", err)
	}
}

// Recover runs after a restart: for the ones left in progress, either their action carries on or it is unknown and said so. Call before Actions.Recover.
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
					case errE != nil: // it was never requested
						m := off()
						x.Result, x.Action, x.Reason, x.Texts = UnknownDid, nil, m.t, texts.Texts{"reason": m.x}
						return []auditlog.AuditEntry{s.auditEntry(*p, "not done", false, m.t)}, nil
					case e.Phase == orders.Done:
						x.Result, x.Reason, x.Texts = Done, "Done", texts.Texts{"reason": texts.T("scheduled_change.done")}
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

// ReadIn returns all of them, in the caller's transaction.
func (s *Service) ReadIn(ctx context.Context, c db.Querier) ([]Scheduled, error) {
	return s.read(ctx, c)
}

// SetIn saves one in the caller's transaction, without an audit entry: the importer records it.
func (s *Service) SetIn(ctx context.Context, tx db.Querier, p Scheduled) error {
	return s.set(ctx, tx, p)
}

// fromSame: the permission is for what the scheduled change says. One for something else with the same id (a half-done import) is removed.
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

// Import: the ones leaving lose their permission and the ones entering get one with the PIN (the dry run was already seen: they go confirmed);
// then save, with the time the executor gave each one. If something fails, permissions go back as they were, as well as possible. Meanwhile nobody matches.
func (s *Service) Import(ctx context.Context, enter, leave []Scheduled, pin string, save func(dice map[string]time.Time) error) error {
	s.permissionsMu.Lock()
	defer s.permissionsMu.Unlock()
	var removed []Scheduled
	dice := map[string]time.Time{}
	undo := func() {
		c := context.WithoutCancel(ctx)
		for id := range dice {
			if err := s.ac.Call(c, "DELETE", "/permissions/"+id, nil, nil); err != nil { // match removes it later: it is not what the database says
				s.log.Error("import: a new permission was not removed", "scheduledChange", id, "error", err)
			}
		}
		for _, p := range removed {
			var r orders.Permission
			if err := s.ac.Call(c, "POST", "/permissions", orders.NewPermission{PIN: pin, Permission: permission(p)}, &r); err != nil {
				s.log.Error("import: a permission was not restored", "scheduledChange", p.ID, "error", err)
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
			if errors.Is(err, actions.ErrUnknownKnows) { // if it managed to give it, it must not be left without an owner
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
