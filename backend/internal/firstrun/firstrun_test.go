package firstrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
)

type clock struct{ t time.Time }

func (r *clock) now() time.Time         { return r.t }
func (r *clock) passes(d time.Duration) { r.t = r.t.Add(d) }

func newer(t *testing.T) (*First, *clock, string, string) {
	t.Helper()
	d, r := t.TempDir(), &clock{time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	p, err := Open(d, r.now, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, CodeFile))
	if err != nil {
		t.Fatal(err)
	}
	return p, r, strings.TrimSpace(string(b)), d
}

func code(err error) (int, string) {
	if f := fault.From(err); f != nil && f.Text != nil {
		return f.HTTP, f.Text.Key
	}
	return 0, ""
}

func TestClaimCode(t *testing.T) {
	p, r, c, d := newer(t)
	if len(c) != 8 || strings.ContainsAny(c, "0O1Il") {
		t.Fatalf("8 characters without ambiguous ones: %q", c)
	}
	if i, _ := os.Stat(filepath.Join(d, CodeFile)); i.Mode().Perm() != 0o600 {
		t.Fatal("only its owner reads it", i.Mode())
	}
	if saved, _ := os.ReadFile(filepath.Join(d, stateFile)); strings.Contains(string(saved), c) {
		t.Fatal("the state keeps the hash, not the code")
	}
	if !p.Pending() {
		t.Fatal("just installed, it is pending")
	}
	if _, _, err := p.Claim("XXXXXXXX", "192.0.2.9"); err == nil {
		t.Fatal("bad code")
	} else if h, k := code(err); h != 401 || k != "error.first_run.code" {
		t.Fatal(h, k)
	}
	f, expires, err := p.Claim(strings.ToLower(c), "192.0.2.9") // however it is typed
	if err != nil || len(f) < 32 || !expires.Equal(r.t.Add(30*time.Minute)) {
		t.Fatal(f, expires, err)
	}
	if err := p.Validate("otra-" + f); err == nil {
		t.Fatal("someone else's token")
	}
	if err := p.Validate(f); err != nil {
		t.Fatal(err)
	}
	r.passes(31 * time.Minute)
	if h, k := code(p.Validate(f)); h != 401 || k != "error.first_run.token" {
		t.Fatal("expired", h, k)
	}
	// reopening (a core restart) keeps the same code
	q, err := Open(d, r.now, false)
	if err != nil || !q.Pending() {
		t.Fatal(err)
	}
	if _, _, err := q.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("the same code still works", err)
	}
	r.passes(24 * time.Hour)
	if h, k := code(func() error { _, _, err := q.Claim(c, "192.0.2.9"); return err }()); h != 401 || k != "error.first_run.expired" {
		t.Fatal("it expires after 24 h", h, k)
	}
}

func TestClaimLimit(t *testing.T) {
	p, r, c, _ := newer(t)
	for range 4 {
		p.Claim("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Claim("ZZZZZZZZ", "192.0.2.9"); err == nil {
		t.Fatal()
	}
	_, _, err := p.Claim(c, "192.0.2.9")
	h, k := code(err)
	if h != 429 || k != "error.first_run.limit" {
		t.Fatal("5 failures lock, the good code too", h, k)
	}
	if s := Wait(err); s != 15*60 {
		t.Fatal("Retry-After", s)
	}
	r.passes(10 * time.Minute)
	if s := Wait(func() error { _, _, err := p.Claim(c, "192.0.2.9"); return err }()); s != 5*60 {
		t.Fatal(s)
	}
	r.passes(5 * time.Minute)
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("once the lock is over it comes back", err)
	}
}

func TestFinishATime(t *testing.T) {
	p, r, c, d := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Finish(f); err != nil {
		t.Fatal(err)
	}
	if p.Pending() {
		t.Fatal("already done")
	}
	if _, err := os.Stat(filepath.Join(d, CodeFile)); !os.IsNotExist(err) {
		t.Fatal("the code is deleted on finishing", err)
	}
	for _, err := range []error{p.Finish(f), p.Validate(f), func() error { _, _, err := p.Claim(c, "192.0.2.9"); return err }()} {
		if h, k := code(err); h != 404 || k != "error.first_run.done" {
			t.Fatal(h, k)
		}
	}
	if q, _ := Open(d, r.now, false); q.Pending() {
		t.Fatal("finished survives the restart")
	}
	// an installation that already has an admin (created by the CLI) has no wizard
	if q, _ := Open(t.TempDir(), r.now, true); q.Pending() {
		t.Fatal("with an admin there is no wizard")
	}
}

// #3: the code really is spent: of two that claim at once with the good one, only one gets a token.
func TestClaimATime(t *testing.T) {
	p, r, c, _ := newer(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	profiles, failures := 0, 0
	for range 2 {
		wg.Go(func() {
			_, _, err := p.Claim(c, "192.0.2.9")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				profiles++
			} else if h, _ := code(err); h == 401 {
				failures++
			}
		})
	}
	wg.Wait()
	if profiles != 1 || failures != 1 {
		t.Fatal(profiles, failures)
	}
	r.passes(31 * time.Minute) // the token expired without finishing: the code works again, or the wizard would be stuck
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
}

// Do runs under the lock from start to end: the token is validated, the inside is done and it is spent without anyone slipping in.
func TestLowDoLock(t *testing.T) {
	p, _, c, _ := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Do(f, func() error { return errors.New("the disk failed") }); err == nil || !p.Pending() {
		t.Fatal("if the inside fails, the token stays valid")
	}
	inside := make(chan struct{})
	continues := make(chan struct{})
	go p.Do(f, func() error { close(inside); <-continues; return nil })
	<-inside
	ready := make(chan error)
	go func() { ready <- p.Validate(f) }()
	select {
	case <-ready:
		t.Fatal("someone slipped in halfway")
	case <-time.After(50 * time.Millisecond):
	}
	close(continues)
	if h, _ := code(<-ready); h != 404 {
		t.Fatal("already finished", h)
	}
}

// Mutant: a success resets the failures to zero (otherwise, 4 before and 1 after would lock).
func TestHitRestartsFailures(t *testing.T) {
	p, r, c, _ := newer(t)
	for range 4 {
		p.Claim("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	r.passes(31 * time.Minute)
	p.Claim("ZZZZZZZZ", "192.0.2.9")
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("the failures before the success no longer count", err)
	}
}

// #12: uniform sampling: across many codes the whole alphabet comes up.
func TestCodeUsesAllAlphabet(t *testing.T) {
	seen := map[rune]int{}
	for range 2000 {
		for _, x := range newCode() {
			seen[rune(x)]++
		}
	}
	if len(seen) != len(alphabet) {
		t.Fatal(len(seen), seen)
	}
}

// Restart with the admin account already created and the PIN not set: the wizard resumes with a new code, and it is known to be a resumption
// (no other account is created).
func TestReopenWithoutPin(t *testing.T) {
	p, r, c, d := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Finish(f); err != nil {
		t.Fatal(err)
	}
	q, err := Open(d, r.now, true) // restart: there is an admin
	if err != nil || q.Pending() || q.Resumed() {
		t.Fatal(err)
	}
	if err := q.Review(func() (bool, error) { return true, nil }); err != nil { // the executor said there is no PIN
		t.Fatal(err)
	}
	if !q.Pending() || !q.Resumed() {
		t.Fatal("it resumes")
	}
	b, err := os.ReadFile(filepath.Join(d, CodeFile))
	newC := strings.TrimSpace(string(b))
	if err != nil || len(newC) != 8 || newC == c {
		t.Fatal("with a new code", newC, err)
	}
	if _, _, err := q.Claim(c, "192.0.2.9"); err == nil {
		t.Fatal("the old code no longer works")
	}
	if z, _ := Open(d, r.now, true); !z.Pending() || !z.Resumed() {
		t.Fatal("resumed survives another restart")
	}
	g, _, err := q.Claim(newC, "192.0.2.9")
	if err != nil || q.Finish(g) != nil || q.Pending() {
		t.Fatal(err)
	}
	if err := q.Review(func() (bool, error) { return true, nil }); err != nil || !q.Pending() {
		t.Fatal("it can resume again if the PIN is missing again")
	}
}

// Audit 0.3: any device on the LAN could lock the first run for everyone with 5 wrong codes every 15 min. Now each origin has its
// own limit; the global one is much higher (with 31⁸ codes, 100 tries in 15 min don't get anywhere) and the owner, from another
// address, gets in.
func TestClaimLimitByOrigin(t *testing.T) {
	p, _, c, _ := newer(t)
	for range 5 {
		p.Claim("ZZZZZZZZ", "192.0.2.66")
	}
	if h, k := code(func() error { _, _, err := p.Claim(c, "192.0.2.66"); return err }()); h != 429 || k != "error.first_run.limit" {
		t.Fatal("the origin that failed is locked, also with the good code:", h, k)
	}
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("the owner, from another address, gets in:", err)
	}
	q, _, c2, _ := newer(t)
	for i := range globalFailures {
		q.Claim("ZZZZZZZZ", fmt.Sprintf("192.0.2.%d", 10+i%100)) // many addresses, a few tries each
	}
	if h, _ := code(func() error { _, _, err := q.Claim(c2, "198.51.100.1"); return err }()); h != 429 {
		t.Fatal("past the global limit everyone waits:", h)
	}
}
