package home

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/reading"
)

// What an agent publishes (agents.yaml), and what isn't taken.
const (
	v1Message = `{"v":1,"enviado":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"encendido_h":30.2,"discos":[{"nombre":"C:","pct":63,"libre_gb":180}],"servicios":[{"nombre":"sshd","activo":true}],"so":{"nombre":"Windows 11 Pro","version":"10.0.26100"},"parches":{"pendientes":2,"revisado":"2026-12-02T06:00:00Z"},"otro":1}`
	v2Message = `{"v":2,"sent":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"uptime_h":30.2,"disks":[{"name":"C:","pct":63,"free_gb":180}],"services":[{"name":"sshd","active":true}],"os":{"name":"Windows 11 Pro","version":"10.0.26100"},"patches":{"pending":2,"reviewed":"2026-12-02T06:00:00Z"},"other":1}`
)

// Protocol v2 (English, tonatiuh/agent/<user>/state) and v1 (Spanish, tonatiuh/agente/<user>/estado) read the same until 1.0.
func TestReadAgent(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		message string
		v1      bool
	}{{v2Message, false}, {v1Message, true}} {
		d, err := readAgent([]byte(c.message), now, c.v1)
		if err != nil || *d.CPU != 12.5 || *d.RAM != 41 || *d.OnH != 30.2 || len(d.Disks) != 1 || *d.Disks[0].Pct != 63 || len(d.Services) != 1 || !d.Services[0].Active ||
			d.SO != "Windows 11 Pro 10.0.26100" || *d.Patches != 2 || d.ReviewedPatches == nil || d.ClockSuspect {
			t.Fatalf("v1=%v: %+v %v", c.v1, d, err)
		}
	}
	// each protocol on its own topic: a v2 message on the v1 topic (or the other way round) is not taken
	if _, err := readAgent([]byte(v2Message), now, true); err == nil {
		t.Error("a v2 message on the v1 topic")
	}
	if _, err := readAgent([]byte(v1Message), now, false); err == nil {
		t.Error("a v1 message on the v2 topic")
	}
	for _, bad := range []string{``, `[]`, `{}`, `{"v":3}`, `{"cpu":1}`, `{"v":2,"cpu":"x"}`} {
		if _, err := readAgent([]byte(bad), now, false); err == nil {
			t.Error("taken:", bad)
		}
	}
	d, _ := readAgent([]byte(`{"v":2,"sent":"2026-12-01T00:00:00Z","cpu":150,"ram":-1}`), now, false)
	if d.CPU != nil || d.RAM != nil || !d.ClockSuspect { // out of range is unknown; its clock far from the server's is reported
		t.Fatalf("%+v", d)
	}
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf(`{"name":"s%d","active":true}`, i))
	}
	d, _ = readAgent([]byte(`{"v":2,"services":[`+strings.Join(many, ",")+`]}`), now, false)
	if len(d.Services) != 32 {
		t.Error(len(d.Services))
	}
}

// The module: only the agents the core knows, one message every 30 s per agent, nothing over 16 KB; what is dropped is counted.
func TestAgentsByMqtt(t *testing.T) {
	const yo, other = "agente-0197a00000007000800000000000a1b2", "agente-0197a00000007000800000000000ffff"
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic != "tonatiuh/agent/+/state" {
			return
		}
		fakebroker.PublishRetained(c, "tonatiuh/agent/"+yo+"/state", `{"v":2,"cpu":50}`) // old: dropped
		fakebroker.Publish(c, "tonatiuh/agent/"+yo+"/state", `{"v":2,"cpu":10}`)
		fakebroker.Publish(c, "tonatiuh/agent/"+yo+"/state", `{"v":2,"cpu":99}`)   // before 30 s: dropped
		fakebroker.Publish(c, "tonatiuh/agent/"+other+"/state", `{"v":2,"cpu":5}`) // belongs to nobody
		fakebroker.Publish(c, "tonatiuh/agent/"+yo+"/state", `{"v":2,"x":"`+strings.Repeat("a", 17<<10)+`"}`)
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	c, end := context.WithTimeout(ctx, 2*time.Second)
	defer end()
	var mu sync.Mutex
	var last []reading.AgentData
	m := Agents{MQTT: mqtt.Options{Dir: l.Addr().String(), User: "u", Password: "p"}, Now: time.Now}
	orders := func() reading.Orders {
		return reading.Orders{Agents: []reading.OrderAgent{{User: yo, Device: "0197a000-0000-7000-8000-00000000a1b2"}}}
	}
	go func() { time.Sleep(400 * time.Millisecond); end() }()
	m.Run(c, orders, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			last = d.([]reading.AgentData)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if len(last) != 1 || last[0].User != yo || last[0].Device != "0197a000-0000-7000-8000-00000000a1b2" || *last[0].CPU != 10 || last[0].Dropped != 3 {
		t.Fatalf("%+v", last)
	}
}

// run the module for a while with a single agent and what the broker sends it on subscribing; returns the last thing it delivered.
func runAgent(t *testing.T, order reading.OrderAgent, message string) reading.AgentData {
	t.Helper()
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic == "tonatiuh/agent/+/state" && strings.Contains(message, `"v":2`) {
			fakebroker.Publish(c, "tonatiuh/agent/"+order.User+"/state", message)
		}
		if topic == "tonatiuh/agente/+/estado" && !strings.Contains(message, `"v":2`) { // an agent still on v1
			fakebroker.Publish(c, "tonatiuh/agente/"+order.User+"/estado", message)
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	c, end := context.WithTimeout(ctx, 2*time.Second)
	defer end()
	var mu sync.Mutex
	var last []reading.AgentData
	m := Agents{MQTT: mqtt.Options{Dir: l.Addr().String(), User: "u", Password: "p"}, Now: time.Now}
	go func() { time.Sleep(400 * time.Millisecond); end() }()
	m.Run(c, func() reading.Orders { return reading.Orders{Agents: []reading.OrderAgent{order}} }, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			last = d.([]reading.AgentData)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if len(last) != 1 {
		t.Fatalf("%+v", last)
	}
	return last[0]
}

// Nothing is decided with the agent's clock. One with its clock an hour behind, after its credential is
// acknowledged, counts with the server's time and the clock-suspect warning.
func TestAgentWithLateClockAccount(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	late := time.Now().UTC().Add(-time.Hour)
	d := runAgent(t, reading.OrderAgent{User: yo, Device: "0197a000-0000-7000-8000-00000000a1b2", Since: time.Now().Add(-time.Minute)},
		`{"v":1,"cpu":77,"enviado":"`+late.Format(time.RFC3339)+`"}`)
	if d.CPU == nil || *d.CPU != 77 || !d.ClockSuspect || time.Since(d.Read) > time.Minute {
		t.Fatalf("%+v", d)
	}
}

// Between the enrollment and the host's acknowledgement (mosquitto doesn't apply the credential yet), what arrives from that
// user is dropped and counted: it may be from the revoked one, or its retained message from before the removal arriving unflagged.
func TestBetweenEnrollAndAckDrops(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	d := runAgent(t, reading.OrderAgent{User: yo, Device: "0197a000-0000-7000-8000-00000000a1b2", Pending: true}, `{"v":1,"cpu":77}`)
	if d.CPU != nil || !d.Read.IsZero() || d.Dropped != 1 {
		t.Fatalf("%+v", d)
	}
}

// What the collector already had from a user isn't delivered again while their credential (a new enrollment) is pending.
func TestPendingNotRedelivers(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	var calls atomic.Int32
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic == "tonatiuh/agent/+/state" {
			fakebroker.Publish(c, "tonatiuh/agent/"+yo+"/state", `{"v":2,"cpu":77}`)
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	c, end := context.WithTimeout(ctx, 2*time.Second)
	defer end()
	var mu sync.Mutex
	var last []reading.AgentData
	m := Agents{MQTT: mqtt.Options{Dir: l.Addr().String(), User: "u", Password: "p"}, Now: time.Now}
	orders := func() reading.Orders { // on receipt, current; on delivery, another one was enrolled and is pending
		o := reading.OrderAgent{User: yo, Device: "0197a000-0000-7000-8000-00000000a1b2", Since: time.Now().Add(-time.Minute)}
		if calls.Add(1) > 1 {
			o = reading.OrderAgent{User: yo, Device: o.Device, Pending: true}
		}
		return reading.Orders{Agents: []reading.OrderAgent{o}}
	}
	go func() { time.Sleep(400 * time.Millisecond); end() }()
	m.Run(c, orders, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			last = d.([]reading.AgentData)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if calls.Load() < 2 || len(last) != 1 || last[0].CPU != nil || !last[0].Read.IsZero() {
		t.Fatalf("delivered the old data again: %d %+v", calls.Load(), last)
	}
}
