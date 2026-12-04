// Package tareas lleva lo que el núcleo le está pidiendo a un equipo y no es una acción del switch (respaldo, lectura en vivo, luz), para que todas las
// pantallas lo vean. Solo en memoria: si el núcleo se reinicia, la tarea se cortó con él.
package tareas

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

// Clases de tarea.
const (
	Respaldo   = "respaldo"
	LeerConfig = "leer_config"
	Luz        = "luz"
)

var duraS = map[string]int{Respaldo: 30, LeerConfig: 30, Luz: 10} // lo que suele tardar como mucho

// Tarea en la forma de una acción.
type Tarea struct {
	ID, Clase, Equipo, Nombre, Fase, Paso, Quien, Detalle string
	Antes, Despues                                        *string
	Inicio                                                time.Time
	Fin                                                   *time.Time
	DuraS                                                 int
	Textos                                                textos.Textos
}

// Registro de las que corren.
type Registro struct {
	ahora  func() time.Time
	avisar func(Tarea)
	mu     sync.Mutex
	vivas  map[string]Tarea
}

// Nuevo registro. avisar recibe cada cambio, en orden para cada tarea.
func Nuevo(ahora func() time.Time, avisar func(Tarea)) *Registro {
	return &Registro{ahora: ahora, avisar: avisar, vivas: map[string]Tarea{}}
}

// Actuales, de la más vieja a la más nueva.
func (r *Registro) Actuales() []Tarea {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l := make([]Tarea, 0, len(r.vivas))
	for _, t := range r.vivas {
		l = append(l, t)
	}
	slices.SortFunc(l, func(a, b Tarea) int { return cmp.Or(a.Inicio.Compare(b.Inicio), cmp.Compare(a.ID, b.ID)) })
	return l
}

// Viva es una que corre. Nula vale y no hace nada (quien no lleva registro).
type Viva struct {
	r  *Registro
	id string
}

// Empezar una. Quien la empieza la termina siempre (defer).
func (r *Registro) Empezar(t Tarea) *Viva {
	if r == nil {
		return nil
	}
	t.ID, t.Fase, t.Inicio, t.DuraS = ids.Nuevo(), ordenes.EnCurso, r.ahora().UTC(), duraS[t.Clase]
	r.poner(t)
	return &Viva{r, t.ID}
}

func (r *Registro) poner(t Tarea) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vivas[t.ID] = t
	r.avisar(t)
}

// Paso en que va.
func (v *Viva) Paso(p string) {
	if v == nil {
		return
	}
	v.r.mu.Lock()
	defer v.r.mu.Unlock()
	t, hay := v.r.vivas[v.id]
	if !hay || t.Paso == p {
		return
	}
	t.Paso = p
	v.r.vivas[v.id] = t
	v.r.avisar(t)
}

// Seguro, diferido justo tras empezar: si algo la interrumpe (un pánico), no se queda «en curso».
func (v *Viva) Seguro() { v.Terminar(errors.New("se interrumpió"), "", textos.Texto{}) }

// Terminar bien, con lo que quedó, o mal, con su error. Solo la primera vez cuenta.
func (v *Viva) Terminar(err error, detalle string, tt textos.Texto) {
	if v == nil {
		return
	}
	v.r.mu.Lock()
	defer v.r.mu.Unlock()
	t, hay := v.r.vivas[v.id]
	if !hay {
		return
	}
	delete(v.r.vivas, v.id)
	fin := v.r.ahora().UTC()
	t.Fin, t.Paso, t.Fase = &fin, "", ordenes.Hecha
	if err != nil {
		t.Fase, detalle, tt = ordenes.Fallo, "Error interno", textos.T("error.peticion.interno") // el detalle de lo inesperado va al log, no a una pantalla
		if f := fallo.De(err); f != nil {
			f = f.Publico() // lo ven todas las pantallas
			detalle, tt = f.Mensaje, *f.Texto
		}
	}
	t.Detalle = detalle
	t.Textos = t.Textos.Con("detalle", tt)
	v.r.avisar(t)
}
