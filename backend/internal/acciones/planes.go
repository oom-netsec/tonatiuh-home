package acciones

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/plantillas"
	"tonatiuh/backend/internal/textos"
)

// Qué parte de un plan corre.
const (
	Aplicar  = "aplicar"
	Prender  = "prender"
	Deshacer = "deshacer"
	Regresar = "regresar" // insistir con lo que no se pudo regresar
)

// RenglonPlan es un paso y cómo quedó.
type RenglonPlan struct {
	plantillas.Paso
	Resultado string     `json:"resultado"`
	Leido     *string    `json:"leido"`
	Cuando    *time.Time `json:"cuando"`
	Hizo      bool       `json:"hizo"` // lo escribió Tonatiuh y sigue, o no se sabe: es lo que se regresa
}

// Plan de un puerto. Se guarda el último de cada uno (ajustes).
type Plan struct {
	ID         string          `json:"id"`
	Puerto     string          `json:"puerto"`
	Plantilla  string          `json:"plantilla"`
	Quien      string          `json:"quien"`
	Fase       string          `json:"fase"`
	Paso       string          `json:"paso,omitempty"`
	Renglon    string          `json:"renglon,omitempty"`
	Renglones  []RenglonPlan   `json:"renglones"`
	Copiar     []string        `json:"copiar"`
	Inverso    []string        `json:"inverso"`
	Vecino     *ordenes.Vecino `json:"vecino"`
	VecinoS    int             `json:"vecinoS"`
	Detalle    string          `json:"detalle"`
	Textos     textos.Textos   `json:"textos,omitempty"`
	Inicio     time.Time       `json:"inicio"`
	Fin        *time.Time      `json:"fin"`
	DuraS      int             `json:"duraS,omitempty"`
	Cerrado    *time.Time      `json:"cerrado,omitempty"` // se dio por bueno
	Comprobado *time.Time      `json:"comprobado"`
	Corre      *Corrida        `json:"corre,omitempty"`
}

// Corrida en el ejecutor: su id, qué parte es y quién la pidió.
type Corrida struct {
	ID    string `json:"id"`
	Parte string `json:"parte"`
	Quien string `json:"quien"`
	Desde string `json:"desde"`
}

func (p Plan) clon() Plan {
	p.Renglones = slices.Clone(p.Renglones)
	return p
}

const duraComprobado = 10 * time.Minute // lo leído hace más no dice cómo está ahora

// FaltaPegar: ¿algo de lo que se pega no se ha visto en el switch, después de aplicar y hace poco?
func (p Plan) FaltaPegar(ahora time.Time) bool {
	if !slices.ContainsFunc(p.Renglones, func(r RenglonPlan) bool { return r.AMano }) {
		return false
	}
	return p.Comprobado == nil || ahora.Sub(*p.Comprobado) > duraComprobado || slices.ContainsFunc(p.Renglones, func(r RenglonPlan) bool { return r.AMano && r.Resultado != ordenes.Quedo })
}

const detallePlan = "plan " // en acciones, con su plantilla y su corrida

// Abierto: hay algo que regresar o que mirar, y nadie lo ha dado por bueno.
func (p Plan) Abierto() bool {
	switch p.Fase {
	case ordenes.EnCurso, ordenes.Fallo, ordenes.Revisar:
		return p.Cerrado == nil
	case ordenes.Hecha:
		return p.Cerrado == nil && slices.ContainsFunc(p.Renglones, func(r RenglonPlan) bool { return r.Hizo })
	}
	return false
}

const clavePlan = "plan " // en ajustes, con el puerto: sin tabla nueva, volver a la versión anterior no exige reponer datos

func (a *Acciones) guardarPlan(ctx context.Context, c base.Consultor, p Plan) error {
	p.Paso, p.Renglon = "", ""
	j, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clavePlan+p.Puerto, string(j))
	return err
}

func (a *Acciones) planes(ctx context.Context, donde string, args ...any) (l []Plan, err error) {
	f, err := a.b.Lee().QueryContext(ctx, "SELECT valor FROM ajustes WHERE "+donde, args...)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var t string
		if err := f.Scan(&t); err != nil {
			return nil, err
		}
		var p Plan
		if err := json.Unmarshal([]byte(t), &p); err != nil { // uno dañado no detiene a los demás ni el arranque (B15)
			a.log.Error("plan que no se entiende", "error", err)
			continue
		}
		a.muVivo.Lock()
		if v := a.plan; v != nil && v.ID == p.ID {
			p.Paso, p.Renglon = v.Paso, v.Renglon
		}
		a.muVivo.Unlock()
		l = append(l, p)
	}
	return l, f.Err()
}

// PlanDe un puerto: el último; nulo si ninguno.
func (a *Acciones) PlanDe(ctx context.Context, puerto string) (*Plan, error) {
	l, err := a.planes(ctx, "clave = ?", clavePlan+puerto)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return &l[0], nil
}

// Plan por su id.
func (a *Acciones) Plan(ctx context.Context, id string) (Plan, error) {
	l, err := a.planes(ctx, "substr(clave, 1, ?) = ?", len(clavePlan), clavePlan)
	if err != nil {
		return Plan{}, err
	}
	for _, p := range l {
		if p.ID == id {
			return p, nil
		}
	}
	return Plan{}, fallo.NoExiste("Ese plan no existe").T("error.plan.no_existe")
}

// PlanActual es el que corre ahora; nulo si ninguno.
func (a *Acciones) PlanActual() *Plan {
	a.muVivo.Lock()
	defer a.muVivo.Unlock()
	if a.plan == nil {
		return nil
	}
	p := a.plan.clon()
	return &p
}

// Pedido de una parte de un plan: lo que se decidió con lo de ese momento.
type Pedido struct {
	Plan    Plan
	Cambios []ordenes.CambioPlan
	Vecino  *ordenes.Vecino
	VecinoS int
}

// CorrerPlan guarda el plan y manda una de sus partes. decidir se llama con el candado puesto: nada de lo que mira cambia hasta mandarlo.
// Si no hay nada que escribir (todo es para pegar) solo pide el PIN.
func (a *Acciones) CorrerPlan(ctx context.Context, parte, pin, quien, desde string, confirmado bool, decidir func() (Pedido, error)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	if a.PlanActual() != nil { // ni uno que no escribe nada lo pisa
		return Plan{}, fallo.Conflicto("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	x, err := decidir()
	p, cambios := x.Plan, x.Cambios
	if err != nil {
		return p, err
	}
	que := "plan: " + parte
	antes, err := a.PlanDe(ctx, p.Puerto)
	if err != nil {
		return p, err
	}
	if parte == Aplicar && antes != nil && antes.Abierto() {
		return p, fallo.Conflicto("sin_cerrar", "%s tiene un plan sin cerrar: deshazlo, regrésalo o dalo por bueno", p.Puerto).T("error.plan.sin_cerrar", "puerto", p.Puerto).Con(map[string]any{"plan": antes.ID})
	}
	if len(cambios) == 0 {
		if err := a.PIN(ctx, pin, quien, desde, que, p.Puerto); err != nil {
			return p, err
		}
		t := a.ahora().UTC()
		p.Fin = &t
		p = a.listo(p)
		return p, a.b.Tx(ctx, func(tx base.Consultor) error {
			if err := a.guardarPlan(ctx, tx, p); err != nil {
				return err
			}
			return a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: &p.Puerto, OK: true, Detalle: p.Plantilla + ": todo es para pegar"})
		})
	}
	p.Inicio = a.ahora().UTC() // de esta corrida: quien entra a media ve cuánto lleva
	p.Fase, p.Fin, p.Detalle, p.Textos, p.Corre = ordenes.EnCurso, nil, "", nil, &Corrida{ids.Nuevo(), parte, quien, desde}
	guardar := func(x Plan) error {
		return a.b.Tx(ctx, func(tx base.Consultor) error { return a.guardarPlan(ctx, tx, x) })
	}
	if err := guardar(p); err != nil { // antes de mandarlo: si el núcleo muere a la mitad, Recuperar sabe que existió
		return p, err
	}
	a.vueltas.Add(1) // desde aquí, lo que se lea del switch puede ser a medias
	a.mandando.Store(true)
	defer a.mandando.Store(false)
	pide, fin := context.WithTimeout(ctx, topePedir)
	defer fin()
	var e ordenes.EstadoPlan
	err = a.e.Pedir(pide, "POST", "/planes", ordenes.Plan{ID: p.Corre.ID, Puerto: p.Puerto, Cambios: cambios, Vecino: x.Vecino, VecinoS: x.VecinoS, Parte: parte, PIN: pin, Origen: desde, Confirmado: confirmado}, &e)
	if errors.Is(err, firma.ErrSinRespuesta) {
		a.ponerPlan(p)
		a.seguirPlan(p)
		return p, fallo.NoDisponible("ejecutor", "No se sabe si el ejecutor la recibió: revisa cómo va antes de repetirla").T("error.ejecutor.no_se_sabe").Con(map[string]any{"plan": p.ID})
	}
	if err != nil {
		err = sinEjecutor(err)
		var e2 error
		if antes != nil {
			e2 = guardar(*antes)
		} else {
			e2 = a.exec(ctx, "DELETE FROM ajustes WHERE clave = ?", clavePlan+p.Puerto)
		}
		return p, errors.Join(err, e2, a.anotarPIN(ctx, err, quien, desde, que, p.Puerto))
	}
	if err := a.bit.Asentar(ctx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: &p.Puerto, OK: true, Detalle: p.Plantilla + ": aceptada"}); err != nil {
		a.log.Error("plan aceptado sin anotar", "id", p.ID, "error", err)
	}
	p.Paso, p.Renglon, p.DuraS = e.Paso, e.Renglon, e.DuraS
	a.ponerPlan(p)
	a.seguirPlan(p)
	return p, nil
}

// ponerPlan anota el que corre y avisa si cambió de paso.
func (a *Acciones) ponerPlan(p Plan) {
	p = p.clon()
	a.muVivo.Lock()
	igual := a.plan != nil && a.plan.ID == p.ID && a.plan.Paso == p.Paso && a.plan.Renglon == p.Renglon
	a.plan = &p
	a.muVivo.Unlock()
	if !igual && a.AvisarPlan != nil {
		a.AvisarPlan(p)
	}
}

func (a *Acciones) seguirPlan(p Plan) {
	p = p.clon()
	a.vivas.Go(func() {
		ctx, inicio := a.ctx, time.Now()
		for {
			espera := sondeo
			if time.Since(inicio) > 10*time.Minute {
				espera = 10 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(espera):
			}
			var e ordenes.EstadoPlan
			if err := a.e.Pedir(ctx, "GET", "/planes/"+p.Corre.ID, nil, &e); err != nil {
				if f := fallo.De(err); f == nil || f.HTTP != 404 || time.Since(inicio) < a.noLaConoce {
					continue
				}
				e = ordenes.EstadoPlan{Fase: ordenes.Revisar, Detalle: "el ejecutor no sabe cómo terminó: revisa el puerto", Textos: textos.Textos{"detalle": textos.T("accion.fallo.no_sabe")}}
			}
			if e.Fase == ordenes.EnCurso {
				x := conHechos(p.clon(), e)
				x.Paso, x.Renglon, x.DuraS = e.Paso, e.Renglon, cmp.Or(e.DuraS, x.DuraS)
				a.ponerPlan(x)
				continue
			}
			if err := a.cerrarPlan(context.WithoutCancel(ctx), p.clon(), e); err != nil {
				a.log.Error("cerrar plan", "id", p.ID, "error", err)
				continue
			}
			return
		}
	})
}

// conHechos pone en los renglones lo que el ejecutor dice de cada uno.
func conHechos(p Plan, e ordenes.EstadoPlan) Plan {
	if len(e.Hechos) == 0 && e.Fase == ordenes.Revisar { // ni el ejecutor sabe qué pasó
		for i := range p.Renglones {
			if r := &p.Renglones[i]; r.Accion != "" && (r.Hizo || p.Corre.Parte == Aplicar && r.Estado != plantillas.YaEsta && r.ID != Prender || p.Corre.Parte == Prender && r.ID == Prender) {
				r.Resultado, r.Hizo = ordenes.NoSeSabe, true
			}
		}
	}
	for _, h := range e.Hechos {
		for i := range p.Renglones {
			r := &p.Renglones[i]
			if r.ID != h.Renglon {
				continue
			}
			t := h.Cuando.UTC()
			switch {
			case h.Estado == ordenes.NoSeSabe || h.Estado == ordenes.Distinto:
				r.Resultado, r.Leido, r.Cuando, r.Hizo = h.Estado, h.Leido, &t, true
			case p.Corre.Parte == Deshacer && h.Estado == ordenes.Quedo:
				r.Resultado, r.Leido, r.Cuando, r.Hizo = ordenes.Regresado, nil, &t, false
			case p.Corre.Parte == Deshacer: // no se regresó, o se volvió a dejar: como estaba
			case p.Corre.Parte == Regresar && h.Estado != ordenes.Quedo:
				r.Resultado, r.Leido, r.Cuando, r.Hizo = ordenes.Regresado, nil, &t, false
			case h.Estado == ordenes.Quedo:
				r.Resultado, r.Cuando, r.Hizo = ordenes.Quedo, &t, h.Antes != h.Quiero
			case h.Estado == ordenes.Intentado:
				r.Resultado, r.Cuando = ordenes.Pendiente, nil
			default:
				r.Resultado, r.Cuando, r.Hizo = h.Estado, &t, false
			}
			if h.Estado == ordenes.Pendiente {
				r.Cuando = nil
			}
		}
	}
	return p
}

// listo: terminó bien lo de Tonatiuh; dice qué falta.
func (a *Acciones) listo(p Plan) Plan {
	p.Fase = ordenes.Hecha
	switch {
	case slices.ContainsFunc(p.Renglones, func(r RenglonPlan) bool { return r.ID == Prender && r.Resultado == ordenes.Pendiente }):
		p.Detalle, p.Textos = "listo; falta comprobar lo pegado y prender", textos.Textos{"detalle": textos.T("planestado.falta_prender")}
	case p.FaltaPegar(a.ahora()):
		p.Detalle, p.Textos = "listo; falta comprobar lo pegado", textos.Textos{"detalle": textos.T("planestado.falta_pegar")}
	default:
		p.Detalle, p.Textos = "quedó como el simulacro", textos.Textos{"detalle": textos.T("planestado.hecha")}
	}
	return p
}

func (a *Acciones) cerrarPlan(ctx context.Context, p Plan, e ordenes.EstadoPlan) error {
	c := *p.Corre
	que := "plan: " + c.Parte
	t := a.ahora().UTC()
	if e.Fin == nil {
		e.Fin = &t
	}
	p = conHechos(p, e)
	p.Fin = e.Fin
	switch {
	case e.Fase == ordenes.Hecha && c.Parte == Deshacer:
		p.Fase, p.Detalle, p.Textos = ordenes.Deshecha, "se regresó todo", textos.Textos{"detalle": textos.T("planestado.regresada")}
	case e.Fase == ordenes.Hecha:
		p = a.listo(p)
	case e.Fase == ordenes.Deshecha && c.Parte == Regresar:
		p.Fase, p.Detalle, p.Textos = ordenes.Deshecha, "se regresó todo", textos.Textos{"detalle": textos.T("planestado.regresada")}
		if slices.ContainsFunc(p.Renglones, func(r RenglonPlan) bool { return r.Hizo }) {
			p.Fase = ordenes.Fallo
		}
	case e.Fase == ordenes.Deshecha && c.Parte == Aplicar:
		p.Fase, p.Detalle, p.Textos = ordenes.Deshecha, e.Detalle, e.Textos
	case e.Fase == ordenes.Deshecha: // prender o deshacer no quedó y el puerto volvió a como el plan lo había dejado
		p.Fase, p.Detalle, p.Textos = ordenes.Hecha, e.Detalle, e.Textos
		if c.Parte == Prender {
			for i := range p.Renglones {
				if r := &p.Renglones[i]; r.ID == Prender { // se puede volver a intentar
					r.Hizo = false
				}
			}
		}
	case e.Fase == ordenes.Revisar:
		p.Fase, p.Detalle, p.Textos = ordenes.Revisar, e.Detalle, e.Textos
	default:
		p.Fase, p.Detalle, p.Textos = ordenes.Fallo, e.Detalle, e.Textos
	}
	p.Paso, p.Renglon, p.Corre = "", "", nil
	err := a.b.Tx(ctx, func(tx base.Consultor) error {
		var vivo int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM ajustes WHERE clave = ? AND valor LIKE ?", clavePlan+p.Puerto, "%"+c.ID+"%").Scan(&vivo)
		if errors.Is(err, sql.ErrNoRows) { // ya se cerró
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.guardarPlan(ctx, tx, p); err != nil {
			return err
		}
		for _, w := range e.Escrituras { // cada una es una acción: cuentan para «sin guardar», los incidentes y la línea de tiempo
			fase := ordenes.Hecha
			if !w.OK {
				fase = ordenes.Fallo
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				ids.Nuevo(), w.Accion, p.Puerto, fase, w.Antes, w.Despues, detallePlan+p.Plantilla+" "+c.ID, w.Inicio.Unix(), w.Cuando.Unix(), c.Quien, c.Desde); err != nil {
				return err
			}
			if err := a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: c.Quien, Desde: c.Desde, Que: "accion: " + w.Accion, Objeto: &p.Puerto, Antes: &w.Antes, Despues: &w.Despues, OK: w.OK, Detalle: "plan: " + c.Parte}); err != nil {
				return err
			}
		}
		for _, r := range p.Renglones { // lo que se mandó y no se sabe si quedó: pudo cambiar, y queda dicho
			if r.Accion == "" || r.Resultado != ordenes.NoSeSabe {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,NULL,?,?,?,?,?)",
				ids.Nuevo(), r.Accion, p.Puerto, ordenes.Fallo, r.Si, detallePlan+p.Plantilla+" "+c.ID, p.Inicio.Unix(), p.Fin.Unix(), c.Quien, c.Desde); err != nil {
				return err
			}
			if err := a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: c.Quien, Desde: c.Desde, Que: "accion: " + r.Accion, Objeto: &p.Puerto, Antes: bitacora.Texto(r.Si), Detalle: "plan: " + c.Parte + ": se mandó y no se sabe si quedó"}); err != nil {
				return err
			}
		}
		return a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: c.Quien, Desde: c.Desde, Que: que, Objeto: &p.Puerto, OK: e.Fase == ordenes.Hecha || c.Parte == Regresar && p.Fase == ordenes.Deshecha, Detalle: p.Plantilla + ": " + cmp.Or(strings.Join(slices.DeleteFunc([]string{e.Detalle, e.Crudo}, func(x string) bool { return x == "" }), " · "), e.Fase)})
	})
	if err != nil {
		return err
	}
	a.muVivo.Lock()
	if a.plan != nil && a.plan.ID == p.ID { // lo que se lee y lo que se puede hacer cambian juntos
		a.plan = nil
	}
	a.muVivo.Unlock()
	a.releer()
	if a.AvisarPlan != nil {
		a.AvisarPlan(p.clon())
	}
	return nil
}

// Cambiando: algo le está cambiando la configuración al switch por un plan, y cuántos van. Si el número cambió, lo leído entre medio no vale.
func (a *Acciones) Cambiando() (bool, int64) {
	return a.mandando.Load() || a.PlanActual() != nil, a.vueltas.Load()
}

// Cerrar un plan como está, con el PIN. puede lo mira con el candado puesto.
func (a *Acciones) Cerrar(ctx context.Context, id, pin, quien, desde string, puede func(Plan) error) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	ctx = context.WithoutCancel(ctx)
	p, err := a.Plan(ctx, id)
	if err == nil {
		err = puede(p)
	}
	const que = "plan: dar por bueno"
	if err == nil {
		err = a.PIN(ctx, pin, quien, desde, que, p.Puerto)
	}
	if err != nil {
		return p, err
	}
	t := a.ahora().UTC()
	p.Cerrado = &t
	err = a.b.Tx(ctx, func(tx base.Consultor) error {
		if err := a.guardarPlan(ctx, tx, p); err != nil {
			return err
		}
		return a.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: &p.Puerto, OK: true, Detalle: p.Plantilla + ": estaba en «" + p.Fase + "»"})
	})
	if err == nil && a.AvisarPlan != nil {
		a.AvisarPlan(p.clon())
	}
	return p, err
}

// Comprobado guarda lo que se leyó de un plan que no corre.
func (a *Acciones) Comprobado(ctx context.Context, id string, cambia func(*Plan)) (Plan, error) {
	a.muPlan.Lock()
	defer a.muPlan.Unlock()
	p, err := a.Plan(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Fase == ordenes.EnCurso {
		return p, fallo.Conflicto("corre", "El plan todavía corre").T("planpuerto.motivo.corre")
	}
	cambia(&p)
	if p.Fase == ordenes.Hecha {
		p = a.listo(p)
	}
	err = a.b.Tx(ctx, func(tx base.Consultor) error { return a.guardarPlan(ctx, tx, p) })
	if err == nil && a.AvisarPlan != nil {
		a.AvisarPlan(p.clon())
	}
	return p, err
}

// recuperarPlanes sigue los que quedaron en curso cuando el núcleo se apagó.
func (a *Acciones) recuperarPlanes(ctx context.Context) error {
	l, err := a.planes(ctx, "substr(clave, 1, ?) = ?", len(clavePlan), clavePlan)
	if err != nil {
		return err
	}
	for _, p := range l {
		if p.Fase == ordenes.EnCurso && p.Corre != nil {
			a.ponerPlan(p)
			a.seguirPlan(p)
		}
	}
	return nil
}
