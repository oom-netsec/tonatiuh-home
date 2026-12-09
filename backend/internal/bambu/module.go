package bambu

import (
	"context"
	"errors"
	"sync"
	"time"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
)

const (
	minute         = time.Minute
	requestBetween = 5 * time.Minute // la petición de todo es pesada para la impresora
	alreadyBetween = 2 * time.Second
	requestAll     = `{"pushing":{"sequence_id":"0","command":"pushall","version":1,"push_target":1}}`
)

// Modulo lee la impresora. El estado se conserva entre reconexiones.
type Module struct {
	Account Account
	Every   time.Duration // a lo más una entrega en este tiempo, salvo que cambie la luz o el estado
	Now     func() time.Time

	mu        sync.Mutex
	e         *state
	dirty     bool
	delivered time.Time
	req       time.Time
	returned  bool          // se reconectó la impresora: falta pedirle todo
	soon      chan struct{} // cambió algo que no espera al tic, pero se acaba de entregar
}

// NuevoModulo listo para el recolector.
func NewModule(c Account, now func() time.Time) *Module {
	return &Module{Account: c, Every: 15 * time.Second, Now: now, e: newState(), soon: make(chan struct{}, 1)}
}

// Correr hasta que se corte; el motor reconecta con espera. Un rechazo de identidad no se reintenta: se repite el aviso hasta reiniciar.
func (m *Module) Run(ctx context.Context, _ func() reading.Orders, deliver func(any, error)) error {
	err := m.connected(ctx, deliver)
	if !errors.Is(err, ErrRejected) {
		return err
	}
	t := time.NewTicker(minute)
	defer t.Stop()
	for {
		deliver(nil, ErrRejected)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (m *Module) connected(ctx context.Context, deliver func(any, error)) error {
	x, err := m.Account.open(ctx)
	if err != nil {
		return err
	}
	defer x.Close()
	start := m.Now()
	if err := m.ask(x); err != nil {
		return err
	}
	end := make(chan struct{})
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(end)
	wg.Go(func() {
		t := time.NewTicker(m.Every)
		defer t.Stop()
		var waitTime <-chan time.Time
		for {
			select {
			case <-end:
				return
			case <-m.soon:
				if waitTime == nil {
					waitTime = time.After(alreadyBetween)
				}
			case <-waitTime:
				waitTime = nil
				m.tic(x, start, deliver)
			case <-t.C:
				m.tic(x, start, deliver)
			}
		}
	})
	return clean(x.Read(func(topic string, d []byte) {
		if topic != m.Account.report() {
			return
		}
		m.mu.Lock()
		light, raw := m.e.light, m.e.raw
		reconnected, ok := m.e.apply(d, m.Now())
		if ok {
			m.dirty = true
			m.returned = m.returned || reconnected
		}
		change, already := raw != m.e.raw || different(light, m.e.light), m.Now().Sub(m.delivered) >= alreadyBetween
		m.mu.Unlock()
		switch {
		case change && already:
			m.deliver(deliver)
		case change:
			select {
			case m.soon <- struct{}{}:
			default:
			}
		}
	}))
}

func different(a, b *bool) bool { return (a == nil) != (b == nil) || a != nil && *a != *b }

// tic entrega lo acumulado; sin novedades, cada minuto, para que se sepa que la conexión vive.
func (m *Module) tic(x *mqtt.Connection, start time.Time, deliver func(any, error)) {
	m.mu.Lock()
	a := m.Now()
	already := m.dirty || a.Sub(m.delivered) >= minute && a.Sub(start) >= minute
	rerequest := m.returned && a.Sub(m.req) >= requestBetween
	m.mu.Unlock()
	if rerequest {
		_ = m.ask(x) // si no salió, Leer se entera del corte
	}
	if already {
		m.deliver(deliver)
	}
}

func (m *Module) ask(x *mqtt.Connection) error {
	m.mu.Lock()
	m.req, m.returned = m.Now(), false
	m.mu.Unlock()
	if x.Publish(m.Account.request(), []byte(requestAll)) != nil {
		return errConnection
	}
	return nil
}

func (m *Module) deliver(deliver func(any, error)) {
	m.mu.Lock()
	d := m.e.data(m.Now())
	m.dirty, m.delivered = false, m.Now()
	m.mu.Unlock()
	deliver(d, nil)
}

// tarea que se imprime, o vacío si no tiene portada.
func (m *Module) task() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.e.withCover() {
		return ""
	}
	return m.e.taskID
}
