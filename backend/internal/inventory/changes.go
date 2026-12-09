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

// Actor es quién pide el cambio y desde qué IP.
type Actor struct{ Who, Since string }

// Inventario guarda equipos en operacion.db y mantiene una Foto en memoria.
type Inventory struct {
	b        *db.Base
	bit      *auditlog.AuditLog
	now      func() time.Time
	mu       sync.Mutex // un cambio a la vez
	snapshot atomic.Pointer[Snapshot]
	notify   func(object, id string, revision int)

	// AlQuitar: lo que se va con un equipo que se retira o se borra, dentro de la misma transacción (su agente).
	// despues corre ya guardado. Se pone antes del primer cambio.
	OnRemove func(ctx context.Context, tx db.Querier, device string, a Actor) (after func(), err error)
}

// Abrir lee el inventario. avisar se llama después de cada cambio guardado.
func Open(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, notify func(object, id string, revision int)) (*Inventory, error) {
	v := &Inventory{b: b, bit: bit, now: now, notify: notify}
	return v, v.reload(ctx)
}

// Foto del inventario ahora.
func (v *Inventory) Snapshot() *Snapshot { return v.snapshot.Load() }

func (v *Inventory) reload(ctx context.Context) error {
	f, err := readSnapshot(ctx, v.b.Reads())
	if err == nil {
		v.snapshot.Store(f)
	}
	return err
}

// Revision es un cambio guardado de un objeto.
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
	other      bool                 // cambió algo que no lleva revisión (la red, los pisos): la foto se vuelve a leer
	auditEntry *auditlog.AuditEntry // 0.2: lo que va a la bitácora cuando no hay revisión (los pisos)
}

func (v *Inventory) change(ctx context.Context, a Actor, what, object string, f func(*change) error) ([]Revision, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := &change{v: v, actor: a, group: ids.New()}
	var newOne *Snapshot // se lee dentro de la transacción: después de guardar ya nada puede fallar
	err := v.b.Tx(ctx, func(tx db.Querier) error {
		snapshot, err := readSnapshot(ctx, tx)
		if err != nil {
			return err
		}
		c.ctx, c.tx, c.f = ctx, tx, snapshot
		if err := f(c); err != nil {
			return err
		}
		if len(c.revs) == 0 && !c.other { // nada cambió: ni revisión ni bitácora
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
		return v.bit.Record(ctx, tx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "inventario: " + what, Object: auditlog.Text(object),
			Before: r.Before, After: r.After, OK: true, Detail: r.Summary + " (revisión " + r.ID + ")"})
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
		case "equipo":
			if e := v.Snapshot().Device(r.ObjectID); e != nil {
				rev = e.Revision
			}
		case "diagrama":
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
	return c.exec("INSERT INTO revisiones (id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues) VALUES (?,?,?,?,?,?,?,?,?)",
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
		return nil, fault.NotFound("Ese equipo no existe").T("error.equipo.no_existe")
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

// ponerEquipo guarda e (nuevo o existente) y anota su revisión.
func (c *change) setDevice(e *Device, summary string) error {
	before := c.f.byID[e.ID]
	e.Revision = 1
	if before != nil {
		e.Revision = before.Revision + 1
	} else if err := c.tx.QueryRowContext(c.ctx, "SELECT COUNT(*) + 1 + COALESCE((SELECT n FROM revisiones_podadas WHERE objeto = 'equipo' AND objeto_id = ?1), 0) FROM revisiones WHERE objeto = 'equipo' AND objeto_id = ?1", e.ID).Scan(&e.Revision); err != nil {
		return err // uno que se borró y vuelve sigue contando: una edición vieja no puede pasar por nueva
	}
	if e.Stage != Retired {
		for _, m := range e.MACs() {
			var other string
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.nombre FROM interfaces i JOIN equipos e ON e.id = i.equipo WHERE i.mac = ? AND e.etapa <> 'retirado' AND e.id <> ?", m, e.ID).Scan(&other)
			if err == nil {
				return fault.Conflict("mac_repetida", "La MAC %s ya es de «%s»", m, other).T("error.equipo.mac_repetida", "mac", m, "de", other)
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
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.nombre FROM interfaces i JOIN equipos e ON e.id = i.equipo WHERE i.ip_esperada = ? AND e.etapa <> 'retirado' AND e.id <> ?", *i.ExpectedIP, e.ID).Scan(&other)
			if err == nil {
				return fault.Conflict("ip_repetida", "La IP %s ya es de «%s»", *i.ExpectedIP, other).T("error.equipo.ip_repetida", "ip", *i.ExpectedIP, "de", other)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if e.NetworkRole.AP != nil {
			for _, or := range c.f.Current() {
				if or.ID != e.ID && or.NetworkRole.AP != nil && strings.EqualFold(*or.NetworkRole.AP, *e.NetworkRole.AP) {
					return fault.Conflict("ap_repetido", "«%s» ya es el AP %s", or.Name, *or.NetworkRole.AP).T("error.equipo.ap_repetido", "de", or.Name, "ap", *or.NetworkRole.AP)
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
	if err := c.exec(`INSERT INTO equipos (id, nombre, tipo, icono, modelo, dueno, notas, etapa, etapa_previa, lugar, vigilancia, rol_red, flujos, reemplaza_a, revision)
		VALUES (?,?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET nombre = excluded.nombre, tipo = excluded.tipo, icono = excluded.icono,
		modelo = excluded.modelo, dueno = excluded.dueno, notas = excluded.notas, etapa = excluded.etapa, etapa_previa = excluded.etapa_previa, lugar = excluded.lugar,
		vigilancia = excluded.vigilancia, rol_red = excluded.rol_red, flujos = excluded.flujos, reemplaza_a = excluded.reemplaza_a, revision = excluded.revision`,
		e.ID, e.Name, e.Type, e.Icon, e.Model, e.Owner, e.Notes, e.Stage, e.PreviousStage, location, watch, role, flu, e.ToReplaces, e.Revision); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM interfaces WHERE equipo = ?", e.ID); err != nil {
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
	return c.record("equipo", e.ID, summary, before, e)
}

// borrarEquipo con sus enlaces y sus sitios en los diagramas, cada uno con su revisión: deshacer lo regresa todo.
func (c *change) deleteDevice(id, summary string) error {
	if err := c.removed(id); err != nil {
		return err
	}
	before := c.f.byID[id]
	if before == nil {
		return fault.Conflict("ya_no_existe", "Ese equipo ya no existe").T("error.equipo.ya_no_existe")
	}
	for _, x := range slices.Clone(c.f.Links) {
		if x.A.Device == id || x.B.Device == id {
			if err := c.deleteLink(x.ID, "Quitó un enlace de "+before.Name); err != nil {
				return err
			}
		}
	}
	if err := c.removeDiagrams(id, before.Name); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM equipos WHERE id = ?", id); err != nil {
		return err
	}
	if err := c.saveToken(id, Token{}); err != nil {
		return err
	}
	c.f.Devices = slices.DeleteFunc(c.f.Devices, func(e *Device) bool { return e.ID == id })
	c.f.index()
	return c.record("equipo", id, summary, before, nil)
}

func (c *change) setLink(x Link, summary string) error {
	var before any
	if i := slices.IndexFunc(c.f.Links, func(or Link) bool { return or.ID == x.ID }); i >= 0 {
		before = c.f.Links[i]
		c.f.Links[i] = x
	} else {
		c.f.Links = append(c.f.Links, x)
	}
	if err := c.exec(`INSERT INTO enlaces VALUES (?,?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET a = excluded.a, a_puerto = excluded.a_puerto, b = excluded.b,
		b_puerto = excluded.b_puerto, tipo = excluded.tipo`, x.ID, x.A.Device, x.A.Port, x.B.Device, x.B.Port, x.Type, x.Origin); err != nil {
		return err
	}
	return c.record("enlace", x.ID, summary, before, x)
}

func (c *change) deleteLink(id, summary string) error {
	i := slices.IndexFunc(c.f.Links, func(or Link) bool { return or.ID == id })
	if i < 0 {
		return fault.NotFound("Ese enlace no existe").T("error.enlace.no_existe")
	}
	before := c.f.Links[i]
	c.f.Links = slices.Delete(c.f.Links, i, i+1)
	if err := c.exec("DELETE FROM enlaces WHERE id = ?", id); err != nil {
		return err
	}
	return c.record("enlace", id, summary, before, nil)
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
	if err := c.exec("INSERT OR REPLACE INTO diagramas VALUES (?,?,?,?,?)", d.ID, d.Title, d.Revision, nodes, groups); err != nil {
		return err
	}
	c.f.Diagrams[d.ID] = d
	return c.record("diagrama", d.ID, summary, before, d)
}

// Revisiones de un objeto, de la más nueva a la más vieja, anteriores a antesDe (0 = desde el final).
func (v *Inventory) Revisions(ctx context.Context, object, id string, beforeOf int64, bound int) ([]Revision, error) {
	if beforeOf <= 0 {
		beforeOf = 1 << 62
	}
	return v.revisions(ctx, v.b.Reads(), "objeto = ? AND objeto_id = ? AND n < ? ORDER BY n DESC LIMIT ?", object, id, beforeOf, bound)
}

// RevisionesEntre dos momentos, de todo el inventario, en orden.
func (v *Inventory) RevisionsBetween(ctx context.Context, since, until time.Time) ([]Revision, error) {
	return v.revisions(ctx, v.b.Reads(), "cuando BETWEEN ? AND ? ORDER BY n", since.Unix(), until.Unix())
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
	}, "SELECT n, id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues, deshecha FROM revisiones WHERE "+where, a...)
}

// Deshacer regresa un cambio entero (todo su grupo) si nada de lo que tocó volvió a cambiar. Deshacer un «deshizo» es rehacer.
func (v *Inventory) Undo(ctx context.Context, a Actor, id string) (Revision, error) {
	var requested Revision
	revs, err := v.change(ctx, a, "deshacer", id, func(c *change) error {
		l, err := v.revisions(ctx, c.tx, "grupo = (SELECT grupo FROM revisiones WHERE id = ?) ORDER BY n DESC", id)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return fault.NotFound("Esa revisión no existe").T("error.historial.no_existe")
		}
		last := map[string]bool{}
		for _, r := range l {
			if r.ID == id {
				requested = r
			}
			if r.Undone {
				return fault.Conflict("ya_deshecha", "Ese cambio ya se deshizo").T("error.historial.ya_deshecha")
			}
			k := r.Object + r.ObjectID
			if !last[k] { // solo la última del grupo se compara con lo de ahora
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
					return fault.Conflict("cambio_despues", "Eso volvió a cambiar después; deshaz primero lo más nuevo").T("error.historial.cambio_despues")
				}
			}
		}
		for _, r := range l {
			if err := c.revert(r); err != nil {
				return err
			}
		}
		if err := c.exec("UPDATE revisiones SET deshace = ? WHERE grupo = ?", requested.Group, c.group); err != nil {
			return err
		}
		if err := c.exec("UPDATE revisiones SET deshecha = 0 WHERE grupo = (SELECT deshace FROM revisiones WHERE id = ?)", id); err != nil {
			return err // deshacer un «deshizo» revive el cambio original
		}
		return c.exec("UPDATE revisiones SET deshecha = 1 WHERE grupo = ?", requested.Group)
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
	case "equipo":
		return inJSON(c.f.byID[id])
	case "enlace":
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

// mismoEstado compara sin contar el número de revisión.
func sameState(a, b *string) (bool, error) {
	if a == nil || b == nil {
		return a == b, nil
	}
	var x, and map[string]any
	if err := errors.Join(json.Unmarshal([]byte(*a), &x), json.Unmarshal([]byte(*b), &and)); err != nil {
		return false, err
	}
	delete(x, "revision")
	delete(and, "revision")
	return reflect.DeepEqual(x, and), nil
}

func (c *change) revert(r Revision) error {
	summary := "Deshizo: " + r.Summary
	switch r.Object {
	case "equipo":
		if r.Before == nil {
			return c.deleteDevice(r.ObjectID, summary)
		}
		e := &Device{}
		if err := json.Unmarshal([]byte(*r.Before), e); err != nil {
			return err
		}
		if e.Stage == Retired { // deshacer una reactivación: lo que se va con un retirado, también
			if err := c.removed(e.ID); err != nil {
				return err
			}
		}
		return c.setDevice(e, summary)
	case "enlace":
		if r.Before == nil {
			return c.deleteLink(r.ObjectID, summary)
		}
		var x Link
		if err := json.Unmarshal([]byte(*r.Before), &x); err != nil {
			return err
		}
		if c.f.byID[x.A.Device] == nil || c.f.byID[x.B.Device] == nil {
			return fault.Conflict("extremo", "Uno de sus equipos ya no existe: recupéralo primero").T("error.enlace.extremo_no_existe")
		}
		return c.setLink(x, summary)
	default:
		if r.Before == nil { // se creó con el primer equipo: queda vacío
			return c.setDiagram(Diagram{ID: r.ObjectID, Title: c.f.Diagrams[r.ObjectID].Title, Nodes: []Node{}, Groups: []Group{}}, summary)
		}
		var d Diagram
		if err := json.Unmarshal([]byte(*r.Before), &d); err != nil {
			return err
		}
		return c.setDiagram(d, summary)
	}
}

// quitado: avisa a AlQuitar que este equipo se va.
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

// guardarRevisiones of each object, however old.
const saveRevisions = 20

// podables: revisions older than ?1, beyond the last guardarRevisiones of their object, in groups that go whole (undoing half a
// group would leave a mess).
const prunable = `WITH viejas AS (
  SELECT n, grupo, objeto, objeto_id FROM revisiones r WHERE cuando < ?1
    AND n NOT IN (SELECT n FROM revisiones x WHERE x.objeto = r.objeto AND x.objeto_id = r.objeto_id ORDER BY n DESC LIMIT ?2)),
borrar AS (SELECT * FROM viejas WHERE grupo IN (
  SELECT grupo FROM viejas GROUP BY grupo HAVING COUNT(*) = (SELECT COUNT(*) FROM revisiones y WHERE y.grupo = viejas.grupo)))`

// PodarRevisiones older than antes (audit 0.3: they were never pruned). Says how many went.
func (v *Inventory) PruneRevisions(ctx context.Context, before time.Time) (n int64, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return n, v.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, prunable+` INSERT INTO revisiones_podadas (objeto, objeto_id, n) SELECT objeto, objeto_id, COUNT(*) FROM borrar WHERE true
  GROUP BY objeto, objeto_id ON CONFLICT (objeto, objeto_id) DO UPDATE SET n = n + excluded.n`, before.Unix(), saveRevisions); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, prunable+` DELETE FROM revisiones WHERE n IN (SELECT n FROM borrar)`, before.Unix(), saveRevisions)
		if err == nil {
			n, err = r.RowsAffected()
		}
		return err
	})
}
