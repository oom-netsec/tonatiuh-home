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

// Data is what the owner wrote in the inventory, as it is exported and imported.
type Data struct {
	Network Network   `json:"network"`
	Devices []*Device `json:"devices"`
	Links   []Link    `json:"links"`
	Diagram Diagram   `json:"diagram"`
	Floors  []Floor   `json:"floors"`
}

// Data of the snapshot. It shares memory with it: it is never modified.
func (f *Snapshot) Data() Data {
	d := Data{Network: f.Network, Devices: f.Devices, Links: f.Links, Diagram: f.Diagrams[Main], Floors: f.Floors}
	if d.Diagram.ID == "" { // still without devices
		d.Diagram = Diagram{ID: Main, Title: "Home network", Nodes: []Node{}, Groups: []Group{}}
	}
	return d
}

// Change of an import: which object, what it is called and which fields. In a conflict, why.
type Change struct {
	Object, ID, Name string
	Fields           []string
	Message          string
	Text             *texts.Text
}

// Plan of an import. The file rules: what it doesn't carry is removed, and removing a device means retiring it.
type Plan struct {
	Adds, Changes, Removes, Conflicts []Change
	Retired                           []string // current devices that get retired: what is theirs goes with them (their agent)
}

// Objects in the order they are shown.
var Objects = []string{"network", "device", "link", "diagram", "floor", "layout", "scheduledChange", "silence"}

// Sort sorts the changes by object and name.
func Sort(l []Change) {
	slices.SortStableFunc(l, func(a, b Change) int {
		return cmp.Or(cmp.Compare(slices.Index(Objects, a.Object), slices.Index(Objects, b.Object)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
}

// destination: what is written so the inventory ends up like the file.
type destination struct {
	network *Network
	floors  []Floor // nil: they stay
	devices []*Device
	links   []Link
	remove  []string // links
	diagram *Diagram
}

var errViewOnly = errors.New("view only")

// Fetch leaves the inventory as d says, in a single change that is undone whole. Without apply, it only says what it would do. together runs in the
// same transaction before writing, with what there was; its error undoes everything.
func (v *Inventory) Fetch(ctx context.Context, a Actor, d Data, apply bool, together func(tx db.Querier, f *Snapshot, p Plan) error) (Plan, error) {
	var p Plan
	_, err := v.change(ctx, a, "import", "", func(c *change) error {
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
			return fault.Conflict("conflict", "There are %d conflicts: resolve them before importing", n).T("error.import.conflict", "n", n)
		}
		return c.fetch(dst)
	})
	if errors.Is(err, errViewOnly) {
		err = nil
	}
	return p, err
}

// badFile: the message is that of its text (both languages say the same); the why, in the detail.
func badFile(format string, a ...any) error {
	return fault.Invalid("format", "Not a Tonatiuh export, or it is damaged").T("error.import.format").Con(map[string]any{"reason": fmt.Sprintf(format, a...)})
}

// mp: an object's map in JSON, to compare field by field.
func mp(x any) map[string]any {
	j, _ := json.Marshal(x)
	var m map[string]any
	_ = json.Unmarshal(j, &m)
	return m
}

// different: the fields that are not equal, in order.
func different(a, b any, outside ...string) (r []string) {
	ma, mb := mp(a), mp(b)
	for k := range ma {
		if _, there := mb[k]; !there {
			mb[k] = nil
		}
	}
	for k, y := range mb {
		if !slices.Contains(outside, k) && !reflect.DeepEqual(ma[k], y) {
			r = append(r, k)
		}
	}
	slices.Sort(r)
	return r
}

// normal: no difference between empty and null.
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
	if i := slices.Index(r, "services"); i >= 0 {
		r[i] = "watchedServices" // as the contract calls it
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
		p.Changes = append(p.Changes, Change{Object: "network", ID: "network", Name: "Home network", Fields: different(f.Network, d.Network)})
	}

	// floors
	floors, here := map[string]bool{}, map[string]Floor{}
	for _, x := range f.Floors {
		here[x.ID] = x
	}
	for i := range d.Floors {
		if h, there := here[d.Floors[i].ID]; there { // the file doesn't carry the background (it is a separate image); without measurements, the ones here stay
			d.Floors[i].Background = h.Background
			if d.Floors[i].WidthCm == nil && d.Floors[i].BackgroundCm == nil {
				d.Floors[i].WidthCm, d.Floors[i].BackgroundCm = h.WidthCm, h.BackgroundCm
			}
		}
		x := d.Floors[i]
		t, err := text("title", x.Title, 60, false)
		if !floorId.MatchString(x.ID) || floors[x.ID] || err != nil || t != x.Title { // the API's own rule (audit 0.3): what is imported can be edited later
			return p, dst, badFile("Floor without id, duplicate, or with a title that can't be saved: %q", x.ID)
		}
		floors[x.ID] = true
		h, there := here[x.ID]
		c := different(h, x)
		if there && len(c) == 0 { // what is already saved is not judged again
			continue
		}
		if err := validateFloor(x); err != nil {
			return p, dst, err
		}
		if !there {
			p.Adds = append(p.Adds, Change{Object: "floor", ID: x.ID, Name: x.Title})
		} else {
			p.Changes = append(p.Changes, Change{Object: "floor", ID: x.ID, Name: x.Title, Fields: c})
		}
	}
	if len(d.Floors) > maxFloors {
		return p, dst, badFile("More than %d floors", maxFloors)
	}
	for _, h := range f.Floors {
		if !floors[h.ID] {
			p.Removes = append(p.Removes, Change{Object: "floor", ID: h.ID, Name: h.Title})
		}
	}
	if !reflect.DeepEqual(mp(struct{ P []Floor }{P: f.Floors}), mp(struct{ P []Floor }{P: d.Floors})) { // the order too
		dst.floors = slices.Clone(d.Floors)
	}

	// devices: the file's as they come; the ones here that it doesn't carry, retired
	final, interfaces := map[string]*Device{}, map[string]bool{}
	for _, x := range d.Devices {
		if x == nil || final[x.ID] != nil {
			return p, dst, badFile("Duplicate device")
		}
		for _, i := range x.Interfaces {
			if interfaces[i.ID] {
				return p, dst, badFile("Duplicate interface: %s", i.ID)
			}
			interfaces[i.ID] = true
		}
		n, err := fetched(x, floors)
		if err != nil {
			return p, dst, err
		}
		h := f.byID[n.ID]
		secret := "missing" // the file has no say over the passwords: they stay in the collector, by id
		if h != nil && len(h.Streams) > 0 {
			secret = h.Streams[0].Secret
		}
		for i := range n.Streams {
			n.Streams[i].Secret = secret
		}
		n.PreviousStage = "" // the contract doesn't carry it: it comes from what is here
		if h != nil && n.Stage == Retired {
			n.PreviousStage = h.PreviousStage
			if h.Stage != Retired { // the file retires it: it goes back to what it was
				n.PreviousStage = h.Stage
			}
		}
		final[n.ID] = n
		switch {
		case h == nil:
			p.Adds = append(p.Adds, Change{Object: "device", ID: n.ID, Name: n.Name})
		case len(deviceFields(h, n)) > 0:
			p.Changes = append(p.Changes, Change{Object: "device", ID: n.ID, Name: n.Name, Fields: deviceFields(h, n)})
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
		for _, i := range n.Interfaces { // it stays (retired) with its own
			if interfaces[i.ID] {
				return p, dst, badFile("Interface of “%s” on another device", n.Name)
			}
		}
		if n.Location != nil && !floors[n.Location.Floor] { // its floor goes away
			n.Location = nil
		}
		if h.Stage != Retired {
			n.PreviousStage, n.Stage = h.Stage, Retired
			p.Removes = append(p.Removes, Change{Object: "device", ID: n.ID, Name: n.Name})
			p.Retired = append(p.Retired, n.ID)
		} else if n.Location == nil && h.Location != nil {
			p.Changes = append(p.Changes, Change{Object: "device", ID: n.ID, Name: n.Name, Fields: []string{"location"}})
		} else {
			continue
		}
		dst.devices = append(dst.devices, n)
	}
	slices.SortStableFunc(dst.devices, func(a, b *Device) int { // the ones being retired first: they release their MAC, their IP and their AP
		return cmp.Compare(retired(b), retired(a))
	})
	p.Conflicts = conflicts(final)

	// links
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
			p.Adds = append(p.Adds, Change{Object: "link", ID: x.ID, Name: name})
		} else if c := different(h, x, "origin"); len(c) > 0 { // the origin belongs to whoever created it
			p.Changes = append(p.Changes, Change{Object: "link", ID: x.ID, Name: name, Fields: c})
		} else {
			continue
		}
		dst.links = append(dst.links, x)
	}
	for _, h := range f.Links {
		if !links[h.ID] {
			name := final[h.A.Device].Name + " – " + final[h.B.Device].Name
			p.Removes = append(p.Removes, Change{Object: "link", ID: h.ID, Name: name})
			dst.remove = append(dst.remove, h.ID)
		}
	}

	// diagram
	x, h := diagramNormal(d.Diagram), diagramNormal(f.Data().Diagram)
	if err := fetchedDiagram(x, final); err != nil {
		return p, dst, err
	}
	if c := different(h, x, "revision", "id"); len(c) > 0 {
		x.Revision = h.Revision
		dst.diagram = &x
		p.Changes = append(p.Changes, Change{Object: "diagram", ID: x.ID, Name: x.Title, Fields: c})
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
	maxPoints = 400 // numbers of a wall segment, or points of an outline
	far       = 100_000
)

// validateFloor: what the floor plan and the layout can draw.
func validateFloor(x Floor) error {
	bad := func(what string) error { return badFile("Floor “%s”: %s", x.ID, what) }
	if x.HeightCm < 100 || x.HeightCm > 2000 {
		return bad("height outside 100 to 2000 cm")
	}
	for _, m := range []*int{x.WidthCm, x.BackgroundCm} {
		if m != nil && (*m < 100 || *m > 100000) {
			return bad("measurements outside 100 to 100000 cm")
		}
	}
	if len(x.Walls) > maxWalls || len(x.Rooms) > maxRooms {
		return bad("too many wall segments or rooms")
	}
	for _, m := range x.Walls {
		if len(m) < 4 || len(m)%2 != 0 || len(m) > maxPoints || !near(m...) {
			return bad("a wall segment is not a line")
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
		n, err1 := text("name", c.Name, 60, false)
		note, err2 := text("note", c.Note, 200, false)
		style, err3 := text("style", c.Style, 20, false)
		if errors.Join(err1, err2, err3) != nil || n != c.Name || note != c.Note || style != c.Style || (c.Color != "" && !color.MatchString(c.Color)) ||
			!near(c.X, c.Y, c.Width, c.Depth) || c.Width < 0 || c.Depth < 0 || !points(c.Points, 3) || !pair(c.Label) || !pair(c.Lying) {
			return bad("a room can't be drawn")
		}
	}
	n, err := text("stairsName", x.Drawing.NameStairs, 60, false)
	if err != nil || n != x.Drawing.NameStairs || !points(x.Drawing.Stairs, 3) || !points(x.Drawing.Entrance, 2) {
		return bad("the stairs or the entrance can't be drawn")
	}
	return nil
}

func near(v ...float64) bool {
	return finite(v...) && !slices.ContainsFunc(v, func(x float64) bool { return x < -far || x > far })
}

// fetched: a device from the file, validated as if it were being enrolled.
func fetched(e *Device, floors map[string]bool) (*Device, error) {
	if !ids.Valid(e.ID) || !slices.Contains([]string{Approved, InUse, Retired}, e.Stage) || (e.ToReplaces != nil && !ids.Valid(*e.ToReplaces)) {
		return nil, badFile("Device with an id or stage that can't be understood: %q", e.ID)
	}
	l := []NewInterface{}
	for _, i := range e.Interfaces {
		if !ids.Valid(i.ID) {
			return nil, badFile("Interface without id in %q", e.Name)
		}
		if i.MAC != nil {
			mode := i.IPMode
			l = append(l, NewInterface{MAC: *i.MAC, IPMode: &mode, IP: i.ExpectedIP, IPSets: true})
		} else if err := i.validateIP(); err != nil { // enrolling validates the MAC ones
			return nil, err
		}
	}
	if e.Location != nil && !floors[e.Location.Floor] {
		return nil, badFile("“%s” is on a floor the file doesn't carry", e.Name)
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
			if o := macs[m]; o != nil {
				r = append(r, Change{Object: "device", ID: e.ID, Name: e.Name, Fields: []string{"interfaces.mac"}, Message: "MAC " + m + " already belongs to “" + o.Name + "”",
					Text: &texts.Text{Key: "import.conflict.mac", Data: map[string]any{"mac": m, "from": o.Name}}})
			}
			macs[m] = e
		}
		for _, i := range e.Interfaces {
			if i.ExpectedIP == nil || (i.IPMode != "fixed" && i.IPMode != "reservation") {
				continue
			}
			if o := ips[*i.ExpectedIP]; o != nil && o != e {
				r = append(r, Change{Object: "device", ID: e.ID, Name: e.Name, Fields: []string{"interfaces.expectedIp"}, Message: "IP " + *i.ExpectedIP + " already belongs to “" + o.Name + "”",
					Text: &texts.Text{Key: "import.conflict.ip", Data: map[string]any{"ip": *i.ExpectedIP, "from": o.Name}}})
			}
			ips[*i.ExpectedIP] = e
		}
		if e.NetworkRole.AP != nil {
			k := strings.ToLower(*e.NetworkRole.AP)
			if o := aps[k]; o != nil {
				r = append(r, Change{Object: "device", ID: e.ID, Name: e.Name, Fields: []string{"networkRole.ap"}, Message: "“" + o.Name + "” is already AP " + *e.NetworkRole.AP,
					Text: &texts.Text{Key: "import.conflict.ap", Data: map[string]any{"ap": *e.NetworkRole.AP, "from": o.Name}}})
			}
			aps[k] = e
		}
	}
	return r
}

func fetchedLink(x Link, final map[string]*Device, ya map[string]bool) error {
	if !ids.Valid(x.ID) || ya[x.ID] || !slices.Contains([]string{"cable", "wifi", "logical"}, x.Type) || !slices.Contains([]string{"manual", "discovered"}, x.Origin) ||
		x.A.Device == x.B.Device || final[x.A.Device] == nil || final[x.B.Device] == nil {
		return badFile("Duplicate link, one that can't be understood, or one with a device the file doesn't carry")
	}
	for _, p := range []*string{x.A.Port, x.B.Port} {
		if p != nil {
			if t, err := text("port", *p, 32, true); err != nil || t != *p {
				return badFile("Link with an invalid port")
			}
		}
	}
	return nil
}

func fetchedDiagram(d Diagram, final map[string]*Device) error {
	t, err := text("title", d.Title, 60, true)
	if d.ID != Main || err != nil || t != d.Title || len(d.Groups) > maxGroups {
		return badFile("The diagram can't be understood")
	}
	groups := map[string]bool{}
	for _, g := range d.Groups {
		if t, err := text("title", g.Title, 60, false); err != nil || t != g.Title || !color.MatchString(g.Color) || !ids.Valid(g.ID) || groups[g.ID] ||
			!finite(g.X, g.Y, g.Width, g.Height) || g.Width < 0 || g.Height < 0 {
			return badFile("Invalid or duplicate diagram group")
		}
		groups[g.ID] = true
	}
	ya := map[string]bool{}
	for _, n := range d.Nodes {
		if final[n.Device] == nil || ya[n.Device] || !finite(n.X, n.Y) || (n.Group != nil && !groups[*n.Group]) {
			return badFile("Invalid or duplicate diagram node, or one from a device the file doesn't carry")
		}
		ya[n.Device] = true
	}
	return nil
}

// fetch writes the destination.
func (c *change) fetch(d destination) error {
	if d.network != nil {
		j, err := json.Marshal(d.network)
		if err != nil {
			return err
		}
		if err := c.exec("INSERT OR REPLACE INTO settings VALUES ('network', ?)", string(j)); err != nil {
			return err
		}
		c.other = true
	}
	if d.floors != nil {
		if err := c.exec("DELETE FROM floors"); err != nil {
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
	for _, e := range d.devices { // they release their interfaces: swapping cards doesn't collide with itself
		if err := c.exec("DELETE FROM interfaces WHERE device = ?", e.ID); err != nil {
			return err
		}
	}
	for _, e := range d.devices {
		before := c.f.byID[e.ID]
		summary := "Imported " + e.Name
		if before != nil {
			summary = "Imported changes to " + e.Name
			if e.Stage == Retired && before.Stage != Retired {
				if err := c.removed(e.ID); err != nil {
					return err
				}
				summary = "Retired " + e.Name + " on import"
			}
		}
		if err := c.setDevice(e, summary); err != nil {
			return err
		}
	}
	for _, id := range d.remove {
		if err := c.deleteLink(id, "Removed a link on import"); err != nil {
			return err
		}
	}
	for _, x := range d.links {
		if err := c.setLink(x, "Imported a link"); err != nil {
			return err
		}
	}
	if d.diagram != nil {
		return c.setDiagram(*d.diagram, "Imported the diagram")
	}
	return nil
}
