// Package reloj decide si se puede borrar lo viejo. El servidor no tiene reloj propio con pila: si arranca con la hora muy adelante, podar
// por fecha borraría meses de historial. Tras un salto de la hora no se poda hasta verla avanzar con normalidad un día entero.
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
	normal     = 48 * time.Hour // más que esto entre dos vistas es un salto (o el servidor estuvo apagada)
	test       = 24 * time.Hour // cuánto hay que verla avanzar tras un salto
	continuous = 8 * time.Hour  // y sin huecos mayores que esto
)

// Guardia recuerda en un archivo la última hora buena.
type Guard struct {
	rpath string
	now   func() time.Time
	mu    sync.Mutex
}

type seen struct {
	Good  time.Time `json:"buena"`           // última hora en que se confió
	Since time.Time `json:"desde,omitzero"`  // tras un salto: desde cuándo se observa
	Last  time.Time `json:"ultima,omitzero"` // y la última observación
}

// Nueva guardia.
func New(rpath string, now func() time.Time) *Guard { return &Guard{rpath: rpath, now: now} }

// Confiable dice si se puede podar ahora. Hay que preguntarle seguido (cada hora) para que pueda notar un salto.
func (g *Guard) Trusted() (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var v seen
	d, err := os.ReadFile(g.rpath)
	if err == nil {
		err = json.Unmarshal(d, &v)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		v = seen{} // un archivo dañado no da confianza: se empieza a observar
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
	tmp := g.rpath + ".parcial"
	if err := os.WriteFile(tmp, d, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.rpath)
}
