// Package acciones es el lado del núcleo: manda la orden al ejecutor, sigue su avance, deja rastro y avisa. No tiene credenciales ni PIN.
package acciones

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
)

const (
	sondeo      = 500 * time.Millisecond
	topePIN     = 15 * time.Second
	topePedir   = 45 * time.Second // valida contra el switch y verifica el PIN
	topeLuz     = 20 * time.Second
	maxRecuerdo = 200
	espDisp     = 3 * time.Second // lo que el final de una acción espera a la lectura nueva
)

var topeDisp = 15 * time.Second // por switch: el switch puede tardar

const detalleNoSabe = "el ejecutor no sabe cómo terminó: revisa el puerto"

// Ejecutor es el otro lado del socket.
type Ejecutor interface {
	Pedir(ctx context.Context, metodo, ruta string, datos, destino any) error
}

// Acciones del núcleo.
type Acciones struct {
	e      Ejecutor
	b      *base.Base
	bit    *bitacora.Bitacora
	ahora  func() time.Time
	log    *slog.Logger
	avisar func(ordenes.Estado)
	vivas  sync.WaitGroup
	ctx    context.Context

	AlCerrar   func(ordenes.Estado) // opcional: cómo acabó cada una, ya guardada
	AvisarPlan func(Plan)           // opcional: cada cambio de un plan de puerto
	Tareas     *tareas.Registro     // opcional: donde se ve la luz mientras se pide

	vueltas    atomic.Int64 // planes mandados
	mandando   atomic.Bool
	muPlan     sync.Mutex // un plan a la vez se elige, se guarda y se manda
	muVivo     sync.Mutex
	plan       *Plan                     // el plan que corre; nulo si ninguno
	programada map[string]string         // acción → cambio programado que la pidió
	curso      *ordenes.Estado           // la que el ejecutor dice que corre; nula si ninguna
	recuerdo   map[string]ordenes.Estado // textos y duración de las últimas, en memoria: la tabla guarda solo el español
	orden      []string

	noLaConoce time.Duration // cuánto se espera antes de creer que el ejecutor no la recibió

	muRechazo sync.Mutex
	cursoDe   string          // acción que estaba en curso en los últimos rechazos por ocupado
	anotados  map[string]bool // los que ya tienen renglón con esa en curso

	una   sync.Mutex // una lectura a la vez
	mu    sync.Mutex // lo último leído; nunca se tiene mientras se pregunta
	disp  []ordenes.Disponible
	prot  map[string]ordenes.Protegido
	dispE error              // cómo salió la última lectura
	otros map[string]*deOtro // los demás switches a los que escribe el ejecutor
}

// deOtro: lo último leído de otro switch.
type deOtro struct {
	disp  []ordenes.Disponible
	prot  map[string]ordenes.Protegido
	dispE error
}

// Nuevas. ctx termina con el servicio.
func Nuevas(ctx context.Context, e Ejecutor, b *base.Base, bit *bitacora.Bitacora, ahora func() time.Time, log *slog.Logger, avisar func(ordenes.Estado)) *Acciones {
	return &Acciones{ctx: ctx, e: e, b: b, bit: bit, ahora: ahora, log: log, avisar: avisar, recuerdo: map[string]ordenes.Estado{}, programada: map[string]string{}, noLaConoce: topePedir + 5*time.Second,
		dispE: fallo.NoDisponible("ejecutor", "Todavía no se lee el switch").T("error.ejecutor.sin_leer")}
}

// Esperar a los que siguen una acción.
func (a *Acciones) Esperar() { a.vivas.Wait() }

func sinEjecutor(err error) error {
	if errors.Is(err, firma.ErrSinServicio) || errors.Is(err, firma.ErrSinRespuesta) {
		return fallo.NoDisponible("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if f := fallo.De(err); f != nil && strings.HasPrefix(f.Codigo, "firma") { // su 401 es entre servicios, no del usuario
		return fallo.NoDisponible("ejecutor", "El ejecutor no reconoce al núcleo: revisa la llave y el reloj").T("error.ejecutor.no_reconoce")
	}
	return err
}

// PIN verifica con el ejecutor y deja rastro de los fallos. que y objeto dicen para qué se pidió.
func (a *Acciones) PIN(ctx context.Context, pin, quien, desde, que, objeto string) error {
	// si quien pide corta la conexión, el intento se cuenta y se anota igual
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topePIN)
	defer fin()
	err := a.e.Pedir(ctx, "POST", "/pin", ordenes.PIN{PIN: pin, Origen: desde}, nil)
	if err == nil {
		return nil
	}
	return errors.Join(sinEjecutor(err), a.anotarPIN(context.WithoutCancel(ctx), err, quien, desde, que, objeto))
}

// FijarPIN del primer arranque (0.1): el ejecutor lo guarda solo si no hay uno.
func (a *Acciones) FijarPIN(ctx context.Context, pin string) error {
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topePIN)
	defer fin()
	return sinEjecutor(a.e.Pedir(ctx, "POST", "/pin/fijar", ordenes.PIN{PIN: pin}, nil))
}

func (a *Acciones) anotarPIN(ctx context.Context, err error, quien, desde, que, objeto string) error {
	f := fallo.De(err)
	if f == nil {
		return nil
	}
	if curso, _ := f.Detalle["id"].(string); f.Codigo == "ocupado" && curso != "" { // el PIN era bueno: repetir lo mismo mientras corre esa acción no dice nada nuevo
		a.muRechazo.Lock()
		defer a.muRechazo.Unlock()
		if a.cursoDe != curso {
			a.cursoDe, a.anotados = curso, map[string]bool{}
		}
		k := strings.Join([]string{quien, desde, que, objeto}, "\n")
		if a.anotados[k] {
			return nil
		}
		if e := a.bit.Asentar(ctx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: bitacora.Texto(objeto), Detalle: f.Mensaje}); e != nil {
			return e
		}
		a.anotados[k] = true
		return nil
	}
	if e := a.bit.Asentar(ctx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: bitacora.Texto(objeto), Detalle: f.Mensaje}); e != nil {
		return e
	}
	if f.Detalle["bloqueo"] == true {
		return a.bit.Asentar(ctx, bitacora.Asiento{Quien: quien, Desde: desde, Que: "bloqueo", Detalle: "acciones bloqueadas 15 min tras 5 PIN incorrectos"})
	}
	return nil
}

// Ejecutar pide una acción. Regresa en cuanto el ejecutor la acepta; el avance llega por el flujo en vivo.
func (a *Acciones) Ejecutar(ctx context.Context, o ordenes.Accion, quien string) (ordenes.Estado, error) {
	o.ID = ids.Nuevo()
	objeto := ""
	if o.Puerto != nil {
		objeto = limpio(*o.Puerto)
	}
	if o.Switch != "" && o.Switch != lectura.Principal { // en la tabla y en la bitácora, «<clave> <puerto>»
		objeto = strings.TrimSpace(o.Switch + " " + objeto)
	}
	e, err := a.pedir(ctx, ordenes.Estado{ID: o.ID, Accion: limpio(o.Accion), Puerto: bitacora.Texto(objeto)}, "/acciones", o, quien, o.Origen)
	if err != nil && e.Fase == "" { // rechazada, o no hubo a quién pedirla: todo intento queda en la bitácora
		err = errors.Join(err, a.anotarPIN(context.WithoutCancel(ctx), err, quien, o.Origen, "accion: "+e.Accion, objeto))
	}
	return e, err
}

// CorrerProgramada pide una que el ejecutor ya tiene permitida. Si no la acepta, no queda nada corriendo (fase vacía).
func (a *Acciones) CorrerProgramada(ctx context.Context, id, permiso, accion, puerto string, tocaba time.Time, quien, desde string) (ordenes.Estado, error) {
	a.muVivo.Lock()
	a.programada[id] = permiso
	a.muVivo.Unlock()
	return a.pedir(ctx, ordenes.Estado{ID: id, Accion: accion, Puerto: &puerto, Programada: permiso}, "/permisos/"+permiso+"/correr", ordenes.Ocasion{ID: id, Tocaba: tocaba}, quien, desde)
}

// DeProgramada recuerda qué acción en curso pidió un cambio programado (tras un reinicio).
func (a *Acciones) DeProgramada(id, permiso string) {
	a.muVivo.Lock()
	a.programada[id] = permiso
	a.muVivo.Unlock()
}

// Llamar al ejecutor, para quien lleva otra cosa con él (los permisos de los programados).
func (a *Acciones) Llamar(ctx context.Context, metodo, ruta string, datos, destino any) error {
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topePedir)
	defer fin()
	err := a.e.Pedir(ctx, metodo, ruta, datos, destino)
	if errors.Is(err, firma.ErrSinRespuesta) {
		return errors.Join(ErrNoSeSabe, sinEjecutor(err))
	}
	return sinEjecutor(err)
}

// Preguntar al ejecutor algo que no cambia nada: se corta con ctx.
func (a *Acciones) Preguntar(ctx context.Context, ruta string, destino any) error {
	ctx, fin := context.WithTimeout(ctx, topePedir)
	defer fin()
	return sinEjecutor(a.e.Pedir(ctx, "GET", ruta, nil, destino))
}

// ErrNoSeSabe si el ejecutor alcanzó a recibirlo.
var ErrNoSeSabe = errors.New("no se sabe si el ejecutor lo recibió")

// AnotarRechazo deja rastro de un permiso que no se dio.
func (a *Acciones) AnotarRechazo(ctx context.Context, err error, quien, desde, que, objeto string) error {
	return a.anotarPIN(context.WithoutCancel(ctx), err, quien, desde, que, objeto)
}

// pedir al ejecutor una acción ya con su id. Fase vacía: no la aceptó.
func (a *Acciones) pedir(ctx context.Context, e ordenes.Estado, ruta string, datos any, quien, desde string) (ordenes.Estado, error) {
	// se anota antes de pedirla: si el núcleo muere a la mitad, Recuperar sabe que existió
	e.Fase, e.Inicio = ordenes.EnCurso, a.ahora().UTC()
	if err := a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES (?,?,?,?,'',?,?,?)",
		e.ID, e.Accion, e.Puerto, e.Fase, e.Inicio.Unix(), quien, desde); err != nil {
		e.Fase = ""
		return e, err
	}
	pide, fin := context.WithTimeout(context.WithoutCancel(ctx), topePedir) // que quien pide se vaya no deja la orden a medias
	defer fin()
	programada, objeto := e.Programada, e.Puerto
	err := a.e.Pedir(pide, "POST", ruta, datos, &e)
	e.Programada = programada
	if errors.Is(err, firma.ErrSinRespuesta) { // no se sabe si alcanzó a aceptarla: se pregunta
		a.seguir(e.ID, quien, desde)
		return e, fallo.NoDisponible("ejecutor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.ejecutor.no_se_sabe").Con(map[string]any{"accion": e.ID})
	}
	if err != nil {
		e.Fase = ""
		a.muVivo.Lock()
		delete(a.programada, e.ID)
		a.muVivo.Unlock()
		return e, errors.Join(sinEjecutor(err), a.exec(context.WithoutCancel(ctx), "DELETE FROM acciones WHERE id = ?", e.ID))
	}
	if err := a.bit.Asentar(context.WithoutCancel(ctx), bitacora.Asiento{Quien: quien, Desde: desde, Que: "accion: " + e.Accion, Objeto: objeto, OK: true, Detalle: "aceptada"}); err != nil {
		a.log.Error("acción aceptada sin anotar", "id", e.ID, "error", err)
	}
	e = a.ponerCurso(e, quien)
	a.seguir(e.ID, quien, desde)
	return e, nil
}

// ponerCurso anota la que corre y avisa si es nueva o cambió de paso.
func (a *Acciones) ponerCurso(e ordenes.Estado, quien string) ordenes.Estado {
	e.Quien, e.Crudo = quien, ""
	a.muVivo.Lock()
	e.Programada = a.programada[e.ID]
	igual := a.curso != nil && a.curso.ID == e.ID && a.curso.Paso == e.Paso
	a.curso = &e
	a.muVivo.Unlock()
	if !igual {
		a.avisar(e)
	}
	return e
}

// Actual es la acción que corre ahora, para quien entra a media.
func (a *Acciones) Actual() *ordenes.Estado {
	a.muVivo.Lock()
	defer a.muVivo.Unlock()
	return a.curso
}

// Luz de la impresora 3D por el ejecutor. Se anota antes de pedirla (sin asiento no hay cambio) y otra vez con el resultado.
func (a *Acciones) Luz(ctx context.Context, encendida bool, antes *bool, quien, desde, equipo, nombre string) (err error) {
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topeLuz) // que quien pide se vaya no la deja a medias
	defer fin()
	modo := func(si bool) *string {
		if si {
			return bitacora.Texto("encendida")
		}
		return bitacora.Texto("apagada")
	}
	x := bitacora.Asiento{Quien: quien, Desde: desde, Que: "luz de la impresora 3D", Objeto: bitacora.Texto(equipo), Despues: modo(encendida), OK: true, Detalle: "pedida"}
	if antes != nil {
		x.Antes = modo(*antes)
	}
	if err := a.bit.Asentar(ctx, x); err != nil {
		return err
	}
	claves := map[bool]string{true: "tarea.luz.encendida", false: "tarea.luz.apagada"}
	tt := textos.Textos{"despues": textos.T(claves[encendida])}
	if antes != nil {
		tt["antes"] = textos.T(claves[*antes])
	}
	t := a.Tareas.Empezar(tareas.Tarea{Clase: tareas.Luz, Equipo: equipo, Nombre: nombre, Quien: quien, Antes: x.Antes, Despues: x.Despues, Textos: tt})
	defer t.Seguro()
	err = a.e.Pedir(ctx, "POST", "/luz", ordenes.Luz{Encendida: encendida}, nil)
	x.Detalle = "hecha"
	if errors.Is(err, firma.ErrSinRespuesta) {
		err = fallo.NoDisponible("ejecutor", "No se sabe si la luz cambió: revísala").T("error.ejecutor.luz_no_se_sabe")
	} else {
		err = sinEjecutor(err)
	}
	if err != nil {
		x.OK, x.Detalle = false, "falló"
		if f := fallo.De(err); f != nil {
			x.Detalle = f.Mensaje
		}
	}
	err = errors.Join(err, a.bit.Asentar(context.WithoutCancel(ctx), x))
	t.Terminar(err, *x.Despues, tt["despues"])
	return err
}

func (a *Acciones) exec(ctx context.Context, q string, args ...any) error {
	return a.b.Tx(ctx, func(tx base.Consultor) error { _, err := tx.ExecContext(ctx, q, args...); return err })
}

func limpio(t string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, t))
	return string(r[:min(len(r), 40)])
}

func (a *Acciones) seguir(id, quien, desde string) {
	a.vivas.Go(func() {
		ctx, inicio := a.ctx, time.Now()
		for {
			espera := sondeo
			if time.Since(inicio) > time.Minute {
				espera = 10 * time.Second // el ejecutor puede tardar en volver: se sigue preguntando, con calma
			}
			select {
			case <-ctx.Done():
				return // al arrancar de nuevo, Recuperar pregunta cómo terminó
			case <-time.After(espera):
			}
			var e ordenes.Estado
			if err := a.e.Pedir(ctx, "GET", "/acciones/"+id, nil, &e); err != nil {
				if f := fallo.De(err); f != nil && f.HTTP == 404 && time.Since(inicio) >= a.noLaConoce { // antes de eso puede estar formada, esperando el PIN
					e = ordenes.Estado{ID: id, Fase: ordenes.Fallo, Detalle: detalleNoSabe, Textos: textos.Textos{"detalle": textos.T("accion.fallo.no_sabe")}}
				} else {
					continue
				}
			}
			if e.Fase == ordenes.EnCurso {
				a.ponerCurso(e, quien)
			} else {
				if err := a.cerrar(context.WithoutCancel(ctx), e, quien, desde); err != nil {
					a.log.Error("cerrar acción", "id", id, "error", err)
					continue
				}
				return
			}
		}
	})
}

func (a *Acciones) cerrar(ctx context.Context, e ordenes.Estado, quien, desde string) error {
	t := a.ahora().UTC()
	if e.Fin == nil {
		e.Fin = &t
	}
	if guardada, err := a.Estado(ctx, e.ID); err == nil && e.Accion == "" {
		e.Accion, e.Puerto = guardada.Accion, guardada.Puerto
	}
	objeto := e.Puerto
	if e.Switch != "" && e.Switch != lectura.Principal { // como el «aceptada»: «<clave> <puerto>» (B17)
		p := ""
		if e.Puerto != nil {
			p = *e.Puerto
		}
		if !strings.HasPrefix(p, e.Switch+" ") && p != e.Switch {
			o := strings.TrimSpace(e.Switch + " " + p)
			objeto = &o
		}
	}
	err := a.b.Tx(ctx, func(tx base.Consultor) error {
		r, err := tx.ExecContext(ctx, "UPDATE acciones SET fase = ?, antes = ?, despues = ?, detalle = ?, fin = ? WHERE id = ? AND fase = 'en_curso'", e.Fase, e.Antes, e.Despues, e.Detalle, e.Fin.Unix(), e.ID)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: "accion: " + e.Accion, Objeto: objeto, Antes: e.Antes, Despues: e.Despues, OK: e.Fase == ordenes.Hecha, Detalle: bitacora.ConCrudo(e.Detalle, e.Crudo)}) // the raw part, admin only (audit 0.3 N2)
	})
	if err != nil {
		return err
	}
	e.Crudo = ""
	a.recordar(e)
	a.releer()
	a.muVivo.Lock()
	if a.curso != nil && a.curso.ID == e.ID {
		a.curso = nil
	}
	a.muVivo.Unlock()
	if n, err := a.Estado(ctx, e.ID); err == nil {
		e = n
	}
	a.muVivo.Lock()
	e.Programada = a.programada[e.ID]
	delete(a.programada, e.ID)
	a.muVivo.Unlock()
	a.avisar(e)
	if a.AlCerrar != nil {
		a.AlCerrar(e)
	}
	return nil
}

// Recuperar sigue las acciones que quedaron en curso cuando el núcleo se apagó.
func (a *Acciones) Recuperar(ctx context.Context) error {
	f, err := a.b.Lee().QueryContext(ctx, "SELECT id, quien, desde FROM acciones WHERE fase = 'en_curso'")
	if err != nil {
		return err
	}
	defer f.Close()
	for f.Next() {
		var id, quien, desde string
		if err := f.Scan(&id, &quien, &desde); err != nil {
			return err
		}
		a.seguir(id, quien, desde)
	}
	return errors.Join(f.Err(), a.recuperarPlanes(ctx))
}

const columnas = "id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien"

func escanear(f interface{ Scan(...any) error }) (e ordenes.Estado, err error) {
	var ini int64
	var fin sql.NullInt64
	err = f.Scan(&e.ID, &e.Accion, &e.Puerto, &e.Fase, &e.Antes, &e.Despues, &e.Detalle, &ini, &fin, &e.Quien)
	if e.Puerto != nil { // la de otro switch se guarda «<clave> <puerto>»
		if c, p, ok := lectura.DeOtroSwitch(*e.Puerto); ok {
			e.Switch, e.Puerto = c, &p
		}
	}
	e.Inicio = time.Unix(ini, 0).UTC()
	if fin.Valid {
		t := time.Unix(fin.Int64, 0).UTC()
		e.Fin = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fallo.NoExiste("Esa acción no existe").T("error.accion.no_existe")
	}
	return e, err
}

// Estado de una acción.
func (a *Acciones) Estado(ctx context.Context, id string) (ordenes.Estado, error) {
	e, err := escanear(a.b.Lee().QueryRowContext(ctx, "SELECT "+columnas+" FROM acciones WHERE id = ?", id))
	a.muVivo.Lock()
	defer a.muVivo.Unlock()
	if e.Fase == ordenes.EnCurso {
		if c := a.curso; c != nil && c.ID == id {
			return *c, err
		}
		return e, err
	}
	m := a.recuerdo[id]
	e.Textos, e.DuraS = m.Textos, m.DuraS
	return e, err
}

func (a *Acciones) recordar(e ordenes.Estado) {
	a.muVivo.Lock()
	defer a.muVivo.Unlock()
	if _, hay := a.recuerdo[e.ID]; hay {
		return
	}
	if a.orden = append(a.orden, e.ID); len(a.orden) > maxRecuerdo {
		delete(a.recuerdo, a.orden[0])
		a.orden = a.orden[1:]
	}
	a.recuerdo[e.ID] = e
}

// SinGuardar: ¿el último cambio hecho es posterior al último «guardar»? La prueba de cable no cambia la configuración.
// Lo de un plan cuenta aunque no se sepa si quedó.
func (a *Acciones) SinGuardar(ctx context.Context) (bool, error) {
	var x string
	// solo las del principal: las de otro switch van como «<clave> …» (B18)
	// y lo que acabó «no se sabe»: pudo cambiarla
	err := a.b.Lee().QueryRowContext(ctx, `SELECT accion FROM acciones WHERE (fase = 'hecha' OR fase = 'fallo' AND (detalle LIKE ? OR detalle = ?)) AND accion <> 'probar_cable'
		AND (puerto IS NULL OR puerto = '' OR instr(puerto, ' ') = 0 AND instr(puerto, '/') > 0) ORDER BY n DESC LIMIT 1`, detallePlan+"%", detalleNoSabe).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && x != "guardar", err
}

// Hechas desde ini, para los incidentes.
func (a *Acciones) Hechas(ctx context.Context, ini int64) ([]informes.Accion, error) {
	f, err := a.b.Lee().QueryContext(ctx, "SELECT fin, quien, accion, COALESCE(puerto, '') FROM acciones WHERE fase = 'hecha' AND fin >= ? ORDER BY n", ini)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []informes.Accion
	for f.Next() {
		var x informes.Accion
		if err := f.Scan(&x.TS, &x.Quien, &x.Accion, &x.Puerto); err != nil {
			return nil, err
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Entre dos momentos, las acabadas (bien o mal), para la línea de tiempo.
func (a *Acciones) Entre(ctx context.Context, desde, hasta time.Time) ([]linea.Accion, error) {
	f, err := a.b.Lee().QueryContext(ctx, "SELECT id, accion, COALESCE(puerto, ''), COALESCE(antes, ''), COALESCE(despues, ''), detalle, inicio, fin, quien, desde, fase FROM acciones WHERE fase <> 'en_curso' AND fin BETWEEN ? AND ? ORDER BY n", desde.Unix(), hasta.Unix())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r []linea.Accion
	for f.Next() {
		var x linea.Accion
		var detalle, fase string
		var ini, fin int64
		if err := f.Scan(&x.ID, &x.Accion, &x.Puerto, &x.Antes, &x.Despues, &detalle, &ini, &fin, &x.Quien, &x.Desde, &fase); err != nil {
			return nil, err
		}
		x.Fallo = fase != ordenes.Hecha
		x.Inicio, x.Fin = time.Unix(ini, 0).UTC(), time.Unix(fin, 0).UTC()
		if p := strings.Fields(detalle); len(p) == 3 && strings.HasPrefix(detalle, detallePlan) {
			x.Plantilla, x.Plan = p[1], p[2]
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// Disponibles: lo último leído, sin esperar a nadie. Si la última lectura falló, el motivo: la lista no lleva hora y de todos modos no se podría hacer nada.
func (a *Acciones) Disponibles() ([]ordenes.Disponible, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dispE != nil {
		return nil, a.dispE
	}
	return a.disp, nil
}

// Protegidos: la última lista leída, aunque ahora el ejecutor no conteste.
func (a *Acciones) Protegidos() map[string]ordenes.Protegido {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prot
}

// Refrescar pregunta al ejecutor, que lee el switch. Lo llama el núcleo cada poco y el final de cada acción; nunca quien mira.
func (a *Acciones) Refrescar() {
	a.una.Lock()
	defer a.una.Unlock()
	ctx, fin := context.WithTimeout(a.ctx, topeDisp)
	defer fin()
	var (
		disp []ordenes.Disponible
		prot map[string]ordenes.Protegido
	)
	errP := a.e.Pedir(ctx, "GET", "/protegidos", nil, &prot) // no necesita al switch
	err := a.e.Pedir(ctx, "GET", "/disponibles", nil, &disp)
	var claves []string
	otros := map[string]*deOtro{}
	cs, finS := context.WithTimeout(a.ctx, topeDisp)
	defer finS()
	if a.e.Pedir(cs, "GET", "/switches", nil, &claves) == nil { // un ejecutor viejo no lo tiene: solo el principal
		for _, c := range claves {
			if c == lectura.Principal {
				continue
			}
			x := &deOtro{}
			cx, finX := context.WithTimeout(a.ctx, topeDisp) // cada switch su tiempo: si el principal lo agota, los otros no quedan sin leer
			if e := a.e.Pedir(cx, "GET", "/protegidos?switch="+c, nil, &x.prot); e != nil {
				x.prot = nil
			}
			x.dispE = sinEjecutor(a.e.Pedir(cx, "GET", "/disponibles?switch="+c, nil, &x.disp))
			finX()
			otros[c] = x
		}
	}
	if a.ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if errP == nil {
		a.prot = prot
	}
	a.disp, a.dispE = disp, sinEjecutor(err)
	a.otros = otros
}

// Escriben: los demás switches a los que el ejecutor escribe, en orden.
func (a *Acciones) Escriben() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Sorted(maps.Keys(a.otros))
}

// DisponiblesDe otro switch, como Disponibles.
func (a *Acciones) DisponiblesDe(clave string) ([]ordenes.Disponible, error) {
	if clave == lectura.Principal {
		return a.Disponibles()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	x := a.otros[clave]
	if x == nil {
		return nil, fallo.NoDisponible("ejecutor", "Todavía no se lee el switch").T("error.ejecutor.sin_leer")
	}
	if x.dispE != nil {
		return nil, x.dispE
	}
	return x.disp, nil
}

// ProtegidosDe otro switch, como Protegidos.
func (a *Acciones) ProtegidosDe(clave string) map[string]ordenes.Protegido {
	if clave == lectura.Principal {
		return a.Protegidos()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if x := a.otros[clave]; x != nil {
		return x.prot
	}
	return nil
}

// releer tras un cambio, para que quien se entere ya vea lo nuevo; si el switch tarda, se sigue sin esperar más.
func (a *Acciones) releer() {
	listo := make(chan struct{})
	a.vivas.Go(func() { a.Refrescar(); close(listo) })
	select {
	case <-listo:
	case <-time.After(espDisp):
	}
}
