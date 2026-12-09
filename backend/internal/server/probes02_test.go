package server

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

func (b *bench) receive(source string, d any) reading.Orders {
	b.t.Helper()
	j, _ := json.Marshal(d)
	or, err := b.v.Receive(context.Background(), reading.Batch{Source: source, When: b.now(), EveryS: 30, Data: j})
	if err != nil {
		b.t.Fatal(source, err)
	}
	return or
}

func (b *bench) probesSource() (f struct {
	State string
	Note  *string
	Texts map[string]struct{ Key string }
}) {
	b.t.Helper()
	var l []json.RawMessage
	b.good(req{method: "GET", rpath: prefix + "/ajustes/fuentes", role: "admin"}, &l)
	for _, x := range l {
		var and struct{ Id string }
		json.Unmarshal(x, &and)
		if and.Id == reading.Probes {
			json.Unmarshal(x, &f)
		}
	}
	return f
}

// 0.2: con el inventario vacío, sondas mide la puerta de enlace que reporta el descubridor; sin ella, ok con «nada que medir». Nunca
// «no se sabe». Con equipos en el inventario, como siempre.
func TestProbesWithoutInventory(t *testing.T) {
	b := newBench(t)
	if or := b.receive(reading.Probes, []reading.Probe{}); len(or.Targets) != 0 {
		t.Fatal(or.Targets)
	}
	if f := b.probesSource(); f.State != "ok" || f.Note == nil || f.Texts["nota"].Key != "fuente.sondas.nada" {
		t.Fatalf("%+v", f)
	}
	or := b.receive(reading.ObservedSet, reading.ObservedData{Devices: []reading.Observed{}, Network: "192.0.2.0/24", Gateway: "192.0.2.1"})
	if len(or.Targets) != 1 || or.Targets[0] != (reading.Target{Device: reading.GatewayProbe, IP: "192.0.2.1", Type: "ping"}) {
		t.Fatal(or.Targets)
	}
	b.receive(reading.Probes, []reading.Probe{{Device: reading.GatewayProbe, OK: true}})
	if f := b.probesSource(); f.State != "ok" || f.Note == nil || f.Texts["nota"].Key != "fuente.sondas.puerta" {
		t.Fatalf("%+v", f)
	}
	b.fill() // con equipos que vigilar, la puerta no se mide y no hay nota
	or = b.receive(reading.ObservedSet, reading.ObservedData{Devices: []reading.Observed{}, Gateway: "192.0.2.1"})
	for _, x := range or.Targets {
		if x.Device == reading.GatewayProbe {
			t.Fatal(or.Targets)
		}
	}
	if len(or.Targets) == 0 {
		t.Fatal("los del inventario")
	}
	b.receive(reading.Probes, []reading.Probe{{Device: or.Targets[0].Device, OK: true}})
	if f := b.probesSource(); f.State != "ok" || f.Note != nil {
		t.Fatalf("%+v", f)
	}
}

// Una puerta de enlace que no contesta se ve: su pérdida y su latencia son métricas como las de cualquier objetivo, y la portada la
// cuenta como un equipo caído (con la misma marca de cambio «resumen»). La fuente sigue ok mientras la lectura funcione.
func TestGatewayOutageSees(t *testing.T) {
	b := newBench(t)
	b.receive(reading.ObservedSet, reading.ObservedData{Devices: []reading.Observed{}, Gateway: "192.0.2.1"})
	summary := func() (r struct {
		State    string
		Problems int
	}) {
		b.good(req{method: "GET", rpath: prefix + "/casa", role: "admin"}, &r)
		return r
	}
	b.receive(reading.Probes, []reading.Probe{{Device: reading.GatewayProbe, OK: true, LatencyMs: new(2.5)}})
	if r := summary(); r.State != "ok" || r.Problems != 0 {
		t.Fatalf("%+v", r)
	}
	b.mu.Lock()
	b.changes = nil
	b.mu.Unlock()
	b.passes(time.Minute)
	b.receive(reading.Probes, []reading.Probe{{Device: reading.GatewayProbe, OK: false, LossPct: 100}})
	if r := summary(); r.State != "caido" || r.Problems != 1 {
		t.Fatalf("%+v", r)
	}
	b.mu.Lock()
	warned := slices.Contains(b.changes, "resumen")
	b.mu.Unlock()
	if !warned {
		t.Fatal("sin aviso:", b.changes)
	}
	if f := b.probesSource(); f.State != "ok" {
		t.Fatalf("la fuente funciona: %+v", f)
	}
	var s struct{ Points []struct{ V *float64 } }
	b.good(req{method: "GET", rpath: prefix + "/operacion/metricas/net.puerta.perdida", role: "admin"}, &s)
	if len(s.Points) == 0 || s.Points[len(s.Points)-1].V == nil || *s.Points[len(s.Points)-1].V != 100 {
		t.Fatalf("%+v", s)
	}
	b.good(req{method: "GET", rpath: prefix + "/operacion/metricas/net.puerta.latencia", role: "admin"}, &s)
	if len(s.Points) == 0 {
		t.Fatal("latencia")
	}
	b.passes(time.Minute)
	b.receive(reading.Probes, []reading.Probe{{Device: reading.GatewayProbe, OK: true}})
	if r := summary(); r.State != "ok" || r.Problems != 0 {
		t.Fatalf("volvió: %+v", r)
	}
}

// Audit 0.3: what syslog didn't store (from devices that aren't emitters, debug or over the limit) is said on its source.
func TestSyslogSaysThatNotSaved(t *testing.T) {
	b := newBench(t)
	b.receive(reading.Syslog, reading.SyslogData{Saved: 5, Dropped: 2, Foreign: 7})
	var l []struct {
		Id    string
		Note  *string
		Texts map[string]struct {
			Key  string
			Data map[string]any
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/ajustes/fuentes", role: "lector"}, &l)
	for _, f := range l {
		if f.Id == reading.Syslog && (f.Note == nil || f.Texts["nota"].Key != "fuente.syslog.descartados" || f.Texts["nota"].Data["ajenos"] != float64(7)) {
			t.Fatalf("%+v", f)
		}
	}
	b.receive(reading.Syslog, reading.SyslogData{Saved: 6})
	b.good(req{method: "GET", rpath: prefix + "/ajustes/fuentes", role: "lector"}, &l)
	for _, f := range l {
		if f.Id == reading.Syslog && f.Note != nil {
			t.Fatal("nothing dropped, no note:", *f.Note)
		}
	}
}
