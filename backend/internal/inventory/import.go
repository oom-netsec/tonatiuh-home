package inventory

import (
	"context"
	"encoding/json"

	"tonatiuh/backend/internal/fault"
)

// Import is a complete inventory that comes from outside, only once.
type Import struct {
	Devices []*Device
	Links   []Link
	Diagram Diagram
	Floors  []Floor
	Network Network
}

// Import fills an empty inventory. With anything already stored it refuses: the truth lives here, not in the file.
func (v *Inventory) Import(ctx context.Context, a Actor, i Import) error {
	_, err := v.change(ctx, a, "import", "", func(c *change) error {
		if len(c.f.Devices) > 0 || len(c.f.Floors) > 0 {
			return fault.Conflict("not_empty", "The inventory isn't empty: importing is a one-time step").T("error.inventory.not_empty")
		}
		if err := validateNetwork(i.Network); err != nil {
			return err
		}
		network, err := json.Marshal(i.Network)
		if err != nil {
			return err
		}
		if err := c.exec("INSERT INTO settings VALUES ('network', ?)", string(network)); err != nil {
			return err
		}
		for n, p := range i.Floors {
			walls, err := json.Marshal(p.Walls)
			if err != nil {
				return err
			}
			rooms, err := json.Marshal(p.Rooms)
			if err != nil {
				return err
			}
			drawing, err := json.Marshal(p.Drawing)
			if err != nil {
				return err
			}
			if err := c.insertFloor(n, p, walls, rooms, drawing); err != nil {
				return err
			}
			c.f.Floors = append(c.f.Floors, p)
		}
		floors := c.floors()
		for _, e := range i.Devices {
			if err := (New{Name: e.Name, Type: e.Type, Location: e.Location, Monitoring: &e.Monitoring, NetworkRole: &e.NetworkRole}).apply(e, floors); err != nil {
				return err
			}
			if err := c.setDevice(e, "Imported "+e.Name); err != nil {
				return err
			}
		}
		for _, x := range i.Links {
			if err := c.validateLink(x); err != nil {
				return err
			}
			if err := c.setLink(x, "Imported a link"); err != nil {
				return err
			}
		}
		return c.setDiagram(i.Diagram, "Imported the diagram")
	})
	return err
}
