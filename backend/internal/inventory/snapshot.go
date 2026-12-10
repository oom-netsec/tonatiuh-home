package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/reading"
)

// Snapshot is the inventory at one instant. It is never modified: whoever holds it reads it without locks.
type Snapshot struct {
	Devices  []*Device // by name
	Links    []Link
	Diagrams map[string]Diagram
	Floors   []Floor
	Network  Network
	byID     map[string]*Device
	byMAC    map[string]*Device // only devices not retired
	byAP     map[string]*Device
}

// Device returns the device with that id; nil if there is none.
func (f *Snapshot) Device(id string) *Device { return f.byID[id] }

// FromMAC returns the current device with that MAC; nil if there is none.
func (f *Snapshot) FromMAC(mac string) *Device { return f.byMAC[mac] }

// Expected is the IP that MAC should have; empty if unknown.
func (f *Snapshot) Expected(mac string) string {
	if e := f.byMAC[mac]; e != nil {
		for _, i := range e.Interfaces {
			if i.MAC != nil && *i.MAC == mac && i.ExpectedIP != nil {
				return *i.ExpectedIP
			}
		}
	}
	return ""
}

// FromHome: an IP that can belong to a device. Outside the home network only an IP someone wrote in a device's record counts.
func (f *Snapshot) FromHome(ip string) bool {
	if !reading.DeviceIP(ip) {
		return false
	}
	network, err := netip.ParsePrefix(f.Network.Prefix)
	if err != nil || network.Contains(netip.MustParseAddr(ip)) {
		return true
	}
	for _, e := range f.Devices {
		for _, i := range e.Interfaces {
			if i.ExpectedIP != nil && *i.ExpectedIP == ip {
				return true
			}
		}
	}
	return false
}

// FromAP returns the device that is that AP.
func (f *Snapshot) FromAP(name string) *Device { return f.byAP[strings.ToLower(name)] }

// FromType returns the first current device of a type.
func (f *Snapshot) FromType(typ string) *Device {
	for _, e := range f.Devices {
		if e.Type == typ && e.Stage != Retired {
			return e
		}
	}
	return nil
}

// Name of a MAC; empty if it is not in the inventory or is only approved.
func (f *Snapshot) Name(mac string) string {
	if e := f.byMAC[mac]; e != nil && e.Stage != Approved {
		return e.Name
	}
	return ""
}

// Current returns the devices that are not retired.
func (f *Snapshot) Current() (r []*Device) {
	for _, e := range f.Devices {
		if e.Stage != Retired {
			r = append(r, e)
		}
	}
	return r
}

// Presence returns the devices that are tracked.
func (f *Snapshot) Presence() (r []*Device) {
	for _, e := range f.Current() {
		if e.NetworkRole.Presence && len(e.MACs()) > 0 {
			r = append(r, e)
		}
	}
	return r
}

// Fixed: MAC → device with a known location that does not move (calibrates distances, reveals power cuts).
func (f *Snapshot) Fixed() map[string]*Device {
	r := map[string]*Device{}
	for _, e := range f.Current() {
		if e.Location != nil && e.NetworkRole.FixedPoint {
			for _, m := range e.MACs() {
				r[m] = e
			}
		}
	}
	return r
}

// APFloor says which floor an AP is on.
func (f *Snapshot) APFloor(ap string) *string {
	if e := f.FromAP(ap); e != nil && e.Location != nil {
		return &e.Location.Floor
	}
	return nil
}

func (f *Snapshot) index() {
	slices.SortFunc(f.Devices, func(a, b *Device) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})
	f.byID, f.byMAC, f.byAP = map[string]*Device{}, map[string]*Device{}, map[string]*Device{}
	for _, e := range f.Devices {
		f.byID[e.ID] = e
		if e.Stage == Retired {
			continue
		}
		for _, m := range e.MACs() {
			f.byMAC[m] = e
		}
		if e.NetworkRole.AP != nil {
			f.byAP[strings.ToLower(*e.NetworkRole.AP)] = e
		}
	}
}

func walk(ctx context.Context, c db.Querier, f func(*sql.Rows) error, q string, a ...any) error {
	rows, err := c.QueryContext(ctx, q, a...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readSnapshot(ctx context.Context, c db.Querier) (*Snapshot, error) {
	f := &Snapshot{Diagrams: map[string]Diagram{}, Devices: []*Device{}, Links: []Link{}, Floors: []Floor{}}
	byID := map[string]*Device{}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		e, err := scanDevice(r)
		f.Devices = append(f.Devices, e)
		byID[e.ID] = e
		return err
	}, "SELECT "+deviceColumns+" FROM devices"); err != nil {
		return nil, err
	}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		var k, j string
		if err := r.Scan(&k, &j); err != nil {
			return err
		}
		if e := byID[strings.TrimPrefix(k, tokenKey)]; e != nil && json.Unmarshal([]byte(j), &e.Token) != nil {
			e.Token = Token{} // a damaged one does not leave us without an inventory
		}
		return nil
	}, "SELECT key, value FROM settings WHERE substr(key, 1, ?) = ?", len(tokenKey), tokenKey); err != nil {
		return nil, err
	}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		eq, i, err := scanInterface(r)
		if e := byID[eq]; e != nil {
			e.Interfaces = append(e.Interfaces, i)
		}
		return err
	}, "SELECT "+interfaceColumns+" FROM interfaces ORDER BY device, position"); err != nil {
		return nil, err
	}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		x, err := scanLink(r)
		f.Links = append(f.Links, x)
		return err
	}, "SELECT "+linkColumns+" FROM links ORDER BY id"); err != nil {
		return nil, err
	}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		d, err := scanDiagram(r)
		f.Diagrams[d.ID] = d
		return err
	}, "SELECT "+diagramColumns+" FROM diagrams"); err != nil {
		return nil, err
	}
	if err := walk(ctx, c, func(r *sql.Rows) error {
		var p Floor
		var walls, rooms, drawing string
		var background sql.NullString
		if err := r.Scan(&p.ID, &p.Title, &p.HeightCm, &walls, &rooms, &drawing, &p.WidthCm, &p.BackgroundCm, &background); err != nil {
			return err
		}
		f.Floors = append(f.Floors, p)
		u := &f.Floors[len(f.Floors)-1]
		err := errors.Join(json.Unmarshal([]byte(walls), &u.Walls), json.Unmarshal([]byte(rooms), &u.Rooms), json.Unmarshal([]byte(drawing), &u.Drawing))
		if background.Valid {
			u.Background = &Background{}
			err = errors.Join(err, json.Unmarshal([]byte(background.String), u.Background))
		}
		return err
	}, "SELECT id, title, height_cm, wall_segments, rooms, drawing, width_cm, depth_cm, background FROM floors ORDER BY position"); err != nil {
		return nil, err
	}
	var network string
	err := c.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'network'").Scan(&network)
	if err == nil {
		err = json.Unmarshal([]byte(network), &f.Network)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	f.index()
	return f, nil
}

type scannable interface{ Scan(...any) error }

const (
	deviceColumns    = "id, name, type, icon, model, owner, notes, stage, COALESCE(previous_stage, ''), location, monitoring, network_role, streams, replaces, revision"
	interfaceColumns = "device, id, mac, ip_mode, expected_ip"
	linkColumns      = "id, a, a_port, b, b_port, type, origin"
	diagramColumns   = "id, title, revision, nodes, groups"
)

func scanDevice(r scannable) (*Device, error) {
	e := &Device{Interfaces: []Interface{}}
	var location sql.NullString
	var watch, role, streams string
	if err := r.Scan(&e.ID, &e.Name, &e.Type, &e.Icon, &e.Model, &e.Owner, &e.Notes, &e.Stage, &e.PreviousStage, &location, &watch, &role, &streams, &e.ToReplaces, &e.Revision); err != nil {
		return e, err
	}
	var err error
	if location.Valid {
		err = json.Unmarshal([]byte(location.String), &e.Location)
	}
	return e, errors.Join(err, json.Unmarshal([]byte(watch), &e.Monitoring), json.Unmarshal([]byte(role), &e.NetworkRole), json.Unmarshal([]byte(streams), &e.Streams))
}

func scanInterface(r scannable) (device string, i Interface, err error) {
	err = r.Scan(&device, &i.ID, &i.MAC, &i.IPMode, &i.ExpectedIP)
	return device, i, err
}

func scanLink(r scannable) (x Link, err error) {
	err = r.Scan(&x.ID, &x.A.Device, &x.A.Port, &x.B.Device, &x.B.Port, &x.Type, &x.Origin)
	return x, err
}

func scanDiagram(r scannable) (d Diagram, err error) {
	var nodes, groups string
	if err := r.Scan(&d.ID, &d.Title, &d.Revision, &nodes, &groups); err != nil {
		return d, err
	}
	return d, errors.Join(json.Unmarshal([]byte(nodes), &d.Nodes), json.Unmarshal([]byte(groups), &d.Groups))
}
