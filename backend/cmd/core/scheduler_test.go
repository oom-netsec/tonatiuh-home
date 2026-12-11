package main

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/events"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/server"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/versions"
)

type fakeExecutor struct{}

func (fakeExecutor) Request(_ context.Context, method, rpath string, data, destination any) error {
	if x, es := data.(orders.NewPermission); es {
		x.Created = time.Now().UTC()
		*destination.(*orders.Permission) = x.Permission
	}
	if e, es := destination.(*orders.State); es {
		*e = orders.State{ID: strings.TrimPrefix(rpath, "/actions/"), Action: "bounce", Phase: orders.Done}
	}
	return nil
}

// What startup wires together: who may, who is told, how it closes and what is recovered.
func TestJoinedScheduler(t *testing.T) {
	ctx, end := context.WithCancel(context.Background())
	d := t.TempDir()
	n, err := open(config{Data: d, Hosts: []string{"x"}, Anchor: filepath.Join(d, "anchor"), Timezone: "Asia/Kolkata"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s, err := server.New(server.Config{Hosts: []string{"x"}, TrustedProxies: []netip.Prefix{}, Timezone: n.timezone, Now: time.Now}, n.log)
	if err != nil {
		t.Fatal(err)
	}
	s.Actions = actions.New(ctx, fakeExecutor{}, n.operations, n.bit, time.Now, n.log, func(orders.State) {})
	t.Cleanup(func() { end(); s.Actions.Wait(); n.closeFn() })
	center := events.New(func(bool) {})
	f, _ := center.Open("s", "s", "", true, true)
	sw, err := versions.New(ctx, n.operations, time.Now, n.log)
	if err != nil {
		t.Fatal(err)
	}
	n.scheduler(context.Background(), s, center, func(string) {}, sw)
	p := "a long password"
	c, err := n.ses.Create(ctx, sessions.Data{User: "jefe", Name: "j", Role: sessions.Admin, Password: &p}, "x", "x")
	if err != nil {
		t.Fatal(err)
	}
	if si, err := s.Scheduler.IsAdmin(ctx, c.ID); err != nil || !si {
		t.Fatal(si, err)
	}
	if si, _ := s.Scheduler.IsAdmin(ctx, "nadie"); si {
		t.Fatal("anyone can")
	}
	x, err := s.Scheduler.Create(ctx, scheduled.Scheduled{Action: "bounce", Port: "Gi0/9", When: scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"monday"}}, Who: "jefe", Account: c.ID}, "1", true)
	if err != nil {
		t.Fatal(err)
	}
	if e := <-f.C; !e.Para("s", false) || e.Para("s", true) {
		t.Fatal("the wall gets it, or nobody")
	}
	if n.ses == nil || s.Sets == nil {
		t.Fatal("no panels")
	}
	// one was left in progress: on start it continues, and its end is recorded
	id := "0197a000-0000-7000-8000-000000000061"
	if err := n.operations.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, detail, start, who, since) VALUES (?,'bounce','Gi0/9','in_progress','',?,'jefe','')", id, time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE settings SET value = json_set(value, '$.runs', json(?)) WHERE key = ?", `[{"n":1,"due":"2026-12-01T10:00:00Z","when":null,"result":"in_progress","action":"`+id+`","reason":""}]`, "scheduled_change "+x.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := recover(ctx, s); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if y, err := s.Scheduler.Una(ctx, x.ID); err == nil && y.Runs[0].Result == scheduled.Done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("how it ended was not recorded")
}

func TestLayoutAsksStoppedCore(t *testing.T) {
	d := t.TempDir()
	n, err := open(config{Data: d, Hosts: []string{"x"}, Anchor: filepath.Join(d, "anchor"), Timezone: "UTC"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer n.closeFn()
	k, err := bootstrap.Lock(d, false)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(d, "home.yaml")
	if err := os.WriteFile(home, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := n.layout(home, d); err == nil || !strings.Contains(err.Error(), "stop the core") {
		t.Fatal("with the core running", err)
	}
	k.Close()
	if err := n.layout(home, d); err != nil && strings.Contains(err.Error(), "stop the core") {
		t.Fatal(err)
	}
}
