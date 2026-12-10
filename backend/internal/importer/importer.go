// Package importador lee UNA vez el inventario.yaml y el casa.yaml de la app anterior y los convierte al inventario nuevo.
package importer

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

const floorHeightCm = 260 // el mismo que usa hoy el cálculo de distancias

type old struct {
	Network string `yaml:"red"`
	Blocks  []struct {
		Title       string    `yaml:"titulo"`
		Color       string    `yaml:"color"`
		Box         []float64 `yaml:"caja"`
		Subsections []struct {
			Title   string    `yaml:"titulo"`
			Box     []float64 `yaml:"caja"`
			Columns int       `yaml:"columnas"`
			Devices []device  `yaml:"equipos"`
		} `yaml:"subsecciones"`
	} `yaml:"bloques"`
	Links     []yaml.Node `yaml:"enlaces"`
	KnownWiFi []known     `yaml:"wifi_conocidos"`
	Presence  []known     `yaml:"presencia"`
	Protected map[string]struct {
		BlockClient []string `yaml:"bloquear"`
		Warning     string   `yaml:"aviso"`
		VPNBlock    []string `yaml:"vpn_bloquear"`
	} `yaml:"protegidos"`
	Addresses struct {
		DHCPSince  int     `yaml:"dhcp_desde"`
		UntilTable int     `yaml:"tabla_hasta"`
		Others     []known `yaml:"otros"`
	} `yaml:"direcciones"`
}

type device struct {
	Slug       string    `yaml:"slug"`
	Name       string    `yaml:"nombre"`
	IP         string    `yaml:"ip"`
	Detail     string    `yaml:"detalle"`
	Icon       string    `yaml:"icono"`
	Assignment string    `yaml:"asignacion"`
	MAC        string    `yaml:"mac"`
	Monitor    string    `yaml:"monitor"`
	Quality    bool      `yaml:"calidad"`
	Syslog     bool      `yaml:"syslog"`
	Cell       []float64 `yaml:"celda"`
	State      *struct {
		Type       string `yaml:"tipo"`
		Switchable bool   `yaml:"apagable"`
	} `yaml:"estado"`
	Video *struct {
		Type     string `yaml:"tipo"`
		Channels int    `yaml:"canales"`
	} `yaml:"video"`
	FloorPlan *struct {
		Floor string    `yaml:"piso"`
		X     float64   `yaml:"x"`
		Y     float64   `yaml:"y"`
		Angle *float64  `yaml:"angulo"`
		Label []float64 `yaml:"etiqueta"`
		WiFi  string    `yaml:"wifi"`
	} `yaml:"plano"`
}

type known struct {
	MAC        string `yaml:"mac"`
	Name       string `yaml:"nombre"`
	Type       string `yaml:"tipo"`
	IP         string `yaml:"ip"`
	Assignment string `yaml:"asignacion"`
}

type home struct {
	Lot    []float64 `yaml:"terreno"`
	Floors []struct {
		ID    string `yaml:"id"`
		Title string `yaml:"titulo"`
		Rooms []struct {
			Name     string      `yaml:"nombre"`
			Polygon  [][]float64 `yaml:"poligono"`
			Color    string      `yaml:"color"`
			Note     string      `yaml:"nota"`
			Style    string      `yaml:"estilo"`
			Label    []float64   `yaml:"etiqueta"`
			Lying    []float64   `yaml:"etiqueta_acostado"`
			Vertical bool        `yaml:"vertical"`
		} `yaml:"cuartos"`
		Stairs *struct {
			Name    string      `yaml:"nombre"`
			Polygon [][]float64 `yaml:"poligono"`
		} `yaml:"escalera"`
		Entrance [][]float64 `yaml:"entrada"`
	} `yaml:"pisos"`
}

// Protegido es una regla de puerto para el archivo del ejecutor.
type Protected struct {
	Blocks    []string `json:"bloquea,omitempty"`
	Warning   string   `json:"aviso,omitempty"`
	VPNBlocks []string `json:"vpnBloquea,omitempty"`
}

// Resultado de convertir. Avisos dice lo que no se trajo y por qué.
type Result struct {
	inventory.Import
	Protected map[string]Protected
	Notices   []string
}

var iconType = map[string]string{"web": "internet", "router-network": "modem", "switch": "switch", "server-network": "controlador", "access-point": "ap",
	"router-wireless": "router", "cctv": "camara", "raspberry-pi": "servidor", "desktop-tower-monitor": "computadora", "laptop": "laptop", "speaker": "bocina",
	"television": "tv", "washing-machine": "lavadora", "power-socket-us": "enchufe", "printer": "impresora", "printer-3d": "impresora3d", "cellphone": "telefono"}

var presenceType = map[string]string{"iphone": "telefono", "ipad": "tableta"}

var stateRule = map[string]string{"camaras": "camaras", "switch": "switch", "computadora": "computadora", "impresora": "impresora", "fijo": "fijo"}

// Convertir lee los dos archivos.
func Convert(inv, floorPlan io.Reader) (*Result, error) {
	var v old
	var c home
	if err := read(inv, &v); err != nil {
		return nil, fmt.Errorf("inventario: %w", err)
	}
	if err := read(floorPlan, &c); err != nil {
		return nil, fmt.Errorf("casa: %w", err)
	}
	r := &Result{Protected: map[string]Protected{}}
	r.Network = inventory.Network{Prefix: v.Network + ".0/24", DHCPSince: fmt.Sprintf("%s.%d", v.Network, v.Addresses.DHCPSince), Until: v.Addresses.UntilTable}
	r.Diagram = inventory.Diagram{ID: inventory.Main, Title: "Red de la casa", Nodes: []inventory.Node{}, Groups: []inventory.Group{}}
	r.home(c)
	if err := r.blocks(v); err != nil {
		return nil, err
	}
	if err := r.others(v); err != nil {
		return nil, err
	}
	for p, x := range v.Protected {
		r.Protected[p] = Protected{change(x.BlockClient), x.Warning, change(x.VPNBlock)}
	}
	return r, nil
}

func change(actions []string) []string { // «cable» de la app vieja es «probar_cable» en el contrato
	for i, a := range actions {
		if a == "cable" {
			actions[i] = "probar_cable"
		}
	}
	return actions
}

func read(f io.Reader, destination any) error {
	t, err := io.ReadAll(io.LimitReader(f, 4<<20))
	if err != nil {
		return err
	}
	return yaml.NewDecoder(bytes.NewReader(t)).Decode(destination)
}

func (r *Result) home(c home) {
	for _, p := range c.Floors {
		n := inventory.Floor{ID: p.ID, Title: p.Title, HeightCm: floorHeightCm, Walls: [][]float64{}, Rooms: []inventory.Room{}}
		if len(c.Lot) == 2 {
			w, h := c.Lot[0], c.Lot[1]
			n.Walls = append(n.Walls, []float64{0, 0, w, 0, w, h, 0, h, 0, 0})
		}
		for _, q := range p.Rooms {
			if len(q.Polygon) < 3 {
				r.Notices = append(r.Notices, "cuarto sin contorno: "+q.Name)
				continue
			}
			wallSegment := []float64{}
			x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
			for _, pt := range append(slices.Clone(q.Polygon), q.Polygon[0]) {
				if len(pt) != 2 {
					continue
				}
				wallSegment = append(wallSegment, pt[0], pt[1])
				x0, y0, x1, y1 = min(x0, pt[0]), min(y0, pt[1]), max(x1, pt[0]), max(y1, pt[1])
			}
			n.Walls = append(n.Walls, wallSegment)
			n.Rooms = append(n.Rooms, inventory.Room{Name: q.Name, X: x0, Y: y0, Width: x1 - x0, Depth: y1 - y0, Points: q.Polygon, Color: q.Color, Note: q.Note, Style: q.Style, Label: q.Label, Vertical: q.Vertical, Lying: q.Lying})
		}
		n.Drawing.Entrance = p.Entrance
		if p.Stairs != nil {
			n.Drawing.Stairs, n.Drawing.NameStairs = p.Stairs.Polygon, p.Stairs.Name
		}
		r.Floors = append(r.Floors, n)
	}
}

func (r *Result) blocks(v old) error {
	bySlug := map[string]string{}
	for _, b := range v.Blocks {
		if len(b.Box) != 4 {
			return fmt.Errorf("el bloque %q no tiene caja", b.Title)
		}
		g := inventory.Group{ID: ids.New(), Title: b.Title, Color: b.Color, X: b.Box[0], Y: b.Box[1], Width: b.Box[2], Height: b.Box[3]}
		r.Diagram.Groups = append(r.Diagram.Groups, g)
		for _, s := range b.Subsections {
			if len(s.Box) != 4 || s.Columns < 1 {
				return fmt.Errorf("la subsección %q no tiene caja o columnas", s.Title)
			}
			cells, rows := make([][]float64, len(s.Devices)), 1.0
			for i, e := range s.Devices {
				cells[i] = e.Cell
				if len(e.Cell) != 2 {
					cells[i] = []float64{float64(i % s.Columns), float64(i / s.Columns)}
				}
				rows = max(rows, cells[i][1]+1)
			}
			width, height := s.Box[2]/float64(s.Columns), (s.Box[3]-40)/rows
			for i, e := range s.Devices {
				n, err := convert(v.Network, e)
				if err != nil {
					return err
				}
				if n == nil {
					r.Notices = append(r.Notices, e.Name+": es un rango, no un equipo; no se importa")
					continue
				}
				bySlug[e.Slug] = n.ID
				r.Devices = append(r.Devices, n)
				r.Diagram.Nodes = append(r.Diagram.Nodes, inventory.Node{Device: n.ID, Group: &g.ID,
					X: s.Box[0] + width*(cells[i][0]+.5) - 100, Y: s.Box[1] + 40 + height*(cells[i][1]+.5) - 30}) // la esquina de la tarjeta de 200 × 60 del editor
			}
		}
	}
	for _, x := range v.Links {
		a, b, style, err := link(x)
		if err != nil {
			return err
		}
		if bySlug[a] == "" || bySlug[b] == "" {
			return fmt.Errorf("enlace con equipo inexistente: %s → %s", a, b)
		}
		typ := style
		if strings.HasPrefix(style, "wifi") {
			typ = "wifi"
		}
		r.Links = append(r.Links, inventory.Link{ID: ids.New(), A: inventory.End{Device: bySlug[a]}, B: inventory.End{Device: bySlug[b]}, Type: typ, Origin: "manual"})
	}
	return nil
}

func link(n yaml.Node) (a, b, style string, err error) {
	if n.Kind == yaml.SequenceNode {
		var l []string
		if err = n.Decode(&l); err == nil && len(l) < 3 {
			err = fmt.Errorf("enlace incompleto en la línea %d", n.Line)
		}
		if err != nil {
			return
		}
		return l[0], l[1], l[2], nil
	}
	var m struct {
		Since string `yaml:"desde"`
		Until string `yaml:"hasta"`
		Style string `yaml:"estilo"`
	}
	err = n.Decode(&m)
	return m.Since, m.Until, m.Style, err
}

func convert(network string, e device) (*inventory.Device, error) {
	if strings.HasSuffix(e.IP, "+") {
		return nil, nil
	}
	typ := iconType[strings.TrimPrefix(e.Icon, "mdi:")]
	if typ == "" {
		typ = "otro"
	}
	n := &inventory.Device{ID: ids.New(), Name: e.Name, Type: typ, Icon: typ, Model: e.Detail, Stage: inventory.InUse, Interfaces: []inventory.Interface{}, Streams: []inventory.Stream{},
		Monitoring: inventory.Monitoring{Type: "ninguna", Quality: e.Quality}}
	i, err := iface(network, e.IP, e.MAC, e.Assignment)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.Name, err)
	}
	if i != nil {
		n.Interfaces = append(n.Interfaces, *i)
	}
	switch {
	case e.Monitor == "ping":
		n.Monitoring.Type = "ping"
	case strings.HasPrefix(e.Monitor, "tcp:"):
		p, err := strconv.Atoi(e.Monitor[4:])
		if err != nil {
			return nil, fmt.Errorf("%s: monitor %q", e.Name, e.Monitor)
		}
		n.Monitoring.Type, n.Monitoring.Port = "tcp", &p
	}
	rule := ""
	if e.State != nil {
		n.Monitoring.PurposeToTurnsoff = e.State.Switchable
		rule = stateRule[e.State.Type]
	}
	if typ == "internet" {
		rule = "internet"
	}
	if rule != "" {
		n.NetworkRole.Rule = &rule
		if rule == "camaras" || rule == "computadora" || rule == "internet" {
			n.Monitoring.Type = "fuente" // lo dice su propia fuente, no un ping
		}
	}
	n.NetworkRole.SyslogSender = e.Syslog
	if p := e.FloorPlan; p != nil {
		n.Location = &inventory.Location{Floor: p.Floor, X: p.X, Y: p.Y, Angle: p.Angle, Label: p.Label}
		n.NetworkRole.FixedPoint = e.MAC != ""
		if p.WiFi != "" {
			ap := strings.ToUpper(p.WiFi[:1]) + p.WiFi[1:]
			n.NetworkRole.AP = &ap
		}
	}
	if e.Video != nil {
		switch e.Video.Type {
		case "dahua":
			n.Type, n.Icon = "dvr", "dvr"
			for c := range e.Video.Channels {
				k := c + 1
				n.Streams = append(n.Streams, inventory.Stream{Type: "dahua", Channel: &k, Secret: "falta"})
			}
		case "tapo":
			n.Streams = append(n.Streams, inventory.Stream{Type: "tapo", Secret: "falta"})
		default:
			return nil, fmt.Errorf("%s: video %q", e.Name, e.Video.Type)
		}
	}
	return n, nil
}

func iface(network, ip, mac, assignment string) (*inventory.Interface, error) {
	if ip == "" && mac == "" {
		return nil, nil
	}
	i := &inventory.Interface{ID: ids.New(), IPMode: "ninguna"}
	if mac != "" {
		m := reading.MAC(mac)
		if m == "" {
			return nil, fmt.Errorf("MAC inválida")
		}
		i.MAC = &m
	}
	if ip != "" {
		x := network + ip
		i.ExpectedIP = &x
		i.IPMode = strings.ToLower(assignment)
		if i.IPMode == "" {
			i.IPMode = "dhcp"
		}
	}
	if i.IPMode == "dhcp" { // una IP de DHCP puede cambiar: la identidad es la MAC y no se «espera» ninguna IP
		i.ExpectedIP = nil
	}
	if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, i.IPMode) {
		return nil, fmt.Errorf("asignación desconocida: %s", assignment)
	}
	return i, nil
}

func (r *Result) byMAC(mac string) *inventory.Device {
	for _, e := range r.Devices {
		if slices.Contains(e.MACs(), mac) {
			return e
		}
	}
	return nil
}

func (r *Result) others(v old) error {
	add := func(c known) (*inventory.Device, error) {
		i, err := iface(v.Network, c.IP, c.MAC, c.Assignment)
		if err != nil || i == nil || i.MAC == nil {
			return nil, fmt.Errorf("%s: hace falta su MAC (%w)", c.Name, err)
		}
		if i.IPMode == "ninguna" {
			i.IPMode = "dhcp"
		}
		if e := r.byMAC(*i.MAC); e != nil {
			return e, nil
		}
		e := &inventory.Device{ID: ids.New(), Name: c.Name, Type: "otro", Icon: "otro", Stage: inventory.InUse, Interfaces: []inventory.Interface{*i}, Streams: []inventory.Stream{},
			Monitoring: inventory.Monitoring{Type: "ninguna"}}
		if strings.HasPrefix(c.Name, "sin identificar") {
			e.Stage = inventory.Approved
		}
		r.Devices = append(r.Devices, e)
		return e, nil
	}
	for _, c := range slices.Concat(v.Addresses.Others, v.KnownWiFi) {
		if _, err := add(c); err != nil {
			return err
		}
	}
	for _, c := range v.Presence {
		e, err := add(c)
		if err != nil {
			return err
		}
		e.NetworkRole.Presence = true
		if e.Type == "otro" {
			e.Type = presenceType[c.Type]
			if e.Type == "" {
				e.Type = "otro"
			}
			e.Icon = e.Type
		}
		e.Name, e.Stage = c.Name, inventory.InUse
	}
	return nil
}

// Acostados lee de un casa.yaml dónde va cada rótulo en la versión acostada: piso → cuarto → lugar. Lo demás no se mira.
func Sleeping(f io.Reader) ([]inventory.Label, error) {
	var c home
	if err := yaml.NewDecoder(f).Decode(&c); err != nil {
		return nil, fmt.Errorf("casa: %w", err)
	}
	var l []inventory.Label
	for _, p := range c.Floors {
		for _, q := range p.Rooms {
			if q.Lying != nil {
				l = append(l, inventory.Label{Floor: p.ID, Room: q.Name, Location: q.Lying})
			}
		}
	}
	return l, nil
}
