// Package versions remembers what software each device said it had and when a different one was seen. Nothing here is written by hand,
// and who changed it is not known.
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
	keyName    = "version " // in settings, with the device id
	maxChanges = 100        // per device
	maxByDay   = 6          // per device: one that comes and goes does not fill the history
	margin     = 2 * time.Minute
	everyKeeps = time.Hour // the time of the last reading; a change is saved at once
)

// Fields whose history is kept.
var Fields = []string{"os", "version", "serial", "model"}

// Datum is a seen value: what, and the last time.
type Datum struct {
	Value string    `json:"value"`
	Last  time.Time `json:"last"`
}

// Change is a change seen between two readings.
type Change struct {
	ID     string    `json:"id"`
	Device string    `json:"-"`
	Field  string    `json:"field"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	When   time.Time `json:"when"`  // the last time the old value was seen
	Until  time.Time `json:"until"` // the first time the new value was seen
	Source string    `json:"source"`
}

// Read is what was read from a device. Now: what it said the last time (what it did not say is missing). Known: the last thing it did say
// for each field.
type Read struct {
	Now     map[string]string `json:"now"`
	Known   map[string]Datum  `json:"known"`
	Source  string            `json:"source"`
	First   time.Time         `json:"first"`
	Last    time.Time         `json:"last"`
	Changes []Change          `json:"changes"` // newest first

	saved time.Time
}

// Service is the versions service.
type Service struct {
	b   *db.Base
	now func() time.Time
	log *slog.Logger

	Match  func(reading.Version) (device string, there bool) // which device it belongs to; with none or several, nobody's
	Name   func(device string) (name, timeline string)
	Change func(device string)

	mu sync.Mutex
	m  map[string]*Read
}

// New returns a service, with what was stored.
func New(ctx context.Context, b *db.Base, now func() time.Time, log *slog.Logger) (*Service, error) {
	s := &Service{b: b, now: now, log: log, m: map[string]*Read{}, Match: func(reading.Version) (string, bool) { return "", false }, Name: func(string) (string, string) { return "", "" }, Change: func(string) {}}
	f, err := b.Reads().QueryContext(ctx, "SELECT key, value FROM settings WHERE substr(key, 1, ?) = ?", len(keyName), keyName)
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
		if err := json.Unmarshal([]byte(v), x); err != nil || x.Known == nil { // a damaged one starts over
			log.Error("unreadable version", "error", err)
			continue
		}
		x.saved = x.Last
		s.m[strings.TrimPrefix(k, keyName)] = x
	}
	return s, f.Err()
}

func data(v reading.Version) map[string]string {
	m := map[string]string{}
	for k, x := range map[string]string{"os": v.SO, "version": v.Version, "serial": v.Serial, "model": v.Model} {
		if x = reading.FromDevice(x); x != "" {
			m[k] = x
		}
	}
	return m
}

// Receive takes what the devices said. What does not match exactly one is attributed to nobody.
func (s *Service) Receive(ctx context.Context, l []reading.Version) {
	for _, v := range l {
		d := data(v)
		if len(d) == 0 || v.Read.IsZero() || !slices.Contains([]string{reading.BySNMP, reading.ByRESTCONF, reading.FromSystem, reading.ByIPP, reading.ByONVIF, reading.ByAgent}, v.Source) {
			continue
		}
		e, there := s.Match(v)
		if v.Source == reading.ByAgent { // the device is the one of its credential, not of an IP
			e, there = v.Device, v.Device != ""
		}
		if !there {
			continue
		}
		if change, err := s.record(ctx, e, v, d); err != nil {
			s.log.Error("version not saved", "device", e, "error", err)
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
	if t.After(s.now().Add(margin)) { // from the future: its time is not trustworthy
		return false, nil
	}
	ahead := before != nil && before.Last.After(s.now().Add(margin)) // the time was ahead and has been corrected
	if before != nil && !ahead && !t.After(before.Last) {            // the same reading again, or an old one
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
			if y := d[k]; there && y != "" && y != x.Value && inADay(n.Changes, t) < maxByDay {
				if x.Last.After(t) { // the old value was seen with the time ahead
					x.Last = t
				}
				n.Changes = slices.Insert(n.Changes, 0, Change{ID: ids.New(), Field: k, Before: x.Value, After: y, When: x.Last, Until: t, Source: v.Source})
				n.First, change = t, true
			}
		}
		n.Changes = n.Changes[:min(len(n.Changes), maxChanges)]
	}
	other := before == nil || !maps.Equal(before.Now, d)
	for k, y := range d {
		n.Known[k] = Datum{y, t}
	}
	if other || t.Sub(n.saved) >= everyKeeps {
		n.saved = t
		j, err := json.Marshal(n)
		if err != nil {
			return false, err
		}
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName+device, string(j))
			return err
		}); err != nil {
			return false, err // not saved, not taken as seen: the next one tries again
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

// From returns what is known of a device; nil if nothing.
func (s *Service) From(device string) *Read {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[device] // not modified: each reading makes a new one
}

var said = map[string][2]string{"os": {"A different system was seen on ", "timeline.version.os"}, "version": {"A different version was seen on ", "timeline.version.version"}, "serial": {"A different serial number was seen on ", "timeline.version.serial"}, "model": {"A different model was seen on ", "timeline.version.model"}}

// Between returns the changes between two moments, for the timeline. Without an author.
func (s *Service) Between(since, until time.Time) (l []timeline.Change) {
	s.mu.Lock()
	m := maps.Clone(s.m)
	s.mu.Unlock()
	for e, x := range m {
		name, device := s.Name(e)
		if name == "" { // no longer there
			continue
		}
		for _, c := range x.Changes {
			if c.Until.Before(since) || c.Until.After(until) {
				continue
			}
			h := c.Until
			l = append(l, timeline.Change{ID: "v-" + c.ID, Device: device, DeviceID: e, Lane: "others", Type: "version", When: c.When, Until: &h, What: said[c.Field][0] + name + ": " + c.Before + " → " + c.After,
				T: texts.T(said[c.Field][1], "device", name, "before", c.Before, "after", c.After), Origins: []timeline.Origin{{Type: "version", Ref: c.ID, When: c.Until}},
				Unknown: []timeline.Unknown{{Field: "who", Reason: "It was read from the device, which does not say who changed it", T: texts.T("timeline.reason.version")}}})
		}
	}
	return l
}
