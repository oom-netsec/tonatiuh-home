package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
)

const commonId = "00000000-0000-4000-8000-00000000c0e5"

func automatic(d api.Diagram) (api.Group, int) {
	n, r := 0, api.Group{}
	for _, g := range d.Groups {
		if g.Automatic != nil && *g.Automatic {
			n, r = n+1, g
		}
	}
	return r, n
}

// «Everyday devices»: the core fills it with the personal devices without a node (new ones no longer get one) and the «other»
// ones seen over Wi-Fi; it goes below the groups; it isn't saved; dragging one to another group takes it out, and a node with its id
// isn't saved.
func TestCommonDevices(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	enroll := func(name, typ, m string) string {
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": name, "type": typ, "macs": []string{m}}}, &e)
		return e.Id
	}
	// two approved from «pending» (no node, «other»): one seen over Wi-Fi, another only by cable
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:30", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:31"}}}}}, 0)
	if err := b.s.Inventory.Approve(ctx, inventory.Actor{Who: "admin", Since: "127.0.0.1"}, []string{"00:00:5e:00:53:30", "00:00:5e:00:53:31"}, func(string) (inventory.Seen, bool) { return inventory.Seen{}, true }); err != nil {
		t.Fatal(err)
	}
	f := b.s.Inventory.Snapshot()
	wifi, cable := f.FromMAC("00:00:5e:00:53:30").ID, f.FromMAC("00:00:5e:00:53:31").ID
	done := enroll("Bocina a mano", "other", "00:00:5e:00:53:32")     // enrolled by hand: gets a node as always
	retired := enroll("Tableta vieja", "tablet", "00:00:5e:00:53:33") // personal and retired: doesn't go to the automatic one
	if _, err := b.s.Inventory.Retire(ctx, inventory.Actor{Who: "admin", Since: "127.0.0.1"}, retired); err != nil {
		t.Fatal(err)
	}
	var d api.Diagram
	b.good(req{method: "GET", rpath: "/api/v1/network/diagrams/main", role: "viewer"}, &d)
	g, n := automatic(d)
	var en []string
	if g.Devices != nil {
		for _, e := range *g.Devices {
			en = append(en, e.String())
		}
	}
	if n != 1 || g.Id.String() != commonId || g.Title != "Everyday devices" || g.Texts == nil || (*g.Texts)["title"].Key != "diagram.group.common" || g.Height != 0 ||
		!slices.Contains(en, ids["Teléfono"]) || !slices.Contains(en, ids["PC"]) || !slices.Contains(en, wifi) || slices.Contains(en, cable) || slices.Contains(en, ids["HP"]) || slices.Contains(en, done) || slices.Contains(en, retired) {
		t.Fatalf("%+v %v", g, en)
	}
	if en[0] != wifi { // by name: the approved one is called «00:00:5e:00:53:30» (no vendor), then «PC» and «Teléfono»
		t.Fatal("order:", en)
	}
	for _, x := range d.Nodes {
		if slices.Contains(en, x.Device.String()) {
			t.Fatal("with a node and in the automatic one:", x)
		}
	}
	// a group of the owner's; the automatic one goes below
	home := "0197a000-0000-7000-8000-0000000000aa"
	nodes := []map[string]any{}
	for _, x := range d.Nodes {
		nodes = append(nodes, map[string]any{"device": x.Device, "x": x.X, "y": x.Y, "group": nil})
	}
	nodes = append(nodes, map[string]any{"device": ids["Teléfono"], "x": 10, "y": 10, "group": home}, // dragged to Hogar
		map[string]any{"device": ids["PC"], "x": 10, "y": 500, "group": commonId}) // left in the automatic one: not saved
	groups := []map[string]any{{"id": home, "title": "Hogar", "color": "#dbeafe", "x": 20, "y": 0, "width": 500, "height": 300},
		{"id": commonId, "title": "Everyday devices", "color": "#e5e7eb", "x": 0, "y": 0, "width": 1, "height": 1, "automatic": true}} // ignored
	var d2 api.Diagram
	b.good(req{method: "PUT", rpath: "/api/v1/network/diagrams/main", role: "admin", body: map[string]any{"revision": d.Revision, "nodes": nodes, "groups": groups}}, &d2)
	d = d2
	g, n = automatic(d)
	en = nil
	for _, e := range *g.Devices {
		en = append(en, e.String())
	}
	if n != 1 || len(d.Groups) != 2 || slices.Contains(en, ids["Teléfono"]) || !slices.Contains(en, ids["PC"]) || g.Y < 300 || g.X != 20 || g.Width < 400 {
		t.Fatalf("after saving: %+v %v %d phone=%s pc=%s", g, en, len(d.Groups), ids["Teléfono"], ids["PC"])
	}
	if slices.ContainsFunc(d.Nodes, func(x api.Node) bool { return x.Device.String() == ids["PC"] }) {
		t.Fatal("the node inside the automatic one was saved")
	}
}

func (b *bench) diagram20() (api.Diagram, []string) {
	var d api.Diagram
	b.good(req{method: "GET", rpath: "/api/v1/network/diagrams/main", role: "viewer"}, &d)
	g, _ := automatic(d)
	var en []string
	for _, e := range *g.Devices {
		en = append(en, e.String())
	}
	return d, en
}

func withNode(d api.Diagram, id string) bool {
	return slices.ContainsFunc(d.Nodes, func(n api.Node) bool { return n.Device.String() == id })
}

// A device without a node that no longer fits the automatic group (a tablet that becomes a tv; an «other» no longer seen
// over Wi-Fi) ends up «outside the diagram», a state the editor expects: it stays in the list of current devices, without a node,
// and nobody gives it one on their own. Reading the diagram never writes.
func TestOutsideOfDiagramWithoutNodeOnly(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	actor := inventory.Actor{Who: "admin", Since: "127.0.0.1"}
	current := func(id string) bool {
		var l struct{ Data []struct{ Id string } }
		b.good(req{method: "GET", rpath: "/api/v1/devices?limit=500", role: "viewer"}, &l)
		return slices.ContainsFunc(l.Data, func(x struct{ Id string }) bool { return x.Id == id })
	}
	// A: the Teléfono (no node) becomes a tv, edited through the API
	e := b.s.Inventory.Snapshot().Device(ids["Teléfono"])
	b.good(req{method: "PATCH", rpath: "/api/v1/devices/" + e.ID, role: "admin", body: map[string]any{"revision": e.Revision, "changes": map[string]any{"name": e.Name, "type": "tv"}}}, nil)
	d, en := b.diagram20()
	if slices.Contains(en, ids["Teléfono"]) || withNode(d, ids["Teléfono"]) || !current(ids["Teléfono"]) {
		t.Fatal("the tv: not in the automatic one, without a node, and in the list:", en)
	}
	// C: an approved «other», seen over Wi-Fi, then only by cable
	b.passes(2 * time.Minute)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:30", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	if err := b.s.Inventory.Approve(ctx, actor, []string{"00:00:5e:00:53:30"}, func(string) (inventory.Seen, bool) { return inventory.Seen{}, true }); err != nil {
		t.Fatal(err)
	}
	other := b.s.Inventory.Snapshot().FromMAC("00:00:5e:00:53:30").ID
	if d, en = b.diagram20(); !slices.Contains(en, other) || withNode(d, other) {
		t.Fatal("the «other» over Wi-Fi isn't in the automatic one:", en)
	}
	b.passes(5 * time.Minute)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "up", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:30"}}}}}, 0)
	before := b.s.Inventory.Snapshot().Diagrams["main"].Revision
	if d, en = b.diagram20(); slices.Contains(en, other) || withNode(d, other) || !current(other) {
		t.Fatal("the «other» that left the Wi-Fi: outside the diagram and in the list:", en)
	}
	if d.Revision != before || b.s.Inventory.Snapshot().Diagrams["main"].Revision != before {
		t.Fatal("the diagram was written:", before, d.Revision)
	}
}

// The owner removes the HP from the diagram and saves; after a round of readings it still has no node and the revision doesn't
// go up (nothing puts it back: its next save doesn't give 409).
func TestRemoveOfDiagramRespects(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	d, _ := b.diagram20()
	var nodes []map[string]any
	for _, x := range d.Nodes {
		if x.Device.String() != ids["HP"] {
			nodes = append(nodes, map[string]any{"device": x.Device, "x": x.X, "y": x.Y, "group": nil})
		}
	}
	var d2 api.Diagram
	b.good(req{method: "PUT", rpath: "/api/v1/network/diagrams/main", role: "admin", body: map[string]any{"revision": d.Revision, "nodes": nodes, "groups": []any{}}}, &d2)
	b.passes(2 * time.Minute)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/6", State: "up", MACs: []reading.MACPort{{MAC: mac(6)}}}}}, 0)
	d3, _ := b.diagram20()
	if withNode(d3, ids["HP"]) || d3.Revision != d2.Revision {
		t.Fatal("the HP got a node again:", d2.Revision, d3.Revision)
	}
}

// Dropping into the automatic group one that doesn't fit: 400 and nothing is saved; one that fits goes back to it.
func TestReleaseCommonInThatNotFits(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	d, _ := b.diagram20()
	nodes := func(groupOf map[string]string) []map[string]any {
		var r []map[string]any
		for _, x := range d.Nodes {
			var g any
			if v, there := groupOf[x.Device.String()]; there {
				g = v
			}
			r = append(r, map[string]any{"device": x.Device, "x": x.X, "y": x.Y, "group": g})
		}
		return r
	}
	w := b.ask(req{method: "PUT", rpath: "/api/v1/network/diagrams/main", role: "admin", body: map[string]any{"revision": d.Revision, "nodes": nodes(map[string]string{ids["HP"]: commonId}), "groups": []any{}}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "error.diagram.common_only") || !strings.Contains(w.Body.String(), `"code":"common_only"`) {
		t.Fatal(w.Code, w.Body)
	}
	if d2, _ := b.diagram20(); d2.Revision != d.Revision || !withNode(d2, ids["HP"]) {
		t.Fatal("something was saved")
	}
}
