package sesiones

import (
	"slices"
	"sync"
	"time"
)

// limite cuenta fallos por clave en una ventana. Acotado: al llenarse se desaloja primero lo vencido.
type limite struct {
	mu      sync.Mutex
	max     int
	ventana time.Duration
	cuentas map[string]cuenta
	ahora   func() time.Time
}

type cuenta struct {
	n     int
	hasta time.Time
}

const clavesMax = 4096

func nuevoLimite(max int, ventana time.Duration, ahora func() time.Time) *limite {
	return &limite{max: max, ventana: ventana, cuentas: map[string]cuenta{}, ahora: ahora}
}

// tomar aparta un intento antes de gastar el cálculo: peticiones simultáneas no se cuelan por encima del máximo.
func (l *limite) tomar(clave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.ahora()
	c, hay := l.cuentas[clave]
	if !hay || !t.Before(c.hasta) {
		c = cuenta{hasta: t.Add(l.ventana)}
	}
	if c.n >= l.max {
		return false
	}
	c.n++
	if len(l.cuentas) >= clavesMax && !hay {
		l.desalojar(t)
	}
	l.cuentas[clave] = c
	return true
}

// desalojar hace sitio: lo vencido; si no alcanza, una octava parte, empezando por quien no está bloqueado y lo más viejo.
// Nunca se vacía todo: llenar los contadores no perdona a quien ya estaba bloqueado.
func (l *limite) desalojar(t time.Time) {
	claves := make([]string, 0, len(l.cuentas))
	for k, v := range l.cuentas {
		if !t.Before(v.hasta) {
			delete(l.cuentas, k)
		} else {
			claves = append(claves, k)
		}
	}
	if len(l.cuentas) < clavesMax {
		return
	}
	slices.SortFunc(claves, func(a, b string) int {
		x, y := l.cuentas[a], l.cuentas[b]
		if bx, by := x.n >= l.max, y.n >= l.max; bx != by {
			if by {
				return -1
			}
			return 1
		}
		return x.hasta.Compare(y.hasta)
	})
	for _, k := range claves[:clavesMax/8] {
		delete(l.cuentas, k)
	}
}

// devolver regresa un intento que no fue fallo.
// lleno: ya no cabe otro, sin apartar nada.
func (l *limite) lleno(clave string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, hay := l.cuentas[clave]
	return hay && l.ahora().Before(c.hasta) && c.n >= l.max
}

func (l *limite) devolver(clave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if c, hay := l.cuentas[clave]; hay && c.n > 0 {
		c.n--
		l.cuentas[clave] = c
	}
}

func (l *limite) olvidar(clave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.cuentas, clave)
}
