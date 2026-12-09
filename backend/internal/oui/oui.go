// Package oui dice el fabricante de una MAC con la lista del IEEE (oui.txt de ieee-data). No carga la lista en memoria: busca y recuerda.
package oui

import (
	"bufio"
	"os"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/reading"
)

const (
	maxCache    = 2048
	maxSearches = 30 // por minuto: cada una recorre oui.txt bajo candado
)

// Lista en un archivo; sin archivo no hay fabricante, nada más.
type List struct {
	rpath string
	mu    sync.Mutex
	cache map[string]string
	now   func() time.Time

	minute   time.Time
	searches int
}

// Nueva lista.
func New(rpath string) *List {
	return &List{rpath: rpath, cache: map[string]string{}, now: time.Now}
}

// Fabricante de una MAC; vacío si no se sabe o es privada.
func (l *List) Vendor(mac string) string {
	if l.rpath == "" || len(mac) < 8 || reading.PrivateMAC(mac) {
		return ""
	}
	p := strings.ToUpper(strings.ReplaceAll(mac[:8], ":", "-"))
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, there := l.cache[p]; there {
		return f
	}
	if t := l.now(); t.Sub(l.minute) >= time.Minute || t.Before(l.minute) {
		l.minute, l.searches = t, 0
	}
	if l.searches >= maxSearches { // sin recordarlo: se busca otro minuto
		return ""
	}
	l.searches++
	if len(l.cache) >= maxCache {
		clear(l.cache)
	}
	f := l.search(p)
	l.cache[p] = f
	return f
}

func (l *List) search(prefix string) string {
	a, err := os.Open(l.rpath)
	if err != nil {
		return ""
	}
	defer a.Close()
	for s := bufio.NewScanner(a); s.Scan(); {
		if t := s.Text(); strings.HasPrefix(t, prefix) {
			if _, n, there := strings.Cut(t, "(hex)"); there {
				return strings.ToValidUTF8(strings.TrimSpace(n), "")
			}
		}
	}
	return ""
}
