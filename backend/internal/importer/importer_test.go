package importer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
)

func convertFiles(t *testing.T, inv, home string) *Result {
	t.Helper()
	i, err := os.Open(inv)
	if err != nil {
		t.Fatal(err)
	}
	defer i.Close()
	c, err := os.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, err := Convert(i, c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func save(t *testing.T, r *Result) *inventory.Inventory {
	t.Helper()
	ctx := context.Background()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	v, err := inventory.Open(ctx, b, auditlog.New(b, "", time.Now), time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Import(ctx, inventory.Actor{Who: "importer", Since: "127.0.0.1"}, r.Import); err != nil {
		t.Fatal(err)
	}
	if err := v.Import(ctx, inventory.Actor{}, r.Import); err == nil {
		t.Fatal("imported twice")
	}
	return v
}

// TestMatters does what «core -import» does with the previous app's files: convert, import into the inventory (which refuses any value
// that isn't 0.4's) and write the executor's protected-ports file.
func TestMatters(t *testing.T) {
	r := convertFiles(t, "testdata/inventario.yaml", "testdata/casa.yaml")
	f := save(t, r).Snapshot()
	if len(f.Devices) != 10 || len(f.Links) != 2 || len(f.Visible(f.Diagrams[inventory.Main])) != 8 || len(f.Floors) != 2 || len(r.Notices) != 1 {
		t.Fatalf("%d devices, %d links, %v", len(f.Devices), len(f.Links), r.Notices)
	}
	de := func(m string) *inventory.Device { return f.FromMAC("00:00:5e:00:53:" + m) }
	if e := de("01"); e.Type != "modem" || e.FixedIP() != "192.0.2.1" || !e.NetworkRole.FixedPoint || e.Location.Label[1] != 42 {
		t.Fatalf("%+v", e)
	}
	if e := de("02"); e.Rule() != "switch" || !e.NetworkRole.SyslogSender {
		t.Fatalf("%+v", e)
	}
	if e := f.FromAP("arriba"); e != de("04") || !e.Monitoring.PurposeToTurnsoff || *f.APFloor("Arriba") != "p1" {
		t.Fatalf("%+v", e)
	}
	if e := de("10"); e.Type != "dvr" || len(e.Streams) != 4 || *e.Streams[3].Channel != 4 || e.Monitoring.Type != "source" {
		t.Fatalf("%+v", e)
	}
	if e := de("81"); e.Monitoring.Type != "tcp" || *e.Monitoring.Port != 4070 || e.FixedIP() != "" {
		t.Fatalf("%+v", e)
	}
	if e := de("aa"); !e.NetworkRole.Presence || e.Type != "phone" || len(f.Presence()) != 1 {
		t.Fatalf("%+v", e)
	}
	if f.Name("00:00:5e:00:53:70") != "" || de("70").Stage != inventory.Approved {
		t.Fatal("«sin identificar» is not a name")
	}
	if p := f.Floors[0]; p.Rooms[0].Width != 300 || len(p.Walls) != 2 {
		t.Fatalf("%+v", p)
	}
	j, err := json.Marshal(r.Protected) // as cmd/core writes it; the executor reads it as orders.Protected
	if err != nil {
		t.Fatal(err)
	}
	var prot map[string]orders.Protected
	if err := json.Unmarshal(j, &prot); err != nil {
		t.Fatal(err)
	}
	if p := prot["Gi0/7"]; strings.Join(p.Blocks, " ") != "off cable_test" || len(prot["Gi0/8"].Blocks) != 0 || prot["Gi0/8"].Warning != "se corta internet" ||
		strings.Join(prot["Gi0/8"].VPNBlocks, " ") != "off" {
		t.Fatalf("%s", j)
	}
	if f.Network.DHCPSince != "192.0.2.71" || f.Network.Until != 90 {
		t.Fatalf("%+v", f.Network)
	}
}
