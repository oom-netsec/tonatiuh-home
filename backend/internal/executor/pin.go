// Package executor is the only thing that changes the network: a closed list of actions, PIN, protected ports and a reread of every change.
package executor

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
)

const (
	iterations  = 200_000
	maxFailures = 5
	block       = 15 * time.Minute
)

var pinFormat = regexp.MustCompile(`^pbkdf2_sha256\$(\d{1,7})\$([0-9a-f]{32})\$([0-9a-f]{64})$`)

// HashPIN gives the same format as the previous app: pbkdf2_sha256$<iterations>$<salt hex>$<hash hex>.
func HashPIN(pin string) (string, error) {
	out := make([]byte, 16)
	_, _ = rand.Read(out)
	return hashWith(pin, out, iterations)
}

func hashWith(pin string, out []byte, n int) (string, error) {
	h, err := pbkdf2.Key(sha256.New, pin, out, n, sha256.Size)
	return fmt.Sprintf("pbkdf2_sha256$%d$%x$%x", n, out, h), err
}

// Guard checks the PIN and locks after 5 failures in a row, for everyone, for 15 minutes.
// The lock lives in memory: restarting the executor requires access to the server.
type Guard struct {
	mu        sync.Mutex
	rpath     string
	now       func() time.Time
	n         int
	out, hash []byte
	failures  int
	until     time.Time
}

// NewGuard reads PIN_HASH=… from the file. Without a file or a valid hash it stays inactive: nothing can be done with a PIN.
func NewGuard(rpath string, now func() time.Time) *Guard {
	g := &Guard{rpath: rpath, now: now}
	if i, err := os.Stat(rpath); err != nil || i.Mode().Perm()&0o077 != 0 { // owner only: if someone else can read it, it does not count
		return g
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return g
	}
	l := bufio.NewScanner(bytes.NewReader(d))
	for l.Scan() {
		v, es := strings.CutPrefix(strings.TrimSpace(l.Text()), "PIN_HASH=")
		if m := pinFormat.FindStringSubmatch(v); es && m != nil {
			g.n, _ = strconv.Atoi(m[1])
			g.out, _ = hex.DecodeString(m[2])
			g.hash, _ = hex.DecodeString(m[3])
		}
	}
	return g
}

// Active says whether a PIN is set.
func (g *Guard) Active() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active()
}

func (g *Guard) active() bool { return g.hash != nil && g.n > 0 }

var newPin = regexp.MustCompile(`^[0-9]{6,8}$`)

// Set the first-run PIN (0.1): only if there is none. It is written in one go, 0600, and is valid without a restart.
func (g *Guard) Set(pin string) error {
	if !newPin.MatchString(pin) {
		return fault.Invalid("pin", "The PIN must be 6 to 8 digits").T("error.pin.format")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active() {
		return fault.Conflict("pin_already_set", "A PIN is already set: it can't be changed from the setup wizard").T("error.pin.already_set")
	}
	h, err := HashPIN(pin)
	if err != nil {
		return err
	}
	t := g.rpath + ".new"
	if err := os.WriteFile(t, []byte("PIN_HASH="+h+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(t, g.rpath); err != nil {
		return err
	}
	m := pinFormat.FindStringSubmatch(h)
	g.n, _ = strconv.Atoi(m[1])
	g.out, _ = hex.DecodeString(m[2])
	g.hash, _ = hex.DecodeString(m[3])
	return nil
}

// Fingerprint of the current PIN: it changes with it, and no PIN can be tested with it.
func (g *Guard) Fingerprint() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active() {
		return ""
	}
	h := sha256.Sum256(append(append([]byte("permission"), g.out...), g.hash...))
	return hex.EncodeToString(h[:8])
}

// Verify passes if the PIN is correct. Attempts go one at a time: several cannot slip through at once.
func (g *Guard) Verify(pin string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active() {
		return fault.NotAvailable("executor", "No PIN is set on the executor: actions are disabled").T("error.executor.no_pin").Con(map[string]any{"reason": "no_pin"})
	}
	if r := g.until.Sub(g.now()); r > 0 {
		return fault.Blocked("Too many attempts: locked for %d min", int(r/time.Minute)+1).T("error.pin.blocked", "n", int(r/time.Minute)+1)
	}
	if pin = strings.TrimSpace(pin); pin != "" && len(pin) <= 64 {
		k, err := pbkdf2.Key(sha256.New, pin, g.out, g.n, sha256.Size)
		if err != nil {
			return err
		}
		if hmac.Equal(k, g.hash) {
			g.failures = 0
			return nil
		}
	}
	g.failures++
	f := fault.NoSession("pin", "Wrong PIN").T("error.pin.wrong")
	if g.failures >= maxFailures {
		g.failures, g.until = 0, g.now().Add(block)
		f = f.Con(map[string]any{"block": true})
	}
	return f
}
