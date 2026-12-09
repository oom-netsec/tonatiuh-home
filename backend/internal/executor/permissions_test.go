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
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/8":{"bloquea":["vlan"]},"Gi0/7":{"bloquea":["apagar"]},"Gi0/9":{"aviso":"AP de la sala"},"Gi0/16":{"bloquea":["vlan"]}}`), 0o600)
	return b
}

// manana a las 4:00 de la casa son las 10:00 UTC.
func permission(action, port string) orders.NewPermission {
	return orders.NewPermission{PIN: pin, Permission: orders.Permission{ID: ids.New(), Action: action, Port: port, When: scheduler.When{Type: "una", Date: "2026-12-02", Hour: "04:00"}, Timezone: "Etc/GMT+6", Who: "jefe", Origin: lan}}
}

var fourWings = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func (b *bench) runPermission(id string, due time.Time) (orders.State, error) {
	b.t.Helper()
	or := orders.Occasion{ID: ids.New(), Due: due}
	if _, err := b.a.RunPermission(ctx, id, or); err != nil {
		return orders.State{}, err
	}
	b.a.Wait()
	return b.a.State(or.ID)
}

func TestAllow(t *testing.T) {
	b := withClock(t)
	for name, c := range map[string]struct {
		f    func(*orders.NewPermission)
		http int
	}{
		"Gi0/8":           {func(p *orders.NewPermission) { p.Port, p.Confirmed = "Gi0/8", true }, 403},
		"Gi0/7":           {func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/7", "poe_prender", true }, 403},
		"algo bloqueado":  {func(p *orders.NewPermission) { p.Port = "Gi0/16" }, 403},
		"aviso: apagar":   {func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "apagar", true }, 403},
		"aviso: vlan":     {func(p *orders.NewPermission) { p.Port, p.Action, p.Confirmed = "Gi0/9", "descripcion", true }, 403},
		"aviso sin leer":  {func(p *orders.NewPermission) { p.Port = "Gi0/9" }, 428},
		"guardar":         {func(p *orders.NewPermission) { p.Action = "guardar" }, 400},
		"no existe":       {func(p *orders.NewPermission) { p.Action = "plan" }, 400},
		"PIN malo":        {func(p *orders.NewPermission) { p.PIN = "000000" }, 401},
		"ya pasó":         {func(p *orders.NewPermission) { p.When.Date = "2026-12-01"; p.When.Hour = "12:00" }, 400},
		"muy lejos":       {func(p *orders.NewPermission) { p.When.Date = "2028-01-01" }, 400},
		"sin hora":        {func(p *orders.NewPermission) { p.When.Hour = "" }, 400},
		"zona":            {func(p *orders.NewPermission) { p.Timezone = "Marte/Olimpo" }, 400},
		"de fuera":        {func(p *orders.NewPermission) { p.Origin = "203.0.113.9" }, 403},
		"VLAN que no hay": {func(p *orders.NewPermission) { p.Action, p.Value = "vlan", text("77") }, 400},
		"sin reloj":       {func(p *orders.NewPermission) { b.a.perm.sync = func() bool { return false } }, 503},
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
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.De(err).Code != "igual" {
		t.Error(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "programadas.json"))
	if i, _ := os.Stat(filepath.Join(b.dir, "programadas.json")); strings.Contains(string(d), pin) || i.Mode().Perm() != 0o600 {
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
	if _, err := b.a.Allow(ctx, p); code(err) != 409 || fault.De(err).Code != "tope" {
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
	no := func(what string, due time.Time, http int) {
		t.Helper()
		if _, err := b.runPermission(p.ID, due); code(err) != http || len(b.ag.Writes()) != 0 {
			t.Fatal(what, err, b.ag.Writes())
		}
	}
	no("antes de su hora", fourWings, 409)
	b.clock.t = fourWings.Add(-hourMargin - time.Second)
	no("todavía no", fourWings, 409)
	b.clock.t = fourWings.Add(hourMargin + time.Second)
	no("ya pasó", fourWings, 409)
	b.clock.t = fourWings.Add(2 * time.Second)
	no("a otra hora", fourWings.Add(time.Second), 409)
	b.a.perm.sync = func() bool { return false }
	no("sin hora de fiar", fourWings, 409)
	b.a.perm.sync = func() bool { return true }
	if _, err := b.runPermission(ids.New(), fourWings); code(err) != 404 {
		t.Fatal("sin permiso", err)
	}
	if e, err := b.runPermission(p.ID, fourWings); err != nil || e.Phase != orders.Done || e.Action != "bounce" {
		t.Fatal(e, err)
	}
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 404 || len(b.in(adminOid+"."+idx(5))) != 2 {
		t.Fatal("se corrió dos veces", err)
	}
}

// Semanal: cada ocasión una vez, aunque el servicio se reinicie o la hora regrese.
func TestWeeklyRun(t *testing.T) {
	b := withClock(t)
	p := permission("bounce", "Gi0/5")
	p.When = scheduler.When{Type: "semanal", Hour: "04:00", Days: []string{"miercoles"}}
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
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || len(b.in(adminOid+"."+idx(5))) != 4 {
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
		"ahora protegido": {"bounce", func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"bloquea":["vlan"],"aviso":"x"}}`), 0o600)
		}, 403, "error.programada.puerto"},
		"ahora con aviso": {"bounce", func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"aviso":"AP"}}`), 0o600)
		}, 409, "programada.no.aviso"},
		"ahora en la lista": {"bounce", func(b *bench) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{}}`), 0o600)
		}, 409, "programada.no.aviso"},
		"otro PIN":          {"bounce", func(b *bench) { b.otherPIN() }, 409, "programada.no.pin_cambio"},
		"índice que cambia": {"bounce", func(b *bench) { b.a.e = otherName{b.a.e, nameOid + "." + idx(5)} }, 409, "programada.no.cambio"},
		"descripción ajena": {"descripcion", func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "lo cambió otro") }, 409, "programada.no.cambio"},
		"lista dañada":      {"bounce", func(b *bench) { os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{`), 0o600) }, 503, "error.ejecutor.protegidos"},
		"otra descripción":  {"bounce", func(b *bench) { b.ag.Set(aliasOid+"."+idx(5), "TV") }, 409, "programada.no.cambio"},
		"otro índice":       {"bounce", func(b *bench) { b.ag.Set(nameOid+"."+idx(5), "Gi0/6") }, 400, "error.accion.puerto_inexistente"},
		"ya está apagado":   {"apagar", func(b *bench) { b.ag.Set(adminOid+"."+idx(5), 2) }, 409, "accion.no_aplica.ya_apagado"},
		"ya no da energía":  {"poe_apagar", func(b *bench) { b.ag.Set(poeOid+".1.5", 2) }, 409, "accion.no_aplica.poe_ya_apagado"},
		"ahora troncal":     {"vlan", func(b *bench) { b.ag.Set(modeOid+"."+idx(5), 1) }, 400, "error.accion.troncal"},
		"sin PIN":           {"bounce", func(b *bench) { b.a.guard.hash = nil }, 503, "error.ejecutor.sin_pin"},
		"el switch callado": {"bounce", func(b *bench) { b.ag.Mute(true) }, 502, "error.switch.no_contesta"},
		"otra acción corre": {"bounce", func(b *bench) { b.a.turn.Lock() }, 409, "error.accion.ocupado"},
	} {
		t.Run(name, func(t *testing.T) {
			b := withClock(t)
			p := permission(c.action, "Gi0/5")
			if c.action == "vlan" {
				p.Value = text("10")
			} else if c.action == "descripcion" {
				p.Value = text("nueva")
			}
			if _, err := b.a.Allow(ctx, p); err != nil {
				t.Fatal(err)
			}
			b.clock.t = fourWings.Add(time.Second)
			if _, err := b.a.Available(ctx); err != nil { // lo recién visto tampoco vale
				t.Fatal(err)
			}
			c.passes(b)
			if _, err := b.runPermission(p.ID, fourWings); code(err) != c.http || fault.De(err).Text.Key != c.keyName {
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
	rpath := filepath.Join(b.dir, "programadas.json")
	os.WriteFile(rpath, []byte(`[{"id":`), 0o600)
	b.restart()
	b.a.perm.sync = func() bool { return true }
	b.clock.t = fourWings.Add(-time.Hour)
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); code(err) != 503 || fault.De(err).Text.Key != "error.ejecutor.sin_anotar" {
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
	b.good(req{action: "descripcion", value: text("x")}) // lo demás sigue
}

func TestSchedulableByPort(t *testing.T) {
	b := withClock(t)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/8":{"bloquea":["vlan"]},"Gi0/7":{"bloquea":["apagar"]},"Gi0/9":{"aviso":"AP de la sala"},"Gi0/16":{"bloquea":["vlan"]}}`), 0o600)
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
	all := slices.DeleteFunc(slices.Clone(orders.Actions), func(a string) bool { return a == "guardar" })
	for p, want := range map[string]string{"Gi0/8": "", "Gi0/7": "", "Gi0/16": "", "Gi0/9": "bounce poe_reiniciar", "Gi0/5": strings.Join(all, " ")} {
		if de[p] != want {
			t.Errorf("%s: %q", p, de[p])
		}
	}
	b.ag.Set(adminOid+"."+idx(5), 2) // apagado hoy: mañana quizá no
	b.clock.passes(2 * currentSeen)
	if d, _ = b.a.Available(ctx); !slices.Contains(d[1].Schedulable, "apagar") {
		t.Error(d[1])
	}
}

// otroNombre: el índice cambia de puerto justo después de leer la lista.
type otherName struct {
	device
	oid string
}

func (or otherName) Read(ctx context.Context, oid string) (snmp.Value, error) {
	v, err := or.device.Read(ctx, oid)
	if oid == or.oid {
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
	rpath := filepath.Join(b.dir, "otro.env")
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
	if _, err := b.runPermission(p.ID, fourWings); code(err) != 409 || fault.De(err).Text.Key != "programada.no.pin_cambio" || len(b.ag.Writes()) != 0 {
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
	if d, _ := os.ReadFile(filepath.Join(b.dir, "programadas.json")); strings.Count(string(d), `"revocado":true`) != 2 {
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
	q.When = scheduler.When{Type: "semanal", Hour: "04:00", Days: []string{"miercoles"}}
	b.clock.t = fourWings.Add(time.Minute)
	if _, err := b.a.Allow(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.runPermission(q.ID, fourWings); code(err) != 409 || len(b.ag.Writes()) != 0 {
		t.Fatal(err)
	}
	// bloqueado solo desde la VPN: tampoco
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"vpnBloquea":["apagar"]}}`), 0o600)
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
	}{{`{"Gi0/9":{"aviso":"AP de la sala"}}`, true}, {`{"Gi0/9":{"aviso":"AP y cámaras"}}`, false}, {`{"Gi0/9":{}}`, false}, {`{}`, false}} {
		b := withClock(t)
		p := permission("bounce", "Gi0/9")
		p.Confirmed = true
		if _, err := b.a.Allow(ctx, p); err != nil {
			t.Fatal(err)
		}
		b.clock.t = fourWings
		os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(c.after), 0o600)
		e, err := b.runPermission(p.ID, fourWings)
		if c.runs && (err != nil || e.Phase != orders.Done) || !c.runs && (code(err) != 409 || len(b.ag.Writes()) != 0) {
			t.Error(c.after, e, err)
		}
	}
	b := withClock(t) // en la lista, sin aviso: lo mismo que con aviso, sin «Entiendo»
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{}}`), 0o600)
	if _, err := b.a.Allow(ctx, permission("apagar", "Gi0/5")); code(err) != 403 {
		t.Error(err)
	}
	if _, err := b.a.Allow(ctx, permission("bounce", "Gi0/5")); err != nil {
		t.Error(err)
	}
}

// La descripción semanal no se estorba a sí misma.
func TestWeeklyDescription(t *testing.T) {
	b := withClock(t)
	p := permission("descripcion", "Gi0/5")
	p.Value = text("de noche")
	p.When = scheduler.When{Type: "semanal", Hour: "04:00", Days: []string{"miercoles"}}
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
