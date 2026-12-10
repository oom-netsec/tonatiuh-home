package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/reading"
)

const (
	maxDevices = 500
	MaxApprove = 100
	maxGroups  = 100
	rowHeight  = 120
	nodeWidth  = 220
)

// Create enrolls a device and puts it on the main diagram.
func (v *Inventory) Create(ctx context.Context, a Actor, n New) (*Device, error) {
	e := &Device{ID: ids.New(), Stage: InUse, Interfaces: []Interface{}, Streams: []Stream{}, Monitoring: Monitoring{Type: "ping"}}
	if n.Type == "console" { // it is switched off when nobody plays
		e.Monitoring = Monitoring{Type: "none", PurposeToTurnsoff: true}
	}
	_, err := v.change(ctx, a, "enroll", n.Name, func(c *change) error {
		if len(c.f.Devices) >= maxDevices {
			return fault.Conflict("too_many", "There are %d devices: delete retired ones before adding more", maxDevices).T("error.device.too_many", "n", maxDevices)
		}
		if err := n.apply(e, c.floors()); err != nil {
			return err
		}
		if err := c.setDevice(e, "Enrolled "+e.Name); err != nil {
			return err
		}
		return c.onDiagram(e)
	})
	return v.Snapshot().Device(e.ID), err
}

func (c *change) onDiagram(e *Device) error {
	if slices.Contains(Personal, e.Type) { // They go to «Common devices» until the owner places them
		return nil
	}
	return c.place(e)
}

func (c *change) place(e *Device) error {
	d, there := c.f.Diagrams[Main]
	if !there {
		d = Diagram{ID: Main, Title: "Home network", Nodes: []Node{}, Groups: []Group{}}
	}
	var x, y float64
	for _, n := range d.Nodes { // at the end of the last row
		if n.Y > y || (n.Y == y && n.X >= x) {
			x, y = n.X+nodeWidth, n.Y
		}
	}
	if x > 6*nodeWidth {
		x, y = 0, y+rowHeight
	}
	d.Nodes = append(slices.Clone(d.Nodes), Node{Device: e.ID, X: x, Y: y})
	return c.setDiagram(d, "Added "+e.Name+" to the diagram")
}

// Edit changes a device; revision is the one that was read.
func (v *Inventory) Edit(ctx context.Context, a Actor, id string, revision int, n *New) (*Device, error) {
	_, err := v.change(ctx, a, "edit", v.nameOf(id), func(c *change) error {
		e, err := c.device(id)
		if err != nil {
			return err
		}
		if e.Revision != revision {
			return fault.Conflict("revision", "Someone changed it first: review the current version").T("error.device.revision").Con(map[string]any{"revision": e.Revision})
		}
		if n == nil {
			return nil
		}
		before := archive(e)
		if err := n.apply(e, c.floors()); err != nil {
			return err
		}
		if e.Stage == Approved {
			e.Stage = InUse
		}
		if !n.KeepSecret && otherDestination(before, e) {
			for i := range e.Streams {
				e.Streams[i].Secret = "missing"
			}
		}
		if reflect.DeepEqual(before, e) {
			return nil
		}
		if err := c.setDevice(e, summaryOf(before, e)); err != nil {
			return err
		}
		if before.Stage == Approved && !slices.ContainsFunc(c.f.Diagrams[Main].Nodes, func(n Node) bool { return n.Device == e.ID }) {
			return c.onDiagram(e)
		}
		return nil
	})
	return v.Snapshot().Device(id), err
}

// otherDestination: where the video password would go changed: the IP, the MAC or the stream.
func otherDestination(a, b *Device) bool {
	if len(a.Streams) == 0 {
		return false
	}
	destination := func(e *Device) string {
		type iface struct{ MAC, IP *string }
		var x struct {
			I []iface
			F []Stream
		}
		for _, i := range e.Interfaces {
			x.I = append(x.I, iface{i.MAC, i.ExpectedIP})
		}
		for _, f := range e.Streams {
			f.Secret = ""
			x.F = append(x.F, f)
		}
		j, _ := json.Marshal(x) // also what the pointers point to
		return string(j)
	}
	return destination(a) != destination(b)
}

func summaryOf(a, b *Device) string {
	var q []string
	va, vb := reflect.ValueOf(*a), reflect.ValueOf(*b)
	for _, f := range reflect.VisibleFields(va.Type()) { // the profile's fields too
		if f.Name != "Revision" && !f.Anonymous && !reflect.DeepEqual(va.FieldByIndex(f.Index).Interface(), vb.FieldByIndex(f.Index).Interface()) {
			q = append(q, strings.SplitN(f.Tag.Get("json"), ",", 2)[0])
		}
	}
	return "Changed " + strings.Join(q, ", ") + " of " + b.Name
}

func (v *Inventory) nameOf(id string) string {
	if e := v.Snapshot().Device(id); e != nil {
		return e.Name
	}
	return id
}

// Move changes its location on the floor plan.
func (v *Inventory) Move(ctx context.Context, a Actor, id string, l Location) (*Device, error) {
	return v.modify(ctx, a, id, "location", func(c *change, e *Device) (string, error) {
		if err := l.validate(c.floors()); err != nil {
			return "", err
		}
		e.Location = &l
		return "Moved " + e.Name, nil
	})
}

// RemoveLocation takes it off the floor plan.
func (v *Inventory) RemoveLocation(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "location", func(_ *change, e *Device) (string, error) {
		if e.Location == nil {
			return "", fault.Conflict("no_location", "It isn't on the floor plan").T("error.device.no_location")
		}
		e.Location = nil
		return "Removed " + e.Name + " from the floor plan", nil
	})
}

func (v *Inventory) modify(ctx context.Context, a Actor, id, what string, f func(*change, *Device) (string, error)) (*Device, error) {
	_, err := v.change(ctx, a, what, v.nameOf(id), func(c *change) error {
		e, err := c.device(id)
		if err != nil {
			return err
		}
		summary, err := f(c, e)
		if err != nil {
			return err
		}
		return c.setDevice(e, summary)
	})
	return v.Snapshot().Device(id), err
}

// Retire takes it off maps and monitoring without losing its history.
func (v *Inventory) Retire(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "retirement", func(c *change, e *Device) (string, error) {
		if e.Stage == Retired {
			return "", fault.Conflict("already_retired", "It's already retired").T("error.device.already_retired")
		}
		if err := c.removed(id); err != nil {
			return "", err
		}
		e.PreviousStage, e.Stage = e.Stage, Retired
		return "Retired " + e.Name, nil
	})
}

// Reactivate brings it back to how it was. It fails if its MAC already belongs to another device.
func (v *Inventory) Reactivate(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "reactivate", func(_ *change, e *Device) (string, error) {
		if e.Stage != Retired {
			return "", fault.Conflict("not_retired", "It isn't retired").T("error.device.not_retired")
		}
		e.Stage, e.PreviousStage = e.PreviousStage, ""
		if e.Stage == "" {
			e.Stage = InUse
		}
		return "Reactivated " + e.Name, nil
	})
}

// Delete removes it entirely; confirm must be its exact name.
func (v *Inventory) Delete(ctx context.Context, a Actor, id, confirm string) error {
	_, err := v.change(ctx, a, "delete", v.nameOf(id), func(c *change) error {
		e, err := c.device(id)
		if err != nil {
			return err
		}
		if confirm != e.Name {
			return fault.Conflict("confirmation", "To delete it, type its exact name").T("error.device.confirmation")
		}
		return c.deleteDevice(id, "Deleted "+e.Name)
	})
	return err
}

func (c *change) removeDiagrams(id, name string) error {
	for _, d := range c.f.Diagrams {
		n := slices.DeleteFunc(slices.Clone(d.Nodes), func(n Node) bool { return n.Device == id })
		if len(n) != len(d.Nodes) {
			d.Nodes = n
			if err := c.setDiagram(d, "Removed "+name+" from the diagram"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Seen is what is known about a MAC that is on the network.
type Seen struct{ MAC, IP, Where, Vendor, Name string } // Name: the suggested one (0.1); empty, the usual one

// Approve marks MACs that have been seen as known, without giving them their own name yet.
func (v *Inventory) Approve(ctx context.Context, a Actor, macs []string, seen func(string) (Seen, bool)) error {
	if len(macs) == 0 || len(macs) > MaxApprove {
		return fault.Invalid("macs", "Between 1 and %d devices", MaxApprove).T("error.device.approve", "n", MaxApprove)
	}
	_, err := v.change(ctx, a, "approve", strings.Join(macs, ", "), func(c *change) error {
		if len(c.f.Devices)+len(macs) > maxDevices {
			return fault.Conflict("too_many", "That would exceed the limit of %d devices", maxDevices).T("error.device.would_exceed", "n", maxDevices)
		}
		for _, m := range macs {
			if !reading.ValidMAC(m) {
				return fault.Invalid("macs", "Invalid MAC: %s", m).T("error.device.invalid_mac_which", "mac", m)
			}
			x, there := seen(m)
			if !there {
				return fault.Conflict("not_seen", "%s hasn't been seen on the network", m).T("error.device.not_seen", "mac", m)
			}
			name := m
			if x.Name != "" {
				name = string([]rune(x.Name)[:min(60, len([]rune(x.Name)))])
			} else if x.Vendor != "" {
				name = string([]rune(x.Vendor)[:min(22, len([]rune(x.Vendor)))]) + " " + m
			}
			e := &Device{ID: ids.New(), Name: name, Type: "other", Icon: "other", Stage: Approved, Monitoring: Monitoring{Type: "none"},
				Interfaces: []Interface{{ID: ids.New(), MAC: &m, IPMode: "dhcp"}}}
			if err := c.setDevice(e, "Approved "+m); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// CanReplace validates and returns the old device and, if the new MAC was already approved, its device.
func (f *Snapshot) CanReplace(old, mac string) (*Device, *Device, error) {
	e := f.byID[old]
	if e == nil {
		return nil, nil, fault.Invalid("old", "That device doesn't exist").T("error.device.not_found")
	}
	if e.Stage != InUse {
		return nil, nil, fault.Conflict("not_in_use", "Only a device in use can be replaced").T("error.device.not_in_use")
	}
	if !reading.ValidMAC(mac) {
		return nil, nil, fault.Invalid("mac", "Invalid MAC").T("error.device.invalid_mac")
	}
	n := f.byMAC[mac]
	if n == e {
		return nil, nil, fault.Conflict("same", "That MAC belongs to the same device").T("error.device.same")
	}
	if n != nil && n.Stage != Approved {
		return nil, nil, fault.Conflict("duplicate_mac", "MAC %s already belongs to “%s”", mac, n.Name).T("error.device.duplicate_mac", "mac", mac, "from", n.Name)
	}
	return e, n, nil
}

// Replace: the new one inherits name, location, role, monitoring, links and its place in the diagrams; the old one is retired.
func (v *Inventory) Replace(ctx context.Context, a Actor, old, mac string, seen func(string) (Seen, bool)) (*Device, error) {
	newer := ids.New()
	_, err := v.change(ctx, a, "replacement", v.nameOf(old), func(c *change) error {
		e, approved, err := c.f.CanReplace(old, mac)
		if err != nil {
			return err
		}
		if _, there := seen(mac); !there {
			return fault.Invalid("mac", "%s hasn't been seen on the network", mac).T("error.device.not_seen", "mac", mac)
		}
		iface := Interface{ID: ids.New(), MAC: &mac, IPMode: "dhcp"}
		if approved != nil {
			newer, iface = approved.ID, approved.Interfaces[0]
		}
		for _, i := range e.Interfaces { // the IP it must have is inherited: the steps say so, to be done by hand
			if i.ExpectedIP != nil {
				iface.IPMode, iface.ExpectedIP = i.IPMode, i.ExpectedIP
				break
			}
		}
		n := archive(e)
		n.ID, n.Interfaces, n.ToReplaces, n.Model = newer, []Interface{iface}, &e.ID, ""
		n.Token = Token{Labels: e.Token.archive().Labels} // the rest belongs to the hardware and stays with the old one
		for i := range n.Streams {
			n.Streams[i].Secret = "missing" // the password belonged to the previous hardware
		}
		r := archive(e)
		r.PreviousStage, r.Stage = r.Stage, Retired
		r.Name = string([]rune(strings.TrimSuffix(r.Name, " (anterior)"))[:min(29, len([]rune(strings.TrimSuffix(r.Name, " (anterior)"))))]) + " (anterior)"
		if err := c.setDevice(r, "Retired "+e.Name+" on replacement"); err != nil {
			return err
		}
		if err := c.setDevice(n, "Replaced "+e.Name); err != nil {
			return err
		}
		for _, x := range slices.Clone(c.f.Links) {
			y := x
			if y.A.Device == old {
				y.A.Device = newer
			}
			if y.B.Device == old {
				y.B.Device = newer
			}
			if y != x && y.A.Device != y.B.Device {
				if err := c.setLink(y, "Moved a link to "+n.Name); err != nil {
					return err
				}
			}
		}
		for _, d := range c.f.Diagrams {
			nodes := slices.DeleteFunc(slices.Clone(d.Nodes), func(x Node) bool { return x.Device == newer })
			change := len(nodes) != len(d.Nodes)
			for i := range nodes {
				if nodes[i].Device == old {
					nodes[i].Device, change = newer, true
				}
			}
			if change {
				d.Nodes = nodes
				if err := c.setDiagram(d, "Put the new "+n.Name+" in its place"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return v.Snapshot().Device(newer), err
}

// SetSecret records whether the password of its streams is stored (the collector stores it, not the core).
func (v *Inventory) SetSecret(ctx context.Context, a Actor, id string) error {
	_, err := v.modify(ctx, a, id, "camera password", func(_ *change, e *Device) (string, error) {
		for i := range e.Streams {
			e.Streams[i].Secret = "set"
		}
		return "Set the password of " + e.Name, nil
	})
	return err
}

func (c *change) validateLink(x Link) error {
	if !slices.Contains([]string{"cable", "wifi", "logical"}, x.Type) {
		return fault.Invalid("type", "Unknown link type").T("error.link.type")
	}
	if x.A.Device == x.B.Device {
		return fault.Invalid("link", "A link connects two different devices").T("error.link.different")
	}
	for _, p := range []End{x.A, x.B} {
		if e := c.f.byID[p.Device]; e == nil || e.Stage == Retired {
			return fault.Invalid("link", "One end doesn't exist or is retired").T("error.link.end")
		}
		if p.Port != nil {
			if t, err := text("port", *p.Port, 32, true); err != nil || t != *p.Port {
				return fault.Invalid("port", "Invalid port").T("error.link.port")
			}
		}
	}
	for _, o := range c.f.Links {
		if o.ID != x.ID && (same(o.A, x.A) && same(o.B, x.B) || same(o.A, x.B) && same(o.B, x.A)) {
			return fault.Conflict("duplicate_link", "That link already exists").T("error.link.repeated")
		}
	}
	return nil
}

func same(a, b End) bool { return a.Device == b.Device && ptrSame(a.Port, b.Port) }

// CreateLink adds a link by hand.
func (v *Inventory) CreateLink(ctx context.Context, a Actor, x Link) (Link, error) {
	x.ID, x.Origin = ids.New(), "manual"
	_, err := v.change(ctx, a, "link", x.ID, func(c *change) error {
		if err := c.validateLink(x); err != nil {
			return err
		}
		return c.setLink(x, "Linked "+c.f.byID[x.A.Device].Name+" with "+c.f.byID[x.B.Device].Name)
	})
	return x, err
}

// EditLink changes one made by hand.
func (v *Inventory) EditLink(ctx context.Context, a Actor, id string, x Link) (Link, error) {
	x.ID, x.Origin = id, "manual"
	_, err := v.change(ctx, a, "link", id, func(c *change) error {
		i := slices.IndexFunc(c.f.Links, func(o Link) bool { return o.ID == id })
		if i < 0 {
			return fault.NotFound("That link doesn't exist").T("error.link.not_found")
		}
		if err := c.validateLink(x); err != nil {
			return err
		}
		if reflect.DeepEqual(c.f.Links[i], x) {
			return nil
		}
		return c.setLink(x, "Changed a link of "+c.f.byID[x.A.Device].Name)
	})
	return x, err
}

// DeleteLink removes one made by hand.
func (v *Inventory) DeleteLink(ctx context.Context, a Actor, id string) error {
	_, err := v.change(ctx, a, "link", id, func(c *change) error { return c.deleteLink(id, "Removed a link") })
	return err
}

var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// SaveDiagram replaces nodes and groups. If someone saved first, 409 with the current version: whoever saved first wins.
func (v *Inventory) SaveDiagram(ctx context.Context, a Actor, id string, revision int, nodes []Node, groups []Group) (Diagram, error) {
	_, err := v.change(ctx, a, "diagram", id, func(c *change) error {
		d, there := c.f.Diagrams[id]
		if !there {
			return fault.NotFound("That diagram doesn't exist").T("error.diagram.not_found")
		}
		if d.Revision != revision {
			return fault.Conflict("revision", "Someone saved it first: review the differences").T("error.diagram.revision").Con(map[string]any{"current": d})
		}
		fromGroup := map[string]bool{}
		if len(groups) > maxGroups {
			return fault.Invalid("groups", "Up to %d groups", maxGroups).T("error.diagram.groups", "n", maxGroups)
		}
		for _, g := range groups {
			if _, err := text("title", g.Title, 60, false); err != nil {
				return err
			}
			if !color.MatchString(g.Color) || !ids.Valid(g.ID) || fromGroup[g.ID] || !finite(g.X, g.Y, g.Width, g.Height) || g.Width < 0 || g.Height < 0 {
				return fault.Invalid("groups", "Invalid or duplicate group").T("error.diagram.group")
			}
			fromGroup[g.ID] = true
		}
		ya := map[string]bool{}
		for _, n := range nodes {
			e := c.f.byID[n.Device]
			if e == nil || e.Stage == Retired || ya[n.Device] || !finite(n.X, n.Y) || (n.Group != nil && !fromGroup[*n.Group]) {
				return fault.Invalid("nodes", "Invalid or duplicate node, or one from a retired device").T("error.diagram.node")
			}
			ya[n.Device] = true
		}
		for _, n := range d.Nodes { // retired ones are not shown, but keep their place in case they are reactivated
			if e := c.f.byID[n.Device]; e != nil && e.Stage == Retired {
				if n.Group != nil && !fromGroup[*n.Group] {
					n.Group = nil
				}
				nodes = append(nodes, n)
			}
		}
		if reflect.DeepEqual(d.Nodes, nodes) && reflect.DeepEqual(d.Groups, groups) {
			return nil
		}
		d.Nodes, d.Groups = nodes, groups
		return c.setDiagram(d, "Arranged the diagram")
	})
	return v.Snapshot().Diagrams[id], err
}

func finite(v ...float64) bool {
	for _, x := range v {
		if !(x > -1e6 && x < 1e6) {
			return false
		}
	}
	return true
}

// Visible returns the nodes of devices that are not retired.
func (f *Snapshot) Visible(d Diagram) []Node {
	r := []Node{}
	for _, n := range d.Nodes {
		if e := f.byID[n.Device]; e != nil && e.Stage != Retired {
			r = append(r, n)
		}
	}
	return r
}

// Enroll returns when a device was enrolled: its first revision. Zero if it has none.
func (v *Inventory) Enroll(ctx context.Context, id string) (time.Time, error) {
	var n sql.NullInt64
	err := v.b.Reads().QueryRowContext(ctx, "SELECT MIN(at) FROM revisions WHERE object = 'device' AND object_id = ?", id).Scan(&n)
	if !n.Valid {
		return time.Time{}, err
	}
	return time.Unix(n.Int64, 0).UTC(), err
}
