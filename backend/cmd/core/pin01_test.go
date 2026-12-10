package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/firstrun"
)

type healthExecutor struct {
	pin  bool
	down bool
	req  int
}

func (e *healthExecutor) Request(_ context.Context, _, rpath string, _, destination any) error {
	e.req++
	if e.down {
		return errors.New("does not answer")
	}
	*destination.(*map[string]bool) = map[string]bool{"pin": e.pin}
	return nil
}

// Restart with the admin account created and the PIN not set: the wizard comes back (pending) with a new code.
func TestRestartWithAdminWithoutPin(t *testing.T) {
	d := t.TempDir()
	p, err := firstrun.Open(d, time.Now, true) // there is an admin: it starts out as finished
	if err != nil || p.Pending() {
		t.Fatal(err)
	}
	e := &healthExecutor{down: true}
	hasAdmin := func(context.Context) (bool, error) { return true, nil }
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err == nil || p.Pending() {
		t.Fatal("if the executor doesn't answer, it is unknown: it doesn't reopen", err)
	}
	e.down, e.pin = false, true
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil || p.Pending() {
		t.Fatal("with a PIN, nothing to do", err)
	}
	e.pin = false
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil || !p.Pending() || !p.Resumed() {
		t.Fatal("without a PIN: pending, resumed", err)
	}
	q, _ := firstrun.Open(t.TempDir(), time.Now, false)
	f := func(context.Context) (bool, error) { return false, nil }
	if err := reviewPIN(t.Context(), e, f, q); err != nil || q.Resumed() {
		t.Fatal("without an admin it is the usual wizard", err)
	}
}

// fakeHealth answers /health with whatever each call says (and can do something while it answers).
type fakeHealth struct {
	calls  int
	answer func(n int) bool // the pin it reports on call n (from 1)
}

func (e *fakeHealth) Request(_ context.Context, _, _ string, _, destination any) error {
	e.calls++
	*destination.(*map[string]bool) = map[string]bool{"pin": e.answer(e.calls)}
	return nil
}

// The race from the trial (arm64): reviewPIN read pin=false with the wizard open; meanwhile, finishing set the PIN and closed the
// wizard; with its old reading, reviewPIN saw «not pending» and reopened it with a new code. Here finishing happens right inside
// the reading: if reviewPIN didn't respect the lock, it would see the old reading.
func TestReviewPinNotReopensWithOldReading(t *testing.T) {
	d := t.TempDir()
	p, err := firstrun.Open(d, time.Now, false)
	if err != nil || !p.Pending() {
		t.Fatal(err)
	}
	code, _ := os.ReadFile(filepath.Join(d, firstrun.CodeFile))
	token, _, err := p.Claim(strings.TrimSpace(string(code)), "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	hasAdmin := func(context.Context) (bool, error) { return true, nil }
	pin := false
	e := &fakeHealth{answer: func(int) bool {
		old := pin
		finished := make(chan error, 1)
		go func() { finished <- p.Do(token, func() error { pin = true; return nil }) }() // sets the PIN and closes the wizard
		if err := <-finished; err != nil {
			t.Error(err)
		}
		return old
	}}
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil {
		t.Fatal(err)
	}
	if e.calls == 0 { // with the wizard open it isn't even read: finishing comes afterwards, as always
		if err := p.Do(token, func() error { pin = true; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if p.Pending() {
		t.Fatal("reopened with an old reading: the PIN was already set")
	}

	// Finished before reading and no PIN on the first reading, but a PIN right before reopening: it doesn't reopen.
	q, _ := firstrun.Open(t.TempDir(), time.Now, true)
	f := &fakeHealth{answer: func(n int) bool { return n > 1 }}
	if err := reviewPIN(t.Context(), f, hasAdmin, q); err != nil || q.Pending() || f.calls != 2 {
		t.Fatal("it reads again before reopening", err, q.Pending(), f.calls)
	}
	g := &fakeHealth{answer: func(int) bool { return false }}
	if err := reviewPIN(t.Context(), g, hasAdmin, q); err != nil || !q.Pending() {
		t.Fatal("no PIN on both readings: it does reopen", err)
	}
}
