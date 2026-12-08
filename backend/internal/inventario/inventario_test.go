package inventario

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/migraciones"
)

var (
	ctx = context.Background()
	yo  = Actor{"jefe", "192.0.2.9"}
)

func abrir(t *testing.T) (*Inventario, *bitacora.Bitacora, *[]string) {
	t.Helper()
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	bit := bitacora.Nueva(b, "", time.Now)
	avisos := &[]string{}
	if err := b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO pisos (id, orden, titulo, altura_cm, muros, cuartos, dibujo) VALUES ('pb', 0, 'Planta baja', 260, '[]', '[]', '{}')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	v, err := Abrir(ctx, b, bit, time.Now, func(o, id string, r int) { *avisos = append(*avisos, fmt.Sprintf("%s %d", o, r)) })
	if err != nil {
		t.Fatal(err)
	}
	return v, bit, avisos
}

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

func codigo(err error) int {
	if f := fallo.De(err); f != nil {
		return f.HTTP
	}
	return 0
}

func crear(t *testing.T, v *Inventario, nombre string, n int) *Equipo {
	t.Helper()
	e, err := v.Crear(ctx, yo, Nuevo{Nombre: nombre, Tipo: "camara", MACs: &[]string{mac(n)}, Lugar: &Lugar{Piso: "pb", X: 1, Y: 2}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func visto(string) (Visto, bool) { return Visto{Fabricante: "Fabricante Ejemplo"}, true }

func TestAltaEdicionYRevision(t *testing.T) {
	v, bit, avisos := abrir(t)
	e := crear(t, v, "Uno", 1)
	if e.Revision != 1 || e.Etapa != EnUso || v.Foto().DeMAC(mac(1)) != e || v.Foto().Nombre(mac(1)) != "Uno" {
		t.Fatalf("%+v", e)
	}
	if n := v.Foto().Visibles(v.Foto().Diagramas[Principal]); len(n) != 1 || n[0].Equipo != e.ID {
		t.Fatalf("no entró solo al diagrama: %v", n)
	}
	e2, err := v.Editar(ctx, yo, e.ID, 1, &Nuevo{Nombre: "Uno bis", Tipo: "camara"})
	if err != nil || e2.Nombre != "Uno bis" || e2.Revision != 2 || e2.Lugar == nil || e2.Interfaces[0].ID != e.Interfaces[0].ID {
		t.Fatalf("%+v %v", e2, err)
	}
	if e.Nombre != "Uno" {
		t.Fatal("la foto vieja cambió")
	}
	if _, err := v.Editar(ctx, yo, e.ID, 1, &Nuevo{Nombre: "Otro", Tipo: "camara"}); codigo(err) != 409 {
		t.Fatal("pisó un cambio ajeno", err)
	}
	if _, err := v.Editar(ctx, yo, e.ID, 2, &Nuevo{Nombre: "Uno bis", Tipo: "camara"}); err != nil || v.Foto().Equipo(e.ID).Revision != 2 {
		t.Fatal("guardar lo mismo no es un cambio")
	}
	p, _ := bit.Pagina(ctx, 0, 10)
	if len(p) != 2 || p[0].Que != "inventario: edición" || !strings.Contains(p[0].Detalle, "nombre") || p[0].Antes == nil {
		t.Fatalf("%+v", p)
	}
	if len(*avisos) != 3 {
		t.Fatal(*avisos)
	}
	if r, _ := v.Revisiones(ctx, "equipo", e.ID, 0, 10); len(r) != 2 || r[0].Antes == nil || r[1].Antes != nil {
		t.Fatalf("%+v", r)
	}
}

func TestMACEsIdentidad(t *testing.T) {
	v, _, _ := abrir(t)
	e := crear(t, v, "Uno", 1)
	if _, err := v.Crear(ctx, yo, Nuevo{Nombre: "Dos", Tipo: "tv", MACs: &[]string{mac(1)}}); codigo(err) != 409 {
		t.Fatal(err)
	}
	if len(v.Foto().Equipos) != 1 {
		t.Fatal("quedó a medias")
	}
	if _, err := v.Retirar(ctx, yo, e.ID); err != nil {
		t.Fatal(err)
	}
	if v.Foto().DeMAC(mac(1)) != nil || len(v.Foto().Visibles(v.Foto().Diagramas[Principal])) != 0 {
		t.Fatal("retirado y sigue en mapas")
	}
	dos := crear(t, v, "Dos", 1)
	if _, err := v.Reactivar(ctx, yo, e.ID); codigo(err) != 409 {
		t.Fatal("dos equipos vigentes con la misma MAC", err)
	}
	if err := v.Borrar(ctx, yo, dos.ID, "mal"); codigo(err) != 409 {
		t.Fatal(err)
	}
	if err := v.Borrar(ctx, yo, dos.ID, dos.Nombre); err != nil {
		t.Fatal(err)
	}
	r, err := v.Reactivar(ctx, yo, e.ID)
	if err != nil || r.Etapa != EnUso || len(v.Foto().Visibles(v.Foto().Diagramas[Principal])) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestValidaciones(t *testing.T) {
	v, _, _ := abrir(t)
	p, k := 0, 5
	regla := "inventada"
	for i, n := range []Nuevo{
		{Nombre: "", Tipo: "tv"}, {Nombre: strings.Repeat("x", 41), Tipo: "tv"}, {Nombre: "a\x00b", Tipo: "tv"}, {Nombre: "a", Tipo: "nave"},
		{Nombre: "a", Tipo: "tv", MACs: &[]string{"00:00:5E:00:53:01"}}, {Nombre: "a", Tipo: "tv", MACs: &[]string{mac(1), mac(1)}},
		{Nombre: "a", Tipo: "tv", Lugar: &Lugar{Piso: "sotano"}}, {Nombre: "a", Tipo: "tv", Vigilancia: &Vigilancia{Tipo: "tcp"}},
		{Nombre: "a", Tipo: "tv", Vigilancia: &Vigilancia{Tipo: "tcp", Puerto: &p}}, {Nombre: "a", Tipo: "tv", Vigilancia: &Vigilancia{Tipo: "ping", Puerto: &k}},
		{Nombre: "a", Tipo: "tv", RolRed: &RolRed{Regla: &regla}}, {Nombre: "a", Tipo: "tv", Flujos: &[]Flujo{{Tipo: "dahua"}}},
	} {
		if _, err := v.Crear(ctx, yo, n); codigo(err) != 400 {
			t.Errorf("%d: %v", i, err)
		}
	}
	if len(v.Foto().Equipos) != 0 {
		t.Fatal("algo se guardó")
	}
}

func TestDeshacerYRehacer(t *testing.T) {
	v, _, _ := abrir(t)
	e := crear(t, v, "Uno", 1)
	v.Editar(ctx, yo, e.ID, 1, &Nuevo{Nombre: "Dos", Tipo: "camara"})
	revs, _ := v.Revisiones(ctx, "equipo", e.ID, 0, 10)
	r, err := v.Deshacer(ctx, yo, revs[0].ID)
	if err != nil || v.Foto().Equipo(e.ID).Nombre != "Uno" || v.Foto().Equipo(e.ID).Revision != 3 || r.ObjetoID != e.ID {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := v.Deshacer(ctx, yo, revs[0].ID); codigo(err) != 409 {
		t.Fatal("se deshizo dos veces", err)
	}
	if _, err := v.Deshacer(ctx, yo, r.ID); err != nil || v.Foto().Equipo(e.ID).Nombre != "Dos" {
		t.Fatal("rehacer", err)
	}
	if revs, _ = v.Revisiones(ctx, "equipo", e.ID, 0, 10); revs[len(revs)-2].Deshecha {
		t.Fatal("rehecho y sigue marcado como deshecho")
	}
	v.Editar(ctx, yo, e.ID, v.Foto().Equipo(e.ID).Revision, &Nuevo{Nombre: "Tres", Tipo: "camara"})
	if _, err := v.Deshacer(ctx, yo, revs[0].ID); codigo(err) != 409 {
		t.Fatal("pisó un cambio más nuevo", err)
	}
	if _, err := v.Deshacer(ctx, yo, "no-hay"); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestDeshacerBorradoRecuperaTodo(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	x, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{Equipo: a.ID}, B: Extremo{Equipo: b.ID}, Tipo: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Borrar(ctx, yo, a.ID, a.Nombre); err != nil || len(v.Foto().Enlaces) != 0 {
		t.Fatal(err)
	}
	revs, _ := v.Revisiones(ctx, "equipo", a.ID, 0, 1)
	if _, err := v.Deshacer(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	f := v.Foto()
	if f.Equipo(a.ID) == nil || len(f.Enlaces) != 1 || f.Enlaces[0].ID != x.ID || len(f.Visibles(f.Diagramas[Principal])) != 2 {
		t.Fatalf("%+v", f)
	}
}

func TestReemplazo(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	v.CrearEnlace(ctx, yo, Enlace{A: Extremo{Equipo: a.ID}, B: Extremo{Equipo: b.ID}, Tipo: "cable"})
	if _, err := v.Reemplazar(ctx, yo, a.ID, mac(2), visto); codigo(err) != 409 {
		t.Fatal("robó la MAC de otro", err)
	}
	if _, err := v.Reemplazar(ctx, yo, a.ID, mac(9), func(string) (Visto, bool) { return Visto{}, false }); codigo(err) != 400 {
		t.Fatal(err)
	}
	if err := v.Aprobar(ctx, yo, []string{mac(3)}, visto); err != nil || v.Foto().Nombre(mac(3)) != "" {
		t.Fatal("aprobar no es nombrar", err)
	}
	n, err := v.Reemplazar(ctx, yo, a.ID, mac(3), visto)
	if err != nil || n.Nombre != "A" || n.Lugar == nil || *n.ReemplazaA != a.ID || n.Etapa != EnUso {
		t.Fatalf("%+v %v", n, err)
	}
	f := v.Foto()
	if viejo := f.Equipo(a.ID); viejo.Etapa != Retirado || viejo.Nombre != "A (anterior)" {
		t.Fatalf("%+v", viejo)
	}
	if f.Enlaces[0].A.Equipo != n.ID || len(f.Visibles(f.Diagramas[Principal])) != 2 {
		t.Fatal("no heredó enlaces o sitio")
	}
	revs, _ := v.Revisiones(ctx, "equipo", n.ID, 0, 1)
	if _, err := v.Deshacer(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	f = v.Foto()
	if f.Equipo(a.ID).Etapa != EnUso || f.Equipo(a.ID).Nombre != "A" || f.Enlaces[0].A.Equipo != a.ID || f.DeMAC(mac(3)).Etapa != Aprobado {
		t.Fatal("no deshizo el reemplazo entero")
	}
}

func TestDiagramaGanaElPrimero(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	v.Retirar(ctx, yo, b.ID)
	d := v.Foto().Diagramas[Principal]
	n, err := v.GuardarDiagrama(ctx, yo, Principal, d.Revision, []Nodo{{Equipo: a.ID, X: 5, Y: 6}}, []Grupo{})
	if err != nil || n.Revision != d.Revision+1 {
		t.Fatal(err)
	}
	if _, err := v.GuardarDiagrama(ctx, yo, Principal, d.Revision, []Nodo{}, nil); codigo(err) != 409 || fallo.De(err).Detalle["actual"] == nil {
		t.Fatal(err)
	}
	v.Reactivar(ctx, yo, b.ID)
	if len(v.Foto().Visibles(v.Foto().Diagramas[Principal])) != 2 {
		t.Fatal("guardar el diagrama perdió el sitio de un retirado")
	}
	for _, nodos := range [][]Nodo{{{Equipo: "x"}}, {{Equipo: a.ID}, {Equipo: a.ID}}, {{Equipo: a.ID, X: 1e9}}} {
		if _, err := v.GuardarDiagrama(ctx, yo, Principal, v.Foto().Diagramas[Principal].Revision, nodos, nil); codigo(err) != 400 {
			t.Fatal(nodos, err)
		}
	}
	if _, err := v.GuardarDiagrama(ctx, yo, "otro", 1, nil, nil); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestEnlaces(t *testing.T) {
	v, _, _ := abrir(t)
	a, b := crear(t, v, "A", 1), crear(t, v, "B", 2)
	p := "Gi0/9"
	x, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{a.ID, nil}, B: Extremo{b.ID, &p}, Tipo: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{b.ID, &p}, B: Extremo{a.ID, nil}, Tipo: "cable"}); codigo(err) != 409 {
		t.Fatal("repetido al revés", err)
	}
	if _, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{a.ID, nil}, B: Extremo{a.ID, nil}, Tipo: "cable"}); codigo(err) != 400 {
		t.Fatal(err)
	}
	if _, err := v.EditarEnlace(ctx, yo, x.ID, Enlace{A: Extremo{a.ID, nil}, B: Extremo{b.ID, nil}, Tipo: "logico"}); err != nil || v.Foto().Enlaces[0].Tipo != "logico" {
		t.Fatal(err)
	}
	if err := v.BorrarEnlace(ctx, yo, x.ID); err != nil {
		t.Fatal(err)
	}
	if err := v.BorrarEnlace(ctx, yo, x.ID); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestDeshacerAltaConEnlaces(t *testing.T) {
	v, _, _ := abrir(t)
	a := crear(t, v, "A", 1)
	b := crear(t, v, "B", 2)
	x, err := v.CrearEnlace(ctx, yo, Enlace{A: Extremo{Equipo: a.ID}, B: Extremo{Equipo: b.ID}, Tipo: "cable"})
	if err != nil {
		t.Fatal(err)
	}
	alta, _ := v.Revisiones(ctx, "equipo", b.ID, 0, 1)
	r, err := v.Deshacer(ctx, yo, alta[0].ID)
	if err != nil || len(v.Foto().Enlaces) != 0 || v.Foto().Equipo(b.ID) != nil {
		t.Fatal(err)
	}
	if _, err := v.Deshacer(ctx, yo, r.ID); err != nil || len(v.Foto().Enlaces) != 1 || v.Foto().Enlaces[0].ID != x.ID || len(v.Foto().Visibles(v.Foto().Diagramas[Principal])) != 2 {
		t.Fatal("rehacer no regresó todo", err)
	}
	v.BorrarEnlace(ctx, yo, x.ID)
	q, _ := v.Revisiones(ctx, "enlace", x.ID, 0, 1)
	v.Borrar(ctx, yo, b.ID, b.Nombre)
	if _, err := v.Deshacer(ctx, yo, q[0].ID); codigo(err) != 409 {
		t.Fatal(err)
	}
	w, _, _ := abrir(t)
	unico := crear(t, w, "Primero", 1)
	alta, _ = w.Revisiones(ctx, "equipo", unico.ID, 0, 1)
	if _, err := w.Deshacer(ctx, yo, alta[0].ID); err != nil {
		t.Fatal("la primera alta también se deshace", err)
	}
}

func TestLaFotoNuncaSeQuedaAtras(t *testing.T) {
	v, _, _ := abrir(t)
	e := crear(t, v, "A", 1)
	for i := range 400 {
		c, cortar := context.WithCancel(ctx)
		go func() { time.Sleep(time.Duration(i*10) * time.Microsecond); cortar() }()
		v.Editar(c, yo, e.ID, v.Foto().Equipo(e.ID).Revision, &Nuevo{Nombre: fmt.Sprint("N", i), Tipo: "tv"})
		f, err := leerFoto(ctx, v.b.Lee())
		if err != nil || f.Equipo(e.ID).Revision != v.Foto().Equipo(e.ID).Revision {
			t.Fatal(i, f.Equipo(e.ID).Revision, v.Foto().Equipo(e.ID).Revision, err)
		}
	}
}

func TestInterfacesConModoEIP(t *testing.T) {
	v, _, _ := abrir(t)
	p := func(s string) *string { return &s }
	crea := func(nombre string, l ...InterfazNueva) (*Equipo, error) {
		return v.Crear(ctx, yo, Nuevo{Nombre: nombre, Tipo: "tv", MACs: &[]string{mac(99)}, Interfaces: &l})
	}
	e, err := crea("A", InterfazNueva{MAC: mac(1), ModoIP: p("fija"), IP: p("192.0.2.10"), PoneIP: true}, InterfazNueva{MAC: mac(2)})
	if err != nil || len(e.Interfaces) != 2 || e.IPFija() != "192.0.2.10" || e.Interfaces[1].ModoIP != "dhcp" {
		t.Fatalf("interfaces manda sobre macs: %+v %v", e, err)
	}
	edita := func(l ...InterfazNueva) (*Equipo, error) {
		return v.Editar(ctx, yo, e.ID, v.Foto().Equipo(e.ID).Revision, &Nuevo{Nombre: "A", Tipo: "tv", Interfaces: &l})
	}
	id := e.Interfaces[0].ID
	if e, err = edita(InterfazNueva{MAC: mac(1)}); err != nil || e.IPFija() != "192.0.2.10" || e.Interfaces[0].ID != id || len(e.Interfaces) != 1 {
		t.Fatalf("lo que no se manda se conserva: %+v %v", e, err)
	}
	if e, err = edita(InterfazNueva{MAC: mac(1), ModoIP: p("reserva")}); err != nil || e.Interfaces[0].ModoIP != "reserva" || e.IPFija() != "192.0.2.10" {
		t.Fatal(e, err)
	}
	if e, err = edita(InterfazNueva{MAC: mac(1), ModoIP: p("dhcp"), PoneIP: true}); err != nil || e.Interfaces[0].IPEsperada != nil {
		t.Fatal("nula la quita", e, err)
	}
	for i, l := range []InterfazNueva{{MAC: mac(1), ModoIP: p("fija")}, {MAC: mac(1), ModoIP: p("dhcp"), IP: p("192.0.2.1"), PoneIP: true}, {MAC: mac(1), ModoIP: p("fija"), IP: p("no"), PoneIP: true},
		{MAC: mac(1), ModoIP: p("fija"), IP: p("127.0.0.1"), PoneIP: true}, {MAC: mac(1), ModoIP: p("rara")}, {MAC: "x"}} {
		if _, err := edita(l); codigo(err) != 400 {
			t.Error(i, err)
		}
	}
	edita(InterfazNueva{MAC: mac(1), ModoIP: p("fija"), IP: p("192.0.2.10"), PoneIP: true})
	if _, err := crea("B", InterfazNueva{MAC: mac(3), ModoIP: p("fija"), IP: p("192.0.2.10"), PoneIP: true}); codigo(err) != 409 {
		t.Fatal("dos equipos con la misma IP fija", err)
	}
}

// Una interfaz medida sin MAC no la puede mandar nadie (el contrato exige MAC): se queda igual y en su lugar.
func TestInterfacesSinMACSeConservan(t *testing.T) {
	v, _, _ := abrir(t)
	p := func(s string) *string { return &s }
	e := crear(t, v, "A", 1)
	// así las deja el importador: la de la MAC primero, luego una que solo tiene IP
	if err := v.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO interfaces VALUES ('0197a000-0000-7000-8000-000000000009', ?, NULL, 'fija', '192.0.2.50', 9)", e.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	edita := func(l ...InterfazNueva) *Equipo {
		t.Helper()
		r, err := v.Editar(ctx, yo, e.ID, v.Foto().Equipo(e.ID).Revision, &Nuevo{Nombre: "A", Tipo: "camara", Interfaces: &l})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	sin := func(r *Equipo) (k int) {
		t.Helper()
		k = slices.IndexFunc(r.Interfaces, func(i Interfaz) bool { return i.MAC == nil })
		if k < 0 || r.Interfaces[k].ID != "0197a000-0000-7000-8000-000000000009" || r.Interfaces[k].ModoIP != "fija" || *r.Interfaces[k].IPEsperada != "192.0.2.50" {
			t.Fatalf("la que no tiene MAC cambió: %+v", r.Interfaces)
		}
		return k
	}
	r := edita(InterfazNueva{MAC: mac(1), ModoIP: p("fija"), IP: p("192.0.2.10"), PoneIP: true})
	if sin(r) != 1 || r.IPFija() != "192.0.2.10" {
		t.Fatalf("cambió de lugar y con eso la IP del equipo: %s %+v", r.IPFija(), r.Interfaces)
	}
	if r = edita(InterfazNueva{MAC: mac(2)}); sin(r) != 1 || len(r.Interfaces) != 2 || *r.Interfaces[0].MAC != mac(2) {
		t.Fatalf("%+v", r.Interfaces)
	}
	if r = edita(); sin(r) != 0 || len(r.Interfaces) != 1 {
		t.Fatalf("vacío quita las que tienen MAC y nada más: %+v", r.Interfaces)
	}
}

func TestQuitarLugar(t *testing.T) {
	v, _, _ := abrir(t)
	e := crear(t, v, "A", 1)
	if e, err := v.QuitarLugar(ctx, yo, e.ID); err != nil || e.Lugar != nil {
		t.Fatal(e, err)
	}
	if _, err := v.QuitarLugar(ctx, yo, e.ID); codigo(err) != 409 {
		t.Fatal(err)
	}
}

// Una consola de videojuegos se apaga a propósito y no se vigila, salvo que al darla de alta se diga otra cosa.
func TestAltaDeConsola(t *testing.T) {
	v, _, _ := abrir(t)
	e, err := v.Crear(ctx, yo, Nuevo{Nombre: "Consola", Tipo: "consola"})
	if err != nil || e.Icono != "consola" || e.Vigilancia != (Vigilancia{Tipo: "ninguna", SeApagaAProposito: true}) {
		t.Fatalf("%+v %v", e, err)
	}
	e, err = v.Crear(ctx, yo, Nuevo{Nombre: "Otra", Tipo: "consola", Vigilancia: &Vigilancia{Tipo: "ping"}})
	if err != nil || e.Vigilancia != (Vigilancia{Tipo: "ping"}) {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err = v.Crear(ctx, yo, Nuevo{Nombre: "Tele", Tipo: "tv"}); err != nil || e.Vigilancia != (Vigilancia{Tipo: "ping"}) {
		t.Fatalf("%+v %v", e, err)
	}
}

// Cambiar la IP, la MAC o el flujo de una cámara con contraseña la deja en «falta» (en la misma revisión), salvo que quien
// llama haya comprobado el PIN. Así nadie sin PIN manda la contraseña guardada a otra dirección.
func TestCambiarDestinoQuitaElSecreto(t *testing.T) {
	v, _, _ := abrir(t)
	ip, otra := "192.0.2.40", "192.0.2.41"
	modo := "fija"
	e, err := v.Crear(ctx, yo, Nuevo{Nombre: "Cam", Tipo: "camara", Interfaces: &[]InterfazNueva{{MAC: mac(1), ModoIP: &modo, IP: &ip, PoneIP: true}}, Flujos: &[]Flujo{{Tipo: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	poner := func() *Equipo {
		t.Helper()
		if err := v.PonerSecreto(ctx, yo, e.ID); err != nil {
			t.Fatal(err)
		}
		return v.Foto().Equipo(e.ID)
	}
	editar := func(n Nuevo) string {
		t.Helper()
		x := poner()
		x, err := v.Editar(ctx, yo, x.ID, x.Revision, &n)
		if err != nil {
			t.Fatal(err)
		}
		return x.Flujos[0].Secreto
	}
	base := Nuevo{Nombre: "Cam", Tipo: "camara"}
	conIP := func(ip string, mac string) Nuevo {
		n := base
		n.Interfaces = &[]InterfazNueva{{MAC: mac, ModoIP: &modo, IP: &ip, PoneIP: true}}
		return n
	}
	otroNombre := base
	otroNombre.Nombre = "Cámara"
	if s := editar(otroNombre); s != "puesto" {
		t.Error("el nombre no la mueve:", s)
	}
	if s := editar(conIP(otra, mac(1))); s != "falta" {
		t.Error("otra IP:", s)
	}
	if s := editar(conIP(otra, mac(2))); s != "falta" {
		t.Error("otra MAC:", s)
	}
	conRuta := base
	uno := 1
	conRuta.Flujos = &[]Flujo{{Tipo: "dahua", Canal: &uno}}
	if s := editar(conRuta); s != "falta" {
		t.Error("otro flujo:", s)
	}
	conPIN := conIP(ip, mac(1))
	conPIN.ConservarSecreto = true
	if s := editar(conPIN); s != "puesto" {
		t.Error("con PIN se queda:", s)
	}
}

// El aparato nuevo de un reemplazo no hereda la contraseña de video: era del anterior.
func TestReemplazoDejaElSecretoEnFalta(t *testing.T) {
	v, _, _ := abrir(t)
	e, err := v.Crear(ctx, yo, Nuevo{Nombre: "Cam", Tipo: "camara", MACs: &[]string{mac(1)}, Flujos: &[]Flujo{{Tipo: "tapo"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.PonerSecreto(ctx, yo, e.ID); err != nil {
		t.Fatal(err)
	}
	n, err := v.Reemplazar(ctx, yo, e.ID, mac(9), visto)
	if err != nil || len(n.Flujos) != 1 || n.Flujos[0].Secreto != "falta" {
		t.Fatalf("%+v %v", n, err)
	}
}

// Audit 0.3: revisions were never pruned. Older than the limit and beyond the last 20 of each object, whole groups only, they go;
// how many is remembered, so a device that is deleted and comes back still counts past its old revision numbers.
func TestPodarRevisiones(t *testing.T) {
	v, _, _ := abrir(t)
	a := crear(t, v, "A", 1)
	for i := range 30 {
		if _, err := v.Editar(ctx, yo, a.ID, i+1, &Nuevo{Nombre: fmt.Sprint("A", i), Tipo: "camara"}); err != nil {
			t.Fatal(err)
		}
	}
	if v.Foto().Equipo(a.ID).Revision != 31 {
		t.Fatal(v.Foto().Equipo(a.ID).Revision)
	}
	viejo := time.Now().AddDate(-1, 0, 0).Unix()
	if err := v.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "UPDATE revisiones SET cuando = ?", viejo)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n, err := v.PodarRevisiones(ctx, time.Now().AddDate(0, 0, -183))
	if err != nil || n != 10 { // 31 - the last 20 - the alta, whose group also holds a recent revision of the diagram (groups go whole)
		t.Fatal(n, err)
	}
	if r, _ := v.Revisiones(ctx, "equipo", a.ID, 0, 100); len(r) != 21 {
		t.Fatal("the last 20 and the alta stay:", len(r))
	}
	if err := v.Borrar(ctx, yo, a.ID, v.Foto().Equipo(a.ID).Nombre); err != nil {
		t.Fatal(err)
	}
	revs, _ := v.Revisiones(ctx, "equipo", a.ID, 0, 1)
	if _, err := v.Deshacer(ctx, yo, revs[0].ID); err != nil {
		t.Fatal(err)
	}
	if r := v.Foto().Equipo(a.ID).Revision; r <= 31 {
		t.Fatal("it comes back with a revision an old edit could pass for:", r)
	}
	v.PodarRevisiones(ctx, time.Now().AddDate(0, 0, -183)) // the two new ones push two old ones out of the last 20
	if r, _ := v.Revisiones(ctx, "equipo", a.ID, 0, 100); len(r) < guardarRevisiones {
		t.Fatal("never fewer than the last 20:", len(r))
	}
}
