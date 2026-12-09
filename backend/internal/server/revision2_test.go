package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
)

// puertoNueve cambia solo Gi0/9 en la foto.
func (b *bench) ninePort(changes func(*reading.Port)) {
	b.t.Helper()
	d := *b.v.Snapshot().Switch
	d.Ports = append([]reading.Port{}, d.Ports...)
	for i := range d.Ports {
		if d.Ports[i].Port == "Gi0/9" {
			changes(&d.Ports[i])
		}
	}
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
		b.t.Fatal(err)
	}
}

func withAP(p *reading.Port) { p.State, p.Neighbor = "arriba", &reading.CDPNeighbor{Name: "NORTE"} }

func passJSON(t *testing.T, j []byte, x any) {
	t.Helper()
	if err := json.Unmarshal(j, x); err != nil {
		t.Fatal(err)
	}
}

// 1. Lo que hay detrás cambió después del simulacro leído en vivo: no se aplica el de antes.
func TestAppearedSomethingAfterDryRun(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.ninePort(func(p *reading.Port) { p.State = "abajo" })
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	b.ninePort(withAP)
	for _, yes := range []bool{false, true} {
		w := b.ask(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint, "confirmado": yes}))
		if w.Code != 409 || code(w) != "cambio" {
			t.Errorf("confirmado %v: %d %s", yes, w.Code, w.Body)
		}
	}
	if b.eg.plan.ID != "" {
		t.Error("llegó al ejecutor")
	}
}

// 2. Lo que se pega y venía en un respaldo viejo no cuenta como comprobado; y comprobar caduca.
func TestOnRequiresCheckOfTruth(t *testing.T) {
	b := newBench(t)
	b.eg.ends = allRemains
	c := b.withPorts(true)
	pasted := " description libre\n switchport mode access\n switchport nonegotiate\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n spanning-tree bpduguard enable\n"
	*c = strings.Replace(*c, " description libre\n", pasted, 1)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint}), &e)
	q := b.plan(e.Id.String())
	if !strings.Contains(results(q), "modo=pendiente") {
		t.Error("un respaldo no comprueba:", results(q))
	}
	on := b.withPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{})
	if w := b.ask(on); w.Code != 409 || code(w) != "falta_comprobar" {
		t.Error("prendió sin comprobar", w.Code)
	}
	*c = strings.Replace(*c, " description libre\n", " description PC\n switchport access vlan 10\n power inline never\n", 1)
	check := req{method: "POST", rpath: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", role: "admin"}
	b.good(check, &q)
	if !strings.Contains(strings.Join(can(q), " "), "prender") {
		t.Fatal(results(q))
	}
	b.passes(11 * time.Minute)
	if w := b.ask(on); w.Code != 409 || code(w) != "falta_comprobar" {
		t.Error("lo comprobado hace rato no sirve", w.Code)
	}
	b.good(check, nil)
	b.good(on, nil)
	b.plan(e.Id.String())
}

func can(q api.PlanState) (l []string) {
	for _, x := range q.Can {
		l = append(l, string(x))
	}
	return l
}

// 3. Uno «todo para pegar» no pisa al que corre.
func TestPlanForPasteNotOverwritesToThatRuns(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint, "confirmado": true}), &e)
	m = b.dryRun("Gi0/9", "plantilla=ap&descripcion=libre&leer=true")
	if w := b.ask(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "ap", "descripcion": "libre", "huella": *m.Fingerprint, "confirmado": true})); w.Code != 409 || code(w) != "ocupado" {
		t.Error(w.Code, w.Body)
	}
	b.eg.mu.Lock()
	b.eg.ends = allRemains
	b.eg.mu.Unlock()
	if q := b.plan(e.Id.String()); q.Template != "pc" || !strings.Contains(strings.Join(can(q), " "), "deshacer") {
		t.Errorf("%+v", q)
	}
}

// 10. Troncal por configuración, aunque apagado no lo parezca.
func TestConfiguredTrunkNotCarriesTemplateOfPc(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n switchport mode trunk\n", 1)
	b.backup()
	if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC", role: "admin"}); w.Code != 403 || code(w) != "no_reconozco" || !strings.Contains(w.Body.String(), "switchport mode trunk") {
		t.Error(w.Code, w.Body)
	}
	var r api.PortTemplates200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", role: "admin"}, &r)
	if r.Templates[1].WhyNot == nil {
		t.Error("se ofrece en un troncal")
	}
}

// 8. Silenciar una comunidad no calla la que se agregue después.
func TestBoundSilenceToLines(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(false)
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community una RO\n", 1)
	b.backup()
	rpath := "/api/v1/operacion/auditoria/switch/S1/silencio"
	b.good(req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"motivo": "la usa el NAS"}}, nil)
	mute := func() bool {
		var r api.Audit200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/operacion/auditoria", role: "admin"}, &r)
		for _, h := range r[0].Findings {
			if h.Id == "S1" {
				return h.Silenced != nil
			}
		}
		t.Fatal("sin S1")
		return false
	}
	if !mute() {
		t.Fatal("no se silenció")
	}
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community otra RW\n", 1)
	b.passes(time.Minute)
	b.backup()
	if mute() {
		t.Error("una comunidad nueva nació silenciada")
	}
}

// Menor: deshacer lo que corta pide «Entiendo».
func TestUndoAsksUnderstood(t *testing.T) {
	b := newBench(t)
	b.eg.ends = allRemains
	b.withPorts(true)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint}), &e)
	b.plan(e.Id.String())
	if w := b.ask(b.withPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
}

// Menor: una descripción que no se podría reponer por SNMP se pega a mano, con su inverso de verdad.
func TestThatNotCouldRevertApplies(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	*c = strings.Replace(*c, " description libre\n", " description Cámara\n power inline static max 15400\n switchport access vlan 20\n", 1)
	b.live("Cámara", 20, true, 0)
	b.backup()
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	for _, r := range m.Lines {
		if (r.Id == "descripcion" || r.Id == "poe" || r.Id == "vlan") && r.Ago != "a_mano" {
			t.Error(r.Id, r.Ago)
		}
	}
	for _, x := range []string{"description Cámara", "power inline static max 15400", "switchport access vlan 20"} {
		if !strings.Contains(strings.Join(m.Reverse, "|"), x) {
			t.Error(x, m.Reverse)
		}
	}
}

// Con la foto vieja no se afirma nada.
func TestOldSnapshotNotSimula(t *testing.T) {
	b := newBench(t)
	b.withPorts(true)
	b.backup()
	b.passes(time.Hour)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC", role: "admin"}); w.Code != 503 {
		t.Error(w.Code)
	}
}

// Cursor del futuro: nunca se sale de «hasta».
func TestTimelineCursorFuture(t *testing.T) {
	b := newBench(t)
	b.withPorts(false)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/linea-tiempo?cursor=9223372036854775807~", role: "lector"}); w.Code != 200 && w.Code != 400 {
		t.Error(w.Code)
	}
	r := b.timeline("cursor=9000000000000000000~&hasta=2026-01-01T00:00:00Z")
	if len(r.Data) != 0 {
		t.Error(say(r))
	}
}

var _ = orders.InProgress
