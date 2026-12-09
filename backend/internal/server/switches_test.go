package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
)

// Una clave que no es la del principal no existe y nunca cae en él (sobre todo al escribir).
func TestOtherSwitchStillNotExists(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	before := len(b.eg.requested)
	b.eg.mu.Unlock()
	for _, p := range []req{
		{method: "GET", rpath: "/api/v1/red/switch?switch=sotano", role: "lector"},
		{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9?switch=sotano", role: "lector"},
		{method: "GET", rpath: "/api/v1/acciones?switch=sotano", role: "admin"},
		{method: "POST", rpath: "/api/v1/acciones", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
	} {
		w := b.ask(p)
		if w.Code != 404 || code(w) != "no_existe" || !strings.Contains(w.Body.String(), "error.switch.no_existe") {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.eg.mu.Lock()
	for _, x := range b.eg.requested[before:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("llegó al ejecutor:", x)
		}
	}
	b.eg.mu.Unlock()
	if w := b.ask(req{method: "GET", rpath: "/api/v1/red/switch?switch=switch", role: "lector"}); w.Code != 200 {
		t.Error(w.Code, w.Body)
	}
}

// Otro switch se lee y se enseña como el principal; no se le escribe (sin escritura configurada).
func TestOtherSwitchReadsAndNotWrites(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", VLANs: []int{1, 20}, Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", Mbps: 1000, Description: "bodega"}}}, 0)
	var l []struct {
		Key, Name, Source string
		Main, Writes      bool
		Device            *string
		Ports             *int
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switches", role: "pared"}, &l)
	if len(l) != 2 || l[0].Key != "switch" || !l[0].Main || l[0].Source != "switch" || !l[0].Writes ||
		l[1].Key != "sotano" || l[1].Main || l[1].Source != "sw-sotano" || l[1].Writes || l[1].Device != nil || l[1].Name != "sotano" || l[1].Ports == nil || *l[1].Ports != 1 {
		t.Fatalf("%+v", l)
	}
	var sw struct {
		Ports []struct{ Port, Description string }
		Vlans []int
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switch?switch=sotano", role: "lector"}, &sw)
	if len(sw.Ports) != 1 || sw.Ports[0].Port != "Gi0/9" || sw.Ports[0].Description != "bodega" || !slices.Equal(sw.Vlans, []int{1, 20}) {
		t.Fatalf("%+v", sw)
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9?switch=sotano", role: "lector"}, nil)
	var disp []struct {
		Port      *string
		Actions   []string
		NotReason *string
		Texts     map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/acciones?switch=sotano", role: "admin"}, &disp)
	if len(disp) != 1 || *disp[0].Port != "Gi0/9" || len(disp[0].Actions) != 0 || disp[0].NotReason == nil || disp[0].Texts["motivoNo"].Key != "accion.motivo_no.sin_escritura" {
		t.Fatalf("%+v", disp)
	}
	var pl struct {
		Templates []struct {
			NotReason *string
			Texts     map[string]struct{ Key string }
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas?switch=sotano", role: "admin"}, &pl)
	for _, x := range pl.Templates {
		if x.NotReason == nil || x.Texts["motivoNo"].Key != "accion.motivo_no.sin_escritura" {
			t.Errorf("%+v", x)
		}
	}
	b.eg.mu.Lock()
	before := len(b.eg.requested)
	b.eg.mu.Unlock()
	for _, p := range []req{
		{method: "POST", rpath: "/api/v1/acciones", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "POST", rpath: "/api/v1/programadas", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano", "cuando": map[string]any{"tipo": "una", "fecha": "2030-01-01", "hora": "03:00"}}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "POST", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plan?switch=sotano", role: "admin", body: map[string]any{"plantilla": "pc", "huella": "x"}, cab: map[string]string{"X-Pin": "123456"}},
		{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?switch=sotano&plantilla=pc", role: "admin"},
	} {
		if w := b.ask(p); w.Code != 409 || code(w) != "sin_escritura" || !strings.Contains(w.Body.String(), "error.switch.sin_escritura") {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.eg.mu.Lock()
	if len(b.eg.requested) != before {
		t.Error("llegó al ejecutor:", b.eg.requested[before:])
	}
	b.eg.mu.Unlock()
}

// Con un solo switch, la lista es solo el principal.
func TestWithAOnlySwitchListMainIs(t *testing.T) {
	b := newBench(t)
	b.fill()
	var l []struct{ Key string }
	b.good(req{method: "GET", rpath: "/api/v1/red/switches", role: "lector"}, &l)
	if len(l) != 1 || l[0].Key != "switch" {
		t.Fatal(l)
	}
}

// Dónde está una MAC y los eventos de puerto de otro switch: con su nombre y su clave; el puerto, tal cual.
func TestOtherSwitchInWhereAndInEvents(t *testing.T) {
	b := newBench(t)
	b.fill()
	newOne := "00:00:5e:00:53:7e"
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", MACs: []reading.MACPort{{MAC: newOne}}}}}, time.Minute)
	b.batch("sw-sotano", reading.SwitchData{Host: "192.0.2.250", Ports: []reading.Port{{Port: "Gi0/9", State: "abajo", MACs: []reading.MACPort{{MAC: newOne}}}}}, 0)
	var pa []struct{ Mac, Where string }
	b.good(req{method: "GET", rpath: "/api/v1/equipos/por-aprobar", role: "admin"}, &pa)
	i := slices.IndexFunc(pa, func(x struct{ Mac, Where string }) bool { return x.Mac == newOne })
	if i < 0 || pa[i].Where != "sotano Gi0/9" {
		t.Fatalf("%+v", pa)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Data []struct {
			Type, Object string
			Switch       *string
			A            *string
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/eventos", role: "lector"}, &ev)
	var port, mac bool
	for _, e := range ev.Data {
		if e.Type == "puerto" && e.Object == "Gi0/9" && e.Switch != nil && *e.Switch == "sotano" {
			port = true
		}
		if e.Type == "mac_nueva" && e.Object == newOne && e.A != nil && *e.A == "sotano Gi0/9" {
			mac = true
		}
	}
	if !port || !mac {
		t.Errorf("%+v", ev.Data)
	}
}

// Otro switch al que el ejecutor escribe (tanda B): sus acciones, sus protegidos (con el enlace) y la acción va a él.
func TestOtherSwitchWithWrite(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	b.eg.others = []string{"sotano"}
	b.eg.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba"}, {Port: "Gi0/24", State: "arriba"}}}, 0)
	b.s.Actions.Refresh()
	var l []struct {
		Key    string
		Writes bool
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switches", role: "admin"}, &l)
	if len(l) != 2 || !l[1].Writes {
		t.Fatalf("%+v", l)
	}
	var disp []struct {
		Port      *string
		Actions   []string
		NotReason *string
		Texts     map[string]struct {
			Key  string
			Data map[string]string
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/acciones?switch=sotano", role: "admin"}, &disp)
	if len(disp) != 3 || disp[1].Port == nil || *disp[1].Port != "Gi0/9" || !slices.Equal(disp[1].Actions, []string{"apagar"}) || disp[1].NotReason != nil ||
		disp[2].Texts["aviso"].Key != "accion.protegido.enlace_switch" || disp[2].Texts["aviso"].Data["nombre"] != "principal.casa" {
		t.Fatalf("%+v", disp)
	}
	var sw struct {
		Ports []struct {
			Port      string
			Protected *struct{ Warning string }
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/red/switch?switch=sotano", role: "lector"}, &sw)
	if sw.Ports[1].Port != "Gi0/24" || sw.Ports[1].Protected == nil || sw.Ports[1].Protected.Warning != "Enlace con principal.casa" {
		t.Fatalf("%+v", sw)
	}
	var e struct{ Id, Switch, Port string }
	if w := b.ask(req{method: "POST", rpath: "/api/v1/acciones", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	} else if json.Unmarshal(w.Body.Bytes(), &e); e.Switch != "sotano" || e.Port != "Gi0/9" {
		t.Fatal(w.Body)
	}
	var x struct{ Switch, Port string }
	b.good(req{method: "GET", rpath: "/api/v1/acciones/" + e.Id, role: "admin"}, &x)
	if x.Switch != "sotano" || x.Port != "Gi0/9" {
		t.Errorf("%+v", x)
	}
}

// Planes y simulacros todavía solo en el principal: en otro switch con escritura se niegan y nada va al ejecutor.
func TestOtherSwitchOnlyActions(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	b.eg.others = []string{"sotano"}
	b.eg.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba"}}}, 0)
	b.s.Actions.Refresh()
	b.eg.mu.Lock()
	before := len(b.eg.requested)
	b.eg.mu.Unlock()
	for _, p := range []req{
		{method: "POST", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/plan?switch=sotano", role: "admin", body: map[string]any{"plantilla": "pc", "huella": "x"}, cab: map[string]string{"X-Pin": pin}},
		{method: "GET", rpath: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?switch=sotano&plantilla=pc", role: "admin"},
	} {
		if w := b.ask(p); w.Code != 409 || code(w) != "solo_acciones" {
			t.Errorf("%s %s: %d %s", p.method, p.rpath, w.Code, w.Body)
		}
	}
	b.eg.mu.Lock()
	for _, x := range b.eg.requested[before:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("llegó al ejecutor:", x)
		}
	}
	b.eg.mu.Unlock()
}

// Un cambio programado en otro switch con escritura: el permiso lleva su clave, y la programada también.
func TestOtherSwitchScheduled(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	b.eg.others = []string{"sotano"}
	b.eg.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba"}}}, 0)
	b.s.Actions.Refresh()
	when := map[string]any{"tipo": "una", "fecha": b.now().Add(48 * time.Hour).In(b.s.c.Timezone).Format("2006-01-02"), "hora": "03:00"}
	w := b.ask(req{method: "POST", rpath: "/api/v1/programadas", role: "admin", body: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano", "cuando": when}, cab: map[string]string{"X-Pin": pin}})
	var x struct{ Switch, Port string }
	if json.Unmarshal(w.Body.Bytes(), &x); w.Code != 201 || x.Switch != "sotano" || x.Port != "Gi0/9" {
		t.Fatal(w.Code, w.Body)
	}
	b.eg.mu.Lock()
	ok := slices.ContainsFunc(b.eg.permissions, func(p orders.Permission) bool { return p.Switch == "sotano" && p.Port == "Gi0/9" })
	b.eg.mu.Unlock()
	if !ok {
		t.Error("el permiso no llevó su switch")
	}
	var l struct {
		Data []struct{ Switch, Port string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/programadas", role: "admin"}, &l)
	if len(l.Data) != 1 || l.Data[0].Switch != "sotano" {
		t.Errorf("%+v", l)
	}
}

// B19: el simulacro de una programada mira las acciones del switch que se pidió, no las del principal.
func TestSimulateScheduledInOtherSwitch(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.eg.mu.Lock()
	b.eg.others = []string{"sotano"}
	b.eg.mu.Unlock()
	b.batch("sw-sotano", reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", State: "arriba"}, {Port: "Gi0/24", State: "arriba"}}}, 0)
	b.s.Actions.Refresh()
	var r struct {
		Warning, NotReason *string
	}
	b.good(req{method: "GET", rpath: "/api/v1/programadas/simular?switch=sotano&puerto=Gi0/24&hora=04:00&accion=apagar&tipo=semanal&dias=lunes", role: "admin"}, &r)
	if r.Warning == nil || *r.Warning != "Enlace con principal.casa" || r.NotReason == nil {
		t.Fatalf("%+v", r)
	}
}
