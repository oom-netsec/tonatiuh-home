// Package tareas lleva lo que el núcleo le está pidiendo a un equipo y no es una acción del switch (respaldo, lectura en vivo, luz), para que todas las
// pantallas lo vean. Solo en memoria: si el núcleo se reinicia, la tarea se cortó con él.
package tasks

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

// Clases de tarea.
const (
	Backup     = "respaldo"
	ReadConfig = "leer_config"
	Light      = "luz"
)

var lastsS = map[string]int{Backup: 30, ReadConfig: 30, Light: 10} // lo que suele tardar como mucho

// Tarea en la forma de una acción.
type Task struct {
	ID, Class, Device, Name, Phase, Step, Who, Detail string
	Before, After                                     *string
	Start                                             time.Time
	End                                               *time.Time
	LastsS                                            int
	Texts                                             texts.Texts
}

// Registro de las que corren.
type Logging struct {
	now    func() time.Time
	notify func(Task)
	mu     sync.Mutex
	active map[string]Task
}

// Nuevo registro. avisar recibe cada cambio, en orden para cada tarea.
func New(now func() time.Time, notify func(Task)) *Logging {
	return &Logging{now: now, notify: notify, active: map[string]Task{}}
}

// Actuales, de la más vieja a la más nueva.
func (r *Logging) Current() []Task {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l := make([]Task, 0, len(r.active))
	for _, t := range r.active {
		l = append(l, t)
	}
	slices.SortFunc(l, func(a, b Task) int { return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(a.ID, b.ID)) })
	return l
}

// Viva es una que corre. Nula vale y no hace nada (quien no lleva registro).
type Live struct {
	r  *Logging
	id string
}

// Empezar una. Quien la empieza la termina siempre (defer).
func (r *Logging) Start(t Task) *Live {
	if r == nil {
		return nil
	}
	t.ID, t.Phase, t.Start, t.LastsS = ids.New(), orders.InProgress, r.now().UTC(), lastsS[t.Class]
	r.set(t)
	return &Live{r, t.ID}
}

func (r *Logging) set(t Task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.active[t.ID] = t
	r.notify(t)
}

// Paso en que va.
func (v *Live) Step(p string) {
	if v == nil {
		return
	}
	v.r.mu.Lock()
	defer v.r.mu.Unlock()
	t, there := v.r.active[v.id]
	if !there || t.Step == p {
		return
	}
	t.Step = p
	v.r.active[v.id] = t
	v.r.notify(t)
}

// Seguro, diferido justo tras empezar: si algo la interrumpe (un pánico), no se queda «en curso».
func (v *Live) Safe() { v.Finish(errors.New("se interrumpió"), "", texts.Text{}) }

// Terminar bien, con lo que quedó, o mal, con su error. Solo la primera vez cuenta.
func (v *Live) Finish(err error, detail string, tt texts.Text) {
	if v == nil {
		return
	}
	v.r.mu.Lock()
	defer v.r.mu.Unlock()
	t, there := v.r.active[v.id]
	if !there {
		return
	}
	delete(v.r.active, v.id)
	end := v.r.now().UTC()
	t.End, t.Step, t.Phase = &end, "", orders.Done
	if err != nil {
		t.Phase, detail, tt = orders.Failed, "Error interno", texts.T("error.peticion.interno") // el detalle de lo inesperado va al log, no a una pantalla
		if f := fault.De(err); f != nil {
			f = f.Public() // lo ven todas las pantallas
			detail, tt = f.Message, *f.Text
		}
	}
	t.Detail = detail
	t.Texts = t.Texts.With("detalle", tt)
	v.r.notify(t)
}
