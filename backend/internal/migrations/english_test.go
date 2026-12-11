package migrations

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"tonatiuh/backend/internal/db"
)

// upTo is the migration set as a 0.3 install had it: only the files before n.
func upTo(t *testing.T, all fs.FS, n string) fstest.MapFS {
	m := fstest.MapFS{}
	files, err := fs.Glob(all, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f < n {
			d, _ := fs.ReadFile(all, f)
			m[f] = &fstest.MapFile{Data: d}
		}
	}
	return m
}

func exec(t *testing.T, b *db.Base, q string) {
	t.Helper()
	if err := b.Tx(context.Background(), func(tx db.Querier) error { _, err := tx.ExecContext(context.Background(), q); return err }); err != nil {
		t.Fatal(err)
	}
}

func one(t *testing.T, b *db.Base, q string) string {
	t.Helper()
	var s string
	if err := b.Reads().QueryRowContext(context.Background(), q).Scan(&s); err != nil {
		t.Fatal(q, err)
	}
	return s
}

func TestOperationsFrom03(t *testing.T) {
	ctx := context.Background()
	rpath := filepath.Join(t.TempDir(), "operacion.db")
	old, err := db.Open(ctx, rpath, upTo(t, Operations, "0007"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, old, `INSERT INTO usuarios VALUES ('u1', 'ana', 'Ana', 'lector', 1, 'h', NULL, '{"tema":"oro","nivel":"auto","idioma":"es"}', 1);
		INSERT INTO equipos VALUES ('e1', 'Sala', 'camara', 'camara', 'X', 'Ana', 'cocina nueva', 'en_uso', '{"piso":"pb","x":1,"y":2}', '{"regla":"siempre"}', '{"rol":"ap"}', '[{"tipo":"rtsp","ruta":"/x"}]', NULL, 'nuevo', 3);
		INSERT INTO interfaces VALUES ('i1', 'e1', '00:00:5e:00:53:01', 'fija', '192.0.2.9', 0);
		INSERT INTO enlaces VALUES ('l1', 'e1', 'Gi0/1', 'e1', NULL, 'logico', 'descubierto');
		INSERT INTO pisos VALUES ('pb', 0, 'Planta baja', 300, '[]', '[{"nombre":"Sala","x":0,"y":0,"ancho":4,"fondo":3,"puntos":[[0,0]]}]', '{"entrada":[[0,0],[1,1]]}', 400, 300, '{"tipo":"image/png","bytes":10}');
		INSERT INTO revisiones (id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues) VALUES ('r1', 'g1', 1, 'ana', 'equipo', 'e1', 'alta', NULL, '{"nombre":"Sala","etapa":"en_uso"}');
		INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('a1', 'apagar', 'Gi0/9', 'en_curso', '', 1, 'ana', '192.0.2.9');
		INSERT INTO respaldos VALUES ('switch', '20260101-000000', 'x.cfg', 'texto', 1, 1, 'semanal', 's');
		INSERT INTO ajustes VALUES ('red', '{"prefijo":"192.0.2.0/24","dhcpDesde":"192.0.2.100"}'), ('ficha e1', '{"garantia":"2027-01-01"}'), ('acerca desde', '{"version":"v1"}');
		INSERT INTO asientos VALUES (1, '2026-12-01T00:00:00Z', 'ana', '192.0.2.9', 'accion: apagar', 'Gi0/9', NULL, NULL, 1, '', 'h1');
		INSERT INTO diagramas VALUES ('principal', 'Red', 4, '[{"id":"e1","x":1}]', '[{"titulo":"Planta baja","nodos":["e1"]}]');
		INSERT INTO revisiones (id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues) VALUES ('r2', 'g2', 2, 'ana', 'diagrama', 'principal', 'mover', NULL, '{"id":"principal"}');
		INSERT INTO revisiones_podadas VALUES ('diagrama', 'principal', 3);
		INSERT INTO respaldos VALUES ('otro', '20260102-000000', 'nas.bin', 'binario', 1, 1, 'subido', 's');
		INSERT INTO respaldo_intentos VALUES ('otro', 1, 1);
		INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, quien, desde) VALUES ('a2', 'descripcion', 'Gi0/3', 'hecha', 'camara', 'cochera', '', 2, 'ana', '192.0.2.9');
		INSERT INTO ajustes VALUES ('respaldo_fallas otro', '2'), ('paneles ana', '{"piezas":[{"tipo":"cifra","metrica":"net.bajada"},{"tipo":"grafica","metrica":"sw.Gi0/5.entrada"}]}'),
			('plan Gi0/7', '{"corre":{"id":"x1","parte":"aplicar","quien":"ana","desde":"192.0.2.9"}}');`)
	old.Close()

	b, err := db.Open(ctx, rpath, Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for q, want := range map[string]string{
		"SELECT role FROM users":        "viewer",
		"SELECT preferences FROM users": `{"language":"es","level":"auto","theme":"gold"}`,
		"SELECT type || ' ' || icon || ' ' || stage || ' ' || previous_stage FROM devices": "camera camera in_use new",
		"SELECT notes FROM devices":                                                  "cocina nueva",
		"SELECT location FROM devices":                                               `{"floor":"pb","x":1,"y":2}`,
		"SELECT streams FROM devices":                                                `[{"path":"/x","type":"rtsp"}]`,
		"SELECT ip_mode FROM interfaces":                                             "fixed",
		"SELECT type || ' ' || origin FROM links":                                    "logical discovered",
		"SELECT rooms FROM floors":                                                   `[{"depth":3,"name":"Sala","points":[[0,0]],"width":4,"x":0,"y":0}]`,
		"SELECT drawing FROM floors":                                                 `{"entrance":[[0,0],[1,1]]}`,
		"SELECT background FROM floors":                                              `{"bytes":10,"type":"image/png"}`,
		"SELECT object || ' ' || after FROM revisions":                               `device {"name":"Sala","stage":"in_use"}`,
		"SELECT action || ' ' || phase FROM actions":                                 "off in_progress",
		"SELECT type || ' ' || origin FROM backups WHERE device = 'switch'":          "text weekly",
		"SELECT group_concat(key, ',') FROM (SELECT key FROM settings ORDER BY key)": "about since,backup_failures other,network,panels ana,plan Gi0/7,profile e1",
		"SELECT value FROM settings WHERE key = 'network'":                           `{"dhcpStart":"192.0.2.100","prefix":"192.0.2.0/24"}`,
		"SELECT what FROM audit_entries":                                             "accion: apagar", // the audit log is never rewritten
		// audit 0.4: the diagram id (M1), «otro» (M7), panel metrics (M6), free text untouched (M10) and a plan's run (M11)
		"SELECT id || ' ' || nodes FROM diagrams":                                                             `main [{"id":"e1","x":1}]`,
		"SELECT group_concat(object_id, ',') FROM (SELECT object_id FROM revisions WHERE object = 'diagram')": "main",
		"SELECT object_id FROM pruned_revisions":                                                              "main",
		"SELECT group_concat(device, ',') FROM (SELECT device FROM backups ORDER BY device)":                  "other,switch",
		"SELECT device FROM backup_attempts":                                                                  "other",
		"SELECT value FROM settings WHERE key = 'backup_failures other'":                                      "2",
		"SELECT value FROM settings WHERE key = 'panels ana'":                                                 `{"pieces":[{"metric":"net.download","type":"number"},{"metric":"sw.Gi0/5.in","type":"chart"}]}`,
		"SELECT before || ' ' || after FROM actions WHERE id = 'a2'":                                          "camara cochera",
		"SELECT value FROM settings WHERE key = 'plan Gi0/7'":                                                 `{"runs":{"id":"x1","part":"apply","since":"192.0.2.9","who":"ana"}}`,
	} {
		if got := one(t, b, q); got != want {
			t.Errorf("%s:\n got %s\nwant %s", q, got, want)
		}
	}
	exec(t, b, "INSERT INTO audit_entries VALUES (2, 'x', 'ana', 'x', 'action: off', NULL, NULL, NULL, 1, '', 'h2')")
	if err := b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, "DELETE FROM audit_entries"); return err }); err == nil ||
		!strings.Contains(err.Error(), "not deleted") {
		t.Error("the audit log must still refuse deletes:", err)
	}
}

func TestSeriesFrom03(t *testing.T) {
	ctx := context.Background()
	rpath := filepath.Join(t.TempDir(), "series.db")
	old, err := db.Open(ctx, rpath, upTo(t, Series, "0004"), time.Now, db.Fast)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, old, `INSERT INTO eventos VALUES (1, 'mac_nueva', '00:00:5e:00:53:01', NULL, 'Gi0/5'), (2, 'puerto', 'Gi0/5', 'arriba', 'abajo'),
			(3, 'roaming', '00:00:5e:00:53:01', 'cochera', 'arriba'), (4, 'mac_nueva', '00:00:5e:00:53:03', NULL, 'vía TP-Link');
		INSERT INTO estados VALUES ('e1', 'apagado', 1);
		INSERT INTO vistos VALUES ('00:00:5e:00:53:02', 1, 2, '192.0.2.8', 'vía TP-Link');
		INSERT INTO puertos_estado VALUES ('Gi0/5', 'arriba', 1000, 'entregando');
		INSERT INTO metricas VALUES ('net.bajada', 1, 2, 90), ('sw.Gi0/9.entrada', 1, 2, 5), ('sw.cpu', 1, 2, 3);
		INSERT INTO metricas_hora VALUES ('net.puerta.latencia', 3600, 1, 2, 3, 3600);`)
	old.Close()
	b, err := db.Open(ctx, rpath, Series, time.Now, db.Fast)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for q, want := range map[string]string{
		"SELECT group_concat(type || ':' || COALESCE(from_value, '') || ':' || COALESCE(to_value, ''), ' ') FROM (SELECT * FROM events ORDER BY ts)": "new_mac::Gi0/5 port:up:down roaming:cochera:arriba new_mac::via the TP-Link", // AP names are names (M10)
		"SELECT location FROM seen":                                                 "via the TP-Link",
		"SELECT state FROM states":                                                  "off",
		"SELECT state || ' ' || poe FROM port_state":                                "up delivering",
		"SELECT group_concat(key, ' ') FROM (SELECT key FROM metrics ORDER BY key)": "net.download sw.Gi0/9.in sw.cpu",
		"SELECT key FROM hourly_metrics":                                            "net.gateway.latency",
	} {
		if got := one(t, b, q); got != want {
			t.Errorf("%s:\n got %s\nwant %s", q, got, want)
		}
	}
}
