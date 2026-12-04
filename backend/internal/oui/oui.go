// Package oui dice el fabricante de una MAC con la lista del IEEE (oui.txt de ieee-data). No carga la lista en memoria: busca y recuerda.
package oui

import (
	"bufio"
	"os"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const (
	maxCache     = 2048
	maxBusquedas = 30 // por minuto: cada una recorre oui.txt bajo candado
)

// Lista en un archivo; sin archivo no hay fabricante, nada más.
type Lista struct {
	ruta  string
	mu    sync.Mutex
	cache map[string]string
	ahora func() time.Time

	minuto    time.Time
	busquedas int
}

// Nueva lista.
func Nueva(ruta string) *Lista {
	return &Lista{ruta: ruta, cache: map[string]string{}, ahora: time.Now}
}

// Fabricante de una MAC; vacío si no se sabe o es privada.
func (l *Lista) Fabricante(mac string) string {
	if l.ruta == "" || len(mac) < 8 || lectura.MACPrivada(mac) {
		return ""
	}
	p := strings.ToUpper(strings.ReplaceAll(mac[:8], ":", "-"))
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, hay := l.cache[p]; hay {
		return f
	}
	if t := l.ahora(); t.Sub(l.minuto) >= time.Minute || t.Before(l.minuto) {
		l.minuto, l.busquedas = t, 0
	}
	if l.busquedas >= maxBusquedas { // sin recordarlo: se busca otro minuto
		return ""
	}
	l.busquedas++
	if len(l.cache) >= maxCache {
		clear(l.cache)
	}
	f := l.buscar(p)
	l.cache[p] = f
	return f
}

func (l *Lista) buscar(prefijo string) string {
	a, err := os.Open(l.ruta)
	if err != nil {
		return ""
	}
	defer a.Close()
	for s := bufio.NewScanner(a); s.Scan(); {
		if t := s.Text(); strings.HasPrefix(t, prefijo) {
			if _, n, hay := strings.Cut(t, "(hex)"); hay {
				return strings.ToValidUTF8(strings.TrimSpace(n), "")
			}
		}
	}
	return ""
}
