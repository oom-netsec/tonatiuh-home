package server

import (
	"testing"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventory"
)

func TestLayout(t *testing.T) {
	b := newBench(t)
	b.fill()
	for _, role := range []string{"admin", "viewer", "wall"} {
		var m api.Layout
		b.good(req{method: "GET", rpath: "/api/v1/home/layout", role: role}, &m)
		if len(m.Floors) != 1 || len(m.Floors[0].Rooms) != 2 || m.Lot[0] != 800 || m.Lot[1] != 1000 || len(m.Floors[0].Rooms[0].Polygon) != 5 || len(m.Floors[0].Rooms[1].Polygon) != 4 {
			t.Fatalf("%+v", m)
		}
		if p := m.Floors[0]; p.Stairs == nil || p.Entrance == nil || p.Rooms[1].Note == nil || p.Rooms[0].Open {
			t.Errorf("%+v", p)
		}
	}
	w := b.ask(req{method: "GET", rpath: "/api/v1/home/layout"})
	if w.Code != 401 || w.Header().Get("Cache-Control") != "no-store" {
		t.Error(w.Code, w.Header())
	}
}

func TestTypeOfRoom(t *testing.T) {
	for _, c := range []struct {
		n, style, note, typ string
		open                bool
	}{{n: "Escalera", style: "", note: "", typ: "stairs", open: false}, {n: "Pasillo de arriba", style: "", note: "", typ: "hallway", open: false}, {n: "Terraza", style: "pergola", note: "", typ: "terrace", open: true}, {n: "Garage", style: "", note: "", typ: "garage", open: true}, {n: "Patio", style: "", note: "Sin techo", typ: "room", open: true}, {n: "Sala", style: "punteado", note: "", typ: "room", open: true}, {n: "Cocina", style: "", note: "antes jardín", typ: "room", open: false}} {
		if typ, open := roomType(inventory.Room{Name: c.n, Style: c.style, Note: c.note}); typ != c.typ || open != c.open {
			t.Error(c, typ, open)
		}
	}
}
