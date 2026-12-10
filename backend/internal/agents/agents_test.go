package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/migrations"
)

// The hash is PBKDF2-SHA512 in mosquitto's $7$ format (reference value taken with Python hashlib).
func TestHashHowMosquitto(t *testing.T) {
	const want = "$7$10000$MDEyMzQ1Njc4OWFi$LVkQoV4Jwwyufd0M07FIqHQOg0xR6Wf6pvYTK2oUTxOVoIlay5i5/f88l66f2TKrfZoA78E7srci2oFgTjBxdQ=="
	if h := hash("contrasena-de-prueba", []byte("0123456789ab"), 10000); h != want {
		t.Fatal(h)
	}
}

func newer(t *testing.T) (*Service, string, *auditlog.AuditLog) {
	t.Helper()
	d := t.TempDir()
	op, err := db.Open(t.Context(), filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { op.Close() })
	bit := auditlog.New(op, filepath.Join(d, "anchor"), time.Now)
	folder := filepath.Join(d, "agents")
	os.MkdirAll(folder, 0o700)
	s, err := New(t.Context(), op, bit, folder, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return s, folder, bit
}

type file struct {
	Changed time.Time
	Agents  []struct{ User, Hash string }
}

func read(t *testing.T, folder string) file {
	t.Helper()
	var a file
	d, err := os.ReadFile(filepath.Join(folder, File))
	if err != nil || json.Unmarshal(d, &a) != nil {
		t.Fatal(string(d), err)
	}
	return a
}

const device = "0197a000-0000-7000-8000-00000000a1b2"

func TestEnrollRotateRevoke(t *testing.T) {
	s, folder, _ := newer(t)
	a, keyName, err := s.Create(t.Context(), device, "jefe", "192.0.2.9")
	if err != nil || a.User != "agente-0197a00000007000800000000000a1b2" || len(keyName) < 32 || a.Topic != "tonatiuh/agent/agente-0197a00000007000800000000000a1b2/state" {
		t.Fatal(a, err)
	}
	f := read(t, folder)
	if len(f.Agents) != 1 || f.Agents[0].User != a.User || !regexp.MustCompile(`^\$7\$10000\$[A-Za-z0-9+/=]{16}\$[A-Za-z0-9+/=]{88}$`).MatchString(f.Agents[0].Hash) {
		t.Fatalf("%+v", f)
	}
	d, _ := os.ReadFile(filepath.Join(folder, File))
	if strings.Contains(string(d), keyName) {
		t.Fatal("the password is in the file")
	}
	if _, _, err := s.Create(t.Context(), device, "jefe", "192.0.2.9"); fault.From(err) == nil || fault.From(err).HTTP != 409 {
		t.Fatal("twice:", err)
	}
	if x, ok := s.From(device); !ok || x.Rotated != nil || !Matches(keyName, x.hash) {
		t.Fatal(x)
	}
	if o := s.Orders(); len(o) != 1 || o[0].User != a.User || o[0].Device != device {
		t.Fatal("the collector knows whose it is:", o)
	}
	_, other, err := s.Rotate(t.Context(), device, "jefe", "192.0.2.9")
	if err != nil || other == keyName {
		t.Fatal(err)
	}
	if x, _ := s.From(device); x.Rotated == nil || Matches(keyName, x.hash) || !Matches(other, x.hash) || read(t, folder).Agents[0].Hash != x.hash {
		t.Fatal("the previous one still works")
	}
	if err := s.Revoke(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.From(device); ok || len(read(t, folder).Agents) != 0 {
		t.Fatal("sigue")
	}
	if len(s.Orders()) != 0 {
		t.Fatal("revoked: out of the orders at once")
	}
	if err := s.Revoke(t.Context(), device, "jefe", "192.0.2.9"); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Fatal(err)
	}
	if _, _, err := s.Rotate(t.Context(), device, "jefe", "192.0.2.9"); fault.From(err) == nil || fault.From(err).HTTP != 404 {
		t.Fatal(err)
	}
}

func TestLimitAndWithoutFolder(t *testing.T) {
	s, _, _ := newer(t)
	for i := range Max {
		if _, _, err := s.Create(t.Context(), fmt.Sprintf("0197a000-0000-7000-8000-%012d", i), "jefe", "x"); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, _, err := s.Create(t.Context(), device, "jefe", "x"); fault.From(err) == nil || fault.From(err).Text.Key != "error.agent.limit" {
		t.Fatal(err)
	}
	s.folder = filepath.Join(t.TempDir(), "no-existe")
	if err := s.Revoke(t.Context(), fmt.Sprintf("0197a000-0000-7000-8000-%012d", 0), "jefe", "x"); fault.From(err) == nil || fault.From(err).HTTP != 503 {
		t.Fatal("without being able to write the file nothing changes:", err)
	}
	if _, ok := s.From(fmt.Sprintf("0197a000-0000-7000-8000-%012d", 0)); !ok {
		t.Fatal("revoked without telling the broker")
	}
}

// The host acknowledges in applied.json (Release): until its «changed» is the last one the core wrote, the broker is pending.
func ack(t *testing.T, folder, changed string) {
	t.Helper()
	d, _ := json.Marshal(map[string]string{"changed": changed, "applied": "2026-12-02T18:00:00Z"})
	if err := os.WriteFile(filepath.Join(folder, Applied), d, 0o600); err != nil {
		t.Fatal(err)
	}
}

func changed(t *testing.T, folder string) string {
	t.Helper()
	var x struct{ Changed string }
	d, _ := os.ReadFile(filepath.Join(folder, File))
	if json.Unmarshal(d, &x) != nil || x.Changed == "" {
		t.Fatal(string(d))
	}
	return x.Changed
}

func TestAckOfHost(t *testing.T) {
	s, folder, _ := newer(t)
	if !s.Pending() {
		t.Fatal("without acknowledgement, pending")
	}
	ack(t, folder, changed(t, folder))
	if s.Pending() {
		t.Fatal("acusado")
	}
	if _, _, err := s.Create(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if !s.Pending() {
		t.Fatal("the enrollment, pending until its acknowledgement")
	}
	ack(t, folder, changed(t, folder))
	if err := s.Revoke(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if len(s.Orders()) != 0 {
		t.Fatal("the collector drops it at once")
	}
	r, there := s.Revoked(device)
	if !there || r.Revoked == nil || !s.Pending() {
		t.Fatal("revoked, pending on the broker:", r, there)
	}
	os.WriteFile(filepath.Join(folder, Applied), []byte("{roto"), 0o600)
	if !s.Pending() {
		t.Fatal("an unreadable acknowledgement does not count")
	}
	ack(t, folder, changed(t, folder))
	if _, there := s.Revoked(device); there || s.Pending() {
		t.Fatal("with the acknowledgement, it is no longer reported")
	}
}

// When the device is retired or deleted, its credential goes in the same transaction.
func TestRemoveSameInTransaction(t *testing.T) {
	s, folder, _ := newer(t)
	if _, _, err := s.Create(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	var after func()
	err := s.b.Tx(t.Context(), func(tx db.Querier) (err error) {
		after, err = s.RemoveIn(t.Context(), tx, device, "jefe", "192.0.2.9")
		return err
	})
	if err != nil || after == nil {
		t.Fatal(err)
	}
	after()
	if _, there := s.From(device); there || len(read(t, folder).Agents) != 0 || len(s.Orders()) != 0 {
		t.Fatal("sigue")
	}
	if _, there := s.Revoked(device); !there {
		t.Fatal("reported as revoked until the acknowledgement")
	}
	if d, err := s.RemoveIn(t.Context(), nil, "0197a000-0000-7000-8000-00000000ffff", "jefe", ""); err != nil || d != nil {
		t.Fatal("without an agent it does nothing", err)
	}
}

// Audit 0.3: rotating a credential didn't mark it pending, so the agent was shown as working while the broker still had the old one.
func TestRotatePendingRemains(t *testing.T) {
	s, folder, _ := newer(t)
	if _, _, err := s.Create(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	ack(t, folder, changed(t, folder))
	if o := s.Orders(); len(o) != 1 || o[0].Pending || s.Pending() {
		t.Fatal("acknowledged:", o)
	}
	if _, _, err := s.Rotate(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if o := s.Orders(); len(o) != 1 || !o[0].Pending || !s.Pending() {
		t.Fatal("rotated: pending until the host acknowledges the new credential:", o)
	}
}
