package series

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// The previous app's databases are read with their own (Spanish) names; what is written goes to Tonatiuh's English tables,
// with its keys and closed-vocabulary values renamed as 0.4 does with 0.3's.
func TestImportsOldApps(t *testing.T) {
	old, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	for _, q := range []string{
		"CREATE TABLE eventos (ts, tipo, mac, de_ap, a_ap)", "CREATE TABLE eventos_switch (ts, tipo, objeto, de, a)",
		"CREATE TABLE vistos (mac, primera, ultima, ip, ap)", "CREATE TABLE presentes (mac, ap)", "CREATE TABLE mac_puerto (mac, puerto, primera, ultima)",
		"CREATE TABLE puertos_estado (puerto, estado, mbps, poe)", "CREATE TABLE puertos_muestras (puerto, ts, in_bps, out_bps, errores, descartes)",
		"CREATE TABLE metricas (clave, ts, valor)", "CREATE TABLE metricas_hora (clave, ts, min, prom, max)",
		"CREATE TABLE muestras (mac, ts, ap, ssid, banda, canal, rssi, snr, mbps, ip)", "CREATE TABLE muestras_cable (mac, ts, puerto)",
		"INSERT INTO eventos_switch VALUES (1, 'puerto', 'Gi0/5', 'arriba', 'abajo')", "INSERT INTO puertos_estado VALUES ('Gi0/5', 'abajo', 0, NULL)",
		"INSERT INTO metricas VALUES ('net.bajada', 100, 90)", "INSERT INTO metricas_hora VALUES ('sw.temperatura', 3600, 40, 41, 42)",
		"CREATE TABLE states_meta (metadata_id, entity_id)", "CREATE TABLE states (metadata_id, state, last_updated_ts)",
		"INSERT INTO states_meta VALUES (1, 'binary_sensor.internet_caido'), (2, 'sensor.internet_subida')",
		"INSERT INTO states VALUES (1, 'on', 5000), (1, 'off', 5600), (2, '12.5', 9000)",
	} {
		if _, err := old.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s, _, _ := newOne(t)
	if _, err := s.Import(ctx, old, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportHA(ctx, old, "b"); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{
		"SELECT type || ':' || from_value || ':' || to_value FROM events":              "port:up:down",
		"SELECT state FROM port_state":                                                 "down",
		"SELECT group_concat(key, ' ') FROM (SELECT key FROM metrics ORDER BY key)":    "net.download net.upload",
		"SELECT key FROM hourly_metrics WHERE ts = 3600":                               "sw.temperature",
		"SELECT start || '-' || end FROM internet_outages":                             "5000-5600",
		"SELECT group_concat(what, ' ') FROM (SELECT what FROM imports ORDER BY what)": "catalyst home-assistant",
	} {
		var got string
		if err := s.b.Reads().QueryRowContext(ctx, q).Scan(&got); err != nil || got != want {
			t.Error(q, got, err)
		}
	}
}
