package servidor

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/plantillas"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/textos"
)

const (
	fotoVieja  = 5 * time.Minute  // más vieja no dice cómo está el puerto
	duraHuella = 15 * time.Minute // lo que se recuerda un simulacro, para aplicar justo eso
	maxHuellas = 64
	asienta    = 2 * time.Minute // lo que tarda en verse en las lecturas lo que un plan escribió
)

// simulacro calculado. El switch tiene la última palabra: el ejecutor vuelve a leer cada cosa antes de escribir.
type simulacro struct {
	puerto, plantilla, huella, respaldo string
	ahora                               bool
	leido                               time.Time
	pasos                               []plantillas.Paso
	copiar, inverso                     []string
	corta                               bool
	esperaS                             int
	vecino                              *ordenes.Vecino
	cuando                              time.Time
	config                              // con que se calculó
}

// config de un puerto, con sus renglones tapados para enseñarlos.
type config struct{ bloque, generales, tapados []string }

func deConfig(c respaldos.Cruda, puerto string) (r config) {
	r.bloque, r.generales, _ = c.DePuerto(puerto)
	r.tapados = c.TapadosDePuerto(puerto)
	return r
}

func (c config) tapado(l string) string {
	if i := slices.Index(c.bloque, l); i >= 0 && i < len(c.tapados) {
		return c.tapados[i]
	}
	return "…"
}

// simulacros recientes, por huella.
type simulacros struct {
	mu sync.Mutex
	m  map[string]simulacro
}

func (l *simulacros) poner(x simulacro) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil || len(l.m) >= maxHuellas {
		l.m = map[string]simulacro{}
	}
	l.m[x.huella] = x
}

func (l *simulacros) tomar(huella string, ahora time.Time) (simulacro, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, hay := l.m[huella]
	return x, hay && ahora.Sub(x.cuando) < duraHuella
}

func (s *Servidor) puertoVivo(nombre string) (lectura.Puerto, error) {
	f := s.Vivo.Foto()
	if f.Switch == nil || s.c.Ahora().Sub(f.SwitchLeido) > fotoVieja {
		return lectura.Puerto{}, sinDatos("del switch", "error.sin_datos.switch")
	}
	for _, p := range f.Puertos() {
		if p.Puerto == nombre {
			return p, nil
		}
	}
	return lectura.Puerto{}, fallo.NoExiste("Ese puerto no existe").T("error.red.puerto")
}

func prohibido(puerto string) bool { return slices.Contains(plantillas.Todo.Prohibidos, puerto) }

// noSePone dice por qué una plantilla no se puede poner en un puerto; nulo si sí.
func (s *Servidor) noSePone(id string, p lectura.Puerto, c config) *fallo.Fallo {
	if prohibido(p.Puerto) {
		return fallo.Prohibido("puerto", "En este puerto no se aplican plantillas").T("planpuerto.motivo.prohibido")
	}
	if id == "ap" && p.PoE == nil {
		return fallo.Prohibido("poe", "Este puerto no da energía").T("accion.no_aplica.sin_poe")
	}
	if id == "pc" && p.Troncal {
		return fallo.Prohibido("troncal", "Es troncal: su VLAN de acceso no aplica").T("accion.no_aplica.troncal")
	}
	if l := plantillas.Desconocido(c.bloque); l != "" {
		l = strings.TrimSpace(c.tapado(l))
		return fallo.Prohibido("no_reconozco", "Puerto con configuración que no reconozco: %s", l).T("error.plan.no_reconozco", "renglon", l)
	}
	regla := s.Acciones.Protegidos()[p.Puerto]
	for _, r := range plantillas.Todo.Plantillas[id].Renglones {
		if r.Corta && (slices.Contains(regla.Bloquea, "poe_apagar") || slices.Contains(regla.Bloquea, "poe_reiniciar")) { // aunque se pegue a mano: puede cortar lo que se protegió
			return fallo.Prohibido("protegido", "El puerto está protegido: %s", regla.Aviso).T("planpuerto.motivo.protegido", "aviso", regla.Aviso)
		}
		// regresarlo tampoco puede tocar algo protegido
		if slices.Contains(regla.Bloquea, r.Via) || slices.Contains(regla.Bloquea, ordenes.Inversa(r.Via, map[string]string{"prender": "apagado"}[r.Via])) {
			return fallo.Prohibido("protegido", "El puerto está protegido: %s", regla.Aviso).T("planpuerto.motivo.protegido", "aviso", regla.Aviso)
		}
	}
	return nil
}

// PlantillasPuerto que se pueden poner, y la última que se puso.
func (s *Servidor) PlantillasPuerto(ctx context.Context, q api.PlantillasPuertoRequestObject) (api.PlantillasPuertoResponseObject, error) {
	clave, err := s.claveSwitch(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if clave != principal {
		return s.plantillasSinEscritura(clave, q.Puerto, s.escribe(clave))
	}
	p, err := s.puertoVivo(q.Puerto)
	if err != nil {
		return nil, err
	}
	r := api.PlantillasPuerto200JSONResponse{Plantillas: []api.PlantillaPuerto{}}
	c, err := s.Respaldos.Config(ctx, "switch", false, "")
	if err != nil {
		return nil, err
	}
	cf := deConfig(c, p.Puerto)
	for _, id := range plantillas.IDs {
		campos := []map[string]any{}
		for _, v := range plantillas.Todo.Plantillas[id].Variables {
			if v == "vlan" {
				var hoy *string
				if p.VLAN != nil {
					hoy = texto(strconv.Itoa(*p.VLAN))
				}
				vlans := append([]int{}, s.Vivo.Foto().Switch.VLANs...)
				campos = append(campos, map[string]any{"id": v, "tipo": "vlan", "hoy": hoy, "opciones": vlans})
				continue
			}
			d := plantillas.Todo.Variables.Descripcion
			campos = append(campos, map[string]any{"id": v, "tipo": "cadena", "hoy": texto(p.Descripcion), "maximo": d.Maximo, "patron": d.Patron})
		}
		nombre, tt := plantillas.NombrePlantilla(id)
		t := textos.Textos{"nombre": tt}
		var motivo *string
		if f := s.noSePone(id, p, cf); f != nil {
			motivo, t["motivoNo"] = &f.Mensaje, *f.Texto
		}
		x, err := pasar[api.PlantillaPuerto](map[string]any{"id": id, "nombre": nombre, "campos": campos, "motivoNo": motivo, "textos": enAPI(t)})
		if err != nil {
			return nil, err
		}
		r.Plantillas = append(r.Plantillas, x)
	}
	ultimo, err := s.Acciones.PlanDe(ctx, p.Puerto)
	if err != nil {
		return nil, err
	}
	if ultimo != nil {
		x, err := s.Plan(*ultimo)
		if err != nil {
			return nil, err
		}
		r.Ultima = &x
	}
	return r, nil
}

// plantillasSinEscritura: las de un switch al que no se escribe (1.12, tanda A), con lo que hay hoy y por qué no.
func (s *Servidor) plantillasSinEscritura(clave, puerto string, escribe bool) (api.PlantillasPuertoResponseObject, error) {
	motivo, t := "Este switch solo se lee: el ejecutor no lo tiene configurado para escribir", textos.T("accion.motivo_no.sin_escritura")
	if escribe {
		motivo, t = "En este switch por ahora no hay planes de puerto: solo en el principal", textos.T("error.switch.solo_acciones", "clave", clave)
	}
	d, _ := s.Vivo.Foto().DeSwitch(clave)
	if d == nil {
		return nil, sinDatos("del switch", "error.sin_datos.switch")
	}
	i := slices.IndexFunc(d.Puertos, func(p lectura.Puerto) bool { return p.Puerto == puerto })
	if i < 0 {
		return nil, fallo.NoExiste("Ese puerto no existe").T("error.red.puerto")
	}
	p := d.Puertos[i]
	r := api.PlantillasPuerto200JSONResponse{Plantillas: []api.PlantillaPuerto{}}
	for _, id := range plantillas.IDs {
		campos := []map[string]any{}
		for _, v := range plantillas.Todo.Plantillas[id].Variables {
			if v == "vlan" {
				var hoy *string
				if p.VLAN != nil {
					hoy = texto(strconv.Itoa(*p.VLAN))
				}
				campos = append(campos, map[string]any{"id": v, "tipo": "vlan", "hoy": hoy, "opciones": append([]int{}, d.VLANs...)})
				continue
			}
			dd := plantillas.Todo.Variables.Descripcion
			campos = append(campos, map[string]any{"id": v, "tipo": "cadena", "hoy": texto(p.Descripcion), "maximo": dd.Maximo, "patron": dd.Patron})
		}
		nombre, tt := plantillas.NombrePlantilla(id)
		x, err := pasar[api.PlantillaPuerto](map[string]any{"id": id, "nombre": nombre, "campos": campos, "motivoNo": motivo,
			"textos": enAPI(textos.Textos{"nombre": tt, "motivoNo": t})})
		if err != nil {
			return nil, err
		}
		r.Plantillas = append(r.Plantillas, x)
	}
	return r, nil
}

func variable(campo string) error {
	return fallo.Invalido("variable", "Falta «%s» o no es válido", campo).T("error.plan.variable", "campo", campo)
}

// simular con la configuración del último respaldo, la de ahora (leer) o la misma de otro simulacro (de). Lo demás, siempre con la foto de ahora.
func (s *Servidor) simular(ctx context.Context, puerto, id string, descripcion *string, vlan *int, leer bool, de *simulacro, quien string) (simulacro, error) {
	m := simulacro{puerto: puerto, plantilla: id, ahora: leer, cuando: s.c.Ahora()}
	if prohibido(puerto) {
		return m, fallo.Prohibido("puerto", "En %s no se aplican plantillas", puerto).T("error.plan.puerto", "puerto", puerto)
	}
	p, err := s.puertoVivo(puerto)
	if err != nil {
		return m, err
	}
	v := plantillas.Valores{Descripcion: o(descripcion, p.Descripcion), VLAN: plantillas.Todo.Variables.VLAN.Defecto}
	if !plantillas.DescripcionValida(v.Descripcion) {
		return m, variable("descripcion")
	}
	if slices.Contains(plantillas.Todo.Plantillas[id].Variables, "vlan") {
		if p.VLAN != nil {
			v.VLAN = *p.VLAN // sin decir otra, la de hoy
		}
		if v.VLAN = o(vlan, v.VLAN); !slices.Contains(s.Vivo.Foto().Switch.VLANs, v.VLAN) {
			return m, variable("vlan")
		}
	}
	if f := s.noSePone(id, p, config{}); f != nil {
		return m, f
	}
	if de == nil {
		c, err := s.Respaldos.Config(ctx, "switch", leer, quien)
		if err != nil {
			return m, err
		}
		if len(c.Renglones) == 0 {
			return m, fallo.Conflicto("sin_config", "No hay configuración guardada del switch: lee la de ahora").T("error.plan.sin_config")
		}
		if _, _, hay := c.DePuerto(puerto); !hay {
			return m, fallo.Conflicto("sin_puerto", "%s no está en esa configuración", puerto).T("error.plan.sin_puerto", "puerto", puerto)
		}
		m.respaldo, m.leido, m.config = c.ID, c.Tomado, deConfig(c, puerto)
		if p, err = s.puertoVivo(puerto); err != nil { // leer tarda: lo que hay ahora
			return m, err
		}
	} else {
		m.ahora, m.respaldo, m.leido, m.config = de.ahora, de.respaldo, de.leido, de.config
	}
	if f := s.noSePone(id, p, m.config); f != nil {
		return m, f
	}
	m.pasos = plantillas.Simular(id, v, plantillas.Config{Bloque: m.bloque, Generales: m.generales},
		plantillas.Hoy{VLANs: s.Vivo.Foto().Switch.VLANs, Descripcion: p.Descripcion, VLAN: p.VLAN, Apagado: p.Estado == "apagado", PoE: p.PoE != nil, PoEApagado: p.PoE != nil && p.PoE.Estado == "apagado"})
	m.copiar, m.inverso = plantillas.Copiar(puerto, m.pasos)
	m.vecino = s.vecino(p, v.VLAN)
	for _, x := range m.pasos {
		if x.Estado == plantillas.YaEsta || x.ID == "prender" {
			continue
		}
		if m.vecino == nil || (x.AMano || x.Accion == "descripcion") && !x.Corta {
			continue
		}
		m.corta = true
		m.esperaS = max(m.esperaS, plantillas.Todo.Esperas.Vecino)
		if x.Corta {
			m.esperaS = plantillas.Todo.Esperas.ConPoE
		}
	}
	m.huella = plantillas.Huella(puerto, id, m.pasos, m.vecino, m.corta, m.esperaS)
	return m, nil
}

// vecino: lo que hay detrás y cómo reconocerlo. Nulo si no hay enlace. Las MAC solo se ven en la VLAN 1.
func (s *Servidor) vecino(p lectura.Puerto, vlan int) *ordenes.Vecino {
	if p.Estado != "arriba" {
		return nil
	}
	if p.Vecino != nil && p.Vecino.Nombre != "" {
		return &ordenes.Vecino{Tipo: "cdp", Nombre: p.Vecino.Nombre}
	}
	if vlan == 1 && len(p.MACs) > 0 {
		inv := s.Inventario.Foto()
		mac := p.MACs[0].MAC
		for _, m := range p.MACs {
			if inv.DeMAC(m.MAC) != nil {
				mac = m.MAC
				break
			}
		}
		return &ordenes.Vecino{Tipo: "mac", Nombre: o(texto(inv.Nombre(mac)), mac), MAC: mac}
	}
	return &ordenes.Vecino{Tipo: "enlace", Nombre: o(texto(p.Descripcion), p.Puerto)}
}

func vecinoAPI(v *ordenes.Vecino) map[string]any {
	if v == nil {
		return nil
	}
	return map[string]any{"tipo": v.Tipo, "nombre": v.Nombre}
}

func (s *Servidor) avisosDe(m simulacro) (l []string, tt textos.Textos) {
	tt = textos.Textos{}
	pon := func(t string, x textos.Texto) { tt["avisos."+strconv.Itoa(len(l))] = x; l = append(l, t) }
	if n := int(s.c.Ahora().Sub(m.leido) / (24 * time.Hour)); !m.ahora && n >= 1 {
		t := fmt.Sprintf("La configuración es de hace %d días: puede no ser la de ahora", n)
		if n == 1 {
			t = "La configuración es de hace 1 día: puede no ser la de ahora"
		}
		pon(t, textos.T("planpuerto.aviso.vieja", "n", n))
	}
	cambia := func(f func(plantillas.Paso) bool) bool {
		return slices.ContainsFunc(m.pasos, func(p plantillas.Paso) bool { return p.Estado != plantillas.YaEsta && f(p) })
	}
	if m.vecino == nil {
		pon("No hay nada conectado: solo se comprueba lo escrito", textos.T("planpuerto.aviso.sin_vecino"))
	} else if m.corta {
		pon(fmt.Sprintf("Ahí está %s: se espera hasta %d s a que vuelva; si no, se regresa todo", m.vecino.Nombre, m.esperaS), textos.T("planpuerto.aviso.vecino", "vecino", m.vecino.Nombre, "n", m.esperaS))
		pon("El puerto se corta un momento", textos.T("planpuerto.aviso.corta"))
		if cambia(func(p plantillas.Paso) bool { return p.Corta }) {
			pon("Puede cortarle la energía a lo que está conectado: en este switch no se sabe", textos.T("planpuerto.aviso.energia"))
		}
	}
	if cambia(func(p plantillas.Paso) bool { return p.AMano && p.Duda }) {
		pon("Algún comando es de memoria: míralo con «?» antes de pegarlo", textos.T("planpuerto.aviso.comprobar"))
	}
	if cambia(func(p plantillas.Paso) bool { return p.ID == "prender" }) {
		pon("Prender es aparte, después de comprobar lo pegado", textos.T("planpuerto.aviso.prender_aparte"))
	}
	pon("No se guarda en el switch: guardar es aparte", textos.T("planpuerto.aviso.sin_guardar"))
	return l, tt
}

// Simulacro no cambia nada.
func (s *Servidor) Simulacro(ctx context.Context, q api.SimulacroRequestObject) (api.SimulacroResponseObject, error) {
	if err := s.soloAcciones(q.Params.Switch); err != nil {
		return nil, err
	}
	p := de(ctx)
	leer := o(q.Params.Leer, false)
	if leer && p.ses.Rol != sesiones.Admin { // escribe en el switch (la copia) y abre TFTP
		return nil, fallo.Prohibido("sin_permiso", "Pedirle la configuración al equipo es solo del administrador; compara respaldos guardados").T("error.respaldo.solo_admin")
	}
	if leer {
		s.Respaldos.Olvidar("switch") // lo que se va a aplicar se decide con lo de ahora, no con lo de hace un momento
	}
	m, err := s.simular(ctx, q.Puerto, string(q.Params.Plantilla), q.Params.Descripcion, q.Params.Vlan, leer, nil, p.ses.Usuario)
	if err != nil {
		return nil, err
	}
	var huella *string // con un respaldo se mira; aplicar pide lo leído ahora
	if m.ahora {
		s.simulacros.poner(m)
		huella = &m.huella
	}
	rs := []map[string]any{}
	for _, x := range m.pasos {
		r := renglon(x)
		r["estado"] = x.Estado
		t := r["textos"].(textos.Textos)
		motivo, tm := plantillas.Dicho(x.Motivo)
		if motivo != "" {
			t["motivo"] = tm
		}
		r["motivo"], r["textos"] = texto(motivo), enAPI(t)
		rs = append(rs, r)
	}
	av, tt := s.avisosDe(m)
	origen := "respaldo"
	if m.ahora {
		origen = "ahora"
	}
	return pasar[api.Simulacro200JSONResponse](map[string]any{"puerto": m.puerto, "plantilla": m.plantilla, "huella": huella, "origen": origen, "respaldo": texto(m.respaldo), "leido": noCero(m.leido), "renglones": rs,
		"copiar": m.copiar, "inverso": m.inverso, "corta": m.corta, "esperaS": m.esperaS, "vecino": vecinoAPI(m.vecino), "avisos": av, "textos": enAPI(tt)})
}

func renglon(x plantillas.Paso) map[string]any {
	que, t := plantillas.Nombre(x.ID)
	hace := "tonatiuh"
	if x.AMano {
		hace = "a_mano"
	}
	return map[string]any{"id": x.ID, "hace": hace, "que": que, "comando": x.Comando, "antes": x.Antes, "despues": x.Comando, "textos": textos.Textos{"que": t}}
}

// ── planes ──────────────────────────────────────────────────────────────────

func corre() *fallo.Fallo {
	return fallo.Conflicto("no_se_puede", "El plan todavía corre").T("planpuerto.motivo.corre")
}

func seDeshizo() *fallo.Fallo {
	return fallo.Conflicto("no_se_puede", "El plan se deshizo").T("planpuerto.motivo.deshecho")
}

func sinResolver() *fallo.Fallo {
	return fallo.Conflicto("no_se_puede", "Primero hay que regresarlo o darlo por bueno").T("planpuerto.motivo.sin_resolver")
}

func cerrado() *fallo.Fallo {
	return fallo.Conflicto("no_se_puede", "Ya se dio por bueno").T("planpuerto.motivo.cerrado")
}

func cambioDespues() *fallo.Fallo {
	return fallo.Conflicto("cambio", "El puerto cambió después").T("planpuerto.motivo.cambio")
}

// puedeComprobar, puedePrender y puedeDeshacer: nulo si sí.
func puedeComprobar(p acciones.Plan) *fallo.Fallo {
	switch {
	case p.Fase == ordenes.EnCurso:
		return corre()
	case p.Cerrado != nil:
		return cerrado()
	case !slices.ContainsFunc(p.Renglones, func(r acciones.RenglonPlan) bool { return r.AMano }):
		return fallo.Conflicto("no_se_puede", "No hay nada que comprobar").T("planpuerto.motivo.nada_pegado")
	}
	return nil
}

// puedeRegresar lo que quedó sin regresar, o sin saberse.
func puedeRegresar(p acciones.Plan) *fallo.Fallo {
	switch {
	case p.Fase == ordenes.EnCurso:
		return corre()
	case p.Cerrado != nil:
		return cerrado()
	case p.Fase != ordenes.Fallo && p.Fase != ordenes.Revisar || !hizo(p):
		return fallo.Conflicto("no_se_puede", "No quedó nada por regresar").T("planpuerto.motivo.nada_que_regresar")
	}
	return nil
}

func puedeCerrar(p acciones.Plan) *fallo.Fallo {
	switch {
	case p.Fase == ordenes.EnCurso:
		return corre()
	case p.Cerrado != nil:
		return cerrado()
	case p.Fase == ordenes.Deshecha:
		return seDeshizo()
	}
	return nil
}

func hizo(p acciones.Plan) bool {
	return slices.ContainsFunc(p.Renglones, func(r acciones.RenglonPlan) bool { return r.Hizo })
}

func dePrender(p acciones.Plan) *acciones.RenglonPlan {
	for i := range p.Renglones {
		if p.Renglones[i].ID == acciones.Prender {
			return &p.Renglones[i]
		}
	}
	return nil
}

func (s *Servidor) puedePrender(p acciones.Plan, deTodosModos bool) *fallo.Fallo {
	r := dePrender(p)
	switch {
	case p.Fase == ordenes.EnCurso:
		return corre()
	case r == nil || r.Resultado == ordenes.Quedo:
		return fallo.Conflicto("no_se_puede", "El puerto ya está prendido").T("planpuerto.motivo.ya_prendido")
	case p.Cerrado != nil:
		return cerrado()
	case p.Fase == ordenes.Deshecha:
		return seDeshizo()
	case p.Fase != ordenes.Hecha:
		return sinResolver()
	case !deTodosModos && p.FaltaPegar(s.c.Ahora()):
		return fallo.Conflicto("falta_comprobar", "Falta comprobar lo que se pega, o prender de todos modos").T("error.plan.falta_comprobar")
	}
	return nil
}

func (s *Servidor) puedeDeshacer(p acciones.Plan) *fallo.Fallo {
	switch {
	case p.Fase == ordenes.EnCurso:
		return corre()
	case p.Fase == ordenes.Deshecha:
		return seDeshizo()
	case p.Cerrado != nil:
		return cerrado()
	case p.Fase != ordenes.Hecha:
		return sinResolver()
	case !hizo(p):
		return fallo.Conflicto("no_se_puede", "Tonatiuh no cambió nada que regresar").T("planpuerto.motivo.nada_hecho")
	}
	f := s.Vivo.Foto()
	if p.Fin == nil || f.SwitchLeido.Sub(*p.Fin) < asienta {
		return nil // todavía no se ve en las lecturas: el ejecutor lo mira al escribir
	}
	for _, x := range f.Puertos() {
		if x.Puerto != p.Puerto {
			continue
		}
		for _, r := range p.Renglones {
			if !r.Hizo {
				continue
			}
			igual := true
			switch r.Accion {
			case "descripcion":
				igual = x.Descripcion == *r.Valor
			case "vlan":
				igual = x.VLAN != nil && strconv.Itoa(*x.VLAN) == *r.Valor
			case "poe_apagar":
				igual = x.PoE != nil && x.PoE.Estado == "apagado"
			case "prender":
				igual = x.Estado != "apagado"
			}
			if !igual {
				return cambioDespues()
			}
		}
	}
	return nil
}

// Plan en la forma del contrato.
func (s *Servidor) Plan(p acciones.Plan) (api.PlanEstado, error) {
	rs := []map[string]any{}
	for _, x := range p.Renglones {
		r := renglon(x.Paso)
		r["resultado"], r["leido"], r["cuando"], r["textos"] = x.Resultado, x.Leido, x.Cuando, enAPI(r["textos"].(textos.Textos))
		rs = append(rs, r)
	}
	puede, no := []string{}, []map[string]any{}
	ver := func(que string, n *fallo.Fallo) {
		if n == nil {
			puede = append(puede, que)
		} else {
			no = append(no, map[string]any{"que": que, "motivo": n.Mensaje, "textos": enAPI(textos.Textos{"motivo": *n.Texto})})
		}
	}
	ver("comprobar", puedeComprobar(p))
	if dePrender(p) != nil { // la de AP no prende
		ver("prender", s.puedePrender(p, false))
	}
	ver("deshacer", s.puedeDeshacer(p))
	ver("regresar", puedeRegresar(p))
	ver("darPorBueno", puedeCerrar(p))
	m := map[string]any{"id": p.ID, "puerto": p.Puerto, "plantilla": p.Plantilla, "fase": p.Fase, "renglones": rs, "copiar": p.Copiar, "inverso": p.Inverso, "vecino": vecinoAPI(p.Vecino), "detalle": p.Detalle,
		"inicio": p.Inicio, "fin": p.Fin, "puede": puede, "noPuede": no, "quien": texto(p.Quien)}
	if t := enAPI(p.Textos); t != nil {
		m["textos"] = t
	}
	if p.Cerrado != nil {
		m["cerrado"] = p.Cerrado
	}
	if p.DuraS > 0 {
		m["duraS"] = p.DuraS
	}
	if p.Fase == ordenes.EnCurso {
		m["paso"], m["renglon"] = texto(p.Paso), texto(p.Renglon)
	}
	return pasar[api.PlanEstado](m)
}

// PlanPared: en qué va y cómo acabó, no lo que se escribe en un puerto.
func PlanPared(p api.PlanEstado) api.PlanEstado {
	p.Renglones, p.Copiar, p.Inverso, p.Vecino, p.Detalle, p.Textos = []api.RenglonPlan{}, []string{}, []string{}, nil, "", nil
	return p
}

func (s *Servidor) PlanEstado(ctx context.Context, q api.PlanEstadoRequestObject) (api.PlanEstadoResponseObject, error) {
	p, err := s.Acciones.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(p)
	return api.PlanEstado200JSONResponse(x), err
}

// AplicarPlan: la parte de Tonatiuh del simulacro aprobado, menos prender.
func (s *Servidor) AplicarPlan(ctx context.Context, q api.AplicarPlanRequestObject) (api.AplicarPlanResponseObject, error) {
	if err := s.soloAcciones(q.Params.Switch); err != nil {
		return nil, err
	}
	x, err := s.correr(ctx, acciones.Aplicar, q.Params.XPin, q.Body.Confirmado, func() (acciones.Pedido, error) { return s.pedirAplicar(ctx, q) })
	return api.AplicarPlan202JSONResponse(x), err
}

func (s *Servidor) pedirAplicar(ctx context.Context, q api.AplicarPlanRequestObject) (r acciones.Pedido, err error) {
	p, b := de(ctx), *q.Body
	m, hay := s.simulacros.tomar(b.Huella, s.c.Ahora())
	// solo el simulacro leído en vivo y reciente; se vuelve a calcular con la foto de ahora y esa misma configuración. La huella lleva lo que hay detrás
	if !hay || !m.ahora || m.puerto != q.Puerto || m.plantilla != string(b.Plantilla) || s.c.Ahora().Sub(m.leido) > duraHuella {
		return r, fallo.Conflicto("sin_config", "Para aplicar hace falta el simulacro con la configuración leída ahora").T("error.plan.sin_vivo")
	}
	n, err := s.simular(ctx, q.Puerto, string(b.Plantilla), b.Descripcion, b.Vlan, false, &m, p.ses.Usuario)
	if err != nil {
		return r, err
	}
	if n.huella != b.Huella {
		return r, fallo.Conflicto("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
	}
	if n.corta && !o(b.Confirmado, false) {
		return r, fallo.FaltaConfirmar("El puerto se corta un momento").T("planpuerto.aviso.corta")
	}
	r = acciones.Pedido{Vecino: n.vecino, VecinoS: n.esperaS,
		Plan: acciones.Plan{ID: ids.Nuevo(), Puerto: n.puerto, Plantilla: n.plantilla, Quien: p.ses.Usuario, Copiar: n.copiar, Inverso: n.inverso, Vecino: n.vecino, Inicio: s.c.Ahora().UTC(), Renglones: []acciones.RenglonPlan{}}}
	falta := false
	for _, x := range n.pasos {
		y := acciones.RenglonPlan{Paso: x, Resultado: ordenes.Pendiente}
		switch {
		case x.Estado != plantillas.YaEsta:
			falta = true
			if !x.AMano && x.ID != acciones.Prender {
				r.Cambios = append(r.Cambios, ordenes.CambioPlan{Renglon: x.ID, Accion: x.Accion, Valor: x.Valor, Si: x.Si})
			}
		case !x.AMano: // lo pegado lo dice una configuración de antes de aplicar: falta comprobarlo
			y.Resultado = ordenes.Quedo
		}
		r.Plan.Renglones = append(r.Plan.Renglones, y)
	}
	if !falta {
		return r, fallo.Conflicto("nada", "No hay nada que aplicar: ya está todo").T("error.plan.nada")
	}
	return r, nil
}

func (s *Servidor) correr(ctx context.Context, parte, pin string, confirmado *bool, decidir func() (acciones.Pedido, error)) (api.PlanEstado, error) {
	p := de(ctx)
	g, err := s.Acciones.CorrerPlan(ctx, parte, pin, p.ses.Usuario, p.ip, o(confirmado, false), decidir)
	if err != nil {
		return api.PlanEstado{}, err
	}
	return s.Plan(g)
}

// PrenderPlan: el último paso.
func (s *Servidor) PrenderPlan(ctx context.Context, q api.PrenderPlanRequestObject) (api.PrenderPlanResponseObject, error) {
	x, err := s.correr(ctx, acciones.Prender, q.Params.XPin, q.Body.Confirmado, func() (r acciones.Pedido, err error) {
		if r.Plan, err = s.Acciones.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.puedePrender(r.Plan, o(q.Body.DeTodosModos, false)); n != nil {
			return r, n
		}
		r.Cambios = []ordenes.CambioPlan{{Renglon: acciones.Prender, Accion: "prender", Si: "apagado"}}
		return r, nil
	})
	return api.PrenderPlan202JSONResponse(x), err
}

// pideEntiendo si regresar eso apaga, mueve energía o cambia de VLAN.
func pideEntiendo(p acciones.Plan, confirmado *bool) error {
	if !o(confirmado, false) && slices.ContainsFunc(p.Renglones, func(r acciones.RenglonPlan) bool { return r.Hizo && r.Accion != "descripcion" }) {
		return fallo.FaltaConfirmar("El puerto se corta un momento").T("planpuerto.aviso.corta")
	}
	return nil
}

// DeshacerPlan: regresa lo de Tonatiuh, de lo último a lo primero, si sigue como el plan lo dejó.
func (s *Servidor) DeshacerPlan(ctx context.Context, q api.DeshacerPlanRequestObject) (api.DeshacerPlanResponseObject, error) {
	x, err := s.correr(ctx, acciones.Deshacer, q.Params.XPin, q.Body.Confirmado, func() (r acciones.Pedido, err error) {
		if r.Plan, err = s.Acciones.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.puedeDeshacer(r.Plan); n != nil {
			return r, n
		}
		if err := pideEntiendo(r.Plan, q.Body.Confirmado); err != nil {
			return r, err
		}
		v, err := s.puertoVivo(r.Plan.Puerto)
		if err != nil {
			return r, err
		}
		vlan := 0
		if v.VLAN != nil {
			vlan = *v.VLAN
		}
		r.Vecino = s.vecino(v, vlan)
		for _, x := range slices.Backward(r.Plan.Renglones) {
			if !x.Hizo {
				continue
			}
			c := ordenes.CambioPlan{Renglon: x.ID, Accion: ordenes.Inversa(x.Accion, x.Si), Si: ordenes.Objetivo(x.Accion, x.Valor)}
			if x.Valor != nil {
				antes := x.Si
				c.Valor = &antes
			}
			switch c.Accion {
			case "vlan":
				r.VecinoS = max(r.VecinoS, plantillas.Todo.Esperas.Vecino)
				if r.Vecino != nil && r.Vecino.Tipo == "mac" && x.Si != "1" { // en otra VLAN no se ven las MAC
					r.Vecino = &ordenes.Vecino{Tipo: "enlace", Nombre: r.Vecino.Nombre}
				}
			case "poe_prender":
				r.VecinoS = max(r.VecinoS, plantillas.Todo.Esperas.ConPoE)
			}
			r.Cambios = append(r.Cambios, c)
		}
		if r.Cambios[0].Accion == "apagar" { // se apaga a propósito: no hay a quién esperar
			r.Vecino = nil
		}
		return r, nil
	})
	if f := fallo.De(err); f != nil && f.Codigo == "cambio" {
		err = fallo.Conflicto("cambio", "El puerto ya cambió después de ese plan: no se regresa solo").T("error.plan.sin_deshacer")
	}
	return api.DeshacerPlan202JSONResponse(x), err
}

// RegresarPlan vuelve a intentar lo que quedó sin regresar: va como se hizo, y el ejecutor mira cada cosa antes de tocarla.
func (s *Servidor) RegresarPlan(ctx context.Context, q api.RegresarPlanRequestObject) (api.RegresarPlanResponseObject, error) {
	x, err := s.correr(ctx, acciones.Regresar, q.Params.XPin, q.Body.Confirmado, func() (r acciones.Pedido, err error) {
		if r.Plan, err = s.Acciones.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := puedeRegresar(r.Plan); n != nil {
			return r, n
		}
		if err := pideEntiendo(r.Plan, q.Body.Confirmado); err != nil {
			return r, err
		}
		for _, x := range r.Plan.Renglones {
			if x.Hizo {
				r.Cambios = append(r.Cambios, ordenes.CambioPlan{Renglon: x.ID, Accion: x.Accion, Valor: x.Valor, Si: x.Si})
			}
		}
		return r, nil
	})
	return api.RegresarPlan202JSONResponse(x), err
}

// DarPorBueno cierra un plan como está.
func (s *Servidor) DarPorBueno(ctx context.Context, q api.DarPorBuenoRequestObject) (api.DarPorBuenoResponseObject, error) {
	p := de(ctx)
	g, err := s.Acciones.Cerrar(ctx, q.Plan, q.Params.XPin, p.ses.Usuario, p.ip, func(p acciones.Plan) error {
		if n := puedeCerrar(p); n != nil {
			return n
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.DarPorBueno200JSONResponse(x), err
}

// ComprobarPlan le pide al switch su configuración y dice cómo quedó cada renglón.
func (s *Servidor) ComprobarPlan(ctx context.Context, q api.ComprobarPlanRequestObject) (api.ComprobarPlanResponseObject, error) {
	g, err := s.Acciones.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	if n := puedeComprobar(g); n != nil {
		return nil, n
	}
	s.Respaldos.Olvidar("switch") // recién pegado: lo leído hace un minuto no sirve
	c, err := s.Respaldos.Config(ctx, "switch", true, de(ctx).ses.Usuario)
	if err != nil {
		return nil, err
	}
	bloque, generales, hay := c.DePuerto(g.Puerto)
	if !hay {
		return nil, fallo.Conflicto("sin_puerto", "%s no está en esa configuración", g.Puerto).T("error.plan.sin_puerto", "puerto", g.Puerto)
	}
	ahora := s.c.Ahora().UTC()
	g, err = s.Acciones.Comprobado(ctx, g.ID, func(p *acciones.Plan) {
		p.Comprobado = &ahora
		var quedan []plantillas.Paso
		for i := range p.Renglones {
			r := &p.Renglones[i]
			if !r.AMano && p.Fase != ordenes.Hecha { // lo que se deshizo, se deshizo
				continue
			}
			r.Resultado, r.Leido = plantillas.Comprobar(p.Plantilla, r.Paso, plantillas.Config{Bloque: bloque, Generales: generales})
			if r.Cuando = &ahora; r.Resultado == ordenes.Pendiente {
				r.Cuando, r.Leido = nil, nil
			}
			x := r.Paso
			if x.Estado = plantillas.Cambia; r.Resultado == ordenes.Quedo {
				x.Estado = plantillas.YaEsta
			}
			quedan = append(quedan, x)
		}
		p.Copiar, _ = plantillas.Copiar(p.Puerto, quedan)
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.ComprobarPlan200JSONResponse(x), err
}
