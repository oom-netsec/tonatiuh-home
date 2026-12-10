package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

// MaxPisos de una casa.
const MaxFloors = 8

var floorId = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,23}$`)

// PisoNuevo: lo que pide «Pared» para un piso vacío o para cambiarlo (0.2).
type NewFloor struct {
	Title                 string
	Order                 *int // su lugar, de 0; nulo: al final (o donde estaba, al editar)
	WidthCm, BackgroundCm int
}

func (n NewFloor) validate() error {
	switch {
	case n.Title == "" || len([]rune(n.Title)) > 40:
		return fault.Invalid("title", "Los pisos no son válidos: titulo").T("error.floorPlan.floors", "reason", "title")
	case n.WidthCm < 100 || n.WidthCm > 100000 || n.BackgroundCm < 100 || n.BackgroundCm > 100000:
		return fault.Invalid("measurements", "Los pisos no son válidos: medidas").T("error.floorPlan.floors", "reason", "measurements")
	}
	return nil
}

func noneFloor() error {
	return fault.NotFound("Ese piso no existe").T("error.floorPlan.floor_not_found")
}

// insertarPiso con sus columnas por nombre (la tabla crece con las migraciones).
func (c *change) insertFloor(n int, p Floor, walls, rooms, drawing []byte) error {
	var background *string
	if p.Background != nil {
		j, err := json.Marshal(p.Background)
		if err != nil {
			return err
		}
		s := string(j)
		background = &s
	}
	return c.exec("INSERT INTO floors (id, position, title, height_cm, wall_segments, rooms, drawing, width_cm, depth_cm, background) VALUES (?,?,?,?,?,?,?,?,?,?)",
		p.ID, n, p.Title, p.HeightCm, string(walls), string(rooms), string(drawing), p.WidthCm, p.BackgroundCm, background)
}

// guardarPisos: los pisos, en ese orden, en lugar de los que había. Los equipos de un piso que ya no está se quedan sin lugar.
func (c *change) saveFloors(l []Floor, what, object string) error {
	if err := c.exec("DELETE FROM floors"); err != nil {
		return err
	}
	remain := map[string]bool{}
	for n, p := range l {
		if p.Walls == nil {
			p.Walls = [][]float64{}
		}
		if p.Rooms == nil {
			p.Rooms = []Room{}
		}
		walls, err1 := json.Marshal(p.Walls)
		rooms, err2 := json.Marshal(p.Rooms)
		drawing, err3 := json.Marshal(p.Drawing)
		if err := errors.Join(err1, err2, err3, c.insertFloor(n, p, walls, rooms, drawing)); err != nil {
			return err
		}
		remain[p.ID] = true
	}
	for _, e := range c.f.Devices {
		if e.Location != nil && !remain[e.Location.Floor] {
			x := archive(e)
			x.Location = nil
			if err := c.setDevice(x, "Su piso ya no está"); err != nil {
				return err
			}
		}
	}
	c.other = true
	c.auditEntry = &auditlog.AuditEntry{What: "inventory: " + what, Object: auditlog.Text(object), OK: true}
	return nil
}

func (c *change) floorIndex(id string) int {
	return slices.IndexFunc(c.f.Floors, func(p Floor) bool { return p.ID == id })
}

// CrearPiso vacío, sin cuartos ni muros; el id lo pone el núcleo.
func (v *Inventory) CreateFloor(ctx context.Context, a Actor, n NewFloor) (*Floor, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	var r Floor
	_, err := v.change(ctx, a, "floor", n.Title, func(c *change) error {
		if len(c.f.Floors) >= MaxFloors {
			return fault.Conflict("too_many", "A lo más %d pisos", MaxFloors).T("error.floorPlan.too_many_floors", "n", MaxFloors)
		}
		id := "p" + ids.New()[len(ids.New())-8:]
		for c.floorIndex(id) >= 0 {
			id = "p" + ids.New()[len(ids.New())-8:]
		}
		r = Floor{ID: id, Title: n.Title, HeightCm: 260, WidthCm: &n.WidthCm, BackgroundCm: &n.BackgroundCm}
		l := slices.Clone(c.f.Floors)
		i := len(l)
		if n.Order != nil {
			i = min(*n.Order, len(l))
		}
		return c.saveFloors(slices.Insert(l, i, r), "floor", "creó «"+n.Title+"»")
	})
	return &r, err
}

// EditarPiso: nombre, orden y medidas; sus cuartos, muros y fondo se quedan.
func (v *Inventory) EditFloor(ctx context.Context, a Actor, id string, n NewFloor) (*Floor, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	var r Floor
	_, err := v.change(ctx, a, "floor", id, func(c *change) error {
		i := c.floorIndex(id)
		if i < 0 {
			return noneFloor()
		}
		r = c.f.Floors[i]
		r.Title, r.WidthCm, r.BackgroundCm = n.Title, &n.WidthCm, &n.BackgroundCm
		l := slices.Delete(slices.Clone(c.f.Floors), i, i+1)
		if n.Order != nil {
			i = min(*n.Order, len(l))
		}
		return c.saveFloors(slices.Insert(l, i, r), "floor", "cambió «"+n.Title+"»")
	})
	return &r, err
}

// QuitarPiso con su fondo; sus equipos se quedan sin lugar.
func (v *Inventory) RemoveFloor(ctx context.Context, a Actor, id string) error {
	_, err := v.change(ctx, a, "floor", id, func(c *change) error {
		i := c.floorIndex(id)
		if i < 0 {
			return noneFloor()
		}
		return c.saveFloors(slices.Delete(slices.Clone(c.f.Floors), i, i+1), "floor", "quitó «"+c.f.Floors[i].Title+"»")
	})
	return err
}

// ImportarPisos en el formato de GET /casa/pisos: reemplaza la geometría; el fondo de los que siguen se conserva.
func (v *Inventory) ImportFloors(ctx context.Context, a Actor, l []Floor) error {
	seen := map[string]bool{}
	for i, p := range l {
		switch {
		case !floorId.MatchString(p.ID) || seen[p.ID]:
			return fault.Invalid("floors", "Los pisos no son válidos: id %d", i+1).T("error.floorPlan.floors", "reason", "id "+strconv.Itoa(i+1))
		case p.Title == "" || len([]rune(p.Title)) > 40:
			return fault.Invalid("floors", "Los pisos no son válidos: titulo %d", i+1).T("error.floorPlan.floors", "reason", "titulo "+strconv.Itoa(i+1))
		}
		seen[p.ID] = true
	}
	if len(l) == 0 || len(l) > MaxFloors {
		return fault.Invalid("floors", "Los pisos no son válidos: cantidad").T("error.floorPlan.floors", "reason", "cantidad")
	}
	_, err := v.change(ctx, a, "floor", "importó los pisos", func(c *change) error {
		n := slices.Clone(l)
		for i := range n {
			if j := c.floorIndex(n[i].ID); j >= 0 {
				n[i].Background = c.f.Floors[j].Background
			} else {
				n[i].Background = nil
			}
		}
		return c.saveFloors(n, "floor", "importó "+strconv.Itoa(len(n))+" pisos")
	})
	return err
}

// PonerFondo: lo que se sabe de la imagen de fondo de un piso (el archivo ya quedó guardado); nulo lo quita.
func (v *Inventory) SetBackground(ctx context.Context, a Actor, id string, f *Background) error {
	_, err := v.change(ctx, a, "fondo de piso", id, func(c *change) error {
		i := c.floorIndex(id)
		if i < 0 {
			return noneFloor()
		}
		if f == nil && c.f.Floors[i].Background == nil {
			return fault.NotFound("Ese piso no tiene fondo").T("error.floorPlan.no_background")
		}
		var j *string
		if f != nil {
			b, err := json.Marshal(f)
			if err != nil {
				return err
			}
			s := string(b)
			j = &s
		}
		c.other = true
		c.auditEntry = &auditlog.AuditEntry{What: "inventario: fondo de piso", Object: auditlog.Text(id), OK: true}
		return c.exec("UPDATE floors SET background = ? WHERE id = ?", j, id)
	})
	return err
}

// QuitarFondo de un piso.
func (v *Inventory) RemoveBackground(ctx context.Context, a Actor, id string) error {
	return v.SetBackground(ctx, a, id, nil)
}
