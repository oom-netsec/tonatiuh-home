// Package paneles guarda los paneles y escenas de cada cuenta, y cuál enseña cada pared. Van en ajustes: sin tabla nueva, volver a la versión anterior no
// exige reponer datos. Se valida la forma, no que exista lo que nombran.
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

// Topes de una cuenta.
const (
	MaxPanels = 12
	MaxPieces = 24
	MaxBytes  = 64 << 10
)

// Pieza de un panel. Los topes de texto y listas los pone el contrato.
type Piece struct {
	ID      string   `json:"id"`
	Type    string   `json:"tipo"`
	Width   int      `json:"ancho"`
	Height  int      `json:"alto"`
	Title   *string  `json:"titulo"`
	Cameras []string `json:"camaras,omitempty"`
	Devices []string `json:"equipos,omitempty"`
	Metric  *string  `json:"metrica,omitempty"`
	Hours   *int     `json:"horas,omitempty"`
	Port    *string  `json:"puerto,omitempty"`
	Floor   *string  `json:"piso,omitempty"`
	People  []string `json:"personas,omitempty"`
}

// Escena: lo que un panel cambia en su pantalla mientras está abierto.
type Scene struct {
	Topic   *string  `json:"tema"`
	Cameras []string `json:"camaras"`
	Icon    string   `json:"icono"`
}

// Panel de una cuenta.
type Panel struct {
	ID       string  `json:"id"`
	Revision int     `json:"revision"`
	Name     string  `json:"nombre"`
	Pieces   []Piece `json:"piezas"`
	Scene    *Scene  `json:"escena"`
}

// Juego de una cuenta, en su orden.
type Set struct {
	Panels []Panel `json:"paneles"`
	Opens  *string `json:"abre"`
}

// Paneles guardados.
type Panels struct {
	b   *db.Base
	bit *auditlog.AuditLog
	// Avisar a las sesiones de una cuenta y a las paredes que enseñan algo suyo.
	Notify func(user string, walls []string, panel string, revision int)
}

// Nuevos paneles en la base de operación.
func New(b *db.Base, bit *auditlog.AuditLog) *Panels {
	return &Panels{b: b, bit: bit, Notify: func(string, []string, string, int) {}}
}

func notFound() error { return fault.NotFound("Ese panel no existe").T("error.panel.no_existe") }

func read(ctx context.Context, c db.Querier, user string) (j Set, err error) {
	j.Panels = []Panel{}
	var t string
	err = c.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = ?", "paneles "+user).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(t), &j)
	}
	return j, err
}

// De una cuenta.
func (p *Panels) De(ctx context.Context, user string) (Set, error) {
	return read(ctx, p.b.Reads(), user)
}

// cambiar el juego de una cuenta en una transacción.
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
			return fault.Invalid("grande", "Tus paneles pasan de %d KB", MaxBytes>>10).T("error.panel.grande", "n", MaxBytes>>10)
		}
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", "paneles "+user, string(d))
		return err
	})
	return j, err
}

func (p *Panels) notify(ctx context.Context, user, panel string, revision int) {
	l, _ := p.walls(ctx, user, panel)
	p.Notify(user, l, panel, revision)
}

// campos que pide (true) o admite (false) cada tipo de pieza.
var fields = map[string]map[string]bool{"camaras": {"camaras": true}, "plano": {"piso": false}, "presencia": {"personas": false}, "internet": {}, "estados": {"equipos": false}, "cifra": {"metrica": true},
	"grafica": {"metrica": true, "horas": true}, "puerto": {"puerto": true}, "impresion": {}, "atender": {}}

func validate(x Panel) error {
	views := map[string]bool{}
	for _, and := range x.Pieces {
		if views[and.ID] {
			return fault.Invalid("pieza", "Hay dos piezas %s", and.ID).T("error.panel.repetida", "pieza", and.ID)
		}
		views[and.ID] = true
		c, known := fields[and.Type]
		fetches := map[string]bool{"camaras": and.Cameras != nil, "equipos": and.Devices != nil, "metrica": and.Metric != nil, "horas": and.Hours != nil, "puerto": and.Port != nil, "piso": and.Floor != nil, "personas": and.People != nil}
		bad := !known
		for k, there := range fetches {
			asks, admits := c[k]
			bad = bad || there && !admits || asks && !there
		}
		if bad {
			return fault.Invalid("pieza", "A la pieza %s le falta o le sobra algo", and.ID).T("error.panel.pieza", "pieza", and.ID)
		}
	}
	return nil
}

// Crear uno, al final.
func (p *Panels) Create(ctx context.Context, user string, x Panel) (Panel, error) {
	if err := validate(x); err != nil {
		return x, err
	}
	x.ID, x.Revision = ids.New(), 1
	_, err := p.change(ctx, user, func(j *Set) error {
		if len(j.Panels) >= MaxPanels {
			return fault.Conflict("tope", "A lo más %d paneles", MaxPanels).T("error.panel.tope", "n", MaxPanels)
		}
		j.Panels = append(j.Panels, x)
		return nil
	})
	if err == nil {
		p.notify(ctx, user, x.ID, x.Revision)
	}
	return x, err
}

// ErrRevision con lo que hay ahora.
type ErrRevision struct{ Current Panel }

func (ErrRevision) Error() string { return "revisión" }

// Guardar uno suyo, si nadie lo guardó antes.
func (p *Panels) Save(ctx context.Context, user string, x Panel) (Panel, error) {
	if err := validate(x); err != nil {
		return x, err
	}
	_, err := p.change(ctx, user, func(j *Set) error {
		i := slices.IndexFunc(j.Panels, func(and Panel) bool { return and.ID == x.ID })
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

// Borrar uno suyo. La pared que lo enseñaba vuelve a su pantalla.
func (p *Panels) Delete(ctx context.Context, user, id string) error {
	_, err := p.change(ctx, user, func(j *Set) error {
		n := len(j.Panels)
		if j.Panels = slices.DeleteFunc(j.Panels, func(and Panel) bool { return and.ID == id }); len(j.Panels) == n {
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

// Ordenar los suyos y cuál abre al entrar.
func (p *Panels) Sort(ctx context.Context, user string, order []string, opens *string) (Set, error) {
	j, err := p.change(ctx, user, func(j *Set) error {
		bad := func() error {
			return fault.Invalid("orden", "El orden debe traer todos tus paneles, cada uno una vez").T("error.panel.orden")
		}
		var l []Panel
		for _, id := range order {
			i := slices.IndexFunc(j.Panels, func(and Panel) bool { return and.ID == id })
			if i < 0 || slices.ContainsFunc(l, func(and Panel) bool { return and.ID == id }) {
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

// ── pared ───────────────────────────────────────────────────────────────────

type inWall struct {
	User  string `json:"usuario"`
	Panel string `json:"panel"`
}

const wallKey = "pared panel "

func (p *Panels) fromWalls(ctx context.Context) (map[string]inWall, error) {
	f, err := p.b.Reads().QueryContext(ctx, "SELECT substr(clave, ?), valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(wallKey)+1, len(wallKey), wallKey)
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

// paredes que enseñan ese panel.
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

// DePared: el que enseña cada llave, si todavía existe.
func (p *Panels) FromWall(ctx context.Context) (map[string]Panel, error) {
	m, err := p.fromWalls(ctx)
	if err != nil {
		return nil, err
	}
	r := map[string]Panel{}
	for k, x := range m {
		j, err := p.De(ctx, x.User)
		if err != nil {
			return nil, err
		}
		for _, and := range j.Panels {
			if and.ID == x.Panel {
				r[k] = and
			}
		}
	}
	return r, nil
}

// PonerEnPared uno de quien lo pone; nulo, ninguno. Que la llave exista lo mira quien llama.
func (p *Panels) SetInWall(ctx context.Context, key, name, user string, panel *string, who, since string) error {
	err := p.b.Tx(ctx, func(tx db.Querier) error {
		a := auditlog.AuditEntry{Who: who, Since: since, What: "pared: panel", Object: auditlog.Text(name), OK: true, Detail: "ninguno"}
		if panel == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", wallKey+key); err != nil {
				return err
			}
			return p.bit.Record(ctx, tx, a)
		}
		j, err := read(ctx, tx, user)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(j.Panels, func(and Panel) bool { return and.ID == *panel })
		if i < 0 {
			return notFound()
		}
		d, err := json.Marshal(inWall{user, *panel})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", wallKey+key, string(d)); err != nil {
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
