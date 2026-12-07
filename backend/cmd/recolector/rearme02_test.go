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
	"tonatiuh/backend/internal/recolector"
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
