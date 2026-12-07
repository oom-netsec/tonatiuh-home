// Package recolector corre los módulos de lectura, cada uno aislado: si uno falla, se cuelga o entra en pánico, los demás siguen.
package recolector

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

	"tonatiuh/backend/internal/lectura"
)

// Modulo lee una fuente.
type Modulo struct {
	Fuente    string
	Cada      time.Duration
	EnVivo    time.Duration // ritmo cuando alguien mira en vivo; 0 = el mismo
	Tope      time.Duration // cuánto puede tardar una lectura
	EsperaMax time.Duration // entre reconexiones de Correr; 0 = 30 s
	Retraso   time.Duration // antes de la primera (p. ej. la prueba de velocidad no corre en cada reinicio)
	// Leer devuelve los datos, o nil si no hay nada que mandar (p. ej. sin objetivos).
	Leer func(context.Context, lectura.Ordenes) (any, error)
	// Correr, en vez de Leer, es para lo que llega solo (MQTT, syslog): corre hasta que termina ctx; si regresa antes, se reinicia.
	Correr func(ctx context.Context, ordenes func() lectura.Ordenes, entregar func(datos any, err error)) error

	Conector  string        // de conectores.yaml
	LecturaKb int           // una entrega más grande se descarta y lo dice; 0 = sin tope
	Minimo    time.Duration // entre entregas: una antes espera, y si llega otra, sale la última
}

const (
	maxLotes = 256     // cola en memoria si el núcleo no contesta
	maxBytes = 8 << 20 // y cuánto puede pesar
	esperaA  = time.Second
	esperaB  = 30 * time.Second
	esperaP  = 30 * time.Minute // a lo más, tras pánicos seguidos
)

// Motor agenda los módulos y entrega lo leído.
type Motor struct {
	log     *slog.Logger
	mandar  func(context.Context, lectura.Lote) (lectura.Ordenes, error)
	ahora   func() time.Time
	factor  int // 2 en sombra: cada lectura al doble de intervalo
	ordenes atomic.Pointer[lectura.Ordenes]
	cambio  chan struct{} // avisa que cambió el ritmo

	mu           sync.Mutex
	cola         []lectura.Lote
	bytes        int
	hay          chan struct{}
	Descartados  atomic.Int64
	Panicos      atomic.Int64
	espera, tope time.Duration
	mayor        map[string]int       // bytes de la entrega más grande, por conector
	desde        map[string]time.Time // desde cuándo se mide
	guardar      string               // archivo donde se guarda; vacío: solo en memoria
	juntar       map[*Modulo]*juntado // por Minimo
	ctx          context.Context      // el de Correr
	vivos        map[string]*armado   // por conector: sus módulos corriendo (0.2: se rearma uno sin tocar a los demás)
	wg           sync.WaitGroup
}

type armado struct {
	fin  context.CancelFunc
	mods []*Modulo
}

type juntado struct {
	antes     time.Time
	pendiente *lectura.Lote
}

// Nuevo motor. mandar entrega un lote y trae órdenes.
func Nuevo(log *slog.Logger, sombra bool, ahora func() time.Time, mandar func(context.Context, lectura.Lote) (lectura.Ordenes, error)) *Motor {
	m := &Motor{log: log, mandar: mandar, ahora: ahora, factor: 1, hay: make(chan struct{}, 1), cambio: make(chan struct{}), espera: esperaA, tope: esperaB,
		mayor: map[string]int{}, desde: map[string]time.Time{}, juntar: map[*Modulo]*juntado{}, vivos: map[string]*armado{}}
	if sombra {
		m.factor = 2
	}
	m.ordenes.Store(&lectura.Ordenes{})
	return m
}

// Ordenes vigentes.
func (m *Motor) Ordenes() lectura.Ordenes { return *m.ordenes.Load() }

// Correr hasta que termina ctx.
func (m *Motor) Correr(ctx context.Context, modulos []Modulo) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	m.wg.Go(func() { m.entregar(ctx) })
	por, ids := map[string][]Modulo{}, []string{}
	for _, x := range modulos {
		if por[x.Conector] == nil {
			ids = append(ids, x.Conector)
		}
		por[x.Conector] = append(por[x.Conector], x)
	}
	for _, id := range ids {
		m.Armar(id, por[id])
	}
	<-ctx.Done()
	m.wg.Wait()
}

// Armar los módulos de un conector en lugar de los que tenía (ninguno: apagado). Los de antes se cancelan; una lectura colgada no se
// puede matar, pero lo que traiga ya no se entrega. Falso si Correr no anda (todavía no, o ya no): no se armó nada.
func (m *Motor) Armar(conector string, modulos []Modulo) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v := m.vivos[conector]; v != nil {
		v.fin()
		for _, x := range v.mods {
			delete(m.juntar, x)
		}
		delete(m.vivos, conector)
	}
	if m.ctx == nil || m.ctx.Err() != nil {
		return false
	}
	if len(modulos) == 0 {
		return true
	}
	ctx, fin := context.WithCancel(m.ctx)
	v := &armado{fin: fin}
	for i := range modulos {
		x := &modulos[i]
		v.mods = append(v.mods, x)
		m.wg.Go(func() {
			if x.Correr != nil {
				m.continuo(ctx, x)
			} else {
				m.periodico(ctx, x)
			}
		})
	}
	m.vivos[conector] = v
	return true
}

// Guardar: la entrega más grande de cada conector se guarda en ese archivo del almacén, con desde cuándo se mide; aquí se lee
// lo guardado. Sobrevive a reinicios e instalaciones.
func (m *Motor) Guardar(ruta string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.guardar = ruta
	b, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var g map[string]struct {
		Bytes int       `json:"bytes"`
		Desde time.Time `json:"desde"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return fmt.Errorf("%s: %w", ruta, err) // shortcut: uno ilegible no detiene al recolector (main solo lo registra); se rehace con la siguiente entrega
	}
	for k, v := range g {
		if v.Bytes >= 0 {
			m.mayor[k], m.desde[k] = v.Bytes, v.Desde
		}
	}
	return nil
}

// medir una entrega de n bytes de un conector; si es la mayor, se guarda. Con m.mu tomado.
func (m *Motor) medir(conector string, n int) {
	if _, hay := m.desde[conector]; !hay {
		m.desde[conector] = m.ahora().UTC()
	} else if n <= m.mayor[conector] {
		return
	}
	m.mayor[conector] = max(m.mayor[conector], n)
	if m.guardar == "" {
		return
	}
	g := map[string]any{}
	for k, v := range m.mayor {
		g[k] = map[string]any{"bytes": v, "desde": m.desde[k]}
	}
	if b, err := json.Marshal(g); err == nil {
		if err := escribir(m.guardar, b); err != nil {
			m.log.Warn("no se pudo guardar la entrega más grande", "error", err)
		}
	}
}

// escribir de un golpe: a un temporal, a disco, y luego en su lugar; un corte de luz deja la versión vieja o la nueva, nunca media.
func escribir(ruta string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(ruta), ".mayor-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), ruta)
}

// MayorDesde: desde cuándo se mide la entrega más grande de un conector; falso si no ha entregado.
func (m *Motor) MayorDesde(conector string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.desde[conector]
	return d, ok
}

// MayorKb es la entrega más grande de un conector desde MayorDesde (guardada: sobrevive al reinicio), redondeada hacia arriba; falso si
// no ha entregado.
func (m *Motor) MayorKb(conector string) (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.mayor[conector]
	return kb(b), ok
}

func kb(b int) int { return (b + 1023) / 1024 }

func (m *Motor) ritmo(x *Modulo) time.Duration {
	d := x.Cada
	if x.EnVivo > 0 && m.Ordenes().EnVivo {
		d = x.EnVivo
	}
	return d * time.Duration(m.factor)
}

func (m *Motor) periodico(ctx context.Context, x *Modulo) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(x.Retraso):
	}
	panicos := 0
	for {
		inicio := time.Now()
		if p := m.una(ctx, x); p != nil {
			panicos++
			espera := m.ritmo(x)
			for i := 0; i < panicos && espera < esperaP; i++ { // se dobla hasta el tope, sin desbordarse por muchos pánicos que haya
				espera *= 2
			}
			espera = min(espera, max(esperaP, m.ritmo(x)))
			m.poner(ctx, x, nil, fmt.Errorf("%w; otra vez en %s", p, espera))
			select {
			case <-ctx.Done():
				return
			case <-time.After(espera - time.Since(inicio)):
			}
			continue
		}
		panicos = 0
		for { // un cambio de ritmo despierta la espera y la recalcula
			m.mu.Lock()
			cambio := m.cambio
			m.mu.Unlock()
			t := time.NewTimer(max(0, m.ritmo(x)-time.Since(inicio)))
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-cambio:
				t.Stop()
				continue
			case <-t.C:
			}
			break
		}
	}
}

type leido struct {
	datos  any
	err    error
	panico bool
}

// una lectura con tope. Si el módulo ignora su contexto, no se lanza otra hasta que esa regrese: nunca se apilan, y mientras tanto se
// repite el error cada vez que tocaría leer. Un pánico no se entrega aquí: lo devuelve para que periodico diga cuándo reintenta.
func (m *Motor) una(ctx context.Context, x *Modulo) (panico error) {
	inicio := time.Now()
	c, fin := context.WithTimeout(ctx, x.Tope)
	defer fin()
	r := make(chan leido, 1)
	go func() {
		var l leido
		defer func() {
			if p := recover(); p != nil {
				m.Panicos.Add(1)
				l = leido{err: fmt.Errorf("error interno del módulo: %v", p), panico: true}
			}
			r <- l
		}()
		l.datos, l.err = x.Leer(c, m.Ordenes())
	}()
	select {
	case l := <-r:
		if l.panico {
			return l.err
		}
		m.poner(ctx, x, l.datos, l.err)
	case <-c.Done():
		select { // lo normal: el módulo respeta el contexto y regresa enseguida
		case l := <-r:
			if l.panico {
				return l.err
			}
			if l.err == nil && l.datos == nil {
				l.err = c.Err()
			}
			m.poner(ctx, x, l.datos, l.err)
		case <-time.After(time.Second):
			m.poner(ctx, x, nil, fmt.Errorf("no terminó en %s", x.Tope))
			for {
				t := time.NewTimer(m.ritmo(x))
				select {
				case <-r:
					t.Stop()
					return nil
				case <-ctx.Done():
					t.Stop()
					return nil
				case <-t.C:
					m.poner(ctx, x, nil, fmt.Errorf("sigue colgada desde hace %s; no se lanza otra hasta que regrese", time.Since(inicio).Round(time.Second)))
				}
			}
		}
	}
	return nil
}

func (m *Motor) continuo(ctx context.Context, x *Modulo) {
	espera := m.espera
	for ctx.Err() == nil {
		inicio := time.Now()
		panico := false
		err := func() (err error) {
			defer func() {
				if p := recover(); p != nil {
					m.Panicos.Add(1)
					panico, err = true, fmt.Errorf("error interno del módulo: %v", p)
				}
			}()
			return x.Correr(ctx, m.Ordenes, func(d any, err error) { m.poner(ctx, x, d, err) })
		}()
		if ctx.Err() != nil {
			return
		}
		if time.Since(inicio) > time.Minute {
			espera = m.espera
		}
		if panico {
			err = fmt.Errorf("%w; otra vez en %s", err, espera)
		}
		if err != nil {
			m.poner(ctx, x, nil, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(espera):
		}
		tope := max(m.tope, x.EsperaMax)
		if panico {
			tope = max(tope, esperaP)
		}
		espera = min(2*espera, tope)
	}
}

func (m *Motor) poner(ctx context.Context, x *Modulo, datos any, err error) {
	if ctx.Err() != nil || (datos == nil && err == nil) {
		return
	}
	l := lectura.Lote{Fuente: x.Fuente, Cuando: m.ahora().UTC(), CadaS: int(m.ritmo(x) / time.Second)}
	if err != nil {
		l.Error = err.Error()
	}
	if datos != nil { // con error y datos: la lectura sirve a medias
		if l.Datos, err = json.Marshal(datos); err != nil {
			l.Error = "datos ilegibles"
		}
	}
	if n := len(l.Datos); n > 0 {
		m.mu.Lock()
		m.medir(x.Conector, n) // se mide aunque se descarte: con esto se fija el tope
		m.mu.Unlock()
		if x.LecturaKb > 0 && n > x.LecturaKb*1024 {
			l.Datos, l.Error = nil, fmt.Sprintf("lectura de %d KB, tope %d", kb(n), x.LecturaKb)
		}
	}
	if l.Error != "" {
		m.log.Warn("lectura fallida", "fuente", x.Fuente, "error", l.Error)
	}
	if x.Minimo > 0 && !m.esperar(x, l) {
		return
	}
	m.encolar(l)
}

// esperar: si la entrega anterior de x fue hace menos de Minimo, esta espera (y si llega otra, sale la última). Falso = ya no se encola aquí.
func (m *Motor) esperar(x *Modulo, l lectura.Lote) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.juntar[x]
	if j == nil {
		j = &juntado{}
		m.juntar[x] = j
	}
	if falta := x.Minimo - time.Since(j.antes); j.antes.IsZero() || falta <= 0 && j.pendiente == nil {
		j.antes = time.Now()
		return true
	} else if j.pendiente == nil {
		time.AfterFunc(falta, func() {
			m.mu.Lock()
			p := j.pendiente
			j.pendiente, j.antes = nil, time.Now()
			m.mu.Unlock()
			m.encolar(*p)
		})
	}
	j.pendiente = &l
	return false
}

func (m *Motor) encolar(l lectura.Lote) {
	m.mu.Lock()
	m.cola = append(m.cola, l)
	m.bytes += len(l.Datos)
	for len(m.cola) > maxLotes || (m.bytes > maxBytes && len(m.cola) > 1) { // se tira lo más viejo, y se cuenta
		m.bytes -= len(m.cola[0].Datos)
		m.cola = m.cola[1:]
		m.Descartados.Add(1)
	}
	m.mu.Unlock()
	select {
	case m.hay <- struct{}{}:
	default:
	}
}

// Ultimo intento de vaciar la cola al apagar no hace falta: lo leído en el último minuto se vuelve a leer al arrancar.
func (m *Motor) entregar(ctx context.Context) {
	espera := m.espera
	for {
		m.mu.Lock()
		var l *lectura.Lote
		if len(m.cola) > 0 {
			x := m.cola[0]
			l = &x
		}
		m.mu.Unlock()
		if l == nil {
			select {
			case <-ctx.Done():
				return
			case <-m.hay:
				continue
			}
		}
		c, fin := context.WithTimeout(ctx, 10*time.Second)
		o, err := m.mandar(c, *l)
		fin()
		if err != nil {
			m.log.Warn("el núcleo no recibió", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(espera):
			}
			espera = min(2*espera, m.tope)
			if !rechazado(err) {
				continue
			}
		} else {
			m.aplicar(o)
		}
		espera = m.espera
		m.mu.Lock()
		if len(m.cola) > 0 && m.cola[0].Fuente == l.Fuente && m.cola[0].Cuando.Equal(l.Cuando) { // pudo descartarse mientras tanto
			m.bytes -= len(l.Datos)
			m.cola = m.cola[1:]
		}
		m.mu.Unlock()
	}
}

func (m *Motor) aplicar(o lectura.Ordenes) {
	antes := m.ordenes.Swap(&o)
	if antes.EnVivo != o.EnVivo {
		m.mu.Lock()
		close(m.cambio)
		m.cambio = make(chan struct{})
		m.mu.Unlock()
	}
}
