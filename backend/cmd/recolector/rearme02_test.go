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

	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/registro"
)

func enMarchaDePrueba(t *testing.T, cfg string) (*enMarcha, string) {
	t.Helper()
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "almacen"), 0o700)
	ajustes := filepath.Join(d, "ajustes.json")
	os.WriteFile(ajustes, []byte(`{"velocidad": false}`), 0o640)
	cfg = strings.Replace(cfg, "{", `{"almacen": "`+filepath.Join(d, "almacen")+`", "ajustes": "`+ajustes+`", `, 1)
	cfg = strings.Replace(cfg, ", }", "}", 1)
	r := filepath.Join(d, "recolector.json")
	os.WriteFile(r, []byte(cfg), 0o600)
	m := recolector.Nuevo(slog.New(slog.DiscardHandler), false, time.Now, func(context.Context, lectura.Lote) (lectura.Ordenes, error) { return lectura.Ordenes{}, nil })
	ctx, fin := context.WithCancel(context.Background())
	listo := make(chan struct{})
	go func() { m.Correr(ctx, nil); close(listo) }()
	t.Cleanup(func() { fin(); <-listo })
	v, err := nuevoEnMarcha(slog.New(slog.DiscardHandler), r, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	for v.revisar(); ; time.Sleep(time.Millisecond) { // Correr ya tomó su contexto
		if e := porID(v); e["host"].Armado != nil {
			break
		}
		v.revisar()
	}
	return v, d
}

func porID(v *enMarcha) map[string]recolector.EstadoConector {
	r := map[string]recolector.EstadoConector{}
	for _, e := range v.Estados() {
		r[e.ID] = e
	}
	return r
}

// 0.2: el recolector rearma solo el conector cuyo bloque (o secreto) cambió, sin reiniciarse.
func TestRearmeEnCaliente(t *testing.T) {
	v, d := enMarchaDePrueba(t, `{"impresora": {"ip": "192.0.2.6"}}`)
	e := porID(v)
	if e["ipp"].Estado != "corre" || e["ipp"].Bloque != nil || e["velocidad"].Estado != "apagado" || e["host"].Estado != "corre" {
		t.Fatalf("%+v", e)
	}
	if h := v.Heredados(); len(h) != 1 || h["ipp"]["impresora.ip"] != "192.0.2.6" {
		t.Fatal(h)
	}
	host := *e["host"].Armado

	// Migrado: recolector.json ya no manda en lo de lectura; tplink tiene bloque, pero le falta su contraseña.
	cambiado := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := conector.EscribirBloques(filepath.Join(d, conector.ArchivoBloques), map[string]conector.Bloque{
		"tplink": {Campos: map[string]any{"tplink.url": "http://192.0.2.7"}, Cambiado: cambiado, Quien: "ana"}}); err != nil {
		t.Fatal(err)
	}
	v.revisar()
	e = porID(v)
	if e["ipp"].Estado != "apagado" || e["tplink"].Estado != "incompleto" || !slices.Equal(e["tplink"].Falta, []string{"TPLINK_CONTRASENA"}) {
		t.Fatalf("%+v %+v", e["ipp"], e["tplink"])
	}
	if e["tplink"].Bloque == nil || !e["tplink"].Bloque.Equal(cambiado) || e["tplink"].Armado == nil || !e["host"].Armado.Equal(host) {
		t.Fatalf("solo se rearman los que cambiaron: %+v %+v", e["tplink"], e["host"])
	}
	if err := v.CambiarSecretos(map[string]*string{"TPLINK_CONTRASENA": new("c")}); err != nil {
		t.Fatal(err)
	}
	if !v.Puestos()["TPLINK_CONTRASENA"] {
		t.Fatal(v.Puestos())
	}
	v.revisar()
	if e = porID(v); e["tplink"].Estado != "corre" || !e["host"].Armado.Equal(host) {
		t.Fatalf("%+v", e["tplink"])
	}
	// Decir que sí a velocidad con el recolector corriendo la enciende (antes, hasta el siguiente arranque).
	os.WriteFile(filepath.Join(d, "ajustes.json"), []byte(`{"velocidad": true}`), 0o640)
	v.revisar()
	if e = porID(v); e["velocidad"].Estado != "corre" {
		t.Fatalf("%+v", e["velocidad"])
	}
	j, _ := json.Marshal(v.Estados())
	if strings.Contains(string(j), `"c"`) {
		t.Fatal("un secreto en los estados")
	}
}

// Probar: una lectura con el bloque propuesto, sin guardarlo; lo que falta se dice y los secretos no salen.
func TestProbarUnBloque(t *testing.T) {
	v, d := enMarchaDePrueba(t, `{}`)
	p := v.Probar(context.Background(), "host", map[string]any{}, nil)
	if !p.OK || len(p.Leido) != 1 || p.Leido[0].Fuente != "host" || p.Error != nil {
		t.Fatalf("%+v", p)
	}
	p = v.Probar(context.Background(), "tplink", map[string]any{"tplink.url": "http://192.0.2.7"}, map[string]*string{"TPLINK_USUARIO": new("muy-secreto")})
	if p.OK || p.Error == nil || *p.Error != "falta TPLINK_CONTRASENA" {
		t.Fatalf("%+v", p)
	}
	if _, err := os.Stat(filepath.Join(d, conector.ArchivoBloques)); err == nil {
		t.Fatal("probar no guarda")
	}
	if v.Puestos()["TPLINK_USUARIO"] {
		t.Fatal("probar no guarda secretos")
	}
	p = v.Probar(context.Background(), "nadie", nil, nil)
	if p.OK || p.Error == nil {
		t.Fatalf("%+v", p)
	}
}

func TestConteoYVersion(t *testing.T) {
	n, ver := contar(map[string]any{"version": "1.2", "clientes": []any{1, 2, 3}, "otros": []any{1}})
	if n == nil || *n != 3 || ver == nil || *ver != "1.2" {
		t.Fatal(n, ver)
	}
	if n, ver := contar([]any{1, 2}); n == nil || *n != 2 || ver != nil {
		t.Fatal(n, ver)
	}
	if n, ver := contar(map[string]any{"temperatura": 40}); n != nil || ver != nil {
		t.Fatal(n, ver)
	}
}

// fuentesCamaras vale en el bloque de cualquier conector de cámaras que la pida (tapo o dahua): el módulo es uno, lo arma tapo con todas.
func TestFuentesCamarasDeTapoYDahua(t *testing.T) {
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	campos, cambiado := camarasDe(map[string]conector.Bloque{
		"tapo":  {Campos: map[string]any{"fuentesCamaras": map[string]any{"a": "rtsp://192.0.2.8:8554/a"}}, Cambiado: c},
		"dahua": {Campos: map[string]any{"fuentesCamaras": map[string]any{"b": "rtsp://192.0.2.9:8554/b"}}, Cambiado: c.Add(time.Hour)}})
	if f := campos["fuentesCamaras"].(map[string]any); len(f) != 2 || cambiado == nil || !cambiado.Equal(c.Add(time.Hour)) {
		t.Fatal(campos, cambiado)
	}
	if campos, cambiado := camarasDe(map[string]conector.Bloque{"ipp": {}}); campos != nil || cambiado != nil {
		t.Fatal("sin bloques de cámaras, tapo va sin bloque", campos)
	}

	v, d := enMarchaDePrueba(t, `{"go2rtc": "http://127.0.0.1:1"}`)
	escribir := func(b map[string]conector.Bloque) {
		if err := conector.EscribirBloques(filepath.Join(d, conector.ArchivoBloques), b); err != nil {
			t.Fatal(err)
		}
		v.revisar()
	}
	escribir(map[string]conector.Bloque{})
	antes := *porID(v)["tapo"].Armado
	escribir(map[string]conector.Bloque{"dahua": {Campos: map[string]any{"fuentesCamaras": map[string]any{"0197a000-0000-7000-8000-000000000001": "rtsp://127.0.0.1:8554/b"}}, Cambiado: c}})
	if e := porID(v); e["tapo"].Armado.Equal(antes) || e["tapo"].Estado != "corre" || e["dahua"].Estado != "corre" {
		t.Fatalf("el bloque de dahua rearma el módulo de cámaras: %+v %+v", e["tapo"], e["dahua"])
	}
}

// Auditoría 0.2: un bloque descartado al migrar no se arma (#5); un pánico al armar se queda en su conector (#7); una prueba colgada que
// no respeta ctx no deja lanzar otra encima (#8).
func TestArmarConCuidado(t *testing.T) {
	v, d := enMarchaDePrueba(t, `{}`)
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	conector.EscribirBloques(filepath.Join(d, conector.ArchivoBloques), map[string]conector.Bloque{
		"ipp": {Campos: map[string]any{"impresora.ip": "192.0.2.6"}, Cambiado: c, Descartado: "No pasó la migración"}})
	v.revisar()
	if e := porID(v)["ipp"]; e.Estado != "apagado" {
		t.Fatalf("descartado: %+v", e)
	}

	ipp := armadores["ipp"]
	defer func() { armadores["ipp"] = ipp }()
	armadores["ipp"] = armador{func(config) bool { return true }, func(*slog.Logger, config, map[string]registro.Secreto, casa.Almacen, *salidas) ([]recolector.Modulo, error) {
		panic("se rompió")
	}}
	conector.EscribirBloques(filepath.Join(d, conector.ArchivoBloques), map[string]conector.Bloque{"ipp": {Campos: map[string]any{"impresora.ip": "192.0.2.6"}, Cambiado: c}})
	v.revisar()
	if e := porID(v); e["ipp"].Estado != "incompleto" || !strings.Contains(e["ipp"].Fallo, "se rompió") || e["host"].Estado != "corre" {
		t.Fatalf("%+v", e["ipp"])
	}
	if p := v.Probar(context.Background(), "ipp", map[string]any{"impresora.ip": "192.0.2.6"}, nil); p.OK || p.Error == nil || !strings.Contains(*p.Error, "se rompió") {
		t.Fatalf("%+v", p)
	}

	suelta := make(chan struct{})
	armadores["ipp"] = armador{func(config) bool { return true }, func(*slog.Logger, config, map[string]registro.Secreto, casa.Almacen, *salidas) ([]recolector.Modulo, error) {
		return []recolector.Modulo{{Fuente: "impresora", Leer: func(context.Context, lectura.Ordenes) (any, error) { <-suelta; return 1, nil }}}, nil // no respeta ctx
	}}
	antes := esperaPrueba
	esperaPrueba = 50 * time.Millisecond
	defer func() { esperaPrueba = antes }()
	if p := v.Probar(context.Background(), "ipp", nil, nil); !p.Tiempo {
		t.Fatalf("%+v", p)
	}
	if p := v.Probar(context.Background(), "ipp", nil, nil); p.Error == nil || !strings.Contains(*p.Error, "colgada") {
		t.Fatalf("con la anterior colgada: %+v", p)
	}
	close(suelta)
	for fin := time.Now().Add(5 * time.Second); v.colgadas.Load() > 0 && time.Now().Before(fin); time.Sleep(time.Millisecond) {
	}
	if p := v.Probar(context.Background(), "ipp", nil, nil); !p.OK {
		t.Fatalf("ya terminó la colgada: %+v", p)
	}
}
