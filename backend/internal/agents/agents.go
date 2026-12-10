// Package agents enrolls, rotates and revokes the MQTT credential of each device's agent. The password is shown only
// once; its hash stays here, in settings (no new table), and in <folder>/agents.json so the host builds mosquitto's passwd and ACL.
package agents

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
)

const (
	File       = "agents.json"   // watched by the host (Release)
	Applied    = "applied.json"  // the host's acknowledgement: {changed, applied}; only the host writes it
	Passwd     = "agents.passwd" // 0.1: read by mosquitto, which watches and reloads them (the watcher writes the acknowledgement)
	ACL        = "agents.acl"
	Max        = 24
	keyName    = "agent " // in settings, with the device id
	iterations = 10000
)

// Agent is a device's agent.
type Agent struct {
	Device  string     `json:"device"`
	User    string     `json:"user"`
	Created time.Time  `json:"created"`
	Rotated *time.Time `json:"rotated"`
	Topic   string     `json:"-"`
	// Revoked: only on revoked ones the broker has not acknowledged yet
	Revoked *time.Time `json:"-"`
	hash    string
}

type saved struct {
	Agent
	Hash string `json:"hash"`
}

// Service is the agents service.
type Service struct {
	b       *db.Base
	bit     *auditlog.AuditLog
	folder  string // empty: not configured, and nobody is enrolled
	now     func() time.Time
	mu      sync.Mutex
	l       map[string]Agent     // device → agent
	written string               // the «changed» of the last agents.json written
	dirty   bool                 // could not be written: what is stored is not in the file
	revoked map[string]Agent     // revoked ones the broker has not acknowledged yet
	applied map[string]time.Time // device → when the core saw its credential's acknowledgement (server time); without it, pending
}

// New loads what is stored and brings the host's file up to date.
func New(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, folder string, now func() time.Time) (*Service, error) {
	s := &Service{b: b, bit: bit, folder: folder, now: now, l: map[string]Agent{}, revoked: map[string]Agent{}, applied: map[string]time.Time{}}
	f, err := b.Reads().QueryContext(ctx, "SELECT value FROM settings WHERE substr(key, 1, ?) = ?", len(keyName), keyName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var v string
		var g saved
		if err := f.Scan(&v); err != nil || json.Unmarshal([]byte(v), &g) != nil {
			continue
		}
		g.Agent.hash, g.Agent.Topic = g.Hash, Topic(g.User)
		s.l[g.Device] = g.Agent
		s.applied[g.Device] = g.Created // from before startup: it was already applied
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	if folder != "" {
		s.dirty = s.write(s.l) != nil // if it cannot, it is retried and reported as pending
	}
	return s, nil
}

// User returns a device's MQTT user: agente- and its whole id in hex, without hyphens (it used to be the last 12 digits, which could
// clash with hand-written ids). The prefix stays Spanish: usernames are credentials of installed agents.
func User(device string) string {
	return "agente-" + strings.ToLower(strings.ReplaceAll(device, "-", ""))
}

// Topic returns the topic it publishes on.
func Topic(user string) string { return "tonatiuh/agent/" + user + "/state" }

// From returns a device's agent.
func (s *Service) From(device string) (Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[device]
	return a, ok
}

// List returns all of them, by user.
func (s *Service) List() []Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := slices.Collect(maps.Values(s.l))
	slices.SortFunc(l, func(a, b Agent) int { return strings.Compare(a.User, b.User) })
	return l
}

// Orders says who is who, for the collector; a revoked one is gone. Since: when its credential's acknowledgement was seen; without one,
// pending (whatever arrives before may be from the revoked one, which has the same user).
func (s *Service) Orders() []reading.OrderAgent {
	s.mu.Lock()
	s.pending()
	ap := maps.Clone(s.applied)
	s.mu.Unlock()
	r := []reading.OrderAgent{}
	for _, a := range s.List() {
		t, there := ap[a.Device]
		r = append(r, reading.OrderAgent{User: a.User, Device: a.Device, Since: t, Pending: !there})
	}
	return r
}

// Applied returns when the acknowledgement of a device's current credential was seen; false if not yet.
func (s *Service) Applied(device string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending()
	t, there := s.applied[device]
	return t, there
}

func noBroker() error {
	return fault.NotAvailable("agent", "The credential could not be set on the home broker: not added").T("error.agent.broker")
}

func none() error { return fault.NotFound("This device has no agent").T("error.agent.none") }

// Create creates a device's agent. The password is returned only once.
func (s *Service) Create(ctx context.Context, device, who, since string) (Agent, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[device]; ok {
		return Agent{}, "", fault.Conflict("already", "This device already has an agent: rotate its password or revoke it").T("error.agent.already")
	}
	if len(s.l) >= Max {
		return Agent{}, "", fault.Conflict("limit", "There are already %d agents: that is the limit", Max).T("error.agent.limit", "n", Max)
	}
	c, h := newOne()
	u := User(device)
	a := Agent{Device: device, User: u, Created: s.now().UTC(), Topic: Topic(u), hash: h}
	err := s.change(ctx, device, &a, "agent: enroll", who, since)
	if err == nil {
		delete(s.applied, device) // pending until this credential is acknowledged
		s.pending()
	}
	return a, c, err
}

// Rotate sets another password; the previous one stops working.
func (s *Service) Rotate(ctx context.Context, device, who, since string) (Agent, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[device]
	if !ok {
		return Agent{}, "", none()
	}
	c, h := newOne()
	t := s.now().UTC()
	a.hash, a.Rotated = h, &t
	err := s.change(ctx, device, &a, "agent: rotate", who, since)
	if err == nil {
		delete(s.applied, device) // like an enrollment: pending until the host acknowledges the new credential (audit 0.3)
		s.pending()
	}
	return a, c, err
}

// Revoke revokes a device's agent.
func (s *Service) Revoke(ctx context.Context, device, who, since string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[device]; !ok {
		return none()
	}
	return s.change(ctx, device, nil, "agent: revoke", who, since)
}

// change writes the host's file first (without it, nothing changes), then what is stored with its audit log line; if that fails, the file is restored.
func (s *Service) change(ctx context.Context, device string, a *Agent, what, who, since string) error {
	if s.folder == "" {
		return noBroker()
	}
	newer := maps.Clone(s.l)
	user := User(device)
	if a == nil {
		delete(newer, device)
	} else {
		newer[device] = *a
	}
	if err := s.write(newer); err != nil {
		return noBroker()
	}
	err := s.b.Tx(context.WithoutCancel(ctx), func(tx db.Querier) error {
		if a == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+device); err != nil {
				return err
			}
		} else {
			j, err := json.Marshal(saved{*a, a.hash})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName+device, string(j)); err != nil {
				return err
			}
		}
		return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(user), OK: true, Detail: "device " + device})
	})
	if err != nil {
		s.dirty = s.write(s.l) != nil
		return err
	}
	if v, ok := s.l[device]; ok && a == nil {
		t := s.now().UTC()
		v.Revoked = &t
		s.revoked[device] = v
	}
	s.l, s.dirty = newer, false
	return nil
}

// RemoveIn: the credential of a device being retired or deleted goes in the same inventory transaction.
// after is called once stored; without an agent, nil and nothing to do.
func (s *Service) RemoveIn(ctx context.Context, tx db.Querier, device, who, since string) (after func(), err error) {
	s.mu.Lock()
	a, ok := s.l[device]
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+device); err != nil {
		return nil, err
	}
	if err := s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "agent: revoke", Object: auditlog.Text(a.User), OK: true, Detail: "device " + device + ", on removing it from the inventory"}); err != nil {
		return nil, err
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		newer := maps.Clone(s.l)
		delete(newer, device)
		s.dirty = s.write(newer) != nil // the collector no longer takes it; the broker, once it can be written
		t := s.now().UTC()
		a.Revoked = &t
		s.l, s.revoked[device] = newer, a
	}, nil
}

// Pending reports that the host has not acknowledged the last agents.json (applied.json is missing, unreadable or for another one).
func (s *Service) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending()
}

func (s *Service) pending() bool {
	if s.folder == "" {
		s.acknowledged()
		return false
	}
	if s.dirty {
		s.dirty = s.write(s.l) != nil
	}
	var x struct {
		Changed string `json:"changed"`
	}
	d, err := os.ReadFile(filepath.Join(s.folder, Applied))
	if s.dirty || err != nil || json.Unmarshal(d, &x) != nil || x.Changed != s.written {
		return true
	}
	clear(s.revoked)
	s.acknowledged()
	return false
}

// acknowledged: with the acknowledgement in sight, the current credentials that were waiting are applied from now on.
func (s *Service) acknowledged() {
	for eq := range s.l {
		if _, there := s.applied[eq]; !there {
			s.applied[eq] = s.now().UTC()
		}
	}
}

// Revoked returns one that was revoked and the broker has not acknowledged yet.
func (s *Service) Revoked(device string) (Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending()
	a, ok := s.revoked[device]
	return a, ok
}

// write writes <folder>/agents.json whole or not at all (temporary file and rename, which is what the host watches).
func (s *Service) write(l map[string]Agent) error {
	type one struct {
		User string `json:"user"`
		Hash string `json:"hash"`
	}
	t := s.now().UTC()
	if e, err := time.Parse(time.RFC3339Nano, s.written); err == nil && !t.After(e) {
		t = e.Add(time.Microsecond) // each file with its own «changed»: it is what the host acknowledges
	}
	x := struct {
		Changed string `json:"changed"`
		Agents  []one  `json:"agents"`
	}{Changed: t.Format(time.RFC3339Nano), Agents: []one{}}
	for _, a := range l {
		x.Agents = append(x.Agents, one{a.User, a.hash})
	}
	slices.SortFunc(x.Agents, func(a, b one) int { return strings.Compare(a.User, b.User) })
	d, err := json.Marshal(x)
	if err != nil {
		return err
	}
	var passwd, acl strings.Builder // the core sets the topic: even if the credential were taken, it only reaches its own
	for _, a := range x.Agents {
		passwd.WriteString(a.User + ":" + a.Hash + "\n")
		acl.WriteString("user " + a.User + "\ntopic write " + Topic(a.User) + "\ntopic write tonatiuh/agente/" + a.User + "/estado\n") // v1 until 1.0
	}
	// the ACL and passwd before agents.json: what the host watches (and its acknowledgement) always sees what mosquitto will read
	for _, x := range []struct {
		n    string
		d    []byte
		mode os.FileMode
	}{{n: ACL, d: []byte(acl.String()), mode: 0o640}, {n: Passwd, d: []byte(passwd.String()), mode: 0o640}, {n: File, d: d, mode: 0o640}} {
		if err := s.set(x.n, x.d, x.mode); err != nil {
			return err
		}
	}
	s.written = x.Changed
	return nil
}

// set writes a file of the folder whole or not at all (temporary file and rename).
func (s *Service) set(name string, d []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(s.folder, ".agents-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), filepath.Join(s.folder, name)); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

// newOne returns a new password (32 random bytes: 43 characters) and its hash.
func newOne() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	out := make([]byte, 12)
	_, _ = rand.Read(out)
	c := base64.RawURLEncoding.EncodeToString(b)
	return c, hash(c, out, iterations)
}

// hash is PBKDF2-SHA512 in mosquitto 2.x's $7$ format: $7$<iterations>$<base64 salt>$<base64 hash>.
func hash(c string, out []byte, n int) string {
	h, _ := pbkdf2.Key(sha512.New, c, out, n, 64)
	return "$7$" + strconv.Itoa(n) + "$" + base64.StdEncoding.EncodeToString(out) + "$" + base64.StdEncoding.EncodeToString(h)
}

// Matches reports whether that password is the one of that hash.
func Matches(c, h string) bool {
	p := strings.Split(h, "$")
	if len(p) != 5 || p[1] != "7" {
		return false
	}
	n, err := strconv.Atoi(p[2])
	out, e2 := base64.StdEncoding.DecodeString(p[3])
	if err != nil || e2 != nil || n < 1 || n > 1_000_000 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hash(c, out, n)), []byte(h)) == 1
}
