package ejecutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/plantillas"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/textos"
)

const (
	oidCDP      = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6" // índice ifIndex.n
	oidFDB      = ".1.3.6.1.2.1.17.4.3.1.2"       // índice MAC en decimal → puerto de puente
	oidPuente   = ".1.3.6.1.2.1.17.1.4.1.2"       // puerto de puente → ifIndex
	asentarS    = 10                              // lo que tarda en caerse lo que se va a caer: antes, lo de detrás se ve como estaba
	enlacePlanS = 60
	maxVecinoS  = 300
	maxPlanes   = 50
	topePlan    = 15 * time.Minute
	duraLeida   = 15 * time.Minute // lo que sirve la configuración leída para decidir
	topeVuelta  = 5 * time.Minute  // lo que se insiste en regresar mientras el switch no contesta
	esperaMax   = time.Minute      // entre intento e intento
	finales     = 4                // veces que se intenta anotar el final
)

var (
	errNoQuedo = errors.New("el switch no dejó el valor pedido")
	errAjeno   = errors.New("ya no está como el plan lo dejó")
	errIndice  = errors.New("el índice ya es de otro puerto")
	errDiario  = errors.New("no se pudo anotar")
)

// sinPlantillas: puertos en los que nunca, diga lo que diga el archivo (contrato/plantillas.yaml).
var sinPlantillas = []string{"Gi0/1", "Gi0/3"}

// EjecutarPlan acepta un plan (o dice por qué no) y lo corre aparte, como una acción.
func (a *Acciones) EjecutarPlan(ctx context.Context, o ordenes.Plan) (ordenes.EstadoPlan, error) {
	var nada ordenes.EstadoPlan
	if !ids.Valido(o.ID) {
		return nada, fallo.Invalido("id", "Falta el identificador de la acción").T("error.accion.falta_id")
	}
	vs, err := a.validarPlan(ctx, o)
	if err != nil {
		return nada, err
	}
	if err := a.guardia.Verificar(o.PIN); err != nil {
		return nada, err
	}
	if err := ctx.Err(); err != nil {
		return nada, err
	}
	if !a.turno.TryLock() {
		return nada, a.ocupado()
	}
	e, err := a.prepararPlan(ctx, o, vs)
	if err == nil {
		if err = a.anotarPlan(e, true); err != nil {
			a.log.Error("diario de planes", "error", err)
			err = fallo.NoDisponible("ejecutor", "No se pudo anotar la acción: no se hizo nada").T("error.ejecutor.sin_anotar").Con(map[string]any{"motivo": "diario"})
		}
	}
	if err != nil {
		a.turno.Unlock()
		return nada, err
	}
	a.ponerCurso(&ordenes.Estado{ID: e.ID, Accion: vs[0].accion, Puerto: &e.Puerto, Inicio: e.Inicio, DuraS: e.DuraS})
	copia := clonar(e)
	a.vivas.Go(func() {
		defer a.turno.Unlock()
		defer a.ponerCurso(nil)
		c, fin := context.WithTimeout(context.WithoutCancel(ctx), topePlan)
		defer fin()
		a.correrPlan(c, e, o, vs[0].p)
	})
	return copia, nil
}

// validarPlan: cada cambio como la acción que es, y que regresarlo tampoco toque algo protegido.
func (a *Acciones) validarPlan(ctx context.Context, o ordenes.Plan) (vs []validada, err error) {
	if slices.Contains(sinPlantillas, o.Puerto) {
		return nil, fallo.Prohibido("puerto", "En %s no se aplican plantillas", o.Puerto).T("error.plan.puerto", "puerto", o.Puerto)
	}
	if len(o.Cambios) == 0 {
		return nil, fallo.Conflicto("nada", "No hay nada que aplicar: ya está todo").T("error.plan.nada")
	}
	puede, lugar := ordenes.PlanAcciones[o.Parte], -1
	for _, c := range o.Cambios {
		i := slices.Index(puede, c.Accion) // solo las de esa parte, cada una una vez y en su orden
		if i <= lugar {
			return nil, fallo.Invalido("accion", "Acción desconocida").T("error.accion.desconocida")
		}
		lugar = i
		v, err := a.validar(ctx, ordenes.Accion{Accion: c.Accion, Puerto: &o.Puerto, Valor: c.Valor, Origen: o.Origen, Confirmado: o.Confirmado})
		if err != nil {
			return nil, err
		}
		if c.Accion == "vlan" {
			v.valor = strconv.Itoa(v.vlan)
		}
		vuelta := ordenes.Accion{Accion: ordenes.Inversa(c.Accion, c.Si), Puerto: &o.Puerto, Origen: o.Origen, Confirmado: o.Confirmado}
		if c.Valor != nil || c.Accion == "descripcion" || c.Accion == "vlan" { // lo que se escribiría al regresar, siempre validado
			vuelta.Valor = &c.Si
		}
		if _, err := a.validar(ctx, vuelta); err != nil { // lo que no se podría regresar, no se hace
			return nil, err
		}
		vs = append(vs, v)
	}
	if o.Parte == ordenes.ParteAplicar { // lo mismo que el núcleo, pero con lo que este servicio leyó del switch
		bloque, err := a.vivo(o.Puerto)
		if err != nil {
			return nil, err
		}
		if plantillas.Desconocido(bloque) != "" {
			return nil, fallo.Prohibido("no_reconozco", "Puerto con configuración que no reconozco: %s", "…").T("error.plan.no_reconozco", "renglon", "…") // el renglón puede traer un secreto: lo enseña el núcleo, tapado
		}
	}
	return vs, nil
}

// vivo: los renglones del puerto en la configuración que este servicio leyó hace poco, sin ningún cambio suyo desde entonces.
func (a *Acciones) vivo(puerto string) ([]string, error) {
	a.mu.Lock()
	v := a.leida
	vale := v.renglones != nil && a.ahora().Sub(v.cuando) <= duraLeida && v.vez == a.cambios && a.curso == nil
	a.mu.Unlock()
	if vale {
		if b, hay := plantillas.Bloque(v.renglones, puerto); hay {
			return b, nil
		}
	}
	return nil, fallo.Conflicto("sin_config", "Para aplicar hace falta el simulacro con la configuración leída ahora").T("error.plan.sin_vivo")
}

// leida del switch: lo que corre, cuándo y cuántos cambios iban al empezar a leer.
type leida struct {
	renglones []string
	cuando    time.Time
	vez       int
}

func (a *Acciones) vez() int { a.mu.Lock(); defer a.mu.Unlock(); return a.cambios }

// Leida recuerda lo que corre, para decidir con ello. vez: cuántos cambios iban antes de pedirla.
func (a *Acciones) Leida(d []byte, vez int) {
	r := strings.Split(strings.ReplaceAll(string(d), "\r", ""), "\n")
	a.mu.Lock()
	defer a.mu.Unlock()
	a.leida = leida{r, a.ahora(), vez}
}

// prepararPlan lee cómo está cada cosa. Si algo no está como en el simulacro, no se hace nada.
func (a *Acciones) prepararPlan(ctx context.Context, o ordenes.Plan, vs []validada) (*ordenes.EstadoPlan, error) {
	e := &ordenes.EstadoPlan{ID: o.ID, Puerto: o.Puerto, Fase: ordenes.EnCurso, Paso: "aplicando", Inicio: a.ahora().UTC(), Escrituras: []ordenes.EscrituraPlan{}}
	if a.c.otro() {
		e.Switch = a.c.Clave
	}
	if o.Parte == ordenes.ParteRegresar { // cada cosa se mira al regresarla: aquí no importa cómo esté
		for i, c := range o.Cambios {
			v := vs[i].valor
			e.Hechos = append(e.Hechos, ordenes.HechoPlan{Renglon: c.Renglon, Accion: c.Accion, Antes: c.Si, Quiero: ordenes.Objetivo(c.Accion, &v), Estado: ordenes.NoSeSabe, Cuando: e.Inicio})
			e.DuraS += 2 * max(1, duraS[c.Accion])
		}
		return e, nil
	}
	if err := a.mismoIndice(ctx, vs[0].p); err != nil {
		if errors.Is(err, errIndice) {
			return nil, fallo.Conflicto("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
		return nil, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
	}
	for i, c := range o.Cambios {
		hoy, err := a.valor(ctx, vs[i].p, c.Accion)
		if err != nil {
			return nil, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
		}
		if hoy != c.Si {
			return nil, fallo.Conflicto("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
		v := vs[i].valor
		e.Hechos = append(e.Hechos, ordenes.HechoPlan{Renglon: c.Renglon, Accion: c.Accion, Antes: hoy, Quiero: ordenes.Objetivo(c.Accion, &v), Estado: ordenes.Pendiente, Cuando: e.Inicio})
		e.DuraS += max(1, duraS[c.Accion])
	}
	if seCae(e) && o.Vecino == nil && !slices.ContainsFunc(o.Cambios, func(c ordenes.CambioPlan) bool { return c.Accion == "apagar" }) {
		x, err := a.e.Leer(ctx, oidOper+"."+vs[0].p.ifIndex)
		if err != nil {
			return nil, fallo.Equipo("El switch no contesta: %v", err).T("error.switch.no_contesta", "motivo", err.Error())
		}
		if x.Num == 1 { // hay algo detrás que el simulacro no vio
			return nil, fallo.Conflicto("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
		}
	}
	if seCae(e) && o.Vecino != nil {
		e.DuraS += asentarS + enlacePlanS
		if o.Vecino.Tipo != "enlace" {
			e.DuraS += esperaVecino(o)
		}
	}
	return e, nil
}

func esperaVecino(o ordenes.Plan) int { return min(max(o.VecinoS, 0), maxVecinoS) }

// seCae: ¿algún cambio puede tirar lo que hay detrás?
func seCae(e *ordenes.EstadoPlan) bool {
	return slices.ContainsFunc(e.Hechos, func(h ordenes.HechoPlan) bool { return h.Accion != "descripcion" })
}

func (a *Acciones) mismoIndice(ctx context.Context, p puerto) error {
	nombre, err := a.e.Leer(ctx, oidNombre+"."+p.ifIndex)
	if err != nil {
		return err
	}
	if nombre.Texto != p.Nombre {
		return fmt.Errorf("%w: %s no es %s", errIndice, p.ifIndex, p.Nombre)
	}
	return nil
}

// valor de hoy de lo que esa acción cambia.
func (a *Acciones) valor(ctx context.Context, p puerto, accion string) (string, error) {
	switch accion {
	case "descripcion":
		x, err := a.e.Leer(ctx, oidAlias+"."+p.ifIndex)
		return x.Texto, err
	case "vlan":
		x, err := a.e.Leer(ctx, oidVLAN+"."+p.ifIndex)
		return strconv.FormatInt(x.Num, 10), err
	}
	oid := oidAdmin + "." + p.ifIndex
	if strings.HasPrefix(accion, "poe_") {
		oid = fmt.Sprintf("%s.1.%d", oidPoE, p.n)
	}
	x, err := a.e.Leer(ctx, oid)
	if err == nil && x.Num != 1 && x.Num != 2 {
		err = errors.New("no se sabe cómo está")
	}
	return estadoPoE[x.Num], err // 1 prendido, 2 apagado, también lo administrativo
}

func (a *Acciones) correrPlan(ctx context.Context, e *ordenes.EstadoPlan, o ordenes.Plan, p puerto) {
	defer func() {
		if x := recover(); x != nil {
			a.log.Error("plan interrumpido", "plan", e.ID, "error", fmt.Sprint(x))
			a.regresarPlan(e, p, fin{"error interno: revisa el estado del puerto", textos.T("accion.fallo.interno"), fmt.Sprint(x)})
		}
	}()
	if o.Parte == ordenes.ParteRegresar {
		a.regresarPlan(e, p, fin{"se regresó todo", textos.T("planestado.regresada"), ""})
		return
	}
	for i := range e.Hechos {
		h := &e.Hechos[i]
		e.Renglon, e.Paso = h.Renglon, "aplicando"
		if h.Accion == "prender" {
			e.Paso = "prendiendo"
		}
		err := a.marcar(e, h, ordenes.Intentado) // sin dejarlo escrito no se toca
		if err == nil {
			if err = a.escribirPlan(ctx, e, p, h.Accion, h.Quiero); err == nil {
				err = a.marcar(e, h, ordenes.Quedo)
			}
		}
		if err != nil {
			a.regresarPlan(e, p, porque(h.Accion, err))
			return
		}
	}
	e.Renglon = ""
	if o.Vecino != nil && seCae(e) { // aunque el enlace estuviera caído al empezar: el simulacro lo vio
		if n, quien, bien := a.esperarDetras(ctx, e, o, p); !bien {
			a.regresarPlan(e, p, fin{fmt.Sprintf("%s no volvió en %d s: se regresó todo", quien, n), textos.T("planestado.deshecha.vecino", "vecino", quien, "n", n), ""})
			return
		}
	}
	a.terminarPlan(e, ordenes.Hecha, "quedó como el simulacro", textos.T("planestado.hecha"), "")
}

// porque dice de verdad qué pasó.
func porque(accion string, err error) fin {
	switch {
	case errors.Is(err, errDiario):
		return fin{"no se pudo anotar: se regresó todo", textos.T("planestado.deshecha.sin_anotar"), err.Error()}
	case contesto(err) || errors.Is(err, errAjeno) || errors.Is(err, errIndice):
		return fin{fmt.Sprintf("«%s» no quedó: se regresó todo", ordenes.Nombre(accion)), textos.T("planestado.deshecha.no_quedo", "accion", accion), err.Error()}
	}
	return fin{"el switch no contestó: se regresó todo", textos.T("planestado.deshecha.sin_contestar"), err.Error()}
}

type fin struct {
	detalle string
	t       textos.Texto
	crudo   string
}

// escribirPlan escribe un valor, lo lee de vuelta y lo deja dicho.
func (a *Acciones) escribirPlan(ctx context.Context, e *ordenes.EstadoPlan, p puerto, accion, quiero string) error {
	v := validada{accion: accion, p: p, valor: quiero}
	if accion == "vlan" {
		n, err := strconv.Atoi(quiero)
		if err != nil || n <= 0 { // « 10» no es la VLAN 0
			return fmt.Errorf("VLAN inválida %q: %w", quiero, errAjeno)
		}
		v.vlan = n
	}
	antes, err := a.valor(ctx, p, accion)
	if err != nil {
		return err
	}
	if accion == "descripcion" && !ascii64(antes) { // no se podría reponer
		return fmt.Errorf("la descripción de hoy no se podría reponer: %w", errAjeno)
	}
	inicio := a.ahora().UTC()
	r := a.correr(ctx, v)
	if !r.ok && r.err == nil {
		r.err = errNoQuedo
	}
	hoy, errL := a.valor(ctx, p, accion) // lo que vale es lo leído, no lo contestado
	e.Escrituras = append(e.Escrituras, ordenes.EscrituraPlan{Accion: accion, Antes: antes, Despues: hoy, OK: errL == nil && hoy == quiero, Inicio: inicio, Cuando: a.ahora().UTC()})
	if errL != nil {
		return errors.Join(r.err, errL)
	}
	switch {
	case hoy == quiero:
		return nil
	case r.err != nil:
		return r.err
	}
	return errNoQuedo
}

func ascii64(t string) bool {
	return len(t) <= 64 && strings.IndexFunc(t, func(r rune) bool { return r < 32 || r > 126 }) < 0
}

// esperarDetras a que vuelva lo que había: el enlace y, si se reconoce, el vecino.
func (a *Acciones) esperarDetras(ctx context.Context, e *ordenes.EstadoPlan, o ordenes.Plan, p puerto) (n int, quien string, bien bool) {
	e.Paso = "esperando_enlace"
	a.verPlan(e)
	a.esperar(ctx, asentarS*time.Second)
	hasta := func(s int, f func() bool) bool {
		for i := 0; ; i += 2 {
			if f() {
				return true
			}
			if i >= s || ctx.Err() != nil {
				return false
			}
			a.esperar(ctx, 2*time.Second)
		}
	}
	if !hasta(enlacePlanS, func() bool { x, err := a.e.Leer(ctx, oidOper+"."+p.ifIndex); return err == nil && x.Num == 1 }) {
		return enlacePlanS, o.Vecino.Nombre, false
	}
	if o.Vecino.Tipo == "enlace" {
		return 0, "", true
	}
	e.Paso = "esperando_vecino"
	a.verPlan(e)
	n = esperaVecino(o)
	return n, o.Vecino.Nombre, hasta(n, func() bool { return a.ahiEsta(ctx, *o.Vecino, p) })
}

func (a *Acciones) ahiEsta(ctx context.Context, v ordenes.Vecino, p puerto) bool {
	if v.Tipo == "cdp" {
		t, err := a.e.Tabla(ctx, oidCDP+"."+p.ifIndex)
		if err != nil {
			return false
		}
		for _, x := range t {
			if x.Texto == v.MAC || x.Texto == v.Nombre {
				return true
			}
		}
		return false
	}
	b := strings.Split(v.MAC, ":")
	oid := oidFDB
	for _, x := range b {
		k, err := strconv.ParseUint(x, 16, 8)
		if err != nil || len(b) != 6 {
			return false
		}
		oid += "." + strconv.FormatUint(k, 10)
	}
	x, err := a.e.Leer(ctx, oid)
	if err != nil || x.Num == 0 {
		return false
	}
	y, err := a.e.Leer(ctx, fmt.Sprintf("%s.%d", oidPuente, x.Num))
	return err == nil && strconv.FormatInt(y.Num, 10) == p.ifIndex
}

// regresarPlan deja cada cosa como estaba, de la última a la primera. Solo lo que sigue como este plan lo dejó: lo que alguien más cambió no se toca.
// Mientras el switch no conteste insiste un rato; después dice qué no se sabe.
func (a *Acciones) regresarPlan(e *ordenes.EstadoPlan, p puerto, f fin) {
	ctx, cerrar := context.WithTimeout(context.Background(), topePlan) // aunque al plan se le haya acabado el tiempo
	defer cerrar()
	e.Paso, e.Renglon = "deshaciendo", ""
	a.verPlan(e)
	tocado := len(e.Escrituras) > 0
	mal, crudo, duda, indice := "", f.crudo, false, false
	hasta := a.ahora().Add(topeVuelta)
	for i := len(e.Hechos) - 1; i >= 0; i-- {
		h := &e.Hechos[i]
		if h.Estado == ordenes.Pendiente || h.Estado == ordenes.Regresado {
			continue
		}
		if err := a.insistir(ctx, hasta, func() error { return a.regresarUno(ctx, e, p, h) }); err != nil {
			mal, crudo = h.Accion, strings.TrimPrefix(crudo+"; "+err.Error(), "; ")
			duda = duda || h.Estado == ordenes.NoSeSabe
			indice = indice || errors.Is(err, errIndice)
			a.log.Error("plan sin regresar", "plan", e.ID, "accion", h.Accion, "error", err)
		}
		h.Cuando = a.ahora().UTC()
		if err := a.anotarPlan(e, true); err != nil {
			a.log.Error("diario de planes", "error", err)
			a.verPlan(e)
		}
	}
	switch {
	case indice:
		a.terminarPlan(e, ordenes.Revisar, "el puerto cambió de índice en el switch: no se escribió más, revísalo", textos.T("planestado.revisar.indice"), crudo)
	case duda:
		a.terminarPlan(e, ordenes.Revisar, "el switch no contestó: no se sabe cómo quedó, revisa el puerto", textos.T("planestado.revisar.sin_contestar"), crudo)
	case mal != "":
		a.terminarPlan(e, ordenes.Fallo, fmt.Sprintf("«%s» no se pudo regresar: mira el puerto", ordenes.Nombre(mal)), textos.T("planestado.fallo", "accion", mal), crudo)
	case !tocado && len(e.Escrituras) == 0 && f.t.Clave != "planestado.regresada":
		a.terminarPlan(e, ordenes.Deshecha, "no se tocó nada", textos.T("planestado.sin_tocar"), crudo)
	default:
		a.terminarPlan(e, ordenes.Deshecha, f.detalle, f.t, crudo)
	}
}

// insistir mientras no haya conexión. Un «no» del switch se intenta tres veces; lo que alguien más cambió, o un índice que ya es de otro puerto, ninguna.
func (a *Acciones) insistir(ctx context.Context, hasta time.Time, f func() error) error {
	espera, noes := 2*time.Second, 0
	for {
		err := f()
		if err == nil || errors.Is(err, errAjeno) || errors.Is(err, errIndice) {
			return err
		}
		if contesto(err) {
			if noes++; noes == 3 {
				return err
			}
		}
		if !a.ahora().Add(espera).Before(hasta) || ctx.Err() != nil {
			return err
		}
		a.esperar(ctx, espera)
		espera = min(2*espera, esperaMax)
	}
}

// contesto: el switch dijo que no, o se leyó que no quedó.
func contesto(err error) bool {
	return errors.Is(err, snmp.ErrRechazado) || errors.Is(err, errNoQuedo)
}

// regresarUno. Su estado es lo que de verdad se sabe: lo último que se leyó, o que no se sabe.
func (a *Acciones) regresarUno(ctx context.Context, e *ordenes.EstadoPlan, p puerto, h *ordenes.HechoPlan) error {
	antes := h.Estado
	h.Estado, h.Leido = ordenes.NoSeSabe, nil
	if err := a.mismoIndice(ctx, p); err != nil {
		return err
	}
	hoy, err := a.valor(ctx, p, h.Accion)
	if err != nil {
		return err
	}
	switch hoy {
	case h.Antes:
		h.Estado = ordenes.Regresado
		if antes == ordenes.Intentado && !slices.ContainsFunc(e.Escrituras, func(w ordenes.EscrituraPlan) bool { return w.Accion == h.Accion && w.OK }) {
			h.Estado = ordenes.NoQuedo // nunca llegó a quedar
		}
		return nil
	case h.Quiero:
		h.Estado = ordenes.Quedo // mientras no se regrese, así está
	default:
		h.Estado, h.Leido = ordenes.Distinto, &hoy
		return fmt.Errorf("%s: %w", h.Accion, errAjeno)
	}
	err = a.escribirPlan(ctx, e, p, ordenes.Inversa(h.Accion, h.Antes), h.Antes)
	if err == nil {
		h.Estado = ordenes.Regresado
	} else if !contesto(err) {
		h.Estado = ordenes.NoSeSabe // se mandó y no se sabe
	}
	return err
}

// cortados: los que quedaron a la mitad con el servicio. Al arrancar no se escribe nada en el switch: se dice lo que se sabe y que hay que mirar.
func (a *Acciones) cortados() {
	for _, id := range a.cola {
		e := clonar(a.planes[id])
		if e.Fase != ordenes.EnCurso {
			continue
		}
		for i := range e.Hechos {
			if h := &e.Hechos[i]; h.Estado == ordenes.Intentado {
				h.Estado = ordenes.NoSeSabe
			}
		}
		a.cerrarPlan(&e, ordenes.Revisar, "se cortó a la mitad: revisa el puerto", textos.T("planestado.revisar.cortado"), "")
		if err := a.anotarPlan(&e, true); err != nil { // al volver a arrancar dirá lo mismo
			a.log.Error("diario de planes", "error", err)
		}
	}
}

func (a *Acciones) cerrarPlan(e *ordenes.EstadoPlan, fase, detalle string, t textos.Texto, crudo string) {
	ahora := a.ahora().UTC()
	e.Fase, e.Detalle, e.Crudo, e.Textos, e.Fin, e.Paso, e.Renglon = fase, detalle, crudo, textos.Textos{"detalle": t}, &ahora, "", ""
	a.verPlan(e)
}

func (a *Acciones) terminarPlan(e *ordenes.EstadoPlan, fase, detalle string, t textos.Texto, crudo string) {
	a.cerrarPlan(e, fase, detalle, t, crudo)
	a.mu.Lock()
	a.vista = nil
	a.cambios++
	a.mu.Unlock()
	for n, espera := 0, time.Second; ; n, espera = n+1, 2*espera { // sin anotar el final, al volver no se sabría que acabó
		err := a.anotarPlan(e, true)
		if err == nil {
			return
		}
		a.log.Error("diario de planes: final sin anotar", "plan", e.ID, "fase", fase, "error", err)
		if n == finales {
			return
		}
		a.esperar(context.Background(), espera)
	}
}

func (a *Acciones) marcar(e *ordenes.EstadoPlan, h *ordenes.HechoPlan, estado string) error {
	antes := h.Estado
	h.Estado, h.Cuando = estado, a.ahora().UTC()
	err := a.anotarPlan(e, true)
	if err != nil {
		if estado == ordenes.Intentado { // no se va a tocar
			h.Estado = antes
		}
		return fmt.Errorf("%w: %w", errDiario, err)
	}
	return nil
}

func (a *Acciones) verPlan(e *ordenes.EstadoPlan) { _ = a.anotarPlan(e, false) }

func clonar(e *ordenes.EstadoPlan) ordenes.EstadoPlan {
	c := *e
	c.Hechos, c.Escrituras = slices.Clone(e.Hechos), slices.Clone(e.Escrituras)
	return c
}

// escribirDiario agrega un renglón. Empieza con salto: si el anterior quedó partido (disco lleno, corte de luz), este no se le pega.
func (a *Acciones) escribirDiario(x any) error {
	if a.c.Diario == "" {
		return nil
	}
	j, err := json.Marshal(x)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.c.Diario, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(slices.Concat([]byte("\n"), j, []byte("\n")))
	return errors.Join(err, f.Sync(), f.Close())
}

// anotarPlan en el diario (antes de cada escritura: si el servicio se corta, se sabe qué regresar) y en memoria.
func (a *Acciones) anotarPlan(e *ordenes.EstadoPlan, escribir bool) error {
	c := clonar(e)
	a.mu.Lock()
	defer a.mu.Unlock()
	if escribir {
		if err := a.escribirDiario(map[string]any{"plan": c}); err != nil {
			return err
		}
	}
	if a.planes[c.ID] == nil {
		if a.cola = append(a.cola, c.ID); len(a.cola) > maxPlanes {
			delete(a.planes, a.cola[0])
			a.cola = a.cola[1:]
		}
	}
	a.planes[c.ID] = &c
	return nil
}

// EstadoPlan por su id.
func (a *Acciones) EstadoPlan(id string) (ordenes.EstadoPlan, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.planes[id]; e != nil {
		return clonar(e), nil
	}
	return ordenes.EstadoPlan{}, fallo.NoExiste("Ese plan no existe").T("error.plan.no_existe")
}
