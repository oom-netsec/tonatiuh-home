package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

// Actor is who asks for the change and from which IP.
type Actor struct{ Who, Since string }

// Inventory keeps devices in operations.db and holds a Snapshot in memory.
type Inventory struct {
	b        *db.Base
	bit      *auditlog.AuditLog
	now      func() time.Time
	mu       sync.Mutex // one change at a time
	snapshot atomic.Pointer[Snapshot]
	notify   func(object, id string, revision int)

	// OnRemove: what goes away with a device that is retired or deleted, inside the same transaction (its agent).
	// after runs once everything is saved. It is set before the first change.
	OnRemove func(ctx context.Context, tx db.Querier, device string, a Actor) (after func(), err error)
}

// Open reads the inventory. notify is called after each saved change.
func Open(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, notify func(object, id string, revision int)) (*Inventory, error) {
	v := &Inventory{b: b, bit: bit, now: now, notify: notify}
	return v, v.reload(ctx)
}

// Snapshot of the inventory now.
func (v *Inventory) Snapshot() *Snapshot { return v.snapshot.Load() }

func (v *Inventory) reload(ctx context.Context) error {
	f, err := readSnapshot(ctx, v.b.Reads())
	if err == nil {
		v.snapshot.Store(f)
	}
	return err
}

// Revision is a saved change to an object.
type Revision struct {
	N                                         int64
	ID, Group, Who, Object, ObjectID, Summary string
	When                                      time.Time
	Before, After                             *string // JSON
	Undone                                    bool
}

type change struct {
	ctx        context.Context
	tx         db.Querier
	f          *Snapshot
	v          *Inventory
	actor      Actor
	group      string
	revs       []Revision
	after      []func()
	other      bool                 // something changed that carries no revision (the network, the floors): the snapshot is read again
	auditEntry *auditlog.AuditEntry // 0.2: what goes to the audit log when there is no revision (the floors)
}

func (v *Inventory) change(ctx context.Context, a Actor, what, object string, f func(*change) error) ([]Revision, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := &change{v: v, actor: a, group: ids.New()}
	var newOne *Snapshot // read inside the transaction: once saved, nothing can fail
	err := v.b.Tx(ctx, func(tx db.Querier) error {
		snapshot, err := readSnapshot(ctx, tx)
		if err != nil {
			return err
		}
		c.ctx, c.tx, c.f = ctx, tx, snapshot
		if err := f(c); err != nil {
			return err
		}
		if len(c.revs) == 0 && !c.other { // nothing changed: neither a revision nor the audit log
			return nil
		}
		if newOne, err = readSnapshot(ctx, tx); err != nil {
			return err
		}
		if len(c.revs) == 0 {
			if c.auditEntry != nil {
				x := *c.auditEntry
				x.Who, x.Since = a.Who, a.Since
				return v.bit.Record(ctx, tx, x)
			}
			return nil
		}
		r := c.revs[0]
		return v.bit.Record(ctx, tx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "inventory: " + what, Object: auditlog.Text(object),
			Before: r.Before, After: r.After, OK: true, Detail: r.Summary + " (revision " + r.ID + ")"})
	})
	if err != nil {
		return nil, err
	}
	if newOne != nil {
		v.snapshot.Store(newOne)
	}
	for _, f := range c.after {
		f()
	}
	for _, r := range c.revs {
		rev := 0
		switch r.Object {
		case "device":
			if e := v.Snapshot().Device(r.ObjectID); e != nil {
				rev = e.Revision
			}
		case "diagram":
			rev = v.Snapshot().Diagrams[r.ObjectID].Revision
		}
		v.notify(r.Object, r.ObjectID, rev)
	}
	return c.revs, nil
}

func (c *change) exec(q string, a ...any) error {
	_, err := c.tx.ExecContext(c.ctx, q, a...)
	return err
}

func (c *change) record(object, id, summary string, before, after any) error {
	r := Revision{ID: ids.New(), Group: c.group, Who: c.actor.Who, Object: object, ObjectID: id, Summary: summary, When: c.v.now()}
	var err error
	if r.Before, err = inJSON(before); err != nil {
		return err
	}
	if r.After, err = inJSON(after); err != nil {
		return err
	}
	c.revs = append(c.revs, r)
	return c.exec("INSERT INTO revisions (id, group_id, at, who, object, object_id, summary, before, after) VALUES (?,?,?,?,?,?,?,?,?)",
		r.ID, r.Group, r.When.Unix(), r.Who, object, id, summary, r.Before, r.After)
}

func inJSON(x any) (*string, error) {
	switch t := x.(type) {
	case nil:
		return nil, nil
	case *Device:
		if t == nil {
			return nil, nil
		}
	}
	j, err := json.Marshal(x)
	s := string(j)
	return &s, err
}

func (c *change) device(id string) (*Device, error) {
	e := c.f.byID[id]
	if e == nil {
		return nil, fault.NotFound("That device doesn't exist").T("error.device.not_found")
	}
	return archive(e), nil
}

func archive(e *Device) *Device {
	n := *e
	n.Interfaces = slices.Clone(e.Interfaces)
	n.Streams = slices.Clone(e.Streams)
	n.Token = e.Token.archive()
	return &n
}

func (c *change) floors() map[string]bool {
	r := map[string]bool{}
	for _, p := range c.f.Floors {
		r[p.ID] = true
	}
	return r
}

// setDevice saves e (new or existing) and records its revision.
func (c *change) setDevice(e *Device, summary string) error {
	before := c.f.byID[e.ID]
	e.Revision = 1
	if before != nil {
		e.Revision = before.Revision + 1
	} else if err := c.tx.QueryRowContext(c.ctx, "SELECT COUNT(*) + 1 + COALESCE((SELECT n FROM pruned_revisions WHERE object = 'device' AND object_id = ?1), 0) FROM revisions WHERE object = 'device' AND object_id = ?1", e.ID).Scan(&e.Revision); err != nil {
		return err // one that was deleted and comes back still counts: an old edit cannot pass for a new one
	}
	if e.Stage != Retired {
		for _, m := range e.MACs() {
			var other string
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.name FROM interfaces i JOIN devices e ON e.id = i.device WHERE i.mac = ? AND e.stage <> 'retired' AND e.id <> ?", m, e.ID).Scan(&other)
			if err == nil {
				return fault.Conflict("duplicate_mac", "MAC %s already belongs to “%s”", m, other).T("error.device.duplicate_mac", "mac", m, "from", other)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		for _, i := range e.Interfaces {
			if i.ExpectedIP == nil {
				continue
			}
			var other string
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.name FROM interfaces i JOIN devices e ON e.id = i.device WHERE i.expected_ip = ? AND e.stage <> 'retired' AND e.id <> ?", *i.ExpectedIP, e.ID).Scan(&other)
			if err == nil {
				return fault.Conflict("duplicate_ip", "IP %s already belongs to “%s”", *i.ExpectedIP, other).T("error.device.duplicate_ip", "ip", *i.ExpectedIP, "from", other)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if e.NetworkRole.AP != nil {
			for _, o := range c.f.Current() {
				if o.ID != e.ID && o.NetworkRole.AP != nil && strings.EqualFold(*o.NetworkRole.AP, *e.NetworkRole.AP) {
					return fault.Conflict("duplicate_ap", "“%s” is already AP %s", o.Name, *o.NetworkRole.AP).T("error.device.duplicate_ap", "from", o.Name, "ap", *o.NetworkRole.AP)
				}
			}
		}
	}
	if e.Streams == nil {
		e.Streams = []Stream{}
	}
	var location *string
	if e.Location != nil {
		var err error
		if location, err = inJSON(e.Location); err != nil {
			return err
		}
	}
	watch, err1 := inJSON(e.Monitoring)
	role, err2 := inJSON(e.NetworkRole)
	flu, err3 := inJSON(e.Streams)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	if err := c.exec(`INSERT INTO devices (id, name, type, icon, model, owner, notes, stage, previous_stage, location, monitoring, network_role, streams, replaces, revision)
		VALUES (?,?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET name = excluded.name, type = excluded.type, icon = excluded.icon,
		model = excluded.model, owner = excluded.owner, notes = excluded.notes, stage = excluded.stage, previous_stage = excluded.previous_stage, location = excluded.location,
		monitoring = excluded.monitoring, network_role = excluded.network_role, streams = excluded.streams, replaces = excluded.replaces, revision = excluded.revision`,
		e.ID, e.Name, e.Type, e.Icon, e.Model, e.Owner, e.Notes, e.Stage, e.PreviousStage, location, watch, role, flu, e.ToReplaces, e.Revision); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM interfaces WHERE device = ?", e.ID); err != nil {
		return err
	}
	for n, i := range e.Interfaces {
		if err := c.exec("INSERT INTO interfaces VALUES (?,?,?,?,?,?)", i.ID, e.ID, i.MAC, i.IPMode, i.ExpectedIP, n); err != nil {
			return err
		}
	}
	if err := c.saveToken(e.ID, e.Token); err != nil {
		return err
	}
	if before == nil {
		c.f.Devices = append(c.f.Devices, e)
	} else {
		c.f.Devices[slices.Index(c.f.Devices, before)] = e
	}
	c.f.index()
	return c.record("device", e.ID, summary, before, e)
}

// deleteDevice with its links and its places in the diagrams, each with its revision: undo brings it all back.
func (c *change) deleteDevice(id, summary string) error {
	if err := c.removed(id); err != nil {
		return err
	}
	before := c.f.byID[id]
	if before == nil {
		return fault.Conflict("no_longer_exists", "That device no longer exists").T("error.device.no_longer_exists")
	}
	for _, x := range slices.Clone(c.f.Links) {
		if x.A.Device == id || x.B.Device == id {
			if err := c.deleteLink(x.ID, "Removed a link of "+before.Name); err != nil {
				return err
			}
		}
	}
	if err := c.removeDiagrams(id, before.Name); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM devices WHERE id = ?", id); err != nil {
		return err
	}
	if err := c.saveToken(id, Token{}); err != nil {
		return err
	}
	c.f.Devices = slices.DeleteFunc(c.f.Devices, func(e *Device) bool { return e.ID == id })
	c.f.index()
	return c.record("device", id, summary, before, nil)
}

func (c *change) setLink(x Link, summary string) error {
	var before any
	if i := slices.IndexFunc(c.f.Links, func(o Link) bool { return o.ID == x.ID }); i >= 0 {
		before = c.f.Links[i]
		c.f.Links[i] = x
	} else {
		c.f.Links = append(c.f.Links, x)
	}
	if err := c.exec(`INSERT INTO links VALUES (?,?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET a = excluded.a, a_port = excluded.a_port, b = excluded.b,
		b_port = excluded.b_port, type = excluded.type`, x.ID, x.A.Device, x.A.Port, x.B.Device, x.B.Port, x.Type, x.Origin); err != nil {
		return err
	}
	return c.record("link", x.ID, summary, before, x)
}

func (c *change) deleteLink(id, summary string) error {
	i := slices.IndexFunc(c.f.Links, func(o Link) bool { return o.ID == id })
	if i < 0 {
		return fault.NotFound("That link doesn't exist").T("error.link.not_found")
	}
	before := c.f.Links[i]
	c.f.Links = slices.Delete(c.f.Links, i, i+1)
	if err := c.exec("DELETE FROM links WHERE id = ?", id); err != nil {
		return err
	}
	return c.record("link", id, summary, before, nil)
}

func (c *change) setDiagram(d Diagram, summary string) error {
	var before any
	d.Revision = 1
	if a, there := c.f.Diagrams[d.ID]; there {
		before, d.Revision = a, a.Revision+1
	}
	nodes, err1 := inJSON(d.Nodes)
	groups, err2 := inJSON(d.Groups)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	if err := c.exec("INSERT OR REPLACE INTO diagrams VALUES (?,?,?,?,?)", d.ID, d.Title, d.Revision, nodes, groups); err != nil {
		return err
	}
	c.f.Diagrams[d.ID] = d
	return c.record("diagram", d.ID, summary, before, d)
}

// Revisions of an object, newest first, before beforeOf (0 = from the end).
func (v *Inventory) Revisions(ctx context.Context, object, id string, beforeOf int64, bound int) ([]Revision, error) {
	if beforeOf <= 0 {
		beforeOf = 1 << 62
	}
	return v.revisions(ctx, v.b.Reads(), "object = ? AND object_id = ? AND n < ? ORDER BY n DESC LIMIT ?", object, id, beforeOf, bound)
}

// RevisionsBetween two instants, across the whole inventory, in order.
func (v *Inventory) RevisionsBetween(ctx context.Context, since, until time.Time) ([]Revision, error) {
	return v.revisions(ctx, v.b.Reads(), "at BETWEEN ? AND ? ORDER BY n", since.Unix(), until.Unix())
}

func (v *Inventory) revisions(ctx context.Context, c db.Querier, where string, a ...any) ([]Revision, error) {
	r := []Revision{}
	return r, walk(ctx, c, func(f *sql.Rows) error {
		var x Revision
		var t int64
		err := f.Scan(&x.N, &x.ID, &x.Group, &t, &x.Who, &x.Object, &x.ObjectID, &x.Summary, &x.Before, &x.After, &x.Undone)
		x.When = time.Unix(t, 0).UTC()
		r = append(r, x)
		return err
	}, "SELECT n, id, group_id, at, who, object, object_id, summary, before, after, undone FROM revisions WHERE "+where, a...)
}

// Undo reverts a whole change (its whole group) if nothing it touched changed again. Undoing an «undid» is a redo.
func (v *Inventory) Undo(ctx context.Context, a Actor, id string) (Revision, error) {
	var requested Revision
	revs, err := v.change(ctx, a, "undo", id, func(c *change) error {
		l, err := v.revisions(ctx, c.tx, "group_id = (SELECT group_id FROM revisions WHERE id = ?) ORDER BY n DESC", id)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return fault.NotFound("That revision doesn't exist").T("error.history.not_found")
		}
		last := map[string]bool{}
		for _, r := range l {
			if r.ID == id {
				requested = r
			}
			if r.Undone {
				return fault.Conflict("already_undone", "That change was already undone").T("error.history.already_undone")
			}
			k := r.Object + r.ObjectID
			if !last[k] { // only the group's last one is compared with the present
				last[k] = true
				now, err := c.current(r.Object, r.ObjectID)
				if err != nil {
					return err
				}
				equal, err := sameState(now, r.After)
				if err != nil {
					return err
				}
				if !equal {
					return fault.Conflict("later_change", "It was changed again later: undo the newest change first").T("error.history.later_change")
				}
			}
		}
		for _, r := range l {
			if err := c.revert(r); err != nil {
				return err
			}
		}
		if err := c.exec("UPDATE revisions SET undoes = ? WHERE group_id = ?", requested.Group, c.group); err != nil {
			return err
		}
		if err := c.exec("UPDATE revisions SET undone = 0 WHERE group_id = (SELECT undoes FROM revisions WHERE id = ?)", id); err != nil {
			return err // undoing an «undid» revives the original change
		}
		return c.exec("UPDATE revisions SET undone = 1 WHERE group_id = ?", requested.Group)
	})
	if err != nil {
		return Revision{}, err
	}
	for _, r := range revs {
		if r.Object == requested.Object && r.ObjectID == requested.ObjectID {
			return r, nil
		}
	}
	return requested, nil
}

func (c *change) current(object, id string) (*string, error) {
	switch object {
	case "device":
		return inJSON(c.f.byID[id])
	case "link":
		for _, x := range c.f.Links {
			if x.ID == id {
				return inJSON(x)
			}
		}
		return nil, nil
	}
	if d, there := c.f.Diagrams[id]; there {
		return inJSON(d)
	}
	return nil, nil
}

// sameState compares without counting the revision number.
func sameState(a, b *string) (bool, error) {
	if a == nil || b == nil {
		return a == b, nil
	}
	var x, y map[string]any
	if err := errors.Join(json.Unmarshal([]byte(*a), &x), json.Unmarshal([]byte(*b), &y)); err != nil {
		return false, err
	}
	delete(x, "revision")
	delete(y, "revision")
	return reflect.DeepEqual(x, y), nil
}

func (c *change) revert(r Revision) error {
	summary := "Undid: " + r.Summary
	switch r.Object {
	case "device":
		if r.Before == nil {
			return c.deleteDevice(r.ObjectID, summary)
		}
		e := &Device{}
		if err := json.Unmarshal([]byte(*r.Before), e); err != nil {
			return err
		}
		if e.Stage == Retired { // undoing a reactivation: what goes away with a retired device goes too
			if err := c.removed(e.ID); err != nil {
				return err
			}
		}
		return c.setDevice(e, summary)
	case "link":
		if r.Before == nil {
			return c.deleteLink(r.ObjectID, summary)
		}
		var x Link
		if err := json.Unmarshal([]byte(*r.Before), &x); err != nil {
			return err
		}
		if c.f.byID[x.A.Device] == nil || c.f.byID[x.B.Device] == nil {
			return fault.Conflict("end", "One of its devices no longer exists: restore it first").T("error.link.end_not_found")
		}
		return c.setLink(x, summary)
	default:
		if r.Before == nil { // created with the first device: it ends up empty
			return c.setDiagram(Diagram{ID: r.ObjectID, Title: c.f.Diagrams[r.ObjectID].Title, Nodes: []Node{}, Groups: []Group{}}, summary)
		}
		var d Diagram
		if err := json.Unmarshal([]byte(*r.Before), &d); err != nil {
			return err
		}
		return c.setDiagram(d, summary)
	}
}

// removed: tells OnRemove that this device is going away.
func (c *change) removed(id string) error {
	if c.v.OnRemove == nil {
		return nil
	}
	f, err := c.v.OnRemove(c.ctx, c.tx, id, c.actor)
	if f != nil {
		c.after = append(c.after, f)
	}
	return err
}

// saveRevisions of each object, however old.
const saveRevisions = 20

// prunable: revisions older than ?1, beyond the last saveRevisions of their object, in groups that go whole (undoing half a
// group would leave a mess).
const prunable = `WITH viejas AS (
  SELECT n, group_id, object, object_id FROM revisions r WHERE at < ?1
    AND n NOT IN (SELECT n FROM revisions x WHERE x.object = r.object AND x.object_id = r.object_id ORDER BY n DESC LIMIT ?2)),
borrar AS (SELECT * FROM viejas WHERE group_id IN (
  SELECT group_id FROM viejas GROUP BY group_id HAVING COUNT(*) = (SELECT COUNT(*) FROM revisions y WHERE y.group_id = viejas.group_id)))`

// PruneRevisions older than before (audit 0.3: they were never pruned). Says how many went.
func (v *Inventory) PruneRevisions(ctx context.Context, before time.Time) (n int64, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return n, v.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, prunable+` INSERT INTO pruned_revisions (object, object_id, n) SELECT object, object_id, COUNT(*) FROM borrar WHERE true
  GROUP BY object, object_id ON CONFLICT (object, object_id) DO UPDATE SET n = n + excluded.n`, before.Unix(), saveRevisions); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, prunable+` DELETE FROM revisions WHERE n IN (SELECT n FROM borrar)`, before.Unix(), saveRevisions)
		if err == nil {
			n, err = r.RowsAffected()
		}
		return err
	})
}
