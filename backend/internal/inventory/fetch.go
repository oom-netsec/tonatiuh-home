package inventory

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/texts"
)

// Datos es lo que escribió el dueño en el inventario, como se exporta y se importa.
type Data struct {
	Network Network   `json:"red"`
	Devices []*Device `json:"equipos"`
	Links   []Link    `json:"enlaces"`
	Diagram Diagram   `json:"diagrama"`
	Floors  []Floor   `json:"pisos"`
}

// Datos de la foto. Comparte memoria con ella: no se modifica.
func (f *Snapshot) Data() Data {
	d := Data{Network: f.Network, Devices: f.Devices, Links: f.Links, Diagram: f.Diagrams[Main], Floors: f.Floors}
	if d.Diagram.ID == "" { // aún sin equipos
		d.Diagram = Diagram{ID: Main, Title: "Red de la casa", Nodes: []Node{}, Groups: []Group{}}
	}
	return d
}

// Cambio de una importación: qué objeto, cómo se llama y qué campos. En un conflicto, por qué.
type Change struct {
	Object, ID, Name string
	Fields           []string
	Message          string
	Text             *texts.Text
}

// Plan de una importación. El archivo manda: lo que no trae se quita, y quitar un equipo es retirarlo.
type Plan struct {
	Adds, Changes, Removes, Conflicts []Change
	Retired                           []string // vigentes que se retiran: lo suyo se va con ellos (su agente)
}

// Objetos en el orden en que se enseñan.
var Objects = []string{"red", "equipo", "enlace", "diagrama", "piso", "maqueta", "programada", "silencio"}

// Ordenar los cambios por objeto y nombre.
func Sort(l []Change) {
	slices.SortStableFunc(l, func(a, b Change) int {
		return cmp.Or(cmp.Compare(slices.Index(Objects, a.Object), slices.Index(Objects, b.Object)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
}

// destino: lo que se escribe para quedar como el archivo.
type destination struct {
	network *Network
	floors  []Floor // nulo: se quedan
	devices []*Device
	links   []Link
	remove  []string // enlaces
	diagram *Diagram
}

var errViewOnly = errors.New("solo ver")

// Traer deja el inventario como dice d, en un solo cambio que se deshace entero. Sin aplicar, solo dice qué haría. junto corre en la misma transacción
// antes de escribir, con lo que había; su error deshace todo.
func (v *Inventory) Fetch(ctx context.Context, a Actor, d Data, apply bool, together func(tx db.Querier, f *Snapshot, p Plan) error) (Plan, error) {
	var p Plan
	_, err := v.change(ctx, a, "importar", "", func(c *change) error {
		var dst destination
		var err error
		if p, dst, err = c.f.compare(d); err != nil {
			return err
		}
		if together != nil {
			if err := together(c.tx, c.f, p); err != nil {
				return err
			}
		}
		if !apply {
			return errViewOnly
		}
		if n := len(p.Conflicts); n > 0 {
			return fault.Conflict("conflicto", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.importar.conflicto", "n", n)
		}
		return c.fetch(dst)
	})
	if errors.Is(err, errViewOnly) {
		err = nil
	}
	return p, err
}

// malArchivo: el mensaje es el de su texto (los dos idiomas dicen lo mismo); el porqué, en el detalle.
func badFile(format string, a ...any) error {
	return fault.Invalid("formato", "No es un archivo exportado de Tonatiuh, o está dañado").T("error.importar.formato").With(map[string]any{"motivo": fmt.Sprintf(format, a...)})
}

// mapa de un objeto en JSON, para comparar campo por campo.
func mp(x any) map[string]any {
	j, _ := json.Marshal(x)
	var m map[string]any
	_ = json.Unmarshal(j, &m)
	return m
}

// diferentes: los campos que no son iguales, en orden.
func different(a, b any, outside ...string) (r []string) {
	ma, mb := mp(a), mp(b)
	for k := range ma {
		if _, there := mb[k]; !there {
			mb[k] = nil
		}
	}
	for k, and := range mb {
		if !slices.Contains(outside, k) && !reflect.DeepEqual(ma[k], and) {
			r = append(r, k)
		}
	}
	slices.Sort(r)
	return r
}

// normal: sin diferencias entre vacío y nulo.
func normal(e *Device) *Device {
	x := archive(e)
	if x.Interfaces == nil {
		x.Interfaces = []Interface{}
	}
	if x.Streams == nil {
		x.Streams = []Stream{}
	}
	if x.Location != nil && len(x.Location.Label) == 0 {
		l := *x.Location
		l.Label, x.Location = nil, &l
	}
	return x
}

func deviceFields(a, b *Device) []string {
	r := different(normal(a), normal(b), "revision")
	if i := slices.Index(r, "servicios"); i >= 0 {
		r[i] = "serviciosVigilados" // como se llama en el contrato
	}
	return r
}

func diagramNormal(d Diagram) Diagram {
	if d.Nodes == nil {
		d.Nodes = []Node{}
	}
	if d.Groups == nil {
		d.Groups = []Group{}
	}
	return d
}

func (f *Snapshot) compare(d Data) (p Plan, dst destination, err error) {
	if d.Network != f.Network {
		if err := validateNetwork(d.Network); err != nil {
			return p, dst, err
		}
		dst.network = &d.Network
		p.Changes = append(p.Changes, Change{Object: "red", ID: "red", Name: "Red de la casa", Fields: different(f.Network, d.Network)})
	}

	// pisos
	floors, here := map[string]bool{}, map[string]Floor{}
	for _, x := range f.Floors {
		here[x.ID] = x
	}
	for i := range d.Floors {
		if h, there := here[d.Floors[i].ID]; there { // el archivo no trae el fondo (es una imagen aparte); sin medidas, se quedan las de aquí
			d.Floors[i].Background = h.Background
			if d.Floors[i].WidthCm == nil && d.Floors[i].BackgroundCm == nil {
				d.Floors[i].WidthCm, d.Floors[i].BackgroundCm = h.WidthCm, h.BackgroundCm
			}
		}
		x := d.Floors[i]
		t, err := text("titulo", x.Title, 60, false)
		if !floorId.MatchString(x.ID) || floors[x.ID] || err != nil || t != x.Title { // the API's own rule (audit 0.3): what is imported can be edited later
			return p, dst, badFile("Piso sin id, repetido o con un título que no se puede guardar: %q", x.ID)
		}
		floors[x.ID] = true
		h, there := here[x.ID]
		c := different(h, x)
		if there && len(c) == 0 { // lo que ya está guardado no se vuelve a juzgar
			continue
		}
		if err := validateFloor(x); err != nil {
			return p, dst, err
		}
		if !there {
			p.Adds = append(p.Adds, Change{Object: "piso", ID: x.ID, Name: x.Title})
		} else {
			p.Changes = append(p.Changes, Change{Object: "piso", ID: x.ID, Name: x.Title, Fields: c})
		}
	}
	if len(d.Floors) > maxFloors {
		return p, dst, badFile("Más de %d pisos", maxFloors)
	}
	for _, h := range f.Floors {
		if !floors[h.ID] {
			p.Removes = append(p.Removes, Change{Object: "piso", ID: h.ID, Name: h.Title})
		}
	}
	if !reflect.DeepEqual(mp(struct{ P []Floor }{f.Floors}), mp(struct{ P []Floor }{d.Floors})) { // también el orden
		dst.floors = slices.Clone(d.Floors)
	}

	// equipos: los del archivo como vienen; los de aquí que no trae, retirados
	final, interfaces := map[string]*Device{}, map[string]bool{}
	for _, x := range d.Devices {
		if x == nil || final[x.ID] != nil {
			return p, dst, badFile("Equipo repetido")
		}
		for _, i := range x.Interfaces {
			if interfaces[i.ID] {
				return p, dst, badFile("Interfaz repetida: %s", i.ID)
			}
			interfaces[i.ID] = true
		}
		n, err := fetched(x, floors)
		if err != nil {
			return p, dst, err
		}
		h := f.byID[n.ID]
		secret := "falta" // el archivo no manda en las contraseñas: siguen en el recolector, por id
		if h != nil && len(h.Streams) > 0 {
			secret = h.Streams[0].Secret
		}
		for i := range n.Streams {
			n.Streams[i].Secret = secret
		}
		n.PreviousStage = "" // el contrato no la trae: sale de lo de aquí
		if h != nil && n.Stage == Retired {
			n.PreviousStage = h.PreviousStage
			if h.Stage != Retired { // el archivo lo retira: regresa a lo que era
				n.PreviousStage = h.Stage
			}
		}
		final[n.ID] = n
		switch {
		case h == nil:
			p.Adds = append(p.Adds, Change{Object: "equipo", ID: n.ID, Name: n.Name})
		case len(deviceFields(h, n)) > 0:
			p.Changes = append(p.Changes, Change{Object: "equipo", ID: n.ID, Name: n.Name, Fields: deviceFields(h, n)})
			if n.Stage == Retired && h.Stage != Retired {
				p.Retired = append(p.Retired, n.ID)
			}
		default:
			continue
		}
		dst.devices = append(dst.devices, n)
	}
	for _, h := range f.Devices {
		if final[h.ID] != nil {
			continue
		}
		n := archive(h)
		final[n.ID] = n
		for _, i := range n.Interfaces { // se queda (retirado) con las suyas
			if interfaces[i.ID] {
				return p, dst, badFile("Interfaz de «%s» en otro equipo", n.Name)
			}
		}
		if n.Location != nil && !floors[n.Location.Floor] { // su piso se va
			n.Location = nil
		}
		if h.Stage != Retired {
			n.PreviousStage, n.Stage = h.Stage, Retired
			p.Removes = append(p.Removes, Change{Object: "equipo", ID: n.ID, Name: n.Name})
			p.Retired = append(p.Retired, n.ID)
		} else if n.Location == nil && h.Location != nil {
			p.Changes = append(p.Changes, Change{Object: "equipo", ID: n.ID, Name: n.Name, Fields: []string{"lugar"}})
		} else {
			continue
		}
		dst.devices = append(dst.devices, n)
	}
	slices.SortStableFunc(dst.devices, func(a, b *Device) int { // los que se retiran, primero: sueltan su MAC, su IP y su AP
		return cmp.Compare(retired(b), retired(a))
	})
	p.Conflicts = conflicts(final)

	// enlaces
	links, fromHere := map[string]bool{}, map[string]Link{}
	for _, x := range f.Links {
		fromHere[x.ID] = x
	}
	for _, x := range d.Links {
		if err := fetchedLink(x, final, links); err != nil {
			return p, dst, err
		}
		links[x.ID] = true
		name := final[x.A.Device].Name + " – " + final[x.B.Device].Name
		if h, there := fromHere[x.ID]; !there {
			p.Adds = append(p.Adds, Change{Object: "enlace", ID: x.ID, Name: name})
		} else if c := different(h, x, "origen"); len(c) > 0 { // el origen es de quien lo creó
			p.Changes = append(p.Changes, Change{Object: "enlace", ID: x.ID, Name: name, Fields: c})
		} else {
			continue
		}
		dst.links = append(dst.links, x)
	}
	for _, h := range f.Links {
		if !links[h.ID] {
			name := final[h.A.Device].Name + " – " + final[h.B.Device].Name
			p.Removes = append(p.Removes, Change{Object: "enlace", ID: h.ID, Name: name})
			dst.remove = append(dst.remove, h.ID)
		}
	}

	// diagrama
	x, h := diagramNormal(d.Diagram), diagramNormal(f.Data().Diagram)
	if err := fetchedDiagram(x, final); err != nil {
		return p, dst, err
	}
	if c := different(h, x, "revision", "id"); len(c) > 0 {
		x.Revision = h.Revision
		dst.diagram = &x
		p.Changes = append(p.Changes, Change{Object: "diagrama", ID: x.ID, Name: x.Title, Fields: c})
	}
	for _, l := range [][]Change{p.Adds, p.Changes, p.Removes, p.Conflicts} {
		Sort(l)
	}
	return p, dst, nil
}

func retired(e *Device) int {
	if e.Stage == Retired {
		return 1
	}
	return 0
}

const (
	maxFloors = 20
	maxRooms  = 200
	maxWalls  = 500
	maxPoints = 400 // números de un muro, o puntos de un contorno
	far       = 100_000
)

// validarPiso: lo que el plano y la maqueta pueden dibujar.
func validateFloor(x Floor) error {
	bad := func(what string) error { return badFile("Piso «%s»: %s", x.ID, what) }
	if x.HeightCm < 100 || x.HeightCm > 2000 {
		return bad("altura fuera de 100 a 2000 cm")
	}
	for _, m := range []*int{x.WidthCm, x.BackgroundCm} {
		if m != nil && (*m < 100 || *m > 100000) {
			return bad("medidas fuera de 100 a 100000 cm")
		}
	}
	if len(x.Walls) > maxWalls || len(x.Rooms) > maxRooms {
		return bad("demasiados muros o cuartos")
	}
	for _, m := range x.Walls {
		if len(m) < 4 || len(m)%2 != 0 || len(m) > maxPoints || !near(m...) {
			return bad("un muro no es una línea")
		}
	}
	points := func(l [][]float64, min int) bool {
		if len(l) > maxPoints || len(l) > 0 && len(l) < min {
			return false
		}
		for _, q := range l {
			if len(q) != 2 || !near(q...) {
				return false
			}
		}
		return true
	}
	pair := func(l []float64) bool { return len(l) == 0 || len(l) == 2 && near(l...) }
	for _, c := range x.Rooms {
		n, err1 := text("nombre", c.Name, 60, false)
		note, err2 := text("nota", c.Note, 200, false)
		style, err3 := text("estilo", c.Style, 20, false)
		if errors.Join(err1, err2, err3) != nil || n != c.Name || note != c.Note || style != c.Style || (c.Color != "" && !color.MatchString(c.Color)) ||
			!near(c.X, c.And, c.Width, c.Background) || c.Width < 0 || c.Background < 0 || !points(c.Points, 3) || !pair(c.Label) || !pair(c.Lying) {
			return bad("un cuarto no se puede dibujar")
		}
	}
	n, err := text("escaleraNombre", x.Drawing.NameStairs, 60, false)
	if err != nil || n != x.Drawing.NameStairs || !points(x.Drawing.Stairs, 3) || !points(x.Drawing.In, 2) {
		return bad("la escalera o la entrada no se pueden dibujar")
	}
	return nil
}

func near(v ...float64) bool {
	return finite(v...) && !slices.ContainsFunc(v, func(x float64) bool { return x < -far || x > far })
}

// traido: un equipo del archivo, validado como si se diera de alta.
func fetched(e *Device, floors map[string]bool) (*Device, error) {
	if !ids.Valid(e.ID) || !slices.Contains([]string{Approved, InUse, Retired}, e.Stage) || (e.ToReplaces != nil && !ids.Valid(*e.ToReplaces)) {
		return nil, badFile("Equipo con id o etapa que no se entienden: %q", e.ID)
	}
	l := []NewInterface{}
	for _, i := range e.Interfaces {
		if !ids.Valid(i.ID) {
			return nil, badFile("Interfaz sin id de %q", e.Name)
		}
		if i.MAC != nil {
			mode := i.IPMode
			l = append(l, NewInterface{MAC: *i.MAC, IPMode: &mode, IP: i.ExpectedIP, IPSets: true})
		} else if err := i.validateIP(); err != nil { // las de MAC las valida el alta
			return nil, err
		}
	}
	if e.Location != nil && !floors[e.Location.Floor] {
		return nil, badFile("«%s» está en un piso que el archivo no trae", e.Name)
	}
	n := archive(e)
	n.Streams, n.Token, n.Revision = nil, Token{}, 0
	f := e.Token.archive()
	streams := slices.Clone(e.Streams)
	if streams == nil {
		streams = []Stream{}
	}
	newer := New{Name: e.Name, Type: e.Type, Icon: &e.Icon, Model: &e.Model, Owner: &e.Owner, Notes: &e.Notes, Interfaces: &l, Location: e.Location,
		Monitoring: &e.Monitoring, NetworkRole: &e.NetworkRole, Streams: &streams,
		Token: NewToken{Serial: &f.Serial, OsSoftware: &f.OsSoftware, SoftwareVersion: &f.SoftwareVersion, Purchase: &f.Purchase, Warranty: &f.Warranty,
			Labels: &f.Labels, Documents: &f.Documents, Services: &f.Services}}
	if err := newer.apply(n, floors); err != nil {
		return nil, err
	}
	return n, nil
}

func conflicts(final map[string]*Device) (r []Change) {
	l := []*Device{}
	for _, e := range final {
		if e.Stage != Retired {
			l = append(l, e)
		}
	}
	slices.SortFunc(l, func(a, b *Device) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})
	macs, ips, aps := map[string]*Device{}, map[string]*Device{}, map[string]*Device{}
	for _, e := range l {
		for _, m := range e.MACs() {
			if or := macs[m]; or != nil {
				r = append(r, Change{Object: "equipo", ID: e.ID, Name: e.Name, Fields: []string{"interfaces.mac"}, Message: "La MAC " + m + " ya es de «" + or.Name + "»",
					Text: &texts.Text{Key: "importar.conflicto.mac", Data: map[string]any{"mac": m, "de": or.Name}}})
			}
			macs[m] = e
		}
		for _, i := range e.Interfaces {
			if i.ExpectedIP == nil || (i.IPMode != "fija" && i.IPMode != "reserva") {
				continue
			}
			if or := ips[*i.ExpectedIP]; or != nil && or != e {
				r = append(r, Change{Object: "equipo", ID: e.ID, Name: e.Name, Fields: []string{"interfaces.ipEsperada"}, Message: "La IP " + *i.ExpectedIP + " ya es de «" + or.Name + "»",
					Text: &texts.Text{Key: "importar.conflicto.ip", Data: map[string]any{"ip": *i.ExpectedIP, "de": or.Name}}})
			}
			ips[*i.ExpectedIP] = e
		}
		if e.NetworkRole.AP != nil {
			k := strings.ToLower(*e.NetworkRole.AP)
			if or := aps[k]; or != nil {
				r = append(r, Change{Object: "equipo", ID: e.ID, Name: e.Name, Fields: []string{"rolRed.ap"}, Message: "«" + or.Name + "» ya es el AP " + *e.NetworkRole.AP,
					Text: &texts.Text{Key: "importar.conflicto.ap", Data: map[string]any{"ap": *e.NetworkRole.AP, "de": or.Name}}})
			}
			aps[k] = e
		}
	}
	return r
}

func fetchedLink(x Link, final map[string]*Device, already map[string]bool) error {
	if !ids.Valid(x.ID) || already[x.ID] || !slices.Contains([]string{"cable", "wifi", "logico"}, x.Type) || !slices.Contains([]string{"manual", "descubierto"}, x.Origin) ||
		x.A.Device == x.B.Device || final[x.A.Device] == nil || final[x.B.Device] == nil {
		return badFile("Enlace repetido, que no se entiende o con un equipo que el archivo no trae")
	}
	for _, p := range []*string{x.A.Port, x.B.Port} {
		if p != nil {
			if t, err := text("puerto", *p, 32, true); err != nil || t != *p {
				return badFile("Enlace con un puerto inválido")
			}
		}
	}
	return nil
}

func fetchedDiagram(d Diagram, final map[string]*Device) error {
	t, err := text("titulo", d.Title, 60, true)
	if d.ID != Main || err != nil || t != d.Title || len(d.Groups) > maxGroups {
		return badFile("El diagrama no se entiende")
	}
	groups := map[string]bool{}
	for _, g := range d.Groups {
		if t, err := text("titulo", g.Title, 60, false); err != nil || t != g.Title || !color.MatchString(g.Color) || !ids.Valid(g.ID) || groups[g.ID] ||
			!finite(g.X, g.And, g.Width, g.Height) || g.Width < 0 || g.Height < 0 {
			return badFile("Grupo del diagrama inválido o repetido")
		}
		groups[g.ID] = true
	}
	already := map[string]bool{}
	for _, n := range d.Nodes {
		if final[n.Device] == nil || already[n.Device] || !finite(n.X, n.And) || (n.Group != nil && !groups[*n.Group]) {
			return badFile("Nodo del diagrama inválido, repetido o de un equipo que el archivo no trae")
		}
		already[n.Device] = true
	}
	return nil
}

// traer escribe el destino.
func (c *change) fetch(d destination) error {
	if d.network != nil {
		j, err := json.Marshal(d.network)
		if err != nil {
			return err
		}
		if err := c.exec("INSERT OR REPLACE INTO ajustes VALUES ('red', ?)", string(j)); err != nil {
			return err
		}
		c.other = true
	}
	if d.floors != nil {
		if err := c.exec("DELETE FROM pisos"); err != nil {
			return err
		}
		for n, p := range d.floors {
			walls, err1 := json.Marshal(p.Walls)
			rooms, err2 := json.Marshal(p.Rooms)
			drawing, err3 := json.Marshal(p.Drawing)
			if err := errors.Join(err1, err2, err3); err != nil {
				return err
			}
			if err := c.insertFloor(n, p, walls, rooms, drawing); err != nil {
				return err
			}
		}
		c.f.Floors, c.other = d.floors, true
	}
	for _, e := range d.devices { // sueltan sus interfaces: un intercambio de tarjetas no choca consigo mismo
		if err := c.exec("DELETE FROM interfaces WHERE equipo = ?", e.ID); err != nil {
			return err
		}
	}
	for _, e := range d.devices {
		before := c.f.byID[e.ID]
		summary := "Importó " + e.Name
		if before != nil {
			summary = "Importó cambios de " + e.Name
			if e.Stage == Retired && before.Stage != Retired {
				if err := c.removed(e.ID); err != nil {
					return err
				}
				summary = "Retiró " + e.Name + " al importar"
			}
		}
		if err := c.setDevice(e, summary); err != nil {
			return err
		}
	}
	for _, id := range d.remove {
		if err := c.deleteLink(id, "Quitó un enlace al importar"); err != nil {
			return err
		}
	}
	for _, x := range d.links {
		if err := c.setLink(x, "Importó un enlace"); err != nil {
			return err
		}
	}
	if d.diagram != nil {
		return c.setDiagram(*d.diagram, "Importó el diagrama")
	}
	return nil
}
