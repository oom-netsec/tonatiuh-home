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
	if x, is := data.(orders.NewPermission); is {
		x.Created = time.Now().UTC()
		*destination.(*orders.Permission) = x.Permission
	}
	if e, is := destination.(*orders.State); is {
		*e = orders.State{ID: strings.TrimPrefix(rpath, "/acciones/"), Action: "bounce", Phase: orders.Done}
	}
	return nil
}

// Lo que el arranque une: quién puede, a quién se avisa, cómo se cierra y qué se recupera.
func TestJoinedScheduler(t *testing.T) {
	ctx, end := context.WithCancel(context.Background())
	d := t.TempDir()
	n, err := open(config{Data: d, Hosts: []string{"x"}, Anchor: filepath.Join(d, "ancla"), Timezone: "Etc/GMT+6"}, slog.New(slog.DiscardHandler))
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
	p := "una contraseña larga"
	c, err := n.ses.Create(ctx, sessions.Data{User: "jefe", Name: "j", Role: sessions.Admin, Password: &p}, "x", "x")
	if err != nil {
		t.Fatal(err)
	}
	if yes, err := s.Scheduler.IsAdmin(ctx, c.ID); err != nil || !yes {
		t.Fatal(yes, err)
	}
	if yes, _ := s.Scheduler.IsAdmin(ctx, "nadie"); yes {
		t.Fatal("cualquiera puede")
	}
	x, err := s.Scheduler.Create(ctx, scheduled.Scheduled{Action: "bounce", Port: "Gi0/9", When: scheduler.When{Type: "semanal", Hour: "04:00", Days: []string{"lunes"}}, Who: "jefe", Account: c.ID}, "1", true)
	if err != nil {
		t.Fatal(err)
	}
	if e := <-f.C; !e.For("s", false) || e.For("s", true) {
		t.Fatal("la pared lo recibe, o nadie")
	}
	if n.ses == nil || s.Sets == nil {
		t.Fatal("sin paneles")
	}
	// quedó una en curso: al arrancar se sigue, y su final se apunta
	id := "0197a000-0000-7000-8000-000000000061"
	if err := n.operations.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES (?,'bounce','Gi0/9','en_curso','',?,'jefe','')", id, time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE ajustes SET valor = json_set(valor, '$.corridas', json(?)) WHERE clave = ?", `[{"n":1,"tocaba":"2026-12-01T10:00:00Z","cuando":null,"resultado":"en_curso","accion":"`+id+`","motivo":""}]`, "programada "+x.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := recover(ctx, s); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if and, err := s.Scheduler.A(ctx, x.ID); err == nil && and.Runs[0].Result == scheduled.Done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no se apuntó cómo acabó")
}

func TestLayoutAsksStoppedCore(t *testing.T) {
	d := t.TempDir()
	n, err := open(config{Data: d, Hosts: []string{"x"}, Anchor: filepath.Join(d, "ancla"), Timezone: "UTC"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer n.closeFn()
	k, err := bootstrap.Lock(d, false)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(d, "casa.yaml")
	if err := os.WriteFile(home, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := n.layout(home, d); err == nil || !strings.Contains(err.Error(), "detén el núcleo") {
		t.Fatal("con el núcleo corriendo", err)
	}
	k.Close()
	if err := n.layout(home, d); err != nil && strings.Contains(err.Error(), "detén el núcleo") {
		t.Fatal(err)
	}
}
