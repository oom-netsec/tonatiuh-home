package server

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

const (
	oldSnapshot      = 5 * time.Minute  // más vieja no dice cómo está el puerto
	fingerprintLasts = 15 * time.Minute // lo que se recuerda un simulacro, para aplicar justo eso
	maxFingerprints  = 64
	records          = 2 * time.Minute // lo que tarda en verse en las lecturas lo que un plan escribió
)

// simulacro calculado. El switch tiene la última palabra: el ejecutor vuelve a leer cada cosa antes de escribir.
type dryRun struct {
	port, template, fingerprint, backup string
	now                                 bool
	wasRead                             time.Time
	steps                               []templates.Step
	copy, reverse                       []string
	cuts                                bool
	waitS                               int
	neighbor                            *orders.Neighbor
	when                                time.Time
	config                              // con que se calculó
}

// config de un puerto, con sus renglones tapados para enseñarlos.
type config struct{ blk, globals, cappedCount []string }

func fromConfig(c backups.Raw, port string) (r config) {
	r.blk, r.globals, _ = c.FromPort(port)
	r.cappedCount = c.PortCapped(port)
	return r
}

func (c config) capped(l string) string {
	if i := slices.Index(c.blk, l); i >= 0 && i < len(c.cappedCount) {
		return c.cappedCount[i]
	}
	return "…"
}

// simulacros recientes, por huella.
type dryRuns struct {
	mu sync.Mutex
	m  map[string]dryRun
}

func (l *dryRuns) set(x dryRun) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil || len(l.m) >= maxFingerprints {
		l.m = map[string]dryRun{}
	}
	l.m[x.fingerprint] = x
}

func (l *dryRuns) take(fingerprint string, now time.Time) (dryRun, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, there := l.m[fingerprint]
	return x, there && now.Sub(x.when) < fingerprintLasts
}

func (s *Server) livePort(name string) (reading.Port, error) {
	f := s.LiveHub.Snapshot()
	if f.Switch == nil || s.c.Now().Sub(f.ReadSwitch) > oldSnapshot {
		return reading.Port{}, noData("del switch", "error.sin_datos.switch")
	}
	for _, p := range f.Ports() {
		if p.Port == name {
			return p, nil
		}
	}
	return reading.Port{}, fault.NotFound("Ese puerto no existe").T("error.red.puerto")
}

func forbidden(port string) bool { return slices.Contains(templates.All.Forbidden, port) }

// noSePone dice por qué una plantilla no se puede poner en un puerto; nulo si sí.
func (s *Server) unknownSets(id string, p reading.Port, c config) *fault.Failed {
	if forbidden(p.Port) {
		return fault.Forbidden("puerto", "En este puerto no se aplican plantillas").T("planpuerto.motivo.prohibido")
	}
	if id == "ap" && p.PoE == nil {
		return fault.Forbidden("poe", "Este puerto no da energía").T("accion.no_aplica.sin_poe")
	}
	if id == "pc" && p.Trunk {
		return fault.Forbidden("troncal", "Es troncal: su VLAN de acceso no aplica").T("accion.no_aplica.troncal")
	}
	if l := templates.Unknown(c.blk); l != "" {
		l = strings.TrimSpace(c.capped(l))
		return fault.Forbidden("no_reconozco", "Puerto con configuración que no reconozco: %s", l).T("error.plan.no_reconozco", "renglon", l)
	}
	rule := s.Actions.Protected()[p.Port]
	for _, r := range templates.All.Templates[id].Lines {
		if r.Cuts && (slices.Contains(rule.Blocks, "poe_apagar") || slices.Contains(rule.Blocks, "poe_reiniciar")) { // aunque se pegue a mano: puede cortar lo que se protegió
			return fault.Forbidden("protegido", "El puerto está protegido: %s", rule.Warning).T("planpuerto.motivo.protegido", "aviso", rule.Warning)
		}
		// regresarlo tampoco puede tocar algo protegido
		if slices.Contains(rule.Blocks, r.Via) || slices.Contains(rule.Blocks, orders.Reverse(r.Via, map[string]string{"prender": "apagado"}[r.Via])) {
			return fault.Forbidden("protegido", "El puerto está protegido: %s", rule.Warning).T("planpuerto.motivo.protegido", "aviso", rule.Warning)
		}
	}
	return nil
}

// PlantillasPuerto que se pueden poner, y la última que se puso.
func (s *Server) PortTemplates(ctx context.Context, q api.PortTemplatesRequestObject) (api.PortTemplatesResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if keyName != main {
		return s.templatesWithoutWrite(keyName, q.Port, s.writes(keyName))
	}
	p, err := s.livePort(q.Port)
	if err != nil {
		return nil, err
	}
	r := api.PortTemplates200JSONResponse{Templates: []api.PortTemplate{}}
	c, err := s.Backups.Config(ctx, "switch", false, "")
	if err != nil {
		return nil, err
	}
	cf := fromConfig(c, p.Port)
	for _, id := range templates.IDs {
		fields := []map[string]any{}
		for _, v := range templates.All.Templates[id].Variables {
			if v == "vlan" {
				var today *string
				if p.VLAN != nil {
					today = text(strconv.Itoa(*p.VLAN))
				}
				vlans := append([]int{}, s.LiveHub.Snapshot().Switch.VLANs...)
				fields = append(fields, map[string]any{"id": v, "tipo": "vlan", "hoy": today, "opciones": vlans})
				continue
			}
			d := templates.All.Variables.Description
			fields = append(fields, map[string]any{"id": v, "tipo": "cadena", "hoy": text(p.Description), "maximo": d.Max, "patron": d.Pattern})
		}
		name, tt := templates.TemplateName(id)
		t := texts.Texts{"nombre": tt}
		var reason *string
		if f := s.unknownSets(id, p, cf); f != nil {
			reason, t["motivoNo"] = &f.Message, *f.Text
		}
		x, err := pass[api.PortTemplate](map[string]any{"id": id, "nombre": name, "campos": fields, "motivoNo": reason, "textos": inAPI(t)})
		if err != nil {
			return nil, err
		}
		r.Templates = append(r.Templates, x)
	}
	last, err := s.Actions.PlanOf(ctx, p.Port)
	if err != nil {
		return nil, err
	}
	if last != nil {
		x, err := s.Plan(*last)
		if err != nil {
			return nil, err
		}
		r.Last = &x
	}
	return r, nil
}

// plantillasSinEscritura: las de un switch al que no se escribe (tanda A), con lo que hay hoy y por qué no.
func (s *Server) templatesWithoutWrite(keyName, port string, writes bool) (api.PortTemplatesResponseObject, error) {
	reason, t := "Este switch solo se lee: el ejecutor no lo tiene configurado para escribir", texts.T("accion.motivo_no.sin_escritura")
	if writes {
		reason, t = "En este switch por ahora no hay planes de puerto: solo en el principal", texts.T("error.switch.solo_acciones", "clave", keyName)
	}
	d, _ := s.LiveHub.Snapshot().FromSwitch(keyName)
	if d == nil {
		return nil, noData("del switch", "error.sin_datos.switch")
	}
	i := slices.IndexFunc(d.Ports, func(p reading.Port) bool { return p.Port == port })
	if i < 0 {
		return nil, fault.NotFound("Ese puerto no existe").T("error.red.puerto")
	}
	p := d.Ports[i]
	r := api.PortTemplates200JSONResponse{Templates: []api.PortTemplate{}}
	for _, id := range templates.IDs {
		fields := []map[string]any{}
		for _, v := range templates.All.Templates[id].Variables {
			if v == "vlan" {
				var today *string
				if p.VLAN != nil {
					today = text(strconv.Itoa(*p.VLAN))
				}
				fields = append(fields, map[string]any{"id": v, "tipo": "vlan", "hoy": today, "opciones": append([]int{}, d.VLANs...)})
				continue
			}
			dd := templates.All.Variables.Description
			fields = append(fields, map[string]any{"id": v, "tipo": "cadena", "hoy": text(p.Description), "maximo": dd.Max, "patron": dd.Pattern})
		}
		name, tt := templates.TemplateName(id)
		x, err := pass[api.PortTemplate](map[string]any{"id": id, "nombre": name, "campos": fields, "motivoNo": reason,
			"textos": inAPI(texts.Texts{"nombre": tt, "motivoNo": t})})
		if err != nil {
			return nil, err
		}
		r.Templates = append(r.Templates, x)
	}
	return r, nil
}

func variable(field string) error {
	return fault.Invalid("variable", "Falta «%s» o no es válido", field).T("error.plan.variable", "campo", field)
}

// simular con la configuración del último respaldo, la de ahora (leer) o la misma de otro simulacro (de). Lo demás, siempre con la foto de ahora.
func (s *Server) simulate(ctx context.Context, port, id string, description *string, vlan *int, read bool, de *dryRun, who string) (dryRun, error) {
	m := dryRun{port: port, template: id, now: read, when: s.c.Now()}
	if forbidden(port) {
		return m, fault.Forbidden("puerto", "En %s no se aplican plantillas", port).T("error.plan.puerto", "puerto", port)
	}
	p, err := s.livePort(port)
	if err != nil {
		return m, err
	}
	v := templates.Values{Description: or(description, p.Description), VLAN: templates.All.Variables.VLAN.Default}
	if !templates.ValidDescription(v.Description) {
		return m, variable("descripcion")
	}
	if slices.Contains(templates.All.Templates[id].Variables, "vlan") {
		if p.VLAN != nil {
			v.VLAN = *p.VLAN // sin decir otra, la de hoy
		}
		if v.VLAN = or(vlan, v.VLAN); !slices.Contains(s.LiveHub.Snapshot().Switch.VLANs, v.VLAN) {
			return m, variable("vlan")
		}
	}
	if f := s.unknownSets(id, p, config{}); f != nil {
		return m, f
	}
	if de == nil {
		c, err := s.Backups.Config(ctx, "switch", read, who)
		if err != nil {
			return m, err
		}
		if len(c.Lines) == 0 {
			return m, fault.Conflict("sin_config", "No hay configuración guardada del switch: lee la de ahora").T("error.plan.sin_config")
		}
		if _, _, there := c.FromPort(port); !there {
			return m, fault.Conflict("sin_puerto", "%s no está en esa configuración", port).T("error.plan.sin_puerto", "puerto", port)
		}
		m.backup, m.wasRead, m.config = c.ID, c.Taken, fromConfig(c, port)
		if p, err = s.livePort(port); err != nil { // leer tarda: lo que hay ahora
			return m, err
		}
	} else {
		m.now, m.backup, m.wasRead, m.config = de.now, de.backup, de.wasRead, de.config
	}
	if f := s.unknownSets(id, p, m.config); f != nil {
		return m, f
	}
	m.steps = templates.Simulate(id, v, templates.Config{Block: m.blk, General: m.globals},
		templates.Today{VLANs: s.LiveHub.Snapshot().Switch.VLANs, Description: p.Description, VLAN: p.VLAN, Off: p.State == "apagado", PoE: p.PoE != nil, PoEOff: p.PoE != nil && p.PoE.State == "apagado"})
	m.copy, m.reverse = templates.Copy(port, m.steps)
	m.neighbor = s.neighbor(p, v.VLAN)
	for _, x := range m.steps {
		if x.State == templates.AlreadyIs || x.ID == "prender" {
			continue
		}
		if m.neighbor == nil || (x.Manual || x.Action == "descripcion") && !x.Cuts {
			continue
		}
		m.cuts = true
		m.waitS = max(m.waitS, templates.All.Waits.Neighbor)
		if x.Cuts {
			m.waitS = templates.All.Waits.WithPoE
		}
	}
	m.fingerprint = templates.Fingerprint(port, id, m.steps, m.neighbor, m.cuts, m.waitS)
	return m, nil
}

// vecino: lo que hay detrás y cómo reconocerlo. Nulo si no hay enlace. Las MAC solo se ven en la VLAN 1.
func (s *Server) neighbor(p reading.Port, vlan int) *orders.Neighbor {
	if p.State != "arriba" {
		return nil
	}
	if p.Neighbor != nil && p.Neighbor.Name != "" {
		return &orders.Neighbor{Type: "cdp", Name: p.Neighbor.Name}
	}
	if vlan == 1 && len(p.MACs) > 0 {
		inv := s.Inventory.Snapshot()
		mac := p.MACs[0].MAC
		for _, m := range p.MACs {
			if inv.FromMAC(m.MAC) != nil {
				mac = m.MAC
				break
			}
		}
		return &orders.Neighbor{Type: "mac", Name: or(text(inv.Name(mac)), mac), MAC: mac}
	}
	return &orders.Neighbor{Type: "enlace", Name: or(text(p.Description), p.Port)}
}

func apiNeighbor(v *orders.Neighbor) map[string]any {
	if v == nil {
		return nil
	}
	return map[string]any{"tipo": v.Type, "nombre": v.Name}
}

func (s *Server) noticesOf(m dryRun) (l []string, tt texts.Texts) {
	tt = texts.Texts{}
	set := func(t string, x texts.Text) { tt["avisos."+strconv.Itoa(len(l))] = x; l = append(l, t) }
	if n := int(s.c.Now().Sub(m.wasRead) / (24 * time.Hour)); !m.now && n >= 1 {
		t := fmt.Sprintf("La configuración es de hace %d días: puede no ser la de ahora", n)
		if n == 1 {
			t = "La configuración es de hace 1 día: puede no ser la de ahora"
		}
		set(t, texts.T("planpuerto.aviso.vieja", "n", n))
	}
	changes := func(f func(templates.Step) bool) bool {
		return slices.ContainsFunc(m.steps, func(p templates.Step) bool { return p.State != templates.AlreadyIs && f(p) })
	}
	if m.neighbor == nil {
		set("No hay nada conectado: solo se comprueba lo escrito", texts.T("planpuerto.aviso.sin_vecino"))
	} else if m.cuts {
		set(fmt.Sprintf("Ahí está %s: se espera hasta %d s a que vuelva; si no, se regresa todo", m.neighbor.Name, m.waitS), texts.T("planpuerto.aviso.vecino", "vecino", m.neighbor.Name, "n", m.waitS))
		set("El puerto se corta un momento", texts.T("planpuerto.aviso.corta"))
		if changes(func(p templates.Step) bool { return p.Cuts }) {
			set("Puede cortarle la energía a lo que está conectado: en este switch no se sabe", texts.T("planpuerto.aviso.energia"))
		}
	}
	if changes(func(p templates.Step) bool { return p.Manual && p.Doubt }) {
		set("Algún comando es de memoria: míralo con «?» antes de pegarlo", texts.T("planpuerto.aviso.comprobar"))
	}
	if changes(func(p templates.Step) bool { return p.ID == "prender" }) {
		set("Prender es aparte, después de comprobar lo pegado", texts.T("planpuerto.aviso.prender_aparte"))
	}
	set("No se guarda en el switch: guardar es aparte", texts.T("planpuerto.aviso.sin_guardar"))
	return l, tt
}

// Simulacro no cambia nada.
func (s *Server) DryRun(ctx context.Context, q api.DryRunRequestObject) (api.DryRunResponseObject, error) {
	if err := s.actionsOnly(q.Params.Switch); err != nil {
		return nil, err
	}
	p := de(ctx)
	read := or(q.Params.Read, false)
	if read && p.ses.Role != sessions.Admin { // escribe en el switch (la copia) y abre TFTP
		return nil, fault.Forbidden("sin_permiso", "Pedirle la configuración al equipo es solo del administrador; compara respaldos guardados").T("error.respaldo.solo_admin")
	}
	if read {
		s.Backups.Forget("switch") // lo que se va a aplicar se decide con lo de ahora, no con lo de hace un momento
	}
	m, err := s.simulate(ctx, q.Port, string(q.Params.Template), q.Params.Description, q.Params.Vlan, read, nil, p.ses.User)
	if err != nil {
		return nil, err
	}
	var fingerprint *string // con un respaldo se mira; aplicar pide lo leído ahora
	if m.now {
		s.dryRuns.set(m)
		fingerprint = &m.fingerprint
	}
	rs := []map[string]any{}
	for _, x := range m.steps {
		r := line(x)
		r["estado"] = x.State
		t := r["textos"].(texts.Texts)
		reason, tm := templates.Said(x.Reason)
		if reason != "" {
			t["motivo"] = tm
		}
		r["motivo"], r["textos"] = text(reason), inAPI(t)
		rs = append(rs, r)
	}
	av, tt := s.noticesOf(m)
	origin := "respaldo"
	if m.now {
		origin = "ahora"
	}
	return pass[api.DryRun200JSONResponse](map[string]any{"puerto": m.port, "plantilla": m.template, "huella": fingerprint, "origen": origin, "respaldo": text(m.backup), "leido": notZero(m.wasRead), "renglones": rs,
		"copiar": m.copy, "inverso": m.reverse, "corta": m.cuts, "esperaS": m.waitS, "vecino": apiNeighbor(m.neighbor), "avisos": av, "textos": inAPI(tt)})
}

func line(x templates.Step) map[string]any {
	what, t := templates.Name(x.ID)
	ago := "tonatiuh"
	if x.Manual {
		ago = "a_mano"
	}
	return map[string]any{"id": x.ID, "hace": ago, "que": what, "comando": x.Command, "antes": x.Before, "despues": x.Command, "textos": texts.Texts{"que": t}}
}

// ── planes ──────────────────────────────────────────────────────────────────

func runs() *fault.Failed {
	return fault.Conflict("no_se_puede", "El plan todavía corre").T("planpuerto.motivo.corre")
}

func undone() *fault.Failed {
	return fault.Conflict("no_se_puede", "El plan se deshizo").T("planpuerto.motivo.deshecho")
}

func noResolve() *fault.Failed {
	return fault.Conflict("no_se_puede", "Primero hay que regresarlo o darlo por bueno").T("planpuerto.motivo.sin_resolver")
}

func closed() *fault.Failed {
	return fault.Conflict("no_se_puede", "Ya se dio por bueno").T("planpuerto.motivo.cerrado")
}

func afterChange() *fault.Failed {
	return fault.Conflict("cambio", "El puerto cambió después").T("planpuerto.motivo.cambio")
}

// puedeComprobar, puedePrender y puedeDeshacer: nulo si sí.
func canCheck(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case !slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Manual }):
		return fault.Conflict("no_se_puede", "No hay nada que comprobar").T("planpuerto.motivo.nada_pegado")
	}
	return nil
}

// puedeRegresar lo que quedó sin regresar, o sin saberse.
func canRevert(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case p.Phase != orders.Failed && p.Phase != orders.Review || !did(p):
		return fault.Conflict("no_se_puede", "No quedó nada por regresar").T("planpuerto.motivo.nada_que_regresar")
	}
	return nil
}

func canClose(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case p.Phase == orders.Undone:
		return undone()
	}
	return nil
}

func did(p actions.Plan) bool {
	return slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Did })
}

func fromOn(p actions.Plan) *actions.PlanLine {
	for i := range p.Lines {
		if p.Lines[i].ID == actions.On {
			return &p.Lines[i]
		}
	}
	return nil
}

func (s *Server) canOn(p actions.Plan, anyway bool) *fault.Failed {
	r := fromOn(p)
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case r == nil || r.Result == orders.Remained:
		return fault.Conflict("no_se_puede", "El puerto ya está prendido").T("planpuerto.motivo.ya_prendido")
	case p.Closed != nil:
		return closed()
	case p.Phase == orders.Undone:
		return undone()
	case p.Phase != orders.Done:
		return noResolve()
	case !anyway && p.PasteMissing(s.c.Now()):
		return fault.Conflict("falta_comprobar", "Falta comprobar lo que se pega, o prender de todos modos").T("error.plan.falta_comprobar")
	}
	return nil
}

func (s *Server) canUndo(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Phase == orders.Undone:
		return undone()
	case p.Closed != nil:
		return closed()
	case p.Phase != orders.Done:
		return noResolve()
	case !did(p):
		return fault.Conflict("no_se_puede", "Tonatiuh no cambió nada que regresar").T("planpuerto.motivo.nada_hecho")
	}
	f := s.LiveHub.Snapshot()
	if p.End == nil || f.ReadSwitch.Sub(*p.End) < records {
		return nil // todavía no se ve en las lecturas: el ejecutor lo mira al escribir
	}
	for _, x := range f.Ports() {
		if x.Port != p.Port {
			continue
		}
		for _, r := range p.Lines {
			if !r.Did {
				continue
			}
			equal := true
			switch r.Action {
			case "descripcion":
				equal = x.Description == *r.Value
			case "vlan":
				equal = x.VLAN != nil && strconv.Itoa(*x.VLAN) == *r.Value
			case "poe_apagar":
				equal = x.PoE != nil && x.PoE.State == "apagado"
			case "prender":
				equal = x.State != "apagado"
			}
			if !equal {
				return afterChange()
			}
		}
	}
	return nil
}

// Plan en la forma del contrato.
func (s *Server) Plan(p actions.Plan) (api.PlanState, error) {
	rs := []map[string]any{}
	for _, x := range p.Lines {
		r := line(x.Step)
		r["resultado"], r["leido"], r["cuando"], r["textos"] = x.Result, x.Read, x.When, inAPI(r["textos"].(texts.Texts))
		rs = append(rs, r)
	}
	can, not := []string{}, []map[string]any{}
	view := func(what string, n *fault.Failed) {
		if n == nil {
			can = append(can, what)
		} else {
			not = append(not, map[string]any{"que": what, "motivo": n.Message, "textos": inAPI(texts.Texts{"motivo": *n.Text})})
		}
	}
	view("comprobar", canCheck(p))
	if fromOn(p) != nil { // la de AP no prende
		view("prender", s.canOn(p, false))
	}
	view("deshacer", s.canUndo(p))
	view("regresar", canRevert(p))
	view("darPorBueno", canClose(p))
	m := map[string]any{"id": p.ID, "puerto": p.Port, "plantilla": p.Template, "fase": p.Phase, "renglones": rs, "copiar": p.Copy, "inverso": p.Reverse, "vecino": apiNeighbor(p.Neighbor), "detalle": p.Detail,
		"inicio": p.Start, "fin": p.End, "puede": can, "noPuede": not, "quien": text(p.Who)}
	if t := inAPI(p.Texts); t != nil {
		m["textos"] = t
	}
	if p.Closed != nil {
		m["cerrado"] = p.Closed
	}
	if p.LastsS > 0 {
		m["duraS"] = p.LastsS
	}
	if p.Phase == orders.InProgress {
		m["paso"], m["renglon"] = text(p.Step), text(p.Line)
	}
	return pass[api.PlanState](m)
}

// PlanPared: en qué va y cómo acabó, no lo que se escribe en un puerto.
func WallPlan(p api.PlanState) api.PlanState {
	p.Lines, p.Copy, p.Reverse, p.Neighbor, p.Detail, p.Texts = []api.PlanLine{}, []string{}, []string{}, nil, "", nil
	return p
}

func (s *Server) PlanState(ctx context.Context, q api.PlanStateRequestObject) (api.PlanStateResponseObject, error) {
	p, err := s.Actions.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(p)
	return api.PlanState200JSONResponse(x), err
}

// AplicarPlan: la parte de Tonatiuh del simulacro aprobado, menos prender.
func (s *Server) ApplyPlan(ctx context.Context, q api.ApplyPlanRequestObject) (api.ApplyPlanResponseObject, error) {
	if err := s.actionsOnly(q.Params.Switch); err != nil {
		return nil, err
	}
	x, err := s.run(ctx, actions.Apply, q.Params.XPin, q.Body.Confirmed, func() (actions.Request, error) { return s.requestApply(ctx, q) })
	return api.ApplyPlan202JSONResponse(x), err
}

func (s *Server) requestApply(ctx context.Context, q api.ApplyPlanRequestObject) (r actions.Request, err error) {
	p, b := de(ctx), *q.Body
	m, there := s.dryRuns.take(b.Fingerprint, s.c.Now())
	// solo el simulacro leído en vivo y reciente; se vuelve a calcular con la foto de ahora y esa misma configuración. La huella lleva lo que hay detrás
	if !there || !m.now || m.port != q.Port || m.template != string(b.Template) || s.c.Now().Sub(m.wasRead) > fingerprintLasts {
		return r, fault.Conflict("sin_config", "Para aplicar hace falta el simulacro con la configuración leída ahora").T("error.plan.sin_vivo")
	}
	n, err := s.simulate(ctx, q.Port, string(b.Template), b.Description, b.Vlan, false, &m, p.ses.User)
	if err != nil {
		return r, err
	}
	if n.fingerprint != b.Fingerprint {
		return r, fault.Conflict("cambio", "El puerto ya no está como en el simulacro: vuelve a hacerlo").T("error.plan.cambio")
	}
	if n.cuts && !or(b.Confirmed, false) {
		return r, fault.ConfirmMissing("El puerto se corta un momento").T("planpuerto.aviso.corta")
	}
	r = actions.Request{Neighbor: n.neighbor, NeighborS: n.waitS,
		Plan: actions.Plan{ID: ids.New(), Port: n.port, Template: n.template, Who: p.ses.User, Copy: n.copy, Reverse: n.reverse, Neighbor: n.neighbor, Start: s.c.Now().UTC(), Lines: []actions.PlanLine{}}}
	missing := false
	for _, x := range n.steps {
		and := actions.PlanLine{Step: x, Result: orders.Pending}
		switch {
		case x.State != templates.AlreadyIs:
			missing = true
			if !x.Manual && x.ID != actions.On {
				r.Changes = append(r.Changes, orders.PlanChange{Line: x.ID, Action: x.Action, Value: x.Value, Yes: x.Yes})
			}
		case !x.Manual: // lo pegado lo dice una configuración de antes de aplicar: falta comprobarlo
			and.Result = orders.Remained
		}
		r.Plan.Lines = append(r.Plan.Lines, and)
	}
	if !missing {
		return r, fault.Conflict("nada", "No hay nada que aplicar: ya está todo").T("error.plan.nada")
	}
	return r, nil
}

func (s *Server) run(ctx context.Context, part, pin string, confirmed *bool, decide func() (actions.Request, error)) (api.PlanState, error) {
	p := de(ctx)
	g, err := s.Actions.RunPlan(ctx, part, pin, p.ses.User, p.ip, or(confirmed, false), decide)
	if err != nil {
		return api.PlanState{}, err
	}
	return s.Plan(g)
}

// PrenderPlan: el último paso.
func (s *Server) EnablePlanPort(ctx context.Context, q api.EnablePlanPortRequestObject) (api.EnablePlanPortResponseObject, error) {
	x, err := s.run(ctx, actions.On, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.canOn(r.Plan, or(q.Body.Anyway, false)); n != nil {
			return r, n
		}
		r.Changes = []orders.PlanChange{{Line: actions.On, Action: "prender", Yes: "apagado"}}
		return r, nil
	})
	return api.EnablePlanPort202JSONResponse(x), err
}

// pideEntiendo si regresar eso apaga, mueve energía o cambia de VLAN.
func understoodAsks(p actions.Plan, confirmed *bool) error {
	if !or(confirmed, false) && slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Did && r.Action != "descripcion" }) {
		return fault.ConfirmMissing("El puerto se corta un momento").T("planpuerto.aviso.corta")
	}
	return nil
}

// DeshacerPlan: regresa lo de Tonatiuh, de lo último a lo primero, si sigue como el plan lo dejó.
func (s *Server) UndoPlan(ctx context.Context, q api.UndoPlanRequestObject) (api.UndoPlanResponseObject, error) {
	x, err := s.run(ctx, actions.Undo, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.canUndo(r.Plan); n != nil {
			return r, n
		}
		if err := understoodAsks(r.Plan, q.Body.Confirmed); err != nil {
			return r, err
		}
		v, err := s.livePort(r.Plan.Port)
		if err != nil {
			return r, err
		}
		vlan := 0
		if v.VLAN != nil {
			vlan = *v.VLAN
		}
		r.Neighbor = s.neighbor(v, vlan)
		for _, x := range slices.Backward(r.Plan.Lines) {
			if !x.Did {
				continue
			}
			c := orders.PlanChange{Line: x.ID, Action: orders.Reverse(x.Action, x.Yes), Yes: orders.Target(x.Action, x.Value)}
			if x.Value != nil {
				before := x.Yes
				c.Value = &before
			}
			switch c.Action {
			case "vlan":
				r.NeighborS = max(r.NeighborS, templates.All.Waits.Neighbor)
				if r.Neighbor != nil && r.Neighbor.Type == "mac" && x.Yes != "1" { // en otra VLAN no se ven las MAC
					r.Neighbor = &orders.Neighbor{Type: "enlace", Name: r.Neighbor.Name}
				}
			case "poe_prender":
				r.NeighborS = max(r.NeighborS, templates.All.Waits.WithPoE)
			}
			r.Changes = append(r.Changes, c)
		}
		if r.Changes[0].Action == "apagar" { // se apaga a propósito: no hay a quién esperar
			r.Neighbor = nil
		}
		return r, nil
	})
	if f := fault.De(err); f != nil && f.Code == "cambio" {
		err = fault.Conflict("cambio", "El puerto ya cambió después de ese plan: no se regresa solo").T("error.plan.sin_deshacer")
	}
	return api.UndoPlan202JSONResponse(x), err
}

// RegresarPlan vuelve a intentar lo que quedó sin regresar: va como se hizo, y el ejecutor mira cada cosa antes de tocarla.
func (s *Server) RevertPlan(ctx context.Context, q api.RevertPlanRequestObject) (api.RevertPlanResponseObject, error) {
	x, err := s.run(ctx, actions.Revert, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := canRevert(r.Plan); n != nil {
			return r, n
		}
		if err := understoodAsks(r.Plan, q.Body.Confirmed); err != nil {
			return r, err
		}
		for _, x := range r.Plan.Lines {
			if x.Did {
				r.Changes = append(r.Changes, orders.PlanChange{Line: x.ID, Action: x.Action, Value: x.Value, Yes: x.Yes})
			}
		}
		return r, nil
	})
	return api.RevertPlan202JSONResponse(x), err
}

// DarPorBueno cierra un plan como está.
func (s *Server) AcceptPlan(ctx context.Context, q api.AcceptPlanRequestObject) (api.AcceptPlanResponseObject, error) {
	p := de(ctx)
	g, err := s.Actions.Close(ctx, q.Plan, q.Params.XPin, p.ses.User, p.ip, func(p actions.Plan) error {
		if n := canClose(p); n != nil {
			return n
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.AcceptPlan200JSONResponse(x), err
}

// ComprobarPlan le pide al switch su configuración y dice cómo quedó cada renglón.
func (s *Server) CheckPlan(ctx context.Context, q api.CheckPlanRequestObject) (api.CheckPlanResponseObject, error) {
	g, err := s.Actions.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	if n := canCheck(g); n != nil {
		return nil, n
	}
	s.Backups.Forget("switch") // recién pegado: lo leído hace un minuto no sirve
	c, err := s.Backups.Config(ctx, "switch", true, de(ctx).ses.User)
	if err != nil {
		return nil, err
	}
	blk, globals, there := c.FromPort(g.Port)
	if !there {
		return nil, fault.Conflict("sin_puerto", "%s no está en esa configuración", g.Port).T("error.plan.sin_puerto", "puerto", g.Port)
	}
	now := s.c.Now().UTC()
	g, err = s.Actions.Checked(ctx, g.ID, func(p *actions.Plan) {
		p.Checked = &now
		var remain []templates.Step
		for i := range p.Lines {
			r := &p.Lines[i]
			if !r.Manual && p.Phase != orders.Done { // lo que se deshizo, se deshizo
				continue
			}
			r.Result, r.Read = templates.Check(p.Template, r.Step, templates.Config{Block: blk, General: globals})
			if r.When = &now; r.Result == orders.Pending {
				r.When, r.Read = nil, nil
			}
			x := r.Step
			if x.State = templates.Changes; r.Result == orders.Remained {
				x.State = templates.AlreadyIs
			}
			remain = append(remain, x)
		}
		p.Copy, _ = templates.Copy(p.Port, remain)
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.CheckPlan200JSONResponse(x), err
}
