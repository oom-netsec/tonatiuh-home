package inventory

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/migrations"
)

var (
	ctx = context.Background()
	yo  = Actor{"jefe", "192.0.2.9"}
)

func open(t *testing.T) (*Inventory, *auditlog.AuditLog, *[]string) {
	t.Helper()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	bit := auditlog.New(b, "", time.Now)
	notices := &[]string{}
	if err := b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO floors (id, position, title, height_cm, wall_segments, rooms, drawing) VALUES ('pb', 0, 'Planta baja', 260, '[]', '[]', '{}')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	v, err := Open(ctx, b, bit, time.Now, func(o, id string, r int) { *notices = append(*notices, fmt.Sprintf("%s %d", o, r)) })
	if err != nil {
		t.Fatal(err)
	}
	return v, bit, notices
}

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

func code(err error) int {
	if f := fault.From(err); f != nil {
		return f.HTTP
	}
	return 0
}

func create(t *testing.T, v *Inventory, name string, n int) *Device {
	t.Helper()
	e, err := v.Create(ctx, yo, New{Name: name, Type: "camera", MACs: &[]string{mac(n)}, Location: &Location{Floor: "pb", X: 1, Y: 2}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func seen(string) (Seen, bool) { return Seen{Vendor: "Fabricante Ejemplo"}, true }

func TestEnrollEditAndRevision(t *testing.T) {
	v, bit, notices := open(t)
	e := create(t, v, "Uno", 1)
	if e.Revision != 1 || e.Stage != InUse || v.Snapshot().FromMAC(mac(1)) != e || v.Snapshot().Name(mac(1)) != "Uno" {
		t.Fatalf("%+v", e)
	}
	if n := v.Snapshot().Visible(v.Snapshot().Diagrams[Main]); len(n) != 1 || n[0].Device != e.ID {
		t.Fatalf("it didn't go onto the diagram by itself: %v", n)
	}
	e2, err := v.Edit(ctx, yo, e.ID, 1, &New{Name: "Uno bis", Type: "camera"})
	if err != nil || e2.Name != "Uno bis" || e2.Revision != 2 || e2.Location == nil || e2.Interfaces[0].ID != e.Interfaces[0].ID {
		t.Fatalf("%+v %v", e2, err)
	}
	if e.Name != "Uno" {
		t.Fatal("the old snapshot changed")
	}
	if _, err := v.Edit(ctx, yo, e.ID, 1, &New{Name: "Otro", Type: "camera"}); code(err) != 409 {
		t.Fatal("it overwrote someone else's change", err)
	}
	if _, err := v.Edit(ctx, yo, e.ID, 2, &New{Name: "Uno bis", Type: "camera"}); err != nil || v.Snapshot().Device(e.ID).Revision != 2 {
		t.Fatal("saving the same thing is not a change")
	}
	p, _ := bit.Page(ctx, 0, 10)
	if len(p) != 2 || p[0].What != "inventory: edit" || !strings.Contains(p[0].Detail, "name") || p[0].Before == nil {
		t.Fatalf("%+v", p)
	}
	if len(*notices) != 3 {
		t.Fatal(*notices)
	}
	if r, _ := v.Revisions(ctx, "device", e.ID, 0, 10); len(r) != 2 || r[0].Before == nil || r[1].Before != nil {
		t.Fatalf("%+v", r)
	}
}

func TestMacIsIdentity(t *testing.T) {
	v, _, _ := open(t)
	e := create(t, v, "Uno", 1)
	if _, err := v.Create(ctx, yo, New{Name: "Dos", Type: "tv", MACs: &[]string{mac(1)}}); code(err) != 409 {
		t.Fatal(err)
	}
	if len(v.Snapshot().Devices) != 1 {
		t.Fatal("left half done")
	}
	if _, err := v.Retire(ctx, yo, e.ID); err != nil {
		t.Fatal(err)
	}
	if v.Snapshot().FromMAC(mac(1)) != nil || len(v.Snapshot().Visible(v.Snapshot().Diagrams[Main])) != 0 {
		t.Fatal("retired and still on the maps")
	}
	two := create(t, v, "Dos", 1)
	if _, err := v.Reactivate(ctx, yo, e.ID); code(err) != 409 {
		t.Fatal("two current devices with the same MAC", err)
	}
	if err := v.Delete(ctx, yo, two.ID, "mal"); code(err) != 409 {
		t.Fatal(err)
	}
	if err := v.Delete(ctx, yo, two.ID, two.Name); err != nil {
		t.Fatal(err)
	}
	r, err := v.Reactivate(ctx, yo, e.ID)
	if err != nil || r.Stage != InUse || len(v.Snapshot().Visible(v.Snapshot().Diagrams[Main])) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestValidations(t *testing.T) {
	v, _, _ := open(t)
	p, k := 0, 5
	rule := "inventada"
	for i, n := range []New{
		{Name: "", Type: "tv"}, {Name: strings.Repeat("x", 41), Type: "tv"}, {Name: "a\x00b", Type: "tv"}, {Name: "a", Type: "nave"},
		{Name: "a", Type: "tv", MACs: &[]string{"00:00:5E:00:53:01"}}, {Name: "a", Type: "tv", MACs: &[]string{mac(1), mac(1)}},
		{Name: "a", Type: "tv", Location: &Location{Floor: "sotano"}}, {Name: "a", Type: "tv", Monitoring: &Monitoring{Type: "tcp"}},
		{Name: "a", Type: "tv", Monitoring: &Monitoring{Type: "tcp", Port: &p}}, {Name: "a", Type: "tv", Monitoring: &Monitoring{Type: "ping", Port: &k}},
		{Name: "a", Type: "tv", NetworkRole: &NetworkRole{Rule: &rule}}, {Name: "a", Type: "tv", Streams: &[]Stream{{Type: "dahua"}}},
	} {
		if _, err := v.Create(ctx, yo, n); code(err) != 400 {
			t.Errorf("%d: %v", i, err)
		}
	}
	if len(v.Snapshot().Devices) != 0 {
		t.Fatal("something was saved")
	}
}

func TestUndoAndRedo(t *testing.T) {
	v, _, _ := open(t)
	e := create(t, v, "Uno", 1)
	v.Edit(ctx, yo, e.ID, 1, &New{Name: "Dos", Type: "camera"})
	revs, _ := v.Revisions(ctx, "device", e.ID, 0, 10)
	r, err := v.Undo(ctx, yo, revs[0].ID)
	if err != nil || v.Snapshot().Device(e.ID).Name != "Uno" || v.Snapshot().Device(e.ID).Revision != 3 || r.ObjectID != e.ID {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := v.Undo(ctx, yo, revs[0].ID); code(err) != 409 {
		t.Fatal("undone twice", err)
	}
	if _, err := v.Undo(ctx, yo, r.ID); err != nil || v.Snapshot().Device(e.ID).Name != "Dos" {
		t.Fatal("redo", err)
	}
	if revs, _ = v.Revisions(ctx, "device", e.ID, 0, 10); revs[len(revs)-2].Undone {
		t.Fatal("redone and still marked as undone")
	}
	v.Edit(ctx, yo, e.ID, v.Snapshot().Device(e.ID).Revision, &New{Name: "Tres", Type: "camera"})
	if _, err := v.Undo(ctx, yo, revs[0].ID); code(err) != 409 {
		t.Fatal("it overwrote a newer change", err)
	}
	if _, err := v.Undo(ctx, yo, "no-hay"); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestDeletedUndoRecoversAll(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	x, err := v.CreateLink(ctx, yo, Link{A: End{Device: a.ID}, B: End{Device: b.ID}, Type: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Delete(ctx, yo, a.ID, a.Name); err != nil || len(v.Snapshot().Links) != 0 {
		t.Fatal(err)
	}
	revs, _ := v.Revisions(ctx, "device", a.ID, 0, 1)
	if _, err := v.Undo(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	f := v.Snapshot()
	if f.Device(a.ID) == nil || len(f.Links) != 1 || f.Links[0].ID != x.ID || len(f.Visible(f.Diagrams[Main])) != 2 {
		t.Fatalf("%+v", f)
	}
}

func TestReplacement(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	v.CreateLink(ctx, yo, Link{A: End{Device: a.ID}, B: End{Device: b.ID}, Type: "cable"})
	if _, err := v.Replace(ctx, yo, a.ID, mac(2), seen); code(err) != 409 {
		t.Fatal("it stole another device's MAC", err)
	}
	if _, err := v.Replace(ctx, yo, a.ID, mac(9), func(string) (Seen, bool) { return Seen{}, false }); code(err) != 400 {
		t.Fatal(err)
	}
	if err := v.Approve(ctx, yo, []string{mac(3)}, seen); err != nil || v.Snapshot().Name(mac(3)) != "" {
		t.Fatal("approving is not naming", err)
	}
	n, err := v.Replace(ctx, yo, a.ID, mac(3), seen)
	if err != nil || n.Name != "A" || n.Location == nil || *n.ToReplaces != a.ID || n.Stage != InUse {
		t.Fatalf("%+v %v", n, err)
	}
	f := v.Snapshot()
	if old := f.Device(a.ID); old.Stage != Retired || old.Name != "A (anterior)" {
		t.Fatalf("%+v", old)
	}
	if f.Links[0].A.Device != n.ID || len(f.Visible(f.Diagrams[Main])) != 2 {
		t.Fatal("it didn't inherit links or place")
	}
	revs, _ := v.Revisions(ctx, "device", n.ID, 0, 1)
	if _, err := v.Undo(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	f = v.Snapshot()
	if f.Device(a.ID).Stage != InUse || f.Device(a.ID).Name != "A" || f.Links[0].A.Device != a.ID || f.FromMAC(mac(3)).Stage != Approved {
		t.Fatal("it didn't undo the whole replacement")
	}
}

func TestDiagramWinsFirst(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	v.Retire(ctx, yo, b.ID)
	d := v.Snapshot().Diagrams[Main]
	n, err := v.SaveDiagram(ctx, yo, Main, d.Revision, []Node{{Device: a.ID, X: 5, Y: 6}}, []Group{})
	if err != nil || n.Revision != d.Revision+1 {
		t.Fatal(err)
	}
	if _, err := v.SaveDiagram(ctx, yo, Main, d.Revision, []Node{}, nil); code(err) != 409 || fault.From(err).Detail["current"] == nil {
		t.Fatal(err)
	}
	v.Reactivate(ctx, yo, b.ID)
	if len(v.Snapshot().Visible(v.Snapshot().Diagrams[Main])) != 2 {
		t.Fatal("saving the diagram lost a retired device's place")
	}
	for _, nodes := range [][]Node{{{Device: "x"}}, {{Device: a.ID}, {Device: a.ID}}, {{Device: a.ID, X: 1e9}}} {
		if _, err := v.SaveDiagram(ctx, yo, Main, v.Snapshot().Diagrams[Main].Revision, nodes, nil); code(err) != 400 {
			t.Fatal(nodes, err)
		}
	}
	if _, err := v.SaveDiagram(ctx, yo, "other", 1, nil, nil); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestLinks(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	p := "Gi0/9"
	x, err := v.CreateLink(ctx, yo, Link{A: End{a.ID, nil}, B: End{b.ID, &p}, Type: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.CreateLink(ctx, yo, Link{A: End{b.ID, &p}, B: End{a.ID, nil}, Type: "cable"}); code(err) != 409 {
		t.Fatal("duplicate the other way round", err)
	}
	if _, err := v.CreateLink(ctx, yo, Link{A: End{a.ID, nil}, B: End{a.ID, nil}, Type: "cable"}); code(err) != 400 {
		t.Fatal(err)
	}
	if _, err := v.EditLink(ctx, yo, x.ID, Link{A: End{a.ID, nil}, B: End{b.ID, nil}, Type: "logical"}); err != nil || v.Snapshot().Links[0].Type != "logical" {
		t.Fatal(err)
	}
	if err := v.DeleteLink(ctx, yo, x.ID); err != nil {
		t.Fatal(err)
	}
	if err := v.DeleteLink(ctx, yo, x.ID); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestUndoEnrollWithLinks(t *testing.T) {
	v, _, _ := open(t)
	a := create(t, v, "A", 1)
	b := create(t, v, "B", 2)
	x, err := v.CreateLink(ctx, yo, Link{A: End{Device: a.ID}, B: End{Device: b.ID}, Type: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	enroll, _ := v.Revisions(ctx, "device", b.ID, 0, 1)
	r, err := v.Undo(ctx, yo, enroll[0].ID)
	if err != nil || len(v.Snapshot().Links) != 0 || v.Snapshot().Device(b.ID) != nil {
		t.Fatal(err)
	}
	if _, err := v.Undo(ctx, yo, r.ID); err != nil || len(v.Snapshot().Links) != 1 || v.Snapshot().Links[0].ID != x.ID || len(v.Snapshot().Visible(v.Snapshot().Diagrams[Main])) != 2 {
		t.Fatal("redo didn't bring everything back", err)
	}
	v.DeleteLink(ctx, yo, x.ID)
	q, _ := v.Revisions(ctx, "link", x.ID, 0, 1)
	v.Delete(ctx, yo, b.ID, b.Name)
	if _, err := v.Undo(ctx, yo, q[0].ID); code(err) != 409 {
		t.Fatal(err)
	}
	w, _, _ := open(t)
	unique := create(t, w, "Primero", 1)
	enroll, _ = w.Revisions(ctx, "device", unique.ID, 0, 1)
	if _, err := w.Undo(ctx, yo, enroll[0].ID); err != nil {
		t.Fatal("the first enrollment is undone too", err)
	}
}

func TestSnapshotNeverRemainsBack(t *testing.T) {
	v, _, _ := open(t)
	e := create(t, v, "A", 1)
	for i := range 400 {
		c, cut := context.WithCancel(ctx)
		go func() { time.Sleep(time.Duration(i*10) * time.Microsecond); cut() }()
		v.Edit(c, yo, e.ID, v.Snapshot().Device(e.ID).Revision, &New{Name: fmt.Sprint("N", i), Type: "tv"})
		f, err := readSnapshot(ctx, v.b.Reads())
		if err != nil || f.Device(e.ID).Revision != v.Snapshot().Device(e.ID).Revision {
			t.Fatal(i, f.Device(e.ID).Revision, v.Snapshot().Device(e.ID).Revision, err)
		}
	}
}

func TestInterfacesWithModeEip(t *testing.T) {
	v, _, _ := open(t)
	p := func(s string) *string { return &s }
	creates := func(name string, l ...NewInterface) (*Device, error) {
		return v.Create(ctx, yo, New{Name: name, Type: "tv", MACs: &[]string{mac(99)}, Interfaces: &l})
	}
	e, err := creates("A", NewInterface{MAC: mac(1), IPMode: p("fixed"), IP: p("192.0.2.10"), IPSets: true}, NewInterface{MAC: mac(2)})
	if err != nil || len(e.Interfaces) != 2 || e.FixedIP() != "192.0.2.10" || e.Interfaces[1].IPMode != "dhcp" {
		t.Fatalf("interfaces wins over macs: %+v %v", e, err)
	}
	edits := func(l ...NewInterface) (*Device, error) {
		return v.Edit(ctx, yo, e.ID, v.Snapshot().Device(e.ID).Revision, &New{Name: "A", Type: "tv", Interfaces: &l})
	}
	id := e.Interfaces[0].ID
	if e, err = edits(NewInterface{MAC: mac(1)}); err != nil || e.FixedIP() != "192.0.2.10" || e.Interfaces[0].ID != id || len(e.Interfaces) != 1 {
		t.Fatalf("what is not sent is kept: %+v %v", e, err)
	}
	if e, err = edits(NewInterface{MAC: mac(1), IPMode: p("reservation")}); err != nil || e.Interfaces[0].IPMode != "reservation" || e.FixedIP() != "192.0.2.10" {
		t.Fatal(e, err)
	}
	if e, err = edits(NewInterface{MAC: mac(1), IPMode: p("dhcp"), IPSets: true}); err != nil || e.Interfaces[0].ExpectedIP != nil {
		t.Fatal("null removes it", e, err)
	}
	for i, l := range []NewInterface{{MAC: mac(1), IPMode: p("fixed")}, {MAC: mac(1), IPMode: p("dhcp"), IP: p("192.0.2.1"), IPSets: true}, {MAC: mac(1), IPMode: p("fixed"), IP: p("no"), IPSets: true},
		{MAC: mac(1), IPMode: p("fixed"), IP: p("127.0.0.1"), IPSets: true}, {MAC: mac(1), IPMode: p("rara")}, {MAC: "x"}} {
		if _, err := edits(l); code(err) != 400 {
			t.Error(i, err)
		}
	}
	edits(NewInterface{MAC: mac(1), IPMode: p("fixed"), IP: p("192.0.2.10"), IPSets: true})
	if _, err := creates("B", NewInterface{MAC: mac(3), IPMode: p("fixed"), IP: p("192.0.2.10"), IPSets: true}); code(err) != 409 {
		t.Fatal("two devices with the same fixed IP", err)
	}
}

// Nobody can send an interface measured without a MAC (the contract requires a MAC): it stays the same and in its place.
func TestInterfacesWithoutMacKeep(t *testing.T) {
	v, _, _ := open(t)
	p := func(s string) *string { return &s }
	e := create(t, v, "A", 1)
	// this is how the importer leaves them: the MAC one first, then one that only has an IP
	if err := v.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO interfaces VALUES ('0197a000-0000-7000-8000-000000000009', ?, NULL, 'fixed', '192.0.2.50', 9)", e.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	edits := func(l ...NewInterface) *Device {
		t.Helper()
		r, err := v.Edit(ctx, yo, e.ID, v.Snapshot().Device(e.ID).Revision, &New{Name: "A", Type: "camera", Interfaces: &l})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	sin := func(r *Device) (k int) {
		t.Helper()
		k = slices.IndexFunc(r.Interfaces, func(i Interface) bool { return i.MAC == nil })
		if k < 0 || r.Interfaces[k].ID != "0197a000-0000-7000-8000-000000000009" || r.Interfaces[k].IPMode != "fixed" || *r.Interfaces[k].ExpectedIP != "192.0.2.50" {
			t.Fatalf("the one without a MAC changed: %+v", r.Interfaces)
		}
		return k
	}
	r := edits(NewInterface{MAC: mac(1), IPMode: p("fixed"), IP: p("192.0.2.10"), IPSets: true})
	if sin(r) != 1 || r.FixedIP() != "192.0.2.10" {
		t.Fatalf("it moved, and with that the device's IP: %s %+v", r.FixedIP(), r.Interfaces)
	}
	if r = edits(NewInterface{MAC: mac(2)}); sin(r) != 1 || len(r.Interfaces) != 2 || *r.Interfaces[0].MAC != mac(2) {
		t.Fatalf("%+v", r.Interfaces)
	}
	if r = edits(); sin(r) != 0 || len(r.Interfaces) != 1 {
		t.Fatalf("empty removes the ones with a MAC and nothing else: %+v", r.Interfaces)
	}
}

func TestRemoveLocation(t *testing.T) {
	v, _, _ := open(t)
	e := create(t, v, "A", 1)
	if e, err := v.RemoveLocation(ctx, yo, e.ID); err != nil || e.Location != nil {
		t.Fatal(e, err)
	}
	if _, err := v.RemoveLocation(ctx, yo, e.ID); code(err) != 409 {
		t.Fatal(err)
	}
}

// A video game console is switched off on purpose and is not monitored, unless enrolling it says otherwise.
func TestEnrollOfConsole(t *testing.T) {
	v, _, _ := open(t)
	e, err := v.Create(ctx, yo, New{Name: "Consola", Type: "console"})
	if err != nil || e.Icon != "console" || e.Monitoring != (Monitoring{Type: "none", PurposeToTurnsoff: true}) {
		t.Fatalf("%+v %v", e, err)
	}
	e, err = v.Create(ctx, yo, New{Name: "Otra", Type: "console", Monitoring: &Monitoring{Type: "ping"}})
	if err != nil || e.Monitoring != (Monitoring{Type: "ping"}) {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err = v.Create(ctx, yo, New{Name: "Tele", Type: "tv"}); err != nil || e.Monitoring != (Monitoring{Type: "ping"}) {
		t.Fatalf("%+v %v", e, err)
	}
}

// Changing the IP, the MAC or the stream of a camera with a password leaves it «missing» (in the same revision), unless the caller
// has checked the PIN. That way nobody without the PIN sends the stored password to another address.
func TestChangeDestinationRemovesSecret(t *testing.T) {
	v, _, _ := open(t)
	ip, other := "192.0.2.40", "192.0.2.41"
	mode := "fixed"
	e, err := v.Create(ctx, yo, New{Name: "Cam", Type: "camera", Interfaces: &[]NewInterface{{MAC: mac(1), IPMode: &mode, IP: &ip, IPSets: true}}, Streams: &[]Stream{{Type: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	set := func() *Device {
		t.Helper()
		if err := v.SetSecret(ctx, yo, e.ID); err != nil {
			t.Fatal(err)
		}
		return v.Snapshot().Device(e.ID)
	}
	edit := func(n New) string {
		t.Helper()
		x := set()
		x, err := v.Edit(ctx, yo, x.ID, x.Revision, &n)
		if err != nil {
			t.Fatal(err)
		}
		return x.Streams[0].Secret
	}
	base := New{Name: "Cam", Type: "camera"}
	withIP := func(ip string, mac string) New {
		n := base
		n.Interfaces = &[]NewInterface{{MAC: mac, IPMode: &mode, IP: &ip, IPSets: true}}
		return n
	}
	otherName := base
	otherName.Name = "Cámara"
	if s := edit(otherName); s != "set" {
		t.Error("the name doesn't move it:", s)
	}
	if s := edit(withIP(other, mac(1))); s != "missing" {
		t.Error("another IP:", s)
	}
	if s := edit(withIP(other, mac(2))); s != "missing" {
		t.Error("another MAC:", s)
	}
	withPath := base
	one := 1
	withPath.Streams = &[]Stream{{Type: "dahua", Channel: &one}}
	if s := edit(withPath); s != "missing" {
		t.Error("another stream:", s)
	}
	withPIN := withIP(ip, mac(1))
	withPIN.KeepSecret = true
	if s := edit(withPIN); s != "set" {
		t.Error("with the PIN it stays:", s)
	}
}

// The new hardware of a replacement doesn't inherit the video password: it belonged to the previous one.
func TestReplacementLeavesSecretInMissing(t *testing.T) {
	v, _, _ := open(t)
	e, err := v.Create(ctx, yo, New{Name: "Cam", Type: "camera", MACs: &[]string{mac(1)}, Streams: &[]Stream{{Type: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SetSecret(ctx, yo, e.ID); err != nil {
		t.Fatal(err)
	}
	n, err := v.Replace(ctx, yo, e.ID, mac(9), seen)
	if err != nil || len(n.Streams) != 1 || n.Streams[0].Secret != "missing" {
		t.Fatalf("%+v %v", n, err)
	}
}

// Audit 0.3: revisions were never pruned. Older than the limit and beyond the last 20 of each object, whole groups only, they go;
// how many is remembered, so a device that is deleted and comes back still counts past its old revision numbers.
func TestPruneRevisions(t *testing.T) {
	v, _, _ := open(t)
	a := create(t, v, "A", 1)
	for i := range 30 {
		if _, err := v.Edit(ctx, yo, a.ID, i+1, &New{Name: fmt.Sprint("A", i), Type: "camera"}); err != nil {
			t.Fatal(err)
		}
	}
	if v.Snapshot().Device(a.ID).Revision != 31 {
		t.Fatal(v.Snapshot().Device(a.ID).Revision)
	}
	old := time.Now().AddDate(-1, 0, 0).Unix()
	if err := v.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "UPDATE revisions SET at = ?", old)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n, err := v.PruneRevisions(ctx, time.Now().AddDate(0, 0, -183))
	if err != nil || n != 10 { // 31 - the last 20 - the enrollment, whose group also holds a recent revision of the diagram (groups go whole)
		t.Fatal(n, err)
	}
	if r, _ := v.Revisions(ctx, "device", a.ID, 0, 100); len(r) != 21 {
		t.Fatal("the last 20 and the enrollment stay:", len(r))
	}
	if err := v.Delete(ctx, yo, a.ID, v.Snapshot().Device(a.ID).Name); err != nil {
		t.Fatal(err)
	}
	revs, _ := v.Revisions(ctx, "device", a.ID, 0, 1)
	if _, err := v.Undo(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	if r := v.Snapshot().Device(a.ID).Revision; r <= 31 {
		t.Fatal("it comes back with a revision an old edit could pass for:", r)
	}
	v.PruneRevisions(ctx, time.Now().AddDate(0, 0, -183)) // the two new ones push two old ones out of the last 20
	if r, _ := v.Revisions(ctx, "device", a.ID, 0, 100); len(r) < saveRevisions {
		t.Fatal("never fewer than the last 20:", len(r))
	}
}
