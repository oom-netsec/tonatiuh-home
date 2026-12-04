package inventario

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/fallo"
)

// copiaDatos: lo que llegaría en un archivo, sin compartir nada con la foto.
func copiaDatos(t *testing.T, d Datos) Datos {
	t.Helper()
	j, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var r Datos
	if err := json.Unmarshal(j, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func nombres(l []Cambio) (r []string) {
	for _, c := range l {
		r = append(r, c.Objeto+" "+c.Nombre)
	}
	return r
}

func sinNada(t *testing.T, p Plan) {
	t.Helper()
	if len(p.Agrega)+len(p.Cambia)+len(p.Quita)+len(p.Conflictos) > 0 {
		t.Fatalf("debía ser nada: %+v", p)
	}
}

func traer(t *testing.T, v *Inventario, d Datos, aplicar bool) Plan {
	t.Helper()
	p, err := v.Traer(ctx, yo, d, aplicar, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func equipoDe(d Datos, nombre string) *Equipo {
	for _, e := range d.Equipos {
		if e.Nombre == nombre {
			return e
		}
	}
	return nil
}

func TestTraerLoMismoNoCambiaNada(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	if err := v.PonerSecreto(ctx, yo, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{Equipo: a.ID}, B: Extremo{Equipo: b.ID}, Tipo: "cable"}); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Retirar(ctx, yo, b.ID); err != nil {
		t.Fatal(err)
	}
	d := copiaDatos(t, v.Foto().Datos())
	if len(d.Equipos) != 2 || len(d.Enlaces) != 1 || d.Diagrama.ID != Principal || len(d.Pisos) != 1 || d.Red != v.Foto().Red {
		t.Fatalf("%+v", d)
	}
	antes := v.Foto()
	sinNada(t, traer(t, v, d, true))
	if v.Foto() != antes {
		t.Fatal("sin cambios no se guarda nada")
	}
}

func TestTraerAgregaCambiaYRetira(t *testing.T) {
	v, _, _ := abrir(t)
	a, err := v.Crear(ctx, yo, Nuevo{Nombre: "A", Tipo: "camara", MACs: &[]string{mac(1)}, Flujos: &[]Flujo{{Tipo: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	b := crear(t, v, "B", 2)
	if err := v.PonerSecreto(ctx, yo, a.ID); err != nil {
		t.Fatal(err)
	}
	quitados := []string{}
	v.AlQuitar = func(_ context.Context, _ base.Consultor, equipo string, _ Actor) (func(), error) {
		quitados = append(quitados, equipo)
		return nil, nil
	}
	d := copiaDatos(t, v.Foto().Datos())
	ea := equipoDe(d, "A")
	ea.Nombre, ea.Flujos = "A bis", []Flujo{{Tipo: "tapo", Secreto: "falta"}} // el archivo no manda en el secreto
	d.Equipos = slices.DeleteFunc(d.Equipos, func(e *Equipo) bool { return e.Nombre == "B" })
	nuevo := &Equipo{ID: "0197a000-0000-7000-8000-0000000000c1", Nombre: "C", Tipo: "camara", Icono: "camara", Etapa: EnUso, Interfaces: []Interfaz{},
		Vigilancia: Vigilancia{Tipo: "ping"}, Flujos: []Flujo{{Tipo: "tapo", Secreto: "puesto"}}}
	d.Equipos = append(d.Equipos, nuevo)
	d.Pisos = append(d.Pisos, Piso{ID: "pa", Titulo: "Planta alta", AlturaCm: 260, Cuartos: []Cuarto{{Nombre: "Estudio", Ancho: 1, Fondo: 1, Color: "#ffffff"}}})
	d.Pisos[0].Titulo = "Planta baja bis"

	p := traer(t, v, d, false)
	if got := nombres(p.Agrega); !slices.Equal(got, []string{"equipo C", "piso Planta alta"}) {
		t.Fatalf("agrega %v", got)
	}
	if got := nombres(p.Cambia); !slices.Equal(got, []string{"equipo A bis", "piso Planta baja bis"}) || !slices.Equal(p.Cambia[0].Campos, []string{"nombre"}) {
		t.Fatalf("cambia %+v", p.Cambia)
	}
	if got := nombres(p.Quita); !slices.Equal(got, []string{"equipo B"}) || !slices.Equal(p.Retirados, []string{b.ID}) {
		t.Fatalf("quita %v %v", got, p.Retirados)
	}
	if v.Foto().Equipo(b.ID).Etapa != EnUso || len(quitados) > 0 {
		t.Fatal("el simulacro no cambia nada")
	}

	traer(t, v, d, true)
	f := v.Foto()
	if f.Equipo(a.ID).Nombre != "A bis" || f.Equipo(a.ID).Flujos[0].Secreto != "puesto" {
		t.Fatalf("%+v", f.Equipo(a.ID))
	}
	if c := f.Equipo(nuevo.ID); c == nil || c.Flujos[0].Secreto != "falta" || c.Revision != 1 {
		t.Fatalf("%+v", c)
	}
	if f.Equipo(b.ID).Etapa != Retirado || !slices.Equal(quitados, []string{b.ID}) {
		t.Fatalf("B %+v %v", f.Equipo(b.ID), quitados)
	}
	if len(f.Pisos) != 2 || f.Pisos[0].Titulo != "Planta baja bis" || f.Pisos[1].Cuartos[0].Color != "#ffffff" {
		t.Fatalf("%+v", f.Pisos)
	}
	sinNada(t, traer(t, v, copiaDatos(t, f.Datos()), false))
	revs, err := v.RevisionesEntre(ctx, time.Unix(0, 0), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ultima := revs[len(revs)-1].Grupo
	n := 0
	for _, r := range revs {
		if r.Grupo == ultima {
			n++
		}
	}
	if n != 3 { // A, B y C: un solo cambio, que se deshace entero
		t.Fatalf("%d revisiones en el grupo", n)
	}
}

func TestTraerConflictosEIntercambios(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	d := copiaDatos(t, v.Foto().Datos())
	ea, eb := equipoDe(d, "A"), equipoDe(d, "B")
	ea.Interfaces[0].MAC, eb.Interfaces[0].MAC = eb.Interfaces[0].MAC, ea.Interfaces[0].MAC // se cambiaron las tarjetas: no es conflicto
	traer(t, v, d, true)
	if v.Foto().DeMAC(mac(2)).ID != a.ID || v.Foto().DeMAC(mac(1)).ID != b.ID {
		t.Fatal("no se intercambiaron")
	}

	d = copiaDatos(t, v.Foto().Datos())
	equipoDe(d, "B").Interfaces[0].MAC = equipoDe(d, "A").Interfaces[0].MAC
	p := traer(t, v, d, false)
	if len(p.Conflictos) != 1 || p.Conflictos[0].Texto == nil || p.Conflictos[0].Texto.Clave != "importar.conflicto.mac" || !slices.Equal(p.Conflictos[0].Campos, []string{"interfaces.mac"}) {
		t.Fatalf("%+v", p.Conflictos)
	}
	if _, err := v.Traer(ctx, yo, d, true, nil); codigo(err) != 409 || fallo.De(err).Texto.Clave != "error.importar.conflicto" {
		t.Fatalf("%v", err)
	}
	if v.Foto().DeMAC(mac(2)).ID != a.ID {
		t.Fatal("con conflictos no se aplica nada")
	}
}

func TestTraerArchivoMalo(t *testing.T) {
	v, _, _ := abrir(t)
	a := crear(t, v, "A", 1)
	crear(t, v, "B", 2)
	sinMAC := func(modo string, ip *string) func(*Datos) {
		return func(d *Datos) {
			d.Equipos[0].Interfaces = append(d.Equipos[0].Interfaces, Interfaz{ID: "0197a000-0000-7000-8000-0000000000e3", ModoIP: modo, IPEsperada: ip})
		}
	}
	ip, malaIP := "192.0.2.50", "999.1.1.1"
	for nombre, mal := range map[string]func(*Datos){
		"enlace a un equipo que no está": func(d *Datos) {
			d.Enlaces = []Enlace{{ID: "0197a000-0000-7000-8000-0000000000e1", A: Extremo{Equipo: a.ID}, B: Extremo{Equipo: "0197a000-0000-7000-8000-0000000000e2"}, Tipo: "cable", Origen: "manual"}}
		},
		"lugar en un piso que no trae": func(d *Datos) { d.Equipos[0].Lugar = &Lugar{Piso: "sotano"} },
		"id que no es uuid":            func(d *Datos) { d.Equipos[0].ID = "a" },
		"id en mayúsculas":             func(d *Datos) { d.Equipos[0].ID = strings.ToUpper(d.Equipos[0].ID) },
		"etapa nuevo":                  func(d *Datos) { d.Equipos[0].Etapa = "nuevo" },
		"equipo nuevo con id en mayúsculas": func(d *Datos) { // aislado: sin chocar con nada de aquí (revisión de 1.16)
			e := *d.Equipos[0]
			m := mac(9)
			e.ID, e.Nombre, e.Interfaces = "0197A000-0000-7000-8000-0000000000E9", "Nuevo", []Interfaz{{ID: "0197a000-0000-7000-8000-0000000000ea", MAC: &m, ModoIP: "dhcp"}}
			d.Equipos = append(d.Equipos, &e)
		},
		"enlace con id en mayúsculas": func(d *Datos) {
			d.Enlaces = []Enlace{{ID: "0197A000-0000-7000-8000-0000000000EB", A: Extremo{Equipo: d.Equipos[0].ID}, B: Extremo{Equipo: d.Equipos[1].ID}, Tipo: "cable", Origen: "manual"}}
		},
		"id de interfaz sin guiones": func(d *Datos) {
			d.Equipos[0].Interfaces[0].ID = strings.ReplaceAll(d.Equipos[0].Interfaces[0].ID, "-", "")
		},
		"equipo repetido":                func(d *Datos) { d.Equipos = append(d.Equipos, d.Equipos[0]) },
		"red mala":                       func(d *Datos) { d.Red.Prefijo = "x" },
		"tipo desconocido":               func(d *Datos) { d.Equipos[0].Tipo = "nave" },
		"otro diagrama":                  func(d *Datos) { d.Diagrama.ID = "otro" },
		"interfaz sin MAC con modo raro": sinMAC("rara", nil),
		"interfaz sin MAC fija sin IP":   sinMAC("fija", nil),
		"interfaz sin MAC con IP mala":   sinMAC("fija", &malaIP),
		"interfaz sin MAC dhcp con IP":   sinMAC("dhcp", &ip),
		"id de interfaz repetido":        func(d *Datos) { d.Equipos[1].Interfaces[0].ID = d.Equipos[0].Interfaces[0].ID },
		"color de cuarto":                func(d *Datos) { d.Pisos[0].Cuartos = []Cuarto{{Nombre: "S", Ancho: 1, Fondo: 1, Color: "rojo"}} },
		"altura del piso":                func(d *Datos) { d.Pisos[0].AlturaCm = 0 },
		"demasiados cuartos":             func(d *Datos) { d.Pisos[0].Cuartos = make([]Cuarto, 201) },
		"muro impar":                     func(d *Datos) { d.Pisos[0].Muros = [][]float64{{0, 0, 1}} },
		"etiqueta de cuarto": func(d *Datos) {
			d.Pisos[0].Cuartos = []Cuarto{{Nombre: "S", Ancho: 1, Fondo: 1, Etiqueta: []float64{1}}}
		},
		"interfaz de uno que no trae": func(d *Datos) {
			d.Equipos[1].Interfaces = append(d.Equipos[1].Interfaces, Interfaz{ID: d.Equipos[0].Interfaces[0].ID, ModoIP: "dhcp"})
			d.Equipos = d.Equipos[1:]
		},
	} {
		d := copiaDatos(t, v.Foto().Datos())
		d.Red = Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.100", Hasta: 200}
		mal(&d)
		if _, err := v.Traer(ctx, yo, d, false, nil); codigo(err) != 400 {
			t.Errorf("%s: %v", nombre, err)
		}
	}
}

func TestTraerConJunto(t *testing.T) {
	v, _, _ := abrir(t)
	crear(t, v, "A", 1)
	d := copiaDatos(t, v.Foto().Datos())
	equipoDe(d, "A").Notas = "nota"
	visto := false
	_, err := v.Traer(ctx, yo, d, true, func(tx base.Consultor, f *Foto, p Plan) error {
		visto = f.Equipo(equipoDe(d, "A").ID).Notas == "" && len(p.Cambia) == 1
		return fallo.Conflicto("cambio", "x")
	})
	if !visto || codigo(err) != 409 || v.Foto().Equipo(equipoDe(d, "A").ID).Notas != "" {
		t.Fatalf("junto ve lo de antes y su error deshace todo: %v %v", visto, err)
	}
}
