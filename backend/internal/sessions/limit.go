package sessions

import (
	"slices"
	"sync"
	"time"
)

// bound counts failures per key within a window. Bounded: when full, expired entries are evicted first.
type bound struct {
	mu       sync.Mutex
	max      int
	window   time.Duration
	accounts map[string]account
	now      func() time.Time
}

type account struct {
	n     int
	until time.Time
}

const maxKeys = 4096

func newLimit(max int, window time.Duration, now func() time.Time) *bound {
	return &bound{max: max, window: window, accounts: map[string]account{}, now: now}
}

// take reserves an attempt before spending the computation: simultaneous requests do not slip past the maximum.
func (l *bound) take(keyName string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	c, there := l.accounts[keyName]
	if !there || !t.Before(c.until) {
		c = account{until: t.Add(l.window)}
	}
	if c.n >= l.max {
		return false
	}
	c.n++
	if len(l.accounts) >= maxKeys && !there {
		l.evict(t)
	}
	l.accounts[keyName] = c
	return true
}

// evict makes room: the expired entries; if that is not enough, an eighth, starting with whoever is not blocked and the oldest.
// It never empties everything: filling the counters does not pardon whoever was already blocked.
func (l *bound) evict(t time.Time) {
	keys := make([]string, 0, len(l.accounts))
	for k, v := range l.accounts {
		if !t.Before(v.until) {
			delete(l.accounts, k)
		} else {
			keys = append(keys, k)
		}
	}
	if len(l.accounts) < maxKeys {
		return
	}
	slices.SortFunc(keys, func(a, b string) int {
		x, y := l.accounts[a], l.accounts[b]
		if bx, by := x.n >= l.max, y.n >= l.max; bx != by {
			if by {
				return -1
			}
			return 1
		}
		return x.until.Compare(y.until)
	})
	for _, k := range keys[:maxKeys/8] {
		delete(l.accounts, k)
	}
}

// ret returns an attempt that was not a failure.
// full reports that no other fits, without reserving anything.
func (l *bound) full(keyName string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, there := l.accounts[keyName]
	return there && l.now().Before(c.until) && c.n >= l.max
}

func (l *bound) ret(keyName string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, there := l.accounts[keyName]; there && c.n > 0 {
		c.n--
		l.accounts[keyName] = c
	}
}

func (l *bound) forget(keyName string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.accounts, keyName)
}
