// Package scheduler says when a scheduled change is due, in the home's time zone and with its daylight saving changes.
package scheduler

import (
	"regexp"
	"slices"
	"time"
)

// MaxDays is how many days ahead a change can be scheduled.
const MaxDays = 366

// When it is due. Once: date and hour; weekly: days and hour.
type When struct {
	Type string   `json:"type"`
	Date string   `json:"date,omitempty"`
	Hour string   `json:"hour"`
	Days []string `json:"days,omitempty"`
}

// Days of the week, from Sunday.
var Days = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

var hourShape = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Valid: it has what its type needs and nothing else.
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

// Same: equal, regardless of the order of the days.
func (c When) Same(o When) bool {
	a, b := slices.Clone(c.Days), slices.Clone(o.Days)
	slices.Sort(a)
	slices.Sort(b)
	return c.Type == o.Type && c.Date == o.Date && c.Hour == o.Hour && slices.Equal(a, b)
}

// moment of that hour on that day. If it does not exist, the first one after it; if it exists twice, the first.
func moment(day time.Time, hour string, z *time.Location) time.Time {
	h, _ := time.Parse("15:04", hour)
	want := day.Format("2006-01-02") + " " + hour
	t := time.Date(day.Year(), day.Month(), day.Day(), h.Hour(), h.Minute(), 0, 0, z).Add(-4 * time.Hour) // no daylight saving change exceeds 3 h
	for t.In(z).Format("2006-01-02 15:04") < want {
		t = t.Add(time.Minute)
	}
	return t.UTC()
}

// Next time after a moment; false if there is none left.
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

// Touches: it is due exactly at that moment.
func (c When) Touches(t time.Time, z *time.Location) bool {
	x, there := c.Next(t.Add(-time.Second), z)
	return there && x.Equal(t)
}
