package versions

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts/catalog"
)

func init() { catalog.Watch() }

const ap, sw = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-000000000002"

type bench struct {
	t       *testing.T
	op      *db.Base
	s       *Service
	now     time.Time
	notices []string
}

func newer(t *testing.T) *bench {
	t.Helper()
	b := &bench{t: t, now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	var err error
	if b.op, err = db.Open(t.Context(), filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.op.Close() })
	b.restarts()
	return b
}

func (b *bench) restarts() {
	b.t.Helper()
	s, err := New(b.t.Context(), b.op, func() time.Time { return b.now }, slog.New(slog.DiscardHandler))
	if err != nil {
		b.t.Fatal(err)
	}
	s.Match = func(v reading.Version) (string, bool) {
		e, there := map[string]string{"192.0.2.4": ap, "192.0.2.2": sw, "": sw}[v.IP]
		return e, there
	}
	s.Name = func(e string) (string, string) {
		if e == ap {
			return "AP Norte", "other"
		}
		return "Switch", "switch"
	}
	s.Change = func(e string) { b.notices = append(b.notices, e) }
	b.s = s
}

func (b *bench) reads(v reading.Version) *Read {
	v.IP, v.Source = "192.0.2.4", "restconf"
	if v.Read.IsZero() {
		v.Read = b.now
	}
	b.s.Receive(b.t.Context(), []reading.Version{v})
	return b.s.From(ap)
}

func TestHistory(t *testing.T) {
	b := newer(t)
	x := b.reads(reading.Version{Version: "17.15.5", Serial: "EJ1"})
	t0 := b.now
	if x == nil || len(x.Changes) != 0 || !x.First.Equal(t0) || len(b.notices) != 1 {
		t.Fatalf("the first time is not a change: %+v %v", x, b.notices)
	}
	b.now = b.now.Add(6 * time.Hour)
	if x = b.reads(reading.Version{Version: "17.15.5", Serial: "EJ1"}); len(x.Changes) != 0 || !x.Last.Equal(b.now) || !x.First.Equal(t0) || len(b.notices) != 1 {
		t.Fatalf("%+v", x)
	}
	seen := b.now
	b.now = b.now.Add(6 * time.Hour) // it stopped saying it: not a change
	if x = b.reads(reading.Version{Serial: "EJ1"}); len(x.Changes) != 0 || x.Now["version"] != "" {
		t.Fatalf("%+v", x)
	}
	b.restarts() // what is known survives
	b.now = b.now.Add(6 * time.Hour)
	x = b.reads(reading.Version{Version: "17.15.6", Serial: "EJ1", SO: "IOS XE"})
	if len(x.Changes) != 1 || x.Changes[0].Before != "17.15.5" || x.Changes[0].After != "17.15.6" || x.Changes[0].Field != "version" || !x.Changes[0].When.Equal(seen) || !x.Changes[0].Until.Equal(b.now) || !x.First.Equal(b.now) {
		t.Fatalf("%+v", x)
	}
	if len(b.notices) != 2 || b.notices[1] != ap {
		t.Error(b.notices)
	}
	b.restarts()
	if y := b.s.From(ap); len(y.Changes) != 1 || y.Changes[0].ID != x.Changes[0].ID {
		t.Fatalf("%+v", y)
	}
	l := b.s.Between(b.now.Add(-time.Minute), b.now.Add(time.Minute))
	if len(l) != 1 || l[0].Who != nil || l[0].Type != "version" || l[0].Lane != "others" || l[0].DeviceID != ap || l[0].Device != "other" || l[0].Unknown[0].Field != "who" || l[0].What != "A different version was seen on AP Norte: 17.15.5 → 17.15.6" {
		t.Errorf("%+v", l)
	}
	if l := b.s.Between(b.now.Add(time.Minute), b.now.Add(time.Hour)); len(l) != 0 {
		t.Error(l)
	}
	b.s.Name = func(string) (string, string) { return "", "" }
	if l := b.s.Between(b.now.Add(-time.Minute), b.now.Add(time.Minute)); len(l) != 0 {
		t.Error("from a device that is no longer there", l)
	}
}

func TestNotAttributes(t *testing.T) {
	b := newer(t)
	b.s.Receive(t.Context(), []reading.Version{
		{IP: "192.0.2.99", Version: "1", Source: "snmp", Read: b.now},
		{IP: "192.0.2.4", Version: "1", Source: "inventada", Read: b.now},
		{IP: "192.0.2.4", Version: "1", Source: "snmp"},
		{IP: "192.0.2.4", Version: "con\x00control", Serial: strings.Repeat("x", 121), Source: "snmp", Read: b.now},
		{IP: "192.0.2.4", Source: "snmp", Read: b.now},
		{IP: "192.0.2.4", Version: "1", Source: "snmp", Read: b.now.Add(time.Hour)},
	})
	if x := b.s.From(ap); x != nil {
		t.Errorf("%+v", x)
	}
	b.s.Receive(t.Context(), []reading.Version{{Version: "6.6", Source: "system", Read: b.now}})
	if x := b.s.From(sw); x == nil || x.Source != "system" {
		t.Errorf("%+v", x)
	}
}

func TestOldAndHour(t *testing.T) {
	b := newer(t)
	b.reads(reading.Version{Version: "2"})
	if x := b.reads(reading.Version{Version: "1", Read: b.now.Add(-time.Hour)}); x.Now["version"] != "2" || len(x.Changes) != 0 {
		t.Fatalf("an old reading changes nothing: %+v", x)
	}
	if x := b.reads(reading.Version{Version: "1"}); len(x.Changes) != 0 {
		t.Fatalf("nor the same one: %+v", x)
	}
	b.now = b.now.AddDate(3, 0, 0) // the time jumped years ahead…
	b.reads(reading.Version{Version: "2"})
	b.now = b.now.AddDate(-3, 0, 1) // …and was corrected
	x := b.reads(reading.Version{Version: "3"})
	if x.Now["version"] != "3" || !x.Last.Equal(b.now) || len(x.Changes) != 1 || x.Changes[0].When.After(x.Changes[0].Until) {
		t.Fatalf("%+v", x)
	}
	b.restarts()
	if y := b.s.From(ap); !y.Last.Equal(b.now) {
		t.Errorf("%+v", y)
	}
}

// The SD card does not wear out: without changes it is saved at most every hour.
func TestFewWrites(t *testing.T) {
	b := newer(t)
	reads := func() (v string) {
		if err := b.op.Reads().QueryRowContext(t.Context(), "SELECT value FROM settings WHERE key = ?", keyName+ap).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	b.reads(reading.Version{Version: "1"})
	before := reads()
	for range 11 {
		b.now = b.now.Add(5 * time.Minute)
		b.reads(reading.Version{Version: "1"})
	}
	if reads() != before {
		t.Error("wrote")
	}
	if !b.s.From(ap).Last.Equal(b.now) {
		t.Error("in memory it is known")
	}
	b.now = b.now.Add(5 * time.Minute)
	b.reads(reading.Version{Version: "1"})
	if reads() == before {
		t.Error("an hour has passed")
	}
	for i := range maxChanges + 20 {
		b.now = b.now.Add(5 * time.Hour) // without reaching the daily limit
		b.reads(reading.Version{Version: strings.Repeat("x", 1+i%2)})
	}
	if x := b.s.From(ap); len(x.Changes) != maxChanges || !x.Changes[0].Until.Equal(b.now) {
		t.Error(len(x.Changes))
	}
}

func TestDamaged(t *testing.T) {
	b := newer(t)
	if err := b.op.Tx(t.Context(), func(tx db.Querier) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO settings VALUES (?, '{')", keyName+ap)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.restarts()
	if x := b.reads(reading.Version{Version: "1"}); x == nil || len(x.Changes) != 0 {
		t.Errorf("%+v", x)
	}
}

// A version that comes and goes does not fill the history: at most maxByDay changes per device per day.
func TestOscillates(t *testing.T) {
	b := newer(t)
	for i := range 40 {
		b.now = b.now.Add(10 * time.Minute)
		b.reads(reading.Version{Version: []string{"1", "2"}[i%2]})
	}
	x := b.s.From(ap)
	if len(x.Changes) != maxByDay || x.Now["version"] != "2" {
		t.Fatalf("%d %+v", len(x.Changes), x.Now)
	}
	b.now = b.now.Add(24 * time.Hour)
	if x = b.reads(reading.Version{Version: "3"}); len(x.Changes) != maxByDay+1 || x.Changes[0].Before != "2" {
		t.Fatalf("another day it does: %+v", x.Changes[0])
	}
}

// What a camera says over ONVIF goes in as read, with its source.
func TestOfACameraOnvif(t *testing.T) {
	b := newer(t)
	b.s.Receive(t.Context(), []reading.Version{{IP: "192.0.2.4", Model: "IPC-1", Version: "V2.1", Source: reading.ByONVIF, Read: b.now}})
	if l := b.s.From(ap); l == nil || l.Source != "onvif" || l.Now["version"] != "V2.1" {
		t.Fatalf("%+v", l)
	}
}

// By agent: the device comes with the version, not matched by IP; with another source, the device it carries does not count.
func TestOfAAgent(t *testing.T) {
	b := newer(t)
	b.s.Receive(t.Context(), []reading.Version{{SO: "Windows 11 Pro 10.0.26100", Source: reading.ByAgent, Device: "0197a000-0000-7000-8000-000000000077", Read: b.now}})
	if x := b.s.From("0197a000-0000-7000-8000-000000000077"); x == nil || x.Source != reading.ByAgent || x.Now["os"] != "Windows 11 Pro 10.0.26100" {
		t.Fatal(x)
	}
	b.s.Receive(t.Context(), []reading.Version{{IP: "192.0.2.4", SO: "x", Source: reading.BySNMP, Device: "0197a000-0000-7000-8000-000000000078", Read: b.now}})
	if b.s.From("0197a000-0000-7000-8000-000000000078") != nil || b.s.From(ap) == nil {
		t.Error("with SNMP it is matched by IP")
	}
	b.s.Receive(t.Context(), []reading.Version{{SO: "y", Source: reading.ByAgent, Read: b.now}})
	if b.s.From(sw) != nil {
		t.Error("by agent without a device it is nobody's")
	}
}
