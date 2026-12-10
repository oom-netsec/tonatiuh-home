package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
)

// When the core restarts, the acknowledgement there is the old one (the file is rewritten at startup and stays pending).
// Agents that already existed keep counting from their enrollment; without this, each restart leaves all of them without data until another acknowledgement.
func TestRestartWithOldAck(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	b, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	folder := filepath.Join(d, "agents")
	os.MkdirAll(folder, 0o700)
	bit := auditlog.New(b, "", clock)
	s, err := New(ctx, b, bit, folder, clock)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Create(ctx, "0197a000-0000-7000-8000-00000000a1b2", "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	var x struct{ Changed string }
	j, _ := os.ReadFile(filepath.Join(folder, File))
	json.Unmarshal(j, &x)
	ack, _ := json.Marshal(map[string]string{"changed": x.Changed, "applied": "2026-12-02T12:00:00Z"})
	os.WriteFile(filepath.Join(folder, Applied), ack, 0o600)
	if o := s.Orders(); len(o) != 1 || o[0].Pending {
		t.Fatal("acusada:", o)
	}
	now = now.Add(time.Hour)
	s, err = New(ctx, b, bit, folder, clock) // the core starts again: it rewrites agents.json, the acknowledgement is the old one
	if err != nil {
		t.Fatal(err)
	}
	if o := s.Orders(); len(o) != 1 || o[0].Pending || !o[0].Since.Equal(a.Created) {
		t.Fatal("after restarting it was left without data:", o)
	}
}
