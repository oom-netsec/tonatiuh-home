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
	os.MkdirAll(filepath.Join(d, "almacen"), 0o700)
	settings := filepath.Join(d, "ajustes.json")
	os.WriteFile(settings, []byte(`{"velocidad": false}`), 0o640)
	cfg = strings.Replace(cfg, "{", `{"almacen": "`+filepath.Join(d, "almacen")+`", "ajustes": "`+settings+`", `, 1)
	cfg = strings.Replace(cfg, ", }", "}", 1)
	r := filepath.Join(d, "recolector.json")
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
	for v.review(); ; time.Sleep(time.Millisecond) { // Correr ya tomó su contexto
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

// 0.2: el recolector rearma solo el conector cuyo bloque (o secreto) cambió, sin reiniciarse.
func TestReloadHotIn(t *testing.T) {
	v, d := runningFromTest(t, `{"impresora": {"ip": "192.0.2.6"}}`)
	e := byID(v)
	if e["ipp"].State != "corre" || e["ipp"].Block != nil || e["velocidad"].State != "apagado" || e["host"].State != "corre" {
		t.Fatalf("%+v", e)
	}
	if h := v.Legacy(); len(h) != 1 || h["ipp"]["impresora.ip"] != "192.0.2.6" {
		t.Fatal(h)
	}
	host := *e["host"].Armed

	// Migrado: recolector.json ya no manda en lo de lectura; tplink tiene bloque, pero le falta su contraseña.
	changed := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{
		"tplink": {Fields: map[string]any{"tplink.url": "http://192.0.2.7"}, Changed: changed, Who: "ana"}}); err != nil {
		t.Fatal(err)
	}
	v.review()
	e = byID(v)
	if e["ipp"].State != "apagado" || e["tplink"].State != "incompleto" || !slices.Equal(e["tplink"].Missing, []string{"TPLINK_CONTRASENA"}) {
		t.Fatalf("%+v %+v", e["ipp"], e["tplink"])
	}
	if e["tplink"].Block == nil || !e["tplink"].Block.Equal(changed) || e["tplink"].Armed == nil || !e["host"].Armed.Equal(host) {
		t.Fatalf("solo se rearman los que cambiaron: %+v %+v", e["tplink"], e["host"])
	}
	if err := v.ChangeSecrets(map[string]*string{"TPLINK_CONTRASENA": new("c")}); err != nil {
		t.Fatal(err)
	}
	if !v.Set()["TPLINK_CONTRASENA"] {
		t.Fatal(v.Set())
	}
	v.review()
	if e = byID(v); e["tplink"].State != "corre" || !e["host"].Armed.Equal(host) {
		t.Fatalf("%+v", e["tplink"])
	}
	// Decir que sí a velocidad con el recolector corriendo la enciende (antes, hasta el siguiente arranque).
	os.WriteFile(filepath.Join(d, "ajustes.json"), []byte(`{"velocidad": true}`), 0o640)
	v.review()
	if e = byID(v); e["velocidad"].State != "corre" {
		t.Fatalf("%+v", e["velocidad"])
	}
	j, _ := json.Marshal(v.States())
	if strings.Contains(string(j), `"c"`) {
		t.Fatal("un secreto en los estados")
	}
}

// Probar: una lectura con el bloque propuesto, sin guardarlo; lo que falta se dice y los secretos no salen.
func TestTestABlock(t *testing.T) {
	v, d := runningFromTest(t, `{}`)
	p := v.RunTest(context.Background(), "host", map[string]any{}, nil)
	if !p.OK || len(p.Read) != 1 || p.Read[0].Source != "host" || p.Error != nil {
		t.Fatalf("%+v", p)
	}
	p = v.RunTest(context.Background(), "tplink", map[string]any{"tplink.url": "http://192.0.2.7"}, map[string]*string{"TPLINK_USUARIO": new("muy-secreto")})
	if p.OK || p.Error == nil || *p.Error != "falta TPLINK_CONTRASENA" {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(filepath.Join(d, connector.BlocksFile)); err == nil {
		t.Fatal("probar no guarda")
	}
	if v.Set()["TPLINK_USUARIO"] {
		t.Fatal("probar no guarda secretos")
	}
	p = v.RunTest(context.Background(), "nadie", nil, nil)
	if p.OK || p.Error == nil {
		t.Fatalf("%+v", p)
	}
}

func TestCountAndVersion(t *testing.T) {
	n, view := count(map[string]any{"version": "1.2", "clientes": []any{1, 2, 3}, "otros": []any{1}})
	if n == nil || *n != 3 || view == nil || *view != "1.2" {
		t.Fatal(n, view)
	}
	if n, view := count([]any{1, 2}); n == nil || *n != 2 || view != nil {
		t.Fatal(n, view)
	}
	if n, view := count(map[string]any{"temperatura": 40}); n != nil || view != nil {
		t.Fatal(n, view)
	}
}

// fuentesCamaras vale en el bloque de cualquier conector de cámaras que la pida (tapo o dahua): el módulo es uno, lo arma tapo con todas.
func TestSourcesCamerasOfTapoAndDahua(t *testing.T) {
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	fields, changed := camerasOf(map[string]connector.Block{
		"tapo":  {Fields: map[string]any{"fuentesCamaras": map[string]any{"a": "rtsp://192.0.2.8:8554/a"}}, Changed: c},
		"dahua": {Fields: map[string]any{"fuentesCamaras": map[string]any{"b": "rtsp://192.0.2.9:8554/b"}}, Changed: c.Add(time.Hour)}})
	if f := fields["fuentesCamaras"].(map[string]any); len(f) != 2 || changed == nil || !changed.Equal(c.Add(time.Hour)) {
		t.Fatal(fields, changed)
	}
	if fields, changed := camerasOf(map[string]connector.Block{"ipp": {}}); fields != nil || changed != nil {
		t.Fatal("sin bloques de cámaras, tapo va sin bloque", fields)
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
	write(map[string]connector.Block{"dahua": {Fields: map[string]any{"fuentesCamaras": map[string]any{"0197a000-0000-7000-8000-000000000001": "rtsp://127.0.0.1:8554/b"}}, Changed: c}})
	if e := byID(v); e["tapo"].Armed.Equal(before) || e["tapo"].State != "corre" || e["dahua"].State != "corre" {
		t.Fatalf("el bloque de dahua rearma el módulo de cámaras: %+v %+v", e["tapo"], e["dahua"])
	}
}

// Auditoría 0.2: un bloque descartado al migrar no se arma (#5); un pánico al armar se queda en su conector (#7); una prueba colgada que
// no respeta ctx no deja lanzar otra encima (#8).
func TestBuildWithCareful(t *testing.T) {
	v, d := runningFromTest(t, `{}`)
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{
		"ipp": {Fields: map[string]any{"impresora.ip": "192.0.2.6"}, Changed: c, Dropped: "No pasó la migración"}})
	v.review()
	if e := byID(v)["ipp"]; e.State != "apagado" {
		t.Fatalf("descartado: %+v", e)
	}

	ipp := builders["ipp"]
	defer func() { builders["ipp"] = ipp }()
	builders["ipp"] = builder{func(config) bool { return true }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		panic("se rompió")
	}}
	connector.WriteBlocks(filepath.Join(d, connector.BlocksFile), map[string]connector.Block{"ipp": {Fields: map[string]any{"impresora.ip": "192.0.2.6"}, Changed: c}})
	v.review()
	if e := byID(v); e["ipp"].State != "incompleto" || !strings.Contains(e["ipp"].Failed, "se rompió") || e["host"].State != "corre" {
		t.Fatalf("%+v", e["ipp"])
	}
	if p := v.RunTest(context.Background(), "ipp", map[string]any{"impresora.ip": "192.0.2.6"}, nil); p.OK || p.Error == nil || !strings.Contains(*p.Error, "se rompió") {
		t.Fatalf("%+v", p)
	}

	loose := make(chan struct{})
	builders["ipp"] = builder{func(config) bool { return true }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: "impresora", Read: func(context.Context, reading.Orders) (any, error) { <-loose; return 1, nil }}}, nil // no respeta ctx
	}}
	before := testWait
	testWait = 50 * time.Millisecond
	defer func() { testWait = before }()
	if p := v.RunTest(context.Background(), "ipp", nil, nil); !p.Time {
		t.Fatalf("%+v", p)
	}
	if p := v.RunTest(context.Background(), "ipp", nil, nil); p.Error == nil || !strings.Contains(*p.Error, "colgada") {
		t.Fatalf("con la anterior colgada: %+v", p)
	}
	close(loose)
	for end := time.Now().Add(5 * time.Second); v.hung.Load() > 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	if p := v.RunTest(context.Background(), "ipp", nil, nil); !p.OK {
		t.Fatalf("ya terminó la colgada: %+v", p)
	}
}
