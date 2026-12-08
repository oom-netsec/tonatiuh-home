// Package bloqueos es el lado del núcleo de bloquear en el Wi-Fi: pide el cambio al ejecutor, lo sigue, deja rastro y avisa. Quien decide y escribe es el ejecutor.
package bloqueos

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

const (
	clave      = "bloqueo " // en ajustes, con su id: sin tabla nueva
	maximo     = 200        // los que se recuerdan
	sondeo     = 500 * time.Millisecond
	noLoConoce = 50 * time.Second        // cuánto se espera antes de creer que el ejecutor no lo recibió
	paciencia  = 1500 * time.Millisecond // lo que espera quien mira
	topeLeer   = 45 * time.Second
	vigente    = 2 * time.Minute // lo que vale lo sabido si ahora tarda
)

// SoloAdmin separa, en el detalle de un asiento, lo que dijo el controlador (con sus direcciones).
const SoloAdmin = bitacora.SoloAdmin

// Cambio con lo que solo sabe el núcleo.
type Cambio struct {
	ordenes.CambioWifi
	Nombre *string `json:"nombre"`
	Motivo string  `json:"motivo"`
	Quien  string  `json:"quien"`
	Desde  string  `json:"desde"`
}

// Servicio de bloqueos.
type Servicio struct {
	ctx   context.Context
	b     *base.Base
	bit   *bitacora.Bitacora
	ac    *acciones.Acciones
	ahora func() time.Time
	log   *slog.Logger

	Avisar func(Cambio) // cada cambio de paso
	Lista  func()       // cambió la lista leída del controlador
	Linea  func()       // hay algo nuevo en la línea de tiempo

	vivos  sync.WaitGroup
	mu     sync.Mutex
	corre  map[string]Cambio
	lista  *string // la última leída, para saber si cambió
	sabe   *ordenes.Wifi
	sabido time.Time
	malo   error
	pide   chan struct{} // se cierra al contestar; nulo: nadie pregunta
	sin    bool          // a alguien se le contestó sin esperar
	huella bool          // la última vez la huella no era
	espera time.Duration
}

// Nuevo servicio.
func Nuevo(ctx context.Context, b *base.Base, bit *bitacora.Bitacora, ac *acciones.Acciones, ahora func() time.Time, log *slog.Logger) *Servicio {
	return &Servicio{ctx: ctx, b: b, bit: bit, ac: ac, ahora: ahora, log: log, Avisar: func(Cambio) {}, Lista: func() {}, Linea: func() {}, corre: map[string]Cambio{}, espera: noLoConoce}
}

// Esperar a los que siguen un cambio.
func (s *Servicio) Esperar() { s.vivos.Wait() }

// Ver lo que dice el ejecutor. Sin leer, no le pregunta nada al controlador.
func (s *Servicio) Ver(ctx context.Context, leer bool) (w ordenes.Wifi, err error) {
	ruta := "/wifi"
	if !leer {
		ruta += "/puesto"
	}
	if err := s.ac.Preguntar(ctx, ruta, &w); err != nil || !leer {
		return w, err
	}
	s.mirar(ctx, w)
	return w, nil
}

// Reciente es lo último que se supo. Pregunta aparte y espera poco: ninguna lectura se queda esperando a un aparato. Lo que llegue después, con el evento.
func (s *Servicio) Reciente(ctx context.Context) (ordenes.Wifi, error) {
	s.mu.Lock()
	if s.pide == nil {
		listo := make(chan struct{})
		s.pide = listo
		s.vivos.Go(func() {
			c, fin := context.WithTimeout(s.ctx, topeLeer)
			defer fin()
			_, err := s.Ver(c, true)
			s.mu.Lock()
			s.malo, s.pide = err, nil
			sin := s.sin
			s.sin = false
			s.mu.Unlock()
			close(listo)
			if sin && err == nil {
				s.Lista()
			}
		})
	}
	listo := s.pide
	s.mu.Unlock()
	t := time.NewTimer(paciencia)
	defer t.Stop()
	tarde := false
	select {
	case <-listo:
	case <-ctx.Done():
		return ordenes.Wifi{}, ctx.Err()
	case <-t.C:
		tarde = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sin = s.sin || tarde && s.pide != nil
	if s.sabe != nil && (!tarde && s.malo == nil || tarde && s.ahora().Sub(s.sabido) < vigente) {
		return *s.sabe, nil
	}
	if f := fallo.De(s.malo); f != nil && f.HTTP == 503 {
		return ordenes.Wifi{}, f
	}
	if tarde && s.malo == nil {
		return ordenes.Wifi{}, fallo.NoDisponible("sin_datos", "Aún no hay lectura del Wi-Fi").T("error.sin_datos.wifi")
	}
	return ordenes.Wifi{}, fallo.NoDisponible("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
}

// mirar si la lista o la huella cambiaron.
func (s *Servicio) mirar(ctx context.Context, w ordenes.Wifi) {
	var ahora *string
	if w.Excluidos != nil {
		l := slices.Clone(*w.Excluidos)
		slices.SortFunc(l, func(a, b ordenes.Excluido) int { return cmp.Compare(a.MAC, b.MAC) })
		j, _ := json.Marshal(l)
		t := string(j)
		ahora = &t
	}
	s.mu.Lock()
	s.sabe, s.sabido = &w, s.ahora()
	otra := s.lista != nil && ahora != nil && *s.lista != *ahora
	if ahora != nil {
		s.lista = ahora
	}
	mala := w.Estado == ordenes.WifiHuella
	nueva := mala && !s.huella
	if mala || w.Estado == ordenes.WifiListo {
		s.huella = mala
	}
	s.mu.Unlock()
	if otra {
		s.Lista()
	}
	if nueva {
		if err := s.bit.Asentar(context.WithoutCancel(ctx), bitacora.Asiento{Quien: "sistema", Que: "wifi: huella del controlador", Detalle: "La huella SSH del controlador no es la guardada: no se le manda nada"}); err != nil {
			s.log.Error("huella del controlador sin anotar", "error", err)
		}
	}
}

// Cambiar pide uno. Regresa en cuanto el ejecutor lo acepta.
func (s *Servicio) Cambiar(ctx context.Context, o ordenes.Bloqueo, nombre *string, motivo, quien string) (Cambio, error) {
	o.ID = ids.Nuevo()
	c := Cambio{CambioWifi: ordenes.CambioWifi{ID: o.ID, Accion: o.Accion, MAC: o.MAC, Fase: ordenes.EnCurso, Inicio: s.ahora().UTC()}, Nombre: nombre, Motivo: motivo, Quien: quien, Desde: o.Origen}
	// se anota antes de pedirlo: si el núcleo muere a la mitad, se sabe que existió
	if err := s.b.Tx(ctx, func(tx base.Consultor) error {
		if err := s.poner(ctx, tx, c); err != nil {
			return err
		}
		return s.podar(ctx, tx)
	}); err != nil {
		return c, err
	}
	x := ordenes.CambioWifi{}
	err := s.ac.Llamar(ctx, "POST", "/wifi", o, &x)
	ctx = context.WithoutCancel(ctx)
	if errors.Is(err, acciones.ErrNoSeSabe) { // pudo aceptarlo: se pregunta
		s.seguir(c)
		return c, fallo.NoDisponible("ejecutor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.ejecutor.no_se_sabe").Con(map[string]any{"cambio": c.ID})
	}
	if err != nil {
		return c, errors.Join(err, s.b.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave+c.ID)
			return err
		}))
	}
	c.CambioWifi = x
	if err := s.bit.Asentar(ctx, s.asiento(c, true, "aceptada")); err != nil {
		s.log.Error("bloqueo aceptado sin anotar", "id", c.ID, "error", err)
	}
	s.pasa(c)
	s.seguir(c)
	return c, nil
}

func (s *Servicio) asiento(c Cambio, ok bool, detalle string) bitacora.Asiento {
	if c.Nombre != nil {
		detalle += " · " + *c.Nombre
	}
	if c.Motivo != "" {
		detalle += " · motivo: " + c.Motivo
	}
	return bitacora.Asiento{Quien: c.Quien, Desde: c.Desde, Que: "wifi: " + c.Accion, Objeto: bitacora.Texto(c.MAC), OK: ok, Detalle: detalle}
}

func (s *Servicio) poner(ctx context.Context, tx base.Consultor, c Cambio) error {
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave+c.ID, string(j))
	return err
}

// podar los más viejos: el id lleva la hora.
func (s *Servicio) podar(ctx context.Context, tx base.Consultor) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE substr(clave, 1, ?) = ? AND clave NOT IN (SELECT clave FROM ajustes WHERE substr(clave, 1, ?) = ? ORDER BY clave DESC LIMIT ?)", len(clave), clave, len(clave), clave, maximo)
	return err
}

// Todos los que se recuerdan, del más nuevo.
func (s *Servicio) Todos(ctx context.Context) ([]Cambio, error) {
	f, err := s.b.Lee().QueryContext(ctx, "SELECT valor FROM ajustes WHERE substr(clave, 1, ?) = ? ORDER BY clave DESC", len(clave), clave)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l := []Cambio{}
	for f.Next() {
		var t string
		var c Cambio
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(t), &c); err != nil || c.ID == "" { // uno dañado no detiene a los demás
			s.log.Error("bloqueo que no se entiende", "error", err)
			continue
		}
		l = append(l, c)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range l {
		if c, hay := s.corre[l[i].ID]; hay { // el paso en que va solo está en memoria
			l[i] = c
		}
	}
	return l, f.Err()
}

// Uno por su id.
func (s *Servicio) Uno(ctx context.Context, id string) (Cambio, error) {
	l, err := s.Todos(ctx)
	for _, c := range l {
		if c.ID == id {
			return c, err
		}
	}
	return Cambio{}, errors.Join(err, fallo.NoExiste("Ese cambio no existe").T("error.bloqueo.no_existe"))
}

// pasa: anota en qué va y avisa si es nuevo.
func (s *Servicio) pasa(c Cambio) {
	c.Crudo = ""
	s.mu.Lock()
	antes, hay := s.corre[c.ID]
	s.corre[c.ID] = c
	s.mu.Unlock()
	if !hay || antes.Paso != c.Paso {
		s.Avisar(c)
	}
}

func (s *Servicio) seguir(c Cambio) {
	s.vivos.Go(func() {
		ctx, inicio := s.ctx, time.Now()
		for {
			espera := sondeo
			if time.Since(inicio) > 3*time.Minute {
				espera = 10 * time.Second // el ejecutor puede tardar en volver
			}
			select {
			case <-ctx.Done():
				return // al arrancar de nuevo, Recuperar pregunta cómo terminó
			case <-time.After(espera):
			}
			x := ordenes.CambioWifi{}
			if err := s.ac.Preguntar(ctx, "/wifi/cambios/"+c.ID, &x); err != nil {
				f := fallo.De(err)
				if f == nil || f.HTTP != 404 || time.Since(inicio) < s.espera {
					continue
				}
				t := s.ahora().UTC() // el ejecutor anota antes de hacer nada: si no lo conoce, no se hizo, o perdió su diario
				x = c.CambioWifi
				x.Fase, x.Paso, x.Quedo, x.Sesion, x.Fin, x.Detalle = ordenes.Revisar, "", ordenes.QuedoNoSeSabe, "no_aplica", &t, "Se cortó a la mitad: no se sabe cómo quedó. Vuelve a leer la lista"
				x.Textos = textos.Textos{"detalle": textos.T("bloqueo.detalle.no_se_sabe")}
			}
			c.CambioWifi = x
			if x.Fase == ordenes.EnCurso {
				s.pasa(c)
				continue
			}
			if err := s.cerrar(context.WithoutCancel(ctx), c); err != nil {
				s.log.Error("cerrar bloqueo", "id", c.ID, "error", err)
				continue
			}
			return
		}
	})
}

func (s *Servicio) cerrar(ctx context.Context, c Cambio) error {
	crudo := c.Crudo
	c.Crudo = ""
	a := s.asiento(c, c.Fase == ordenes.Hecha, c.Detalle)
	if crudo != "" && crudo != c.Detalle { // lo que dijo el aparato va al final: quien no administra no lo ve
		a.Detalle += SoloAdmin + crudo
	}
	a.Despues = bitacora.Texto(c.Quedo)
	if err := s.b.Tx(ctx, func(tx base.Consultor) error {
		if err := s.poner(ctx, tx, c); err != nil {
			return err
		}
		return s.bit.Anotar(ctx, tx, a)
	}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.corre, c.ID)
	s.mu.Unlock()
	s.Avisar(c)
	if _, err := s.Ver(ctx, true); err != nil { // lo que el ejecutor acaba de leer
		s.log.Warn("lista del controlador Wi-Fi", "error", err)
	}
	s.Linea()
	return nil
}

// Recuperar sigue los que quedaron en curso cuando el núcleo se apagó.
func (s *Servicio) Recuperar(ctx context.Context) error {
	l, err := s.Todos(ctx)
	for _, c := range l {
		if c.Fase == ordenes.EnCurso {
			s.seguir(c)
		}
	}
	return err
}

// Entre dos momentos, para la línea de tiempo: lo que cambió, o no se sabe si cambió.
func (s *Servicio) Entre(ctx context.Context, desde, hasta time.Time) ([]linea.Cambio, error) {
	l, err := s.Todos(ctx)
	var r []linea.Cambio
	for _, c := range l {
		if c.Fin == nil || c.Fin.Before(desde) || c.Fin.After(hasta) || c.Fase != ordenes.Hecha && c.Fase != ordenes.Revisar {
			continue
		}
		nombre := c.MAC
		if c.Nombre != nil {
			nombre = *c.Nombre
		}
		quien, desde := c.Quien, c.Desde
		x := linea.Cambio{ID: "b-" + c.ID, Equipo: "ewc", Carril: "configuracion", Tipo: "accion", Cuando: *c.Fin, Quien: &quien, Desde: &desde, Origenes: []linea.Origen{{Tipo: "accion", Ref: c.ID, Cuando: *c.Fin}}}
		switch {
		case c.Fase == ordenes.Revisar:
			x.Que, x.T = "Quiso cambiar un bloqueo del Wi-Fi y no se sabe cómo quedó: "+nombre, textos.T("linea.bloqueo.revisar", "nombre", nombre)
		case c.Accion == ordenes.Bloquear:
			x.Que, x.T = "Bloqueó en el Wi-Fi: "+nombre, textos.T("linea.bloqueo.bloquear", "nombre", nombre)
		default:
			x.Que, x.T = "Desbloqueó en el Wi-Fi: "+nombre, textos.T("linea.bloqueo.desbloquear", "nombre", nombre)
		}
		r = append(r, x)
	}
	return r, err
}
