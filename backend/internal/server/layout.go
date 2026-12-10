package server

import (
	"context"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventory"
)

// tipoCuarto por su nombre; abierto si no tiene techo.
func roomType(c inventory.Room) (typ string, open bool) {
	typ = "room"
	n := strings.ToLower(c.Name)
	for _, x := range [][2]string{{"stairs", "stairs"}, {"hallway", "hallway"}, {"terrace", "terrace"}, {"garage", "garage"}, {"garaje", "garage"}, {"garage", "garage"}} {
		if strings.Contains(n, x[0]) {
			typ = x[1]
			break
		}
	}
	return typ, c.Style == "punteado" || c.Style == "pergola" || strings.Contains(strings.ToLower(c.Note), "sin techo") || typ == "garage"
}

func point(p []float64) *[]float32 {
	if len(p) != 2 {
		return nil
	}
	return &[]float32{float32(p[0]), float32(p[1])}
}

func points(l [][]float64) [][]float32 {
	r := [][]float32{}
	for _, p := range l {
		if x := point(p); x != nil {
			r = append(r, *x)
		}
	}
	return r
}

// Maqueta de la casa, sin proyectar.
func (s *Server) Layout(context.Context, api.LayoutRequestObject) (api.LayoutResponseObject, error) {
	floors := s.Inventory.Snapshot().Floors
	w, h := measurements(floors...)
	r := api.Layout200JSONResponse{Lot: []float32{float32(w), float32(h)}, Floors: []api.LayoutFloor{}}
	for _, p := range floors {
		x := api.LayoutFloor{Id: p.ID, Title: p.Title, Rooms: []api.LayoutRoom{}}
		for _, c := range p.Rooms {
			pol := points(c.Points)
			if len(pol) < 3 {
				pol = points([][]float64{{c.X, c.Y}, {c.X + c.Width, c.Y}, {c.X + c.Width, c.Y + c.Depth}, {c.X, c.Y + c.Depth}})
			}
			typ, open := roomType(c)
			x.Rooms = append(x.Rooms, api.LayoutRoom{Name: c.Name, Type: api.LayoutRoomType(typ), Open: open, Polygon: pol, Style: text(c.Style), Note: text(c.Note), Label: point(c.Label), Lying: point(c.Lying)})
		}
		if e := points(p.Drawing.Stairs); len(e) >= 3 {
			x.Stairs = &struct {
				Name    string      `json:"name"`
				Polygon [][]float32 `json:"polygon"`
			}{Name: p.Drawing.NameStairs, Polygon: e}
		}
		if e := points(p.Drawing.Entrance); len(e) == 2 {
			x.Entrance = &e
		}
		r.Floors = append(r.Floors, x)
	}
	return r, nil
}
