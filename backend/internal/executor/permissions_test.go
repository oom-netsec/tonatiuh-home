package executor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/snmp"
)

// conReloj: el banco a las 2026-12-01 18:00 UTC, con la hora sincronizada.
func withClock(t *testing.T) *bench {
	b := newBench(t)
	b.clock.t = time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	b.a.perm.sync = func() bool { return true }
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/8":{"blocks":["vlan"]},"Gi0/7":{"blocks":["apagar"]},"Gi0/9":{"warning":"AP de la sala"},"Gi0/16":{"blocks":["vlan"]}}`), 0o600)
	return b
}

// manana a las 4:00 de la casa son las 10:00 UTC.
func permission(action, port string) orders.NewPermission {
	return orders.NewPermission{PIN: pin, Permission: orders.Permission{ID: ids.New(), Action: action, Port: port, When: scheduler.When{Type: "once", Date: "2026-12-02", Hour: "04:00"}, Timezone: "Etc/GMT+6", Who: "jefe", Origin: lan}}
}

var fourWings = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func (b *bench) runPermission(id string, due time.Time) (orders.State, error) {
	b.t.Helper()
	o := orders.Occasion{ID: ids.New(), Due: due}
	if _, err := b.a.RunPermission(ctx, id, o); err != nil {
		return orders.State{}, err
	}
	b.a.Wait()
	return b.a.State(o.ID)
}

func TestAllow(t *testing.T) {
	b := withClock(t)
	for name, c := range map[string]struct {
		f    func(*orders.NewPermission)
		http int
	}{
		"Gi0/8":           {f: func(p *orders.NewPermission) { p.Port, p.Confirmed = "Gi0/8", true }, http: 403},
		"Gi0/7":           {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/7", "poe_on", true }, http: 403},
		"algo bloqueado":  {f: func(p *orders.NewPermission) { p.Port = "Gi0/16" }, http: 403},
		"aviso: apagar":   {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "off", true }, http: 403},
		"aviso: vlan":     {f: func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "description", true }, http: 403},
		"aviso sin leer":  {f: func(p *orders.NewPermission) { p.Port = "Gi0/9" }, http: 428},
		"save":            {f: func(p *orders.NewPermission) { p.Action = "save" }, http: 400},
		"no existe":       {f: func(p *orders.NewPermission) { p.Action = "plan" }, http: 400},
		"PIN malo":        {f: func(p *orders.NewPermission) { p.PIN = "000000" }, http: 401},
		"ya pasó":         {f: func(p *orders.NewPermission) { p.When.Date = "2026-12-01"; p.When.Hour = "12:00" }, http: 400},
		"muy lejos":       {f: func(p *orders.NewPermission) { p.When.Date = "2028-01-01" }, http: 400},
		"sin hora":        {f: func(p *orders.NewPermission) { p.When.Hour = "" }, http: 400},
		"timezone":        {f: func(p *orders.NewPermission) { p.Timezone = "Marte/Olimpo" }, http: 400},
		"de fuera":        {f: func(p *orders.NewPermission) { p.Origin = "203.0.113.9" }, http: 403},
		"VLAN que no hay": {f: func(p *orders.NewPermission) { p.Action, p.Value = "vlan", text("77") }, http: 400},
		"sin reloj":       {f: func(p *orders.NewPermission) { b.a.perm.sync = func() bool { return false } }, http: 503},
	} {
		b.a.perm.sync = func() bool { return true }
		p := permission("bounce", "Gi0/5")
		c.f(&p)
		if _, err := b.a.Allow(ctx, p); code(err) != c.http {
			t.Error(name, err)
		}
	}
	if l := b.a.Permissions(); len(l) != 0 || len(b.ag.Writes()) != 0 {
		t.Fatal(l)
	}
	b.a.perm.sync = func() bool { return true }
	p := permission("bounce", "Gi0/9")
	p.Confirmed = true
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.ID = ids.New()
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.From(err).Code != "same" {
		t.Error(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "scheduledChanges.json"))
	if i, _ := os.Stat(filepath.Join(b.dir, "scheduledChanges.json")); strings.Contains(string(d), pin) || i.Mode().Perm() != 0o600 {
		t.Error("el PIN quedó guardado, o los permisos", i.Mode())
	}
	for n := 1; n < maxPermissions; n++ {
		p := permission("bounce", "Gi0/5")
		p.When.Hour = fmt.Sprintf("05:%02d", n)
		if _, err := b.a.Allow(ctx, p); err != nil {
			t.Fatal(n, err)
		}
	}
	p = permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.From(err).Code != "limit" {
		t.Error(err)
	}
	b.restart()
	if len(b.a.Permissions()) != maxPermissions {
		t.Error("no sobreviven al reinicio")
	}
}

func TestRunPermission(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	sin := func(what string, due time.Time, http int) {
		t.Helper()
		if _, err := b.runPermission(p.ID, due); code(err) != http || len(b.ag.Writes()) != 0 {
			t.Fatal(what, err, b.ag.Writes())
		}
	}
	sin("antes de su hora", fourWings, 409)
	b.clock.t = fourWings.Add(-hourMargin - time.Second)
	sin("todavía no", fourWings, 409)
	b.clock.t = fourWings.Add(hourMargin + time.Second)
	sin("ya pasó", fourWings, 409)
	b.clock.t = fourWings.Add(2 * time.Second)
	sin("a otra hora", fourWings.Add(time.Second), 409)
	b.a.perm.sync = func() bool { return false }
	sin("sin hora de fiar", fourWings, 409)
	b.a.perm.sync = func() bool { return true }
	if _, err := b.runPermission(ids.New(), fourWings); code(err) != 404 {
		t.Fatal("sin permiso", err)
	}
	if e, err := b.runPermission(p.ID, fourWings); err != nil || e.Phase != orders.Done || e.Action != "bounce" {
		t.Fatal(e, err)
	}
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 404 || len(b.en(adminOid+"."+idx(5))) != 2 {
		t.Fatal("se corrió dos veces", err)
	}
}

// Semanal: cada ocasión una vez, aunque el servicio se reinicie o la hora regrese.
func TestWeeklyRun(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	p.When = scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"wednesday"}}
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	for week := range 2 {
		touches := fourWings.AddDate(0, 0, 7*week)
		b.clock.t = touches.Add(time.Second)
		if e, err := b.runPermission(p.ID, touches); err != nil || e.Phase != orders.Done {
			t.Fatal(e, err)
		}
		b.restart()
		b.a.perm.sync = func() bool { return true }
		if _, err := b.runPermission(p.ID, touches); code(err) != 409 {
			t.Fatal("otra vez tras reiniciar", err)
		}
	}
	b.clock.t = fourWings.Add(time.Second) // la hora regresó una semana
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || len(b.en(adminOid+"."+idx(5))) != 4 {
		t.Fatal("la hora regresó y lo repitió", err)
	}
	if err := b.a.Remove(p.ID); err != nil || len(b.a.Permissions()) != 0 {
		t.Fatal(err)
	}
	if err := b.a.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
}

// A su hora se revalida todo, y la ocasión se gasta igual.
func TestRevalidatesToHour(t *testing.T) {
	for name, c := range map[string]struct {
		action  string
		passes  func(*bench)
		http    int
		keyName string
	}{
		"ahora protegido": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"blocks":["vlan"],"warning":"x"}}`), 0o600)
		}, http: 403, keyName: "error.scheduledChange.port"},
		"ahora con aviso": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"warning":"AP"}}`), 0o600)
		}, http: 409, keyName: "scheduledChange.skipped.warning"},
		"ahora en la lista": {action: "bounce", passes: func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{}}`), 0o600)
		}, http: 409, keyName: "scheduledChange.skipped.warning"},
		"otro PIN":          {action: "bounce", passes: func(b *bench) { b.otherPIN() }, http: 409, keyName: "scheduledChange.skipped.pin_change"},
		"índice que cambia": {action: "bounce", passes: func(b *bench) { b.a.e = otherName{b.a.e, nameOid + "." + idx(5)} }, http: 409, keyName: "scheduledChange.skipped.change"},
		"descripción ajena": {action: "description", passes: func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "lo cambió otro") }, http: 409, keyName: "scheduledChange.skipped.change"},
		"lista dañada":      {action: "bounce", passes: func(b *bench) { os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{`), 0o600) }, http: 503, keyName: "error.executor.protected"},
		"otra descripción":  {action: "bounce", passes: func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "TV") }, http: 409, keyName: "scheduledChange.skipped.change"},
		"otro índice":       {action: "bounce", passes: func(b *bench) { b.ag.Set(nameOid+"."+idx(5), "Gi0/6") }, http: 400, keyName: "error.action.port_not_found"},
		"ya está apagado":   {action: "off", passes: func(b *bench) { b.ag.Set(adminOid+"."+idx(5), 2) }, http: 409, keyName: "action.not_applicable.already_off"},
		"ya no da energía":  {action: "poe_off", passes: func(b *bench) { b.ag.Set(poeOid+".1.5", 2) }, http: 409, keyName: "action.not_applicable.poe_already_off"},
		"ahora troncal":     {action: "vlan", passes: func(b *bench) { b.ag.Set(modeOid+"."+idx(5), 1) }, http: 400, keyName: "error.action.trunk"},
		"sin PIN":           {action: "bounce", passes: func(b *bench) { b.a.guard.hash = nil }, http: 503, keyName: "error.executor.no_pin"},
		"el switch callado": {action: "bounce", passes: func(b *bench) { b.ag.Mute(true) }, http: 502, keyName: "error.switch.not_answering"},
		"otra acción corre": {action: "bounce", passes: func(b *bench) { b.a.turn.Lock() }, http: 409, keyName: "error.action.busy"},
	} {
		t.Run(name, func(t *testing.T) {
			b := withClock(t)
			p := permission(c.action, "Gi0/5")
			if c.action == "vlan" {
				p.Value = text("10")
			} else if c.action == "description" {
				p.Value = text("new")
			}
			if _, err := b.a.Allow(ctx, p); err != nil {
				t.Fatal(err)
			}
			b.clock.t = fourWings.Add(time.Second)
			if _, err := b.a.Available(ctx); err != nil { // lo recién visto tampoco vale
				t.Fatal(err)
			}
			c.passes(b)
			if _, err := b.runPermission(p.ID, fourWings); code(err) != c.http || fault.From(err).Text.Key != c.keyName {
				t.Fatal(err)
			}
			b.ag.Mute(false)
			if len(b.ag.Writes()) != 0 || len(b.a.Permissions()) != 0 {
				t.Fatal("escribió, o se puede repetir", b.ag.Writes(), b.a.Permissions())
			}
		})
	}
}

// Si no se puede anotar que se gastó, no se corre; y un archivo dañado no corre ni pierde nada.
func TestPermissionsInDisk(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	b.clock.t = fourWings
	b.a.c.Journal = filepath.Join(b.dir, "no", "cabe")
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 503 || len(b.ag.Writes()) != 0 || len(b.a.Permissions()) != 1 {
		t.Fatal(err)
	}
	rpath := filepath.Join(b.dir, "scheduledChanges.json")
	os.WriteFile(rpath, []byte(`[{"id":`), 0o600)
	b.restart()
	b.a.perm.sync = func() bool { return true }
	b.clock.t = fourWings.Add(-time.Hour)
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); code(err) != 503 || fault.From(err).Text.Key != "error.executor.not_recorded" {
		t.Fatal(err)
	}
	if err := b.a.Remove(p.ID); code(err) != 503 {
		t.Fatal(err)
	}
	b.clock.t = fourWings
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 404 {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(rpath); string(d) != `[{"id":` {
		t.Error("pisó lo dañado")
	}
	b.good(req{action: "description", value: text("x")}) // lo demás sigue
}

func TestSchedulableByPort(t *testing.T) {
	b := withClock(t)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/8":{"blocks":["vlan"]},"Gi0/7":{"blocks":["apagar"]},"Gi0/9":{"warning":"AP de la sala"},"Gi0/16":{"blocks":["vlan"]}}`), 0o600)
	d, err := b.a.Available(ctx)
	if err != nil {
		t.Fatal(err)
	}
	de := map[string]string{}
	for _, x := range d {
		if x.Port != nil {
			de[*x.Port] = strings.Join(x.Schedulable, " ")
			if (x.NotSchedulable == nil) != (len(x.Schedulable) > 0) {
				t.Error(*x.Port)
			}
		}
	}
	all := slices.DeleteFunc(slices.Clone(orders.Actions), func(a string) bool { return a == "save" })
	for p, want := range map[string]string{"Gi0/8": "", "Gi0/7": "", "Gi0/16": "", "Gi0/9": "bounce poe_reiniciar", "Gi0/5": strings.Join(all, " ")} {
		if de[p] != want {
			t.Errorf("%s: %q", p, de[p])
		}
	}
	b.ag.Set(adminOid+"."+idx(5), 2) // apagado hoy: mañana quizá no
	b.clock.passes(2 * currentSeen)
	if d, _ = b.a.Available(ctx); !slices.Contains(d[1].Schedulable, "off") {
		t.Error(d[1])
	}
}

// otroNombre: el índice cambia de puerto justo después de leer la lista.
type otherName struct {
	device
	oid string
}

func (o otherName) Read(ctx context.Context, oid string) (snmp.Value, error) {
	v, err := o.device.Read(ctx, oid)
	if oid == o.oid {
		v.Text = "Gi0/6"
	}
	return v, err
}

// otroPIN: el mismo archivo, con otra sal.
func (b *bench) otherPIN() {
	h, err := hashWith("739164", []byte("fedcba9876543210"), 1000)
	if err != nil {
		b.t.Fatal(err)
	}
	rpath := filepath.Join(b.dir, "other.env")
	if err := os.WriteFile(rpath, []byte("PIN_HASH="+h+"\n"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	b.a.guard = NewGuard(rpath, b.clock.now)
}

func TestChangePinRevokes(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	r, err := b.a.Allow(ctx, p)
	if err != nil || r.Fingerprint != "" || r.Revoked {
		t.Fatal(r, err)
	}
	before := b.a.guard
	b.otherPIN()
	if l := b.a.Permissions(); !l[0].Revoked || l[0].Fingerprint != "" {
		t.Fatal(l)
	}
	b.a.perm.mu.Lock()
	b.a.revoke() // lo que hace al arrancar
	b.a.perm.mu.Unlock()
	b.a.guard = before // volver al de antes no lo revive
	b.clock.t = fourWings
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || fault.From(err).Text.Key != "scheduledChange.skipped.pin_change" || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
	// uno revocado no estorba al nuevo
	b = withClock(t)
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	b.a.perm.l[0].Revoked = true
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	// al arrancar con otro PIN, quedan revocados en disco
	b.a.perm.l[1].Fingerprint = "otra"
	if err := b.a.savePermissions(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if !b.a.perm.l[1].Revoked {
		t.Fatal("no se revocó al arrancar")
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "scheduledChanges.json")); strings.Count(string(d), `"revoked":true`) != 2 {
		t.Fatal(string(d))
	}
	// un archivo con el mismo id dos veces no se usa
	b.a.perm.l[1].ID = b.a.perm.l[0].ID
	if err := b.a.savePermissions(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if b.a.perm.failure == nil || len(b.a.Permissions()) != 0 {
		t.Fatal("ids repetidos")
	}
}

// Lo que pone el ejecutor no lo dice quien pide, y un id no se usa dos veces.
func TestPermissionWithoutTraps(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	p.Created, p.Last, p.InList, p.Warning, p.Fingerprint, p.Description = time.Time{}, fourWings.AddDate(-1, 0, 0), true, "x", "y", "z"
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	if x := b.a.perm.l[0]; !x.Created.Equal(b.clock.t) || !x.Last.IsZero() || x.InList || x.Warning != "" || x.Fingerprint != b.a.guard.Fingerprint() || x.Description == "z" {
		t.Fatalf("%+v", x)
	}
	p.When.Hour = "05:00"
	if _, err := b.a.Allow(ctx, p); code(err) != 409 {
		t.Fatal("el mismo id", err)
	}
	// una ocasión de antes de darse el permiso no es suya, aunque esté dentro del margen
	q := permission("bounce", "Gi0/5")
	q.When = scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"wednesday"}}
	b.clock.t = fourWings.Add(time.Minute)
	if _, err := b.a.Allow(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.runPermission(q.ID, fourWings); code(err) != 409 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
	// bloqueado solo desde la VPN: tampoco
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{"vpnBloquea":["apagar"]}}`), 0o600)
	q = permission("bounce", "Gi0/5")
	q.When.Date = "2026-12-05"
	if _, err := b.a.Allow(ctx, q); code(err) != 403 {
		t.Fatal(err)
	}
}

// Aviso aceptado: si es el mismo se corre; si cambió, no.
func TestAcceptedWarning(t *testing.T) {
	for _, c := range []struct {
		after string
		runs  bool
	}{{after: `{"Gi0/9":{"warning":"AP de la sala"}}`, runs: true}, {after: `{"Gi0/9":{"warning":"AP y cámaras"}}`, runs: false}, {after: `{"Gi0/9":{}}`, runs: false}, {after: `{}`, runs: false}} {
		b := withClock(t)
		p := permission("bounce", "Gi0/9")
		p.Confirmed = true
		if _, err := b.a.Allow(ctx, p); err != nil {
			t.Fatal(err)
		}
		b.clock.t = fourWings
		os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(c.after), 0o600)
		e, err := b.runPermission(p.ID, fourWings)
		if c.runs && (err != nil || e.Phase != orders.Done) || !c.runs && (code(err) != 409 || len(b.ag.Writes()) != 0) {
			t.Error(c.after, e, err)
		}
	}
	b := withClock(t) // en la lista, sin aviso: lo mismo que con aviso, sin «Entiendo»
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/5":{}}`), 0o600)
	if _, err := b.a.Allow(ctx, permission("off", "Gi0/5")); code(err) != 403 {
		t.Error(err)
	}
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Error(err)
	}
}

// La descripción semanal no se estorba a sí misma.
func TestWeeklyDescription(t *testing.T) {
	b := withClock(t)
	p := permission("description", "Gi0/5")
	p.Value = text("de noche")
	p.When = scheduler.When{Type: "weekly", Hour: "04:00", Days: []string{"wednesday"}}
	if _, err := b.a.Allow(ctx, p); err != nil {
		t.Fatal(err)
	}
	for week := range 2 {
		touches := fourWings.AddDate(0, 0, 7*week)
		b.clock.t = touches
		if e, err := b.runPermission(p.ID, touches); err != nil || e.Phase != orders.Done {
			t.Fatal(week, e, err)
		}
	}
}

// Quien la pidió ya no espera: no se empieza nada.
func TestWithoutNobodyThatWaitsNotThrows(t *testing.T) {
	b := withClock(t)
	c, end := context.WithCancel(ctx)
	end()
	if _, err := b.a.launch(c, ids.New(), validated{action: "bounce"}); code(err) != 503 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
}
