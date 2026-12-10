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

// Foto es el inventario en un instante. No se modifica: quien la tenga la lee sin candados.
type Snapshot struct {
	Devices  []*Device // por nombre
	Links    []Link
	Diagrams map[string]Diagram
	Floors   []Floor
	Network  Network
	byID     map[string]*Device
	byMAC    map[string]*Device // solo no retirados
	byAP     map[string]*Device
}

// Equipo por id; nulo si no existe.
func (f *Snapshot) Device(id string) *Device { return f.byID[id] }

// DeMAC devuelve el equipo vigente con esa MAC; nulo si no hay.
func (f *Snapshot) FromMAC(mac string) *Device { return f.byMAC[mac] }

// Esperada es la IP que debe tener esa MAC; vacía si no se sabe.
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

// DeCasa: una IP que puede ser la de un aparato. Fuera de la red de la casa solo vale la que alguien puso en una ficha.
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

// DeAP devuelve el equipo que es ese AP.
func (f *Snapshot) FromAP(name string) *Device { return f.byAP[strings.ToLower(name)] }

// DeTipo devuelve el primer equipo vigente de un tipo.
func (f *Snapshot) FromType(typ string) *Device {
	for _, e := range f.Devices {
		if e.Type == typ && e.Stage != Retired {
			return e
		}
	}
	return nil
}

// Nombre de una MAC; vacío si no está en el inventario o solo está aprobada.
func (f *Snapshot) Name(mac string) string {
	if e := f.byMAC[mac]; e != nil && e.Stage != Approved {
		return e.Name
	}
	return ""
}

// Vigentes son los no retirados.
func (f *Snapshot) Current() (r []*Device) {
	for _, e := range f.Devices {
		if e.Stage != Retired {
			r = append(r, e)
		}
	}
	return r
}

// Presencia son los equipos que se siguen.
func (f *Snapshot) Presence() (r []*Device) {
	for _, e := range f.Current() {
		if e.NetworkRole.Presence && len(e.MACs()) > 0 {
			r = append(r, e)
		}
	}
	return r
}

// Fijos: MAC → equipo con lugar conocido que no se mueve (calibra distancias, delata cortes de luz).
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

// PisoDeAP dice en qué piso está un AP.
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
			e.Token = Token{} // una dañada no deja sin inventario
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
	deviceColumns    = "id, nombre, tipo, icono, modelo, dueno, notas, etapa, COALESCE(etapa_previa, ''), lugar, vigilancia, rol_red, flujos, reemplaza_a, revision"
	interfaceColumns = "equipo, id, mac, modo_ip, ip_esperada"
	linkColumns      = "id, a, a_puerto, b, b_puerto, tipo, origen"
	diagramColumns   = "id, titulo, revision, nodos, grupos"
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
