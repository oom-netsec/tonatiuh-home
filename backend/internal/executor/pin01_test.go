package executor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 0.1: the first run sets the PIN over the socket. Only if there is none; it stays in the file, 0600, and is valid without a restart.
func TestSetPin(t *testing.T) {
	r := filepath.Join(t.TempDir(), "pin.env")
	g := NewGuard(r, time.Now)
	for _, bad := range []string{"", "12345", "123456789", "12a456", " 123456"} {
		if code(g.Set(bad)) != 400 {
			t.Fatal("6 to 8 digits:", bad)
		}
	}
	if g.Active() {
		t.Fatal("a bad PIN is not kept")
	}
	if err := g.Set("24681357"); err != nil {
		t.Fatal(err)
	}
	if !g.Active() || g.Verify("24681357") != nil || code(g.Verify("11111111")) != 401 {
		t.Fatal("valid without a restart")
	}
	if i, err := os.Stat(r); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal(i, err)
	}
	if !NewGuard(r, time.Now).Active() || NewGuard(r, time.Now).Verify("24681357") != nil {
		t.Fatal("still there after a restart")
	}
	if code(g.Set("13572468")) != 409 {
		t.Fatal("with a PIN set it is not changed this way")
	}
	if g.Verify("24681357") != nil {
		t.Fatal("the previous one still holds")
	}
}

// Without a PIN, the executor rejects every write (and does not touch the switch).
func TestWithoutPinNothingWrites(t *testing.T) {
	b := newBench(t)
	b.a.guard = NewGuard(filepath.Join(t.TempDir(), "no-hay"), b.clock.now)
	if _, err := b.ask(req{action: "off"}); code(err) != 503 {
		t.Fatal(err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal("touched the switch without a PIN")
	}
}
