package clock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJumpsOfHour(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "d", "clock.json")
	g := New(r, func() time.Time { return now })
	step := func(d time.Duration) bool {
		t.Helper()
		now = now.Add(d)
		b, err := g.Trusted()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	observes := func() {
		t.Helper()
		for i := range 24 {
			if step(time.Hour) != (i == 23) {
				t.Fatal("trusted before a day, or never", i)
			}
		}
	}
	if step(0) {
		t.Fatal("freshly installed, it is not known whether the time is good")
	}
	observes()
	if !step(time.Hour) || !step(47*time.Hour) {
		t.Fatal("two days off is normal")
	}
	if step(200*24*time.Hour) || step(time.Hour) {
		t.Fatal("trusted a time 200 days ahead")
	}
	g = New(r, func() time.Time { return now }) // not even after a restart
	if step(time.Hour) {
		t.Fatal()
	}
	if !step(-200 * 24 * time.Hour) { // the time was corrected
		t.Fatal("back to the good time and it does not prune")
	}
	if step(300 * 24 * time.Hour) { // it really was off
		t.Fatal()
	}
	observes()
	if step(-10 * 24 * time.Hour) {
		t.Fatal("backwards is a jump too")
	}
	if step(30*time.Hour) || step(30*time.Hour) {
		t.Fatal("with gaps it does not count as seeing it advance")
	}
	os.WriteFile(r, []byte("{"), 0o600)
	if step(0) {
		t.Fatal("damaged file")
	}
}

// Deploying or restarting, even every hour, does not reset the count: what was observed is in the file. Only being off for more than 8 h resets it.
func TestRestartNotReturnsAccount(t *testing.T) {
	now := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	r := filepath.Join(t.TempDir(), "clock.json")
	starts := func(d time.Duration) bool { // each time is a new process
		t.Helper()
		now = now.Add(d)
		b, err := New(r, func() time.Time { return now }).Trusted()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	starts(0)
	for h := 1; h <= 30; h++ {
		if b := starts(time.Hour); b != (h >= 24) {
			t.Fatalf("at %d h: %v", h, b)
		}
	}
	os.Remove(r)
	starts(0)
	for _, d := range []time.Duration{7 * time.Hour, 7 * time.Hour, 7 * time.Hour} { // long deploys
		if starts(d) {
			t.Fatal("too early")
		}
	}
	if !starts(3 * time.Hour) {
		t.Fatal("24 h with gaps shorter than 8 h")
	}
	os.Remove(r)
	starts(0)
	starts(20 * time.Hour) // off: it starts over
	if starts(5*time.Hour) || !func() bool { starts(7 * time.Hour); starts(7 * time.Hour); return starts(5 * time.Hour) }() {
		t.Fatal("after a long gap it counts from when it came back")
	}
}
