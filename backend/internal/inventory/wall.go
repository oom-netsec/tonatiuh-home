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

// MaxFloors of a house.
const MaxFloors = 8

var floorId = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,23}$`)

// NewFloor: what «Wall» asks for an empty floor or to change one (0.2).
type NewFloor struct {
	Title                 string
	Order                 *int // its place, from 0; nil: at the end (or where it was, when editing)
	WidthCm, BackgroundCm int
}

func (n NewFloor) validate() error {
	switch {
	case n.Title == "" || len([]rune(n.Title)) > 40:
		return fault.Invalid("title", "The floors aren't valid: title").T("error.floor_plan.floors", "reason", "title")
	case n.WidthCm < 100 || n.WidthCm > 100000 || n.BackgroundCm < 100 || n.BackgroundCm > 100000:
		return fault.Invalid("measurements", "The floors aren't valid: measurements").T("error.floor_plan.floors", "reason", "measurements")
	}
	return nil
}

func noneFloor() error {
	return fault.NotFound("That floor doesn't exist").T("error.floor_plan.floor_not_found")
}

// insertFloor with its columns by name (the table grows with the migrations).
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

// saveFloors: these floors, in this order, instead of the ones there were. Devices on a floor that is gone lose their location.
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
			if err := c.setDevice(x, "Its floor is gone"); err != nil {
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

// CreateFloor creates an empty floor, without rooms or wall segments; the core sets the id.
func (v *Inventory) CreateFloor(ctx context.Context, a Actor, n NewFloor) (*Floor, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	var r Floor
	_, err := v.change(ctx, a, "floor", n.Title, func(c *change) error {
		if len(c.f.Floors) >= MaxFloors {
			return fault.Conflict("too_many", "At most %d floors", MaxFloors).T("error.floor_plan.too_many_floors", "n", MaxFloors)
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
		return c.saveFloors(slices.Insert(l, i, r), "floor", "created «"+n.Title+"»")
	})
	return &r, err
}

// EditFloor: name, order and measurements; its rooms, wall segments and background stay.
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
		return c.saveFloors(slices.Insert(l, i, r), "floor", "changed «"+n.Title+"»")
	})
	return &r, err
}

// RemoveFloor with its background; its devices lose their location.
func (v *Inventory) RemoveFloor(ctx context.Context, a Actor, id string) error {
	_, err := v.change(ctx, a, "floor", id, func(c *change) error {
		i := c.floorIndex(id)
		if i < 0 {
			return noneFloor()
		}
		return c.saveFloors(slices.Delete(slices.Clone(c.f.Floors), i, i+1), "floor", "removed «"+c.f.Floors[i].Title+"»")
	})
	return err
}

// ImportFloors in the format of GET /home/floors: replaces the geometry; the floors that remain keep their background.
func (v *Inventory) ImportFloors(ctx context.Context, a Actor, l []Floor) error {
	seen := map[string]bool{}
	for i, p := range l {
		switch {
		case !floorId.MatchString(p.ID) || seen[p.ID]:
			return fault.Invalid("floors", "The floors aren't valid: id %d", i+1).T("error.floor_plan.floors", "reason", "id "+strconv.Itoa(i+1))
		case p.Title == "" || len([]rune(p.Title)) > 40:
			return fault.Invalid("floors", "The floors aren't valid: title %d", i+1).T("error.floor_plan.floors", "reason", "title "+strconv.Itoa(i+1))
		}
		seen[p.ID] = true
	}
	if len(l) == 0 || len(l) > MaxFloors {
		return fault.Invalid("floors", "The floors aren't valid: count").T("error.floor_plan.floors", "reason", "count")
	}
	_, err := v.change(ctx, a, "floor", "imported the floors", func(c *change) error {
		n := slices.Clone(l)
		for i := range n {
			if j := c.floorIndex(n[i].ID); j >= 0 {
				n[i].Background = c.f.Floors[j].Background
			} else {
				n[i].Background = nil
			}
		}
		return c.saveFloors(n, "floor", "imported "+strconv.Itoa(len(n))+" floors")
	})
	return err
}

// SetBackground: what is known about a floor's background image (the file is already saved); nil removes it.
func (v *Inventory) SetBackground(ctx context.Context, a Actor, id string, f *Background) error {
	_, err := v.change(ctx, a, "floor background", id, func(c *change) error {
		i := c.floorIndex(id)
		if i < 0 {
			return noneFloor()
		}
		if f == nil && c.f.Floors[i].Background == nil {
			return fault.NotFound("That floor has no background").T("error.floor_plan.no_background")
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
		c.auditEntry = &auditlog.AuditEntry{What: "inventory: floor background", Object: auditlog.Text(id), OK: true}
		return c.exec("UPDATE floors SET background = ? WHERE id = ?", j, id)
	})
	return err
}

// RemoveBackground of a floor.
func (v *Inventory) RemoveBackground(ctx context.Context, a Actor, id string) error {
	return v.SetBackground(ctx, a, id, nil)
}
