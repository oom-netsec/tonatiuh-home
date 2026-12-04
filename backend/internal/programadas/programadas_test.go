package programadas

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/plantillas"
	"tonatiuh/backend/internal/textos/catalogo"
)

func init() { catalogo.Vigilar() }

var ctx = context.Background()

type ejecutor struct {
	mu       sync.Mutex
	permisos map[string]ordenes.Permiso
	corrio   []time.Time
	err      error // a correr
	caido    error
	sinSaber bool   // lo recibe y no contesta
	fase     string // cómo va lo que corrió
	ahora    func() time.Time
}

func (e *ejecutor) Pedir(_ context.Context, metodo, ruta string, datos, destino any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.caido != nil {
		return e.caido
	}
	switch x := datos.(type) {
	case ordenes.PermisoNuevo:
		x.Creado = e.ahora().UTC()
		e.permisos[x.ID] = x.Permiso
		if e.sinSaber {
			return firma.ErrSinRespuesta
		}
		*destino.(*ordenes.Permiso) = x.Permiso
		return nil
	case ordenes.Ocasion:
		id := strings.TrimSuffix(strings.TrimPrefix(ruta, "/permisos/"), "/correr")
		p, hay := e.permisos[id]
		if !hay {
			return fallo.NoExiste("Ese cambio programado no existe").T("error.programada.no_existe")
		}
		if e.err != nil {
			return e.err
		}
		e.corrio = append(e.corrio, x.Tocaba)
		*destino.(*ordenes.Estado) = ordenes.Estado{ID: x.ID, Accion: p.Accion, Puerto: &p.Puerto, Fase: ordenes.EnCurso, Inicio: e.ahora()}
		return nil
	}
	if x, es := datos.(ordenes.Plan); es {
		*destino.(*ordenes.EstadoPlan) = ordenes.EstadoPlan{ID: x.ID, Puerto: x.Puerto, Fase: ordenes.EnCurso, Inicio: e.ahora()}
		return nil
	}
	if metodo == "DELETE" {
		delete(e.permisos, strings.TrimPrefix(ruta, "/permisos/"))
		return nil
	}
	switch d := destino.(type) {
	case *[]ordenes.Permiso:
		for _, p := range e.permisos {
			*d = append(*d, p)
		}
	case *ordenes.EstadoPlan:
		*d = ordenes.EstadoPlan{ID: strings.TrimPrefix(ruta, "/planes/"), Puerto: "Gi0/8", Fase: ordenes.EnCurso}
	case *ordenes.Estado:
		*d = ordenes.Estado{ID: strings.TrimPrefix(ruta, "/acciones/"), Accion: "bounce", Fase: e.fase, Detalle: "quedó abajo"}
	}
	return nil
}

type banco struct {
	t    *testing.T
	s    *Servicio
	e    *ejecutor
	b    *base.Base
	bit  *bitacora.Bitacora
	mu   sync.Mutex
	hora time.Time
	mono time.Duration
	sinc bool
	adm  func(string) bool
	av   int
}

func (x *banco) ahora() time.Time { x.mu.Lock(); defer x.mu.Unlock(); return x.hora }

// pasa el tiempo de verdad, revisando cada 5 s como el núcleo.
func (x *banco) pasa(d time.Duration) {
	x.t.Helper()
	for ; d > 0; d -= 5 * time.Second {
		x.mu.Lock()
		x.hora, x.mono = x.hora.Add(5*time.Second), x.mono+5*time.Second
		x.mu.Unlock()
		x.revisar()
	}
}

func (x *banco) revisar() {
	x.t.Helper()
	if err := x.s.Revisar(ctx); err != nil {
		x.t.Fatal(err)
	}
}

// salta la hora sin que pase el tiempo.
func (x *banco) salta(d time.Duration) { x.mu.Lock(); x.hora = x.hora.Add(d); x.mu.Unlock() }

var zona, _ = time.LoadLocation("Etc/GMT+6")

func nuevo(t *testing.T) *banco {
	t.Helper()
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	x := &banco{t: t, b: b, hora: time.Date(2026, 12, 2, 9, 59, 0, 0, time.UTC), sinc: true, adm: func(c string) bool { return c == "id-jefe" }, bit: bitacora.Nueva(b, "", time.Now)} // un minuto antes de las 4:00
	x.e = &ejecutor{permisos: map[string]ordenes.Permiso{}, fase: ordenes.Hecha, ahora: x.ahora}
	x.arranca()
	t.Cleanup(func() { b.Cerrar() })
	return x
}

// arranca un núcleo nuevo con la misma base.
func (x *banco) arranca() {
	c, fin := context.WithCancel(ctx)
	ac := acciones.Nuevas(c, x.e, x.b, x.bit, x.ahora, slog.New(slog.DiscardHandler), func(ordenes.Estado) {})
	x.t.Cleanup(func() { fin(); ac.Esperar() })
	x.s = Nuevo(x.b, x.bit, ac, zona, x.ahora, func() bool { x.mu.Lock(); defer x.mu.Unlock(); return x.sinc }, slog.New(slog.DiscardHandler))
	x.s.mono = func() time.Duration { x.mu.Lock(); defer x.mu.Unlock(); return x.mono }
	x.s.dormir = func(context.Context, time.Duration) { time.Sleep(5 * time.Millisecond) }
	x.s.EsAdmin = func(_ context.Context, c string) (bool, error) { return x.adm(c), nil }
	x.s.Avisar = func(Programada) { x.mu.Lock(); x.av++; x.mu.Unlock() }
	ac.AlCerrar = x.s.Cerrada
}

func (x *banco) crear(c agenda.Cuando) string {
	x.t.Helper()
	p, err := x.s.Crear(ctx, Programada{Accion: "bounce", Puerto: "Gi0/9", Cuando: c, Quien: "jefe", Cuenta: "id-jefe", Desde: "192.0.2.9"}, "482913", true)
	if err != nil {
		x.t.Fatal(err)
	}
	return p.ID
}

func (x *banco) una(id string) Programada {
	x.t.Helper()
	p, err := x.s.Una(ctx, id)
	if err != nil {
		x.t.Fatal(err)
	}
	return p
}

// ultima corrida: resultado y clave del motivo.
func (x *banco) ultima(id string) string {
	x.t.Helper()
	p := x.una(id)
	if len(p.Corridas) == 0 {
		return ""
	}
	return p.Corridas[0].Resultado + " " + p.Corridas[0].Textos["motivo"].Clave
}

func (x *banco) espera(id, quiero string) {
	x.t.Helper()
	for range 400 {
		if x.ultima(id) == quiero {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	x.t.Fatalf("%q, quería %q", x.ultima(id), quiero)
}

func (x *banco) rastro() string {
	p, err := x.bit.Pagina(ctx, 0, 100)
	if err != nil {
		x.t.Fatal(err)
	}
	var s strings.Builder
	for _, a := range p {
		s.WriteString(a.Quien + "|" + a.Que + "|" + a.Detalle + "\n")
	}
	if strings.Contains(s.String(), "482913") {
		x.t.Fatal("el PIN quedó en la bitácora")
	}
	return s.String()
}

var (
	alas4     = agenda.Cuando{Tipo: "una", Fecha: "2026-12-02", Hora: "04:00"}
	cadaDia   = agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"domingo", "lunes", "martes", "miercoles", "jueves", "viernes", "sabado"}}
	enPunto   = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	noApagado = "no_se_hizo programada.no.apagado"
	noReloj   = "no_se_hizo programada.no.reloj"
)

func TestCorreASuHoraUnaVez(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4)
	x.pasa(50 * time.Second)
	if x.ultima(id) != "" {
		t.Fatal("antes de tiempo")
	}
	x.pasa(3 * time.Minute)
	x.espera(id, "hecha programada.hecha")
	x.pasa(5 * time.Minute)
	p := x.una(id)
	if len(x.e.corrio) != 1 || !x.e.corrio[0].Equal(enPunto) || p.Activa || len(p.Corridas) != 1 || p.Corridas[0].Accion == nil {
		t.Fatalf("%v %+v", x.e.corrio, p)
	}
	if r := x.rastro(); !strings.Contains(r, "jefe|programada: crear") || !strings.Contains(r, "jefe|accion: bounce|aceptada") {
		t.Error(r)
	}
	if x.av < 3 {
		t.Error("sin avisar", x.av)
	}
}

func TestFalloNoSeRepite(t *testing.T) {
	x := nuevo(t)
	x.e.fase = ordenes.Fallo
	id := x.crear(alas4)
	x.pasa(2 * time.Minute)
	x.espera(id, "fallo ")
	x.pasa(2 * time.Minute)
	if len(x.e.corrio) != 1 || x.una(id).Corridas[0].Motivo != "quedó abajo" {
		t.Error(x.e.corrio, x.una(id).Corridas)
	}
}

func TestRelojQueSaltaNoDispara(t *testing.T) {
	x := nuevo(t)
	id, d := x.crear(alas4), x.crear(cadaDia)
	x.pasa(10 * time.Second)
	x.salta(90 * time.Second) // cae justo después de su hora: dentro del margen, pero saltó
	x.pasa(time.Minute)
	if x.ultima(id) != noReloj || x.ultima(d) != noReloj || len(x.e.corrio) != 0 {
		t.Fatal(x.ultima(id), x.ultima(d), x.e.corrio)
	}
	x.salta(72 * time.Hour)
	x.pasa(time.Minute)
	if n := len(x.una(d).Corridas); n != 4 || len(x.e.corrio) != 0 {
		t.Error(n, x.e.corrio)
	}
	if !strings.Contains(x.rastro(), "jefe|programada: no se hizo") {
		t.Error("sin rastro")
	}
}

func TestRelojQueRegresaNoRepite(t *testing.T) {
	x := nuevo(t)
	d := x.crear(cadaDia)
	x.pasa(2 * time.Minute)
	x.espera(d, "hecha programada.hecha")
	x.salta(-10 * time.Minute)
	x.pasa(20 * time.Minute)
	if len(x.e.corrio) != 1 || len(x.una(d).Corridas) != 1 {
		t.Error(x.e.corrio, x.una(d).Corridas)
	}
	x.mu.Lock()
	x.hora, x.mono = x.hora.Add(23*time.Hour+48*time.Minute), x.mono+23*time.Hour+48*time.Minute
	x.mu.Unlock()
	x.pasa(3 * time.Minute) // y al otro día sí
	x.hasta(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.corrio) == 2 })
}

func (x *banco) hasta(f func() bool) {
	x.t.Helper()
	for range 400 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	x.t.Fatal("no llegó")
}

func TestHoraSinSincronizar(t *testing.T) {
	x := nuevo(t)
	d := x.crear(cadaDia)
	x.pasa(5 * time.Second)
	x.sinc = false
	x.pasa(90 * time.Second)
	if x.ultima(d) != "" {
		t.Fatal("decidió con la hora sin sincronizar")
	}
	x.sinc = true
	x.pasa(10 * time.Second)
	if x.ultima(d) != noReloj || len(x.e.corrio) != 0 {
		t.Error(x.ultima(d), x.e.corrio)
	}
}

func TestPiApagadaASuHora(t *testing.T) {
	x := nuevo(t)
	id, d := x.crear(alas4), x.crear(cadaDia)
	x.pasa(5 * time.Second)
	x.salta(70 * time.Second) // dentro del margen: igual no se corre lo de antes de arrancar
	x.arranca()
	x.revisar()
	if x.ultima(id) != noApagado || x.ultima(d) != noApagado || len(x.e.corrio) != 0 || x.una(id).Activa || !x.una(d).Activa {
		t.Fatal(x.ultima(id), x.ultima(d), x.e.corrio)
	}
	x.e.mu.Lock()
	defer x.e.mu.Unlock()
	if _, queda := x.e.permisos[id]; queda || len(x.e.permisos) != 1 {
		t.Error("el permiso de la que ya pasó sigue")
	}
}

func TestMuerteALaMitad(t *testing.T) {
	for nombre, c := range map[string]struct {
		fase   string // de la acción guardada; vacía: nunca se pidió
		quiero string
	}{"sin pedir": {"", noApagado}, "ya hecha": {ordenes.Hecha, "hecha programada.hecha"}, "corriendo": {ordenes.EnCurso, "hecha programada.hecha"}} {
		t.Run(nombre, func(t *testing.T) {
			x := nuevo(t)
			id, accion := x.crear(alas4), "0197a000-0000-7000-8000-000000000009"
			if _, err := x.s.cambiar(ctx, id, func(p *Programada) ([]bitacora.Asiento, error) {
				p.Corridas = []Corrida{{Tocaba: enPunto, Resultado: EnCurso, Accion: &accion}}
				x.s.avanzar(p, enPunto)
				return nil, nil
			}); err != nil {
				t.Fatal(err)
			}
			if c.fase != "" {
				if err := x.b.Tx(ctx, func(tx base.Consultor) error {
					_, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES (?,'bounce','Gi0/9',?,'',?,'jefe','')", accion, c.fase, x.ahora().Unix())
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			x.salta(time.Minute)
			x.arranca()
			if err := x.s.Recuperar(ctx); err != nil {
				t.Fatal(err)
			}
			if err := x.s.ac.Recuperar(ctx); err != nil {
				t.Fatal(err)
			}
			x.espera(id, c.quiero)
			x.pasa(time.Minute)
			if len(x.e.corrio) != 0 {
				t.Error("se repitió")
			}
		})
	}
}

func TestRevalida(t *testing.T) {
	for nombre, c := range map[string]struct {
		f      func(*banco)
		quiero string
	}{
		"ya no es admin": {func(x *banco) { x.adm = func(string) bool { return false } }, "no_se_hizo programada.no.usuario"},
		"protegido": {func(x *banco) {
			x.e.err = fallo.Prohibido("puerto", "x").T("error.programada.puerto", "puerto", "Gi0/9")
		}, "no_se_hizo programada.no.protegido"},
		"cambió":             {func(x *banco) { x.e.err = fallo.Conflicto("cambio", "x").T("programada.no.cambio", "puerto", "Gi0/9") }, "no_se_hizo programada.no.cambio"},
		"ocupado":            {func(x *banco) { x.e.err = fallo.Conflicto("ocupado", "x").T("error.accion.falta_puerto") }, "no_se_hizo programada.no.ocupado"},
		"sin PIN":            {func(x *banco) { x.e.err = fallo.NoDisponible("ejecutor", "x").T("error.ejecutor.sin_pin") }, "no_se_hizo programada.no.pin"},
		"reloj del ejecutor": {func(x *banco) { x.e.err = fallo.Conflicto("reloj", "x").T("error.programada.reloj") }, noReloj},
		"sin permiso":        {func(x *banco) { clear(x.e.permisos) }, "no_se_hizo programada.no.permiso"},
		"switch mudo":        {func(x *banco) { x.e.err = fallo.Equipo("x").T("error.switch.no_contesta", "motivo", "x") }, "fallo programada.fallo.sin_contestar"},
		"sin PoE":            {func(x *banco) { x.e.err = fallo.Invalido("puerto", "x").T("error.accion.sin_poe", "puerto", "Gi0/9") }, "no_se_hizo programada.no.estado"},
		"ejecutor caído":     {func(x *banco) { x.e.caido = firma.ErrSinServicio }, "no_se_hizo programada.no.estado"},
		"PIN cambiado":       {func(x *banco) { x.e.err = fallo.Conflicto("cambio", "x").T("programada.no.pin_cambio") }, "no_se_hizo programada.no.pin_cambio"},
		"plan corriendo en otro puerto": {func(x *banco) {
			v := "PC"
			if _, err := x.s.ac.CorrerPlan(ctx, acciones.Aplicar, "482913", "jefe", "192.0.2.9", false, func() (acciones.Pedido, error) {
				return acciones.Pedido{Plan: acciones.Plan{ID: ids.Nuevo(), Puerto: "Gi0/8", Plantilla: "pc", Quien: "jefe", Inicio: x.ahora(), Copiar: []string{}, Inverso: []string{},
					Renglones: []acciones.RenglonPlan{{Paso: plantillas.Paso{ID: "descripcion", Accion: "descripcion", Valor: &v, Comando: "description PC"}, Resultado: ordenes.Pendiente}}},
					Cambios: []ordenes.CambioPlan{{Renglon: "descripcion", Accion: "descripcion", Valor: &v}}}, nil
			}); err != nil {
				x.t.Fatal(err)
			}
		}, "no_se_hizo programada.no.ocupado"},
		"plan abierto": {func(x *banco) {
			_ = x.b.Tx(ctx, func(tx base.Consultor) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES ('plan Gi0/9', '{\"fase\":\"en_curso\",\"puerto\":\"Gi0/9\"}')")
				return err
			})
		}, "no_se_hizo programada.no.plan"},
	} {
		t.Run(nombre, func(t *testing.T) {
			x := nuevo(t)
			id := x.crear(alas4)
			x.pasa(5 * time.Second)
			c.f(x)
			x.pasa(3 * time.Minute)
			if x.ultima(id) != c.quiero || len(x.e.corrio) != 0 || len(x.una(id).Corridas) != 1 {
				t.Error(x.una(id).Corridas)
			}
			if !strings.Contains(x.rastro(), "jefe|programada: no se hizo") {
				t.Error("sin rastro")
			}
		})
	}
}

// La segunda espera a que acabe la primera; si se cancela mientras, no corre.
func TestDosALaMismaHora(t *testing.T) {
	x := nuevo(t)
	x.e.fase = ordenes.EnCurso
	var enCola []int
	x.s.dormir = func(context.Context, time.Duration) {
		x.e.mu.Lock()
		enCola = append(enCola, len(x.e.corrio))
		x.e.fase = ordenes.Hecha
		x.e.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	a := x.crear(alas4)
	b := x.crear(agenda.Cuando{Tipo: "una", Fecha: "2026-12-02", Hora: "04:00"})
	x.pasa(3 * time.Minute)
	x.espera(a, "hecha programada.hecha")
	x.espera(b, "hecha programada.hecha")
	if len(enCola) == 0 || enCola[0] != 1 {
		t.Error("la segunda no esperó", enCola)
	}
}

func TestCanceladaEnLaCola(t *testing.T) {
	x := nuevo(t)
	x.e.fase = ordenes.EnCurso
	a, b := x.crear(alas4), x.crear(alas4)
	x.s.dormir = func(context.Context, time.Duration) {
		x.e.mu.Lock()
		x.e.fase = ordenes.Hecha
		x.e.mu.Unlock()
		for _, id := range []string{a, b} { // la que está formada
			if p := x.una(id); p.Activa && len(p.Corridas) == 0 {
				if err := x.s.Cancelar(ctx, id, "otro", ""); err != nil {
					x.t.Error(err)
				}
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	x.pasa(2 * time.Minute)
	x.hasta(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.corrio) == 1 })
	if len(x.una(a).Corridas)+len(x.una(b).Corridas) != 1 {
		t.Error(x.una(a).Corridas, x.una(b).Corridas)
	}
}

// La hora salta dos años y se corrige: la agenda vuelve, y lo dice.
func TestSaltoEnormeYRegreso(t *testing.T) {
	x := nuevo(t)
	d := x.crear(cadaDia)
	x.pasa(10 * time.Second)
	dos := (2*365*24 + 3) * time.Hour
	x.salta(dos)
	x.pasa(time.Minute)
	x.salta(-dos)
	x.pasa(5 * time.Second)
	p := x.una(d)
	if p.Vista.After(x.ahora()) || len(p.Corridas) != 1 || x.ultima(d) != noReloj || p.Corridas[0].Tocaba.After(x.ahora()) {
		t.Fatalf("%+v", p)
	}
	x.arranca() // y queda guardado
	x.mu.Lock()
	x.hora, x.mono = x.hora.Add(23*time.Hour+50*time.Minute), 0
	x.mu.Unlock()
	x.revisar()
	x.pasa(15 * time.Minute)
	x.hasta(func() bool { x.e.mu.Lock(); defer x.e.mu.Unlock(); return len(x.e.corrio) == 1 })
	if len(x.una(d).Corridas) > 3 {
		t.Error(x.una(d).Corridas)
	}
}

// Al regresar la hora, la ocasión que acaba de pasar tampoco se corre.
func TestRegresaJustoDespuesDeSuHora(t *testing.T) {
	x := nuevo(t)
	d := x.crear(cadaDia)
	x.pasa(5 * time.Second)
	x.salta(48 * time.Hour)
	x.pasa(5 * time.Second)
	x.salta(-48*time.Hour + 90*time.Second) // 4:00:40
	x.pasa(time.Minute)
	if len(x.e.corrio) != 0 || x.ultima(d) != noReloj {
		t.Error(x.e.corrio, x.una(d).Corridas)
	}
}

func TestTardeNoSeCorre(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4)
	x.pasa(5 * time.Second)
	x.mu.Lock() // el núcleo se atoró: pasó el tiempo de verdad, sin que nadie mirara
	x.hora, x.mono = x.hora.Add(4*time.Minute), x.mono+4*time.Minute
	x.mu.Unlock()
	x.revisar()
	if x.ultima(id) != "no_se_hizo programada.no.ocupado" || len(x.e.corrio) != 0 {
		t.Error(x.ultima(id))
	}
	if len(x.e.permisos) != 0 {
		t.Error("el permiso de la que se perdió sigue")
	}
}

func TestCrearALaMitadNoDejaPermiso(t *testing.T) {
	x := nuevo(t)
	p := Programada{Accion: "bounce", Puerto: "Gi0/9", Cuando: alas4, Quien: "jefe", Cuenta: "id-jefe"}
	x.e.sinSaber = true
	if _, err := x.s.Crear(ctx, p, "482913", true); err == nil || len(x.e.permisos) != 0 {
		t.Fatal("no se supo si se dio", err, x.e.permisos)
	}
	x.e.sinSaber = false
	if err := x.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "CREATE TRIGGER lleno BEFORE INSERT ON ajustes WHEN NEW.clave LIKE 'programada %' BEGIN SELECT RAISE(ABORT, 'disco lleno'); END")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := x.s.Crear(ctx, p, "482913", true); err == nil || len(x.e.permisos) != 0 {
		t.Fatal("la base falló y quedó el permiso", err, x.e.permisos)
	}
	if l, _ := x.s.Lista(ctx); len(l) != 0 {
		t.Error(l)
	}
}

func TestFilaDanadaNoDetieneLaAgenda(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4)
	if err := x.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES ('programada rota', '{\"id\":'), ('programada vacia', '{}')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	x.pasa(2 * time.Minute)
	x.espera(id, "hecha programada.hecha")
}

func TestPermisoRevocadoSeDice(t *testing.T) {
	x := nuevo(t)
	d := x.crear(cadaDia)
	if _, m := x.s.SinPermiso(d); m != nil {
		t.Fatal("todavía no se pregunta")
	}
	x.pasa(5 * time.Second)
	if _, m := x.s.SinPermiso(d); m != nil {
		t.Fatal(m)
	}
	av := x.av
	p := x.e.permisos[d]
	p.Revocado = true
	x.e.permisos[d] = p
	x.s.cuadrar(ctx)
	if _, m := x.s.SinPermiso(d); m == nil || m.Clave != "programada.no.pin_cambio" || x.av != av+1 {
		t.Error(m, x.av)
	}
	delete(x.e.permisos, d)
	x.s.cuadrar(ctx)
	if _, m := x.s.SinPermiso(d); m == nil || m.Clave != "programada.no.permiso" {
		t.Error(m)
	}
	if r := x.rastro(); !strings.Contains(r, "semanal domingo lunes") || !strings.Contains(r, "Etc/GMT+6") {
		t.Error("bitácora sin días o zona", r)
	}
}

func TestCancelar(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4)
	x.e.caido = firma.ErrSinServicio
	if x.s.Cancelar(ctx, id, "otro", "192.0.2.8") == nil || !x.una(id).Activa {
		t.Fatal("sin ejecutor no se canceló nada")
	}
	x.e.caido = nil
	if err := x.s.Cancelar(ctx, id, "otro", "192.0.2.8"); err != nil {
		t.Fatal(err)
	}
	if f := fallo.De(x.s.Cancelar(ctx, id, "otro", "")); f == nil || f.HTTP != 409 {
		t.Error("dos veces")
	}
	x.pasa(3 * time.Minute)
	if p := x.una(id); p.Cancelada.Quien != "otro" || len(p.Corridas) != 0 || len(x.e.corrio) != 0 || len(x.e.permisos) != 0 || !strings.Contains(x.rastro(), "otro|programada: cancelar") {
		t.Error(p)
	}
	if f := fallo.De(x.s.Cancelar(ctx, "nada", "otro", "")); f == nil || f.HTTP != 404 {
		t.Error("no existe")
	}
}

func TestPermisoHuerfano(t *testing.T) {
	x := nuevo(t)
	id := x.crear(cadaDia)
	x.e.permisos["huerfano"] = ordenes.Permiso{ID: "huerfano"}
	x.pasa(5 * time.Second)
	if len(x.e.permisos) != 1 || x.e.permisos[id].ID == "" {
		t.Error(x.e.permisos)
	}
}

func TestPermisoDistintoSeQuita(t *testing.T) {
	x := nuevo(t)
	id := x.crear(cadaDia)
	p := x.e.permisos[id]
	p.Accion = "apagar" // quedó de otra: el ejecutor correría lo que dice su permiso, no lo de aquí
	x.e.permisos[id] = p
	x.s.cuadrar(ctx)
	if _, queda := x.e.permisos[id]; queda {
		t.Fatal("el permiso distinto se quita")
	}
	if _, m := x.s.SinPermiso(id); m == nil || m.Clave != "programada.no.permiso" {
		t.Error(m)
	}
}

// 1.16: una por confirmar no corre ni cuadra un permiso; se puede cancelar (sin permiso que quitar) y ya no se confirma.
func TestPorConfirmarNoCorreYSeCancela(t *testing.T) {
	x := nuevo(t)
	aviso := "Se cae el AP"
	p := Programada{ID: "0197a000-0000-7000-8000-0000000000f7", Accion: "bounce", Puerto: "Gi0/9", Cuando: cadaDia,
		Zona: zona.String(), Quien: "jefe", Cuenta: "id-jefe", Desde: "192.0.2.9", Creada: x.ahora(), Vista: x.ahora(), PorConfirmar: true, Aviso: &aviso, Corridas: []Corrida{}}
	if err := x.b.Tx(ctx, func(tx base.Consultor) error { return x.s.PonerEn(ctx, tx, p) }); err != nil {
		t.Fatal(err)
	}
	x.pasa(2 * time.Minute) // le tocaba a las 4:00
	if len(x.e.corrio) != 0 || len(x.una(p.ID).Corridas) != 0 {
		t.Fatal("corrió sin confirmar", x.e.corrio)
	}
	if err := x.s.Cancelar(ctx, p.ID, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if c := x.una(p.ID); c.PorConfirmar || c.Activa || c.Cancelada == nil {
		t.Fatalf("%+v", c)
	}
	if _, err := x.s.Confirmar(ctx, p.ID, "482913", true, "jefe", "id-jefe", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).Codigo != "no_por_confirmar" {
		t.Fatal(err)
	}
	if len(x.e.permisos) != 0 {
		t.Fatal(x.e.permisos)
	}
}

// Menor (1.16): si cambia la zona de la configuración, cada programada sigue en la suya (la que tiene su permiso): no corre a otra hora
// ni se dan todas por perdidas.
func TestCambiarDeZonaNoMueveLasProgramadas(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4) // las 4:00 en la Ciudad de México = 10:00 UTC
	x.s.zona = time.UTC
	x.pasa(4 * time.Minute)
	x.espera(id, "hecha programada.hecha")
	if len(x.e.corrio) != 1 || !x.e.corrio[0].Equal(enPunto) {
		t.Fatal(x.e.corrio)
	}
}

// Menor (1.16): un error de la base al revisar quién la programó no se anota como «ya no puede cambiar nada».
func TestErrorDeBaseNoEsQueYaNoPuede(t *testing.T) {
	x := nuevo(t)
	id := x.crear(alas4)
	x.s.EsAdmin = func(context.Context, string) (bool, error) { return false, errors.New("base ocupada") }
	x.pasa(4 * time.Minute)
	if u := x.ultima(id); u != "no_se_hizo programada.no.estado" {
		t.Fatal(u)
	}
}

// Revisión de 1.16: confirmar una que no está por confirmar se niega sin llegar al ejecutor: la activa conserva su permiso.
func TestConfirmarUnaActivaNoTocaAlEjecutor(t *testing.T) {
	x := nuevo(t)
	id := x.crear(cadaDia)
	if _, err := x.s.Confirmar(ctx, id, "482913", true, "jefe", "id-jefe", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).Codigo != "no_por_confirmar" {
		t.Fatal(err)
	}
	x.e.mu.Lock()
	_, hay := x.e.permisos[id]
	x.e.mu.Unlock()
	if !hay {
		t.Fatal("le quitó el permiso a la activa")
	}
}
