package ejecutor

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

	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	hora "tonatiuh/backend/internal/reloj"
)

// Cambios programados. Aquí se guarda el permiso que se dio con el PIN, nunca el PIN. Quien lleva la agenda es el núcleo; este servicio solo corre algo si
// el permiso existe, él mismo ve que es su hora y esa ocasión no se ha gastado.
const (
	maxPermisos = 20
	margenHora  = 5 * time.Minute
)

// soloAviso: lo único que se programa en un puerto con aviso, porque se restaura solo.
var soloAviso = []string{"bounce", "poe_reiniciar"}

type permisos struct {
	mu    sync.Mutex
	l     []ordenes.Permiso
	sinc  func() bool // nula: la del sistema
	falla error       // el archivo no se entiende: no se corre ni se programa nada
}

func (a *Acciones) rutaPermisos() string {
	if a.c.Diario == "" {
		return ""
	}
	if a.c.otro() { // cada switch las suyas (1.12)
		return filepath.Join(filepath.Dir(a.c.Diario), "programadas-"+a.c.Clave+".json")
	}
	return filepath.Join(filepath.Dir(a.c.Diario), "programadas.json")
}

func (a *Acciones) leerPermisos() error {
	d, err := os.ReadFile(a.rutaPermisos())
	if errors.Is(err, os.ErrNotExist) || a.rutaPermisos() == "" {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(d, &a.perm.l)
	}
	for i, p := range a.perm.l {
		if !ids.Valido(p.ID) || slices.ContainsFunc(a.perm.l[:i], func(o ordenes.Permiso) bool { return o.ID == p.ID }) {
			err = errors.Join(err, fmt.Errorf("permiso repetido o sin id: %q", p.ID))
		}
	}
	if err != nil { // dañado no quita lo demás: se queda sin programados hasta que alguien lo vea
		a.perm.l, a.perm.falla = nil, err
		a.log.Error("programadas", "error", err)
		return nil
	}
	a.revocar()
	return nil
}

// revocar los que se dieron con otro PIN. Para siempre: volver al PIN de antes no los revive.
func (a *Acciones) revocar() {
	l, cambio := slices.Clone(a.perm.l), false
	for i := range l {
		if h := a.guardia.Huella(); h != "" && l[i].Huella != h && !l[i].Revocado {
			l[i].Revocado, cambio = true, true
		}
	}
	if !cambio {
		return
	}
	if err := a.guardarPermisos(l); err != nil { // a su hora se vuelve a comparar
		a.log.Error("programadas", "error", err)
	}
}

// guardar todos de una vez, o nada. Con el candado.
func (a *Acciones) guardarPermisos(l []ordenes.Permiso) error {
	if a.perm.falla != nil {
		return a.perm.falla
	}
	ruta := a.rutaPermisos()
	if ruta == "" {
		return errors.New("sin dónde guardar")
	}
	j, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(ruta), ".programadas-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), ruta)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if d, err := os.Open(filepath.Dir(ruta)); err == nil { // que el cambio de nombre también sobreviva a un corte
		_ = errors.Join(d.Sync(), d.Close())
	}
	a.perm.l = l
	return nil
}

func sinGuardar(err error) error {
	return fallo.NoDisponible("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").Con(map[string]any{"motivo": "diario"})
}

func (a *Acciones) horaBuena() bool {
	if a.perm.sinc != nil {
		return a.perm.sinc()
	}
	return hora.Sincronizado()
}

func sinReloj() error {
	return fallo.Conflicto("reloj", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.programada.reloj")
}

// programables en un puerto: por lo que es, no por cómo está ahora.
func programables(p puerto, regla ordenes.Protegido, enLista bool, limitada func(string) *ordenes.Limitada) []string {
	r := []string{}
	if slices.Contains(sinPlantillas, p.Nombre) || len(regla.Bloquea) > 0 || len(regla.VPNBloquea) > 0 {
		return r
	}
	for _, x := range ordenes.Acciones {
		l := limitada(x)
		switch {
		case x == "guardar", strings.HasPrefix(x, "poe_") && !p.poe, x == "vlan" && p.troncal, l != nil && l.Estado == "rechazada":
		case enLista && !slices.Contains(soloAviso, x):
		default:
			r = append(r, x)
		}
	}
	return r
}

func noProgramable(p string) error {
	return fallo.Prohibido("puerto", "En %s no se programa nada: está protegido", p).T("error.programada.puerto", "puerto", p)
}

// puedeProgramarse ese puerto y esa acción, y qué se correría.
func (a *Acciones) puedeProgramarse(ctx context.Context, p ordenes.Permiso) (v validada, regla ordenes.Protegido, enLista bool, err error) {
	v, err = a.validar(ctx, ordenes.Accion{Accion: p.Accion, Puerto: &p.Puerto, Valor: p.Valor, Origen: p.Origen, Confirmado: true})
	if err != nil {
		return v, regla, enLista, err
	}
	vis, err := a.verVista(ctx)
	if err != nil {
		return v, regla, enLista, err
	}
	prot, err := a.reglas(vis)
	if err != nil {
		return v, regla, enLista, sinLista(err)
	}
	regla, enLista = prot[p.Puerto]
	a.mu.Lock()
	l := programables(v.p, regla, enLista, a.limitada)
	a.mu.Unlock()
	if !slices.Contains(l, p.Accion) {
		return v, regla, enLista, noProgramable(p.Puerto)
	}
	return v, regla, enLista, nil
}

// Permitir da el permiso, con el PIN.
func (a *Acciones) Permitir(ctx context.Context, o ordenes.PermisoNuevo) (ordenes.Permiso, error) {
	p := o.Permiso
	z, err := time.LoadLocation(p.Zona)
	if !ids.Valido(p.ID) || err != nil || p.Quien == "" {
		return p, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	if !p.Cuando.Valido() {
		return p, fallo.Invalido("cuando", "Falta la fecha o los días").T("error.programada.cuando")
	}
	if !a.horaBuena() {
		return p, fallo.NoDisponible("reloj", "La hora del servidor todavía no es de fiar: inténtalo más tarde").T("error.programada.reloj")
	}
	ahora := a.ahora().UTC()
	sig, hay := p.Cuando.Siguiente(ahora, z)
	if !hay {
		return p, fallo.Invalido("cuando", "Esa hora ya pasó").T("error.programada.pasada")
	}
	if sig.Sub(ahora) > agenda.MaxDias*24*time.Hour {
		return p, fallo.Invalido("cuando", "A lo más con %d días de anticipación", agenda.MaxDias).T("error.programada.lejos", "n", agenda.MaxDias)
	}
	v, regla, enLista, err := a.puedeProgramarse(ctx, p)
	if err != nil {
		return p, err
	}
	if regla.Aviso != "" && !p.Confirmado {
		return p, fallo.FaltaConfirmar("%s", regla.Aviso).T("error.accion.confirmar", "aviso", regla.Aviso)
	}
	if p.Descripcion, err = a.valor(ctx, v.p, "descripcion"); err != nil {
		return p, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	if err := a.guardia.Verificar(o.PIN); err != nil {
		return p, err
	}
	p.Creado, p.Ultima, p.EnLista, p.Aviso, p.Huella, p.Revocado = ahora, time.Time{}, enLista, regla.Aviso, a.guardia.Huella(), false
	if p.Switch = ""; a.c.otro() {
		p.Switch = a.c.Clave
	}
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	vivos := 0
	for _, x := range a.perm.l {
		if x.Revocado && x.ID != p.ID {
			continue
		}
		vivos++
		if x.ID == p.ID || x.Accion == p.Accion && x.Puerto == p.Puerto && x.Cuando.Igual(p.Cuando) && textoDe(x.Valor) == textoDe(p.Valor) {
			return p, fallo.Conflicto("igual", "Ya hay una igual").T("error.programada.igual")
		}
	}
	if vivos >= maxPermisos {
		return p, fallo.Conflicto("tope", "Ya hay %d activas: cancela alguna", maxPermisos).T("error.programada.tope", "n", maxPermisos)
	}
	if err := a.guardarPermisos(append(slices.Clone(a.perm.l), p)); err != nil {
		a.log.Error("programadas", "error", err)
		return p, sinGuardar(err)
	}
	p.Huella = ""
	return p, nil
}

func textoDe(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Permisos que hay.
func (a *Acciones) Permisos() []ordenes.Permiso {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	l := append([]ordenes.Permiso{}, a.perm.l...)
	for i := range l {
		l[i].Revocado, l[i].Huella = l[i].Revocado || l[i].Huella != a.guardia.Huella(), ""
	}
	return l
}

// Quitar un permiso. Si ya no está, tampoco corre: no es error.
func (a *Acciones) Quitar(id string) error {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	if err := a.guardarPermisos(slices.DeleteFunc(slices.Clone(a.perm.l), func(p ordenes.Permiso) bool { return p.ID == id })); err != nil {
		a.log.Error("programadas", "error", err)
		return sinGuardar(err)
	}
	return nil
}

// gastar la ocasión: se anota antes de intentarla, así que nunca se corre dos veces.
func (a *Acciones) gastar(id string, o ordenes.Ocasion) (ordenes.Permiso, error) {
	a.perm.mu.Lock()
	defer a.perm.mu.Unlock()
	i := slices.IndexFunc(a.perm.l, func(p ordenes.Permiso) bool { return p.ID == id })
	if i < 0 {
		return ordenes.Permiso{}, fallo.NoExiste("Ese cambio programado no existe").T("error.programada.no_existe")
	}
	p, ahora := a.perm.l[i], a.ahora()
	z, err := time.LoadLocation(p.Zona)
	if err != nil || !a.horaBuena() || ahora.Sub(o.Tocaba).Abs() > margenHora || !p.Cuando.LeToca(o.Tocaba, z) || !o.Tocaba.After(p.Creado) {
		return p, sinReloj()
	}
	if !o.Tocaba.After(p.Ultima) {
		return p, fallo.Conflicto("gastada", "Ya acabó o se canceló").T("error.programada.acabada")
	}
	l := slices.Clone(a.perm.l)
	if l[i].Ultima = o.Tocaba.UTC(); p.Cuando.Tipo == "una" {
		l = slices.Delete(l, i, i+1)
	}
	if err := a.guardarPermisos(l); err != nil {
		a.log.Error("programadas", "error", err)
		return p, sinGuardar(err)
	}
	return p, nil
}

// CorrerPermiso a su hora. Se revalida todo; lo que no pasa no se repite: la ocasión ya se gastó.
func (a *Acciones) CorrerPermiso(ctx context.Context, id string, o ordenes.Ocasion) (ordenes.Estado, error) {
	var nada ordenes.Estado
	if !ids.Valido(o.ID) {
		return nada, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	p, err := a.gastar(id, o)
	if err != nil {
		return nada, err
	}
	if !a.guardia.Activa() {
		return nada, fallo.NoDisponible("ejecutor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.ejecutor.sin_pin").Con(map[string]any{"motivo": "sin_pin"})
	}
	if p.Revocado || p.Huella != a.guardia.Huella() {
		return nada, fallo.Conflicto("cambio", "Cambió el PIN: cancélala y vuelve a programarla").T("programada.no.pin_cambio")
	}
	a.mu.Lock()
	a.vista = nil // a su hora no vale lo que se vio antes
	a.mu.Unlock()
	v, regla, enLista, err := a.puedeProgramarse(ctx, p)
	if err != nil {
		return nada, err
	}
	if enLista != p.EnLista || regla.Aviso != p.Aviso { // no es lo que se aceptó al programar
		return nada, fallo.Conflicto("cambio", "Cambió el aviso de %s: vuelve a programarlo", p.Puerto).T("programada.no.aviso", "puerto", p.Puerto)
	}
	if err := a.mismoIndice(ctx, v.p); errors.Is(err, errIndice) {
		return nada, fallo.Conflicto("cambio", "%s ya no es el que se programó: cambió su descripción", p.Puerto).T("programada.no.cambio", "puerto", p.Puerto)
	} else if err != nil {
		return nada, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	hoy, err := a.valor(ctx, v.p, "descripcion")
	if err != nil {
		return nada, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	if hoy != p.Descripcion && (p.Accion != "descripcion" || hoy != v.valor) { // la suya de la semana pasada no cuenta como cambio
		return nada, fallo.Conflicto("cambio", "%s ya no es el que se programó: cambió su descripción", p.Puerto).T("programada.no.cambio", "puerto", p.Puerto)
	}
	a.mu.Lock()
	l := a.limitada(p.Accion)
	a.mu.Unlock()
	if n := v.p.noAplica(p.Accion, ordenes.Protegido{}, l); n != nil {
		f := fallo.Conflicto("no_aplica", "%s", n.Motivo).T("accion.no_aplica.ya_apagado")
		t := n.Textos["motivo"]
		f.Texto = &t
		return nada, f
	}
	e, err := a.lanzar(ctx, o.ID, v)
	if err != nil {
		return nada, err
	}
	a.log.Info("cambio programado", "id", id, "accion", p.Accion, "puerto", p.Puerto, "quien", p.Quien, "tocaba", fmt.Sprint(o.Tocaba))
	return e, nil
}
