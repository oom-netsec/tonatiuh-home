package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/versions"
)

// exportar como admin: el archivo tal cual.
func (b *bench) export() (raw []byte, m map[string]any) {
	b.t.Helper()
	w := b.ask(req{method: "GET", rpath: "/api/v1/settings/export", role: "admin"})
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), `attachment; filename="tonatiuh-`) {
		b.t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		b.t.Fatal(err)
	}
	return w.Body.Bytes(), m
}

func (b *bench) simulate(file any, withScheduled bool) (r api.ImportDryRun) {
	b.t.Helper()
	rpath := "/api/v1/settings/import/simulacro"
	if withScheduled {
		rpath += "?scheduledChanges=true"
	}
	b.good(req{method: "POST", rpath: rpath, role: "admin", body: file}, &r)
	return r
}

func (b *bench) imp(file any, fingerprint string, withScheduled bool) (int, string) {
	b.t.Helper()
	w := b.ask(b.withPIN("POST", "/settings/import", map[string]any{"fingerprint": fingerprint, "file": file, "scheduledChanges": withScheduled}))
	return w.Code, w.Body.String()
}

func changes(l []api.ImportedChange) (r []string) {
	for _, c := range l {
		r = append(r, string(c.Object)+" "+c.Name)
	}
	return r
}

func fileData(m map[string]any) map[string]any { return m["data"].(map[string]any) }

func noDevice(m map[string]any, name string) {
	d := fileData(m)
	d["devices"] = slices.DeleteFunc(d["devices"].([]any), func(e any) bool { return e.(map[string]any)["name"] == name })
}

func deviceIn(m map[string]any, name string) map[string]any {
	for _, e := range fileData(m)["devices"].([]any) {
		if e.(map[string]any)["name"] == name {
			return e.(map[string]any)
		}
	}
	return nil
}

func TestExportAndImport(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	if err := b.s.Silences.Set(ctx, "switch", "ntp", "h1", "No hay NTP", "admin", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	var p api.ScheduledChange
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), &p)

	if w := b.ask(req{method: "GET", rpath: "/api/v1/settings/export", role: "viewer"}); w.Code != 403 {
		t.Fatal("solo admin", w.Code)
	}
	raw, m := b.export()
	if strings.Contains(string(raw), keyName) || strings.Contains(string(raw), "$argon") || strings.Contains(string(raw), pin) {
		t.Fatal("se fue un secreto")
	}
	d := fileData(m)
	if len(d["devices"].([]any)) != len(b.s.Inventory.Snapshot().Devices) || len(d["scheduledChanges"].([]any)) != 1 || len(d["silences"].([]any)) != 1 || len(d["floors"].([]any)) != 1 {
		t.Fatalf("%v", d)
	}
	if c := d["floors"].([]any)[0].(map[string]any)["rooms"].([]any)[0].(map[string]any); c["color"] != "#dbeafe" {
		t.Fatalf("el piso va completo: %v", c)
	}
	var n int
	if err := b.op.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_entries WHERE what = 'exportar' AND who = 'admin'").Scan(&n); err != nil || n != 1 {
		t.Fatal("sin asiento", n, err)
	}

	s := b.simulate(m, false)
	if len(s.Adds)+len(s.Changes)+len(s.Removes)+len(s.Conflicts) > 0 || s.WithScheduledChanges || s.ScheduledChanges != 1 || len(s.Notices) != 1 || s.Since.Who != "admin" || s.Since.Format != 1 {
		t.Fatalf("lo mismo no cambia nada: %+v", s)
	}

	deviceIn(m, "DVR")["name"] = "DVR bis"
	noDevice(m, "HP")
	d["silences"], d["scheduledChanges"] = []any{}, []any{} // sin la bandera, la programada de aquí se queda
	s = b.simulate(m, false)
	if !slices.Equal(changes(s.Changes), []string{"equipo DVR bis"}) || !slices.Equal(s.Changes[0].Fields, []string{"name"}) ||
		!slices.Equal(changes(s.Removes), []string{"equipo HP", "silencio ntp · switch"}) || s.ScheduledChanges != 0 {
		t.Fatalf("%+v", s)
	}
	if k, r := b.imp(m, strings.Repeat("0", 64), false); k != 409 || !strings.Contains(r, "error.import.change") {
		t.Fatal("otra huella", k, r)
	}
	if k, r := b.imp(m, s.Fingerprint, true); k != 409 || !strings.Contains(r, "error.import.change") {
		t.Fatal("otra bandera", k, r)
	}
	noPIN := b.withPIN("POST", "/settings/import", map[string]any{"fingerprint": s.Fingerprint, "file": m})
	noPIN.cab = nil
	if w := b.ask(noPIN); w.Code != 401 {
		t.Fatal("sin PIN", w.Code)
	}
	k, r := b.imp(m, s.Fingerprint, false)
	var done api.ImportResult
	if k != 200 || json.Unmarshal([]byte(r), &done) != nil || done.Changed != 1 || done.Removed != 2 || done.Added != 0 || done.ScheduledChanges != 0 {
		t.Fatal(k, r)
	}
	f := b.s.Inventory.Snapshot()
	if f.Device(ids["DVR"]).Name != "DVR bis" || f.Device(ids["HP"]).Stage != inventory.Retired || len(f.Devices) != 8 {
		t.Fatal("no se aplicó")
	}
	if l, _ := b.s.Scheduler.List(ctx); len(l) != 1 || !l[0].Active {
		t.Fatal("la programada de aquí no se toca sin la bandera", l)
	}
	if l, _ := b.s.Silences.From(ctx, "switch"); len(l) != 0 {
		t.Fatal("el silencio se quita", l)
	}
	if err := b.op.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_entries WHERE what = 'importar' AND who = 'admin'").Scan(&n); err != nil || n != 1 {
		t.Fatal("sin asiento", n, err)
	}
	if k, _ := b.imp(m, s.Fingerprint, false); k != 409 {
		t.Fatal("la misma huella ya no vale: lo guardado cambió", k)
	}

	// el de antes lo deja como estaba
	old, err := os.ReadFile(filepath.Join(b.data, "imports", done.Before))
	if err != nil {
		t.Fatal(err)
	}
	var before map[string]any
	if err := json.Unmarshal(old, &before); err != nil {
		t.Fatal(err)
	}
	s = b.simulate(before, false)
	if k, r := b.imp(before, s.Fingerprint, false); k != 200 {
		t.Fatal(k, r)
	}
	f = b.s.Inventory.Snapshot()
	if f.Device(ids["DVR"]).Name != "DVR" || f.Device(ids["HP"]).Stage != inventory.InUse {
		t.Fatal("no regresó")
	}
	if l, _ := b.s.Silences.From(ctx, "switch"); l["ntp"].Reason != "No hay NTP" || l["ntp"].Fingerprint != "h1" {
		t.Fatal("el silencio regresa con su huella", l)
	}
	if s := b.simulate(before, false); len(s.Adds)+len(s.Changes)+len(s.Removes) > 0 {
		t.Fatalf("ya quedó igual: %+v", s)
	}
}

func TestImportScheduled(t *testing.T) {
	b := newBench(t)
	b.fill()
	var p api.ScheduledChange
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), &p)
	_, m := b.export()
	other := map[string]any{}
	for k, v := range fileData(m)["scheduledChanges"].([]any)[0].(map[string]any) {
		other[k] = v
	}
	other["id"], other["action"] = "0197a000-0000-7000-8000-0000000000f1", "off"
	fileData(m)["scheduledChanges"] = []any{other}

	s := b.simulate(m, false)
	if len(s.Adds)+len(s.Removes) > 0 || s.ScheduledChanges != 1 || s.WithScheduledChanges {
		t.Fatalf("sin bandera no se tocan: %+v", s)
	}
	s = b.simulate(m, true)
	if !s.WithScheduledChanges || !slices.Equal(changes(s.Adds), []string{"programada apagar Gi0/9"}) || !slices.Equal(changes(s.Removes), []string{"programada bounce Gi0/9"}) || len(s.Notices) != 0 {
		t.Fatalf("%+v", s)
	}
	if k, r := b.imp(m, s.Fingerprint, false); k != 409 {
		t.Fatal("la bandera va en la huella", k, r)
	}
	b.ej.requested = nil
	k, r := b.imp(m, s.Fingerprint, true)
	var done api.ImportResult
	if k != 200 || json.Unmarshal([]byte(r), &done) != nil || done.ScheduledChanges != 2 || done.Added != 1 || done.Removed != 1 {
		t.Fatal(k, r)
	}
	if !slices.Contains(b.ej.requested, "DELETE /permisos/"+p.Id.String()) || !slices.ContainsFunc(b.ej.permissions, func(x orders.Permission) bool { return x.ID == other["id"] && x.Who == "admin" }) {
		t.Fatal("permisos", b.ej.requested)
	}
	l, _ := b.s.Scheduler.List(ctx)
	state := map[string]bool{}
	for _, x := range l {
		state[x.ID] = x.Active
	}
	if len(l) != 2 || state[p.Id.String()] || !state[other["id"].(string)] {
		t.Fatal(l)
	}

	// con el switch que no existe aquí, conflicto
	_, m = b.export()
	fileData(m)["scheduledChanges"].([]any)[0].(map[string]any)["switch"] = "sotano"
	if s := b.simulate(m, true); len(s.Conflicts) != 1 || s.Conflicts[0].Texts == nil {
		t.Fatalf("%+v", s)
	}
}

func TestImportBadFiles(t *testing.T) {
	b := newBench(t)
	b.fill()
	rpath := "/api/v1/settings/import/simulacro"
	for name, c := range map[string]struct {
		body    any
		k       int
		keyName string
	}{
		"más nueva":    {body: map[string]any{"format": 2, "tonatiuh": map[string]any{"version": "2030.01.01-0123456789"}}, k: 409, keyName: "error.import.newer"},
		"sin datos":    {body: map[string]any{"format": 1}, k: 400, keyName: "error.import.format"},
		"muy grande":   {body: `{"format":1,"x":"` + strings.Repeat("a", 9<<20) + `"}`, k: 400, keyName: "error.import.large"},
		"no es objeto": {body: `[]`, k: 400, keyName: ""},
	} {
		w := b.ask(req{method: "POST", rpath: rpath, role: "admin", body: c.body})
		if w.Code != c.k || !strings.Contains(w.Body.String(), c.keyName) {
			t.Errorf("%s: %d %.300s", name, w.Code, w.Body)
		}
	}
	// ids que no son canónicos (B7): ni de equipos ni de programadas
	_, m := b.export()
	e := fileData(m)["devices"].([]any)[0].(map[string]any)
	e["id"] = strings.ToUpper(e["id"].(string))
	if w := b.ask(req{method: "POST", rpath: rpath, role: "admin", body: m}); w.Code != 400 {
		t.Errorf("id de equipo en mayúsculas: %d %.300s", w.Code, w.Body)
	}
	defer func(t int) { fileLimit = t }(fileLimit)
	fileLimit = 1000
	w := b.ask(req{method: "GET", rpath: "/api/v1/settings/export", role: "admin"})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "error.export.large") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestImportsKeepTen(t *testing.T) {
	b := newBench(t)
	b.fill()
	dir := filepath.Join(b.data, "imports")
	os.MkdirAll(dir, 0o700)
	for i := range 12 {
		os.WriteFile(filepath.Join(dir, "antes-2026-01-"+string(rune('a'+i))+".json"), []byte("{}"), 0o600)
	}
	_, m := b.export()
	deviceIn(m, "DVR")["notes"] = "otra"
	s := b.simulate(m, false)
	k, r := b.imp(m, s.Fingerprint, false)
	var done api.ImportResult
	if k != 200 || json.Unmarshal([]byte(r), &done) != nil {
		t.Fatal(k, r)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "antes-*.json"))
	if len(l) != 10 || !slices.Contains(l, filepath.Join(dir, done.Before)) || slices.Contains(l, filepath.Join(dir, "antes-2026-01-a.json")) {
		t.Fatal(l)
	}
}

func TestAvailableAbout(t *testing.T) {
	b := newBench(t)
	since := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	b.s.Since = since
	var a api.About
	b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "viewer"}, &a)
	if a.Available != nil || a.Since == nil || !a.Since.Equal(since) {
		t.Fatalf("%+v", a)
	}
	os.MkdirAll(filepath.Join(b.data, "notices"), 0o700)
	write := func(version, prepared string) {
		j, _ := json.Marshal(map[string]any{"version": version, "commit": "0f2a87d", "contract": "1.15.0", "prepared": prepared, "changes": []string{"Exportar"}, "steps": []string{}})
		os.WriteFile(filepath.Join(b.data, "notices", "available.json"), j, 0o644)
	}
	for _, c := range []struct {
		version, prepared string
		there, newOne     bool
	}{
		{version: "2026.12.03-0f2a87d237", prepared: "2026-12-03T09:00:00Z", there: true, newOne: true},
		{version: "2026.12.03-0f2a87d237-ensayo", prepared: "2026-12-01T09:00:00Z", there: true, newOne: false}, // preparada antes de que esta arrancara
		{version: "test", prepared: "2026-12-03T09:00:00Z", there: false, newOne: false},                        // no tiene la forma
		{version: "2026.12.03-0f2a87d237", prepared: "ayer", there: false, newOne: false},
	} {
		write(c.version, c.prepared)
		var a api.About
		b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "viewer"}, &a)
		if (a.Available != nil) != c.there || a.Available != nil && (a.Available.New != c.newOne || a.Available.Version != c.version) {
			t.Errorf("%+v: %+v", c, a.Available)
		}
	}
}

func TestStarted(t *testing.T) {
	b := newBench(t)
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	d, err := Started(ctx, b.op, "v1", t1)
	if err != nil || !d.Equal(t1) {
		t.Fatal(d, err)
	}
	if d, _ := Started(ctx, b.op, "v1", t1.Add(time.Hour)); !d.Equal(t1) {
		t.Fatal("la misma versión no cambia su desde", d)
	}
	if d, _ := Started(ctx, b.op, "v2", t1.Add(time.Hour)); !d.Equal(t1.Add(time.Hour)) {
		t.Fatal("otra versión empieza su desde", d)
	}
}

// 1.15.1: la clave de desde no cae en el prefijo de versiones, y la fila vieja se muda sin perder la fecha.
func TestStartedNotDirtiesVersions(t *testing.T) {
	b := newBench(t)
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := b.op.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES ('version since', ?)", `{"version":"v1","since":"2026-12-02T10:00:00Z"}`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if d, err := Started(ctx, b.op, "v1", t1.Add(time.Hour)); err != nil || !d.Equal(t1) {
		t.Fatal("la fecha de la fila vieja se pierde", d, err)
	}
	var log bytes.Buffer
	if _, err := versions.New(ctx, b.op, time.Now, slog.New(slog.NewTextHandler(&log, nil))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "ERROR") {
		t.Fatal("versiones lee desde como equipo:", log.String())
	}
}

func TestImportKeepsPreviousStage(t *testing.T) {
	b := newBench(t)
	b.fill()
	m := mac(60)
	if err := b.s.Inventory.Approve(ctx, inventory.Actor{Who: "admin", Since: "127.0.0.1"}, []string{m}, func(string) (inventory.Seen, bool) { return inventory.Seen{}, true }); err != nil {
		t.Fatal(err)
	}
	id := b.s.Inventory.Snapshot().FromMAC(m).ID
	b.good(b.withPIN("POST", "/devices/"+id+"/retirement", nil), nil)
	_, x := b.export()
	s := b.simulate(x, false)
	if len(s.Adds)+len(s.Changes)+len(s.Removes) > 0 {
		t.Fatalf("nada cambió: %+v", s)
	}
	if k, r := b.imp(x, s.Fingerprint, false); k != 200 {
		t.Fatal(k, r)
	}
	var e api.Device
	b.good(b.withPIN("DELETE", "/devices/"+id+"/retirement", nil), &e)
	if e.Stage != "approved" {
		t.Fatalf("regresó a %s", e.Stage)
	}
}

func TestImportValidScheduledHowSchedule(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), nil)
	_, m := b.export()
	base := fileData(m)["scheduledChanges"].([]any)[0].(map[string]any)
	other := func(id string, changes func(map[string]any)) map[string]any {
		x := map[string]any{}
		for k, v := range base {
			x[k] = v
		}
		x["id"] = id
		changes(x)
		return x
	}
	fileData(m)["scheduledChanges"] = []any{
		other("0197a000-0000-7000-8000-0000000000f2", func(x map[string]any) { x["port"] = "Gi0/77" }),
		other("0197a000-0000-7000-8000-0000000000f3", func(x map[string]any) { x["when"] = map[string]any{"type": "once", "hour": "04:00"} }),
		other("0197a000-0000-7000-8000-0000000000f4", func(x map[string]any) { x["action"] = "poe_off" }), // Gi0/9 no tiene PoE
	}
	s := b.simulate(m, true)
	keys := []string{}
	for _, c := range s.Conflicts {
		if c.Texts == nil {
			t.Fatalf("%+v", c)
		}
		keys = append(keys, (*c.Texts)["message"].Key)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"error.action.port_not_found", "error.action.no_poe", "error.scheduledChange.when"}) {
		t.Fatalf("%v %+v", keys, s.Conflicts)
	}
}

func TestPruneNotNewDeletes(t *testing.T) {
	b := newBench(t)
	b.fill()
	dir := filepath.Join(b.data, "imports")
	os.MkdirAll(dir, 0o700)
	for i := range 12 { // el servidor no tiene reloj propio: los de antes pueden parecer del futuro
		os.WriteFile(filepath.Join(dir, "antes-2099-01-"+string(rune('a'+i))+".json"), []byte("{}"), 0o600)
	}
	_, m := b.export()
	deviceIn(m, "DVR")["notes"] = "otra"
	s := b.simulate(m, false)
	k, r := b.imp(m, s.Fingerprint, false)
	var done api.ImportResult
	if k != 200 || json.Unmarshal([]byte(r), &done) != nil {
		t.Fatal(k, r)
	}
	l, _ := filepath.Glob(filepath.Join(dir, "antes-*.json"))
	if len(l) != 10 || !slices.Contains(l, filepath.Join(dir, done.Before)) {
		t.Fatal(done.Before, l)
	}
}

func TestLargeBeforeWarns(t *testing.T) {
	b := newBench(t)
	b.fill()
	_, m := b.export()
	d := fileData(m)
	d["devices"], d["links"], d["scheduledChanges"], d["silences"] = []any{}, []any{}, []any{}, []any{}
	d["diagram"].(map[string]any)["nodes"] = []any{}
	small, _ := json.Marshal(m)
	defer func(t int) { fileLimit = t }(fileLimit)
	fileLimit = len(small) + 100 // el archivo cabe; lo de antes, con todos los equipos, no
	s := b.simulate(m, false)
	k, r := b.imp(m, s.Fingerprint, false)
	var done api.ImportResult
	if k != 200 || json.Unmarshal([]byte(r), &done) != nil || done.Notices == nil || len(*done.Notices) != 1 || (*(*done.Notices)[0].Texts)["message"].Key != "import.warning.previous_too_large" {
		t.Fatal(k, r)
	}
	if _, err := os.Stat(filepath.Join(b.data, "imports", done.Before)); err != nil {
		t.Fatal("se guarda igual", err)
	}
}

func TestImportSilences(t *testing.T) {
	b := newBench(t)
	b.fill()
	_, m := b.export()
	silence := func(device, finding string) map[string]any {
		return map[string]any{"device": device, "finding": finding, "reason": "No hay NTP", "who": "other", "since": "2020-01-01T00:00:00Z", "fingerprint": "h1"}
	}
	fileData(m)["silences"] = []any{silence("switch", "a b")}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/settings/import/simulacro", role: "admin", body: m}); w.Code != 400 {
		t.Fatal("hallazgo con espacio", w.Code)
	}
	fileData(m)["silences"] = []any{silence("nadie", "ntp")}
	if s := b.simulate(m, false); len(s.Conflicts) != 1 || (*s.Conflicts[0].Texts)["message"].Key != "import.conflict.device" {
		t.Fatalf("%+v", s.Conflicts)
	}
	fileData(m)["silences"] = []any{silence("switch", "ntp")}
	s := b.simulate(m, false)
	if k, r := b.imp(m, s.Fingerprint, false); k != 200 {
		t.Fatal(k, r)
	}
	l, _ := b.s.Silences.From(ctx, "switch")
	if x := l["ntp"]; x.Who != "admin" || x.When.Year() == 2020 || x.Reason != "No hay NTP" {
		t.Fatalf("entra a nombre de quien importa: %+v", x)
	}
}

// B8: una programada importada con aviso entra por confirmar, sin permiso del ejecutor; el simulacro enseña qué hará y su
// aviso. El dueño la confirma con PIN, con su 428 de siempre.
func TestImportScheduledWithWarning(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.notices = map[string]string{"Gi0/5": "Se cae el AP de la sala"}
	b.ej.mu.Unlock()
	b.s.Actions.Refresh()
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/9", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), nil)
	_, m := b.export()
	base := fileData(m)["scheduledChanges"].([]any)[0].(map[string]any)
	other := func(id, port string) map[string]any {
		x := map[string]any{}
		for k, v := range base {
			x[k] = v
		}
		x["id"], x["port"] = id, port
		return x
	}
	const withWarning, noWarning = "0197a000-0000-7000-8000-0000000000f5", "0197a000-0000-7000-8000-0000000000f6"
	fileData(m)["scheduledChanges"] = []any{base, other(withWarning, "Gi0/5"), other(noWarning, "Gi0/9")}
	s := b.simulate(m, true)
	enters := map[string]string{}
	for _, c := range s.Adds {
		if c.ScheduledChange == nil {
			t.Fatalf("sin detalle: %+v", c)
		}
		enters[c.Id] = string(c.ScheduledChange.Enters) + " " + textOf(c.ScheduledChange.Warning) + " " + c.ScheduledChange.Action + " " + c.ScheduledChange.Port
	}
	if enters[withWarning] != "por_confirmar Se cae el AP de la sala bounce Gi0/5" || enters[noWarning] != "activa \x00 bounce Gi0/9" {
		t.Fatalf("%q %+v", enters, s.Conflicts)
	}
	if !slices.ContainsFunc(s.Notices, func(a api.ImportWarning) bool {
		return (*a.Texts)["message"].Key == "import.warning.to_confirm"
	}) {
		t.Fatalf("%+v", s.Notices)
	}
	b.ej.mu.Lock()
	b.ej.permissions = nil
	b.ej.mu.Unlock()
	if k, r := b.imp(m, s.Fingerprint, true); k != 200 {
		t.Fatal(k, r)
	}
	if slices.ContainsFunc(b.ej.permissions, func(x orders.Permission) bool { return x.ID == withWarning }) {
		t.Fatal("la de aviso no tiene permiso hasta confirmarla")
	}
	var l struct{ Data []api.ScheduledChange }
	b.good(req{method: "GET", rpath: "/api/v1/scheduledChanges", role: "admin"}, &l)
	i := slices.IndexFunc(l.Data, func(p api.ScheduledChange) bool { return p.Id.String() == withWarning })
	if i < 0 || l.Data[i].Active || l.Data[i].ToConfirm == nil || !*l.Data[i].ToConfirm || textOf(l.Data[i].Warning) != "Se cae el AP de la sala" {
		t.Fatalf("%+v", l.Data)
	}

	rpath := "/scheduledChanges/" + withWarning + "/confirm"
	if w := b.ask(b.withPIN("POST", rpath, map[string]any{})); w.Code != 428 {
		t.Fatal("sin «entiendo», 428:", w.Code, w.Body)
	}
	noPin := b.withPIN("POST", rpath, map[string]any{"confirmed": true})
	noPin.cab = nil
	if w := b.ask(noPin); w.Code != 401 {
		t.Fatal("sin PIN:", w.Code, w.Body)
	}
	var p api.ScheduledChange
	b.good(b.withPIN("POST", rpath, map[string]any{"confirmed": true}), &p)
	if !p.Active || (p.ToConfirm != nil && *p.ToConfirm) || p.Warning != nil || p.Who != "admin" {
		t.Fatalf("%+v", p)
	}
	if !slices.ContainsFunc(b.ej.permissions, func(x orders.Permission) bool { return x.ID == withWarning && x.Confirmed && x.Who == "admin" }) {
		t.Fatal("confirmada sin permiso del ejecutor", b.ej.permissions)
	}
	for _, id := range []string{withWarning, noWarning} { // ya no está por confirmar, o nunca lo estuvo
		if w := b.ask(b.withPIN("POST", "/scheduledChanges/"+id+"/confirm", map[string]any{"confirmed": true})); w.Code != 409 || !strings.Contains(w.Body.String(), "error.scheduledChange.not_pending_confirmation") {
			t.Fatal(id, w.Code, w.Body)
		}
	}
	if w := b.ask(b.withPIN("POST", "/scheduledChanges/0197a000-0000-7000-8000-0000000000ff/confirm", map[string]any{"confirmed": true})); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}

// Importar la propia exportación no toca una programada activa en un puerto con aviso: no «cambia», sigue activa y
// conserva su permiso. Solo las nuevas o las que cambian, con aviso, entran por confirmar.
func TestOutboundAndRoundKeepsScheduledWithWarning(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.ej.mu.Lock()
	b.ej.notices = map[string]string{"Gi0/5": "Se cae el AP de la sala"}
	b.ej.mu.Unlock()
	b.s.Actions.Refresh()
	var p api.ScheduledChange
	b.good(b.withPIN("POST", "/scheduledChanges", map[string]any{"action": "bounce", "port": "Gi0/5", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}), &p)
	_, m := b.export()
	s := b.simulate(m, true)
	if len(s.Adds)+len(s.Changes)+len(s.Removes)+len(s.Conflicts) != 0 {
		t.Fatalf("la propia exportación no cambia nada: %+v", s)
	}
	b.ej.mu.Lock()
	b.ej.requested = nil
	b.ej.mu.Unlock()
	if k, r := b.imp(m, s.Fingerprint, true); k != 200 {
		t.Fatal(k, r)
	}
	if slices.Contains(b.ej.requested, "DELETE /permisos/"+p.Id.String()) {
		t.Fatal("le quitó el permiso")
	}
	x, err := b.s.Scheduler.Una(ctx, p.Id.String())
	if err != nil || !x.Active || x.ToConfirm {
		t.Fatalf("%+v %v", x, err)
	}
}

// 0.2: las medidas del piso van y vuelven en el archivo; el fondo (una imagen aparte) no viaja y el piso que ya existe conserva el suyo.
func TestMeasurementsOfFloorGoAndReturn(t *testing.T) {
	b := newBench(t)
	b.fill() // pb con fondo
	b.good(req{method: "PUT", rpath: prefix + "/home/floors/pb", role: "admin", body: map[string]any{"title": "Planta baja", "widthCm": 800, "depthCm": 1000}}, nil)
	_, m := b.export()
	p := fileData(m)["floors"].([]any)[0].(map[string]any)
	if p["widthCm"] != float64(800) || p["depthCm"] != float64(1000) || p["background"] != nil {
		t.Fatalf("%v", p)
	}
	p["widthCm"] = 900
	p["rooms"] = p["rooms"].([]any)[:1] // el otro cuarto es hostil a propósito y no se puede volver a guardar
	matters := func() {
		t.Helper()
		if c, x := b.imp(m, b.simulate(m, false).Fingerprint, false); c != 200 {
			t.Fatal(c, x)
		}
	}
	matters()
	pb, _ := b.s.floor("pb")
	if pb.WidthCm == nil || *pb.WidthCm != 900 || *pb.BackgroundCm != 1000 || pb.Background == nil {
		t.Fatalf("%+v", pb)
	}
	delete(p, "widthCm")
	delete(p, "depthCm")
	p["title"] = "Otra"
	matters()
	if pb, _ = b.s.floor("pb"); pb.WidthCm == nil || *pb.WidthCm != 900 || pb.Background == nil || pb.Title != "Otra" {
		t.Fatalf("sin medidas en el archivo, se quedan las de aquí: %+v", pb)
	}
}

// Audit 0.3 N1: an 8 MB file of «{}» in datos.equipos took the núcleo's heap to 4.6 GB (512 KB: 479 MB). The size of what a file
// would become is checked before decoding it.
func TestImportWithTooManyItems(t *testing.T) {
	b := newBench(t)
	spends := func(c string) (uint64, *httptest.ResponseRecorder) {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		w := b.ask(req{method: "POST", rpath: "/api/v1/settings/import/simulacro", role: "admin", body: c})
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc, w
	}
	base, _ := spends(`{"format":1}`) // what any request costs in this test bench (it rereads the contract)
	for _, c := range []string{
		`{"format":1,"data":{"devices":[` + strings.Repeat(`{},`, 200_000) + `{}]}}`,
		`{"format":1,"data":{"devices":[` + strings.Repeat(`[`, 200) + strings.Repeat(`]`, 200) + `]}}`,
	} {
		d, w := spends(c)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "error.import.too_many") {
			t.Fatalf("%d %.300s", w.Code, w.Body)
		}
		if d > base+16<<20 {
			t.Fatalf("allocated %d MB more than a tiny request to say no", (d-base)>>20)
		}
	}
}

func TestMeasureJson(t *testing.T) {
	list := func(n int) string { return "[" + strings.TrimSuffix(strings.Repeat("1,", n), ",") + "]" }
	object := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `"k%d":1,`, i)
		}
		return "{" + strings.TrimSuffix(b.String(), ",") + "}"
	}
	for c, good := range map[string]bool{list(maxItems): true, list(maxItems + 1): false, object(maxItems): true, object(maxItems + 1): false,
		strings.Repeat("[", maxDeep) + strings.Repeat("]", maxDeep): true, strings.Repeat("[", maxDeep+1) + strings.Repeat("]", maxDeep+1): false} {
		if err := measureJSON([]byte(c)); (err == nil) != good {
			t.Errorf("%.40s…: %v", c, err)
		}
	}
}

// Audit 0.3: importing accepted floor ids that the API then rejects (so the floor could never be edited); now the same rule.
func TestImportIdOfFloorHowApi(t *testing.T) {
	b := newBench(t)
	b.fill()
	_, m := b.export()
	d := fileData(m)
	other := func(id string) {
		d["floors"] = append(d["floors"].([]any)[:1], map[string]any{"id": id, "title": "Azotea", "heightCm": 260, "wallSegments": []any{}, "rooms": []any{}, "drawing": map[string]any{}})
	}
	other("azotea")
	if w := b.ask(req{method: "POST", rpath: "/api/v1/settings/import/simulacro", role: "admin", body: m}); w.Code != 200 {
		t.Fatalf("a good id: %d %.300s", w.Code, w.Body)
	}
	other("Planta Baja")
	if w := b.ask(req{method: "POST", rpath: "/api/v1/settings/import/simulacro", role: "admin", body: m}); w.Code != 400 {
		t.Fatalf("%d %.300s", w.Code, w.Body)
	}
}
