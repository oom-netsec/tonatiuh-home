package acciones

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
)

var ctx = context.Background()

type falso struct {
	mu       sync.Mutex
	err      error
	plan     *ordenes.EstadoPlan
	fin      *ordenes.Estado // cómo termina; nulo = no se sabe
	pide     []string
	disp     []ordenes.Disponible
	sinLeer  error    // lo que lee del switch falla con esto
	alPedir  func()   // corre al recibir un POST, antes de contestar
	lento    string   // esta ruta no contesta hasta que se acaba su tiempo
	switches []string // lo que contesta GET /switches
}

func (f *falso) Pedir(ctx context.Context, metodo, ruta string, datos, destino any) error {
	if ctx.Err() != nil && f.lento != "" { // como el de verdad: sin tiempo no contesta (solo en las pruebas que lo piden)
		return ctx.Err()
	}
	f.mu.Lock()
	if f.lento != "" && ruta == f.lento {
		f.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	defer f.mu.Unlock()
	f.pide = append(f.pide, metodo+" "+ruta)
	if metodo == "POST" {
		if f.alPedir != nil {
			f.alPedir()
		}
		if f.err != nil {
			return f.err
		}
		if o, es := datos.(ordenes.Plan); es {
			*destino.(*ordenes.EstadoPlan) = ordenes.EstadoPlan{ID: o.ID, Fase: ordenes.EnCurso}
		}
		if o, es := datos.(ordenes.Accion); es {
			*destino.(*ordenes.Estado) = ordenes.Estado{ID: o.ID, Accion: o.Accion, Puerto: o.Puerto, Fase: ordenes.EnCurso, Inicio: time.Now()}
		}
		return nil
	}
	switch d := destino.(type) {
	case *ordenes.EstadoPlan:
		if f.plan == nil {
			return fallo.NoExiste("no")
		}
		*d = *f.plan
	case *ordenes.Estado:
		if f.fin == nil {
			return fallo.NoExiste("no")
		}
		*d = *f.fin
		d.ID = ruta[len("/acciones/"):]
	case *[]ordenes.Disponible:
		if f.sinLeer != nil {
			return f.sinLeer
		}
		*d = []ordenes.Disponible{{Acciones: []string{"guardar"}}}
		if f.disp != nil {
			*d = f.disp
		}
	case *map[string]ordenes.Protegido:
		*d = map[string]ordenes.Protegido{"Gi0/3": {Aviso: "x"}}
	case *[]string:
		*d = f.switches
	}
	return nil
}

type banco struct {
	a   *Acciones
	f   *falso
	bit *bitacora.Bitacora
	b   *base.Base
	mu  sync.Mutex
	av  []ordenes.Estado
}

func nuevo(t *testing.T) *banco {
	t.Helper()
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	x := &banco{f: &falso{}, bit: bitacora.Nueva(b, "", time.Now), b: b}
	c, fin := context.WithCancel(ctx)
	x.a = Nuevas(c, x.f, b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(e ordenes.Estado) { x.mu.Lock(); x.av = append(x.av, e); x.mu.Unlock() })
	x.a.noLaConoce = 0
	t.Cleanup(func() { fin(); x.a.Esperar(); b.Cerrar() })
	return x
}

func texto(s string) *string { return &s }

func (x *banco) pedir(accion string) (ordenes.Estado, error) {
	return x.a.Ejecutar(ctx, ordenes.Accion{Accion: accion, Puerto: texto("Gi0/9"), PIN: "482913", Origen: "192.0.2.9"}, "jefe")
}

func (x *banco) rastro(t *testing.T) string {
	t.Helper()
	p, err := x.bit.Pagina(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, a := range p {
		b.WriteString(a.Que + "|" + a.Detalle + "|")
	}
	if strings.Contains(b.String(), "482913") {
		t.Fatal("el PIN quedó en la bitácora")
	}
	return b.String()
}

func TestAceptadaSigueHastaElFin(t *testing.T) {
	x := nuevo(t)
	x.f.fin = &ordenes.Estado{Accion: "apagar", Puerto: texto("Gi0/9"), Fase: ordenes.Hecha, Antes: texto("arriba"), Despues: texto("apagado"), Detalle: "arriba → apagado",
		Textos: textos.Textos{"antes": textos.T("accion.estado.arriba"), "despues": textos.T("accion.estado.apagado"), "detalle": textos.T("accion.cambio", "antes", textos.T("accion.estado.arriba"), "despues", textos.T("accion.estado.apagado"))}}
	e, err := x.pedir("apagar")
	if err != nil || e.Fase != ordenes.EnCurso {
		t.Fatal(e, err)
	}
	x.a.Esperar()
	if e, err = x.a.Estado(ctx, e.ID); err != nil || e.Fase != ordenes.Hecha || *e.Despues != "apagado" || e.Fin == nil || len(e.Textos) != 3 {
		t.Fatal(e, err)
	}
	if len(x.av) != 2 || x.av[1].Fase != ordenes.Hecha || len(x.av[1].Textos) != 3 {
		t.Fatal(x.av)
	}
	if r := x.rastro(t); !strings.Contains(r, "accion: apagar|arriba → apagado|accion: apagar|aceptada") {
		t.Fatal(r)
	}
	if s, _ := x.a.SinGuardar(ctx); !s {
		t.Fatal("hay cambios sin guardar")
	}
	x.f.fin = &ordenes.Estado{Accion: "probar_cable", Fase: ordenes.Hecha}
	x.pedir("probar_cable")
	x.a.Esperar()
	x.f.fin = &ordenes.Estado{Accion: "guardar", Fase: ordenes.Fallo}
	x.pedir("guardar")
	x.a.Esperar()
	if s, _ := x.a.SinGuardar(ctx); !s {
		t.Fatal("un guardar fallido no guardó")
	}
	x.f.fin = &ordenes.Estado{Accion: "guardar", Fase: ordenes.Hecha}
	x.pedir("guardar")
	x.a.Esperar()
	if s, _ := x.a.SinGuardar(ctx); s {
		t.Fatal("ya se guardó")
	}
	if h, err := x.a.Hechas(ctx, 0); err != nil || len(h) != 3 || h[0].Puerto != "Gi0/9" {
		t.Fatal(h, err)
	}
}

func TestRechazadaDejaRastro(t *testing.T) {
	x := nuevo(t)
	x.f.err = fallo.SinSesion("pin", "PIN incorrecto").Con(map[string]any{"bloqueo": true})
	if _, err := x.pedir("apagar"); fallo.De(err) == nil || fallo.De(err).HTTP != 401 {
		t.Fatal(err)
	}
	if r := x.rastro(t); !strings.Contains(r, "PIN incorrecto") || !strings.Contains(r, "bloqueo|") {
		t.Fatal(r)
	}
	var n int
	x.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM acciones").Scan(&n)
	if n != 0 {
		t.Fatal("una rechazada no es una acción")
	}
	if err := x.a.PIN(ctx, "1", "jefe", "x", "borrar respaldo", "switch"); fallo.De(err) == nil {
		t.Fatal(err)
	}
	x.f.err = nil
	if err := x.a.PIN(ctx, "1", "jefe", "x", "y", "z"); err != nil {
		t.Fatal(err)
	}
}

func TestSinEjecutor(t *testing.T) {
	x := nuevo(t)
	x.f.err = firma.ErrSinServicio
	if _, err := x.pedir("apagar"); fallo.De(err) == nil || fallo.De(err).HTTP != 503 {
		t.Fatal(err)
	}
	if r := x.rastro(t); !strings.Contains(r, "no contesta") {
		t.Fatal(r)
	}
	x.f.err = firma.ErrSinRespuesta
	_, err := x.pedir("apagar")
	if f := fallo.De(err); f == nil || f.HTTP != 503 || f.Detalle["accion"] == nil || strings.Contains(f.Mensaje, "no se hizo") {
		t.Fatal(err)
	}
	x.a.Esperar() // el ejecutor dice que no la conoce: termina como fallo, con rastro
	if r := x.rastro(t); !strings.Contains(r, "no sabe cómo terminó") {
		t.Fatal(r)
	}
}

func TestCortarLaConexionNoBorraElRastro(t *testing.T) {
	x := nuevo(t)
	x.f.err = fallo.SinSesion("pin", "PIN incorrecto")
	c, cortar := context.WithCancel(ctx)
	cortar()
	if err := x.a.PIN(c, "1", "jefe", "192.0.2.9", "borrar", "x"); fallo.De(err) == nil {
		t.Fatal(err)
	}
	c, cortar = context.WithCancel(ctx) // 1.16: se corta mientras el ejecutor contesta, no antes de llegar a él
	x.f.alPedir = cortar
	x.a.Ejecutar(c, ordenes.Accion{Accion: "apagar", Puerto: texto("Gi0/9"), PIN: "1", Origen: "192.0.2.9"}, "jefe")
	if r := x.rastro(t); strings.Count(r, "PIN incorrecto") != 2 || !slices.Contains(x.f.pide, "POST /acciones") {
		t.Fatal(r, x.f.pide)
	}
}

func TestRecuperarTrasReinicio(t *testing.T) {
	x := nuevo(t)
	x.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	x.f.fin = &ordenes.Estado{Accion: "bounce", Puerto: texto("Gi0/9"), Fase: ordenes.Hecha, Despues: texto("arriba")}
	if err := x.a.Recuperar(ctx); err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	if e, _ := x.a.Estado(ctx, "0197a000-0000-7000-8000-000000000001"); e.Fase != ordenes.Hecha {
		t.Fatal(e)
	}
	if _, err := x.a.Estado(ctx, "x"); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Fatal(err)
	}
}

// Quien mira recibe lo último leído; quien pregunta al ejecutor es solo Refrescar.
func TestDisponiblesNoPregunta(t *testing.T) {
	x := nuevo(t)
	if _, err := x.a.Disponibles(); fallo.De(err) == nil || fallo.De(err).HTTP != 503 || len(x.f.pide) != 0 {
		t.Fatal("antes de la primera lectura no se inventa una lista", err, x.f.pide)
	}
	x.a.Refrescar()
	for range 5 {
		if d, err := x.a.Disponibles(); err != nil || len(d) != 1 || x.a.Protegidos()["Gi0/3"].Aviso == "" {
			t.Fatal(d, err)
		}
	}
	if len(x.f.pide) != 3 { // protegidos, disponibles y a qué otros switches escribe (1.12): solo al refrescar
		t.Fatal(x.f.pide)
	}
	x.f.sinLeer = firma.ErrSinRespuesta
	x.a.Refrescar()
	if _, err := x.a.Disponibles(); fallo.De(err) == nil || fallo.De(err).HTTP != 503 || x.a.Protegidos()["Gi0/3"].Aviso == "" {
		t.Fatal("con el switch mudo: 503, y los protegidos siguen", err)
	}
	x.f.sinLeer = nil
	x.a.Refrescar()
	if _, err := x.a.Disponibles(); err != nil {
		t.Fatal(err)
	}
}

// Quien se entera de que una acción terminó ya ve lo que se puede hacer después de ella.
func TestAlTerminarSeVuelveALeer(t *testing.T) {
	x := nuevo(t)
	x.a.Refrescar()
	x.f.fin = &ordenes.Estado{Accion: "apagar", Fase: ordenes.Hecha}
	var visto []ordenes.Disponible
	x.a.avisar = func(e ordenes.Estado) {
		if e.Fase == ordenes.Hecha {
			visto, _ = x.a.Disponibles()
		} else {
			x.f.mu.Lock()
			x.f.disp = []ordenes.Disponible{{Acciones: []string{"prender"}}}
			x.f.mu.Unlock()
		}
	}
	if _, err := x.pedir("apagar"); err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	if len(visto) != 1 || visto[0].Acciones[0] != "prender" {
		t.Fatal(visto)
	}
}

func TestLuzDejaRastro(t *testing.T) {
	x := nuevo(t)
	no := false
	if err := x.a.Luz(ctx, true, &no, "jefe", "192.0.2.9", "equipo-1", "3D"); err != nil {
		t.Fatal(err)
	}
	r := x.rastro(t)
	p, err := x.bit.Pagina(ctx, 0, 10)
	if err != nil || len(p) != 2 || len(x.f.pide) != 1 || x.f.pide[0] != "POST /luz" {
		t.Fatal(err, r, x.f.pide)
	}
	for _, a := range p {
		if a.Quien != "jefe" || a.Desde != "192.0.2.9" || a.Que != "luz de la impresora 3D" || *a.Antes != "apagada" || *a.Despues != "encendida" || !a.OK || *a.Objeto != "equipo-1" {
			t.Fatalf("%+v", a)
		}
	}
	for _, c := range []struct {
		e    error
		http int
	}{{firma.ErrSinServicio, 503}, {firma.ErrSinRespuesta, 503}, {fallo.Conflicto("impresora", "no quiso"), 409}, {fallo.SinSesion("firma", "x"), 503}} {
		x.f.err = c.e
		if f := fallo.De(x.a.Luz(ctx, false, nil, "jefe", "x", "e", "3D")); f == nil || f.HTTP != c.http {
			t.Error(c.e, f)
		}
	}
	if p, _ = x.bit.Pagina(ctx, 0, 20); len(p) != 10 {
		t.Fatal("cada intento deja su asiento y su resultado", len(p))
	}
	x.f.pide = nil
	x.b.Cerrar() // sin bitácora no hay cambio
	if err := x.a.Luz(ctx, true, nil, "jefe", "x", "e", "3D"); err == nil || len(x.f.pide) != 0 {
		t.Fatal("se cambió sin asiento", err, x.f.pide)
	}
}

// Repetir lo mismo mientras otra acción corre deja un solo renglón; otra orden, otra persona u otra acción en curso, el suyo. Los PIN malos, todos.
func TestOcupadoNoLlenaLaBitacora(t *testing.T) {
	x := nuevo(t)
	ocupado := func(id string) error {
		return fallo.Conflicto("ocupado", "Hay otra acción en curso: bounce en Gi0/9").Con(map[string]any{"id": id})
	}
	renglones := func() int {
		p, err := x.bit.Pagina(ctx, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(p)
	}
	pide := func(que, quien, desde string, err error, quiero int) {
		t.Helper()
		x.f.err = err
		antes := renglones()
		for range 4 {
			if _, e := x.a.Ejecutar(ctx, ordenes.Accion{Accion: que, Puerto: texto("Gi0/9"), PIN: "482913", Origen: desde}, quien); fallo.De(e) == nil {
				t.Fatal(e)
			}
		}
		if n := renglones() - antes; n != quiero {
			t.Errorf("%s %s %s: %d renglones", que, quien, desde, n)
		}
	}
	pide("apagar", "jefe", "192.0.2.9", ocupado("a"), 1)
	pide("prender", "jefe", "192.0.2.9", ocupado("a"), 1)
	pide("apagar", "otro", "192.0.2.9", ocupado("a"), 1)
	pide("apagar", "jefe", "192.0.2.10", ocupado("a"), 1)
	pide("apagar", "jefe", "192.0.2.9", ocupado("b"), 1)
	pide("apagar", "jefe", "192.0.2.9", fallo.SinSesion("pin", "PIN incorrecto"), 4)
	pide("apagar", "jefe", "192.0.2.9", fallo.Conflicto("ocupado", "sin decir cuál"), 4)
}

// Los textos por clave viven en memoria: tras un reinicio queda el español guardado, y la bitácora nunca los lleva.
func TestTextosSoloEnMemoria(t *testing.T) {
	x := nuevo(t)
	x.f.fin = &ordenes.Estado{Accion: "guardar", Fase: ordenes.Hecha, Detalle: "configuración guardada", Textos: textos.Textos{"detalle": textos.T("accion.guardada")}}
	e, err := x.pedir("guardar")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	if e, _ = x.a.Estado(ctx, e.ID); len(e.Textos) != 1 {
		t.Fatalf("%+v", e)
	}
	otro := Nuevas(ctx, x.f, x.b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(ordenes.Estado) {})
	if e, err = otro.Estado(ctx, e.ID); err != nil || e.Textos != nil || e.Detalle != "configuración guardada" {
		t.Fatalf("%+v %v", e, err)
	}
	for range maxRecuerdo + 5 {
		x.a.recordar(ordenes.Estado{ID: ids.Nuevo()})
	}
	if len(x.a.recuerdo) != maxRecuerdo || len(x.a.orden) != maxRecuerdo {
		t.Fatal(len(x.a.recuerdo), len(x.a.orden))
	}
}

func (x *banco) hasta(t *testing.T, que string, f func() bool) {
	t.Helper()
	for limite := time.Now().Add(5 * time.Second); !f(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(limite) {
			t.Fatal(que)
		}
	}
}

// De la primera a la última pantalla: empieza, cada paso, y el final; y quien entra a media la ve.
func TestProgresoDeLaAccion(t *testing.T) {
	x := nuevo(t)
	if x.a.Actual() != nil {
		t.Fatal()
	}
	va := func(fase, paso string) {
		x.f.mu.Lock()
		x.f.fin = &ordenes.Estado{Accion: "bounce", Puerto: texto("Gi0/9"), Fase: fase, Paso: paso, DuraS: 65, Detalle: map[string]string{ordenes.Hecha: "reiniciado: arriba"}[fase]}
		x.f.mu.Unlock()
	}
	va(ordenes.EnCurso, "apagando")
	e, err := x.pedir("bounce")
	if err != nil || e.Quien != "jefe" || x.a.Actual() == nil || x.a.Actual().ID != e.ID {
		t.Fatal(e, err)
	}
	x.hasta(t, "el primer paso", func() bool { return x.a.Actual().Paso == "apagando" })
	va(ordenes.EnCurso, "esperando_enlace")
	x.hasta(t, "el segundo", func() bool { return x.a.Actual().Paso == "esperando_enlace" })
	if v, err := x.a.Estado(ctx, e.ID); err != nil || v.Paso != "esperando_enlace" || v.DuraS != 65 || v.Quien != "jefe" {
		t.Errorf("%+v %v", v, err)
	}
	time.Sleep(3 * sondeo) // sin cambios no se repite
	va(ordenes.Hecha, "")
	x.a.Esperar()
	x.mu.Lock()
	defer x.mu.Unlock()
	var pasos []string
	for _, a := range x.av {
		if a.Quien != "jefe" {
			t.Errorf("%+v", a)
		}
		pasos = append(pasos, a.Fase+" "+a.Paso)
	}
	if !slices.Equal(pasos, []string{"en_curso ", "en_curso apagando", "en_curso esperando_enlace", "hecha "}) || x.a.Actual() != nil {
		t.Error(pasos, x.a.Actual())
	}
	if v, _ := x.a.Estado(ctx, e.ID); v.Fase != ordenes.Hecha || v.Quien != "jefe" || v.DuraS != 65 || v.Paso != "" {
		t.Errorf("%+v", v)
	}
}

// El núcleo se reinicia a media acción: el ejecutor sigue, y en cuanto contesta vuelve a verse, con quien la mandó. Una que él no conoce no se enseña como en curso.
func TestProgresoTrasReinicio(t *testing.T) {
	x := nuevo(t)
	x.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	x.f.fin = &ordenes.Estado{Accion: "bounce", Puerto: texto("Gi0/9"), Fase: ordenes.EnCurso, Paso: "esperando", DuraS: 65}
	if err := x.a.Recuperar(ctx); err != nil || x.a.Actual() != nil {
		t.Fatal("todavía no se sabe si corre", err)
	}
	x.hasta(t, "que vuelva a verse", func() bool {
		a := x.a.Actual()
		return a != nil && a.Paso == "esperando" && a.Quien == "jefe" && a.DuraS == 65
	})
	x.f.mu.Lock()
	x.f.fin = &ordenes.Estado{Accion: "bounce", Puerto: texto("Gi0/9"), Fase: ordenes.Fallo, Detalle: "no"}
	x.f.mu.Unlock()
	x.a.Esperar()
	if x.a.Actual() != nil || x.av[len(x.av)-1].Fase != ordenes.Fallo {
		t.Fatalf("%+v", x.av)
	}
	y := nuevo(t)
	y.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000002','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	if err := y.a.Recuperar(ctx); err != nil {
		t.Fatal(err)
	}
	y.a.Esperar()
	if len(y.av) != 1 || y.av[0].Fase != ordenes.Fallo || y.a.Actual() != nil {
		t.Fatalf("%+v", y.av)
	}
	z := nuevo(t)
	z.f.err = fallo.Conflicto("ocupado", "x")
	if z.pedir("apagar"); z.a.Actual() != nil || len(z.av) != 0 {
		t.Fatal("una rechazada nunca corrió")
	}
}

func TestLuzSeVe(t *testing.T) {
	x := nuevo(t)
	var av []tareas.Tarea
	x.a.Tareas = tareas.Nuevo(time.Now, func(y tareas.Tarea) { av = append(av, y) })
	antes := false
	if err := x.a.Luz(ctx, true, &antes, "jefe", "192.0.2.9", "id-3d", "Impresora"); err != nil {
		t.Fatal(err)
	}
	x.f.err = firma.ErrSinRespuesta
	if err := x.a.Luz(ctx, false, nil, "jefe", "192.0.2.9", "id-3d", "Impresora"); err == nil {
		t.Fatal()
	}
	if len(av) != 4 || av[0].Fase != ordenes.EnCurso || av[0].Nombre != "Impresora" || av[0].Quien != "jefe" || *av[0].Antes != "apagada" || av[1].Fase != ordenes.Hecha || av[3].Fase != ordenes.Fallo || len(x.a.Tareas.Actuales()) != 0 {
		t.Fatalf("%+v", av)
	}
	for _, y := range []tareas.Tarea{av[1], av[3]} {
		if err := catalogo.Mismos(y.Textos, map[string]string{"detalle": y.Detalle, "despues": *y.Despues}); err != nil {
			t.Error(err)
		}
	}
}

// Lo crudo va a la bitácora y a ningún otro lado.
func TestLoCrudoSoloALaBitacora(t *testing.T) {
	x := nuevo(t)
	x.f.fin = &ordenes.Estado{Accion: "apagar", Puerto: texto("Gi0/9"), Fase: ordenes.Fallo, Detalle: "el equipo no contesta", Crudo: "write udp 192.0.2.61->192.0.2.2", Textos: textos.Textos{"detalle": textos.T("accion.fallo.equipo")}}
	e, err := x.pedir("apagar")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	if !strings.Contains(x.rastro(t), "192.0.2.61") {
		t.Error("no quedó rastro de qué dijo")
	}
	e, _ = x.a.Estado(ctx, e.ID)
	j, _ := json.Marshal(append(x.av, e))
	if strings.Contains(string(j), "192.0.2") || e.Detalle != "el equipo no contesta" {
		t.Errorf("%s", j)
	}
}

// B17 y B18 (1.16), con un segundo switch con escritura: el asiento final dice de qué switch es, y «sin guardar» del principal no lo
// apaga un «guardar» en otro.
func TestOtroSwitchEnElAsientoYSinGuardar(t *testing.T) {
	x := nuevo(t)
	sw2 := func(accion string, puerto *string) {
		t.Helper()
		x.f.mu.Lock()
		x.f.fin = &ordenes.Estado{Switch: "sw2", Accion: accion, Puerto: puerto, Fase: ordenes.Hecha}
		x.f.mu.Unlock()
		if _, err := x.a.Ejecutar(ctx, ordenes.Accion{Switch: "sw2", Accion: accion, Puerto: puerto, PIN: "482913", Origen: "192.0.2.9"}, "jefe"); err != nil {
			t.Fatal(err)
		}
		x.a.Esperar()
	}
	x.f.mu.Lock()
	x.f.fin = &ordenes.Estado{Accion: "apagar", Puerto: texto("Gi0/9"), Fase: ordenes.Hecha}
	x.f.mu.Unlock()
	x.pedir("apagar")
	x.a.Esperar()
	sw2("apagar", texto("Gi0/2"))
	sw2("guardar", nil)
	if s, _ := x.a.SinGuardar(ctx); !s {
		t.Fatal("el principal sigue sin guardar")
	}
	p, err := x.bit.Pagina(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p {
		if a.Que == "accion: apagar" && a.Detalle != "aceptada" && a.Objeto != nil && *a.Objeto == "Gi0/2" {
			t.Fatal("el asiento final no dice el switch:", *a.Objeto)
		}
	}
}

// Menor (1.16): si el principal se come su tiempo, los otros switches tienen el suyo: no quedan «todavía no se lee».
func TestRefrescarCadaSwitchSuTiempo(t *testing.T) {
	x := nuevo(t)
	defer func(d time.Duration) { topeDisp = d }(topeDisp)
	topeDisp = 200 * time.Millisecond
	x.f.mu.Lock()
	x.f.lento, x.f.switches = "/disponibles", []string{"switch", "sw2"}
	x.f.mu.Unlock()
	x.a.Refrescar()
	if _, err := x.a.DisponiblesDe("sw2"); err != nil {
		t.Fatal(err)
	}
}

// Menor (1.16): una acción suelta que acabó «no se sabe» (el ejecutor ya no la conoce) pudo cambiar la configuración: cuenta como sin
// guardar.
func TestNoSeSabeCuentaSinGuardar(t *testing.T) {
	x := nuevo(t)
	x.a.noLaConoce = 0
	if _, err := x.pedir("apagar"); err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	if s, err := x.a.SinGuardar(ctx); err != nil || !s {
		t.Fatal("no se sabe y no cuenta", s, err)
	}
}
