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

// Crear da de alta un equipo y lo pone en el diagrama principal.
func (v *Inventory) Create(ctx context.Context, a Actor, n New) (*Device, error) {
	e := &Device{ID: ids.New(), Stage: InUse, Interfaces: []Interface{}, Streams: []Stream{}, Monitoring: Monitoring{Type: "ping"}}
	if n.Type == "consola" { // se apaga cuando no se juega
		e.Monitoring = Monitoring{Type: "ninguna", PurposeToTurnsoff: true}
	}
	_, err := v.change(ctx, a, "alta", n.Name, func(c *change) error {
		if len(c.f.Devices) >= maxDevices {
			return fault.Conflict("demasiados", "Hay %d equipos: borra retirados antes de agregar", maxDevices).T("error.equipo.demasiados", "n", maxDevices)
		}
		if err := n.apply(e, c.floors()); err != nil {
			return err
		}
		if err := c.setDevice(e, "Alta de "+e.Name); err != nil {
			return err
		}
		return c.onDiagram(e)
	})
	return v.Snapshot().Device(e.ID), err
}

func (c *change) onDiagram(e *Device) error {
	if slices.Contains(Personal, e.Type) { // Van a «Dispositivos comunes» hasta que el dueño los ponga
		return nil
	}
	return c.place(e)
}

func (c *change) place(e *Device) error {
	d, there := c.f.Diagrams[Main]
	if !there {
		d = Diagram{ID: Main, Title: "Red de la casa", Nodes: []Node{}, Groups: []Group{}}
	}
	var x, and float64
	for _, n := range d.Nodes { // al final de la última fila
		if n.And > and || (n.And == and && n.X >= x) {
			x, and = n.X+nodeWidth, n.And
		}
	}
	if x > 6*nodeWidth {
		x, and = 0, and+rowHeight
	}
	d.Nodes = append(slices.Clone(d.Nodes), Node{Device: e.ID, X: x, And: and})
	return c.setDiagram(d, "Agregó "+e.Name+" al diagrama")
}

// Editar cambia un equipo; revision es la que se leyó.
func (v *Inventory) Edit(ctx context.Context, a Actor, id string, revision int, n *New) (*Device, error) {
	_, err := v.change(ctx, a, "edición", v.nameOf(id), func(c *change) error {
		e, err := c.device(id)
		if err != nil {
			return err
		}
		if e.Revision != revision {
			return fault.Conflict("revision", "Alguien lo cambió antes: revisa la versión actual").T("error.equipo.revision").With(map[string]any{"revision": e.Revision})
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
				e.Streams[i].Secret = "falta"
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

// otroDestino: cambió a dónde iría la contraseña de video: la IP, la MAC o el flujo.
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
		j, _ := json.Marshal(x) // también lo que apuntan los punteros
		return string(j)
	}
	return destination(a) != destination(b)
}

func summaryOf(a, b *Device) string {
	var q []string
	goes, vb := reflect.ValueOf(*a), reflect.ValueOf(*b)
	for _, f := range reflect.VisibleFields(goes.Type()) { // también los de la ficha
		if f.Name != "Revision" && !f.Anonymous && !reflect.DeepEqual(goes.FieldByIndex(f.Index).Interface(), vb.FieldByIndex(f.Index).Interface()) {
			q = append(q, strings.SplitN(f.Tag.Get("json"), ",", 2)[0])
		}
	}
	return "Cambió " + strings.Join(q, ", ") + " de " + b.Name
}

func (v *Inventory) nameOf(id string) string {
	if e := v.Snapshot().Device(id); e != nil {
		return e.Name
	}
	return id
}

// Mover cambia su lugar en el plano.
func (v *Inventory) Move(ctx context.Context, a Actor, id string, l Location) (*Device, error) {
	return v.modify(ctx, a, id, "lugar", func(c *change, e *Device) (string, error) {
		if err := l.validate(c.floors()); err != nil {
			return "", err
		}
		e.Location = &l
		return "Movió " + e.Name, nil
	})
}

// QuitarLugar lo saca del plano.
func (v *Inventory) RemoveLocation(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "lugar", func(_ *change, e *Device) (string, error) {
		if e.Location == nil {
			return "", fault.Conflict("sin_lugar", "No está en el plano").T("error.equipo.sin_lugar")
		}
		e.Location = nil
		return "Quitó " + e.Name + " del plano", nil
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

// Retirar lo saca de mapas y vigilancia sin perder su historial.
func (v *Inventory) Retire(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "retiro", func(c *change, e *Device) (string, error) {
		if e.Stage == Retired {
			return "", fault.Conflict("ya_retirado", "Ya estaba retirado").T("error.equipo.ya_retirado")
		}
		if err := c.removed(id); err != nil {
			return "", err
		}
		e.PreviousStage, e.Stage = e.Stage, Retired
		return "Retiró " + e.Name, nil
	})
}

// Reactivar lo regresa a como estaba. Falla si su MAC ya es de otro.
func (v *Inventory) Reactivate(ctx context.Context, a Actor, id string) (*Device, error) {
	return v.modify(ctx, a, id, "reactivación", func(_ *change, e *Device) (string, error) {
		if e.Stage != Retired {
			return "", fault.Conflict("no_retirado", "No está retirado").T("error.equipo.no_retirado")
		}
		e.Stage, e.PreviousStage = e.PreviousStage, ""
		if e.Stage == "" {
			e.Stage = InUse
		}
		return "Reactivó " + e.Name, nil
	})
}

// Borrar lo quita del todo; confirmo debe ser su nombre exacto.
func (v *Inventory) Delete(ctx context.Context, a Actor, id, confirm string) error {
	_, err := v.change(ctx, a, "borrado", v.nameOf(id), func(c *change) error {
		e, err := c.device(id)
		if err != nil {
			return err
		}
		if confirm != e.Name {
			return fault.Conflict("confirmacion", "Para borrarlo escribe su nombre exacto").T("error.equipo.confirmacion")
		}
		return c.deleteDevice(id, "Borró "+e.Name)
	})
	return err
}

func (c *change) removeDiagrams(id, name string) error {
	for _, d := range c.f.Diagrams {
		n := slices.DeleteFunc(slices.Clone(d.Nodes), func(n Node) bool { return n.Device == id })
		if len(n) != len(d.Nodes) {
			d.Nodes = n
			if err := c.setDiagram(d, "Quitó "+name+" del diagrama"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Visto es lo que se sabe de una MAC que anda en la red.
type Seen struct{ MAC, IP, Where, Vendor, Name string } // Nombre: el sugerido (0.1); vacío, el de siempre

// Aprobar marca como conocidas MAC que se han visto, sin darles nombre propio todavía.
func (v *Inventory) Approve(ctx context.Context, a Actor, macs []string, seen func(string) (Seen, bool)) error {
	if len(macs) == 0 || len(macs) > MaxApprove {
		return fault.Invalid("macs", "De 1 a %d equipos", MaxApprove).T("error.equipo.aprobar", "n", MaxApprove)
	}
	_, err := v.change(ctx, a, "aprobación", strings.Join(macs, ", "), func(c *change) error {
		if len(c.f.Devices)+len(macs) > maxDevices {
			return fault.Conflict("demasiados", "Pasaría de %d equipos", maxDevices).T("error.equipo.pasaria", "n", maxDevices)
		}
		for _, m := range macs {
			if !reading.ValidMAC(m) {
				return fault.Invalid("macs", "MAC inválida: %s", m).T("error.equipo.mac_invalida_cual", "mac", m)
			}
			x, there := seen(m)
			if !there {
				return fault.Conflict("no_visto", "%s no se ha visto en la red", m).T("error.equipo.no_visto", "mac", m)
			}
			name := m
			if x.Name != "" {
				name = string([]rune(x.Name)[:min(60, len([]rune(x.Name)))])
			} else if x.Vendor != "" {
				name = string([]rune(x.Vendor)[:min(22, len([]rune(x.Vendor)))]) + " " + m
			}
			e := &Device{ID: ids.New(), Name: name, Type: "otro", Icon: "otro", Stage: Approved, Monitoring: Monitoring{Type: "ninguna"},
				Interfaces: []Interface{{ID: ids.New(), MAC: &m, IPMode: "dhcp"}}}
			if err := c.setDevice(e, "Aprobó "+m); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// PuedeReemplazar valida y devuelve el equipo viejo y, si la MAC nueva ya estaba aprobada, su equipo.
func (f *Snapshot) CanReplace(old, mac string) (*Device, *Device, error) {
	e := f.byID[old]
	if e == nil {
		return nil, nil, fault.Invalid("viejo", "Ese equipo no existe").T("error.equipo.no_existe")
	}
	if e.Stage != InUse {
		return nil, nil, fault.Conflict("no_en_uso", "Solo se reemplaza un equipo en uso").T("error.equipo.no_en_uso")
	}
	if !reading.ValidMAC(mac) {
		return nil, nil, fault.Invalid("mac", "MAC inválida").T("error.equipo.mac_invalida")
	}
	n := f.byMAC[mac]
	if n == e {
		return nil, nil, fault.Conflict("mismo", "Esa MAC es la del mismo equipo").T("error.equipo.mismo")
	}
	if n != nil && n.Stage != Approved {
		return nil, nil, fault.Conflict("mac_repetida", "La MAC %s ya es de «%s»", mac, n.Name).T("error.equipo.mac_repetida", "mac", mac, "de", n.Name)
	}
	return e, n, nil
}

// Reemplazar: el nuevo hereda nombre, lugar, papel, vigilancia, enlaces y su sitio en los diagramas; el viejo queda retirado.
func (v *Inventory) Replace(ctx context.Context, a Actor, old, mac string, seen func(string) (Seen, bool)) (*Device, error) {
	newer := ids.New()
	_, err := v.change(ctx, a, "reemplazo", v.nameOf(old), func(c *change) error {
		e, approved, err := c.f.CanReplace(old, mac)
		if err != nil {
			return err
		}
		if _, there := seen(mac); !there {
			return fault.Invalid("mac", "%s no se ha visto en la red", mac).T("error.equipo.no_visto", "mac", mac)
		}
		iface := Interface{ID: ids.New(), MAC: &mac, IPMode: "dhcp"}
		if approved != nil {
			newer, iface = approved.ID, approved.Interfaces[0]
		}
		for _, i := range e.Interfaces { // la IP que debe tener se hereda: se avisa a mano en los pasos
			if i.ExpectedIP != nil {
				iface.IPMode, iface.ExpectedIP = i.IPMode, i.ExpectedIP
				break
			}
		}
		n := archive(e)
		n.ID, n.Interfaces, n.ToReplaces, n.Model = newer, []Interface{iface}, &e.ID, ""
		n.Token = Token{Labels: e.Token.archive().Labels} // lo demás es del aparato y se queda con el viejo
		for i := range n.Streams {
			n.Streams[i].Secret = "falta" // la contraseña era del aparato anterior
		}
		r := archive(e)
		r.PreviousStage, r.Stage = r.Stage, Retired
		r.Name = string([]rune(strings.TrimSuffix(r.Name, " (anterior)"))[:min(29, len([]rune(strings.TrimSuffix(r.Name, " (anterior)"))))]) + " (anterior)"
		if err := c.setDevice(r, "Retiró "+e.Name+" por reemplazo"); err != nil {
			return err
		}
		if err := c.setDevice(n, "Reemplazó "+e.Name); err != nil {
			return err
		}
		for _, x := range slices.Clone(c.f.Links) {
			and := x
			if and.A.Device == old {
				and.A.Device = newer
			}
			if and.B.Device == old {
				and.B.Device = newer
			}
			if and != x && and.A.Device != and.B.Device {
				if err := c.setLink(and, "Pasó un enlace a "+n.Name); err != nil {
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
				if err := c.setDiagram(d, "Puso el nuevo "+n.Name+" en su lugar"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return v.Snapshot().Device(newer), err
}

// PonerSecreto anota si la contraseña de sus flujos está guardada (la guarda el recolector, no el núcleo).
func (v *Inventory) SetSecret(ctx context.Context, a Actor, id string) error {
	_, err := v.modify(ctx, a, id, "contraseña de cámara", func(_ *change, e *Device) (string, error) {
		for i := range e.Streams {
			e.Streams[i].Secret = "puesto"
		}
		return "Puso la contraseña de " + e.Name, nil
	})
	return err
}

func (c *change) validateLink(x Link) error {
	if !slices.Contains([]string{"cable", "wifi", "logico"}, x.Type) {
		return fault.Invalid("tipo", "Tipo de enlace desconocido").T("error.enlace.tipo")
	}
	if x.A.Device == x.B.Device {
		return fault.Invalid("enlace", "Un enlace une dos equipos distintos").T("error.enlace.distintos")
	}
	for _, p := range []End{x.A, x.B} {
		if e := c.f.byID[p.Device]; e == nil || e.Stage == Retired {
			return fault.Invalid("enlace", "Un extremo no existe o está retirado").T("error.enlace.extremo")
		}
		if p.Port != nil {
			if t, err := text("puerto", *p.Port, 32, true); err != nil || t != *p.Port {
				return fault.Invalid("puerto", "Puerto inválido").T("error.enlace.puerto")
			}
		}
	}
	for _, or := range c.f.Links {
		if or.ID != x.ID && (same(or.A, x.A) && same(or.B, x.B) || same(or.A, x.B) && same(or.B, x.A)) {
			return fault.Conflict("enlace_repetido", "Ese enlace ya existe").T("error.enlace.repetido")
		}
	}
	return nil
}

func same(a, b End) bool { return a.Device == b.Device && ptrSame(a.Port, b.Port) }

// CrearEnlace agrega un enlace a mano.
func (v *Inventory) CreateLink(ctx context.Context, a Actor, x Link) (Link, error) {
	x.ID, x.Origin = ids.New(), "manual"
	_, err := v.change(ctx, a, "enlace", x.ID, func(c *change) error {
		if err := c.validateLink(x); err != nil {
			return err
		}
		return c.setLink(x, "Enlazó "+c.f.byID[x.A.Device].Name+" con "+c.f.byID[x.B.Device].Name)
	})
	return x, err
}

// EditarEnlace cambia uno hecho a mano.
func (v *Inventory) EditLink(ctx context.Context, a Actor, id string, x Link) (Link, error) {
	x.ID, x.Origin = id, "manual"
	_, err := v.change(ctx, a, "enlace", id, func(c *change) error {
		i := slices.IndexFunc(c.f.Links, func(or Link) bool { return or.ID == id })
		if i < 0 {
			return fault.NotFound("Ese enlace no existe").T("error.enlace.no_existe")
		}
		if err := c.validateLink(x); err != nil {
			return err
		}
		if reflect.DeepEqual(c.f.Links[i], x) {
			return nil
		}
		return c.setLink(x, "Cambió un enlace de "+c.f.byID[x.A.Device].Name)
	})
	return x, err
}

// BorrarEnlace quita uno hecho a mano.
func (v *Inventory) DeleteLink(ctx context.Context, a Actor, id string) error {
	_, err := v.change(ctx, a, "enlace", id, func(c *change) error { return c.deleteLink(id, "Quitó un enlace") })
	return err
}

var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// GuardarDiagrama reemplaza nodos y grupos. Si alguien guardó antes, 409 con la versión actual: gana quien guardó primero.
func (v *Inventory) SaveDiagram(ctx context.Context, a Actor, id string, revision int, nodes []Node, groups []Group) (Diagram, error) {
	_, err := v.change(ctx, a, "diagrama", id, func(c *change) error {
		d, there := c.f.Diagrams[id]
		if !there {
			return fault.NotFound("Ese diagrama no existe").T("error.diagrama.no_existe")
		}
		if d.Revision != revision {
			return fault.Conflict("revision", "Alguien lo guardó antes: revisa la diferencia").T("error.diagrama.revision").With(map[string]any{"actual": d})
		}
		fromGroup := map[string]bool{}
		if len(groups) > maxGroups {
			return fault.Invalid("grupos", "Hasta %d grupos", maxGroups).T("error.diagrama.grupos", "n", maxGroups)
		}
		for _, g := range groups {
			if _, err := text("titulo", g.Title, 60, false); err != nil {
				return err
			}
			if !color.MatchString(g.Color) || !ids.Valid(g.ID) || fromGroup[g.ID] || !finite(g.X, g.And, g.Width, g.Height) || g.Width < 0 || g.Height < 0 {
				return fault.Invalid("grupos", "Grupo inválido o repetido").T("error.diagrama.grupo")
			}
			fromGroup[g.ID] = true
		}
		already := map[string]bool{}
		for _, n := range nodes {
			e := c.f.byID[n.Device]
			if e == nil || e.Stage == Retired || already[n.Device] || !finite(n.X, n.And) || (n.Group != nil && !fromGroup[*n.Group]) {
				return fault.Invalid("nodos", "Nodo inválido, repetido o de un equipo retirado").T("error.diagrama.nodo")
			}
			already[n.Device] = true
		}
		for _, n := range d.Nodes { // los retirados no se ven, pero guardan su sitio por si se reactivan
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
		return c.setDiagram(d, "Acomodó el diagrama")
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

// Visibles son los nodos de equipos no retirados.
func (f *Snapshot) Visible(d Diagram) []Node {
	r := []Node{}
	for _, n := range d.Nodes {
		if e := f.byID[n.Device]; e != nil && e.Stage != Retired {
			r = append(r, n)
		}
	}
	return r
}

// Alta de un equipo: su primera revisión. Cero si no tiene.
func (v *Inventory) Enroll(ctx context.Context, id string) (time.Time, error) {
	var n sql.NullInt64
	err := v.b.Reads().QueryRowContext(ctx, "SELECT MIN(cuando) FROM revisiones WHERE objeto = 'equipo' AND objeto_id = ?", id).Scan(&n)
	if !n.Valid {
		return time.Time{}, err
	}
	return time.Unix(n.Int64, 0).UTC(), err
}
