package inventory

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
)

func TestSetLabels(t *testing.T) {
	bd, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bd.Close() })
	inv, err := Open(ctx, bd, auditlog.New(bd, "", time.Now), time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	c := func(n string, a ...float64) Room {
		return Room{Name: n, Width: 1, Depth: 1, Color: "#fff", Lying: a}
	}
	if err := inv.Import(ctx, yo, Import{Network: Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: Diagram{ID: Main, Title: "x", Nodes: []Node{}, Groups: []Group{}},
		Floors: []Floor{{ID: "pb", Title: "PB", Rooms: []Room{c("Sala"), c("Baño"), c("Baño"), c("Cocina", 1, 2)}}, {ID: "p1", Title: "P1", Rooms: []Room{c("Sala")}}}}); err != nil {
		t.Fatal(err)
	}
	before := inv.Snapshot()
	if n, bad, err := inv.SetLabels(ctx, yo, []Label{{"pb", "Sala", []float64{5, 6}}, {"pb", "Oficina", []float64{1, 1}}, {"pb", "Baño", []float64{1, 1}}, {"p1", "Sala", []float64{1}}}); err != nil || n != 0 || len(bad) != 3 || !strings.Contains(strings.Join(bad, "|"), "2 share") {
		t.Fatal(n, bad, err)
	}
	if !reflect.DeepEqual(before.Floors, inv.Snapshot().Floors) {
		t.Fatal("it wrote even though they didn't match")
	}
	for i, assigned := range []int{1, 0} { // repeating it changes nothing
		n, bad, err := inv.SetLabels(ctx, yo, []Label{{"pb", "Sala", []float64{5, 6}}, {"pb", "Cocina", []float64{9, 9}}})
		if err != nil || n != assigned || len(bad) != 0 {
			t.Fatal(i, n, bad, err)
		}
	}
	p := inv.Snapshot().Floors
	if !reflect.DeepEqual(p[0].Rooms[0].Lying, []float64{5, 6}) || !reflect.DeepEqual(p[0].Rooms[3].Lying, []float64{1, 2}) || p[1].Rooms[0].Lying != nil {
		t.Fatalf("%+v", p)
	}
	p[0].Rooms[0].Lying = nil
	if !reflect.DeepEqual(before.Floors[0].Rooms[0], p[0].Rooms[0]) {
		t.Error("something else changed", p[0].Rooms[0])
	}
}
