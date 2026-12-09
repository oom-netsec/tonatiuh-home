package server

import (
	"testing"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventory"
)

func TestLayout(t *testing.T) {
	b := newBench(t)
	b.fill()
	for _, role := range []string{"admin", "lector", "pared"} {
		var m api.Layout
		b.good(req{method: "GET", rpath: "/api/v1/casa/maqueta", role: role}, &m)
		if len(m.Floors) != 1 || len(m.Floors[0].Rooms) != 2 || m.Lot[0] != 800 || m.Lot[1] != 1000 || len(m.Floors[0].Rooms[0].Polygon) != 5 || len(m.Floors[0].Rooms[1].Polygon) != 4 {
			t.Fatalf("%+v", m)
		}
		if p := m.Floors[0]; p.Stairs == nil || p.In == nil || p.Rooms[1].Note == nil || p.Rooms[0].Open {
			t.Errorf("%+v", p)
		}
	}
	w := b.ask(req{method: "GET", rpath: "/api/v1/casa/maqueta"})
	if w.Code != 401 || w.Header().Get("Cache-Control") != "no-store" {
		t.Error(w.Code, w.Header())
	}
}

func TestTypeOfRoom(t *testing.T) {
	for _, c := range []struct {
		n, style, note, typ string
		open                bool
	}{{"Escalera", "", "", "escalera", false}, {"Pasillo de arriba", "", "", "pasillo", false}, {"Terraza", "pergola", "", "terraza", true}, {"Garage", "", "", "cochera", true}, {"Patio", "", "Sin techo", "cuarto", true}, {"Sala", "punteado", "", "cuarto", true}, {"Cocina", "", "antes jardín", "cuarto", false}} {
		if typ, open := roomType(inventory.Room{Name: c.n, Style: c.style, Note: c.note}); typ != c.typ || open != c.open {
			t.Error(c, typ, open)
		}
	}
}
