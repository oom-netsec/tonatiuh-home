package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
)

const head = "version 15.2\nhostname SW\n"

// conPuertos: Gi0/5 con AP, Gi0/9 de PC apagado y Gi0/8 con algo en la VLAN 1.
func (b *bench) withPorts(off bool) (config *string) {
	b.t.Helper()
	c := head + "interface GigabitEthernet0/5\n description AP\ninterface GigabitEthernet0/8\n description TV\ninterface GigabitEthernet0/9\n description libre\n shutdown\n!\nend\n"
	source := map[string]backups.Source{"switch": func(context.Context) ([]byte, error) { return []byte(c), nil }}
	b.s.Backups = backups.New(b.t.TempDir(), b.op, b.bit, b.now, slog.New(slog.DiscardHandler), source, source)
	b.live("libre", 1, off, 0)
	return &c
}

func (b *bench) live(description string, vlan int, off bool, ago time.Duration) {
	b.t.Helper()
	one := 1
	est := map[bool]string{true: "apagado", false: "arriba"}[off]
	d := reading.SwitchData{VLANs: []int{1, 10}, ARP: map[string]string{}, Ports: []reading.Port{
		{Port: "Gi0/11", N: 11, State: "arriba", VLAN: &one, MACs: []reading.MACPort{}},
		{Port: "Gi0/5", N: 5, Description: "AP", State: "arriba", VLAN: &one, PoE: &reading.PoE{State: "entregando"}, Neighbor: &reading.CDPNeighbor{Name: "NORTE"}, MACs: []reading.MACPort{}},
		{Port: "Gi0/8", N: 8, Description: "TV", State: "arriba", VLAN: &one, MACs: []reading.MACPort{{MAC: mac(60)}}},
		{Port: "Gi0/9", N: 9, Description: description, State: est, VLAN: &vlan, PoE: &reading.PoE{State: "buscando"}, MACs: []reading.MACPort{}},
		{Port: "Gi0/10", N: 10, Description: "troncal", State: "arriba", Trunk: true, MACs: []reading.MACPort{}}}}
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) passes(d time.Duration) { b.mu.Lock(); b.skew += d; b.mu.Unlock() }

func (b *bench) backup() {
	b.t.Helper()
	b.good(req{method: "POST", rpath: "/api/v1/respaldos/switch", role: "admin"}, nil)
}

func (b *bench) dryRun(port, q string) (r api.DryRun) {
	b.t.Helper()
	b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/" + strings.ReplaceAll(port, "/", "%2F") + "/simulacro?" + q, role: "admin"}, &r)
	return r
}

func allRemains(p orders.Plan, e *orders.PlanState) {
	e.Phase, e.Detail, e.Texts, e.Step = orders.Done, "quedó como el simulacro", texts.Texts{"detalle": texts.T("planestado.hecha")}, ""
	for _, c := range p.Changes {
		v := orders.Target(c.Action, c.Value)
		e.Done = append(e.Done, orders.PlanDone{Line: c.Line, Action: c.Action, Before: c.Yes, Want: v, State: orders.Remained, When: time.Now()})
		e.Writes = append(e.Writes, orders.PlanWrite{Action: c.Action, Before: c.Yes, After: v, OK: true, When: time.Now()})
	}
}

func (b *bench) withPIN(method, rpath string, body any) req {
	return req{method: method, rpath: "/api/v1" + rpath, role: "admin", body: body, cab: map[string]string{"X-Pin": pin}}
}

// hasta que el plan termine.
func (b *bench) plan(id string) (p api.PlanState) {
	b.t.Helper()
	for range 100 {
		b.good(req{method: "GET", rpath: "/api/v1/red/planes/" + id, role: "lector"}, &p)
		if p.Phase != "en_curso" {
			return p
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.t.Fatal("no termina")
	return p
}

func results(p api.PlanState) string {
	var l []string
	for _, r := range p.Lines {
		l = append(l, r.Id+"="+string(r.Result))
	}
	return strings.Join(l, " ")
}

func TestTemplatesPort(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	de := func(port string) string {
		var r api.PortTemplates200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/" + strings.ReplaceAll(port, "/", "%2F") + "/plantillas", role: "lector"}, &r)
		var l []string
		for _, p := range r.Templates {
			l = append(l, string(p.Id)+":"+or(p.WhyNot, "sí"))
		}
		return strings.Join(l, " | ")
	}
	for port, want := range map[string]string{
		"Gi0/11": "ap:En este puerto no se aplican plantillas | pc:En este puerto no se aplican plantillas",
		"Gi0/8":  "ap:Este puerto no da energía | pc:sí",
		"Gi0/9":  "ap:sí | pc:sí",
		"Gi0/10": "ap:Este puerto no da energía | pc:Es troncal: su VLAN de acceso no aplica",
	} {
		if x := de(port); x != want {
			t.Error(port, x)
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", role: "pared"}); w.Code != 403 {
		t.Error("la pared", w.Code)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F77/plantillas", role: "admin"}); w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestDryRunOfPort(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	rpath := "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC+Oficina&vlan=10"
	if w := b.ask(req{method: "GET", rpath: rpath, role: "admin"}); w.Code != 409 || code(w) != "sin_config" {
		t.Fatal(w.Code, w.Body)
	}
	if w := b.ask(req{method: "GET", rpath: rpath + "&leer=true", role: "lector"}); w.Code != 403 {
		t.Fatal("un lector le pidió al switch", w.Code)
	}
	b.backup()
	if x := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=false"); x.Fingerprint != nil || x.Origin != "respaldo" || x.Backup == nil {
		t.Fatalf("con un respaldo solo se mira: %+v", x)
	}
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true")
	if m.Fingerprint == nil || m.Origin != "ahora" || m.Cuts || m.Neighbor != nil || len(m.Lines) != 9 || m.Copy[1] != "interface GigabitEthernet0/9" || len(m.Copy) != 8 {
		t.Fatalf("%+v", m)
	}
	if x := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true"); *x.Fingerprint != *m.Fingerprint {
		t.Error("la huella cambia sola")
	}
	if x := b.dryRun("Gi0/9", "plantilla=pc&descripcion=Otra&vlan=10&leer=true"); *x.Fingerprint == *m.Fingerprint {
		t.Error("la huella no ve la descripción")
	}
	*c = strings.Replace(*c, " shutdown", " switchport mode access\n shutdown", 1)
	if x := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true"); x.Origin != "ahora" || x.Backup != nil || len(x.Copy) != 7 || *x.Fingerprint == *m.Fingerprint {
		t.Fatalf("%+v", x)
	}
	// un AP vivo: «power inline static» puede cortarlo, se espera más
	if x := b.dryRun("Gi0/5", "plantilla=ap&descripcion=AP&leer=true"); !x.Cuts || x.WaitS != 300 || x.Neighbor == nil || x.Neighbor.Name != "NORTE" || !slices.Contains(x.Notices, "Puede cortarle la energía a lo que está conectado: en este switch no se sabe") {
		t.Fatalf("%+v", x)
	}
	if x := b.dryRun("Gi0/8", "plantilla=pc&descripcion=TV&vlan=1&leer=true"); x.Cuts || x.Neighbor.Type != "mac" {
		t.Fatalf("%+v", x)
	}
	for q, want := range map[string]int{"Gi0%2F11/simulacro?plantilla=pc": 403, "Gi0%2F13/simulacro?plantilla=ap": 403, "Gi0%2F10/simulacro?plantilla=pc": 403, "Gi0%2F9/simulacro?plantilla=pc&vlan=77": 400, "Gi0%2F9/simulacro?plantilla=pc&descripcion=%C3%B1": 400, "Gi0%2F77/simulacro?plantilla=pc": 404} {
		if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch/puertos/" + q, role: "admin"}); w.Code != want {
			t.Error(q, w.Code, w.Body)
		}
	}
}

func TestPlanInteger(t *testing.T) {
	b := newBench(t)
	b.eg.ends = allRemains
	c := b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true")
	body := map[string]any{"plantilla": "pc", "descripcion": "PC Oficina", "vlan": 10, "huella": *m.Fingerprint}
	rpath := "/red/switch/puertos/Gi0%2F9/plan"

	bad := map[string]any{"plantilla": "pc", "descripcion": "PC Oficina", "vlan": 1, "huella": *m.Fingerprint}
	if w := b.ask(b.withPIN("POST", rpath, bad)); w.Code != 409 || code(w) != "cambio" {
		t.Fatal("otra VLAN que la aprobada", w.Code, w.Body)
	}
	p := b.withPIN("POST", rpath, body)
	p.cab["X-Pin"] = "000000"
	if w := b.ask(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	var e api.PlanState
	b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", role: "admin"}, nil)
	if x, err := b.s.Actions.PlanOf(ctx, "Gi0/9"); err != nil || x != nil {
		t.Fatal("un PIN malo no deja plan", x, err)
	}
	b.good(b.withPIN("POST", rpath, body), &e)
	if e.Phase != "en_curso" || len(b.eg.plan.Changes) != 3 || *b.eg.plan.Changes[1].Value != "10" || b.eg.plan.Changes[1].Yes != "1" || b.eg.plan.Changes[2].Yes != "prendido" {
		t.Fatalf("%+v %+v", e, b.eg.plan)
	}
	q := b.plan(e.Id.String())
	if q.Phase != "hecha" || results(q) != "descripcion=quedo modo=pendiente vlan=quedo negociar=pendiente poe=quedo tormenta=pendiente portfast=pendiente bpduguard=pendiente prender=pendiente" || q.Detail != "listo; falta comprobar lo pegado y prender" || !slices.Equal(q.Can, []api.PlanStateCan{"comprobar", "deshacer", "darPorBueno"}) {
		t.Fatalf("%+v %s", q, results(q))
	}
	if w := b.ask(b.withPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{})); w.Code != 409 {
		t.Fatal("prendió sin comprobar", w.Code)
	}
	// pega todo menos uno
	pasted := " description PC Oficina\n switchport mode access\n switchport access vlan 10\n switchport nonegotiate\n power inline never\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n"
	before := *c
	*c = strings.Replace(before, " description libre\n", pasted, 1)
	check := req{method: "POST", rpath: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", role: "admin"}
	b.good(check, &q)
	if results(q) != "descripcion=quedo modo=quedo vlan=quedo negociar=quedo poe=quedo tormenta=quedo portfast=quedo bpduguard=falta prender=pendiente" || !slices.Equal(q.Copy, []string{"configure terminal", "interface GigabitEthernet0/9", "spanning-tree bpduguard enable", "end"}) || slices.Contains(q.Can, "prender") {
		t.Fatalf("%+v %s", q, results(q))
	}
	*c = strings.Replace(before, " description libre\n", pasted+" spanning-tree bpduguard enable\n", 1) // enseguida: no sirve lo leído hace un momento
	b.good(check, &q)
	if !slices.Contains(q.Can, "prender") || len(q.Copy) != 0 {
		t.Fatalf("%+v %s", q, results(q))
	}
	b.good(b.withPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{}), nil)
	if q = b.plan(e.Id.String()); q.Detail != "quedó como el simulacro" || !strings.HasSuffix(results(q), "prender=quedo") || b.eg.plan.Changes[0].Action != "prender" || b.eg.plan.Neighbor != nil {
		t.Fatalf("%+v %s", q, results(q))
	}
	if yes, err := b.s.Actions.NoSave(ctx); err != nil || !yes {
		t.Error("lo escrito cuenta como sin guardar", err)
	}
	// deshacer: de lo último a lo primero
	b.live("PC Oficina", 10, false, 0)
	b.good(b.withPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true}), nil)
	q = b.plan(e.Id.String())
	if !q.Start.After(e.Start) {
		t.Error("el inicio es el de la primera corrida", e.Start, q.Start)
	}
	var l []string
	for _, x := range b.eg.plan.Changes {
		l = append(l, x.Action+" "+or(x.Value, "-")+" si "+x.Yes)
	}
	if q.Phase != "deshecha" || strings.Join(l, ", ") != "apagar - si prendido, poe_prender - si apagado, vlan 1 si 10, descripcion libre si PC Oficina" || len(q.Can) != 1 {
		t.Fatalf("%+v %v", q, l)
	}
	// todo quedó en la bitácora
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "admin"}, &bit)
	account := map[string]int{}
	for _, a := range bit.Data {
		account[fmt.Sprint(a.What, a.Ok)]++
	}
	if account["plan: aplicartrue"] != 2 || account["plan: aplicarfalse"] != 1 || account["accion: vlantrue"] != 2 || account["plan: prendertrue"] != 2 || account["plan: deshacertrue"] != 2 {
		t.Error(account)
	}
}

func TestPlanThatUndid(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	b.eg.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		e.Phase, e.Detail, e.Texts, e.Raw = orders.Undone, "PC no volvió en 120 s: se regresó todo", texts.Texts{"detalle": texts.T("planestado.deshecha.vecino", "vecino", "PC", "n", 120)}, "crudo 192.0.2.1"
		for i := range e.Done {
			e.Done[i].State = orders.Returned
		}
	}
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	body := map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint}
	if w := b.ask(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", body)); w.Code != 428 {
		t.Fatal("corta y no pidió «Entiendo»", w.Code)
	}
	body["confirmado"] = true
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", body), &e)
	q := b.plan(e.Id.String())
	if q.Phase != "deshecha" || !strings.HasPrefix(results(q), "descripcion=se_deshizo") || slices.Contains(q.Can, "deshacer") {
		t.Fatalf("%+v", q)
	}
	w := b.ask(req{method: "GET", rpath: "/api/v1/red/planes/" + e.Id.String(), role: "lector"})
	if strings.Contains(w.Body.String(), "crudo") {
		t.Error("salió lo crudo")
	}
	// Audit 0.3 N2: the bitácora gives the wall and the reader only the clean part; what the device said is for the admin.
	b.s.Actions.Wait()
	if s := b.ask(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "admin"}).Body.String(); !strings.Contains(s, "crudo 192.0.2.1") {
		t.Errorf("the admin sees it all: %.500s", s)
	}
	for _, role := range []string{"lector", "pared"} {
		if s := b.ask(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: role}).Body.String(); strings.Contains(s, "crudo 192.0.2.1") || !strings.Contains(s, "PC no volvió en 120 s") {
			t.Errorf("%s: %.800s", role, s)
		}
	}
}

// Si no se pudo regresar: se dice por renglón lo que se sabe, con motivos honestos, y se puede insistir.
func TestPlanWithoutRevertRetries(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	b.eg.ends = func(p orders.Plan, e *orders.PlanState) {
		allRemains(p, e)
		if p.Part == orders.RevertPart {
			e.Phase = orders.Undone
			for i := range e.Done {
				e.Done[i].State = orders.Returned
			}
			return
		}
		e.Phase, e.Detail, e.Texts = orders.Failed, "«VLAN» no se pudo regresar: mira el puerto", texts.Texts{"detalle": texts.T("planestado.fallo", "accion", "vlan")}
		e.Done[0].State, e.Done[1].State, e.Done[2].State = orders.Returned, orders.UnknownKnows, orders.NotApplied
	}
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint}), &e)
	q := b.plan(e.Id.String())
	if q.Phase != "fallo" || !strings.Contains(results(q), "descripcion=se_deshizo") || !strings.Contains(results(q), "vlan=no_se_sabe") || !strings.Contains(results(q), "poe=no_quedo") || !slices.Contains(q.Can, "regresar") {
		t.Fatalf("%+v %s", q, results(q))
	}
	for _, n := range q.Cannot {
		if n.What == "prender" && n.Reason != "Primero hay que regresarlo o darlo por bueno" {
			t.Error(n)
		}
	}
	rpath := "/red/planes/" + e.Id.String() + "/regresar"
	if w := b.ask(b.withPIN("POST", rpath, map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
	b.good(b.withPIN("POST", rpath, map[string]any{"confirmado": true}), nil)
	q = b.plan(e.Id.String())
	if l := b.eg.plan.Changes; b.eg.plan.Part != orders.RevertPart || len(l) != 1 || l[0].Action != "vlan" || l[0].Yes != "1" || *l[0].Value != "10" {
		t.Fatalf("%+v", b.eg.plan)
	}
	if q.Phase != "deshecha" || !strings.Contains(results(q), "vlan=se_deshizo") || slices.Contains(q.Can, "deshacer") {
		t.Fatalf("%+v %s", q, results(q))
	}
}

// Mientras corre: la portada lo trae, y a la pared sin lo que se escribe.
func TestPlanInCover(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=SECRETA&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "SECRETA", "huella": *m.Fingerprint}), &e)
	view := func(role string) (api.Summary, string) {
		w := b.ask(req{method: "GET", rpath: "/api/v1/casa", role: role})
		var r api.Summary
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, _ := view("lector"); r.Plan == nil || len(r.Plan.Lines) != 9 || r.Action != nil {
		t.Fatalf("%+v", r.Plan)
	}
	if r, c := view("pared"); r.Plan == nil || len(r.Plan.Lines) != 0 || strings.Contains(c, "SECRETA") {
		t.Fatalf("%+v", r.Plan)
	}
	if w := b.ask(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "SECRETA", "huella": *m.Fingerprint})); w.Code != 409 || code(w) != "ocupado" {
		t.Error(w.Code, w.Body)
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", role: "admin"}); w.Code != 409 {
		t.Error(w.Code)
	}
	b.eg.mu.Lock()
	b.eg.ends = allRemains
	b.eg.mu.Unlock()
	b.plan(e.Id.String())
	b.s.Actions.Wait()
	if r, _ := view("lector"); r.Plan != nil {
		t.Error("sigue en la portada")
	}
}

// Todo para pegar: no hay qué mandar, pero el PIN se pide y el plan se puede comprobar.
func TestPlanOnlyForPaste(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	m := b.dryRun("Gi0/5", "plantilla=ap&descripcion=AP&leer=true")
	p := b.withPIN("POST", "/red/switch/puertos/Gi0%2F5/plan", map[string]any{"plantilla": "ap", "descripcion": "AP", "huella": *m.Fingerprint, "confirmado": true})
	p.cab["X-Pin"] = "000000"
	if w := b.ask(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	p.cab["X-Pin"] = pin
	var e api.PlanState
	b.good(p, &e)
	if e.Phase != "hecha" || b.eg.plan.ID != "" || !slices.Equal(e.Can, []api.PlanStateCan{"comprobar", "darPorBueno"}) || e.Detail != "listo; falta comprobar lo pegado" {
		t.Fatalf("%+v", e)
	}
}

// Leído en vivo y sin respaldo: se aplica ese simulacro mientras se recuerda.
func TestPlanReadOfInLive(t *testing.T) {
	b := newBench(t)
	b.eg.ends = allRemains
	b.withPorts(true)
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&leer=true")
	body := map[string]any{"plantilla": "pc", "descripcion": "PC", "huella": *m.Fingerprint}
	b.passes(fingerprintLasts + time.Minute)
	b.live("libre", 1, true, 0)
	if w := b.ask(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", body)); w.Code != 409 {
		t.Fatal("un simulacro viejo", w.Code)
	}
	b.live("libre", 1, true, 0)
	m = b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&leer=true")
	body["huella"] = *m.Fingerprint
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", body), &e)
	b.plan(e.Id.String())
	b.live("otra", 1, true, 0)
	b.passes(records + time.Minute)
	b.live("otra", 1, true, 0)
	if w := b.ask(b.withPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true})); w.Code != 409 || !strings.Contains(w.Body.String(), "ya cambió") {
		t.Fatal("el puerto ya cambió", w.Code, w.Body)
	}
}
