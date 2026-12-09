package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/migrations"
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
	if err := v.Import(ctx, inventory.Actor{Who: "importador", Since: "127.0.0.1"}, r.Import); err != nil {
		t.Fatal(err)
	}
	if err := v.Import(ctx, inventory.Actor{}, r.Import); err == nil {
		t.Fatal("se importó dos veces")
	}
	return v
}

func TestMatters(t *testing.T) {
	r := convertFiles(t, "testdata/inventario.yaml", "testdata/casa.yaml")
	f := save(t, r).Snapshot()
	if len(f.Devices) != 10 || len(f.Links) != 2 || len(f.Visible(f.Diagrams["principal"])) != 8 || len(f.Floors) != 2 || len(r.Notices) != 1 {
		t.Fatalf("%d equipos, %d enlaces, %v", len(f.Devices), len(f.Links), r.Notices)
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
	if e := de("10"); e.Type != "dvr" || len(e.Streams) != 4 || *e.Streams[3].Channel != 4 || e.Monitoring.Type != "fuente" {
		t.Fatalf("%+v", e)
	}
	if e := de("81"); e.Monitoring.Type != "tcp" || *e.Monitoring.Port != 4070 || e.FixedIP() != "" {
		t.Fatalf("%+v", e)
	}
	if e := de("aa"); !e.NetworkRole.Presence || e.Type != "telefono" || len(f.Presence()) != 1 {
		t.Fatalf("%+v", e)
	}
	if f.Name("00:00:5e:00:53:70") != "" || de("70").Stage != inventory.Approved {
		t.Fatal("«sin identificar» no es un nombre")
	}
	if p := f.Floors[0]; p.Rooms[0].Width != 300 || len(p.Walls) != 2 {
		t.Fatalf("%+v", p)
	}
	if p := r.Protected["Gi0/7"]; strings.Join(p.Blocks, " ") != "apagar probar_cable" || len(r.Protected["Gi0/8"].Blocks) != 0 || r.Protected["Gi0/8"].Warning != "se corta internet" {
		t.Fatalf("%+v", p)
	}
	if f.Network.DHCPSince != "192.0.2.71" || f.Network.Until != 90 {
		t.Fatalf("%+v", f.Network)
	}
}
