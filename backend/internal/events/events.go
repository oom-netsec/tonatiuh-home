// Package events is the live stream (SSE): it fans out, keeps the latest ones for resuming, and drops whoever can't keep up reading.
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
	maximum   = 48 // open streams in total
	bySession = 6
	byOwner   = 12 // per account or key: a wall key with many sessions doesn't fill them up (B10)
	forAdmin  = 6  // the last ones, only for an admin
)

// Event ready to send.
type Event struct {
	n     int64
	typ   string
	json  []byte
	wall  []byte   // what the wall gets; nil = the same
	admin []byte   // what the admin gets; nil = the same
	only  []string // to whom (account or key); nil = to everyone
	never bool     // not to the wall
}

// Center fans out to every stream.
type Center struct {
	mu        sync.Mutex
	start     string // an id from another start can't be resumed
	n         int64
	last      []Event
	listeners map[*Stream]struct{}
	watch     int
	live      func(bool)
}

// New center. live is told when someone starts or stops watching.
func New(live func(bool)) *Center {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return &Center{start: hex.EncodeToString(b), listeners: map[*Stream]struct{}{}, live: live}
}

// Stream of one browser tab.
type Stream struct {
	C       <-chan Event
	c       chan Event
	Slow    bool // its queue filled up: it was cut
	All     bool // it couldn't be resumed: everything must be requested again
	who     string
	owner   string // its account or its key
	watches bool   // counts as someone watching live (the wall doesn't: it is always on)
}

// Publish to everyone. It never waits for anyone.
func (c *Center) Publish(typ string, data any) {
	if j, err := json.Marshal(data); err == nil {
		c.publish(Event{typ: typ, json: j})
	}
}

// PublishFor everyone, but the wall gets its own.
func (c *Center) PublishFor(typ string, data, wall any) {
	j, err := json.Marshal(data)
	p, err2 := json.Marshal(wall)
	if err == nil && err2 == nil {
		c.publish(Event{typ: typ, json: j, wall: p})
	}
}

// PublishAdmin to everyone: the full version to the admin and the public one to the rest.
func (c *Center) PublishAdmin(typ string, admin, rest any) {
	j, err := json.Marshal(rest)
	a, err2 := json.Marshal(admin)
	if err == nil && err2 == nil {
		c.publish(Event{typ: typ, json: j, admin: a})
	}
}

// PublishOnly to the sessions of those accounts or keys.
func (c *Center) PublishOnly(typ string, data any, who ...string) {
	if j, err := json.Marshal(data); err == nil && len(who) > 0 {
		c.publish(Event{typ: typ, json: j, only: who})
	}
}

// PublishWithoutWall to everyone except the walls.
func (c *Center) PublishWithoutWall(typ string, data any) {
	if j, err := json.Marshal(data); err == nil {
		c.publish(Event{typ: typ, json: j, never: true})
	}
}

// Para says whether it goes to that session: its account or its key, and whether it is a wall.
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

// Open a stream; who is its session and owner its account or key; last, its Last-Event-ID; watches = someone is looking at it. False if
// there are already too many: in total (the last ones, only for an admin), of that session, or of that account or key.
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

// Close a stream.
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

// OpenSet counts the streams.
func (c *Center) OpenSet() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.listeners) }

// Text of the event in SSE format, for a wall, an admin or the rest.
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
