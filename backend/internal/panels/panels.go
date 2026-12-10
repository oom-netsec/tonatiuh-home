// Package panels stores each account's panels and scenes, and which one each wall shows. They live in settings: with no new table, going back
// to the previous version needs no data restore. The shape is validated, not that what they name exists.
package panels

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

// Limits per account.
const (
	MaxPanels = 12
	MaxPieces = 24
	MaxBytes  = 64 << 10
)

// Piece is a piece of a panel. The contract sets the limits on text and lists.
type Piece struct {
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
	Title   *string  `json:"title"`
	Cameras []string `json:"cameras,omitempty"`
	Devices []string `json:"devices,omitempty"`
	Metric  *string  `json:"metric,omitempty"`
	Hours   *int     `json:"hours,omitempty"`
	Port    *string  `json:"port,omitempty"`
	Floor   *string  `json:"floor,omitempty"`
	People  []string `json:"people,omitempty"`
}

// Scene is what a panel changes on its screen while it is open.
type Scene struct {
	Theme   *string  `json:"theme"`
	Cameras []string `json:"cameras"`
	Icon    string   `json:"icon"`
}

// Panel is an account's panel.
type Panel struct {
	ID       string  `json:"id"`
	Revision int     `json:"revision"`
	Name     string  `json:"name"`
	Pieces   []Piece `json:"pieces"`
	Scene    *Scene  `json:"scene"`
}

// Set is an account's set, in its order.
type Set struct {
	Panels []Panel `json:"panels"`
	Opens  *string `json:"opens"`
}

// Panels are the stored panels.
type Panels struct {
	b   *db.Base
	bit *auditlog.AuditLog
	// Notify tells an account's sessions and the walls that show something of it.
	Notify func(user string, walls []string, panel string, revision int)
}

// New returns the panels in the operations database.
func New(b *db.Base, bit *auditlog.AuditLog) *Panels {
	return &Panels{b: b, bit: bit, Notify: func(string, []string, string, int) {}}
}

func notFound() error { return fault.NotFound("That panel does not exist").T("error.panel.not_found") }

func read(ctx context.Context, c db.Querier, user string) (j Set, err error) {
	j.Panels = []Panel{}
	var t string
	err = c.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", "panels "+user).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(t), &j)
	}
	return j, err
}

// From returns an account's set.
func (p *Panels) From(ctx context.Context, user string) (Set, error) {
	return read(ctx, p.b.Reads(), user)
}

// change changes an account's set in a transaction.
func (p *Panels) change(ctx context.Context, user string, f func(*Set) error) (j Set, err error) {
	err = p.b.Tx(ctx, func(tx db.Querier) error {
		if j, err = read(ctx, tx, user); err != nil {
			return err
		}
		if err := f(&j); err != nil {
			return err
		}
		d, err := json.Marshal(j)
		if err != nil {
			return err
		}
		if len(d) > MaxBytes {
			return fault.Invalid("large", "Your panels are over %d KB", MaxBytes>>10).T("error.panel.large", "n", MaxBytes>>10)
		}
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", "panels "+user, string(d))
		return err
	})
	return j, err
}

func (p *Panels) notify(ctx context.Context, user, panel string, revision int) {
	l, _ := p.walls(ctx, user, panel)
	p.Notify(user, l, panel, revision)
}

// fields each piece type requires (true) or allows (false).
var fields = map[string]map[string]bool{"cameras": {"cameras": true}, "floorPlan": {"floor": false}, "presence": {"people": false}, "internet": {}, "states": {"devices": false}, "number": {"metric": true},
	"chart": {"metric": true, "hours": true}, "port": {"port": true}, "print": {}, "serve": {}}

func validate(x Panel) error {
	views := map[string]bool{}
	for _, y := range x.Pieces {
		if views[y.ID] {
			return fault.Invalid("piece", "There are two pieces %s", y.ID).T("error.panel.repeated", "piece", y.ID)
		}
		views[y.ID] = true
		c, known := fields[y.Type]
		fetches := map[string]bool{"cameras": y.Cameras != nil, "devices": y.Devices != nil, "metric": y.Metric != nil, "hours": y.Hours != nil, "port": y.Port != nil, "floor": y.Floor != nil, "people": y.People != nil}
		bad := !known
		for k, there := range fetches {
			asks, admits := c[k]
			bad = bad || there && !admits || asks && !there
		}
		if bad {
			return fault.Invalid("piece", "Piece %s is missing something or has something extra", y.ID).T("error.panel.piece", "piece", y.ID)
		}
	}
	return nil
}

// Create creates one, at the end.
func (p *Panels) Create(ctx context.Context, user string, x Panel) (Panel, error) {
	if err := validate(x); err != nil {
		return x, err
	}
	x.ID, x.Revision = ids.New(), 1
	_, err := p.change(ctx, user, func(j *Set) error {
		if len(j.Panels) >= MaxPanels {
			return fault.Conflict("limit", "At most %d panels", MaxPanels).T("error.panel.limit", "n", MaxPanels)
		}
		j.Panels = append(j.Panels, x)
		return nil
	})
	if err == nil {
		p.notify(ctx, user, x.ID, x.Revision)
	}
	return x, err
}

// ErrRevision carries what there is now.
type ErrRevision struct{ Current Panel }

func (ErrRevision) Error() string { return "revision" }

// Save saves one of the user's, unless someone saved it first.
func (p *Panels) Save(ctx context.Context, user string, x Panel) (Panel, error) {
	if err := validate(x); err != nil {
		return x, err
	}
	_, err := p.change(ctx, user, func(j *Set) error {
		i := slices.IndexFunc(j.Panels, func(y Panel) bool { return y.ID == x.ID })
		if i < 0 {
			return notFound()
		}
		if j.Panels[i].Revision != x.Revision {
			return ErrRevision{j.Panels[i]}
		}
		x.Revision++
		j.Panels[i] = x
		return nil
	})
	if err == nil {
		p.notify(ctx, user, x.ID, x.Revision)
	}
	return x, err
}

// Delete deletes one of the user's. A wall that showed it goes back to its screen.
func (p *Panels) Delete(ctx context.Context, user, id string) error {
	_, err := p.change(ctx, user, func(j *Set) error {
		n := len(j.Panels)
		if j.Panels = slices.DeleteFunc(j.Panels, func(y Panel) bool { return y.ID == id }); len(j.Panels) == n {
			return notFound()
		}
		if j.Opens != nil && *j.Opens == id {
			j.Opens = nil
		}
		return nil
	})
	if err == nil {
		p.notify(ctx, user, id, 0)
	}
	return err
}

// Sort orders the user's panels and sets which one opens on login.
func (p *Panels) Sort(ctx context.Context, user string, order []string, opens *string) (Set, error) {
	j, err := p.change(ctx, user, func(j *Set) error {
		bad := func() error {
			return fault.Invalid("order", "The order must list all your panels, each once").T("error.panel.order")
		}
		var l []Panel
		for _, id := range order {
			i := slices.IndexFunc(j.Panels, func(y Panel) bool { return y.ID == id })
			if i < 0 || slices.ContainsFunc(l, func(y Panel) bool { return y.ID == id }) {
				return bad()
			}
			l = append(l, j.Panels[i])
		}
		if len(l) != len(j.Panels) || opens != nil && !slices.Contains(order, *opens) {
			return bad()
		}
		if l == nil {
			l = []Panel{}
		}
		j.Panels, j.Opens = l, opens
		return nil
	})
	if err == nil {
		p.notify(ctx, user, "", 0)
	}
	return j, err
}

// ── wall ────────────────────────────────────────────────────────────────────

type inWall struct {
	User  string `json:"user"`
	Panel string `json:"panel"`
}

const wallKey = "wall panel "

func (p *Panels) fromWalls(ctx context.Context) (map[string]inWall, error) {
	f, err := p.b.Reads().QueryContext(ctx, "SELECT substr(key, ?), value FROM settings WHERE substr(key, 1, ?) = ?", len(wallKey)+1, len(wallKey), wallKey)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := map[string]inWall{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		var x inWall
		if err := json.Unmarshal([]byte(v), &x); err != nil {
			return nil, err
		}
		r[k] = x
	}
	return r, f.Err()
}

// walls returns the walls that show that panel.
func (p *Panels) walls(ctx context.Context, user, panel string) (l []string, err error) {
	m, err := p.fromWalls(ctx)
	for k, x := range m {
		if x.User == user && x.Panel == panel {
			l = append(l, k)
		}
	}
	slices.Sort(l)
	return l, err
}

// FromWall returns the panel each key shows, if it still exists.
func (p *Panels) FromWall(ctx context.Context) (map[string]Panel, error) {
	m, err := p.fromWalls(ctx)
	if err != nil {
		return nil, err
	}
	r := map[string]Panel{}
	for k, x := range m {
		j, err := p.From(ctx, x.User)
		if err != nil {
			return nil, err
		}
		for _, y := range j.Panels {
			if y.ID == x.Panel {
				r[k] = y
			}
		}
	}
	return r, nil
}

// SetInWall shows one of the setter's panels; nil, none. The caller checks that the key exists.
func (p *Panels) SetInWall(ctx context.Context, key, name, user string, panel *string, who, since string) error {
	err := p.b.Tx(ctx, func(tx db.Querier) error {
		a := auditlog.AuditEntry{Who: who, Since: since, What: "wall: panel", Object: auditlog.Text(name), OK: true, Detail: "none"}
		if panel == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", wallKey+key); err != nil {
				return err
			}
			return p.bit.Record(ctx, tx, a)
		}
		j, err := read(ctx, tx, user)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(j.Panels, func(y Panel) bool { return y.ID == *panel })
		if i < 0 {
			return notFound()
		}
		d, err := json.Marshal(inWall{user, *panel})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", wallKey+key, string(d)); err != nil {
			return err
		}
		a.After, a.Detail = panel, j.Panels[i].Name
		return p.bit.Record(ctx, tx, a)
	})
	if err == nil {
		p.Notify(user, []string{key}, "", 0)
	}
	return err
}
