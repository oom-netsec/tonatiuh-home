// Package firstrun is the first start: a one-use code, printed by the installer, is exchanged for a token that allows creating the
// first admin account and setting the PIN. Without the code, nobody on the network takes over the panel.
package firstrun

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
)

const (
	CodeFile  = "first-run.txt"  // the code in clear text, only for the host (the installer and «tonatiuh status»)
	stateFile = "first-run.json" // its hash and whether it is already finished

	alphabet       = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // without 0, O, 1, I or L
	length         = 8
	life           = 24 * time.Hour
	tokenLife      = 30 * time.Minute
	maxFailures    = 5   // per origin (audit 0.3: it used to be for everyone, so any device on the LAN could lock the owner out)
	globalFailures = 100 // from all origins within block: 31⁸ codes, so this gets nowhere, and a device changing its IP still waits
	maxOrigins     = 1024
	block          = 15 * time.Minute
)

// attempts of one origin.
type attempts struct {
	failures int
	until    time.Time // locked until
}

type state struct {
	Hash     string `json:"hash"`
	Created  int64  `json:"created"`
	Finished bool   `json:"finished"`
	Resumed  bool   `json:"resumed,omitempty"` // there is already an admin; only the PIN is missing
}

// First keeps the state in its folder. The failures and the token live in memory: restarting the core requires access to the host.
type First struct {
	folder string
	now    func() time.Time

	mu       sync.Mutex
	e        state
	failures int       // from every origin, since since
	since    time.Time // when the global count started
	until    time.Time // locked until, for everyone (past globalFailures)
	origins  map[string]*attempts
	token    [32]byte // hash of the current one; zero = none
	expires  time.Time
}

// Open reads the state, or creates it with a new code. hasAdmin: there is already an admin account (the CLI), so there is no wizard.
func Open(folder string, now func() time.Time, hasAdmin bool) (*First, error) {
	p := &First{folder: folder, now: now}
	b, err := os.ReadFile(filepath.Join(folder, stateFile))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &p.e); err != nil {
			return nil, err
		}
		if hasAdmin && !p.e.Finished && !p.e.Resumed {
			return p, p.finish()
		}
		return p, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	case hasAdmin:
		p.e.Finished = true
		return p, p.save()
	}
	return p, p.newer(false)
}

// newer: a new code, written for the host, and the wizard pending. With p.mu held (or before sharing p).
func (p *First) newer(resumed bool) error {
	c := newCode()
	h := sha256.Sum256(c)
	p.e = state{Hash: hex.EncodeToString(h[:]), Created: p.now().Unix(), Resumed: resumed}
	p.failures, p.until, p.token = 0, time.Time{}, [32]byte{}
	if err := write(filepath.Join(p.folder, CodeFile), append(c, '\n')); err != nil {
		return err
	}
	return p.save()
}

// Review, under the same lock as Do (finishing can't happen in between): with the wizard already finished, f checks whether it has to
// be reopened (there is an admin but the executor has no PIN), and if it says yes, it is reopened with a new code; on finishing only the
// PIN is set. With the wizard open it does nothing.
func (p *First) Review(f func() (reopen bool, err error)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.e.Finished {
		return nil
	}
	si, err := f()
	if err != nil || !si {
		return err
	}
	return p.newer(true)
}

// Resumed: the wizard was reopened because the PIN was missing; the admin account already exists.
func (p *First) Resumed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Finished && p.e.Resumed
}

// newCode: 8 symbols from the alphabet without ambiguous ones, each one uniform (rand.Int has no bias).
func newCode() []byte {
	c := make([]byte, length)
	for i := range c {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err) // crypto/rand doesn't fail on Linux
		}
		c[i] = alphabet[n.Int64()]
	}
	return c
}

// Pending: the wizard still exists.
func (p *First) Pending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Finished
}

func done() error {
	return fault.NotFound("First-run setup is already done").T("error.first_run.done")
}

// Claim exchanges the code for a one-use token. 5 failures in a row from one origin lock it out for 15 minutes (100 from all, everyone).
func (p *First) Claim(code, origin string) (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.origins == nil {
		p.origins = map[string]*attempts{}
	}
	o := p.origins[origin]
	if o == nil {
		for k, x := range p.origins { // bounded: the ones whose lock is over go first
			if len(p.origins) < maxOrigins {
				break
			}
			if !now.Before(x.until) {
				delete(p.origins, k)
			}
		}
		o = &attempts{}
		if len(p.origins) < maxOrigins {
			p.origins[origin] = o
		}
	}
	until := p.until
	if o.until.After(until) {
		until = o.until
	}
	switch {
	case p.e.Finished:
		return "", time.Time{}, done()
	case now.Before(until):
		s := int(math.Ceil(until.Sub(now).Seconds()))
		return "", time.Time{}, fault.TooMany("Too many attempts: wait %d s", s).T("error.first_run.limit", "seconds", s).Con(map[string]any{"seconds": s})
	case now.Sub(time.Unix(p.e.Created, 0)) >= life:
		return "", time.Time{}, fault.NoSession("code_expired", "The code has expired: create the account from the console, as the installation manual says").T("error.first_run.expired")
	case p.token != [32]byte{} && now.Before(p.expires): // one use: while its token is valid, it is already spent
		return "", time.Time{}, fault.NoSession("code", "That code is not right").T("error.first_run.code")
	}
	h := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(p.e.Hash)) != 1 {
		if o.failures++; o.failures >= maxFailures {
			o.failures, o.until = 0, now.Add(block)
		}
		if now.Sub(p.since) >= block {
			p.failures, p.since = 0, now
		}
		if p.failures++; p.failures >= globalFailures {
			p.failures, p.until = 0, now.Add(block)
		}
		return "", time.Time{}, fault.NoSession("code", "That code is not right").T("error.first_run.code")
	}
	o.failures = 0
	f := rand.Text() + rand.Text() // 52 base32 characters, 260 bits
	p.token, p.expires = sha256.Sum256([]byte(f)), now.Add(tokenLife)
	return f, p.expires, nil
}

// Wait: the Retry-After seconds of a Claim error; 0 if it isn't because of the limit.
func Wait(err error) int {
	if f := fault.From(err); f != nil && f.HTTP == 429 {
		s, _ := f.Detail["seconds"].(int)
		return s
	}
	return 0
}

// Validate the token without spending it.
func (p *First) Validate(token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.validate(token)
}

func (p *First) validate(token string) error {
	if p.e.Finished {
		return done()
	}
	h := sha256.Sum256([]byte(token))
	if p.token == [32]byte{} || subtle.ConstantTimeCompare(h[:], p.token[:]) != 1 || !p.now().Before(p.expires) {
		return fault.NoSession("token", "The token is not valid or has expired: enter the code again").T("error.first_run.token")
	}
	return nil
}

// Finish spends the token: the wizard stops existing and the code is deleted.
func (p *First) Finish(token string) error { return p.Do(token, func() error { return nil }) }

// Do, under the lock from start to end: validates the token, runs f and, if it went well, finishes. If f fails, the token stays valid.
func (p *First) Do(token string, f func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.validate(token); err != nil {
		return err
	}
	if err := f(); err != nil {
		return err
	}
	return p.finish()
}

// finish: in memory only once it is saved; if the disk fails, the wizard goes on and the token stays valid.
func (p *First) finish() error {
	e := p.e
	e.Finished, e.Resumed = true, false
	if err := os.Remove(filepath.Join(p.folder, CodeFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := save(p.folder, e); err != nil {
		return err
	}
	p.e, p.token = e, [32]byte{}
	return nil
}

func (p *First) save() error { return save(p.folder, p.e) }

func save(folder string, e state) error {
	b, _ := json.Marshal(e)
	return write(filepath.Join(folder, stateFile), b)
}

// write at once (a temporary file and rename), 0600.
func write(rpath string, b []byte) error {
	t := rpath + ".new"
	if err := os.WriteFile(t, b, 0o600); err != nil {
		return err
	}
	return os.Rename(t, rpath)
}
