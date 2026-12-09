// Package recolector corre los módulos de lectura, cada uno aislado: si uno falla, se cuelga o entra en pánico, los demás siguen.
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/reading"
)

// Modulo lee una fuente.
type Module struct {
	Source  string
	Every   time.Duration
	Live    time.Duration // ritmo cuando alguien mira en vivo; 0 = el mismo
	Limit   time.Duration // cuánto puede tardar una lectura
	MaxWait time.Duration // entre reconexiones de Correr; 0 = 30 s
	Delay   time.Duration // antes de la primera (p. ej. la prueba de velocidad no corre en cada reinicio)
	// Leer devuelve los datos, o nil si no hay nada que mandar (p. ej. sin objetivos).
	Read func(context.Context, reading.Orders) (any, error)
	// Correr, en vez de Leer, es para lo que llega solo (MQTT, syslog): corre hasta que termina ctx; si regresa antes, se reinicia.
	Run func(ctx context.Context, orders func() reading.Orders, deliver func(data any, err error)) error

	Connector string        // de conectores.yaml
	ReadingKb int           // una entrega más grande se descarta y lo dice; 0 = sin tope
	Min       time.Duration // entre entregas: una antes espera, y si llega otra, sale la última
}

const (
	maxBatches = 256     // cola en memoria si el núcleo no contesta
	maxBytes   = 8 << 20 // y cuánto puede pesar
	toWait     = time.Second
	bWait      = 30 * time.Second
	pWait      = 30 * time.Minute // a lo más, tras pánicos seguidos
)

// Motor agenda los módulos y entrega lo leído.
type Engine struct {
	log    *slog.Logger
	send   func(context.Context, reading.Batch) (reading.Orders, error)
	now    func() time.Time
	factor int // 2 en sombra: cada lectura al doble de intervalo
	orders atomic.Pointer[reading.Orders]
	change chan struct{} // avisa que cambió el ritmo

	mu              sync.Mutex
	queue           []reading.Batch
	bytes           int
	there           chan struct{}
	Dropped         atomic.Int64
	Panics          atomic.Int64
	waitTime, limit time.Duration
	largest         map[string]int       // bytes de la entrega más grande, por conector
	since           map[string]time.Time // desde cuándo se mide
	save            string               // archivo donde se guarda; vacío: solo en memoria
	merge           map[*Module]*merged  // por Minimo
	ctx             context.Context      // el de Correr
	live            map[string]*armed    // por conector: sus módulos corriendo (0.2: se rearma uno sin tocar a los demás)
	wg              sync.WaitGroup
}

type armed struct {
	end  context.CancelFunc
	mods []*Module
}

type merged struct {
	before  time.Time
	pending *reading.Batch
}

// Nuevo motor. mandar entrega un lote y trae órdenes.
func New(log *slog.Logger, shadow bool, now func() time.Time, send func(context.Context, reading.Batch) (reading.Orders, error)) *Engine {
	m := &Engine{log: log, send: send, now: now, factor: 1, there: make(chan struct{}, 1), change: make(chan struct{}), waitTime: toWait, limit: bWait,
		largest: map[string]int{}, since: map[string]time.Time{}, merge: map[*Module]*merged{}, live: map[string]*armed{}}
	if shadow {
		m.factor = 2
	}
	m.orders.Store(&reading.Orders{})
	return m
}

// Ordenes vigentes.
func (m *Engine) Orders() reading.Orders { return *m.orders.Load() }

// Correr hasta que termina ctx.
func (m *Engine) Run(ctx context.Context, modules []Module) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	m.wg.Go(func() { m.deliver(ctx) })
	por, ids := map[string][]Module{}, []string{}
	for _, x := range modules {
		if por[x.Connector] == nil {
			ids = append(ids, x.Connector)
		}
		por[x.Connector] = append(por[x.Connector], x)
	}
	for _, id := range ids {
		m.Build(id, por[id])
	}
	<-ctx.Done()
	m.wg.Wait()
}

// Armar los módulos de un conector en lugar de los que tenía (ninguno: apagado). Los de antes se cancelan; una lectura colgada no se
// puede matar, pero lo que traiga ya no se entrega. Falso si Correr no anda (todavía no, o ya no): no se armó nada.
func (m *Engine) Build(connector string, modules []Module) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v := m.live[connector]; v != nil {
		v.end()
		for _, x := range v.mods {
			delete(m.merge, x)
		}
		delete(m.live, connector)
	}
	if m.ctx == nil || m.ctx.Err() != nil {
		return false
	}
	if len(modules) == 0 {
		return true
	}
	ctx, end := context.WithCancel(m.ctx)
	v := &armed{end: end}
	for i := range modules {
		x := &modules[i]
		v.mods = append(v.mods, x)
		m.wg.Go(func() {
			if x.Run != nil {
				m.continuous(ctx, x)
			} else {
				m.periodic(ctx, x)
			}
		})
	}
	m.live[connector] = v
	return true
}

// Guardar: la entrega más grande de cada conector se guarda en ese archivo del almacén, con desde cuándo se mide; aquí se lee
// lo guardado. Sobrevive a reinicios e instalaciones.
func (m *Engine) Save(rpath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.save = rpath
	b, err := os.ReadFile(rpath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var g map[string]struct {
		Bytes int       `json:"bytes"`
		Since time.Time `json:"desde"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return fmt.Errorf("%s: %w", rpath, err) // shortcut: uno ilegible no detiene al recolector (main solo lo registra); se rehace con la siguiente entrega
	}
	for k, v := range g {
		if v.Bytes >= 0 {
			m.largest[k], m.since[k] = v.Bytes, v.Since
		}
	}
	return nil
}

// medir una entrega de n bytes de un conector; si es la mayor, se guarda. Con m.mu tomado.
func (m *Engine) measure(connector string, n int) {
	if _, there := m.since[connector]; !there {
		m.since[connector] = m.now().UTC()
	} else if n <= m.largest[connector] {
		return
	}
	m.largest[connector] = max(m.largest[connector], n)
	if m.save == "" {
		return
	}
	g := map[string]any{}
	for k, v := range m.largest {
		g[k] = map[string]any{"bytes": v, "desde": m.since[k]}
	}
	if b, err := json.Marshal(g); err == nil {
		if err := write(m.save, b); err != nil {
			m.log.Warn("no se pudo guardar la entrega más grande", "error", err)
		}
	}
}

// escribir de un golpe: a un temporal, a disco, y luego en su lugar; un corte de luz deja la versión vieja o la nueva, nunca media.
func write(rpath string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(rpath), ".mayor-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), rpath)
}

// MayorDesde: desde cuándo se mide la entrega más grande de un conector; falso si no ha entregado.
func (m *Engine) LargestSince(connector string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.since[connector]
	return d, ok
}

// MayorKb es la entrega más grande de un conector desde MayorDesde (guardada: sobrevive al reinicio), redondeada hacia arriba; falso si
// no ha entregado.
func (m *Engine) LargestKb(connector string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.largest[connector]
	return kb(b), ok
}

func kb(b int) int { return (b + 1023) / 1024 }

func (m *Engine) rate(x *Module) time.Duration {
	d := x.Every
	if x.Live > 0 && m.Orders().Live {
		d = x.Live
	}
	return d * time.Duration(m.factor)
}

func (m *Engine) periodic(ctx context.Context, x *Module) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(x.Delay):
	}
	panics := 0
	for {
		start := time.Now()
		if p := m.one(ctx, x); p != nil {
			panics++
			waitTime := m.rate(x)
			for i := 0; i < panics && waitTime < pWait; i++ { // se dobla hasta el tope, sin desbordarse por muchos pánicos que haya
				waitTime *= 2
			}
			waitTime = min(waitTime, max(pWait, m.rate(x)))
			m.set(ctx, x, nil, fmt.Errorf("%w; otra vez en %s", p, waitTime))
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitTime - time.Since(start)):
			}
			continue
		}
		panics = 0
		for { // un cambio de ritmo despierta la espera y la recalcula
			m.mu.Lock()
			change := m.change
			m.mu.Unlock()
			t := time.NewTimer(max(0, m.rate(x)-time.Since(start)))
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-change:
				t.Stop()
				continue
			case <-t.C:
			}
			break
		}
	}
}

type wasRead struct {
	data  any
	err   error
	panic bool
}

// una lectura con tope. Si el módulo ignora su contexto, no se lanza otra hasta que esa regrese: nunca se apilan, y mientras tanto se
// repite el error cada vez que tocaría leer. Un pánico no se entrega aquí: lo devuelve para que periodico diga cuándo reintenta.
func (m *Engine) one(ctx context.Context, x *Module) (panic error) {
	start := time.Now()
	c, end := context.WithTimeout(ctx, x.Limit)
	defer end()
	r := make(chan wasRead, 1)
	go func() {
		var l wasRead
		defer func() {
			if p := recover(); p != nil {
				m.Panics.Add(1)
				l = wasRead{err: fmt.Errorf("error interno del módulo: %v", p), panic: true}
			}
			r <- l
		}()
		l.data, l.err = x.Read(c, m.Orders())
	}()
	select {
	case l := <-r:
		if l.panic {
			return l.err
		}
		m.set(ctx, x, l.data, l.err)
	case <-c.Done():
		select { // lo normal: el módulo respeta el contexto y regresa enseguida
		case l := <-r:
			if l.panic {
				return l.err
			}
			if l.err == nil && l.data == nil {
				l.err = c.Err()
			}
			m.set(ctx, x, l.data, l.err)
		case <-time.After(time.Second):
			m.set(ctx, x, nil, fmt.Errorf("no terminó en %s", x.Limit))
			for {
				t := time.NewTimer(m.rate(x))
				select {
				case <-r:
					t.Stop()
					return nil
				case <-ctx.Done():
					t.Stop()
					return nil
				case <-t.C:
					m.set(ctx, x, nil, fmt.Errorf("sigue colgada desde hace %s; no se lanza otra hasta que regrese", time.Since(start).Round(time.Second)))
				}
			}
		}
	}
	return nil
}

func (m *Engine) continuous(ctx context.Context, x *Module) {
	waitTime := m.waitTime
	for ctx.Err() == nil {
		start := time.Now()
		panic := false
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					m.Panics.Add(1)
					panic, err = true, fmt.Errorf("error interno del módulo: %v", p)
				}
			}()
			return x.Run(ctx, m.Orders, func(d any, err error) { m.set(ctx, x, d, err) })
		}()
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			waitTime = m.waitTime
		}
		if panic {
			err = fmt.Errorf("%w; otra vez en %s", err, waitTime)
		}
		if err != nil {
			m.set(ctx, x, nil, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(waitTime):
		}
		limit := max(m.limit, x.MaxWait)
		if panic {
			limit = max(limit, pWait)
		}
		waitTime = min(2*waitTime, limit)
	}
}

func (m *Engine) set(ctx context.Context, x *Module, data any, err error) {
	if ctx.Err() != nil || (data == nil && err == nil) {
		return
	}
	l := reading.Batch{Source: x.Source, When: m.now().UTC(), EveryS: int(m.rate(x) / time.Second)}
	if err != nil {
		l.Error = err.Error()
	}
	if data != nil { // con error y datos: la lectura sirve a medias
		if l.Data, err = json.Marshal(data); err != nil {
			l.Error = "datos ilegibles"
		}
	}
	if n := len(l.Data); n > 0 {
		m.mu.Lock()
		m.measure(x.Connector, n) // se mide aunque se descarte: con esto se fija el tope
		m.mu.Unlock()
		if x.ReadingKb > 0 && n > x.ReadingKb*1024 {
			l.Data, l.Error = nil, fmt.Sprintf("lectura de %d KB, tope %d", kb(n), x.ReadingKb)
		}
	}
	if l.Error != "" {
		m.log.Warn("lectura fallida", "fuente", x.Source, "error", l.Error)
	}
	if x.Min > 0 && !m.wait(x, l) {
		return
	}
	m.enqueue(l)
}

// esperar: si la entrega anterior de x fue hace menos de Minimo, esta espera (y si llega otra, sale la última). Falso = ya no se encola aquí.
func (m *Engine) wait(x *Module, l reading.Batch) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.merge[x]
	if j == nil {
		j = &merged{}
		m.merge[x] = j
	}
	if missing := x.Min - time.Since(j.before); j.before.IsZero() || missing <= 0 && j.pending == nil {
		j.before = time.Now()
		return true
	} else if j.pending == nil {
		time.AfterFunc(missing, func() {
			m.mu.Lock()
			p := j.pending
			j.pending, j.before = nil, time.Now()
			m.mu.Unlock()
			m.enqueue(*p)
		})
	}
	j.pending = &l
	return false
}

func (m *Engine) enqueue(l reading.Batch) {
	m.mu.Lock()
	m.queue = append(m.queue, l)
	m.bytes += len(l.Data)
	for len(m.queue) > maxBatches || (m.bytes > maxBytes && len(m.queue) > 1) { // se tira lo más viejo, y se cuenta
		m.bytes -= len(m.queue[0].Data)
		m.queue = m.queue[1:]
		m.Dropped.Add(1)
	}
	m.mu.Unlock()
	select {
	case m.there <- struct{}{}:
	default:
	}
}

// Ultimo intento de vaciar la cola al apagar no hace falta: lo leído en el último minuto se vuelve a leer al arrancar.
func (m *Engine) deliver(ctx context.Context) {
	waitTime := m.waitTime
	for {
		m.mu.Lock()
		var l *reading.Batch
		if len(m.queue) > 0 {
			x := m.queue[0]
			l = &x
		}
		m.mu.Unlock()
		if l == nil {
			select {
			case <-ctx.Done():
				return
			case <-m.there:
				continue
			}
		}
		c, end := context.WithTimeout(ctx, 10*time.Second)
		or, err := m.send(c, *l)
		end()
		if err != nil {
			m.log.Warn("el núcleo no recibió", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitTime):
			}
			waitTime = min(2*waitTime, m.limit)
			if !rejected(err) {
				continue
			}
		} else {
			m.apply(or)
		}
		waitTime = m.waitTime
		m.mu.Lock()
		if len(m.queue) > 0 && m.queue[0].Source == l.Source && m.queue[0].When.Equal(l.When) { // pudo descartarse mientras tanto
			m.bytes -= len(l.Data)
			m.queue = m.queue[1:]
		}
		m.mu.Unlock()
	}
}

func (m *Engine) apply(or reading.Orders) {
	before := m.orders.Swap(&or)
	if before.Live != or.Live {
		m.mu.Lock()
		close(m.change)
		m.change = make(chan struct{})
		m.mu.Unlock()
	}
}
