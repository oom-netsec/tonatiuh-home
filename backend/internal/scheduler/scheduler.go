// Package agenda dice a qué hora le toca a un cambio programado, en la zona de la casa y con sus cambios de horario.
package scheduler

import (
	"regexp"
	"slices"
	"time"
)

// MaxDias de anticipación.
const MaxDays = 366

// Cuando le toca. Una: fecha y hora; semanal: días y hora.
type When struct {
	Type string   `json:"type"`
	Date string   `json:"date,omitempty"`
	Hour string   `json:"hour"`
	Days []string `json:"days,omitempty"`
}

// Dias de la semana, desde el domingo.
var Days = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

var hourShape = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Valido: con lo de su tipo y nada más.
func (c When) Valid() bool {
	if !hourShape.MatchString(c.Hour) {
		return false
	}
	switch c.Type {
	case "once":
		_, err := time.Parse("2006-01-02", c.Date)
		return err == nil && len(c.Days) == 0
	case "weekly":
		for i, d := range c.Days {
			if !slices.Contains(Days, d) || slices.Contains(c.Days[:i], d) {
				return false
			}
		}
		return len(c.Days) > 0 && c.Date == ""
	}
	return false
}

// Igual, sin que importe el orden de los días.
func (c When) Same(o When) bool {
	a, b := slices.Clone(c.Days), slices.Clone(o.Days)
	slices.Sort(a)
	slices.Sort(b)
	return c.Type == o.Type && c.Date == o.Date && c.Hour == o.Hour && slices.Equal(a, b)
}

// momento de esa hora ese día. Si no existe, el primero que sigue; si existe dos veces, la primera.
func moment(day time.Time, hour string, z *time.Location) time.Time {
	h, _ := time.Parse("15:04", hour)
	want := day.Format("2006-01-02") + " " + hour
	t := time.Date(day.Year(), day.Month(), day.Day(), h.Hour(), h.Minute(), 0, 0, z).Add(-4 * time.Hour) // ningún cambio de horario pasa de 3 h
	for t.In(z).Format("2006-01-02 15:04") < want {
		t = t.Add(time.Minute)
	}
	return t.UTC()
}

// Siguiente vez después de un momento; falso si ya no hay.
func (c When) Next(since time.Time, z *time.Location) (time.Time, bool) {
	if !c.Valid() {
		return time.Time{}, false
	}
	if c.Type == "once" {
		d, _ := time.Parse("2006-01-02", c.Date)
		t := moment(d, c.Hour, z)
		return t, t.After(since)
	}
	today := since.In(z)
	for i := -1; i <= 8; i++ {
		d := time.Date(today.Year(), today.Month(), today.Day()+i, 12, 0, 0, 0, time.UTC)
		if !slices.Contains(c.Days, Days[d.Weekday()]) {
			continue
		}
		if t := moment(d, c.Hour, z); t.After(since) {
			return t, true
		}
	}
	return time.Time{}, false
}

// LeToca justo en ese momento.
func (c When) Touches(t time.Time, z *time.Location) bool {
	x, there := c.Next(t.Add(-time.Second), z)
	return there && x.Equal(t)
}
