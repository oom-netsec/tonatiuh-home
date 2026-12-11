// Package collector runs the reading modules, each one isolated: if one fails, hangs or panics, the others go on.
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

// Module reads a source.
type Module struct {
	Source  string
	Every   time.Duration
	Live    time.Duration // pace when someone is watching live; 0 = the same
	Limit   time.Duration // how long a reading may take
	MaxWait time.Duration // between Run reconnections; 0 = 30 s
	Delay   time.Duration // before the first one (e.g. the speed test does not run on every restart)
	// Read returns the data, or nil if there is nothing to send (e.g. no targets).
	Read func(context.Context, reading.Orders) (any, error)
	// Run, instead of Read, is for what arrives on its own (MQTT, syslog): it runs until ctx ends; if it returns earlier, it is restarted.
	Run func(ctx context.Context, orders func() reading.Orders, deliver func(data any, err error)) error

	Connector string        // from connectors.yaml
	ReadingKb int           // a larger delivery is dropped, and it says so; 0 = no limit
	Min       time.Duration // between deliveries: an earlier one waits, and if another arrives, the last one goes out
}

const (
	maxBatches  = 256     // in-memory queue if the core does not answer
	maxBytes    = 8 << 20 // and how much it may weigh
	toWait      = time.Second
	bWait       = 30 * time.Second
	pWait       = 30 * time.Minute // at most, after consecutive panics
	refusedWait = 6 * time.Hour    // at most, after the device refused the credentials again and again (a few tries a day, not 1440)
)

// Engine schedules the modules and delivers what was read.
type Engine struct {
	log    *slog.Logger
	send   func(context.Context, reading.Batch) (reading.Orders, error)
	now    func() time.Time
	factor int // 2 in shadow mode: every reading at twice the interval
	orders atomic.Pointer[reading.Orders]
	change chan struct{} // signals that the pace changed

	mu              sync.Mutex
	queue           []reading.Batch
	bytes           int
	there           chan struct{}
	Dropped         atomic.Int64
	Panics          atomic.Int64
	waitTime, limit time.Duration
	largest         map[string]int       // bytes of the largest delivery, per connector
	since           map[string]time.Time // since when it is measured
	save            string               // file where it is saved; empty: in memory only
	merge           map[*Module]*merged  // for Min
	ctx             context.Context      // Run's
	live            map[string]*armed    // per connector: its running modules (0.2: one is rebuilt without touching the others)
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

// New engine. send delivers a batch and brings back orders.
func New(log *slog.Logger, shadow bool, now func() time.Time, send func(context.Context, reading.Batch) (reading.Orders, error)) *Engine {
	m := &Engine{log: log, send: send, now: now, factor: 1, there: make(chan struct{}, 1), change: make(chan struct{}), waitTime: toWait, limit: bWait,
		largest: map[string]int{}, since: map[string]time.Time{}, merge: map[*Module]*merged{}, live: map[string]*armed{}}
	if shadow {
		m.factor = 2
	}
	m.orders.Store(&reading.Orders{})
	return m
}

// Orders in force.
func (m *Engine) Orders() reading.Orders { return *m.orders.Load() }

// Run until ctx ends.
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

// Build the modules of a connector in place of the ones it had (none: off). The old ones are cancelled; a hung reading can't
// be killed, but what it brings is no longer delivered. False if Run is not going (not yet, or no longer): nothing was built.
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

// Save: the largest delivery of each connector is saved in that file of the store, with since when it is measured; here what was
// saved is read. It survives restarts and installs.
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
		Since time.Time `json:"since"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return fmt.Errorf("%s: %w", rpath, err) // shortcut: an unreadable one does not stop the collector (main only logs it); it is rebuilt with the next delivery
	}
	for k, v := range g {
		if v.Bytes >= 0 {
			m.largest[k], m.since[k] = v.Bytes, v.Since
		}
	}
	return nil
}

// measure a delivery of n bytes from a connector; if it is the largest, it is saved. With m.mu held.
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
		g[k] = map[string]any{"bytes": v, "since": m.since[k]}
	}
	if b, err := json.Marshal(g); err == nil {
		if err := write(m.save, b); err != nil {
			m.log.Warn("could not save the largest delivery", "error", err)
		}
	}
}

// write in one go: to a temporary file, to disk, and then into place; a power cut leaves the old version or the new one, never half.
func write(rpath string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(rpath), ".largest-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), rpath)
}

// LargestSince: since when a connector's largest delivery has been measured; false if it has not delivered.
func (m *Engine) LargestSince(connector string) (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.since[connector]
	return d, ok
}

// LargestKb is a connector's largest delivery since LargestSince (saved: it survives a restart), rounded up; false if it
// has not delivered.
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
	panics, refusals := 0, 0
	for {
		start := time.Now()
		p, refused := m.one(ctx, x)
		if refused != nil { // the device refused the credentials: each new try waits twice as long, up to refusedWait (audit 0.4, C5)
			refusals++
			waitTime := m.rate(x)
			for i := 1; i < refusals && waitTime < refusedWait; i++ {
				waitTime *= 2
			}
			waitTime = min(waitTime, max(refusedWait, m.rate(x)))
			m.set(ctx, x, nil, fmt.Errorf("%w; tried again in %s, or at once if its block changes", refused, waitTime.Round(time.Second)))
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitTime - time.Since(start)):
			}
			continue
		}
		refusals = 0
		if p != nil {
			panics++
			waitTime := m.rate(x)
			for i := 0; i < panics && waitTime < pWait; i++ { // doubles up to the limit, without overflowing however many panics there are
				waitTime *= 2
			}
			waitTime = min(waitTime, max(pWait, m.rate(x)))
			m.set(ctx, x, nil, fmt.Errorf("%w; again in %s", p, waitTime))
			select {
			case <-ctx.Done():
				return
			case <-time.After(waitTime - time.Since(start)):
			}
			continue
		}
		panics = 0
		for { // a change of pace wakes the wait and recomputes it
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

// one reading with a limit. If the module ignores its context, no other is launched until that one returns: they never pile up, and
// meanwhile the error is repeated every time a reading is due. A panic is not delivered here: it is returned so periodic says when it retries.
func (m *Engine) one(ctx context.Context, x *Module) (panic, refused error) {
	start := time.Now()
	c, end := context.WithTimeout(ctx, x.Limit)
	defer end()
	r := make(chan wasRead, 1)
	go func() {
		var l wasRead
		defer func() {
			if p := recover(); p != nil {
				m.Panics.Add(1)
				l = wasRead{err: fmt.Errorf("internal module error: %v", p), panic: true}
			}
			r <- l
		}()
		l.data, l.err = x.Read(c, m.Orders())
	}()
	select {
	case l := <-r:
		if l.panic {
			return l.err, nil
		}
		if l.data == nil && errors.Is(l.err, reading.ErrRefused) {
			return nil, l.err
		}
		m.set(ctx, x, l.data, l.err)
	case <-c.Done():
		select { // the normal case: the module honours the context and returns at once
		case l := <-r:
			if l.panic {
				return l.err, nil
			}
			if l.err == nil && l.data == nil {
				l.err = c.Err()
			}
			m.set(ctx, x, l.data, l.err)
		case <-time.After(time.Second):
			m.set(ctx, x, nil, fmt.Errorf("did not finish in %s", x.Limit))
			for {
				t := time.NewTimer(m.rate(x))
				select {
				case <-r:
					t.Stop()
					return nil, nil
				case <-ctx.Done():
					t.Stop()
					return nil, nil
				case <-t.C:
					m.set(ctx, x, nil, fmt.Errorf("still hung after %s; no other is launched until it returns", time.Since(start).Round(time.Second)))
				}
			}
		}
	}
	return nil, nil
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
					panic, err = true, fmt.Errorf("internal module error: %v", p)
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
			err = fmt.Errorf("%w; again in %s", err, waitTime)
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
		l.Error = cutError(err.Error())
	}
	if data != nil { // with error and data: the reading is partly usable
		if l.Data, err = json.Marshal(data); err != nil {
			l.Error = "unreadable data"
		}
	}
	if n := len(l.Data); n > 0 {
		m.mu.Lock()
		m.measure(x.Connector, n) // measured even if dropped: this is how the limit is set
		m.mu.Unlock()
		if x.ReadingKb > 0 && n > x.ReadingKb*1024 {
			l.Data, l.Error = nil, fmt.Sprintf("reading of %d KB, limit %d", kb(n), x.ReadingKb)
		}
	}
	if l.Error != "" {
		m.log.Warn("reading failed", "source", x.Source, "error", l.Error)
	}
	if x.Min > 0 && !m.wait(x, l) {
		return
	}
	m.enqueue(l)
}

// wait: if x's previous delivery was less than Min ago, this one waits (and if another arrives, the last one goes out). False = it is no longer queued here.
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

// weight of a batch in the queue: its data and its error (audit 0.4, C2: errors counted too).
func weight(l reading.Batch) int { return len(l.Data) + len(l.Error) }

// maxBatch: what the core takes in one request (signing's body cap, with room for the JSON around it). A larger batch would be
// refused forever and stall everything behind it: it is dropped here, and counted.
const maxBatch = 3 << 20

// cutError: an error goes to the core at most this long (the core keeps 300 characters of it).
func cutError(e string) string {
	if r := []rune(e); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return e
}

func (m *Engine) enqueue(l reading.Batch) {
	if weight(l) > maxBatch {
		m.Dropped.Add(1)
		return
	}
	m.mu.Lock()
	m.queue = append(m.queue, l)
	m.bytes += weight(l)
	for len(m.queue) > maxBatches || (m.bytes > maxBytes && len(m.queue) > 1) { // the oldest is dropped, and counted
		m.bytes -= weight(m.queue[0])
		m.queue = m.queue[1:]
		m.Dropped.Add(1)
	}
	m.mu.Unlock()
	select {
	case m.there <- struct{}{}:
	default:
	}
}

// deliver: a last attempt to empty the queue on shutdown is not needed: what was read in the last minute is read again at start.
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
		o, err := m.send(c, *l)
		end()
		if err != nil {
			m.log.Warn("the core did not receive", "error", err)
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
			m.apply(o)
		}
		waitTime = m.waitTime
		m.mu.Lock()
		if len(m.queue) > 0 && m.queue[0].Source == l.Source && m.queue[0].When.Equal(l.When) { // it may have been dropped meanwhile
			m.bytes -= weight(*l)
			m.queue = m.queue[1:]
		}
		m.mu.Unlock()
	}
}

func (m *Engine) apply(o reading.Orders) {
	before := m.orders.Swap(&o)
	if before.Live != o.Live {
		m.mu.Lock()
		close(m.change)
		m.change = make(chan struct{})
		m.mu.Unlock()
	}
}
