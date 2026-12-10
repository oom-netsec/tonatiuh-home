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
var warningOnly = []string{"bounce", "poe_restart"}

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
		return filepath.Join(filepath.Dir(a.c.Journal), "scheduled-"+a.c.Key+".json")
	}
	return filepath.Join(filepath.Dir(a.c.Journal), "scheduledChanges.json")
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
		if !ids.Valid(p.ID) || slices.ContainsFunc(a.perm.l[:i], func(o orders.Permission) bool { return o.ID == p.ID }) {
			err = errors.Join(err, fmt.Errorf("permiso repetido o sin id: %q", p.ID))
		}
	}
	if err != nil { // dañado no quita lo demás: se queda sin programados hasta que alguien lo vea
		a.perm.l, a.perm.failure = nil, err
		a.log.Error("scheduledChanges", "error", err)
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
		a.log.Error("scheduledChanges", "error", err)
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
	f, err := os.CreateTemp(filepath.Dir(rpath), ".scheduled-") // 600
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
	return fault.NotAvailable("executor", "No se pudo anotar la acción: no se hizo nada").T("error.executor.not_recorded").Con(map[string]any{"reason": "journal"})
}

func (a *Actions) goodHour() bool {
	if a.perm.sync != nil {
		return a.perm.sync()
	}
	return hora.Synced()
}

func noClock() error {
	return fault.Conflict("clock", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.scheduledChange.clock")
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
		case x == "save", strings.HasPrefix(x, "poe_") && !p.poe, x == "vlan" && p.trunk, l != nil && l.State == "rejected":
		case inList && !slices.Contains(warningOnly, x):
		default:
			r = append(r, x)
		}
	}
	return r
}

func notSchedulable(p string) error {
	return fault.Forbidden("port", "En %s no se programa nada: está protegido", p).T("error.scheduledChange.port", "port", p)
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
func (a *Actions) Allow(ctx context.Context, o orders.NewPermission) (orders.Permission, error) {
	p := o.Permission
	z, err := time.LoadLocation(p.Timezone)
	if !ids.Valid(p.ID) || err != nil || p.Who == "" {
		return p, fault.Invalid("id", "Falta el identificador de la acción").T("error.action.missing_id")
	}
	if !p.When.Valid() {
		return p, fault.Invalid("when", "Falta la fecha o los días").T("error.scheduledChange.when")
	}
	if !a.goodHour() {
		return p, fault.NotAvailable("clock", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.scheduledChange.clock")
	}
	now := a.now().UTC()
	sig, there := p.When.Next(now, z)
	if !there {
		return p, fault.Invalid("when", "Esa hora ya pasó").T("error.scheduledChange.past")
	}
	if sig.Sub(now) > scheduler.MaxDays*24*time.Hour {
		return p, fault.Invalid("when", "A lo más con %d días de anticipación", scheduler.MaxDays).T("error.scheduledChange.far", "n", scheduler.MaxDays)
	}
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return p, err
	}
	if rule.Warning != "" && !p.Confirmed {
		return p, fault.ConfirmMissing("%s", rule.Warning).T("error.action.confirm", "warning", rule.Warning)
	}
	if p.Description, err = a.value(ctx, v.p, "description"); err != nil {
		return p, fault.Device("El switch no contesta: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	if err := a.guard.Verify(o.PIN); err != nil {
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
			return p, fault.Conflict("same", "Ya hay una igual").T("error.scheduledChange.same")
		}
	}
	if live >= maxPermissions {
		return p, fault.Conflict("limit", "Ya hay %d activas: cancela alguna", maxPermissions).T("error.scheduledChange.limit", "n", maxPermissions)
	}
	if err := a.savePermissions(append(slices.Clone(a.perm.l), p)); err != nil {
		a.log.Error("scheduledChanges", "error", err)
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
		a.log.Error("scheduledChanges", "error", err)
		return noSave(err)
	}
	return nil
}

// gastar la ocasión: se anota antes de intentarla, así que nunca se corre dos veces.
func (a *Actions) spend(id string, o orders.Occasion) (orders.Permission, error) {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	i := slices.IndexFunc(a.perm.l, func(p orders.Permission) bool { return p.ID == id })
	if i < 0 {
		return orders.Permission{}, fault.NotFound("Ese cambio programado no existe").T("error.scheduledChange.not_found")
	}
	p, now := a.perm.l[i], a.now()
	z, err := time.LoadLocation(p.Timezone)
	if err != nil || !a.goodHour() || now.Sub(o.Due).Abs() > hourMargin || !p.When.Touches(o.Due, z) || !o.Due.After(p.Created) {
		return p, noClock()
	}
	if !o.Due.After(p.Last) {
		return p, fault.Conflict("gastada", "Ya acabó o se canceló").T("error.scheduledChange.finished")
	}
	l := slices.Clone(a.perm.l)
	if l[i].Last = o.Due.UTC(); p.When.Type == "once" {
		l = slices.Delete(l, i, i+1)
	}
	if err := a.savePermissions(l); err != nil {
		a.log.Error("scheduledChanges", "error", err)
		return p, noSave(err)
	}
	return p, nil
}

// CorrerPermiso a su hora. Se revalida todo; lo que no pasa no se repite: la ocasión ya se gastó.
func (a *Actions) RunPermission(ctx context.Context, id string, o orders.Occasion) (orders.State, error) {
	var nothing orders.State
	if !ids.Valid(o.ID) {
		return nothing, fault.Invalid("id", "Falta el identificador de la acción").T("error.action.missing_id")
	}
	p, err := a.spend(id, o)
	if err != nil {
		return nothing, err
	}
	if !a.guard.Active() {
		return nothing, fault.NotAvailable("executor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.executor.no_pin").Con(map[string]any{"reason": "no_pin"})
	}
	if p.Revoked || p.Fingerprint != a.guard.Fingerprint() {
		return nothing, fault.Conflict("change", "Cambió el PIN: cancélala y vuelve a programarla").T("scheduledChange.skipped.pin_change")
	}
	a.mu.Lock()
	a.seen = nil // a su hora no vale lo que se vio antes
	a.mu.Unlock()
	v, rule, inList, err := a.canScheduled(ctx, p)
	if err != nil {
		return nothing, err
	}
	if inList != p.InList || rule.Warning != p.Warning { // no es lo que se aceptó al programar
		return nothing, fault.Conflict("change", "Cambió el aviso de %s: vuelve a programarlo", p.Port).T("scheduledChange.skipped.warning", "port", p.Port)
	}
	if err := a.sameIndex(ctx, v.p); errors.Is(err, errIndex) {
		return nothing, fault.Conflict("change", "%s ya no es el que se programó: cambió su descripción", p.Port).T("scheduledChange.skipped.change", "port", p.Port)
	} else if err != nil {
		return nothing, fault.Device("El switch no contesta: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	today, err := a.value(ctx, v.p, "description")
	if err != nil {
		return nothing, fault.Device("El switch no contesta: %v", err).T("error.switch.not_answering", "reason", err.Error())
	}
	if today != p.Description && (p.Action != "description" || today != v.value) { // la suya de la semana pasada no cuenta como cambio
		return nothing, fault.Conflict("change", "%s ya no es el que se programó: cambió su descripción", p.Port).T("scheduledChange.skipped.change", "port", p.Port)
	}
	a.mu.Lock()
	l := a.limited(p.Action)
	a.mu.Unlock()
	if n := v.p.notApplicable(p.Action, orders.Protected{}, l); n != nil {
		f := fault.Conflict("not_applicable", "%s", n.Reason).T("action.not_applicable.already_off")
		t := n.Texts["reason"]
		f.Text = &t
		return nothing, f
	}
	e, err := a.launch(ctx, o.ID, v)
	if err != nil {
		return nothing, err
	}
	a.log.Info("cambio programado", "id", id, "action", p.Action, "port", p.Port, "who", p.Who, "due", fmt.Sprint(o.Due))
	return e, nil
}
