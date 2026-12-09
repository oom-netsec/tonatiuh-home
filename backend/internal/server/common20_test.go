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

// «Dispositivos comunes»: lo llena el núcleo con los equipos personales sin nodo (los nuevos ya no reciben uno) y los «otro»
// vistos por Wi-Fi; va debajo de los grupos; no se guarda; arrastrar uno a otro grupo lo saca, y un nodo con su id no se guarda.
func TestCommonDevices(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	enroll := func(name, typ, m string) string {
		var e struct{ Id string }
		b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": name, "tipo": typ, "macs": []string{m}}}, &e)
		return e.Id
	}
	// dos aprobados desde «por aprobar» (sin nodo, «otro»): uno visto por Wi-Fi, otro solo por cable
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:30", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:31"}}}}}, 0)
	if err := b.s.Inventory.Approve(ctx, inventory.Actor{Who: "admin", Since: "127.0.0.1"}, []string{"00:00:5e:00:53:30", "00:00:5e:00:53:31"}, func(string) (inventory.Seen, bool) { return inventory.Seen{}, true }); err != nil {
		t.Fatal(err)
	}
	f := b.s.Inventory.Snapshot()
	wifi, cable := f.FromMAC("00:00:5e:00:53:30").ID, f.FromMAC("00:00:5e:00:53:31").ID
	done := enroll("Bocina a mano", "otro", "00:00:5e:00:53:32")       // dado de alta a mano: recibe nodo como siempre
	retired := enroll("Tableta vieja", "tableta", "00:00:5e:00:53:33") // personal y retirada: no va al automático
	if _, err := b.s.Inventory.Retire(ctx, inventory.Actor{Who: "admin", Since: "127.0.0.1"}, retired); err != nil {
		t.Fatal(err)
	}
	var d api.Diagram
	b.good(req{method: "GET", rpath: "/api/v1/red/diagramas/principal", role: "lector"}, &d)
	g, n := automatic(d)
	var in []string
	if g.Devices != nil {
		for _, e := range *g.Devices {
			in = append(in, e.String())
		}
	}
	if n != 1 || g.Id.String() != commonId || g.Title != "Dispositivos comunes" || g.Texts == nil || (*g.Texts)["titulo"].Key != "diagrama.grupo.comunes" || g.Height != 0 ||
		!slices.Contains(in, ids["Teléfono"]) || !slices.Contains(in, ids["PC"]) || !slices.Contains(in, wifi) || slices.Contains(in, cable) || slices.Contains(in, ids["HP"]) || slices.Contains(in, done) || slices.Contains(in, retired) {
		t.Fatalf("%+v %v", g, in)
	}
	if in[0] != wifi { // por nombre: el aprobado se llama «00:00:5e:00:53:30» (sin fabricante), luego «PC» y «Teléfono»
		t.Fatal("orden:", in)
	}
	for _, x := range d.Nodes {
		if slices.Contains(in, x.Device.String()) {
			t.Fatal("con nodo y en el automático:", x)
		}
	}
	// un grupo del dueño; el automático va debajo
	home := "0197a000-0000-7000-8000-0000000000aa"
	nodes := []map[string]any{}
	for _, x := range d.Nodes {
		nodes = append(nodes, map[string]any{"equipo": x.Device, "x": x.X, "y": x.And, "grupo": nil})
	}
	nodes = append(nodes, map[string]any{"equipo": ids["Teléfono"], "x": 10, "y": 10, "grupo": home}, // arrastrado a Hogar
		map[string]any{"equipo": ids["PC"], "x": 10, "y": 500, "grupo": commonId}) // dejado en el automático: no se guarda
	groups := []map[string]any{{"id": home, "titulo": "Hogar", "color": "#dbeafe", "x": 20, "y": 0, "ancho": 500, "alto": 300},
		{"id": commonId, "titulo": "Dispositivos comunes", "color": "#e5e7eb", "x": 0, "y": 0, "ancho": 1, "alto": 1, "automatico": true}} // se ignora
	var d2 api.Diagram
	b.good(req{method: "PUT", rpath: "/api/v1/red/diagramas/principal", role: "admin", body: map[string]any{"revision": d.Revision, "nodos": nodes, "grupos": groups}}, &d2)
	d = d2
	g, n = automatic(d)
	in = nil
	for _, e := range *g.Devices {
		in = append(in, e.String())
	}
	if n != 1 || len(d.Groups) != 2 || slices.Contains(in, ids["Teléfono"]) || !slices.Contains(in, ids["PC"]) || g.And < 300 || g.X != 20 || g.Width < 400 {
		t.Fatalf("tras guardar: %+v %v %d tel=%s pc=%s", g, in, len(d.Groups), ids["Teléfono"], ids["PC"])
	}
	if slices.ContainsFunc(d.Nodes, func(x api.Node) bool { return x.Device.String() == ids["PC"] }) {
		t.Fatal("se guardó el nodo dentro del automático")
	}
}

func (b *bench) diagram20() (api.Diagram, []string) {
	var d api.Diagram
	b.good(req{method: "GET", rpath: "/api/v1/red/diagramas/principal", role: "lector"}, &d)
	g, _ := automatic(d)
	var in []string
	for _, e := range *g.Devices {
		in = append(in, e.String())
	}
	return d, in
}

func withNode(d api.Diagram, id string) bool {
	return slices.ContainsFunc(d.Nodes, func(n api.Node) bool { return n.Device.String() == id })
}

// Un equipo sin nodo que deja de caber en el automático (una tableta que pasa a tv; un «otro» que deja de
// verse por Wi-Fi) queda «fuera del diagrama», un estado previsto del editor: sigue en la lista de equipos vigentes, sin nodo, y nadie
// se lo pone solo. Leer el diagrama nunca escribe.
func TestOutsideOfDiagramWithoutNodeOnly(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	actor := inventory.Actor{Who: "admin", Since: "127.0.0.1"}
	current := func(id string) bool {
		var l struct{ Data []struct{ Id string } }
		b.good(req{method: "GET", rpath: "/api/v1/equipos?limite=500", role: "lector"}, &l)
		return slices.ContainsFunc(l.Data, func(x struct{ Id string }) bool { return x.Id == id })
	}
	// A: el Teléfono (sin nodo) pasa a tv, editado por la API
	e := b.s.Inventory.Snapshot().Device(ids["Teléfono"])
	b.good(req{method: "PATCH", rpath: "/api/v1/equipos/" + e.ID, role: "admin", body: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": e.Name, "tipo": "tv"}}}, nil)
	d, in := b.diagram20()
	if slices.Contains(in, ids["Teléfono"]) || withNode(d, ids["Teléfono"]) || !current(ids["Teléfono"]) {
		t.Fatal("la tv: ni en el automático, ni con nodo, y en la lista:", in)
	}
	// C: un «otro» aprobado, visto por Wi-Fi, luego solo por cable
	b.passes(2 * time.Minute)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:30", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	if err := b.s.Inventory.Approve(ctx, actor, []string{"00:00:5e:00:53:30"}, func(string) (inventory.Seen, bool) { return inventory.Seen{}, true }); err != nil {
		t.Fatal(err)
	}
	other := b.s.Inventory.Snapshot().FromMAC("00:00:5e:00:53:30").ID
	if d, in = b.diagram20(); !slices.Contains(in, other) || withNode(d, other) {
		t.Fatal("el «otro» por Wi-Fi no está en el automático:", in)
	}
	b.passes(5 * time.Minute)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:30"}}}}}, 0)
	before := b.s.Inventory.Snapshot().Diagrams["principal"].Revision
	if d, in = b.diagram20(); slices.Contains(in, other) || withNode(d, other) || !current(other) {
		t.Fatal("el «otro» que dejó el Wi-Fi: fuera del diagrama y en la lista:", in)
	}
	if d.Revision != before || b.s.Inventory.Snapshot().Diagrams["principal"].Revision != before {
		t.Fatal("se escribió el diagrama:", before, d.Revision)
	}
}

// El dueño quita la HP del diagrama y guarda; tras una vuelta de lecturas sigue sin nodo y la revisión no sube (nada
// se la vuelve a poner: su siguiente guardado no da 409).
func TestRemoveOfDiagramRespects(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	d, _ := b.diagram20()
	var nodes []map[string]any
	for _, x := range d.Nodes {
		if x.Device.String() != ids["HP"] {
			nodes = append(nodes, map[string]any{"equipo": x.Device, "x": x.X, "y": x.And, "grupo": nil})
		}
	}
	var d2 api.Diagram
	b.good(req{method: "PUT", rpath: "/api/v1/red/diagramas/principal", role: "admin", body: map[string]any{"revision": d.Revision, "nodos": nodes, "grupos": []any{}}}, &d2)
	b.passes(2 * time.Minute)
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	b.batch(reading.Switch, reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/6", State: "arriba", MACs: []reading.MACPort{{MAC: mac(6)}}}}}, 0)
	d3, _ := b.diagram20()
	if withNode(d3, ids["HP"]) || d3.Revision != d2.Revision {
		t.Fatal("le volvieron a poner nodo a la HP:", d2.Revision, d3.Revision)
	}
}

// Soltar en el automático uno que no cabe: 400 y nada se guarda; uno que cabe vuelve a él.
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
			r = append(r, map[string]any{"equipo": x.Device, "x": x.X, "y": x.And, "grupo": g})
		}
		return r
	}
	w := b.ask(req{method: "PUT", rpath: "/api/v1/red/diagramas/principal", role: "admin", body: map[string]any{"revision": d.Revision, "nodos": nodes(map[string]string{ids["HP"]: commonId}), "grupos": []any{}}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "error.diagrama.solo_comunes") || !strings.Contains(w.Body.String(), `"codigo":"solo_comunes"`) {
		t.Fatal(w.Code, w.Body)
	}
	if d2, _ := b.diagram20(); d2.Revision != d.Revision || !withNode(d2, ids["HP"]) {
		t.Fatal("se guardó algo")
	}
}
