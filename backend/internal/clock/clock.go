// Package clock decides whether old data may be deleted. The server has no battery-backed clock: if it boots with the time far ahead,
// pruning by date would delete months of history. After a time jump nothing is pruned until the time is seen advancing normally for a whole day.
package clock

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	normal     = 48 * time.Hour // more than this between two looks is a jump (or the server was off)
	test       = 24 * time.Hour // how long it must be seen advancing after a jump
	continuous = 8 * time.Hour  // with no gaps longer than this
)

// Guard remembers the last good time in a file.
type Guard struct {
	rpath string
	now   func() time.Time
	mu    sync.Mutex
}

type seen struct {
	Good  time.Time `json:"good"`           // last time that was trusted
	Since time.Time `json:"since,omitzero"` // after a jump: since when it has been observed
	Last  time.Time `json:"last,omitzero"`  // and the last observation
}

// New returns a guard.
func New(rpath string, now func() time.Time) *Guard { return &Guard{rpath: rpath, now: now} }

// Trusted reports whether pruning is allowed now. It must be asked often (every hour) so it can notice a jump.
func (g *Guard) Trusted() (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var v seen
	d, err := os.ReadFile(g.rpath)
	if err == nil {
		err = json.Unmarshal(d, &v)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		v = seen{} // a damaged file gives no trust: observation starts over
	}
	t := g.now().UTC()
	good := false
	switch d := t.Sub(v.Good); {
	case !v.Good.IsZero() && d >= 0 && d <= normal:
		v, good = seen{Good: t}, true
	case v.Since.IsZero() || t.Before(v.Last) || t.Sub(v.Last) > continuous:
		v.Since, v.Last = t, t
	case t.Sub(v.Since) >= test:
		v, good = seen{Good: t}, true
	default:
		v.Last = t
	}
	return good, g.save(v)
}

func (g *Guard) save(v seen) error {
	d, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(g.rpath), 0o700); err != nil {
		return err
	}
	tmp := g.rpath + ".partial"
	if err := os.WriteFile(tmp, d, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.rpath)
}
