package ejecutor

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/textos"
)

const (
	esperaApagado = 5 * time.Second // entre apagar y prender
	subidaMaxS    = 60              // cuánto se espera a que vuelva el enlace tras un bounce
	enlaceMaxS    = 8               // cuánto tarda en subir el enlace de un puerto que se prende
	sinEnlace     = "prendido, sin enlace"
	topeAccion    = 4 * time.Minute
	vistaVigente  = time.Minute
	maxEstados    = 200
)

// fijos: aunque el archivo diga otra cosa, por aquí llega la Pi al switch y sale internet. La vista del switch tampoco deja su VLAN.
var fijos = map[string]ordenes.Protegido{
	"Gi0/1": {Bloquea: []string{"vlan"}, Aviso: "Módem: por aquí sale internet"},
	"Gi0/3": {Bloquea: []string{"apagar", "bounce", "probar_cable", "poe_apagar", "poe_reiniciar", "vlan"}, Aviso: "TP-Link del estudio: por aquí llega la Pi al switch"}}

type esperador func(context.Context, time.Duration)

func dormir(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Config del ejecutor.
type Config struct {
	Protegidos string // archivo JSON: puerto → {bloquea, aviso, vpnBloquea}
	Diario     string // archivo JSONL donde queda cada acción aceptada y su final
	LAN, VPN   []netip.Prefix
	// Clave del switch (1.12): vacía o «switch» es el principal. A los demás no les tocan los fijos del principal, y sin su lista (o
	// vacía) no se les escribe nada; que falte no detiene al ejecutor.
	Clave string
	Turno *Turno // compartido entre switches: una acción o un plan a la vez en toda la casa; nulo, el suyo
}

// Turno: una acción o un plan a la vez en toda la casa, y cuál es (para decir con qué está ocupado, aunque sea de otro switch).
type Turno struct {
	sync.Mutex
	mu    sync.Mutex
	curso *ordenes.Estado
}

func (t *Turno) poner(e *ordenes.Estado) { t.mu.Lock(); t.curso = e; t.mu.Unlock() }

func (t *Turno) actual() *ordenes.Estado { t.mu.Lock(); defer t.mu.Unlock(); return t.curso }

// otro: es un switch que no es el principal.
func (c Config) otro() bool { return c.Clave != "" && c.Clave != "switch" }

// Acciones valida, verifica el PIN, escribe, lee de vuelta y recuerda el resultado. Una a la vez.
type Acciones struct {
	c       Config
	e       equipo
	guardia *Guardia
	log     *slog.Logger
	ahora   func() time.Time
	esperar esperador

	turno   *Turno // la acción en curso
	mu      sync.Mutex
	curso   *ordenes.Estado // cuál es; nulo si ninguna
	vista   *vista
	cambios int // acciones terminadas: una vista leída antes de la última ya no vale
	estados map[string]*ordenes.Estado
	orden   []string
	planes  map[string]*ordenes.EstadoPlan
	cola    []string // sus ids, del más viejo
	leida   leida
	perm    permisos
	permiso map[string]bool // de las que no se sabe si la vista deja: lo que contestó el switch
	vivas   sync.WaitGroup
}

// Nuevas acciones. Recupera del diario cómo terminaron las anteriores.
func Nuevas(c Config, e equipo, g *Guardia, log *slog.Logger, ahora func() time.Time) (*Acciones, error) {
	a := &Acciones{c: c, e: e, guardia: g, log: log, ahora: ahora, esperar: dormir, estados: map[string]*ordenes.Estado{}, permiso: map[string]bool{}, planes: map[string]*ordenes.EstadoPlan{},
		turno: cmp.Or(c.Turno, &Turno{})}
	if _, err := a.protegidos(); err != nil && !c.otro() {
		return nil, err
	}
	if err := a.leerDiario(); err != nil {
		return nil, err
	}
	return a, a.leerPermisos()
}

// Esperar a que termine lo que esté en curso (al apagar el servicio nada queda a medias).
func (a *Acciones) Esperar() { a.vivas.Wait() }

func (a *Acciones) protegidos() (map[string]ordenes.Protegido, error) {
	r := map[string]ordenes.Protegido{}
	d, err := os.ReadFile(a.c.Protegidos) // se relee en cada acción: editarlo no pide reiniciar
	if err == nil {
		x := json.NewDecoder(bytes.NewReader(d))
		x.DisallowUnknownFields() // un error de dedo no desprotege nada
		err = x.Decode(&r)
	}
	for p, x := range r {
		if !formaPuerto.MatchString(p) {
			err = errors.Join(err, fmt.Errorf("puerto desconocido: %s", p))
		}
		for _, acc := range append(slices.Clone(x.Bloquea), x.VPNBloquea...) {
			if !slices.Contains(ordenes.Acciones, acc) {
				err = errors.Join(err, fmt.Errorf("%s: acción desconocida: %s", p, acc))
			}
		}
	}
	if err == nil && a.c.otro() && len(r) == 0 {
		err = errors.New("está vacía")
	}
	if err != nil {
		return nil, fmt.Errorf("puertos protegidos: %w", err) // sin la lista no se toca nada
	}
	if a.c.otro() {
		return r, nil
	}
	for p, f := range fijos {
		x := r[p]
		x.Bloquea = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(f.Bloquea), x.Bloquea...))))
		if x.Aviso == "" {
			x.Aviso = f.Aviso
		}
		r[p] = x
	}
	return r, nil
}

// reglas de protección, comprobando que cada puerto nombrado exista en el switch: uno mal escrito (Gi0/01) no protege a nadie.
func (a *Acciones) reglas(v *vista) (map[string]ordenes.Protegido, error) {
	r, err := a.protegidos()
	if err != nil {
		return nil, err
	}
	if a.c.otro() && !v.cdp {
		return nil, errSinCDP
	}
	for _, p := range slices.Sorted(maps.Keys(r)) {
		if _, hay := v.puertos[p]; !hay && (a.c.otro() || len(fijos[p].Bloquea) == 0) {
			return nil, fmt.Errorf("%s no existe en el switch", p)
		}
	}
	for p, vecino := range v.enlaces { // en otro switch, protegido siempre, lo diga o no la lista; el principal queda como hoy
		if !a.c.otro() {
			break
		}
		x := r[p]
		x.Bloquea = slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(bloqueaEnlace), x.Bloquea...))))
		x.Enlace = vecino
		if x.Aviso == "" {
			x.Aviso = "Enlace con " + vecino
		}
		r[p] = x
	}
	return r, nil
}

// errSinCDP: otro switch sin su tabla CDP: no se sabe cuál puerto es el enlace, y no se escribe.
var errSinCDP = errors.New("no se pudo leer la tabla CDP")

// bloqueaEnlace: lo que podría cortar un enlace entre switches.
var bloqueaEnlace = []string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "probar_cable", "vlan"}

// Protegidos como se aplican ahora. Del principal, la lista y los fijos: no necesita al switch. De otro, también los enlaces que se ven
// (si su switch no contesta, sin ellos).
func (a *Acciones) Protegidos(ctx context.Context) (map[string]ordenes.Protegido, error) {
	if !a.c.otro() {
		return a.protegidos()
	}
	v, err := a.verVista(ctx)
	if err != nil {
		return a.protegidos()
	}
	return a.reglas(v)
}

// sinLista dice qué está mal en la lista: se ve en la pantalla del switch y en Salud, para que se corrija.
func sinLista(err error) error {
	if errors.Is(err, errSinCDP) {
		return fallo.NoDisponible("ejecutor", "%s", ordenes.SinCDP).T("error.ejecutor.sin_cdp").Con(map[string]any{"motivo": "cdp"})
	}
	return fallo.NoDisponible("ejecutor", "La lista de puertos protegidos no sirve (%v): no se toca nada", err).T("error.ejecutor.protegidos", "motivo", err.Error()).Con(map[string]any{"motivo": "protegidos"})
}

func (a *Acciones) verVista(ctx context.Context) (*vista, error) {
	a.mu.Lock()
	v, cambios := a.vista, a.cambios
	a.mu.Unlock()
	if v != nil && a.ahora().Sub(v.leida) < vistaVigente {
		return v, nil
	}
	v, err := leerVista(ctx, a.e, a.ahora())
	if err != nil {
		return nil, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	a.mu.Lock()
	if cambios == a.cambios {
		a.vista = v
	}
	a.mu.Unlock()
	return v, nil
}

// Red de la que viene: lan, vpn o ninguna.
func (a *Acciones) Red(origen string) string {
	ip, err := netip.ParseAddr(origen)
	if err != nil {
		return ""
	}
	dentro := func(l []netip.Prefix) bool {
		return slices.ContainsFunc(l, func(p netip.Prefix) bool { return p.Contains(ip.Unmap()) })
	}
	switch {
	case dentro(a.c.LAN):
		return "lan"
	case dentro(a.c.VPN):
		return "vpn"
	}
	return ""
}

type validada struct {
	accion string
	p      puerto
	valor  string
	vlan   int
}

// validar: origen → acción y puerto → protegido → valor → confirmación.
func (a *Acciones) validar(ctx context.Context, o ordenes.Accion) (v validada, err error) {
	v.accion = o.Accion
	red := a.Red(o.Origen)
	if red == "" {
		return v, fallo.Prohibido("origen", "Solo desde la red de la casa o la VPN").T("error.accion.origen")
	}
	if !slices.Contains(ordenes.Acciones, o.Accion) {
		return v, fallo.Invalido("accion", "Acción desconocida").T("error.accion.desconocida")
	}
	if o.Accion == "guardar" && o.Puerto != nil {
		return v, fallo.Invalido("puerto", "«guardar» no lleva puerto").T("error.accion.guardar_sin_puerto")
	}
	vis, err := a.verVista(ctx)
	if err != nil {
		return v, err
	}
	prot, err := a.reglas(vis)
	if err != nil {
		a.log.Error("lista de protegidos", "error", err)
		return v, sinLista(err)
	}
	if o.Accion == "guardar" {
		return v, nil
	}
	if o.Puerto == nil {
		return v, fallo.Invalido("puerto", "Falta el puerto").T("error.accion.falta_puerto")
	}
	var hay bool
	if v.p, hay = vis.puertos[*o.Puerto]; !hay {
		return v, fallo.Invalido("puerto", "Puerto inexistente").T("error.accion.puerto_inexistente")
	}
	regla := prot[v.p.Nombre]
	if slices.Contains(regla.Bloquea, o.Accion) {
		return v, fallo.Prohibido("protegido", "%s está protegido para «%s»: %s", v.p.Nombre, ordenes.Nombre(o.Accion), regla.Aviso).T("error.accion.protegido", "puerto", v.p.Nombre, "accion", o.Accion, "aviso", regla.Aviso)
	}
	if red == "vpn" && slices.Contains(regla.VPNBloquea, o.Accion) {
		return v, fallo.Prohibido("vpn", "Desde la VPN no se puede «%s» %s: te cortarías a ti mismo", ordenes.Nombre(o.Accion), v.p.Nombre).T("error.accion.vpn", "accion", o.Accion, "puerto", v.p.Nombre)
	}
	if strings.HasPrefix(o.Accion, "poe_") && !v.p.poe {
		return v, fallo.Invalido("poe", "%s no tiene PoE", v.p.Nombre).T("error.accion.sin_poe", "puerto", v.p.Nombre)
	}
	if o.Valor != nil {
		v.valor = *o.Valor
	}
	switch o.Accion {
	case "descripcion":
		if len(v.valor) > 64 || strings.IndexFunc(v.valor, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
			return v, fallo.Invalido("valor", "Descripción: hasta 64 caracteres ASCII (sin acentos)").T("error.accion.descripcion", "n", 64)
		}
	case "vlan":
		if v.vlan, err = strconv.Atoi(strings.TrimSpace(v.valor)); err != nil {
			return v, fallo.Invalido("valor", "VLAN inválida").T("error.accion.vlan_invalida")
		}
		if v.p.troncal {
			return v, fallo.Invalido("troncal", "%s es troncal: su VLAN de acceso no aplica", v.p.Nombre).T("error.accion.troncal", "puerto", v.p.Nombre)
		}
		if !vis.vlans[v.vlan] {
			return v, fallo.Invalido("valor", "La VLAN %d no existe en el switch", v.vlan).T("error.accion.vlan_no_existe", "vlan", v.vlan)
		}
	}
	if regla.Aviso != "" && !o.Confirmado {
		return v, fallo.FaltaConfirmar("%s", regla.Aviso).T("error.accion.confirmar", "aviso", regla.Aviso)
	}
	return v, nil
}

// Ejecutar acepta una acción (o dice por qué no) y la corre aparte: si quien pidió se va, la acción termina igual.
func (a *Acciones) Ejecutar(ctx context.Context, o ordenes.Accion) (ordenes.Estado, error) {
	if !ids.Valido(o.ID) {
		return ordenes.Estado{}, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	v, err := a.validar(ctx, o)
	if err != nil {
		return ordenes.Estado{}, err
	}
	if err := a.guardia.Verificar(o.PIN); err != nil {
		return ordenes.Estado{}, err
	}
	if err := ctx.Err(); err != nil { // quien pidió ya no está: no se hace algo que nadie espera
		return ordenes.Estado{}, err
	}
	return a.lanzar(ctx, o.ID, v)
}

// lanzar lo ya validado y permitido.
func (a *Acciones) lanzar(ctx context.Context, id string, v validada) (ordenes.Estado, error) {
	if ctx.Err() != nil { // quien la pidió ya no espera: no se empieza
		return ordenes.Estado{}, fallo.NoDisponible("ejecutor", "El ejecutor no contesta").T("error.ejecutor.no_contesta")
	}
	if !a.turno.TryLock() {
		return ordenes.Estado{}, a.ocupado()
	}
	e := &ordenes.Estado{ID: id, Accion: v.accion, Fase: ordenes.EnCurso, Inicio: a.ahora().UTC(), DuraS: max(1, duraS[v.accion])}
	if a.c.otro() {
		e.Switch = a.c.Clave
	}
	if v.p.Nombre != "" {
		e.Puerto = &v.p.Nombre
	}
	if err := a.recordar(e, true); err != nil {
		a.turno.Unlock()
		a.log.Error("diario de acciones", "error", err)
		return ordenes.Estado{}, fallo.NoDisponible("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").Con(map[string]any{"motivo": "diario"})
	}
	a.ponerCurso(e)
	a.vivas.Go(func() {
		defer a.turno.Unlock()
		defer a.ponerCurso(nil)
		c, fin := context.WithTimeout(context.WithoutCancel(ctx), topeAccion)
		defer fin()
		a.terminar(e, a.correr(c, v))
	})
	return *e, nil
}

func (a *Acciones) ponerCurso(e *ordenes.Estado) {
	a.mu.Lock()
	a.curso = e
	a.mu.Unlock()
	if e != nil && a.c.otro() && e.Switch == "" {
		x := *e
		x.Switch = a.c.Clave
		e = &x
	}
	a.turno.poner(e)
}

// paso en que va la que está en curso. Solo en memoria.
func (a *Acciones) paso(p string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.curso == nil || a.estados[a.curso.ID] == nil { // ninguna, o un plan: lleva los suyos
		return
	}
	e := *a.curso // quien ya lo leyó no lo ve cambiar
	e.Paso = p
	a.curso, a.estados[e.ID] = &e, &e
}

// duraS: lo más que suele tardar cada una, para decir cuánto le queda a la que está en curso.
var duraS = map[string]int{"bounce": int(esperaApagado/time.Second) + subidaMaxS, "guardar": 60, "probar_cable": 30, "poe_reiniciar": int(esperaApagado/time.Second) + 2, "prender": enlaceMaxS,
	"apagar": 3, "poe_apagar": 3, "poe_prender": 3, "descripcion": 3, "vlan": 3}

// ocupado dice con qué.
func (a *Acciones) ocupado() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.curso
	if e == nil { // de otro switch, o está entrando o saliendo
		e = a.turno.actual()
	}
	if e == nil {
		return fallo.Conflicto("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	que, d := ordenes.Nombre(e.Accion), map[string]any{"id": e.ID, "accion": e.Accion, "inicio": e.Inicio}
	if e.Puerto != nil {
		que += " en " + *e.Puerto
		d["puerto"] = *e.Puerto
	}
	if mio := a.c.Clave; e.Switch != mio && !(e.Switch == "" && !a.c.otro()) { // es de otro switch: se dice de cuál (1.12)
		que += " del switch " + cmp.Or(e.Switch, "principal")
		d["switch"] = cmp.Or(e.Switch, "switch")
	}
	// es lo que suele tardar como mucho, no una promesa: con el switch lento puede ser más, y entonces no se estima
	resta := max(e.DuraS, 1) - int(a.ahora().Sub(e.Inicio)/time.Second)
	if resta <= 0 {
		f := fallo.Conflicto("ocupado", "Hay otra acción en curso: %s; ya tardó más de lo normal", que).T("error.accion.ocupado_de_mas_switch", "accion", e.Accion).Con(d)
		if e.Puerto != nil {
			f = f.T("error.accion.ocupado_de_mas", "accion", e.Accion, "puerto", *e.Puerto)
		}
		return f
	}
	d["restanteS"] = resta
	f := fallo.Conflicto("ocupado", "Hay otra acción en curso: %s; suele acabar en menos de %d s", que, resta).T("error.accion.ocupado_con_switch", "accion", e.Accion, "restante", resta).Con(d)
	if e.Puerto != nil {
		f = f.T("error.accion.ocupado_con", "accion", e.Accion, "puerto", *e.Puerto, "restante", resta)
	}
	return f
}

type resultado struct {
	antes, despues *string
	ok             bool
	detalle        string
	pares          []textos.Par // de la prueba de cable
	err            error        // si lo que se dice salió de uno
	crudo          string       // y lo que dijo, para la bitácora
}

func (a *Acciones) correr(ctx context.Context, v validada) (r resultado) {
	defer func() {
		if x := recover(); x != nil { // ningún intento se queda sin final
			a.log.Error("acción interrumpida", "accion", v.accion, "error", fmt.Sprint(x))
			r = resultado{detalle: "error interno: revisa el estado del puerto"}
		}
	}()
	r, err := a.hacer(ctx, v)
	if err != nil {
		r.ok, r.detalle, r.err, r.crudo = false, publico(err), err, err.Error()
	}
	if r.ok {
		r.detalle = legible(v.accion, r)
	}
	return r
}

func ver(s *string) string {
	if s == nil || *s == "" {
		return "(vacía)"
	}
	return *s
}

// legible dice qué quedó de lo que salió bien.
func legible(accion string, r resultado) string {
	switch {
	case accion == "guardar":
		return "configuración guardada"
	case accion == "bounce" && ver(r.despues) == sinEnlace:
		return sinEnlace + ", como antes"
	case accion == "bounce" || accion == "poe_reiniciar":
		return "reiniciado: " + ver(r.despues)
	case r.antes == nil: // probar_cable
		return ver(r.despues)
	case igual(r.antes, r.despues):
		return "ya estaba: " + ver(r.despues)
	}
	return ver(r.antes) + " → " + ver(r.despues)
}

func igual(a, b *string) bool { return a != nil && b != nil && *a == *b }

func (a *Acciones) terminar(e *ordenes.Estado, r resultado) {
	n := *e
	t := a.ahora().UTC()
	n.Fin, n.Antes, n.Despues, n.Detalle, n.Fase, n.Textos = &t, r.antes, r.despues, r.detalle, ordenes.Fallo, r.porClave(n.Accion)
	if r.crudo != r.detalle {
		n.Crudo = r.crudo
	}
	if r.ok {
		n.Fase = ordenes.Hecha
	}
	a.mu.Lock()
	if errors.Is(r.err, snmp.ErrSinPermiso) {
		a.permiso[e.Accion] = false // solo en memoria: al corregir la vista, reiniciar el ejecutor la vuelve a ofrecer
	}
	a.vista = nil // el puerto cambió: lo que aplica ahora es otra cosa
	a.cambios++
	a.mu.Unlock()
	if err := a.recordar(&n, true); err != nil { // sin disco, el final al menos queda en memoria
		a.log.Error("diario de acciones", "error", err)
		_ = a.recordar(&n, false)
	}
}

// Estado de una acción por su id.
func (a *Acciones) Estado(id string) (ordenes.Estado, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.estados[id]; e != nil {
		return *e, nil
	}
	return ordenes.Estado{}, fallo.NoExiste("Esa acción no existe").T("error.accion.no_existe")
}

func (a *Acciones) recordar(e *ordenes.Estado, escribir bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if escribir {
		if err := a.escribirDiario(e); err != nil {
			return err
		}
	}
	if a.estados[e.ID] == nil {
		a.orden = append(a.orden, e.ID)
		if len(a.orden) > maxEstados {
			delete(a.estados, a.orden[0])
			a.orden = a.orden[1:]
		}
	}
	a.estados[e.ID] = e
	if e.Fase == ordenes.Hecha {
		a.permiso[e.Accion] = true
	}
	return nil
}

// leerDiario recupera las últimas acciones. Una que quedó «en curso» se cortó con el servicio: no se sabe cómo terminó.
func (a *Acciones) leerDiario() error {
	if a.c.Diario == "" {
		return nil
	}
	f, err := os.Open(a.c.Diario)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	l := bufio.NewReader(f)
	for fin := false; !fin; {
		r, err := l.ReadBytes('\n')
		if fin = errors.Is(err, io.EOF); err != nil && !fin {
			return err
		}
		a.leerRenglon(bytes.Trim(r, "\x00 \r\n")) // un corte de luz puede dejar ceros o un renglón partido: lo demás vale
	}
	for _, e := range a.estados {
		if e.Fase == ordenes.EnCurso {
			a.terminar(e, resultado{detalle: "el ejecutor se reinició sin anotar el final: revisa el estado del puerto"})
		}
	}
	a.cortados()
	return nil
}

const maxRenglon = 1 << 20

func (a *Acciones) leerRenglon(l []byte) {
	if len(l) == 0 || len(l) > maxRenglon {
		return
	}
	var r struct {
		ordenes.Estado
		Plan *ordenes.EstadoPlan `json:"plan"`
	}
	if json.Unmarshal(l, &r) != nil {
		return
	}
	if r.Plan != nil && r.Plan.ID != "" {
		_ = a.anotarPlan(r.Plan, false)
	} else if r.ID != "" {
		_ = a.recordar(&r.Estado, false)
	}
}

func apuntar(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (a *Acciones) estadoDe(ctx context.Context, oid string, nombres map[int64]string) (*string, error) {
	v, err := a.e.Leer(ctx, oid)
	if err != nil {
		return nil, err
	}
	return apuntar(nombres[v.Num]), nil
}

func (a *Acciones) hacer(ctx context.Context, v validada) (r resultado, err error) {
	if v.accion == "guardar" {
		a.paso("guardando")
		r.detalle, err = guardarConfig(ctx, a.e, 1000+rand.IntN(9000), a.esperar, 60)
		r.ok = err == nil && r.detalle == ""
		return r, err
	}
	// el nombre se confirma en el switch justo antes: nunca se escribe en un índice que ya es otro puerto
	nombre, err := a.e.Leer(ctx, oidNombre+"."+v.p.ifIndex)
	if err != nil {
		return r, err
	}
	if nombre.Texto != v.p.Nombre {
		t := fmt.Sprintf("el índice %s ya no es %s: no se tocó nada", v.p.ifIndex, v.p.Nombre)
		return r, dicho{fmt.Errorf("%w: %s", errIndice, t), t, textos.T("accion.fallo.indice", "indice", v.p.ifIndex, "puerto", v.p.Nombre)}
	}
	admin, poe := oidAdmin+"."+v.p.ifIndex, fmt.Sprintf("%s.1.%d", oidPoE, v.p.n)
	switch v.accion {
	case "probar_cable":
		a.paso("midiendo")
		ok, texto, pp, err := probarCable(ctx, a.e, v.p.ifIndex, a.esperar, 30)
		if ok {
			return resultado{despues: &texto, ok: true, pares: pp}, err
		}
		return resultado{detalle: texto}, err
	case "apagar":
		return a.ponerPuerto(ctx, admin, v.p.ifIndex, 2)
	case "prender":
		return a.ponerPuerto(ctx, admin, v.p.ifIndex, 1)
	case "poe_apagar":
		a.paso("apagando")
		return a.poner(ctx, poe, 2, estadoPoE)
	case "poe_prender":
		a.paso("prendiendo")
		return a.poner(ctx, poe, 1, estadoPoE)
	case "bounce":
		return a.bounce(ctx, admin, v.p.ifIndex)
	case "poe_reiniciar":
		return a.reiniciarPoE(ctx, poe)
	case "descripcion":
		oid := oidAlias + "." + v.p.ifIndex
		return a.escribirYLeer(ctx, oid, v.valor, func(x snmp.Valor) string { return x.Texto }, v.valor)
	case "vlan":
		oid := oidVLAN + "." + v.p.ifIndex
		return a.escribirYLeer(ctx, oid, v.vlan, func(x snmp.Valor) string { return strconv.FormatInt(x.Num, 10) }, strconv.Itoa(v.vlan))
	}
	return r, fmt.Errorf("acción desconocida: %s", v.accion)
}

func (a *Acciones) escribirYLeer(ctx context.Context, oid string, valor any, texto func(snmp.Valor) string, quiero string) (r resultado, err error) {
	x, err := a.e.Leer(ctx, oid)
	if err != nil {
		return r, err
	}
	antes := texto(x)
	r.antes = &antes
	if err = a.e.Escribir(ctx, snmp.Cambio{OID: oid, Valor: valor}); err != nil {
		return r, err
	}
	if x, err = a.e.Leer(ctx, oid); err != nil {
		return r, dicho{fmt.Errorf("se escribió, pero no se pudo comprobar: %w", err), "se escribió, pero no se pudo comprobar", textos.T("accion.fallo.sin_comprobar")}
	}
	despues := texto(x)
	r.despues, r.ok = &despues, despues == quiero
	if !r.ok {
		r.detalle = "el switch no dejó el valor pedido"
	}
	return r, nil
}

func (a *Acciones) poner(ctx context.Context, oid string, valor int, nombres map[int64]string) (resultado, error) {
	return a.escribirYLeer(ctx, oid, valor, func(x snmp.Valor) string { return nombres[x.Num] }, nombres[int64(valor)])
}

// estadoPuerto es cómo está de verdad: prendido no quiere decir con enlace. Nulo si no se pudo leer.
func (a *Acciones) estadoPuerto(ctx context.Context, admin, idx string) (*string, error) {
	r, err := a.estadoDe(ctx, admin, estadoAdmin)
	if err != nil || r == nil || *r == "apagado" {
		return r, err
	}
	v, err := a.e.Leer(ctx, oidOper+"."+idx)
	switch {
	case err != nil:
		return apuntar("prendido"), nil // del enlace no se sabe
	case v.Num != 1:
		return apuntar(sinEnlace), nil
	}
	return r, nil
}

// ponerPuerto prende o apaga. Vale lo administrativo; el enlace solo se espera un poco, para decir cómo quedó.
func (a *Acciones) ponerPuerto(ctx context.Context, admin, idx string, valor int) (resultado, error) {
	antes, err := a.estadoPuerto(ctx, admin, idx)
	if err != nil {
		return resultado{}, err
	}
	a.paso(map[int]string{1: "prendiendo", 2: "apagando"}[valor])
	r, err := a.poner(ctx, admin, valor, estadoAdmin)
	r.antes = antes
	if err != nil || !r.ok || valor != 1 {
		return r, err
	}
	for n := 0; ; n++ {
		x, err := a.estadoPuerto(ctx, admin, idx)
		if err != nil || x == nil {
			r.despues = apuntar("prendido")
			return r, nil // ya se leyó que quedó prendido
		}
		r.despues = x
		if r.ok = *x != "apagado"; !r.ok {
			r.detalle = "el switch no dejó el valor pedido"
			return r, nil
		}
		if *x == "arriba" || ver(antes) != "apagado" || n == enlaceMaxS {
			return r, nil
		}
		a.paso("esperando_enlace")
		a.esperar(ctx, time.Second)
	}
}

func (a *Acciones) bounce(ctx context.Context, admin, idx string) (r resultado, err error) {
	if r.antes, err = a.estadoPuerto(ctx, admin, idx); err != nil {
		return r, err
	}
	if ver(r.antes) == "apagado" { // un bounce no es para prender lo que alguien apagó a propósito
		r.despues, r.detalle = r.antes, "el puerto está apagado: usa «prender»"
		return r, nil
	}
	if err := a.apagarYPrender(ctx, admin); err != nil {
		r.despues = r.antes
		return r, err
	}
	sinAntes := ver(r.antes) == sinEnlace // no hay enlace que esperar
	for range subidaMaxS / 2 {
		if sinAntes {
			break
		}
		a.paso("esperando_enlace")
		if v, err := a.e.Leer(ctx, oidOper+"."+idx); err == nil && v.Num == 1 {
			r.despues, r.ok = apuntar("arriba"), true
			return r, nil
		}
		a.esperar(ctx, 2*time.Second)
	}
	r.despues, err = a.estadoPuerto(ctx, admin, idx)
	switch {
	case err != nil || r.despues == nil:
		r.detalle = "estado desconocido: el switch no respondió a la lectura final"
	case *r.despues == "apagado":
		r.detalle = "quedó abajo (apagado administrativamente)"
	case *r.despues == "arriba", sinAntes && *r.despues == sinEnlace:
		r.ok = true
	default:
		r.detalle = noVolvio
	}
	return r, nil
}

func (a *Acciones) reiniciarPoE(ctx context.Context, poe string) (r resultado, err error) {
	if r.antes, err = a.estadoDe(ctx, poe, estadoPoE); err != nil {
		return r, err
	}
	if err := a.apagarYPrender(ctx, poe); err != nil {
		r.despues = r.antes
		return r, err
	}
	r.despues, err = a.estadoDe(ctx, poe, estadoPoE)
	switch {
	case err != nil || r.despues == nil:
		r.detalle = "estado desconocido: el switch no respondió a la lectura final"
	case *r.despues != "prendido":
		r.detalle = "el PoE quedó apagado"
	default:
		r.ok = true
	}
	return r, nil
}

// apagarYPrender: si el «apagar» no contesta, el switch pudo haberlo aplicado igual; se espera y se prende de todos modos.
// Si el switch dice que no, o se lee que no se apagó, es un error y no se dice que se hizo.
func (a *Acciones) apagarYPrender(ctx context.Context, oid string) error {
	ctx = context.WithoutCancel(ctx) // ni el tope de la acción corta entre apagar y prender
	a.paso("apagando")
	err := a.e.Escribir(ctx, snmp.Cambio{OID: oid, Valor: 2})
	if errors.Is(err, snmp.ErrRechazado) {
		return err
	}
	if err != nil {
		a.log.Warn("«apagar» sin respuesta; se prende de todos modos", "error", err)
	}
	var mal error
	if v, err := a.e.Leer(ctx, oid); err == nil && v.Num != 2 {
		mal = errors.New("el switch no apagó: no se reinició nada")
	}
	a.paso("esperando")
	a.esperar(ctx, esperaApagado)
	a.paso("prendiendo")
	for n := range 2 { // un reintento; si vuelve a fallar, la verificación dice el estado real
		if err := a.e.Escribir(ctx, snmp.Cambio{OID: oid, Valor: 1}); err == nil {
			break
		}
		if n == 0 {
			a.esperar(ctx, time.Second)
		}
	}
	return mal
}

// enDuda: las que quizá no están en la vista de escritura del switch, y qué objeto necesitan.
var enDuda = map[string]string{"probar_cable": "ccdTdrIfAction"}

// limitada por la vista del switch; nula si se sabe que sí. Con el candado.
func (a *Acciones) limitada(accion string) *ordenes.Limitada {
	vista := enDuda[accion]
	si, sabe := a.permiso[accion]
	if vista == "" || si {
		return nil
	}
	if sabe {
		return &ordenes.Limitada{Accion: accion, Estado: "rechazada", Motivo: fmt.Sprintf("El switch rechazó «%s»: falta %s en su vista de escritura", ordenes.Nombre(accion), vista),
			Textos: textos.Textos{"motivo": textos.T("accion.limitada.rechazada", "accion", accion, "vista", vista)}}
	}
	return &ordenes.Limitada{Accion: accion, Estado: "sin_comprobar", Motivo: fmt.Sprintf("No se sabe si el switch permite «%s»: necesita %s en su vista de escritura", ordenes.Nombre(accion), vista),
		Textos: textos.Textos{"motivo": textos.T("accion.limitada.sin_comprobar", "accion", accion, "vista", vista)}}
}

// noAplica dice por qué una acción no se ofrece; nulo si sí. Si no se sabe cómo está el puerto, no se esconde nada.
func (p puerto) noAplica(accion string, regla ordenes.Protegido, l *ordenes.Limitada) *ordenes.NoAplica {
	no := func(motivo string, t textos.Texto) *ordenes.NoAplica {
		return &ordenes.NoAplica{Accion: accion, Motivo: motivo, Textos: textos.Textos{"motivo": t}}
	}
	poe := strings.HasPrefix(accion, "poe_")
	switch {
	case poe && !p.poe:
		return no("Este puerto no da energía", textos.T("accion.no_aplica.sin_poe"))
	case slices.Contains(regla.Bloquea, accion):
		return no("Protegido: "+regla.Aviso, textos.T("accion.no_aplica.protegido", "aviso", regla.Aviso))
	case accion == "vlan" && p.troncal:
		return no("Es troncal: su VLAN de acceso no aplica", textos.T("accion.no_aplica.troncal"))
	case l != nil && l.Estado == "rechazada":
		return no("El switch la rechazó: falta "+enDuda[accion]+" en su vista de escritura", textos.T("accion.no_aplica.rechazada", "vista", enDuda[accion]))
	case accion == "apagar" && p.admin == 2:
		return no("Ya está apagado", textos.T("accion.no_aplica.ya_apagado"))
	case (accion == "bounce" || accion == "probar_cable") && p.admin == 2:
		return no("El puerto está apagado", textos.T("accion.no_aplica.puerto_apagado"))
	case accion == "prender" && p.admin == 1:
		return no("Ya está prendido", textos.T("accion.no_aplica.ya_prendido"))
	case (accion == "poe_apagar" || accion == "poe_reiniciar") && p.poeAdmin == 2:
		return no("La energía ya está apagada", textos.T("accion.no_aplica.poe_ya_apagado"))
	case accion == "poe_prender" && p.poeAdmin == 1:
		return no("La energía ya está prendida", textos.T("accion.no_aplica.poe_ya_prendido"))
	}
	return nil
}

// Disponibles dice qué se puede hacer en cada puerto, sin contar el PIN.
func (a *Acciones) Disponibles(ctx context.Context) ([]ordenes.Disponible, error) {
	v, err := a.verVista(ctx)
	if err != nil {
		return nil, err
	}
	prot, err := a.reglas(v)
	if err != nil && a.c.otro() { // sin su lista, cada puerto sin acciones y con por qué
		a.log.Error("lista de protegidos", "switch", a.c.Clave, "error", err)
		por := ordenes.SinProtegidos
		if errors.Is(err, errSinCDP) {
			por = ordenes.SinCDP
		}
		r := []ordenes.Disponible{{Acciones: []string{}, MotivoNo: apuntar(por), Limitadas: []ordenes.Limitada{}, NoAplica: []ordenes.NoAplica{}, Programables: []string{}}}
		for _, n := range v.orden {
			r = append(r, ordenes.Disponible{Puerto: apuntar(n), Acciones: []string{}, MotivoNo: apuntar(por), Limitadas: []ordenes.Limitada{}, NoAplica: []ordenes.NoAplica{}, Programables: []string{}})
		}
		return r, nil
	}
	if err != nil {
		return nil, sinLista(err)
	}
	var no *string
	if !a.guardia.Activa() {
		no = apuntar("No hay PIN configurado en la Pi")
	}
	r := []ordenes.Disponible{{Acciones: []string{"guardar"}, MotivoNo: no, Limitadas: []ordenes.Limitada{}, NoAplica: []ordenes.NoAplica{}, Programables: []string{}}}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range v.orden {
		p := v.puertos[n]
		regla, enLista := prot[n]
		d := ordenes.Disponible{Puerto: &p.Nombre, Acciones: []string{}, Aviso: apuntar(regla.Aviso), MotivoNo: no, Limitadas: []ordenes.Limitada{}, NoAplica: []ordenes.NoAplica{}}
		for _, x := range ordenes.Acciones {
			if x == "guardar" {
				continue
			}
			l := a.limitada(x)
			if m := p.noAplica(x, regla, l); m != nil {
				d.NoAplica = append(d.NoAplica, *m)
			} else {
				d.Acciones = append(d.Acciones, x)
			}
			if l != nil && (l.Estado == "rechazada" || slices.Contains(d.Acciones, x)) {
				d.Limitadas = append(d.Limitadas, *l)
			}
		}
		if d.Programables = programables(p, regla, enLista, a.limitada); len(d.Programables) == 0 {
			d.NoProgramable = apuntar("En " + n + " no se programa nada: está protegido")
		}
		r = append(r, d)
	}
	return r, nil
}
