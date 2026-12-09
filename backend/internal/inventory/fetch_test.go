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

// copiaDatos: lo que llegaría en un archivo, sin compartir nada con la foto.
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
		t.Fatalf("debía ser nada: %+v", p)
	}
}

func fetch(t *testing.T, v *Inventory, d Data, apply bool) Plan {
	t.Helper()
	p, err := v.Fetch(ctx, me, d, apply, nil)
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
	if err := v.SetSecret(ctx, me, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := v.CreateLink(ctx, me, Link{A: End{Device: a.ID}, B: End{Device: b.ID}, Type: "cable"}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Retire(ctx, me, b.ID); err != nil {
		t.Fatal(err)
	}
	d := dataArchive(t, v.Snapshot().Data())
	if len(d.Devices) != 2 || len(d.Links) != 1 || d.Diagram.ID != Main || len(d.Floors) != 1 || d.Network != v.Snapshot().Network {
		t.Fatalf("%+v", d)
	}
	before := v.Snapshot()
	noNothing(t, fetch(t, v, d, true))
	if v.Snapshot() != before {
		t.Fatal("sin cambios no se guarda nada")
	}
}

func TestFetchAddsChangesAndRetires(t *testing.T) {
	v, _, _ := open(t)
	a, err := v.Create(ctx, me, New{Name: "A", Type: "camara", MACs: &[]string{mac(1)}, Streams: &[]Stream{{Type: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	b := create(t, v, "B", 2)
	if err := v.SetSecret(ctx, me, a.ID); err != nil {
		t.Fatal(err)
	}
	removed := []string{}
	v.OnRemove = func(_ context.Context, _ db.Querier, device string, _ Actor) (func(), error) {
		removed = append(removed, device)
		return nil, nil
	}
	d := dataArchive(t, v.Snapshot().Data())
	ea := deviceOf(d, "A")
	ea.Name, ea.Streams = "A bis", []Stream{{Type: "tapo", Secret: "falta"}} // el archivo no manda en el secreto
	d.Devices = slices.DeleteFunc(d.Devices, func(e *Device) bool { return e.Name == "B" })
	newer := &Device{ID: "0197a000-0000-7000-8000-0000000000c1", Name: "C", Type: "camara", Icon: "camara", Stage: InUse, Interfaces: []Interface{},
		Monitoring: Monitoring{Type: "ping"}, Streams: []Stream{{Type: "tapo", Secret: "puesto"}}}
	d.Devices = append(d.Devices, newer)
	d.Floors = append(d.Floors, Floor{ID: "pa", Title: "Planta alta", HeightCm: 260, Rooms: []Room{{Name: "Oficina", Width: 1, Background: 1, Color: "#ffffff"}}})
	d.Floors[0].Title = "Planta baja bis"

	p := fetch(t, v, d, false)
	if got := names(p.Adds); !slices.Equal(got, []string{"equipo C", "piso Planta alta"}) {
		t.Fatalf("agrega %v", got)
	}
	if got := names(p.Changes); !slices.Equal(got, []string{"equipo A bis", "piso Planta baja bis"}) || !slices.Equal(p.Changes[0].Fields, []string{"nombre"}) {
		t.Fatalf("cambia %+v", p.Changes)
	}
	if got := names(p.Removes); !slices.Equal(got, []string{"equipo B"}) || !slices.Equal(p.Retired, []string{b.ID}) {
		t.Fatalf("quita %v %v", got, p.Retired)
	}
	if v.Snapshot().Device(b.ID).Stage != InUse || len(removed) > 0 {
		t.Fatal("el simulacro no cambia nada")
	}

	fetch(t, v, d, true)
	f := v.Snapshot()
	if f.Device(a.ID).Name != "A bis" || f.Device(a.ID).Streams[0].Secret != "puesto" {
		t.Fatalf("%+v", f.Device(a.ID))
	}
	if c := f.Device(newer.ID); c == nil || c.Streams[0].Secret != "falta" || c.Revision != 1 {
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
	if n != 3 { // A, B y C: un solo cambio, que se deshace entero
		t.Fatalf("%d revisiones en el grupo", n)
	}
}

func TestFetchConflictsAndExchanges(t *testing.T) {
	v, _, _ := open(t)
	a, b := create(t, v, "A", 1), create(t, v, "B", 2)
	d := dataArchive(t, v.Snapshot().Data())
	ea, eb := deviceOf(d, "A"), deviceOf(d, "B")
	ea.Interfaces[0].MAC, eb.Interfaces[0].MAC = eb.Interfaces[0].MAC, ea.Interfaces[0].MAC // se cambiaron las tarjetas: no es conflicto
	fetch(t, v, d, true)
	if v.Snapshot().FromMAC(mac(2)).ID != a.ID || v.Snapshot().FromMAC(mac(1)).ID != b.ID {
		t.Fatal("no se intercambiaron")
	}

	d = dataArchive(t, v.Snapshot().Data())
	deviceOf(d, "B").Interfaces[0].MAC = deviceOf(d, "A").Interfaces[0].MAC
	p := fetch(t, v, d, false)
	if len(p.Conflicts) != 1 || p.Conflicts[0].Text == nil || p.Conflicts[0].Text.Key != "importar.conflicto.mac" || !slices.Equal(p.Conflicts[0].Fields, []string{"interfaces.mac"}) {
		t.Fatalf("%+v", p.Conflicts)
	}
	if _, err := v.Fetch(ctx, me, d, true, nil); code(err) != 409 || fault.De(err).Text.Key != "error.importar.conflicto" {
		t.Fatalf("%v", err)
	}
	if v.Snapshot().FromMAC(mac(2)).ID != a.ID {
		t.Fatal("con conflictos no se aplica nada")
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
		"enlace a un equipo que no está": func(d *Data) {
			d.Links = []Link{{ID: "0197a000-0000-7000-8000-0000000000e1", A: End{Device: a.ID}, B: End{Device: "0197a000-0000-7000-8000-0000000000e2"}, Type: "cable", Origin: "manual"}}
		},
		"lugar en un piso que no trae": func(d *Data) { d.Devices[0].Location = &Location{Floor: "sotano"} },
		"id que no es uuid":            func(d *Data) { d.Devices[0].ID = "a" },
		"id en mayúsculas":             func(d *Data) { d.Devices[0].ID = strings.ToUpper(d.Devices[0].ID) },
		"etapa nuevo":                  func(d *Data) { d.Devices[0].Stage = "nuevo" },
		"equipo nuevo con id en mayúsculas": func(d *Data) { // aislado: sin chocar con nada de aquí
			e := *d.Devices[0]
			m := mac(9)
			e.ID, e.Name, e.Interfaces = "0197A000-0000-7000-8000-0000000000E9", "Nuevo", []Interface{{ID: "0197a000-0000-7000-8000-0000000000ea", MAC: &m, IPMode: "dhcp"}}
			d.Devices = append(d.Devices, &e)
		},
		"enlace con id en mayúsculas": func(d *Data) {
			d.Links = []Link{{ID: "0197A000-0000-7000-8000-0000000000EB", A: End{Device: d.Devices[0].ID}, B: End{Device: d.Devices[1].ID}, Type: "cable", Origin: "manual"}}
		},
		"id de interfaz sin guiones": func(d *Data) {
			d.Devices[0].Interfaces[0].ID = strings.ReplaceAll(d.Devices[0].Interfaces[0].ID, "-", "")
		},
		"equipo repetido":                func(d *Data) { d.Devices = append(d.Devices, d.Devices[0]) },
		"red mala":                       func(d *Data) { d.Network.Prefix = "x" },
		"tipo desconocido":               func(d *Data) { d.Devices[0].Type = "nave" },
		"otro diagrama":                  func(d *Data) { d.Diagram.ID = "otro" },
		"interfaz sin MAC con modo raro": noMAC("rara", nil),
		"interfaz sin MAC fija sin IP":   noMAC("fija", nil),
		"interfaz sin MAC con IP mala":   noMAC("fija", &badIP),
		"interfaz sin MAC dhcp con IP":   noMAC("dhcp", &ip),
		"id de interfaz repetido":        func(d *Data) { d.Devices[1].Interfaces[0].ID = d.Devices[0].Interfaces[0].ID },
		"color de cuarto":                func(d *Data) { d.Floors[0].Rooms = []Room{{Name: "S", Width: 1, Background: 1, Color: "rojo"}} },
		"altura del piso":                func(d *Data) { d.Floors[0].HeightCm = 0 },
		"demasiados cuartos":             func(d *Data) { d.Floors[0].Rooms = make([]Room, 201) },
		"muro impar":                     func(d *Data) { d.Floors[0].Walls = [][]float64{{0, 0, 1}} },
		"etiqueta de cuarto": func(d *Data) {
			d.Floors[0].Rooms = []Room{{Name: "S", Width: 1, Background: 1, Label: []float64{1}}}
		},
		"interfaz de uno que no trae": func(d *Data) {
			d.Devices[1].Interfaces = append(d.Devices[1].Interfaces, Interface{ID: d.Devices[0].Interfaces[0].ID, IPMode: "dhcp"})
			d.Devices = d.Devices[1:]
		},
	} {
		d := dataArchive(t, v.Snapshot().Data())
		d.Network = Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.100", Until: 200}
		bad(&d)
		if _, err := v.Fetch(ctx, me, d, false, nil); code(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFetchWithTogether(t *testing.T) {
	v, _, _ := open(t)
	create(t, v, "A", 1)
	d := dataArchive(t, v.Snapshot().Data())
	deviceOf(d, "A").Notes = "nota"
	seen := false
	_, err := v.Fetch(ctx, me, d, true, func(tx db.Querier, f *Snapshot, p Plan) error {
		seen = f.Device(deviceOf(d, "A").ID).Notes == "" && len(p.Changes) == 1
		return fault.Conflict("cambio", "x")
	})
	if !seen || code(err) != 409 || v.Snapshot().Device(deviceOf(d, "A").ID).Notes != "" {
		t.Fatalf("junto ve lo de antes y su error deshace todo: %v %v", seen, err)
	}
}
