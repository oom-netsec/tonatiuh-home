// Package eventos es el flujo en vivo (SSE): reparte, guarda los últimos para reanudar y suelta a quien no alcanza a leer.
package events

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	saved     = 512
	inQueue   = 64
	maximum   = 48 // flujos abiertos en total
	bySession = 6
	byOwner   = 12 // por cuenta o llave: una llave de pared con muchas sesiones no los llena (B10)
	forAdmin  = 6  // los últimos, solo para un admin
)

// Evento listo para mandar.
type Event struct {
	n     int64
	typ   string
	json  []byte
	wall  []byte   // lo que le llega a la pared; nulo = lo mismo
	admin []byte   // lo que le llega al admin; nulo = lo mismo
	only  []string // a quiénes (cuenta o llave); nulo = a todos
	never bool     // a la pared no
}

// Centro reparte a todos los flujos.
type Center struct {
	mu        sync.Mutex
	start     string // un id de otro arranque no se puede reanudar
	n         int64
	last      []Event
	listeners map[*Stream]struct{}
	watch     int
	live      func(bool)
}

// Nuevo centro. enVivo avisa cuando alguien empieza o deja de mirar.
func New(live func(bool)) *Center {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return &Center{start: hex.EncodeToString(b), listeners: map[*Stream]struct{}{}, live: live}
}

// Flujo de una pestaña.
type Stream struct {
	C       <-chan Event
	c       chan Event
	Slow    bool // se llenó su cola: se cortó
	All     bool // no se pudo reanudar: hay que volver a pedir todo
	who     string
	owner   string // su cuenta o su llave
	watches bool   // cuenta como alguien que mira en vivo (la pared no: está prendida siempre)
}

// Publicar a todos. Nunca espera a nadie.
func (c *Center) Publish(typ string, data any) {
	if j, err := json.Marshal(data); err == nil {
		c.publish(Event{typ: typ, json: j})
	}
}

// PublicarPara todos, pero a la pared lo suyo.
func (c *Center) PublishFor(typ string, data, wall any) {
	j, err := json.Marshal(data)
	p, err2 := json.Marshal(wall)
	if err == nil && err2 == nil {
		c.publish(Event{typ: typ, json: j, wall: p})
	}
}

// PublicarAdmin a todos: al admin lo completo y a los demás lo público.
func (c *Center) PublishAdmin(typ string, admin, rest any) {
	j, err := json.Marshal(rest)
	a, err2 := json.Marshal(admin)
	if err == nil && err2 == nil {
		c.publish(Event{typ: typ, json: j, admin: a})
	}
}

// PublicarSolo a las sesiones de esas cuentas o llaves.
func (c *Center) PublishOnly(typ string, data any, who ...string) {
	if j, err := json.Marshal(data); err == nil && len(who) > 0 {
		c.publish(Event{typ: typ, json: j, only: who})
	}
}

// PublicarSinPared a todos menos a las paredes.
func (c *Center) PublishWithoutWall(typ string, data any) {
	if j, err := json.Marshal(data); err == nil {
		c.publish(Event{typ: typ, json: j, never: true})
	}
}

// Para dice si le toca a esa sesión: su cuenta o su llave, y si es una pared.
func (e Event) Para(who string, wall bool) bool {
	return !(wall && e.never) && (e.only == nil || slices.Contains(e.only, who))
}

func (c *Center) publish(e Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	e.n = c.n
	if e.typ != "heartbeat" {
		if c.last = append(c.last, e); len(c.last) > saved {
			c.last = append([]Event{}, c.last[1:]...)
		}
	}
	for f := range c.listeners {
		select {
		case f.c <- e:
		default:
			f.Slow = true
			c.remove(f)
		}
	}
}

// Abrir un flujo; quien es su sesión y dueno su cuenta o llave; ultimo, su Last-Event-ID; mira = alguien lo está viendo. Falso si ya hay
// demasiados: en total (los últimos, solo para un admin), de esa sesión o de esa cuenta o llave.
func (c *Center) Open(who, owner, last string, watches, admin bool) (*Stream, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	theirs, fromOwner := 0, 0
	for f := range c.listeners {
		if f.who == who {
			theirs++
		}
		if f.owner == owner {
			fromOwner++
		}
	}
	limit := maximum
	if !admin {
		limit -= forAdmin
	}
	if len(c.listeners) >= limit || theirs >= bySession || fromOwner >= byOwner {
		return nil, false
	}
	var back []Event
	f := &Stream{who: who, owner: owner, watches: watches}
	if last != "" {
		start, num, _ := strings.Cut(last, "-")
		n, err := strconv.ParseInt(num, 10, 64)
		since := c.n + 1
		if len(c.last) > 0 {
			since = c.last[0].n
		}
		if err != nil || start != c.start || n > c.n || (n < since-1 && c.n > 0) {
			f.All = true
		} else {
			for _, e := range c.last {
				if e.n > n {
					back = append(back, e)
				}
			}
		}
	}
	f.c = make(chan Event, inQueue+len(back))
	f.C = f.c
	for _, e := range back {
		f.c <- e
	}
	c.listeners[f] = struct{}{}
	if watches {
		if c.watch++; c.watch == 1 {
			c.live(true)
		}
	}
	return f, true
}

// Cerrar un flujo.
func (c *Center) Close(f *Stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(f)
}

func (c *Center) remove(f *Stream) {
	if _, there := c.listeners[f]; !there {
		return
	}
	delete(c.listeners, f)
	close(f.c)
	if f.watches {
		if c.watch--; c.watch == 0 {
			c.live(false)
		}
	}
}

// Abiertos cuenta los flujos.
func (c *Center) OpenSet() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.listeners) }

// Texto del evento en formato SSE, para una pared, un admin o los demás.
func (c *Center) Text(e Event, wall, admin bool) []byte {
	var b bytes.Buffer
	j := e.json
	switch {
	case wall && e.wall != nil:
		j = e.wall
	case admin && e.admin != nil:
		j = e.admin
	}
	fmt.Fprintf(&b, "id: %s-%d\nevent: %s\ndata: %s\n\n", c.start, e.n, e.typ, j)
	return b.Bytes()
}
