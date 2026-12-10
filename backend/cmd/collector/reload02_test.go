package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
)

func runningFromTest(t *testing.T, cfg string) (*running, string) {
	t.Helper()
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "store"), 0o700)
	settings := filepath.Join(d, "settings.json")
	os.WriteFile(settings, []byte(`{"speed": false}`), 0o640)
	cfg = strings.Replace(cfg, "{", `{"store": "`+filepath.Join(d, "store")+`", "settings": "`+settings+`", `, 1)
	cfg = strings.Replace(cfg, ", }", "}", 1)
	r := filepath.Join(d, "collector.json")
	os.WriteFile(r, []byte(cfg), 0o600)
	m := collector.New(slog.New(slog.DiscardHandler), false, time.Now, func(context.Context, reading.Batch) (reading.Orders, error) { return reading.Orders{}, nil })
	ctx, end := context.WithCancel(context.Background())
	ready := make(chan struct{})
	go func() { m.Run(ctx, nil); close(ready) }()
	t.Cleanup(func() { end(); <-ready })
	v, err := newInRunning(slog.New(slog.DiscardHandler), r, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	for v.review(); ; time.Sleep(time.Millisecond) { // Run has already taken its context
		if e := byID(v); e["host"].Armed != nil {
			break
		}
		v.review()
	}
	return v, d
}

func byID(v *running) map[string]collector.ConnectorState {
	r := map[string]collector.ConnectorState{}
	for _, e := range v.States() {
		r[e.ID] = e
	}
	return r
}

// 0.2: the collector rebuilds only the connector whose block (or secret) changed, without restarting.
func TestReloadHotIn(t *testing.T) {
	v, d := runningFromTest(t, `{"printer": {"ip": "192.0.2.6"}}`)
	e := byID(v)
	if e["ipp"].State != "running" || e["ipp"].Block != nil || e["speedtest"].State != "off" || e["host"].State != "running" {
		t.Fatalf("%+v", e)
	}
	if h := v.Legacy(); len(h) != 1 || h["ipp"]["printer.ip"] != "192.0.2.6" {
		t.Fatal(h)
	}
	host := *e["host"].Armed

	// Migrated: collector.json no longer rules the reading side; tplink has a block, but its password is missing.
	changed := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{
		"tplink": {Fields: map[string]any{"tplink.url": "http://192.0.2.7"}, Changed: changed, Who: "ana"}}); err != nil {
		t.Fatal(err)
	}
	v.review()
	e = byID(v)
	if e["ipp"].State != "off" || e["tplink"].State != "incomplete" || !slices.Equal(e["tplink"].Missing, []string{"TPLINK_PASSWORD"}) {
		t.Fatalf("%+v %+v", e["ipp"], e["tplink"])
	}
	if e["tplink"].Block == nil || !e["tplink"].Block.Equal(changed) || e["tplink"].Armed == nil || !e["host"].Armed.Equal(host) {
		t.Fatalf("only the ones that changed are rebuilt: %+v %+v", e["tplink"], e["host"])
	}
	if err := v.ChangeSecrets(map[string]*string{"TPLINK_PASSWORD": new("c")}); err != nil {
		t.Fatal(err)
	}
	if !v.Set()["TPLINK_PASSWORD"] {
		t.Fatal(v.Set())
	}
	v.review()
	if e = byID(v); e["tplink"].State != "running" || !e["host"].Armed.Equal(host) {
		t.Fatalf("%+v", e["tplink"])
	}
	// Saying yes to the speed test with the collector running turns it on (before, at the next start).
	os.WriteFile(filepath.Join(d, "settings.json"), []byte(`{"speed": true}`), 0o640)
	v.review()
	if e = byID(v); e["speedtest"].State != "running" {
		t.Fatalf("%+v", e["speedtest"])
	}
	j, _ := json.Marshal(v.States())
	if strings.Contains(string(j), `"c"`) {
		t.Fatal("a secret in the states")
	}
}

// Test: a reading with the proposed block, without saving it; what is missing is said and the secrets don't come out.
func TestTestABlock(t *testing.T) {
	v, d := runningFromTest(t, `{}`)
	p := v.RunTest(context.Background(), "host", map[string]any{}, nil)
	if !p.OK || len(p.Read) != 1 || p.Read[0].Source != "host" || p.Error != nil {
		t.Fatalf("%+v: %s", p, deref(p.Error))
	}
	p = v.RunTest(context.Background(), "tplink", map[string]any{"tplink.url": "http://192.0.2.7"}, map[string]*string{"TPLINK_USER": new("muy-secreto")})
	if p.OK || p.Error == nil || *p.Error != "missing TPLINK_PASSWORD" {
		t.Fatalf("%+v: %s", p, deref(p.Error))
	}
	if _, err := os.Stat(filepath.Join(d, connector.BlocksFile)); err == nil {
		t.Fatal("testing does not save")
	}
	if v.Set()["TPLINK_USER"] {
		t.Fatal("testing does not save secrets")
	}
	p = v.RunTest(context.Background(), "nadie", nil, nil)
	if p.OK || p.Error == nil {
		t.Fatalf("%+v", p)
	}
}

func TestCountAndVersion(t *testing.T) {
	n, view := count(map[string]any{"version": "1.2", "clients": []any{1, 2, 3}, "others": []any{1}})
	if n == nil || *n != 3 || view == nil || *view != "1.2" {
		t.Fatal(n, view)
	}
	if n, view := count([]any{1, 2}); n == nil || *n != 2 || view != nil {
		t.Fatal(n, view)
	}
	if n, view := count(map[string]any{"temperature": 40}); n != nil || view != nil {
		t.Fatal(n, view)
	}
}

// cameraSources is valid in the block of any camera connector that asks for it (tapo or dahua): the module is one, tapo builds it with all of them.
func TestSourcesCamerasOfTapoAndDahua(t *testing.T) {
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	fields, changed := camerasOf(map[string]connector.Block{
		"tapo":  {Fields: map[string]any{"cameraSources": map[string]any{"a": "rtsp://192.0.2.8:8554/a"}}, Changed: c},
		"dahua": {Fields: map[string]any{"cameraSources": map[string]any{"b": "rtsp://192.0.2.9:8554/b"}}, Changed: c.Add(time.Hour)}})
	if f := fields["cameraSources"].(map[string]any); len(f) != 2 || changed == nil || !changed.Equal(c.Add(time.Hour)) {
		t.Fatal(fields, changed)
	}
	if fields, changed := camerasOf(map[string]connector.Block{"ipp": {}}); fields != nil || changed != nil {
		t.Fatal("without camera blocks, tapo goes without a block", fields)
	}

	v, d := runningFromTest(t, `{"go2rtc": "http://127.0.0.1:1"}`)
	write := func(b map[string]connector.Block) {
		if err := connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), b); err != nil {
			t.Fatal(err)
		}
		v.review()
	}
	write(map[string]connector.Block{})
	before := *byID(v)["tapo"].Armed
	write(map[string]connector.Block{"dahua": {Fields: map[string]any{"cameraSources": map[string]any{"0197a000-0000-7000-8000-000000000001": "rtsp://127.0.0.1:8554/b"}}, Changed: c}})
	if e := byID(v); e["tapo"].Armed.Equal(before) || e["tapo"].State != "running" || e["dahua"].State != "running" {
		t.Fatalf("dahua's block rebuilds the camera module: %+v %+v", e["tapo"], e["dahua"])
	}
}

// Audit 0.2: a block dropped during migration is not built (#5); a panic while building stays in its connector (#7); a hung test that
// does not honour ctx does not let another one be launched on top (#8).
func TestBuildWithCareful(t *testing.T) {
	v, d := runningFromTest(t, `{}`)
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{
		"ipp": {Fields: map[string]any{"printer.ip": "192.0.2.6"}, Changed: c, Dropped: "Did not pass the migration"}})
	v.review()
	if e := byID(v)["ipp"]; e.State != "off" {
		t.Fatalf("dropped: %+v", e)
	}

	ipp := builders["ipp"]
	defer func() { builders["ipp"] = ipp }()
	builders["ipp"] = builder{func(config) bool { return true }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		panic("it broke")
	}}
	connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{"ipp": {Fields: map[string]any{"printer.ip": "192.0.2.6"}, Changed: c}})
	v.review()
	if e := byID(v); e["ipp"].State != "incomplete" || !strings.Contains(e["ipp"].Failed, "it broke") || e["host"].State != "running" {
		t.Fatalf("%+v", e["ipp"])
	}
	if p := v.RunTest(context.Background(), "ipp", map[string]any{"printer.ip": "192.0.2.6"}, nil); p.OK || p.Error == nil || !strings.Contains(*p.Error, "it broke") {
		t.Fatalf("%+v", p)
	}

	loose := make(chan struct{})
	builders["ipp"] = builder{func(config) bool { return true }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: "printer", Read: func(context.Context, reading.Orders) (any, error) { <-loose; return 1, nil }}}, nil // does not honour ctx
	}}
	before := testWait
	testWait = 50 * time.Millisecond
	defer func() { testWait = before }()
	if p := v.RunTest(context.Background(), "ipp", nil, nil); !p.Time {
		t.Fatalf("%+v", p)
	}
	if p := v.RunTest(context.Background(), "ipp", nil, nil); p.Error == nil || !strings.Contains(*p.Error, "hung") {
		t.Fatalf("with the previous one hung: %+v", p)
	}
	close(loose)
	for end := time.Now().Add(5 * time.Second); v.hung.Load() > 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	if p := v.RunTest(context.Background(), "ipp", nil, nil); !p.OK {
		t.Fatalf("the hung one has finished: %+v", p)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// A test's reading counts as hung only if it is really still alive: one that delivered and stops when told (a Run module takes a
// moment) is done when readA returns, so the next test is not refused with «a previous test is still hung» (it was, under load).
func TestReadAWaitsForAModuleThatStops(t *testing.T) {
	v, _ := runningFromTest(t, `{}`)
	stops := collector.Module{Source: "x", Run: func(ctx context.Context, _ func() reading.Orders, deliver func(any, error)) error {
		deliver(1, nil)
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // a well-behaved module closing its connection
		return nil
	}}
	if _, err := v.readA(context.Background(), stops); err != nil || v.hung.Load() != 0 {
		t.Fatal(err, v.hung.Load())
	}
	stuck := make(chan struct{})
	defer close(stuck)
	ignores := collector.Module{Source: "y", Run: func(_ context.Context, _ func() reading.Orders, deliver func(any, error)) error {
		deliver(1, nil)
		<-stuck // ignores its context: really hung
		return nil
	}}
	if _, err := v.readA(context.Background(), ignores); err != nil || v.hung.Load() != 1 {
		t.Fatal("one that ignores its context is still counted", err, v.hung.Load())
	}
}
