package scheduler

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func timezone(t *testing.T, n string) *time.Location {
	z, err := time.LoadLocation(n)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestNext(t *testing.T) {
	fixed, ny := timezone(t, "Asia/Kolkata"), timezone(t, "America/New_York") // ny: both daylight saving changes
	de := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(s, err)
		}
		return x
	}
	for i, c := range []struct {
		c     When
		z     *time.Location
		since string
		want  string // empty: none left
	}{
		// fixed: +05:30 all year (a half-hour offset catches what a whole-hour one hides)
		{c: When{Type: "once", Date: "2026-12-02", Hour: "15:30"}, z: fixed, since: "2026-12-01T18:00:00Z", want: "2026-12-02T10:00:00Z"},
		{c: When{Type: "once", Date: "2026-12-02", Hour: "15:30"}, z: fixed, since: "2026-12-02T10:00:00Z", want: ""}, // exactly at that time is no longer «after»
		{c: When{Type: "weekly", Hour: "11:00", Days: []string{"tuesday"}}, z: fixed, since: "2026-12-01T18:00:00Z", want: "2026-12-08T05:30:00Z"},
		{c: When{Type: "weekly", Hour: "11:00", Days: []string{"wednesday", "tuesday"}}, z: fixed, since: "2026-12-01T18:00:00Z", want: "2026-12-02T05:30:00Z"},
		{c: When{Type: "weekly", Hour: "11:00", Days: []string{"wednesday"}}, z: fixed, since: "2026-12-02T05:30:00Z", want: "2026-12-09T05:30:00Z"},
		{c: When{Type: "weekly", Hour: "05:15", Days: []string{"wednesday"}}, z: fixed, since: "2026-12-01T18:00:00Z", want: "2026-12-01T23:45:00Z"}, // the local day is the next UTC one
		{c: When{Type: "once", Date: "2026-03-08", Hour: "02:30"}, z: ny, since: "2026-03-01T00:00:00Z", want: "2026-03-08T07:00:00Z"},
		{c: When{Type: "once", Date: "2026-11-01", Hour: "01:30"}, z: ny, since: "2026-10-31T00:00:00Z", want: "2026-11-01T05:30:00Z"},
		{c: When{Type: "weekly", Hour: "02:30", Days: []string{"sunday"}}, z: ny, since: "2026-03-07T00:00:00Z", want: "2026-03-08T07:00:00Z"},
		{c: When{Type: "weekly", Hour: "01:30", Days: []string{"sunday"}}, z: ny, since: "2026-11-01T05:30:00Z", want: "2026-11-08T06:30:00Z"}, // the second 1:30 does not count
	} {
		x, there := c.c.Next(de(c.since), c.z)
		if there != (c.want != "") || there && !x.Equal(de(c.want)) {
			t.Errorf("%d: %v %v, expected %s", i, x, there, c.want)
		}
		if there && (!c.c.Touches(x, c.z) || c.c.Touches(x.Add(time.Minute), c.z) || c.c.Touches(x.Add(-time.Minute), c.z)) {
			t.Errorf("%d: Touches", i)
		}
	}
}

func TestValid(t *testing.T) {
	for i, c := range []struct {
		c  When
		si bool
	}{{c: When{Type: "once", Date: "2026-02-28", Hour: "04:00"}, si: true}, {c: When{Type: "once", Date: "2026-02-30", Hour: "04:00"}, si: false}, {c: When{Type: "once", Hour: "04:00"}, si: false}, {c: When{Type: "once", Date: "2026-02-28", Hour: "4:00"}, si: false},
		{c: When{Type: "once", Date: "2026-02-28", Hour: "04:00", Days: []string{"monday"}}, si: false}, {c: When{Type: "weekly", Hour: "04:00"}, si: false}, {c: When{Type: "weekly", Hour: "04:00", Days: []string{"monday", "monday"}}, si: false},
		{c: When{Type: "weekly", Hour: "04:00", Days: []string{"lunes"}}, si: false}, {c: When{Type: "weekly", Hour: "04:00", Days: []string{"monday"}, Date: "2026-01-01"}, si: false}, {c: When{Type: "journal", Hour: "04:00"}, si: false}} {
		if c.c.Valid() != c.si {
			t.Error(i)
		}
	}
	a, b := When{Type: "weekly", Hour: "04:00", Days: []string{"monday", "tuesday"}}, When{Type: "weekly", Hour: "04:00", Days: []string{"tuesday", "monday"}}
	if !a.Same(b) || a.Same(When{Type: "weekly", Hour: "04:01", Days: b.Days}) {
		t.Error("same")
	}
}
