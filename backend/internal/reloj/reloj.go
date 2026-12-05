// Package reloj decide si se puede borrar lo viejo. El servidor no tiene reloj propio con pila: si arranca con la hora muy adelante, podar
// por fecha borraría meses de historial. Tras un salto de la hora no se poda hasta verla avanzar con normalidad un día entero.
package reloj

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	normal   = 48 * time.Hour // más que esto entre dos vistas es un salto (o el servidor estuvo apagada)
	prueba   = 24 * time.Hour // cuánto hay que verla avanzar tras un salto
	continua = 8 * time.Hour  // y sin huecos mayores que esto
)

// Guardia recuerda en un archivo la última hora buena.
type Guardia struct {
	ruta  string
	ahora func() time.Time
	mu    sync.Mutex
}

type visto struct {
	Buena  time.Time `json:"buena"`           // última hora en que se confió
	Desde  time.Time `json:"desde,omitzero"`  // tras un salto: desde cuándo se observa
	Ultima time.Time `json:"ultima,omitzero"` // y la última observación
}

// Nueva guardia.
func Nueva(ruta string, ahora func() time.Time) *Guardia { return &Guardia{ruta: ruta, ahora: ahora} }

// Confiable dice si se puede podar ahora. Hay que preguntarle seguido (cada hora) para que pueda notar un salto.
func (g *Guardia) Confiable() (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var v visto
	d, err := os.ReadFile(g.ruta)
	if err == nil {
		err = json.Unmarshal(d, &v)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		v = visto{} // un archivo dañado no da confianza: se empieza a observar
	}
	t := g.ahora().UTC()
	bien := false
	switch d := t.Sub(v.Buena); {
	case !v.Buena.IsZero() && d >= 0 && d <= normal:
		v, bien = visto{Buena: t}, true
	case v.Desde.IsZero() || t.Before(v.Ultima) || t.Sub(v.Ultima) > continua:
		v.Desde, v.Ultima = t, t
	case t.Sub(v.Desde) >= prueba:
		v, bien = visto{Buena: t}, true
	default:
		v.Ultima = t
	}
	return bien, g.guardar(v)
}

func (g *Guardia) guardar(v visto) error {
	d, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(g.ruta), 0o700); err != nil {
		return err
	}
	tmp := g.ruta + ".parcial"
	if err := os.WriteFile(tmp, d, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.ruta)
}
