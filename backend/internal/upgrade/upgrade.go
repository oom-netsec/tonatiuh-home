// Package upgrade takes an installed 0.3.x root (Spanish folder, file and key names) to 0.4 (English): it renames the host folders and
// files, rewrites the configuration, the settings, the secrets' names (also inside the collector's encrypted store), the store's marks,
// the executor's journal, the protected ports and the agents' files. All or nothing: if anything fails, every rename is undone and every
// rewritten file is put back, and the root is left exactly as it was. The databases are not touched here: the core migrates them when it
// opens them (operations 0007, series 0004), each with its own copy first. `tonatiuh update` calls it through `core -upgrade <root>`,
// with the services stopped and after its own backup.
package upgrade

import (
	"bytes"
	"context"
	"io/fs"
	"time"

	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"

	"tonatiuh/backend/internal/compat"
)

// Report says what was done.
type Report struct {
	Changed bool
	Renamed []string // "old → new", relative to the root
	Rewrote []string // relative to the root, after the renames
}

// The renames, in order: a folder before what is inside it (the inner paths are written with their new parents).
var renames = []struct{ from, to string }{
	{"datos", "data"}, {"ajustes", "settings"}, {"almacen", "store"}, {"secretos", "secrets"}, {"ancla", "anchor"}, {"copias", "archives"},
	{"agentes", "agents"}, {"ejecutor", "executor"}, {"puerta", "edge"}, {"avisos", "notices"},
	{"data/fondos", "data/backgrounds"}, {"data/importaciones", "data/imports"}, {"data/respaldos", "data/backups"},
	{"data/copia-en-preparacion", "data/archive-staging"},
	{"data/primer-arranque.txt", "data/first-run.txt"}, {"data/primer-arranque.json", "data/first-run.json"}, {"data/reloj.json", "data/clock.json"},
	{"data/bitacora-vista.json", "data/audit-log-seen.json"}, {"bitacora-vista.json", "audit-log-seen.json"},
	{"config/nucleo.json", "config/core.json"}, {"config/recolector.json", "config/collector.json"}, {"config/ejecutor.json", "config/executor.json"},
	{"config/descubridor.json", "config/discovery.json"}, {"config/protegidos.json", "config/protected.json"},
	{"settings/ajustes.json", "settings/settings.json"}, {"settings/conectores.json", "settings/connectors.json"},
	{"store/conectores-secretos", "store/connector-secrets"}, {"store/conectores-secretos.llave", "store/connector-secrets.key"},
	{"store/conectores-mayor.json", "store/connector-largest.json"}, {"store/reloj.json", "store/clock.json"},
	{"store/tplink-bloqueo", "store/tplink-lockout"}, {"store/bambu-cliente", "store/bambu-client"}, {"store/velocidad", "store/speedtest"},
	{"secrets/nucleo", "secrets/core"}, {"secrets/recolector", "secrets/collector"}, {"secrets/ejecutor", "secrets/executor"},
	{"secrets/core/llave-recolector", "secrets/core/collector-key"}, {"secrets/core/llave-ejecutor", "secrets/core/executor-key"},
	{"secrets/collector/llave-nucleo", "secrets/collector/core-key"}, {"secrets/executor/llave-nucleo", "secrets/executor/core-key"},
	{"secrets/collector/recolector.env", "secrets/collector/collector.env"}, {"secrets/executor/ejecutor.env", "secrets/executor/executor.env"},
	{"secrets/executor/protegidos.json", "secrets/executor/protected.json"}, {"secrets/executor/ewc_usuario", "secrets/executor/ewc_user"},
	{"secrets/executor/ewc_intocables.json", "secrets/executor/ewc_untouchables.json"}, {"secrets/go2rtc/camaras.yaml", "secrets/go2rtc/cameras.yaml"},
	{"executor/acciones.jsonl", "executor/actions.jsonl"}, {"executor/bloqueos.jsonl", "executor/blocks.jsonl"},
	{"agents/agentes.json", "agents/agents.json"}, {"agents/agentes.passwd", "agents/agents.passwd"}, {"agents/agentes.acl", "agents/agents.acl"},
	{"agents/aplicado.json", "agents/applied.json"}, {"anchor/bitacora.json", "anchor/audit-log.json"}, {"archives/pedir", "archives/request"}, {"notices/copias.json", "notices/archives.json"},
	{"notices/filtro.json", "notices/filter.json"}, {"notices/disponible.json", "notices/available.json"},
	{"executor/programadas.json", "executor/scheduledChanges.json"}, {"data/backups/otro", "data/backups/other"},
	{"mqtt/servidor.crt", "mqtt/server.crt"}, {"mqtt/servidor.key", "mqtt/server.key"}, {"executor/bambu-cliente", "executor/bambu-client"},
}

// Paths inside the configuration (container side): the mount points and the files that changed name.
var paths = []struct{ from, to string }{
	{"/run/secretos/llave-recolector", "/run/secrets/collector-key"}, {"/run/secretos/llave-ejecutor", "/run/secrets/executor-key"},
	{"/run/secretos/llave-nucleo", "/run/secrets/core-key"}, {"/run/secretos/protegidos.json", "/run/secrets/protected.json"},
	{"/run/secretos/recolector.env", "/run/secrets/collector.env"}, {"/run/secretos/ejecutor.env", "/run/secrets/executor.env"},
	{"/run/secretos", "/run/secrets"}, {"/run/nucleo/nucleo.sock", "/run/core/core.sock"}, {"/run/nucleo", "/run/core"},
	{"/run/recolector/recolector.sock", "/run/collector/collector.sock"}, {"/run/recolector", "/run/collector"},
	{"/run/ejecutor/ejecutor.sock", "/run/executor/executor.sock"}, {"/run/ejecutor", "/run/executor"},
	{"/run/descubridor/descubridor.sock", "/run/discovery/discovery.sock"}, {"/run/descubridor", "/run/discovery"},
	{"/etc/tonatiuh/nucleo.json", "/etc/tonatiuh/core.json"}, {"/etc/tonatiuh/recolector.json", "/etc/tonatiuh/collector.json"},
	{"/etc/tonatiuh/ejecutor.json", "/etc/tonatiuh/executor.json"}, {"/etc/tonatiuh/descubridor.json", "/etc/tonatiuh/discovery.json"},
	{"/ancla/ancla.json", "/anchor/anchor.json"}, {"/ancla/bitacora.json", "/anchor/audit-log.json"},
	{"/ajustes/ajustes.json", "/settings/settings.json"}, {"/estado/acciones.jsonl", "/state/actions.jsonl"}, {"/ancla", "/anchor"}, {"/datos", "/data"}, {"/ajustes", "/settings"}, {"/copias", "/archives"},
	{"/agentes", "/agents"}, {"/almacen", "/store"}, {"/estado", "/state"},
}

// Configuration keys (glossary: config keys and site config keys, every service).
var configKeys = map[string]string{
	"anunciar": "announce", "cadaS": "intervalS", "llave": "key", "secretos": "secrets", "protegidos": "protected", "diario": "journal",
	"puerto": "port", "ipPropia": "ownIp", "servidor": "server", "direccion": "address", "escucha": "listen", "puertas": "trustedProxies",
	"zona": "timezone", "datos": "data", "ancla": "anchor", "avisos": "notices", "ajustes": "settings", "carpeta": "folder",
	"destino": "destination", "destinatarios": "recipients", "dias": "days", "copias": "archives", "agentes": "agents", "interno": "internal",
	"recolector": "collector", "ejecutor": "executor", "nucleo": "core", "sombra": "shadow", "almacen": "store", "clave": "key",
	"huella": "fingerprint", "sondas": "probes", "velocidad": "speed", "descripcion": "description", "tema": "topic", "campos": "fields",
	"computadora": "computer", "impresora": "printer", "raiz": "root", "disco": "disk", "descubridor": "discovery",
	"fuentesCamaras": "cameraSources", "topeMb": "maxMb",
}

// Connector ids, and the fields inside their blocks (settings/connectors.json).
var connectorIDs = map[string]string{"agente": "agent", "sondas": "probes", "velocidad": "speedtest", "descubrimiento": "discovery"}

var connectorFields = map[string]string{
	"switch.puerto": "switch.port", "ewc.huella": "ewc.fingerprint", "fuentesCamaras": "cameraSources", "bambu.servidor": "bambu.server",
	"impresora.url": "printer.url", "impresora.ip": "printer.ip", "computadora.broker": "computer.broker", "computadora.tema": "computer.topic",
	"computadora.mac": "computer.mac", "computadora.campos": "computer.fields", "upnp.descripcion": "upnp.description",
	"tplink.puerto": "tplink.port", "sondas": "probes", "velocidad.url": "speed.url", "host.raiz": "host.root", "host.disco": "host.disk",
	"descubridor.socket": "discovery.socket", "wsd.carpeta": "wsd.folder", "syslog.escucha": "syslog.listen", "syslog.carpeta": "syslog.folder",
	"ewc.direccion": "ewc.address",
}

// The data a PC's own fields can map (computer.fields): datum → its key in the PC's message.
var computerData = map[string]string{"encendidoH": "uptimeH", "disco": "disk"}

var secretParts = map[string]string{"USUARIO": "USER", "CONTRASENA": "PASSWORD", "SERIE": "SERIAL"}

var secretName = regexp.MustCompile(`^[A-Z0-9_]+$`)

// SecretName is the 0.4 name of a secret 0.3 stored (SW_USUARIO → SW_USER, SW_SOTANO_USUARIO → SW_SOTANO_USER, ewc_usuario → ewc_user).
func SecretName(n string) string {
	switch n {
	case "ewc_usuario":
		return "ewc_user"
	case "ewc_intocables.json":
		return "ewc_untouchables.json"
	}
	if !secretName.MatchString(n) {
		return n
	}
	parts := strings.Split(n, "_")
	for i, p := range parts {
		if e, ok := secretParts[p]; ok {
			parts[i] = e
		}
	}
	return strings.Join(parts, "_")
}

// From03 upgrades root. A root that is already 0.4 (nothing left with a 0.3 name) is not touched.
func From03(root string) (Report, error) {
	u := &run{root: root, saved: map[string][]byte{}}
	resumed := u.marked()
	if !resumed && !u.is03() {
		return Report{}, nil
	}
	// the marker goes down before anything moves and is lifted only when it is all done: a run killed halfway (a power cut) leaves
	// it, and the next run finishes the job instead of taking a half-renamed root for 0.4 (audit 0.4, M8). Every step is
	// idempotent: a rename already made is skipped, a rewrite of what is already 0.4 changes nothing.
	if !resumed {
		if err := os.WriteFile(u.p(marker), []byte("upgrade from 0.3 in progress\n"), 0o600); err != nil {
			return Report{}, err
		}
	}
	if err := u.all(); err != nil {
		if resumed { // what was there before the first run is gone: undoing would leave it worse; the marker stays for the next run
			return Report{}, fmt.Errorf("resuming an interrupted upgrade: %w", err)
		}
		if e := u.undo(); e != nil {
			return Report{}, fmt.Errorf("%w; undoing it also failed, the root needs a hand: %v", err, e)
		}
		_ = os.Remove(u.p(marker))
		return Report{}, err
	}
	u.orphans()
	if err := os.Remove(u.p(marker)); err != nil {
		return Report{}, err
	}
	sort.Strings(u.rep.Rewrote)
	u.rep.Changed = true
	return u.rep, nil
}

type run struct {
	root  string
	done  [][2]string       // renames made, in order
	saved map[string][]byte // rewritten files: their content before (by new path)
	rep   Report
}

func (u *run) p(rel string) string { return filepath.Join(u.root, filepath.FromSlash(rel)) }

// soft: renames whose 0.4 file the installer may already have made; the old one is then left to orphans.
var soft = map[string]bool{"mqtt/servidor.crt": true, "mqtt/servidor.key": true, "executor/bambu-cliente": true}

// marker: an upgrade under way (or killed halfway).
const marker = ".upgrade-0.4"

func (u *run) marked() bool { _, err := os.Lstat(u.p(marker)); return err == nil }

// orphans 0.4 has no use for (audit 0.4, M13): the core's old lock file, and an old-named file whose 0.4 one already exists (the
// installer made a new one), the MQTT private key among them. Only after everything else went well: removing is not undone.
func (u *run) orphans() {
	for _, f := range []struct{ old, now string }{{"data/nucleo.candado", ""}, {"mqtt/servidor.crt", "mqtt/server.crt"}, {"mqtt/servidor.key", "mqtt/server.key"},
		{"executor/bambu-cliente", "executor/bambu-client"}} {
		if _, err := os.Lstat(u.p(f.old)); err != nil {
			continue
		}
		if _, err := os.Lstat(u.p(f.now)); f.now == "" || err == nil {
			if os.Remove(u.p(f.old)) == nil {
				u.rep.Rewrote = append(u.rep.Rewrote, f.old+" (removed: 0.4 has no use for it)")
			}
		}
	}
}

func (u *run) is03() bool {
	for _, r := range renames {
		if _, err := os.Lstat(u.p(r.from)); err == nil && !strings.HasPrefix(r.from, "data/") && !strings.HasPrefix(r.from, "store/") &&
			!strings.HasPrefix(r.from, "secrets/") && !strings.HasPrefix(r.from, "settings/") && !strings.HasPrefix(r.from, "agents/") &&
			!strings.HasPrefix(r.from, "executor/") && !strings.HasPrefix(r.from, "archives/") && !strings.HasPrefix(r.from, "notices/") {
			return true
		}
	}
	return false
}

func (u *run) all() error {
	for _, r := range renames {
		if _, err := os.Lstat(u.p(r.to)); err == nil && soft[r.from] {
			continue // the installer already made the 0.4 one: the old one is an orphan (orphans)
		}
		if err := u.rename(r.from, r.to); err != nil {
			return err
		}
	}
	// each other switch's executor files: scheduled-change permissions and its journal (audit 0.4, M4)
	for _, g := range []struct{ glob, from, to string }{{"executor/programadas-*.json", "programadas-", "scheduled-"}, {"executor/acciones-*.jsonl", "acciones-", "actions-"}} {
		l, _ := filepath.Glob(u.p(g.glob))
		for _, f := range l {
			b := filepath.Base(f)
			if err := u.rename("executor/"+b, "executor/"+g.to+strings.TrimPrefix(b, g.from)); err != nil {
				return err
			}
		}
	}
	// the copies a database left before a migration keep its (new) name, so they age out with the new ones
	for _, db := range []struct{ from, to string }{{"operacion.db", "operations.db"}} {
		old, _ := filepath.Glob(u.p("data/" + db.from + "*"))
		for _, f := range old {
			rel, _ := filepath.Rel(u.root, f)
			if err := u.rename(filepath.ToSlash(rel), "data/"+db.to+strings.TrimPrefix(filepath.Base(f), db.from)); err != nil {
				return err
			}
		}
	}
	for _, f := range []struct {
		rel  string
		edit func([]byte) ([]byte, error)
	}{
		{"config/core.json", config}, {"config/collector.json", config}, {"config/executor.json", config}, {"config/discovery.json", config},
		{"settings/settings.json", settings}, {"settings/connectors.json", connectors},
		{"secrets/collector/collector.env", env}, {"secrets/executor/executor.env", env},
		{"config/protected.json", protected}, {"secrets/executor/protected.json", protected},
		{"store/clock.json", jsonKeys}, {"data/clock.json", jsonKeys}, {"store/tplink-lockout", jsonKeys}, {"store/connector-largest.json", largest},
		{"data/first-run.json", jsonKeys}, {"data/audit-log-seen.json", jsonKeys}, {"audit-log-seen.json", jsonKeys}, {"notices/archives.json", jsonKeys},
		{"notices/filter.json", jsonKeys}, {"notices/mqtt.json", jsonKeys}, {"notices/available.json", jsonKeys},
		{"agents/agents.json", jsonKeys}, {"agents/applied.json", applied}, {"agents/agents.acl", acl},
		{"executor/actions.jsonl", jsonLines}, {"executor/blocks.jsonl", jsonLines},
		{"executor/scheduledChanges.json", jsonKeys}, {"secrets/executor/ewc_untouchables.json", jsonKeys},
	} {
		if err := u.rewrite(f.rel, f.edit); err != nil {
			return fmt.Errorf("%s: %w", f.rel, err)
		}
	}
	for _, g := range []struct {
		glob string
		edit func([]byte) ([]byte, error)
	}{{"executor/scheduled-*.json", jsonKeys}, {"executor/actions-*.jsonl", jsonLines}, {"store/*.json", credential}} {
		l, _ := filepath.Glob(u.p(g.glob))
		for _, f := range l {
			rel := filepath.ToSlash(strings.TrimPrefix(f, u.root+string(filepath.Separator)))
			if strings.HasPrefix(rel, "store/") && !device.MatchString(filepath.Base(f)) {
				continue // only a camera's credential, by its device id
			}
			if err := u.rewrite(rel, g.edit); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}
	}
	return u.store()
}

// applied: the broker watcher's acknowledgment; its «aplicado» is the time it applied (audit 0.4, M21).
func applied(d []byte) ([]byte, error) {
	d, err := jsonKeys(d)
	if err != nil || len(bytes.TrimSpace(d)) == 0 {
		return d, err
	}
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	return encode(renameKeys(v, map[string]string{"aplicado": "applied"}))
}

// device: a camera's credential file in the store, named after its device id.
var device = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.json$`)

// credential: a camera's {usuario, contrasena} (audit 0.4, M2). Only those two keys: the values are a user and a password, never
// vocabulary.
func credential(d []byte) ([]byte, error) {
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	return encode(renameKeys(v, map[string]string{"usuario": "user", "contrasena": "password"}))
}

func (u *run) rename(from, to string) error {
	if _, err := os.Lstat(u.p(from)); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := os.Lstat(u.p(to)); err == nil {
		return fmt.Errorf("%s and %s both exist: a half-done upgrade? not touching it", from, to)
	}
	if err := mkdirOwned(filepath.Dir(u.p(to))); err != nil {
		return err
	}
	if err := os.Rename(u.p(from), u.p(to)); err != nil {
		return err
	}
	u.done = append(u.done, [2]string{from, to})
	u.rep.Renamed = append(u.rep.Renamed, from+" → "+to)
	return nil
}

func (u *run) rewrite(rel string, edit func([]byte) ([]byte, error)) error {
	before, err := os.ReadFile(u.p(rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	after, err := edit(before)
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		return nil
	}
	return u.write(rel, before, after)
}

// write replaces a file whole (temporary file and rename), keeping its mode, and remembers what was there.
func (u *run) write(rel string, before, after []byte) error {
	st, err := os.Stat(u.p(rel))
	if err != nil {
		return err
	}
	if _, saved := u.saved[rel]; !saved {
		u.saved[rel] = before
	}
	t := u.p(rel) + ".upgrade"
	if err := os.WriteFile(t, after, st.Mode().Perm()); err != nil {
		return err
	}
	if err := keep(t, st); err != nil { // run as root, the new file would be root's: the 0.4 service could not open it
		os.Remove(t)
		return err
	}
	if err := os.Rename(t, u.p(rel)); err != nil {
		os.Remove(t)
		return err
	}
	u.rep.Rewrote = append(u.rep.Rewrote, rel)
	return nil
}

// chown and ownerOf, replaceable in tests (only root may give a file to another user).
var chown, ownerOf = os.Lchown, statOwner

func statOwner(fi os.FileInfo) (uid, gid int, ok bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// keep gives p the owner and group of fi.
func keep(p string, fi os.FileInfo) error {
	uid, gid, ok := ownerOf(fi)
	if !ok {
		return nil
	}
	if err := chown(p, uid, gid); err != nil {
		return fmt.Errorf("%s: keeping its owner: %w", p, err)
	}
	return nil
}

// mkdirOwned creates dir and its missing parents, each with the owner of the folder it is created in.
func mkdirOwned(dir string) error {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || d == filepath.Dir(d) {
			break
		}
		missing = append(missing, d)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		parent, err := os.Stat(filepath.Dir(missing[i]))
		if err != nil {
			return err
		}
		if err := os.Mkdir(missing[i], 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := keep(missing[i], parent); err != nil {
			return err
		}
	}
	return nil
}

// undo puts back every rewritten file, then undoes the renames from last to first.
func (u *run) undo() error {
	var errs []error
	for rel, before := range u.saved {
		if err := os.WriteFile(u.p(rel), before, 0o600); err != nil {
			errs = append(errs, err)
		}
	}
	for i := len(u.done) - 1; i >= 0; i-- {
		if err := os.Rename(u.p(u.done[i][1]), u.p(u.done[i][0])); err != nil {
			errs = append(errs, err)
		}
	}
	// folders the renames created for a new parent, now empty
	for i := len(u.done) - 1; i >= 0; i-- {
		for d := filepath.Dir(u.done[i][1]); d != "." && d != "/"; d = filepath.Dir(d) {
			if os.Remove(u.p(d)) != nil {
				break
			}
		}
	}
	return errors.Join(errs...)
}

// store re-seals the collector's encrypted secrets: their names change, and so does the name the encryption is bound to.
func (u *run) store() error {
	const old, now = "conectores-secretos", "connector-secrets"
	c, err := os.ReadFile(u.p("store/" + now))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	k, err := os.ReadFile(u.p("store/" + now + ".key"))
	if err != nil {
		return fmt.Errorf("store: the key of the encrypted secrets: %w", err)
	}
	a, err := aes.NewCipher(k)
	if err != nil {
		return err
	}
	g, err := cipher.NewGCM(a)
	if err != nil {
		return err
	}
	if len(c) < g.NonceSize() {
		return errors.New("store: the encrypted secrets are cut short")
	}
	plain, err := g.Open(nil, c[:g.NonceSize()], c[g.NonceSize():], []byte(old))
	if err != nil {
		if _, e := g.Open(nil, c[:g.NonceSize()], c[g.NonceSize():], []byte(now)); e == nil {
			return nil // already 0.4
		}
		return errors.New("store: the encrypted secrets can't be opened with their key")
	}
	var m map[string]*string
	if err := json.Unmarshal(plain, &m); err != nil {
		return err
	}
	r := make(map[string]*string, len(m))
	for n, v := range m {
		r[SecretName(n)] = v
	}
	d, err := json.Marshal(r)
	if err != nil {
		return err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	return u.write("store/"+now, c, g.Seal(nonce, nonce, d, []byte(now)))
}

func decode(d []byte) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(d))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(v)
	return b.Bytes(), err
}

// config: keys by the configuration tables, and container paths in values.
func config(d []byte) ([]byte, error) {
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	var walk func(any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			m := map[string]any{}
			for k, val := range t {
				n := k
				if e, ok := configKeys[k]; ok {
					n = e
				}
				m[n] = walk(val)
			}
			return m
		case []any:
			for i := range t {
				t[i] = walk(t[i])
			}
			return t
		case string:
			return containerPath(t)
		}
		return x
	}
	r := walk(v)
	if m, ok := r.(map[string]any); ok { // a PC's own field names (computer.fields): their data were renamed too (audit 0.4, M12)
		if pc, ok := m["computer"].(map[string]any); ok {
			pc["fields"] = renameKeys(pc["fields"], computerData)
		}
	}
	return encode(r)
}

func containerPath(s string) string {
	if r, ok := strings.CutPrefix(s, "http://puerta:"); ok { // the edge container's host name (core's "ca")
		return "http://edge:" + r
	}
	if !strings.HasPrefix(s, "/") {
		return s
	}
	for _, p := range paths {
		if s == p.from || strings.HasPrefix(s, p.from+"/") {
			return p.to + s[len(p.from):]
		}
	}
	return s
}

var settingsKeys = map[string]string{"idioma": "language", "velocidad": "speed", "proveedor": "provider", "casa": "home"}

// settings: settings.json's own keys (glossary), anything nested through compat.
func settings(d []byte) ([]byte, error) {
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	r := map[string]any{}
	for k, val := range m {
		n, ok := settingsKeys[k]
		if !ok {
			n = compat.Key(k)
		}
		r[n] = val
	}
	return encode(r)
}

// connectors: the file's keys, the connector ids its blocks are keyed by, and the fields inside each block.
func connectors(d []byte) ([]byte, error) {
	v, err := decode(d)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	top := map[string]string{"campos": "fields", "cambiado": "changed", "quien": "who", "descartado": "dropped", "bloques": "blocks"}
	r := map[string]any{}
	for k, val := range m {
		n := k
		if e, ok := top[k]; ok {
			n = e
		}
		if k == "bloques" {
			val = blocks(val)
		}
		r[n] = val
	}
	return encode(r)
}

// blocks: each block is {campos, cambiado, quien, descartado?} (0.3 conector.Bloque); its keys, the connector id and the field names
// inside campos all change. The other switches' items are {clave, host, puerto?}.
func blocks(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	top := map[string]string{"campos": "fields", "cambiado": "changed", "quien": "who", "descartado": "dropped"}
	r := map[string]any{}
	for id, b := range m {
		n := id
		if e, ok := connectorIDs[id]; ok {
			n = e
		}
		if block, ok := b.(map[string]any); ok {
			nb := map[string]any{}
			for k, val := range block {
				if k == "campos" {
					val = fields(val)
				}
				if e, ok := top[k]; ok {
					k = e
				}
				nb[k] = val
			}
			b = nb
		}
		r[n] = b
	}
	return r
}

func fields(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	f := map[string]any{}
	for k, val := range m {
		nk := k
		if e, ok := connectorFields[k]; ok {
			nk = e
		}
		switch k {
		case "computadora.campos":
			val = renameKeys(val, computerData)
		case "switches":
			if l, ok := val.([]any); ok {
				for i := range l {
					l[i] = renameKeys(l[i], map[string]string{"clave": "key", "puerto": "port"})
				}
			}
		}
		f[nk] = val
	}
	return f
}

func renameKeys(v any, names map[string]string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	r := map[string]any{}
	for k, val := range m {
		if e, ok := names[k]; ok {
			k = e
		}
		r[k] = val
	}
	return r
}

// env: NAME=value lines; only the names change.
func env(d []byte) ([]byte, error) {
	lines := strings.SplitAfter(string(d), "\n")
	for i, l := range lines {
		if n, rest, ok := strings.Cut(l, "="); ok && !strings.HasPrefix(strings.TrimSpace(n), "#") {
			lines[i] = SecretName(n) + "=" + rest
		}
	}
	return []byte(strings.Join(lines, "")), nil
}

// protected: port → {blocks, warning, vpnBlocks, link}, with action ids as values.
func protected(d []byte) ([]byte, error) {
	s, err := compat.JSON(string(d))
	if err != nil {
		return nil, err
	}
	v, err := decode([]byte(s))
	if err != nil {
		return nil, err
	}
	if m, ok := v.(map[string]any); ok {
		for _, p := range m {
			if rule, ok := p.(map[string]any); ok {
				for _, k := range []string{"blocks", "vpnBlocks"} {
					if l, ok := rule[k].([]any); ok {
						for i, a := range l {
							if s, ok := a.(string); ok {
								l[i] = compat.Value(s)
							}
						}
					}
				}
			}
		}
	}
	return encode(v)
}

func jsonKeys(d []byte) ([]byte, error) {
	if len(bytes.TrimSpace(d)) == 0 {
		return d, nil
	}
	s, err := compat.JSON(string(d))
	return []byte(s), err
}

// largest: connector id → the largest reading seen.
func largest(d []byte) ([]byte, error) {
	s, err := compat.JSON(string(d))
	if err != nil {
		return nil, err
	}
	v, err := decode([]byte(s))
	if err != nil {
		return nil, err
	}
	return encode(renameKeys(v, connectorIDs))
}

func jsonLines(d []byte) ([]byte, error) {
	var out []string
	for _, l := range strings.Split(string(d), "\n") {
		if strings.TrimSpace(l) == "" {
			out = append(out, l)
			continue
		}
		s, err := compat.JSON(l)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return []byte(strings.Join(out, "\n")), nil
}

// acl: every agent may write on its v2 topic and, until 1.0, on its v1 one.
func acl(d []byte) ([]byte, error) {
	var b strings.Builder
	for _, l := range strings.Split(string(d), "\n") {
		if u, ok := strings.CutPrefix(l, "user "); ok {
			b.WriteString("user " + u + "\ntopic write tonatiuh/agent/" + u + "/state\ntopic write tonatiuh/agente/" + u + "/estado\n")
		}
	}
	return []byte(b.String()), nil
}

// Databases migrates the root's databases to the last migration (operations 0007, series 0004 and whatever follows), the same as the
// core does when it opens them, so a failure shows before anything starts. A database that is not there is skipped; one already
// migrated is left as it is.
func Databases(ctx context.Context, root string) error {
	for _, d := range []struct {
		file string
		m    fs.FS
		o    []db.Option
	}{{"data/operations.db", migrations.Operations, nil}, {"data/series.db", migrations.Series, []db.Option{db.Fast}}} {
		p := filepath.Join(root, filepath.FromSlash(d.file))
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		}
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		b, err := db.Open(ctx, p, d.m, time.Now, d.o...)
		if err != nil {
			return err
		}
		if err := b.Close(); err != nil {
			return err
		}
		left, _ := filepath.Glob(p + "*") // the database, its copy before the migration, -wal and -shm: all the database owner's
		for _, f := range left {
			if err := keep(f, st); err != nil {
				return err
			}
		}
	}
	return nil
}
