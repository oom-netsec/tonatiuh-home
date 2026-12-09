package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // zona horaria aunque la imagen no la traiga

	hora "tonatiuh/backend/internal/clock"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduler"
)

// Cambios programados. Aquí se guarda el permiso que se dio con el PIN, nunca el PIN. Quien lleva la agenda es el núcleo; este servicio solo corre algo si
// el permiso existe, él mismo ve que es su hora y esa ocasión no se ha gastado.
const (
	maxPermissions = 20
	hourMargin     = 5 * time.Minute
)

// soloAviso: lo único que se programa en un puerto con aviso, porque se restaura solo.
var warningOnly = []string{"bounce", "poe_reiniciar"}

type permissions struct {
	mu      sync.Mutex
	l       []orders.Permission
	sync    func() bool // nula: la del sistema
	failure error       // el archivo no se entiende: no se corre ni se programa nada
}

func (a *Actions) permissionsPath() string {
	if a.c.Journal == "" {
		return ""
	}
	if a.c.other() { // cada switch las suyas
		return filepath.Join(filepath.Dir(a.c.Journal), "programadas-"+a.c.Key+".json")
	}
	return filepath.Join(filepath.Dir(a.c.Journal), "programadas.json")
}

func (a *Actions) readPermissions() error {
	d, err := os.ReadFile(a.permissionsPath())
	if errors.Is(err, os.ErrNotExist) || a.permissionsPath() == "" {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(d, &a.perm.l)
	}
	for i, p := range a.perm.l {
		if !ids.Valid(p.ID) || slices.ContainsFunc(a.perm.l[:i], func(or orders.Permission) bool { return or.ID == p.ID }) {
			err = errors.Join(err, fmt.Errorf("permiso repetido o sin id: %q", p.ID))
		}
	}
	if err != nil { // dañado no quita lo demás: se queda sin programados hasta que alguien lo vea
		a.perm.l, a.perm.failure = nil, err
		a.log.Error("programadas", "error", err)
		return nil
	}
	a.revoke()
	return nil
}

// revocar los que se dieron con otro PIN. Para siempre: volver al PIN de antes no los revive.
func (a *Actions) revoke() {
	l, change := slices.Clone(a.perm.l), false
	for i := range l {
		if h := a.guard.Fingerprint(); h != "" && l[i].Fingerprint != h && !l[i].Revoked {
			l[i].Revoked, change = true, true
		}
	}
	if !change {
		return
	}
	if err := a.savePermissions(l); err != nil { // a su hora se vuelve a comparar
		a.log.Error("programadas", "error", err)
	}
}

// guardar todos de una vez, o nada. Con el candado.
func (a *Actions) savePermissions(l []orders.Permission) error {
	if a.perm.failure != nil {
		return a.perm.failure
	}
	rpath := a.permissionsPath()
	if rpath == "" {
		return errors.New("sin dónde guardar")
	}
	j, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(rpath), ".programadas-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), rpath)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if d, err := os.Open(filepath.Dir(rpath)); err == nil { // que el cambio de nombre también sobreviva a un corte
		_ = errors.Join(d.Sync(), d.Close())
	}
	a.perm.l = l
	return nil
}

func noSave(err error) error {
	return fault.NotAvailable("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").With(map[string]any{"motivo": "diario"})
}

func (a *Actions) goodHour() bool {
	if a.perm.sync != nil {
		return a.perm.sync()
	}
	return hora.Synced()
}

func noClock() error {
	return fault.Conflict("reloj", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.programada.reloj")
}

// programables en un puerto: por lo que es, no por cómo está ahora.
func schedulable(p port, rule orders.Protected, inList bool, limited func(string) *orders.Limited) []string {
	r := []string{}
	if slices.Contains(noTemplates, p.Name) || len(rule.Blocks) > 0 || len(rule.VPNBlocks) > 0 {
		return r
	}
	for _, x := range orders.Actions {
		l := limited(x)
		switch {
		case x == "guardar", strings.HasPrefix(x, "poe_") && !p.poe, x == "vlan" && p.trunk, l != nil && l.State == "rechazada":
		case inList && !slices.Contains(warningOnly, x):
		default:
			r = append(r, x)
		}
	}
	return r
}

func notSchedulable(p string) error {
	return fault.Forbidden("puerto", "En %s no se programa nada: está protegido", p).T("error.programada.puerto", "puerto", p)
}

// puedeProgramarse ese puerto y esa acción, y qué se correría.
func (a *Actions) canScheduled(ctx context.Context, p orders.Permission) (v validated, rule orders.Protected, inList bool, err error) {
	v, err = a.validate(ctx, orders.Action{Action: p.Action, Port: &p.Port, Value: p.Value, Origin: p.Origin, Confirmed: true})
	if err != nil {
		return v, rule, inList, err
	}
	vis, err := a.viewSeen(ctx)
	if err != nil {
		return v, rule, inList, err
	}
	prot, err := a.rules(vis)
	if err != nil {
		return v, rule, inList, noList(err)
	}
	rule, inList = prot[p.Port]
	a.mu.Lock()
	l := schedulable(v.p, rule, inList, a.limited)
	a.mu.Unlock()
	if !slices.Contains(l, p.Action) {
		return v, rule, inList, notSchedulable(p.Port)
	}
	return v, rule, inList, nil
}

// Permitir da el permiso, con el PIN.
func (a *Actions) Allow(ctx context.Context, or orders.NewPermission) (orders.Permission, error) {
	p := or.Permission
	z, err := time.LoadLocation(p.Timezone)
	if !ids.Valid(p.ID) || err != nil || p.Who == "" {
		return p, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	if !p.When.Valid() {
		return p, fault.Invalid("cuando", "Falta la fecha o los días").T("error.programada.cuando")
	}
	if !a.goodHour() {
		return p, fault.NotAvailable("reloj", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.programada.reloj")
	}
	now := a.now().UTC()
	sig, there := p.When.Next(now, z)
	if !there {
		return p, fault.Invalid("cuando", "Esa hora ya pasó").T("error.programada.pasada")
	}
	if sig.Sub(now) > scheduler.MaxDays*24*time.Hour {
		return p, fault.Invalid("cuando", "A lo más con %d días de anticipación", scheduler.MaxDays).T("error.programada.lejos", "n", scheduler.MaxDays)
	}
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return p, err
	}
	if rule.Warning != "" && !p.Confirmed {
		return p, fault.ConfirmMissing("%s", rule.Warning).T("error.accion.confirmar", "aviso", rule.Warning)
	}
	if p.Description, err = a.value(ctx, v.p, "descripcion"); err != nil {
		return p, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	if err := a.guard.Verify(or.PIN); err != nil {
		return p, err
	}
	p.Created, p.Last, p.InList, p.Warning, p.Fingerprint, p.Revoked = now, time.Time{}, inList, rule.Warning, a.guard.Fingerprint(), false
	if p.Switch = ""; a.c.other() {
		p.Switch = a.c.Key
	}
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	live := 0
	for _, x := range a.perm.l {
		if x.Revoked && x.ID != p.ID {
			continue
		}
		live++
		if x.ID == p.ID || x.Action == p.Action && x.Port == p.Port && x.When.Same(p.When) && textOf(x.Value) == textOf(p.Value) {
			return p, fault.Conflict("igual", "Ya hay una igual").T("error.programada.igual")
		}
	}
	if live >= maxPermissions {
		return p, fault.Conflict("tope", "Ya hay %d activas: cancela alguna", maxPermissions).T("error.programada.tope", "n", maxPermissions)
	}
	if err := a.savePermissions(append(slices.Clone(a.perm.l), p)); err != nil {
		a.log.Error("programadas", "error", err)
		return p, noSave(err)
	}
	p.Fingerprint = ""
	return p, nil
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Permisos que hay.
func (a *Actions) Permissions() []orders.Permission {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	l := append([]orders.Permission{}, a.perm.l...)
	for i := range l {
		l[i].Revoked, l[i].Fingerprint = l[i].Revoked || l[i].Fingerprint != a.guard.Fingerprint(), ""
	}
	return l
}

// Quitar un permiso. Si ya no está, tampoco corre: no es error.
func (a *Actions) Remove(id string) error {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	if err := a.savePermissions(slices.DeleteFunc(slices.Clone(a.perm.l), func(p orders.Permission) bool { return p.ID == id })); err != nil {
		a.log.Error("programadas", "error", err)
		return noSave(err)
	}
	return nil
}

// gastar la ocasión: se anota antes de intentarla, así que nunca se corre dos veces.
func (a *Actions) spend(id string, or orders.Occasion) (orders.Permission, error) {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	i := slices.IndexFunc(a.perm.l, func(p orders.Permission) bool { return p.ID == id })
	if i < 0 {
		return orders.Permission{}, fault.NotFound("Ese cambio programado no existe").T("error.programada.no_existe")
	}
	p, now := a.perm.l[i], a.now()
	z, err := time.LoadLocation(p.Timezone)
	if err != nil || !a.goodHour() || now.Sub(or.Due).Abs() > hourMargin || !p.When.Touches(or.Due, z) || !or.Due.After(p.Created) {
		return p, noClock()
	}
	if !or.Due.After(p.Last) {
		return p, fault.Conflict("gastada", "Ya acabó o se canceló").T("error.programada.acabada")
	}
	l := slices.Clone(a.perm.l)
	if l[i].Last = or.Due.UTC(); p.When.Type == "una" {
		l = slices.Delete(l, i, i+1)
	}
	if err := a.savePermissions(l); err != nil {
		a.log.Error("programadas", "error", err)
		return p, noSave(err)
	}
	return p, nil
}

// CorrerPermiso a su hora. Se revalida todo; lo que no pasa no se repite: la ocasión ya se gastó.
func (a *Actions) RunPermission(ctx context.Context, id string, or orders.Occasion) (orders.State, error) {
	var nothing orders.State
	if !ids.Valid(or.ID) {
		return nothing, fault.Invalid("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	p, err := a.spend(id, or)
	if err != nil {
		return nothing, err
	}
	if !a.guard.Active() {
		return nothing, fault.NotAvailable("ejecutor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.ejecutor.sin_pin").With(map[string]any{"motivo": "sin_pin"})
	}
	if p.Revoked || p.Fingerprint != a.guard.Fingerprint() {
		return nothing, fault.Conflict("cambio", "Cambió el PIN: cancélala y vuelve a programarla").T("programada.no.pin_cambio")
	}
	a.mu.Lock()
	a.seen = nil // a su hora no vale lo que se vio antes
	a.mu.Unlock()
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return nothing, err
	}
	if inList != p.InList || rule.Warning != p.Warning { // no es lo que se aceptó al programar
		return nothing, fault.Conflict("cambio", "Cambió el aviso de %s: vuelve a programarlo", p.Port).T("programada.no.aviso", "puerto", p.Port)
	}
	if err := a.sameIndex(ctx, v.p); errors.Is(err, errIndex) {
		return nothing, fault.Conflict("cambio", "%s ya no es el que se programó: cambió su descripción", p.Port).T("programada.no.cambio", "puerto", p.Port)
	} else if err != nil {
		return nothing, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	today, err := a.value(ctx, v.p, "descripcion")
	if err != nil {
		return nothing, fault.Device("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	if today != p.Description && (p.Action != "descripcion" || today != v.value) { // la suya de la semana pasada no cuenta como cambio
		return nothing, fault.Conflict("cambio", "%s ya no es el que se programó: cambió su descripción", p.Port).T("programada.no.cambio", "puerto", p.Port)
	}
	a.mu.Lock()
	l := a.limited(p.Action)
	a.mu.Unlock()
	if n := v.p.notApplicable(p.Action, orders.Protected{}, l); n != nil {
		f := fault.Conflict("no_aplica", "%s", n.Reason).T("accion.no_aplica.ya_apagado")
		t := n.Texts["motivo"]
		f.Text = &t
		return nothing, f
	}
	e, err := a.launch(ctx, or.ID, v)
	if err != nil {
		return nothing, err
	}
	a.log.Info("cambio programado", "id", id, "accion", p.Action, "puerto", p.Port, "quien", p.Who, "tocaba", fmt.Sprint(or.Due))
	return e, nil
}
