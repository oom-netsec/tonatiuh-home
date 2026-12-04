// Package programadas lleva la agenda de los cambios programados. El permiso, dado con el PIN, lo guarda el ejecutor: aquí se decide cuándo pedirle que lo
// corra, se revalida lo que solo el núcleo sabe y se cuenta cómo salió. Lo que no se corrió a su hora no se corre después.
package programadas

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

const (
	Maximo      = 20
	tarde       = 2 * time.Minute  // más que esto después de su hora ya no se corre
	salto       = 30 * time.Second // la hora avanzó distinto que el tiempo: saltó
	maxCorridas = 200              // por cambio
	maxViejas   = 100              // inactivas que se recuerdan
	espeTurno   = 100 * time.Second
	clave       = "programada " // en ajustes, con su id: sin tabla nueva, volver a la versión anterior no exige reponer datos
)

// Resultados de una corrida.
const (
	EnCurso  = "en_curso"
	Hecha    = "hecha"
	Fallo    = "fallo"
	NoSeHizo = "no_se_hizo"
)

// Corrida de una ocasión.
type Corrida struct {
	N         int           `json:"n"` // en el orden en que se decidió: la hora puede regresar
	Tocaba    time.Time     `json:"tocaba"`
	Cuando    *time.Time    `json:"cuando"`
	Resultado string        `json:"resultado"`
	Accion    *string       `json:"accion"`
	Motivo    string        `json:"motivo"`
	Textos    textos.Textos `json:"textos,omitempty"`
}

// Cancelada por quién y cuándo.
type Cancelada struct {
	Quien  string    `json:"quien"`
	Cuando time.Time `json:"cuando"`
}

// Programada es un cambio y su historia, de la corrida más nueva a la más vieja.
type Programada struct {
	ID     string        `json:"id"`
	Accion string        `json:"accion"`
	Puerto string        `json:"puerto"`
	Switch string        `json:"switch,omitempty"` // clave, si no es el principal (1.12)
	Valor  *string       `json:"valor"`
	Cuando agenda.Cuando `json:"cuando"`
	Zona   string        `json:"zona"`
	Quien  string        `json:"quien"`
	Cuenta string        `json:"cuenta"` // su id: una cuenta nueva con el mismo nombre no hereda nada
	Desde  string        `json:"desde"`
	Creada time.Time     `json:"creada"`
	Activa bool          `json:"activa"`
	// PorConfirmar (1.16): entró al importar con aviso; no corre ni tiene permiso hasta que el dueño la confirme con PIN.
	PorConfirmar bool       `json:"porConfirmar,omitempty"`
	Aviso        *string    `json:"aviso,omitempty"`
	Cancelada    *Cancelada `json:"cancelada"`
	Vista        time.Time  `json:"vista"` // hasta qué ocasión ya se decidió
	Corridas     []Corrida  `json:"corridas"`
}

// interno: el puerto como se guarda en acciones y planes («<clave> <puerto>» si es de otro switch).
func (p Programada) interno() string {
	return lectura.PuertoInterno(cmp.Or(p.Switch, lectura.Principal), p.Puerto)
}

// Siguiente ocasión; nula si ya no hay.
func (p Programada) Siguiente(ahora time.Time, z *time.Location) *time.Time {
	if !p.Activa {
		return nil
	}
	t, hay := p.Cuando.Siguiente(ahora, z)
	if !hay {
		return nil
	}
	return &t
}

// Servicio que lleva la agenda.
type Servicio struct {
	b     *base.Base
	bit   *bitacora.Bitacora
	ac    *acciones.Acciones
	zona  *time.Location
	ahora func() time.Time
	mono  func() time.Duration // tiempo que de verdad pasó, sin mirar la hora
	sinc  func() bool          // la hora del sistema es de fiar
	log   *slog.Logger

	EsAdmin func(ctx context.Context, cuenta string) (bool, error)
	Avisar  func(Programada)

	mu         sync.Mutex // una revisión a la vez
	muPermisos sync.Mutex // un permiso recién dado y todavía sin guardar no es huérfano
	muAut      sync.Mutex
	sabe       bool            // ya se preguntó al ejecutor
	revocado   map[string]bool // los permisos que tiene: si ya no valen
	corria     bool            // ya miró alguna vez la agenda
	muro       time.Time       // la última vez que se miró
	pasado     time.Duration
	vueltas    int
	dormir     func(context.Context, time.Duration)
}

// Nuevo servicio.
func Nuevo(b *base.Base, bit *bitacora.Bitacora, ac *acciones.Acciones, zona *time.Location, ahora func() time.Time, sinc func() bool, log *slog.Logger) *Servicio {
	ini := time.Now()
	return &Servicio{b: b, bit: bit, ac: ac, zona: zona, ahora: ahora, mono: func() time.Duration { return time.Since(ini) }, sinc: sinc, log: log, revocado: map[string]bool{}, Avisar: func(Programada) {},
		dormir: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		}}
}

func (s *Servicio) leer(ctx context.Context, c base.Consultor) ([]Programada, error) {
	f, err := c.QueryContext(ctx, "SELECT valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(clave), clave)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := []Programada{}
	for f.Next() {
		var t string
		var p Programada
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(t), &p); err != nil || p.ID == "" { // una dañada no se corre, ni detiene a las demás
			s.log.Error("programada que no se entiende", "error", err)
			continue
		}
		l = append(l, p)
	}
	slices.SortFunc(l, func(a, b Programada) int { return b.Creada.Compare(a.Creada) })
	return l, f.Err()
}

// Lista de todas, de la más nueva.
func (s *Servicio) Lista(ctx context.Context) ([]Programada, error) { return s.leer(ctx, s.b.Lee()) }

func noExiste() error {
	return fallo.NoExiste("Ese cambio programado no existe").T("error.programada.no_existe")
}

// Una por su id.
func (s *Servicio) Una(ctx context.Context, id string) (Programada, error) {
	l, err := s.Lista(ctx)
	for _, p := range l {
		if p.ID == id {
			return p, err
		}
	}
	return Programada{}, errors.Join(err, noExiste())
}

func (s *Servicio) poner(ctx context.Context, tx base.Consultor, p Programada) error {
	if len(p.Corridas) > maxCorridas {
		p.Corridas = p.Corridas[:maxCorridas]
	}
	j, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave+p.ID, string(j))
	return err
}

// cambiar una, con sus asientos, si todavía está.
func (s *Servicio) cambiar(ctx context.Context, id string, f func(*Programada) ([]bitacora.Asiento, error)) (p Programada, err error) {
	err = s.b.Tx(ctx, func(tx base.Consultor) error {
		l, err := s.leer(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(l, func(x Programada) bool { return x.ID == id })
		if i < 0 {
			return noExiste()
		}
		p = l[i]
		as, err := f(&p)
		if err != nil {
			return err
		}
		if err := s.poner(ctx, tx, p); err != nil {
			return err
		}
		for _, a := range as {
			if err := s.bit.Anotar(ctx, tx, a); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.Avisar(p)
	}
	return p, err
}

func (s *Servicio) asiento(p Programada, que string, ok bool, detalle string) bitacora.Asiento {
	return bitacora.Asiento{Quien: p.Quien, Desde: p.Desde, Que: "programada: " + que, Objeto: bitacora.Texto(p.interno()), Antes: nil, Despues: p.Valor, OK: ok, Detalle: p.Accion + ": " + detalle}
}

// Crear una: el ejecutor da el permiso con el PIN.
func (s *Servicio) Crear(ctx context.Context, p Programada, pin string, confirmado bool) (Programada, error) {
	if !p.Cuando.Valido() {
		return p, fallo.Invalido("cuando", "Falta la fecha o los días").T("error.programada.cuando")
	}
	s.muPermisos.Lock()
	defer s.muPermisos.Unlock()
	p.ID, p.Zona, p.Activa, p.Corridas = ids.Nuevo(), s.zona.String(), true, []Corrida{}
	var r ordenes.Permiso
	err := s.ac.Llamar(ctx, "POST", "/permisos", ordenes.PermisoNuevo{PIN: pin, Permiso: ordenes.Permiso{Switch: p.Switch, ID: p.ID, Accion: p.Accion, Puerto: p.Puerto, Valor: p.Valor, Cuando: p.Cuando, Zona: p.Zona, Quien: p.Quien, Origen: p.Desde, Confirmado: confirmado}}, &r)
	if err != nil {
		if errors.Is(err, acciones.ErrNoSeSabe) { // si alcanzó a darlo, que no quede sin dueño
			_ = s.ac.Llamar(ctx, "DELETE", "/permisos/"+p.ID, nil, nil)
		}
		return p, errors.Join(err, s.ac.AnotarRechazo(ctx, err, p.Quien, p.Desde, "programada: crear", p.interno()))
	}
	p.Creada = r.Creado
	p.Vista = r.Creado
	err = s.b.Tx(context.WithoutCancel(ctx), func(tx base.Consultor) error {
		if err := s.podar(ctx, tx); err != nil {
			return err
		}
		if err := s.poner(ctx, tx, p); err != nil {
			return err
		}
		return s.bit.Anotar(ctx, tx, s.asiento(p, "crear", true, strings.Join(append(append([]string{p.Cuando.Tipo}, p.Cuando.Dias...), strings.TrimSpace(p.Cuando.Fecha+" "+p.Cuando.Hora), p.Zona), " ")))
	})
	if err != nil { // sin guardarlo aquí nadie lo correría: se quita el permiso
		return p, errors.Join(err, s.ac.Llamar(ctx, "DELETE", "/permisos/"+p.ID, nil, nil))
	}
	s.anotarPermiso(p.ID, true)
	s.Avisar(p)
	return p, nil
}

func (s *Servicio) anotarPermiso(id string, hay bool) {
	s.muAut.Lock()
	defer s.muAut.Unlock()
	if delete(s.revocado, id); hay {
		s.revocado[id] = false
	}
}

// SinPermiso: por qué el ejecutor ya no la correría; nulo si la correría, o si todavía no se le pregunta.
func (s *Servicio) SinPermiso(id string) (dicho string, t *textos.Texto) {
	s.muAut.Lock()
	defer s.muAut.Unlock()
	revocado, hay := s.revocado[id]
	var m motivo
	switch {
	case !s.sabe, hay && !revocado:
		return "", nil
	case hay:
		m = pinCambio()
	default:
		m = sinPermiso()
	}
	return m.t, &m.x
}

// podar las inactivas más viejas.
func (s *Servicio) podar(ctx context.Context, tx base.Consultor) error {
	l, err := s.leer(ctx, tx)
	if err != nil {
		return err
	}
	n := 0
	for _, p := range l {
		if p.Activa {
			continue
		}
		if n++; n > maxViejas {
			if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave+p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func acabada() error {
	return fallo.Conflicto("acabada", "Ya acabó o se canceló").T("error.programada.acabada")
}

// Cancelar una activa. Primero se quita el permiso: si el ejecutor no contesta, no se dice que se canceló.
func (s *Servicio) Cancelar(ctx context.Context, id, quien, desde string) error {
	p, err := s.Una(ctx, id)
	if err != nil {
		return err
	}
	if !p.Activa && !p.PorConfirmar {
		return acabada()
	}
	if p.Activa {
		if err := s.ac.Llamar(ctx, "DELETE", "/permisos/"+id, nil, nil); err != nil {
			return err
		}
	}
	_, err = s.cambiar(context.WithoutCancel(ctx), id, func(p *Programada) ([]bitacora.Asiento, error) {
		if !p.Activa && !p.PorConfirmar { // corrió, o alguien la canceló primero
			return nil, acabada()
		}
		p.Activa, p.PorConfirmar, p.Cancelada = false, false, &Cancelada{quien, s.ahora().UTC()}
		a := s.asiento(*p, "cancelar", true, "la programó "+p.Quien)
		a.Quien, a.Desde = quien, desde
		return []bitacora.Asiento{a}, nil
	})
	if err == nil {
		s.anotarPermiso(id, false)
	}
	return err
}

func noPorConfirmar() error {
	return fallo.Conflicto("no_por_confirmar", "Esa programada no está por confirmar").T("error.programada.no_por_confirmar")
}

// Confirmar una que entró al importar con aviso (1.16): el ejecutor da el permiso con el PIN y, sin confirmado, contesta su 428 con el
// aviso. Queda activa a nombre de quien la confirma.
func (s *Servicio) Confirmar(ctx context.Context, id, pin string, confirmado bool, quien, cuenta, desde string) (Programada, error) {
	s.muPermisos.Lock()
	defer s.muPermisos.Unlock()
	p, err := s.Una(ctx, id)
	if err != nil {
		return p, err
	}
	if !p.PorConfirmar {
		return p, noPorConfirmar()
	}
	p.Quien, p.Cuenta, p.Desde = quien, cuenta, desde
	x := permiso(p)
	x.Confirmado = confirmado
	var r ordenes.Permiso
	if err := s.ac.Llamar(ctx, "POST", "/permisos", ordenes.PermisoNuevo{PIN: pin, Permiso: x}, &r); err != nil {
		if errors.Is(err, acciones.ErrNoSeSabe) { // si alcanzó a darlo, que no quede sin dueño
			_ = s.ac.Llamar(context.WithoutCancel(ctx), "DELETE", "/permisos/"+id, nil, nil)
		}
		return p, errors.Join(err, s.ac.AnotarRechazo(ctx, err, quien, desde, "programada: confirmar", p.interno()))
	}
	p, err = s.cambiar(context.WithoutCancel(ctx), id, func(p *Programada) ([]bitacora.Asiento, error) {
		if !p.PorConfirmar { // alguien la canceló mientras
			return nil, noPorConfirmar()
		}
		p.Activa, p.PorConfirmar, p.Aviso, p.Vista = true, false, nil, r.Creado
		p.Quien, p.Cuenta, p.Desde = quien, cuenta, desde
		return []bitacora.Asiento{s.asiento(*p, "confirmar", true, "entró al importar")}, nil
	})
	if err != nil { // sin guardarla activa nadie la correría: se quita el permiso
		return p, errors.Join(err, s.ac.Llamar(context.WithoutCancel(ctx), "DELETE", "/permisos/"+id, nil, nil))
	}
	s.anotarPermiso(id, true)
	return p, nil
}

// ── la agenda ───────────────────────────────────────────────────────────────

type motivo struct {
	t string
	x textos.Texto
}

func apagado() motivo {
	return motivo{"A esa hora Tonatiuh no estaba corriendo", textos.T("programada.no.apagado")}
}

func sinPermiso() motivo {
	return motivo{"El ejecutor ya no tiene el permiso", textos.T("programada.no.permiso")}
}

func pinCambio() motivo {
	return motivo{"Cambió el PIN: cancélala y vuelve a programarla", textos.T("programada.no.pin_cambio")}
}

func ocupado() motivo {
	return motivo{"Había otra acción en curso", textos.T("programada.no.ocupado")}
}

func reloj() motivo {
	return motivo{"La hora del servidor saltó o no era de fiar", textos.T("programada.no.reloj")}
}

// Revisar qué toca. Se llama cada pocos segundos. Con la hora sin sincronizar no decide nada: cuando ya sea de fiar, lo que pasó mientras no se corre.
func (s *Servicio) Revisar(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ahora, mono := s.ahora(), s.mono()
	if !s.sinc() {
		s.muro = time.Time{}
		return nil
	}
	primera := s.muro.IsZero()
	brinco := !primera && (ahora.Sub(s.muro)-(mono-s.pasado)).Abs() > salto
	antes, porReloj := s.muro, brinco || primera && s.corria // ya corría y la hora dejó de ser de fiar
	s.corria = true
	s.muro, s.pasado = ahora.Round(0), mono
	l, err := s.Lista(ctx)
	if err != nil {
		return err
	}
	for _, p := range l {
		if !p.Activa {
			continue
		}
		if err := s.deUna(ctx, p, ahora, antes, primera, brinco, porReloj); err != nil {
			s.log.Error("programada", "id", p.ID, "error", err)
		}
	}
	if s.vueltas++; s.vueltas%60 == 1 {
		s.cuadrar(ctx)
	}
	return nil
}

// cuadrar quita del ejecutor los permisos que aquí ya nadie usa.
func (s *Servicio) cuadrar(ctx context.Context) {
	s.muPermisos.Lock()
	defer s.muPermisos.Unlock()
	var ps []ordenes.Permiso
	hay := map[string]bool{}
	l, err := s.Lista(ctx)
	if err != nil || s.ac.Llamar(ctx, "GET", "/permisos", nil, &ps) != nil {
		return
	}
	for _, x := range ps {
		if !slices.ContainsFunc(l, func(p Programada) bool { return p.ID == x.ID && p.Activa && delMismo(p, x) }) { // el ejecutor corre lo de su permiso
			_ = s.ac.Llamar(ctx, "DELETE", "/permisos/"+x.ID, nil, nil)
			continue
		}
		hay[x.ID] = x.Revocado
	}
	s.muAut.Lock()
	antes, sabia := s.revocado, s.sabe
	s.revocado, s.sabe = hay, true
	s.muAut.Unlock()
	for _, p := range l { // la pantalla se entera de que hay que volver a autorizarla
		a, habia := antes[p.ID]
		if z, queda := hay[p.ID]; p.Activa && sabia && (habia != queda || a != z) {
			s.Avisar(p)
		}
	}
}

func (s *Servicio) deUna(ctx context.Context, p Programada, ahora, antes time.Time, primera, brinco, porReloj bool) error {
	regreso := p.Vista.After(ahora.Add(time.Minute))
	if regreso {
		var err error
		if p, err = s.regresar(ctx, p.ID, ahora); err != nil {
			return err
		}
	}
	m := apagado()
	switch {
	case porReloj || regreso:
		m = reloj()
	case !primera:
		m = ocupado()
	}
	var perdidas []time.Time
	desde := p.Vista
	z := s.zona // la suya, la de su permiso: si cambia la de la configuración, no se mueve (1.16)
	if l, err := time.LoadLocation(p.Zona); err == nil && p.Zona != "" {
		z = l
	}
	for range 1000 { // una semanal de años atrás se acaba de ver en la siguiente vuelta
		t, hay := p.Cuando.Siguiente(desde, z)
		if !hay || t.After(s.ahora()) {
			break
		}
		desde = t
		switch {
		case slices.ContainsFunc(p.Corridas, func(c Corrida) bool { return c.Tocaba.Equal(t) && c.Resultado != NoSeHizo }): // la hora regresó: esa ya corrió
		case regreso || primera || brinco && t.After(antes) || s.ahora().Sub(t) > tarde:
			perdidas = append(perdidas, t)
		default:
			if err := s.perder(ctx, p.ID, perdidas, m); err != nil {
				return err
			}
			perdidas = nil
			if err := s.correr(ctx, p.ID, t); err != nil {
				return err
			}
		}
	}
	return s.perder(ctx, p.ID, perdidas, m)
}

// regresar la agenda cuando la hora, que había saltado adelante, se corrige: se vuelve a lo último que se decidió de verdad, y lo que se dio por perdido de días
// que todavía no llegan deja de contar.
func (s *Servicio) regresar(ctx context.Context, id string, ahora time.Time) (Programada, error) {
	return s.cambiar(ctx, id, func(p *Programada) ([]bitacora.Asiento, error) {
		tope, n := ahora.Add(time.Minute), len(p.Corridas)
		p.Corridas = slices.DeleteFunc(p.Corridas, func(c Corrida) bool { return c.Resultado == NoSeHizo && c.Tocaba.After(tope) })
		p.Vista = p.Creada
		for _, c := range p.Corridas {
			if c.Tocaba.After(p.Vista) && !c.Tocaba.After(ahora) {
				p.Vista = c.Tocaba
			}
		}
		if p.Vista.After(ahora) {
			p.Vista = ahora
		}
		if len(p.Corridas) == n { // solo se atrasó un poco
			return nil, nil
		}
		m := reloj()
		p.anotar(Corrida{Tocaba: ahora.UTC().Truncate(time.Second), Resultado: NoSeHizo, Motivo: m.t, Textos: textos.Textos{"motivo": m.x}})
		p.Vista = ahora // lo de en medio va en ese renglón
		return []bitacora.Asiento{s.asiento(*p, "no se hizo", false, m.t)}, nil
	})
}

// anotar una corrida, la más nueva primero.
func (p *Programada) anotar(c Corrida) {
	c.N = 1
	if len(p.Corridas) > 0 {
		c.N = p.Corridas[0].N + 1
	}
	p.Corridas = slices.Insert(p.Corridas, 0, c)
}

// perder ocasiones que nadie corrió: no se repiten, y se dice.
func (s *Servicio) perder(ctx context.Context, id string, l []time.Time, m motivo) error {
	if len(l) == 0 {
		return nil
	}
	p, err := s.cambiar(ctx, id, func(p *Programada) ([]bitacora.Asiento, error) {
		for _, t := range l[max(0, len(l)-10):] { // un mes sin luz no llena la historia
			p.anotar(Corrida{Tocaba: t, Resultado: NoSeHizo, Motivo: m.t, Textos: textos.Textos{"motivo": m.x}})
		}
		s.avanzar(p, l[len(l)-1])
		a := s.asiento(*p, "no se hizo", false, m.t)
		if len(l) > 1 {
			a.Detalle += " (" + l[0].In(s.zona).Format("2006-01-02 15:04") + " a " + l[len(l)-1].In(s.zona).Format("2006-01-02 15:04") + ")"
		}
		return []bitacora.Asiento{a}, nil
	})
	if err == nil && !p.Activa {
		_ = s.ac.Llamar(ctx, "DELETE", "/permisos/"+id, nil, nil)
	}
	return err
}

// avanzar: esa ocasión ya se decidió.
func (s *Servicio) avanzar(p *Programada, t time.Time) {
	p.Vista = t
	if p.Cuando.Tipo == "una" {
		p.Activa = false
	}
}

func (s *Servicio) correr(ctx context.Context, id string, t time.Time) error {
	for n := time.Duration(0); n < espeTurno; n += time.Second { // dos a la misma hora van una tras otra
		if c := s.ac.Actual(); c == nil || c.Programada == "" {
			break
		}
		s.dormir(ctx, time.Second)
	}
	accion, ahora := ids.Nuevo(), s.ahora().UTC()
	p, err := s.cambiar(ctx, id, func(p *Programada) ([]bitacora.Asiento, error) { // antes de pedirla: si el núcleo muere, la ocasión ya se gastó
		if !p.Activa { // se canceló mientras esperaba su turno
			return nil, acabada()
		}
		p.anotar(Corrida{Tocaba: t, Cuando: &ahora, Resultado: EnCurso, Accion: &accion})
		s.avanzar(p, t)
		return nil, nil
	})
	if err != nil {
		return err
	}
	no := func(m motivo, resultado string) error {
		_, err := s.cambiar(context.WithoutCancel(ctx), id, func(p *Programada) ([]bitacora.Asiento, error) {
			for i := range p.Corridas {
				if c := &p.Corridas[i]; c.Accion != nil && *c.Accion == accion {
					c.Resultado, c.Motivo, c.Textos, c.Accion = resultado, m.t, textos.Textos{"motivo": m.x}, nil
				}
			}
			return []bitacora.Asiento{s.asiento(*p, "no se hizo", false, m.t)}, nil
		})
		return err
	}
	sinBase := motivo{"No hacía falta o no se podía: Error interno", textos.T("programada.no.estado", "motivo", textos.T("error.peticion.interno"))} // 1.16: un error de la base no culpa a nadie
	si, err := s.EsAdmin(ctx, p.Cuenta)
	if err != nil {
		return errors.Join(err, no(sinBase, NoSeHizo))
	}
	if !si {
		return no(motivo{"Quien la programó ya no puede cambiar nada", textos.T("programada.no.usuario")}, NoSeHizo)
	}
	plan, err := s.ac.PlanDe(ctx, p.interno())
	if err != nil {
		return errors.Join(err, no(sinBase, NoSeHizo))
	}
	if plan != nil && plan.Abierto() {
		return errors.Join(err, no(motivo{p.Puerto + " tiene un plan sin cerrar", textos.T("programada.no.plan", "puerto", p.Puerto)}, NoSeHizo))
	}
	if s.ac.PlanActual() != nil {
		return no(ocupado(), NoSeHizo)
	}
	e, err := s.ac.CorrerProgramada(ctx, accion, id, p.Accion, p.interno(), t, p.Quien, p.Desde)
	if err == nil || e.Fase != "" { // corre, o se está preguntando: lo dice AlCerrar
		return nil
	}
	m, resultado := porque(err, p.Puerto)
	return no(m, resultado)
}

// porque no la aceptó el ejecutor.
func porque(err error, puerto string) (motivo, string) {
	f := fallo.De(err)
	if f == nil || f.Texto == nil {
		return motivo{"No hacía falta o no se podía: Error interno", textos.T("programada.no.estado", "motivo", textos.T("error.peticion.interno"))}, NoSeHizo
	}
	switch {
	case f.HTTP == 403:
		return motivo{puerto + " ahora está protegido", textos.T("programada.no.protegido", "puerto", puerto)}, NoSeHizo
	case f.Codigo == "ocupado":
		return ocupado(), NoSeHizo
	case f.Codigo == "reloj":
		return reloj(), NoSeHizo
	case f.Codigo == "gastada", f.HTTP == 404:
		return sinPermiso(), NoSeHizo
	case f.Texto.Clave == "error.ejecutor.sin_pin":
		return motivo{"Ya no hay PIN configurado en el ejecutor", textos.T("programada.no.pin")}, NoSeHizo
	case f.Codigo == "cambio":
		return motivo{f.Mensaje, *f.Texto}, NoSeHizo
	case f.HTTP == 502:
		return motivo{"El switch no contestó: no se insiste", textos.T("programada.fallo.sin_contestar")}, Fallo
	}
	p := f.Publico()
	return motivo{"No hacía falta o no se podía: " + p.Mensaje, textos.T("programada.no.estado", "motivo", *p.Texto)}, NoSeHizo
}

// Cerrada una acción: si era de un programado, se apunta cómo salió.
func (s *Servicio) Cerrada(e ordenes.Estado) {
	if e.Programada == "" {
		return
	}
	_, err := s.cambiar(context.Background(), e.Programada, func(p *Programada) ([]bitacora.Asiento, error) {
		for i := range p.Corridas {
			c := &p.Corridas[i]
			if c.Accion == nil || *c.Accion != e.ID || c.Resultado != EnCurso {
				continue
			}
			c.Resultado, c.Motivo, c.Textos = Hecha, "Se hizo", textos.Textos{"motivo": textos.T("programada.hecha")}
			if e.Fase != ordenes.Hecha {
				c.Resultado, c.Motivo, c.Textos = Fallo, e.Detalle, nil
				if t, hay := e.Textos["detalle"]; hay {
					c.Textos = textos.Textos{"motivo": t}
				}
			}
		}
		return nil, nil
	})
	if err != nil {
		s.log.Error("programada: apuntar cómo salió", "id", e.Programada, "error", err)
	}
}

// Recuperar tras un reinicio: las que quedaron en curso, o las sigue su acción o no se sabe y se dice. Antes de Acciones.Recuperar.
func (s *Servicio) Recuperar(ctx context.Context) error {
	l, err := s.Lista(ctx)
	if err != nil {
		return err
	}
	for _, p := range l {
		for _, c := range p.Corridas {
			if c.Resultado != EnCurso || c.Accion == nil {
				continue
			}
			if e, err := s.ac.Estado(ctx, *c.Accion); err == nil && e.Fase == ordenes.EnCurso {
				s.ac.DeProgramada(*c.Accion, p.ID)
				continue
			}
			e, errE := s.ac.Estado(ctx, *c.Accion)
			if _, err := s.cambiar(ctx, p.ID, func(p *Programada) ([]bitacora.Asiento, error) {
				for i := range p.Corridas {
					x := &p.Corridas[i]
					if x.Accion == nil || *x.Accion != *c.Accion {
						continue
					}
					switch {
					case errE != nil: // nunca se llegó a pedir
						m := apagado()
						x.Resultado, x.Accion, x.Motivo, x.Textos = NoSeHizo, nil, m.t, textos.Textos{"motivo": m.x}
						return []bitacora.Asiento{s.asiento(*p, "no se hizo", false, m.t)}, nil
					case e.Fase == ordenes.Hecha:
						x.Resultado, x.Motivo, x.Textos = Hecha, "Se hizo", textos.Textos{"motivo": textos.T("programada.hecha")}
					default:
						x.Resultado, x.Motivo, x.Textos = Fallo, e.Detalle, nil
					}
				}
				return nil, nil
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// LeerEn: todas, en la transacción de quien llama (1.15).
func (s *Servicio) LeerEn(ctx context.Context, c base.Consultor) ([]Programada, error) {
	return s.leer(ctx, c)
}

// PonerEn guarda una en la transacción de quien llama, sin asiento: lo anota quien importa (1.15).
func (s *Servicio) PonerEn(ctx context.Context, tx base.Consultor, p Programada) error {
	return s.poner(ctx, tx, p)
}

// delMismo: el permiso es de lo que dice la programada. Uno de otra cosa con el mismo id (una importación a medias) se quita.
func delMismo(p Programada, x ordenes.Permiso) bool {
	valor := func(v *string) string {
		if v == nil {
			return "\x00"
		}
		return *v
	}
	return p.Switch == x.Switch && p.Accion == x.Accion && p.Puerto == x.Puerto && valor(p.Valor) == valor(x.Valor) && p.Cuando.Igual(x.Cuando)
}

func permiso(p Programada) ordenes.Permiso {
	return ordenes.Permiso{Switch: p.Switch, ID: p.ID, Accion: p.Accion, Puerto: p.Puerto, Valor: p.Valor, Cuando: p.Cuando, Zona: p.Zona, Quien: p.Quien, Origen: p.Desde, Confirmado: true}
}

// Importar (1.15): las que salen pierden su permiso y las que entran reciben uno con el PIN (ya vieron el simulacro: van confirmadas); luego guardar,
// con la hora en que el ejecutor dio cada uno. Si algo falla, los permisos regresan como estaban, lo mejor que se puede. Mientras, nadie cuadra.
func (s *Servicio) Importar(ctx context.Context, entran, salen []Programada, pin string, guardar func(dados map[string]time.Time) error) error {
	s.muPermisos.Lock()
	defer s.muPermisos.Unlock()
	var quitados []Programada
	dados := map[string]time.Time{}
	deshacer := func() {
		c := context.WithoutCancel(ctx)
		for id := range dados {
			if err := s.ac.Llamar(c, "DELETE", "/permisos/"+id, nil, nil); err != nil { // cuadrar lo quita después: no es de lo que dice la base
				s.log.Error("importar: no se quitó un permiso nuevo", "programada", id, "error", err)
			}
		}
		for _, p := range quitados {
			var r ordenes.Permiso
			if err := s.ac.Llamar(c, "POST", "/permisos", ordenes.PermisoNuevo{PIN: pin, Permiso: permiso(p)}, &r); err != nil {
				s.log.Error("importar: no se regresó un permiso", "programada", p.ID, "error", err)
			}
		}
	}
	for _, p := range salen {
		if err := s.ac.Llamar(ctx, "DELETE", "/permisos/"+p.ID, nil, nil); err != nil {
			deshacer()
			return err
		}
		quitados = append(quitados, p)
	}
	for _, p := range entran {
		var r ordenes.Permiso
		if err := s.ac.Llamar(ctx, "POST", "/permisos", ordenes.PermisoNuevo{PIN: pin, Permiso: permiso(p)}, &r); err != nil {
			if errors.Is(err, acciones.ErrNoSeSabe) { // si alcanzó a darlo, que no quede sin dueño
				_ = s.ac.Llamar(context.WithoutCancel(ctx), "DELETE", "/permisos/"+p.ID, nil, nil)
			}
			deshacer()
			return errors.Join(err, s.ac.AnotarRechazo(ctx, err, p.Quien, p.Desde, "programada: crear", p.interno()))
		}
		dados[p.ID] = r.Creado
	}
	if err := guardar(dados); err != nil {
		deshacer()
		return err
	}
	for _, p := range salen {
		s.anotarPermiso(p.ID, false)
	}
	for _, p := range entran {
		s.anotarPermiso(p.ID, true)
	}
	return nil
}
