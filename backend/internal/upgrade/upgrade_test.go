package upgrade

import (
	"context"
	"crypto/aes"
	"io/fs"
	"testing/fstest"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"

	"crypto/cipher"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// a 0.3 install, as `tonatiuh install` and the services left it (made-up values).
func root03(t *testing.T) string {
	t.Helper()
	r := t.TempDir()
	files := map[string]string{
		"config/nucleo.json":                                `{"escucha":"127.0.0.1:8080","zona":"Etc/UTC","datos":"/datos","ajustes":"/ajustes","ancla":"/ancla/bitacora.json","ca":"http://puerta:8081/ca.crt","copias":{"carpeta":"/copias","dias":7},"recolector":{"socket":"/run/recolector/recolector.sock","llave":"/run/secretos/llave-recolector"}}`,
		"config/recolector.json":                            `{"almacen":"/almacen","ajustes":"/ajustes/ajustes.json","descubridor":{"socket":"/run/descubridor/descubridor.sock"},"computadora":{"campos":{"encendidoH":"up","disco":"d"}}}`,
		"config/ejecutor.json":                              `{"protegidos":"/run/secretos/protegidos.json","diario":"/estado/acciones.jsonl"}`,
		"config/descubridor.json":                           `{"wsd":"/wsd"}`,
		"datos/operacion.db":                                "sqlite",
		"datos/operacion.db-wal":                            "wal",
		"datos/operacion.db.antes-0006-20261201T000000.000": "copy",
		"datos/series.db":                                   "sqlite",
		"datos/primer-arranque.json":                        `{"reanudado":true,"terminado":false}`,
		"datos/respaldos/switch/20261201-000000.cfg":        "hostname SW",
		"datos/fondos/pb.png":                               "png",
		"ajustes/ajustes.json":                              `{"idioma":"es","velocidad":true}`,
		"ajustes/conectores.json":                           `{"bloques":{"ipp":{"campos":{"impresora.url":"http://192.0.2.6:631/ipp/print"},"cambiado":"2026-12-01T00:00:00Z","quien":"admin"},"velocidad":{"campos":{"velocidad.url":"https://speed.example"},"cambiado":"2026-12-01T00:00:00Z","quien":"admin"},"agente":{"campos":{"computadora.broker":"mosquitto:1883"},"cambiado":"2026-12-01T00:00:00Z","quien":"jefe"},"cisco-ios":{"campos":{"switch.host":"192.0.2.1","switch.puerto":1161,"switches":[{"clave":"sotano","host":"192.0.2.3","puerto":161}]},"cambiado":"2026-12-01T00:00:00Z","quien":"admin"},"pc":{"campos":{"computadora.campos":{"encendidoH":"up","cpu":"cpu"}},"cambiado":"2026-12-01T00:00:00Z","quien":"admin","descartado":"sin MQTT"}}}`,
		"almacen/conectores-secretos.llave":                 strings.Repeat("k", 32),
		"almacen/reloj.json":                                `{"buena":"2026-12-01T00:00:00Z","desde":"x","ultima":"y"}`,
		"almacen/tplink-bloqueo":                            `{"bloqueadoHasta":"2026-12-01T00:00:00Z","contrasenaMala":true}`,
		"secretos/nucleo/llave-recolector":                  "s1",
		"secretos/recolector/llave-nucleo":                  "s1",
		"secretos/recolector/recolector.env":                "SW_USUARIO=lector\nSW_AUTH=x\nSW_SOTANO_USUARIO=lector2\nMQTT_CONTRASENA=y\n",
		"secretos/ejecutor/ejecutor.env":                    "SW_RW_USUARIO=escritor\n",
		"secretos/ejecutor/protegidos.json":                 `{"Gi0/5":{"bloquea":["apagar","poe_apagar"],"aviso":"enlace con el servidor"}}`,
		"ejecutor/acciones.jsonl":                           `{"id":"a1","accion":"apagar","fase":"en_curso"}` + "\n",
		"agentes/agentes.json":                              `{"cambiado":"x","agentes":[{"usuario":"agente-01","hash":"h"}]}`,
		"agentes/agentes.passwd":                            "agente-01:h\n",
		"agentes/agentes.acl":                               "user agente-01\ntopic write tonatiuh/agente/agente-01/estado\n",
		"agentes/aplicado.json":                             `{"cambiado":"x","aplicado":"y"}`,
		"copias/pedir":                                      "",
		"almacen/0b6f2c1e-4a1d-4c55-9a77-1f1f1f1f1f1f.json": `{"usuario":"camara","contrasena":"apagado"}`,
		"ejecutor/programadas.json":                         `[{"id":"p1","accion":"poe_apagar","puerto":"Gi0/5","quien":"ana","descripcion":"camara"}]`,
		"ejecutor/programadas-sotano.json":                  `[]`,
		"ejecutor/acciones-sotano.jsonl":                    `{"accion":"apagar","fase":"hecha"}` + "\n",
		"secretos/ejecutor/ewc_intocables.json":             `[{"mac":"00:00:5e:00:53:01","porque":"el servidor"}]`,
		"datos/respaldos/otro/nas.bin":                      "x",
		"mqtt/servidor.crt":                                 "crt",
		"mqtt/servidor.key":                                 "key",
		"ejecutor/bambu-cliente":                            "{}",
		"datos/nucleo.candado":                              "",
		"avisos/filtro.json":                                `{"cuando":"2026-12-01T00:00:00Z","aviso":"filter off"}`,
		"avisos/mqtt.json":                                  `{"cuando":"2026-12-01T00:00:00Z","aviso":"broker down"}`,
		"avisos/disponible.json":                            `{"version":"2026.12.01-0123456789","commit":"0123456","contrato":"0.3.1","preparada":"2026-12-01T00:00:00Z","cambios":["a"],"pasos":["b"]}`,
		"ancla/bitacora.json":                               "anchor1",
		"pin/pin.env":                                       "PIN_HASH=x\n",
		"tonatiuh.env":                                      "PUERTO_HTTPS=443\n",
	}
	for f, d := range files {
		p := filepath.Join(r, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// the collector's encrypted secrets, as 0.3 sealed them
	secret := seal(t, []byte(strings.Repeat("k", 32)), `{"SW_USUARIO":"lector","TPLINK_CONTRASENA":"z"}`, "conectores-secretos")
	if err := os.WriteFile(filepath.Join(r, "almacen/conectores-secretos"), secret, 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func seal(t *testing.T, k []byte, plain, aad string) []byte {
	a, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(a)
	n := make([]byte, g.NonceSize())
	return g.Seal(n, n, []byte(plain), []byte(aad))
}

func open(t *testing.T, k, c []byte, aad string) string {
	a, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(a)
	d, err := g.Open(nil, c[:g.NonceSize()], c[g.NonceSize():], []byte(aad))
	if err != nil {
		t.Fatal("re-sealed secrets:", err)
	}
	return string(d)
}

func read(t *testing.T, r, f string) string {
	t.Helper()
	d, err := os.ReadFile(filepath.Join(r, f))
	if err != nil {
		t.Fatal(err)
	}
	return string(d)
}

func sameJSON(t *testing.T, f, got, want string) {
	t.Helper()
	var a, b any
	if json.Unmarshal([]byte(got), &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
		t.Errorf("%s:\n got %s\nwant %s", f, got, want)
	}
}

func TestFrom03(t *testing.T) {
	r := root03(t)
	rep, err := From03(r)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Changed {
		t.Fatal("nothing done")
	}
	for _, gone := range []string{"datos", "ajustes", "almacen", "secretos", "ejecutor", "agentes", "copias", "config/nucleo.json"} {
		if _, err := os.Stat(filepath.Join(r, gone)); !os.IsNotExist(err) {
			t.Errorf("%s still there", gone)
		}
	}
	for _, f := range []string{"data/operations.db", "data/operations.db-wal", "data/operations.db.antes-0006-20261201T000000.000", "data/series.db",
		"data/backups/switch/20261201-000000.cfg", "data/backgrounds/pb.png", "secrets/core/collector-key", "secrets/collector/core-key",
		"agents/agents.passwd", "agents/applied.json", "archives/request", "anchor/audit-log.json", "pin/pin.env", "tonatiuh.env"} {
		if _, err := os.Stat(filepath.Join(r, f)); err != nil {
			t.Errorf("%s missing: %v", f, err)
		}
	}
	sameJSON(t, "core.json", read(t, r, "config/core.json"),
		`{"listen":"127.0.0.1:8080","timezone":"Etc/UTC","data":"/data","settings":"/settings","anchor":"/anchor/audit-log.json","ca":"http://edge:8081/ca.crt","archives":{"folder":"/archives","days":7},"collector":{"socket":"/run/collector/collector.sock","key":"/run/secrets/collector-key"}}`)
	sameJSON(t, "collector.json", read(t, r, "config/collector.json"), `{"store":"/store","settings":"/settings/settings.json","discovery":{"socket":"/run/discovery/discovery.sock"},"computer":{"fields":{"uptimeH":"up","disk":"d"}}}`) // M12
	// audit 0.4: camera passwords (M2), scheduled-change permissions and per-switch journals (M4), untouchables (M5), «otro» (M7),
	// the orphans (M13) and applied.json's key (M21)
	sameJSON(t, "camera", read(t, r, "store/0b6f2c1e-4a1d-4c55-9a77-1f1f1f1f1f1f.json"), `{"user":"camara","password":"apagado"}`)
	sameJSON(t, "scheduledChanges.json", read(t, r, "executor/scheduledChanges.json"), `[{"id":"p1","action":"poe_off","port":"Gi0/5","who":"ana","description":"camara"}]`)
	sameJSON(t, "scheduled-sotano.json", read(t, r, "executor/scheduled-sotano.json"), `[]`)
	sameJSON(t, "actions-sotano.jsonl", strings.TrimSpace(read(t, r, "executor/actions-sotano.jsonl")), `{"action":"off","phase":"done"}`)
	sameJSON(t, "untouchables", read(t, r, "secrets/executor/ewc_untouchables.json"), `[{"mac":"00:00:5e:00:53:01","why":"el servidor"}]`)
	sameJSON(t, "applied.json", read(t, r, "agents/applied.json"), `{"changed":"x","applied":"y"}`)
	for f, want := range map[string]bool{"data/backups/other/nas.bin": true, "mqtt/server.crt": true, "mqtt/server.key": true, "executor/bambu-client": true,
		"mqtt/servidor.key": false, "data/nucleo.candado": false, "data/backups/otro": false, ".upgrade-0.4": false} {
		if _, err := os.Stat(filepath.Join(r, f)); (err == nil) != want {
			t.Errorf("%s: there %v", f, err == nil)
		}
	}
	sameJSON(t, "executor.json", read(t, r, "config/executor.json"), `{"protected":"/run/secrets/protected.json","journal":"/state/actions.jsonl"}`)
	sameJSON(t, "settings.json", read(t, r, "settings/settings.json"), `{"language":"es","speed":true}`)
	sameJSON(t, "connectors.json", read(t, r, "settings/connectors.json"),
		`{"blocks":{"ipp":{"fields":{"printer.url":"http://192.0.2.6:631/ipp/print"},"changed":"2026-12-01T00:00:00Z","who":"admin"},"speedtest":{"fields":{"speed.url":"https://speed.example"},"changed":"2026-12-01T00:00:00Z","who":"admin"},"agent":{"fields":{"computer.broker":"mosquitto:1883"},"changed":"2026-12-01T00:00:00Z","who":"jefe"},"cisco-ios":{"fields":{"switch.host":"192.0.2.1","switch.port":1161,"switches":[{"key":"sotano","host":"192.0.2.3","port":161}]},"changed":"2026-12-01T00:00:00Z","who":"admin"},"pc":{"fields":{"computer.fields":{"uptimeH":"up","cpu":"cpu"}},"changed":"2026-12-01T00:00:00Z","who":"admin","dropped":"sin MQTT"}}}`)
	sameJSON(t, "filter.json", read(t, r, "notices/filter.json"), `{"when":"2026-12-01T00:00:00Z","warning":"filter off"}`) // audit 0.4 (N8)
	sameJSON(t, "mqtt.json", read(t, r, "notices/mqtt.json"), `{"when":"2026-12-01T00:00:00Z","warning":"broker down"}`)
	sameJSON(t, "available.json", read(t, r, "notices/available.json"),
		`{"version":"2026.12.01-0123456789","commit":"0123456","contract":"0.3.1","prepared":"2026-12-01T00:00:00Z","changes":["a"],"steps":["b"]}`)
	sameJSON(t, "clock.json", read(t, r, "store/clock.json"), `{"good":"2026-12-01T00:00:00Z","since":"x","last":"y"}`)
	sameJSON(t, "tplink-lockout", read(t, r, "store/tplink-lockout"), `{"blockedUntil":"2026-12-01T00:00:00Z","badPassword":true}`)
	sameJSON(t, "first-run.json", read(t, r, "data/first-run.json"), `{"resumed":true,"finished":false}`)
	sameJSON(t, "protected.json", read(t, r, "secrets/executor/protected.json"), `{"Gi0/5":{"blocks":["off","poe_off"],"warning":"enlace con el servidor"}}`)
	sameJSON(t, "actions.jsonl", strings.TrimSpace(read(t, r, "executor/actions.jsonl")), `{"id":"a1","action":"off","phase":"in_progress"}`)
	if got := read(t, r, "secrets/collector/collector.env"); got != "SW_USER=lector\nSW_AUTH=x\nSW_SOTANO_USER=lector2\nMQTT_PASSWORD=y\n" {
		t.Errorf("collector.env: %q", got)
	}
	if got := read(t, r, "secrets/executor/executor.env"); got != "SW_RW_USER=escritor\n" {
		t.Errorf("executor.env: %q", got)
	}
	if got := read(t, r, "agents/agents.acl"); got != "user agente-01\ntopic write tonatiuh/agent/agente-01/state\ntopic write tonatiuh/agente/agente-01/estado\n" {
		t.Errorf("agents.acl: %q", got)
	}
	k := []byte(read(t, r, "store/connector-secrets.key"))
	sameJSON(t, "connector-secrets", open(t, k, []byte(read(t, r, "store/connector-secrets")), "connector-secrets"), `{"SW_USER":"lector","TPLINK_PASSWORD":"z"}`)

	// a second run finds a 0.4 root: nothing to do
	if rep, err := From03(r); err != nil || rep.Changed {
		t.Fatal("second run:", rep, err)
	}
}

// Anything that fails leaves the root exactly as it was: every rename undone, every rewritten file back.
func TestFrom03FailsWhole(t *testing.T) {
	r := root03(t)
	before := tree(t, r)
	if err := os.WriteFile(filepath.Join(r, "ajustes/conectores.json"), []byte(`{"bloques":`), 0o600); err != nil { // broken JSON, late in the run
		t.Fatal(err)
	}
	before["ajustes/conectores.json"] = `{"bloques":`
	if _, err := From03(r); err == nil {
		t.Fatal("a broken file must stop the upgrade")
	}
	after := tree(t, r)
	if !reflect.DeepEqual(before, after) {
		for f, d := range before {
			if after[f] != d {
				t.Errorf("%s: %q != %q", f, after[f], d)
			}
		}
		for f := range after {
			if _, ok := before[f]; !ok {
				t.Errorf("left behind: %s", f)
			}
		}
	}
}

func tree(t *testing.T, r string) map[string]string {
	m := map[string]string{}
	filepath.WalkDir(r, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(r, p)
		m[rel] = string(b)
		return nil
	})
	return m
}

// The databases left by 0.3 are migrated by the same entry point, before anything starts.
func TestDatabasesFrom03(t *testing.T) {
	r := t.TempDir()
	if err := os.MkdirAll(filepath.Join(r, "datos"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := fstest.MapFS{}
	files, _ := fs.Glob(migrations.Operations, "*.sql")
	for _, f := range files {
		if f < "0007" {
			d, _ := fs.ReadFile(migrations.Operations, f)
			old[f] = &fstest.MapFile{Data: d}
		}
	}
	b, err := db.Open(context.Background(), filepath.Join(r, "datos/operacion.db"), old, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	if _, err := From03(r); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second run finds it done
		if err := Databases(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	b, err = db.Open(context.Background(), filepath.Join(r, "data/operations.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var n int
	if err := b.Reads().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM devices").Scan(&n); err != nil {
		t.Fatal(err)
	}
}

// Run as root (the CLI's --user 0), every file it rewrites keeps the owner and group of the one it replaces, a folder it creates takes
// its parent's, and what a database migration leaves (its copy, -wal, -shm) takes the database's: the 0.4 services are not root.
func TestKeepsOwners(t *testing.T) {
	type owner struct{ uid, gid int }
	got := map[string]owner{}
	chown = func(p string, uid, gid int) error { got[p] = owner{uid, gid}; return nil }
	ownerOf = func(fi os.FileInfo) (int, int, bool) { return 2001, 2002, true } // what the 0.3 file had
	t.Cleanup(func() { chown, ownerOf = os.Lchown, statOwner })
	r := root03(t)
	if _, err := From03(r); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"settings/connectors.json", "settings/settings.json", "data/first-run.json", "agents/agents.json", "agents/agents.acl", "secrets/collector/collector.env", "store/clock.json"} {
		if _, err := os.Stat(filepath.Join(r, rel)); err != nil {
			continue // not in this made-up install
		}
		if o, ok := got[filepath.Join(r, rel)+".upgrade"]; !ok || o != (owner{2001, 2002}) {
			t.Errorf("%s: %+v (%v)", rel, o, ok)
		}
	}
	if len(got) == 0 {
		t.Fatal("nothing chowned")
	}
	got, r = map[string]owner{}, t.TempDir()
	if err := os.MkdirAll(filepath.Join(r, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := db.Open(context.Background(), filepath.Join(r, "data/operations.db"), fstest.MapFS{}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	if err := Databases(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if o, ok := got[filepath.Join(r, "data/operations.db")]; !ok || o != (owner{2001, 2002}) {
		t.Fatalf("%+v", got)
	}
	for p := range got {
		if !strings.HasPrefix(filepath.Base(p), "operations.db") {
			t.Errorf("chowned %s", p)
		}
	}
}

// Audit 0.4 (M8): a run killed halfway (renames made, content still 0.3) is finished by the next one, not taken for 0.4.
func TestResumesAfterAKill(t *testing.T) {
	r := root03(t)
	if err := os.WriteFile(filepath.Join(r, ".upgrade-0.4"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"config/nucleo.json", "config/core.json"}, {"datos", "data"}, {"ajustes", "settings"}, {"almacen", "store"}, {"secretos", "secrets"},
		{"ancla", "anchor"}, {"copias", "archives"}, {"agentes", "agents"}, {"ejecutor", "executor"}, {"avisos", "notices"}} { // as far as the kill let it go
		if err := os.Rename(filepath.Join(r, m[0]), filepath.Join(r, m[1])); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r, "mqtt/server.key"), []byte("new"), 0o600); err != nil { // the installer made a new key meanwhile
		t.Fatal(err)
	}
	rep, err := From03(r)
	if err != nil || !rep.Changed {
		t.Fatal(rep, err)
	}
	sameJSON(t, "core.json", read(t, r, "config/core.json"),
		`{"listen":"127.0.0.1:8080","timezone":"Etc/UTC","data":"/data","settings":"/settings","anchor":"/anchor/audit-log.json","ca":"http://edge:8081/ca.crt","archives":{"folder":"/archives","days":7},"collector":{"socket":"/run/collector/collector.sock","key":"/run/secrets/collector-key"}}`)
	if read(t, r, "mqtt/server.key") != "new" {
		t.Error("the installer's key was replaced")
	}
	for _, f := range []string{".upgrade-0.4", "mqtt/servidor.key"} {
		if _, err := os.Stat(filepath.Join(r, f)); err == nil {
			t.Errorf("%s still there", f)
		}
	}
	if rep, err := From03(r); err != nil || rep.Changed { // done: a third run touches nothing
		t.Fatal(rep, err)
	}
}

// killed so late that no top-level 0.3 name is left: only the marker says the job isn't done, and the run must still finish it.
func TestResumesWhenOnlyTheMarkerIsLeft(t *testing.T) {
	r := root03(t)
	if err := os.WriteFile(filepath.Join(r, ".upgrade-0.4"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"config/nucleo.json", "config/core.json"}, {"config/recolector.json", "config/collector.json"}, {"config/ejecutor.json", "config/executor.json"},
		{"config/descubridor.json", "config/discovery.json"}, {"datos", "data"}, {"ajustes", "settings"}, {"almacen", "store"}, {"secretos", "secrets"}, {"ancla", "anchor"},
		{"copias", "archives"}, {"agentes", "agents"}, {"ejecutor", "executor"}, {"avisos", "notices"}, {"anchor/bitacora.json", "anchor/audit-log.json"},
		{"mqtt/servidor.crt", "mqtt/server.crt"}, {"mqtt/servidor.key", "mqtt/server.key"}} {
		if err := os.Rename(filepath.Join(r, m[0]), filepath.Join(r, m[1])); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	rep, err := From03(r)
	if err != nil || !rep.Changed {
		t.Fatal(rep, err)
	}
	for _, f := range []string{".upgrade-0.4", "data/primer-arranque.json"} {
		if _, err := os.Stat(filepath.Join(r, f)); err == nil {
			t.Errorf("%s still there", f)
		}
	}
	sameJSON(t, "first-run.json", read(t, r, "data/first-run.json"), `{"resumed":true,"finished":false}`)
}
