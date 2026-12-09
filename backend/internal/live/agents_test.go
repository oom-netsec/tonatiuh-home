package live

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

const pcUser = "agente-0197a000000070008000000000000006"

// El agente de un equipo: solo cuenta lo de un usuario que sigue dado de alta, y es del equipo que dice la lista, no el lote.
func TestAgentOfADevice(t *testing.T) {
	x := newer(t)
	var vers []reading.Version
	x.v.notices.Version = func(l []reading.Version) { vers = append(vers, l...) }
	list := []reading.OrderAgent{{User: pcUser, Device: id(6)}}
	x.v.Agents = func() []reading.OrderAgent { return list }
	if or := x.v.orders(); len(or.Agents) != 1 || or.Agents[0] != list[0] {
		t.Fatal("las órdenes llevan la lista:", or.Agents)
	}
	e := x.v.inv().Device(id(6))
	x.sends(reading.Agents, []reading.AgentData{
		{User: pcUser, Device: id(1), Read: x.now, CPU: f64(5), OS: "Windows 11 Pro 10.0.26100", Services: []reading.AgentService{{Name: "sshd", Active: true}}},
		{User: "agente-0197a0000000700080000000000000ff", Device: id(6), Read: x.now, CPU: f64(99)}, // de nadie
	})
	d, there := x.v.Snapshot().Agent(e)
	if !there || d.CPU == nil || *d.CPU != 5 || d.Device != id(6) {
		t.Fatal(d, there)
	}
	if _, there := x.v.Snapshot().Agent(x.v.inv().Device(id(1))); there {
		t.Error("el equipo es el de la lista")
	}
	x.is(6, "ok")
	if len(vers) != 1 || vers[0].Source != reading.ByAgent || vers[0].Device != id(6) || vers[0].OS != "Windows 11 Pro 10.0.26100" {
		t.Error("su sistema, por fuente agente:", vers)
	}

	// Un servicio vigilado que no corre: aviso. Uno que no se vigila no importa.
	watch := *e
	watch.Token.Services = []string{"sshd"}
	f, fu := x.v.Snapshot(), map[string]Source{reading.Agents: {State: "ok"}}
	if n := stateOf(&watch, f, fu, x.now); n != "ok" {
		t.Error(n)
	}
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now.Add(time.Minute), Services: []reading.AgentService{{Name: "sshd"}, {Name: "otro", Active: true}}}})
	f = x.v.Snapshot()
	if n := stateOf(&watch, f, fu, x.now); n != "aviso" {
		t.Error("sshd no corre:", n)
	}
	if n := stateOf(e, f, fu, x.now); n != "ok" {
		t.Error("sin vigilar servicios:", n)
	}

	// Revocado: lo suyo deja de tomarse en el acto y lo que dijo se olvida.
	list = nil
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(7)}})
	if _, there := x.v.Snapshot().Agent(e); there {
		t.Error("revocado")
	}
}

// Se calla más de 10 min mientras se escucha: apagado (caído, o aviso si se apaga a propósito).
func TestSilentAgent(t *testing.T) {
	x := newer(t)
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{{User: pcUser, Device: id(6)}} }
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(1)}})
	x.is(6, "ok")
	last := x.now
	for range 11 {
		x.now = x.now.Add(time.Minute)
		x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: last, CPU: f64(1)}})
	}
	x.is(6, "caido")
	e := *x.v.inv().Device(id(6))
	e.Monitoring.PurposeToTurnsoff = true
	if n := stateOf(&e, x.v.Snapshot(), map[string]Source{reading.Agents: {State: "ok"}}, x.now); n != "aviso" {
		t.Error(n)
	}
}

// Al reiniciarse el recolector o el broker llega un lote sin nada nuevo (Leido cero o viejo); no pisa lo último.
func TestAgentRestartNotTombstone(t *testing.T) {
	x := newer(t)
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{{User: pcUser, Device: id(6)}} }
	for range 12 {
		x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(1)}})
		x.now = x.now.Add(time.Minute)
	}
	x.is(6, "ok")
	last := x.now.Add(-time.Minute)
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6)}}) // recién arrancado: aún no lo oye
	x.is(6, "ok")
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: last.Add(-5 * time.Minute), Dropped: 4}})
	x.is(6, "ok")
	d, there := x.v.Snapshot().Agent(x.v.inv().Device(id(6)))
	if !there || !d.Read.Equal(last) || d.CPU == nil || d.Dropped != 4 {
		t.Fatalf("se queda lo último, con la cuenta nueva: %+v", d)
	}
}

// Lo que llega con la credencial pendiente, o antes de su acuse, no cuenta; y lo que ya estaba en la foto de antes
// del acuse no se queda.
func TestAgentOnlyAfterOfAck(t *testing.T) {
	x := newer(t)
	order := reading.OrderAgent{User: pcUser, Device: id(6), Pending: true}
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{order} }
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: x.now, CPU: f64(5), Dropped: 1}})
	if d := x.v.Snapshot().Agents[id(6)]; !d.Read.IsZero() || d.CPU != nil || d.Dropped != 1 {
		t.Fatalf("pendiente: %+v", d)
	}
	old := x.now
	order = reading.OrderAgent{User: pcUser, Device: id(6)} // sin Desde: cuenta
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: old, CPU: f64(5)}})
	if d := x.v.Snapshot().Agents[id(6)]; d.CPU == nil {
		t.Fatalf("sin pendiente sí: %+v", d)
	}
	x.now = x.now.Add(time.Minute)
	order = reading.OrderAgent{User: pcUser, Device: id(6), Since: x.now} // otra credencial, acusada ahora
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: old, CPU: f64(5)}})
	if d := x.v.Snapshot().Agents[id(6)]; d.CPU != nil || !d.Read.IsZero() {
		t.Fatalf("lo de antes del acuse se quedó: %+v", d)
	}
}
