// Package tasks tracks what the core is asking of a device that is not a switch action (backup, live read, light), so every screen
// sees it. In memory only: if the core restarts, the task was cut off with it.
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

// Task classes.
const (
	Backup     = "backup"
	ReadConfig = "read_config"
	Light      = "light"
)

var lastsS = map[string]int{Backup: 30, ReadConfig: 30, Light: 10} // how long it usually takes at most

// Task has the shape of an action.
type Task struct {
	ID, Class, Device, Name, Phase, Step, Who, Detail string
	Before, After                                     *string
	Start                                             time.Time
	End                                               *time.Time
	LastsS                                            int
	Texts                                             texts.Texts
}

// Logging is the register of the running ones.
type Logging struct {
	now    func() time.Time
	notify func(Task)
	mu     sync.Mutex
	active map[string]Task
}

// New returns a register. notify receives each change, in order for each task.
func New(now func() time.Time, notify func(Task)) *Logging {
	return &Logging{now: now, notify: notify, active: map[string]Task{}}
}

// Current returns the running ones, oldest first.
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

// Live is a running one. A nil one is valid and does nothing (for whoever keeps no register).
type Live struct {
	r  *Logging
	id string
}

// Start starts one. Whoever starts it always finishes it (defer).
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

// Step sets the step it is at.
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

// Safe, deferred right after Start: if something interrupts it (a panic), it does not stay «in progress».
func (v *Live) Safe() { v.Finish(errors.New("interrupted"), "", texts.Text{}) }

// Finish ends it well, with what was left, or badly, with its error. Only the first call counts.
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
		t.Phase, detail, tt = orders.Failed, "Internal error", texts.T("error.request.internal") // the detail of the unexpected goes to the log, not to a screen
		if f := fault.From(err); f != nil {
			f = f.Public() // every screen sees it
			detail, tt = f.Message, *f.Text
		}
	}
	t.Detail = detail
	t.Texts = t.Texts.Con("detail", tt)
	v.r.notify(t)
}
