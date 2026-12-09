// Package versiones recuerda qué software dijo tener cada equipo y cuándo se vio otro. Nada de aquí se escribe a mano, y quién lo cambió no se sabe.
package versions

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	keyName    = "version " // en ajustes, con el id del equipo
	maxChanges = 100        // por equipo
	maxByDay   = 6          // por equipo: una que va y viene no llena la historia
	margin     = 2 * time.Minute
	everyKeeps = time.Hour // la hora de la última lectura; un cambio se guarda al momento
)

// Campos de los que se lleva historia.
var Fields = []string{"so", "version", "serie", "modelo"}

// Dato visto: qué y la última vez.
type Datum struct {
	Value string    `json:"valor"`
	Last  time.Time `json:"ultima"`
}

// Cambio visto entre dos lecturas.
type Change struct {
	ID     string    `json:"id"`
	Device string    `json:"-"`
	Field  string    `json:"campo"`
	Before string    `json:"antes"`
	After  string    `json:"despues"`
	When   time.Time `json:"cuando"` // la última vez que se vio lo de antes
	Until  time.Time `json:"hasta"`  // la primera que se vio lo nuevo
	Source string    `json:"fuente"`
}

// Leido de un equipo. Ahora: lo que dijo la última vez (lo que no dijo, falta). Sabido: lo último que sí dijo de cada campo.
type Read struct {
	Now     map[string]string `json:"ahora"`
	Known   map[string]Datum  `json:"sabido"`
	Source  string            `json:"fuente"`
	First   time.Time         `json:"primera"`
	Last    time.Time         `json:"ultima"`
	Changes []Change          `json:"cambios"` // del más nuevo

	saved time.Time
}

// Servicio de versiones.
type Service struct {
	b   *db.Base
	now func() time.Time
	log *slog.Logger

	Match  func(reading.Version) (device string, there bool) // de qué equipo es; con ninguno o con varios, de nadie
	Name   func(device string) (name, timeline string)
	Change func(device string)

	mu sync.Mutex
	m  map[string]*Read
}

// Nuevo servicio, con lo guardado.
func New(ctx context.Context, b *db.Base, now func() time.Time, log *slog.Logger) (*Service, error) {
	s := &Service{b: b, now: now, log: log, m: map[string]*Read{}, Match: func(reading.Version) (string, bool) { return "", false }, Name: func(string) (string, string) { return "", "" }, Change: func(string) {}}
	f, err := b.Reads().QueryContext(ctx, "SELECT clave, valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(keyName), keyName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		x := &Read{}
		if err := json.Unmarshal([]byte(v), x); err != nil || x.Known == nil { // uno dañado empieza de nuevo
			log.Error("versión que no se entiende", "error", err)
			continue
		}
		x.saved = x.Last
		s.m[strings.TrimPrefix(k, keyName)] = x
	}
	return s, f.Err()
}

func data(v reading.Version) map[string]string {
	m := map[string]string{}
	for k, x := range map[string]string{"so": v.OS, "version": v.Version, "serie": v.Serial, "modelo": v.Model} {
		if x = reading.FromDevice(x); x != "" {
			m[k] = x
		}
	}
	return m
}

// Recibir lo que dijeron los equipos. Lo que no casa con uno solo no se atribuye a nadie.
func (s *Service) Receive(ctx context.Context, l []reading.Version) {
	for _, v := range l {
		d := data(v)
		if len(d) == 0 || v.Read.IsZero() || !slices.Contains([]string{reading.BySNMP, reading.ByRESTCONF, reading.FromSystem, reading.ByIPP, reading.ByONVIF, reading.ByAgent}, v.Source) {
			continue
		}
		e, there := s.Match(v)
		if v.Source == reading.ByAgent { // el equipo es el de su credencial, no el de una IP
			e, there = v.Device, v.Device != ""
		}
		if !there {
			continue
		}
		if change, err := s.record(ctx, e, v, d); err != nil {
			s.log.Error("versión sin guardar", "equipo", e, "error", err)
		} else if change {
			s.Change(e)
		}
	}
}

func (s *Service) record(ctx context.Context, device string, v reading.Version, d map[string]string) (change bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := v.Read.UTC()
	before := s.m[device]
	if t.After(s.now().Add(margin)) { // del futuro: su hora no es de fiar
		return false, nil
	}
	ahead := before != nil && before.Last.After(s.now().Add(margin)) // la hora estuvo adelantada y ya se corrigió
	if before != nil && !ahead && !t.After(before.Last) {            // la misma lectura otra vez, o una vieja
		return false, nil
	}
	n := &Read{Now: d, Known: map[string]Datum{}, Source: v.Source, First: t, Last: t}
	if before != nil {
		n.First, n.saved = before.First, before.saved
		if ahead {
			n.First, n.saved = t, time.Time{}
		}
		maps.Copy(n.Known, before.Known)
		n.Changes = slices.Clone(before.Changes)
		for _, k := range Fields {
			x, there := before.Known[k]
			if and := d[k]; there && and != "" && and != x.Value && inADay(n.Changes, t) < maxByDay {
				if x.Last.After(t) { // lo de antes se vio con la hora adelantada
					x.Last = t
				}
				n.Changes = slices.Insert(n.Changes, 0, Change{ID: ids.New(), Field: k, Before: x.Value, After: and, When: x.Last, Until: t, Source: v.Source})
				n.First, change = t, true
			}
		}
		n.Changes = n.Changes[:min(len(n.Changes), maxChanges)]
	}
	other := before == nil || !maps.Equal(before.Now, d)
	for k, and := range d {
		n.Known[k] = Datum{and, t}
	}
	if other || t.Sub(n.saved) >= everyKeeps {
		n.saved = t
		j, err := json.Marshal(n)
		if err != nil {
			return false, err
		}
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", keyName+device, string(j))
			return err
		}); err != nil {
			return false, err // sin guardar no se da por visto: se intenta con la siguiente
		}
	}
	s.m[device] = n
	return change || before == nil, nil
}

func inADay(l []Change, t time.Time) (n int) {
	for _, c := range l {
		if t.Sub(c.Until) < 24*time.Hour {
			n++
		}
	}
	return n
}

// De un equipo lo que se sabe; nulo si nada.
func (s *Service) De(device string) *Read {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[device] // no se modifica: cada lectura hace uno nuevo
}

var said = map[string][2]string{"so": {"Se vio otro sistema en ", "linea.version.so"}, "version": {"Se vio otra versión en ", "linea.version.version"}, "serie": {"Se vio otra serie en ", "linea.version.serie"}, "modelo": {"Se vio otro modelo en ", "linea.version.modelo"}}

// Entre dos momentos, para la línea de tiempo. Sin autor.
func (s *Service) Between(since, until time.Time) (l []timeline.Change) {
	s.mu.Lock()
	m := maps.Clone(s.m)
	s.mu.Unlock()
	for e, x := range m {
		name, device := s.Name(e)
		if name == "" { // ya no está
			continue
		}
		for _, c := range x.Changes {
			if c.Until.Before(since) || c.Until.After(until) {
				continue
			}
			h := c.Until
			l = append(l, timeline.Change{ID: "v-" + c.ID, Device: device, DeviceID: e, Lane: "otros", Type: "version", When: c.When, Until: &h, What: said[c.Field][0] + name + ": " + c.Before + " → " + c.After,
				T: texts.T(said[c.Field][1], "equipo", name, "antes", c.Before, "despues", c.After), Origins: []timeline.Origin{{Type: "version", Ref: c.ID, When: c.Until}},
				Unknown: []timeline.Unknown{{Field: "quien", Reason: "Se leyó del equipo, y él no dice quién lo cambió", T: texts.T("linea.motivo.version")}}})
		}
	}
	return l
}
