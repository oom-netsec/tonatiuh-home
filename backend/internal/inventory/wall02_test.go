package inventory

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
)

func floorsList(f *Snapshot) string {
	var l []string
	for _, p := range f.Floors {
		l = append(l, p.ID+":"+p.Title)
	}
	return strings.Join(l, " ")
}

// 0.2, Wall from scratch: an empty floor with a name, order and measurements; it is edited, reordered and removed (its devices lose their location).
func TestFloorsSinceZero(t *testing.T) {
	v, bit, _ := open(t)
	e := create(t, v, "Cámara", 1) // on pb
	p, err := v.CreateFloor(ctx, yo, NewFloor{Title: "Planta alta", WidthCm: 800, BackgroundCm: 1000})
	if err != nil || p.ID == "" || p.ID == "pb" || *p.WidthCm != 800 || *p.BackgroundCm != 1000 || len(p.Rooms) != 0 {
		t.Fatal(p, err)
	}
	if floorsList(v.Snapshot()) != "pb:Planta baja "+p.ID+":Planta alta" {
		t.Fatal("at the end if no order is given:", floorsList(v.Snapshot()))
	}
	zero := 0
	if _, err := v.EditFloor(ctx, yo, p.ID, NewFloor{Title: "Arriba", Order: &zero, WidthCm: 900, BackgroundCm: 1000}); err != nil {
		t.Fatal(err)
	}
	if floorsList(v.Snapshot()) != p.ID+":Arriba pb:Planta baja" {
		t.Fatal("the others shift:", floorsList(v.Snapshot()))
	}
	if _, err := v.EditFloor(ctx, yo, "no-hay", NewFloor{Title: "x", WidthCm: 100, BackgroundCm: 100}); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Fatal(err)
	}
	if err := v.RemoveFloor(ctx, yo, "pb"); err != nil {
		t.Fatal(err)
	}
	if floorsList(v.Snapshot()) != p.ID+":Arriba" || v.Snapshot().Device(e.ID).Location != nil {
		t.Fatal("removed, and its device lost its location", floorsList(v.Snapshot()), v.Snapshot().Device(e.ID).Location)
	}
	for range 7 {
		if _, err := v.CreateFloor(ctx, yo, NewFloor{Title: "other", WidthCm: 100, BackgroundCm: 100}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.CreateFloor(ctx, yo, NewFloor{Title: "noveno", WidthCm: 100, BackgroundCm: 100}); fault.From(err) == nil || fault.From(err).HTTP != 409 {
		t.Fatal("at most 8", err)
	}
	var trace strings.Builder
	bit.Export(ctx, &trace)
	if !strings.Contains(trace.String(), "inventory: floor") {
		t.Fatal("it stays in the audit log", trace.String())
	}
}

// Importing the floors: replaces the geometry, keeps the background of the ones that remain and leaves the devices of the ones that go without a location.
func TestImportFloors(t *testing.T) {
	v, _, _ := open(t)
	e := create(t, v, "Cámara", 1)
	if err := v.SetBackground(ctx, yo, "pb", &Background{Type: "image/png", Bytes: 10, Changed: time.Unix(1_800_000_000, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	new := []Floor{{ID: "pb", Title: "Planta baja", HeightCm: 260, Rooms: []Room{{Name: "Estancia", Width: 300, Depth: 250}}}, {ID: "p1", Title: "Planta alta", HeightCm: 260}}
	if err := v.ImportFloors(ctx, yo, new); err != nil {
		t.Fatal(err)
	}
	f := v.Snapshot()
	if len(f.Floors) != 2 || f.Floors[0].Background == nil || f.Floors[0].Background.Bytes != 10 || len(f.Floors[0].Rooms) != 1 || f.Device(e.ID).Location == nil {
		t.Fatal("pb keeps its background and its device", f.Floors)
	}
	if err := v.ImportFloors(ctx, yo, []Floor{{ID: "p1", Title: "Planta alta", HeightCm: 260}}); err != nil {
		t.Fatal(err)
	}
	if f := v.Snapshot(); len(f.Floors) != 1 || f.Device(e.ID).Location != nil {
		t.Fatal("pb went away: its device loses its location", f.Floors)
	}
	for _, bad := range [][]Floor{{{ID: "P B", Title: "x"}}, {{ID: "a", Title: ""}}, {{ID: "a", Title: "x"}, {ID: "a", Title: "y"}}} {
		if err := v.ImportFloors(ctx, yo, bad); fault.From(err) == nil || fault.From(err).HTTP != 400 {
			t.Error(bad, err)
		}
	}
	if err := v.RemoveBackground(ctx, yo, "p1"); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Fatal("no background to remove", err)
	}
}
