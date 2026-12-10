package live

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

const pcUser = "agente-0197a000000070008000000000000006"

// A device's agent: only what a user who is still registered sends counts, and it belongs to the device the list says, not the batch.
func TestAgentOfADevice(t *testing.T) {
	x := newer(t)
	var vers []reading.Version
	x.v.notices.Version = func(l []reading.Version) { vers = append(vers, l...) }
	list := []reading.OrderAgent{{User: pcUser, Device: id(6)}}
	x.v.Agents = func() []reading.OrderAgent { return list }
	if o := x.v.orders(); len(o.Agents) != 1 || o.Agents[0] != list[0] {
		t.Fatal("the orders carry the list:", o.Agents)
	}
	e := x.v.inv().Device(id(6))
	x.sends(reading.Agents, []reading.AgentData{
		{User: pcUser, Device: id(1), Read: x.now, CPU: f64(5), SO: "Windows 11 Pro 10.0.26100", Services: []reading.AgentService{{Name: "sshd", Active: true}}},
		{User: "agente-0197a0000000700080000000000000ff", Device: id(6), Read: x.now, CPU: f64(99)}, // nobody's
	})
	d, there := x.v.Snapshot().Agent(e)
	if !there || d.CPU == nil || *d.CPU != 5 || d.Device != id(6) {
		t.Fatal(d, there)
	}
	if _, there := x.v.Snapshot().Agent(x.v.inv().Device(id(1))); there {
		t.Error("the device is the one in the list")
	}
	x.es(6, "ok")
	if len(vers) != 1 || vers[0].Source != reading.ByAgent || vers[0].Device != id(6) || vers[0].SO != "Windows 11 Pro 10.0.26100" {
		t.Error("its OS, with agent as source:", vers)
	}

	// A monitored service that is not running: warning. One that is not monitored does not matter.
	watch := *e
	watch.Token.Services = []string{"sshd"}
	f, fu := x.v.Snapshot(), map[string]Source{reading.Agents: {State: "ok"}}
	if n := stateOf(&watch, f, fu, x.now); n != "ok" {
		t.Error(n)
	}
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now.Add(time.Minute), Services: []reading.AgentService{{Name: "sshd"}, {Name: "other", Active: true}}}})
	f = x.v.Snapshot()
	if n := stateOf(&watch, f, fu, x.now); n != "warning" {
		t.Error("sshd not running:", n)
	}
	if n := stateOf(e, f, fu, x.now); n != "ok" {
		t.Error("no monitored services:", n)
	}

	// Revoked: what it sends stops counting at once and what it said is forgotten.
	list = nil
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(7)}})
	if _, there := x.v.Snapshot().Agent(e); there {
		t.Error("revoked")
	}
}

// Silent for more than 10 min while listened to: off (down, or warning if it is turned off on purpose).
func TestSilentAgent(t *testing.T) {
	x := newer(t)
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{{User: pcUser, Device: id(6)}} }
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(1)}})
	x.es(6, "ok")
	last := x.now
	for range 11 {
		x.now = x.now.Add(time.Minute)
		x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: last, CPU: f64(1)}})
	}
	x.es(6, "down")
	e := *x.v.inv().Device(id(6))
	e.Monitoring.PurposeToTurnsoff = true
	if n := stateOf(&e, x.v.Snapshot(), map[string]Source{reading.Agents: {State: "ok"}}, x.now); n != "warning" {
		t.Error(n)
	}
}

// When the collector or the broker restarts, a batch with nothing new arrives (zero or old Read); it does not overwrite the last one.
func TestAgentRestartNotTombstone(t *testing.T) {
	x := newer(t)
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{{User: pcUser, Device: id(6)}} }
	for range 12 {
		x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: x.now, CPU: f64(1)}})
		x.now = x.now.Add(time.Minute)
	}
	x.es(6, "ok")
	last := x.now.Add(-time.Minute)
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6)}}) // just started: it does not hear it yet
	x.es(6, "ok")
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Device: id(6), Read: last.Add(-5 * time.Minute), Dropped: 4}})
	x.es(6, "ok")
	d, there := x.v.Snapshot().Agent(x.v.inv().Device(id(6)))
	if !there || !d.Read.Equal(last) || d.CPU == nil || d.Dropped != 4 {
		t.Fatalf("the last one stays, with the new count: %+v", d)
	}
}

// What arrives while the credential is pending, or before its ack, does not count; and what was already in the snapshot from
// before the ack does not stay.
func TestAgentOnlyAfterOfAck(t *testing.T) {
	x := newer(t)
	order := reading.OrderAgent{User: pcUser, Device: id(6), Pending: true}
	x.v.Agents = func() []reading.OrderAgent { return []reading.OrderAgent{order} }
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: x.now, CPU: f64(5), Dropped: 1}})
	if d := x.v.Snapshot().Agents[id(6)]; !d.Read.IsZero() || d.CPU != nil || d.Dropped != 1 {
		t.Fatalf("pending: %+v", d)
	}
	old := x.now
	order = reading.OrderAgent{User: pcUser, Device: id(6)} // no Since: it counts
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: old, CPU: f64(5)}})
	if d := x.v.Snapshot().Agents[id(6)]; d.CPU == nil {
		t.Fatalf("not pending, it does: %+v", d)
	}
	x.now = x.now.Add(time.Minute)
	order = reading.OrderAgent{User: pcUser, Device: id(6), Since: x.now} // another credential, acked now
	x.sends(reading.Agents, []reading.AgentData{{User: pcUser, Read: old, CPU: f64(5)}})
	if d := x.v.Snapshot().Agents[id(6)]; d.CPU != nil || !d.Read.IsZero() {
		t.Fatalf("what came before the ack stayed: %+v", d)
	}
}
