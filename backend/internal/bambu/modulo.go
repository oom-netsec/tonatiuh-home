package bambu

import (
	"context"
	"errors"
	"sync"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt"
)

const (
	minuto     = time.Minute
	entrePedir = 5 * time.Minute // la petición de todo es pesada para la impresora
	entreYa    = 2 * time.Second
	pedirTodo  = `{"pushing":{"sequence_id":"0","command":"pushall","version":1,"push_target":1}}`
)

// Modulo lee la impresora. El estado se conserva entre reconexiones.
type Modulo struct {
	Cuenta Cuenta
	Cada   time.Duration // a lo más una entrega en este tiempo, salvo que cambie la luz o el estado
	Ahora  func() time.Time

	mu        sync.Mutex
	e         *estado
	sucio     bool
	entregado time.Time
	pedido    time.Time
	volvio    bool          // se reconectó la impresora: falta pedirle todo
	pronto    chan struct{} // cambió algo que no espera al tic, pero se acaba de entregar
}

// NuevoModulo listo para el recolector.
func NuevoModulo(c Cuenta, ahora func() time.Time) *Modulo {
	return &Modulo{Cuenta: c, Cada: 15 * time.Second, Ahora: ahora, e: nuevoEstado(), pronto: make(chan struct{}, 1)}
}

// Correr hasta que se corte; el motor reconecta con espera. Un rechazo de identidad no se reintenta: se repite el aviso hasta reiniciar.
func (m *Modulo) Correr(ctx context.Context, _ func() lectura.Ordenes, entregar func(any, error)) error {
	err := m.conectada(ctx, entregar)
	if !errors.Is(err, ErrRechazada) {
		return err
	}
	t := time.NewTicker(minuto)
	defer t.Stop()
	for {
		entregar(nil, ErrRechazada)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (m *Modulo) conectada(ctx context.Context, entregar func(any, error)) error {
	x, err := m.Cuenta.abrir(ctx)
	if err != nil {
		return err
	}
	defer x.Cerrar()
	inicio := m.Ahora()
	if err := m.pedir(x); err != nil {
		return err
	}
	fin := make(chan struct{})
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(fin)
	wg.Go(func() {
		t := time.NewTicker(m.Cada)
		defer t.Stop()
		var espera <-chan time.Time
		for {
			select {
			case <-fin:
				return
			case <-m.pronto:
				if espera == nil {
					espera = time.After(entreYa)
				}
			case <-espera:
				espera = nil
				m.tic(x, inicio, entregar)
			case <-t.C:
				m.tic(x, inicio, entregar)
			}
		}
	})
	return limpio(x.Leer(func(tema string, d []byte) {
		if tema != m.Cuenta.reporte() {
			return
		}
		m.mu.Lock()
		luz, crudo := m.e.luz, m.e.crudo
		reconecto, ok := m.e.aplicar(d, m.Ahora())
		if ok {
			m.sucio = true
			m.volvio = m.volvio || reconecto
		}
		cambio, ya := crudo != m.e.crudo || distinta(luz, m.e.luz), m.Ahora().Sub(m.entregado) >= entreYa
		m.mu.Unlock()
		switch {
		case cambio && ya:
			m.entregar(entregar)
		case cambio:
			select {
			case m.pronto <- struct{}{}:
			default:
			}
		}
	}))
}

func distinta(a, b *bool) bool { return (a == nil) != (b == nil) || a != nil && *a != *b }

// tic entrega lo acumulado; sin novedades, cada minuto, para que se sepa que la conexión vive.
func (m *Modulo) tic(x *mqtt.Conexion, inicio time.Time, entregar func(any, error)) {
	m.mu.Lock()
	a := m.Ahora()
	ya := m.sucio || a.Sub(m.entregado) >= minuto && a.Sub(inicio) >= minuto
	repedir := m.volvio && a.Sub(m.pedido) >= entrePedir
	m.mu.Unlock()
	if repedir {
		_ = m.pedir(x) // si no salió, Leer se entera del corte
	}
	if ya {
		m.entregar(entregar)
	}
}

func (m *Modulo) pedir(x *mqtt.Conexion) error {
	m.mu.Lock()
	m.pedido, m.volvio = m.Ahora(), false
	m.mu.Unlock()
	if x.Publicar(m.Cuenta.peticion(), []byte(pedirTodo)) != nil {
		return errConexion
	}
	return nil
}

func (m *Modulo) entregar(entregar func(any, error)) {
	m.mu.Lock()
	d := m.e.datos(m.Ahora())
	m.sucio, m.entregado = false, m.Ahora()
	m.mu.Unlock()
	entregar(d, nil)
}

// tarea que se imprime, o vacío si no tiene portada.
func (m *Modulo) tarea() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.e.conPortada() {
		return ""
	}
	return m.e.tareaID
}
