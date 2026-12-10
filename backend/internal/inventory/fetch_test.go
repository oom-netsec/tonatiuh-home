package inventory

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
)

// dataArchive: what would arrive in a file, sharing nothing with the snapshot.
func dataArchive(t *testing.T, d Data) Data {
	t.Helper()
	j, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var r Data
	if err := json.Unmarshal(j, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func names(l []Change) (r []string) {
	for _, c := range l {
		r = append(r, c.Object+" "+c.Name)
	}
	return r
}

func noNothing(t *testing.T, p Plan) {
	t.Helper()
	if len(p.Adds)+len(p.Changes)+len(p.Removes)+len(p.Conflicts) > 0 {
		t.Fatalf("should be nothing: %+v", p)
	}
}

func fetch(t *testing.T, v *Inventory, d Data, apply bool) Plan {
	t.Helper()
	p, err := v.Fetch(ctx, yo, d, apply, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func deviceOf(d Data, name string) *Device {
	for _, e := range d.Devices {
		if e.Name == name {
			return e
		}
	}
	return nil
}

func TestSameFetchNotChangesNothing(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	if err := v.SetSecret(ctx, yo, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := v.CreateLink(ctx, yo, Link{A: End{Device: a.ID}, B: End{Device: b.ID}, Type: "cable"}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Retire(ctx, yo, b.ID); err != nil {
		t.Fatal(err)
	}
	d := dataArchive(t, v.Snapshot().Data())
	if len(d.Devices) != 2 || len(d.Links) != 1 || d.Diagram.ID != Main || len(d.Floors) != 1 || d.Network != v.Snapshot().Network {
		t.Fatalf("%+v", d)
	}
	before := v.Snapshot()
	noNothing(t, fetch(t, v, d, true))
	if v.Snapshot() != before {
		t.Fatal("without changes nothing is saved")
	}
}

func TestFetchAddsChangesAndRetires(t *testing.T) {
	v, _, _ := open(t)
	a, err := v.Create(ctx, yo, New{Name: "A", Type: "camera", MACs: &[]string{mac(1)}, Streams: &[]Stream{{Type: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	b := create(t, v, "B", 2)
	if err := v.SetSecret(ctx, yo, a.ID); err != nil {
		t.Fatal(err)
	}
	removed := []string{}
	v.OnRemove = func(_ context.Context, _ db.Querier, device string, _ Actor) (func(), error) {
		removed = append(removed, device)
		return nil, nil
	}
	d := dataArchive(t, v.Snapshot().Data())
	ea := deviceOf(d, "A")
	ea.Name, ea.Streams = "A bis", []Stream{{Type: "tapo", Secret: "missing"}} // the file has no say over the secret
	d.Devices = slices.DeleteFunc(d.Devices, func(e *Device) bool { return e.Name == "B" })
	newer := &Device{ID: "0197a000-0000-7000-8000-0000000000c1", Name: "C", Type: "camera", Icon: "camera", Stage: InUse, Interfaces: []Interface{},
		Monitoring: Monitoring{Type: "ping"}, Streams: []Stream{{Type: "tapo", Secret: "set"}}}
	d.Devices = append(d.Devices, newer)
	d.Floors = append(d.Floors, Floor{ID: "pa", Title: "Planta alta", HeightCm: 260, Rooms: []Room{{Name: "Oficina", Width: 1, Depth: 1, Color: "#ffffff"}}})
	d.Floors[0].Title = "Planta baja bis"

	p := fetch(t, v, d, false)
	if got := names(p.Adds); !slices.Equal(got, []string{"device C", "floor Planta alta"}) {
		t.Fatalf("adds %v", got)
	}
	if got := names(p.Changes); !slices.Equal(got, []string{"device A bis", "floor Planta baja bis"}) || !slices.Equal(p.Changes[0].Fields, []string{"name"}) {
		t.Fatalf("changes %+v", p.Changes)
	}
	if got := names(p.Removes); !slices.Equal(got, []string{"device B"}) || !slices.Equal(p.Retired, []string{b.ID}) {
		t.Fatalf("removes %v %v", got, p.Retired)
	}
	if v.Snapshot().Device(b.ID).Stage != InUse || len(removed) > 0 {
		t.Fatal("the dry run changes nothing")
	}

	fetch(t, v, d, true)
	f := v.Snapshot()
	if f.Device(a.ID).Name != "A bis" || f.Device(a.ID).Streams[0].Secret != "set" {
		t.Fatalf("%+v", f.Device(a.ID))
	}
	if c := f.Device(newer.ID); c == nil || c.Streams[0].Secret != "missing" || c.Revision != 1 {
		t.Fatalf("%+v", c)
	}
	if f.Device(b.ID).Stage != Retired || !slices.Equal(removed, []string{b.ID}) {
		t.Fatalf("B %+v %v", f.Device(b.ID), removed)
	}
	if len(f.Floors) != 2 || f.Floors[0].Title != "Planta baja bis" || f.Floors[1].Rooms[0].Color != "#ffffff" {
		t.Fatalf("%+v", f.Floors)
	}
	noNothing(t, fetch(t, v, dataArchive(t, f.Data()), false))
	revs, err := v.RevisionsBetween(ctx, time.Unix(0, 0), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	last := revs[len(revs)-1].Group
	n := 0
	for _, r := range revs {
		if r.Group == last {
			n++
		}
	}
	if n != 3 { // A, B and C: a single change, undone whole
		t.Fatalf("%d revisions in the group", n)
	}
}

func TestFetchConflictsAndExchanges(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	d := dataArchive(t, v.Snapshot().Data())
	ea, eb := deviceOf(d, "A"), deviceOf(d, "B")
	ea.Interfaces[0].MAC, eb.Interfaces[0].MAC = eb.Interfaces[0].MAC, ea.Interfaces[0].MAC // the cards were swapped: not a conflict
	fetch(t, v, d, true)
	if v.Snapshot().FromMAC(mac(2)).ID != a.ID || v.Snapshot().FromMAC(mac(1)).ID != b.ID {
		t.Fatal("they were not swapped")
	}

	d = dataArchive(t, v.Snapshot().Data())
	deviceOf(d, "B").Interfaces[0].MAC = deviceOf(d, "A").Interfaces[0].MAC
	p := fetch(t, v, d, false)
	if len(p.Conflicts) != 1 || p.Conflicts[0].Text == nil || p.Conflicts[0].Text.Key != "import.conflict.mac" || !slices.Equal(p.Conflicts[0].Fields, []string{"interfaces.mac"}) {
		t.Fatalf("%+v", p.Conflicts)
	}
	if _, err := v.Fetch(ctx, yo, d, true, nil); code(err) != 409 || fault.From(err).Text.Key != "error.import.conflict" {
		t.Fatalf("%v", err)
	}
	if v.Snapshot().FromMAC(mac(2)).ID != a.ID {
		t.Fatal("with conflicts nothing is applied")
	}
}

func TestFetchBadFile(t *testing.T) {
	v, _, _ := open(t)
	a := create(t, v, "A", 1)
	create(t, v, "B", 2)
	noMAC := func(mode string, ip *string) func(*Data) {
		return func(d *Data) {
			d.Devices[0].Interfaces = append(d.Devices[0].Interfaces, Interface{ID: "0197a000-0000-7000-8000-0000000000e3", IPMode: mode, ExpectedIP: ip})
		}
	}
	ip, badIP := "192.0.2.50", "999.1.1.1"
	for name, bad := range map[string]func(*Data){
		"link to a device that isn't there": func(d *Data) {
			d.Links = []Link{{ID: "0197a000-0000-7000-8000-0000000000e1", A: End{Device: a.ID}, B: End{Device: "0197a000-0000-7000-8000-0000000000e2"}, Type: "cable", Origin: "manual"}}
		},
		"location on a floor it doesn't carry": func(d *Data) { d.Devices[0].Location = &Location{Floor: "sotano"} },
		"id that is not a uuid":                func(d *Data) { d.Devices[0].ID = "a" },
		"id in upper case":                     func(d *Data) { d.Devices[0].ID = strings.ToUpper(d.Devices[0].ID) },
		"stage new":                            func(d *Data) { d.Devices[0].Stage = "new" },
		"new device with an id in upper case": func(d *Data) { // isolated: colliding with nothing here
			e := *d.Devices[0]
			m := mac(9)
			e.ID, e.Name, e.Interfaces = "0197A000-0000-7000-8000-0000000000E9", "Nuevo", []Interface{{ID: "0197a000-0000-7000-8000-0000000000ea", MAC: &m, IPMode: "dhcp"}}
			d.Devices = append(d.Devices, &e)
		},
		"link with an id in upper case": func(d *Data) {
			d.Links = []Link{{ID: "0197A000-0000-7000-8000-0000000000EB", A: End{Device: d.Devices[0].ID}, B: End{Device: d.Devices[1].ID}, Type: "cable", Origin: "manual"}}
		},
		"interface id without dashes": func(d *Data) {
			d.Devices[0].Interfaces[0].ID = strings.ReplaceAll(d.Devices[0].Interfaces[0].ID, "-", "")
		},
		"duplicate device":                         func(d *Data) { d.Devices = append(d.Devices, d.Devices[0]) },
		"bad network":                              func(d *Data) { d.Network.Prefix = "x" },
		"unknown type":                             func(d *Data) { d.Devices[0].Type = "nave" },
		"another diagram":                          func(d *Data) { d.Diagram.ID = "other" },
		"interface without MAC with an odd mode":   noMAC("rara", nil),
		"interface without MAC, fixed, without IP": noMAC("fixed", nil),
		"interface without MAC with a bad IP":      noMAC("fixed", &badIP),
		"interface without MAC, dhcp, with an IP":  noMAC("dhcp", &ip),
		"duplicate interface id":                   func(d *Data) { d.Devices[1].Interfaces[0].ID = d.Devices[0].Interfaces[0].ID },
		"room color":                               func(d *Data) { d.Floors[0].Rooms = []Room{{Name: "S", Width: 1, Depth: 1, Color: "rojo"}} },
		"floor height":                             func(d *Data) { d.Floors[0].HeightCm = 0 },
		"too many rooms":                           func(d *Data) { d.Floors[0].Rooms = make([]Room, 201) },
		"odd wall segment":                         func(d *Data) { d.Floors[0].Walls = [][]float64{{0, 0, 1}} },
		"room label": func(d *Data) {
			d.Floors[0].Rooms = []Room{{Name: "S", Width: 1, Depth: 1, Label: []float64{1}}}
		},
		"interface of one it doesn't carry": func(d *Data) {
			d.Devices[1].Interfaces = append(d.Devices[1].Interfaces, Interface{ID: d.Devices[0].Interfaces[0].ID, IPMode: "dhcp"})
			d.Devices = d.Devices[1:]
		},
	} {
		d := dataArchive(t, v.Snapshot().Data())
		d.Network = Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.100", Until: 200}
		bad(&d)
		if _, err := v.Fetch(ctx, yo, d, false, nil); code(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFetchWithTogether(t *testing.T) {
	v, _, _ := open(t)
	create(t, v, "A", 1)
	d := dataArchive(t, v.Snapshot().Data())
	deviceOf(d, "A").Notes = "note"
	seen := false
	_, err := v.Fetch(ctx, yo, d, true, func(tx db.Querier, f *Snapshot, p Plan) error {
		seen = f.Device(deviceOf(d, "A").ID).Notes == "" && len(p.Changes) == 1
		return fault.Conflict("change", "x")
	})
	if !seen || code(err) != 409 || v.Snapshot().Device(deviceOf(d, "A").ID).Notes != "" {
		t.Fatalf("together sees what was there before and its error undoes everything: %v %v", seen, err)
	}
}
