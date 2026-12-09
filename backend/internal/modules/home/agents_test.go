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

// Lo que publica un agente (agentes.yaml), y lo que no se toma.
func TestReadAgent(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	d, err := readAgent([]byte(`{"v":1,"enviado":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"encendido_h":30.2,"discos":[{"nombre":"C:","pct":63,"libre_gb":180}],"servicios":[{"nombre":"sshd","activo":true}],"so":{"nombre":"Windows 11 Pro","version":"10.0.26100"},"parches":{"pendientes":2,"revisado":"2026-12-02T06:00:00Z"},"otro":1}`), now)
	if err != nil || *d.CPU != 12.5 || *d.RAM != 41 || *d.OnH != 30.2 || len(d.Disks) != 1 || *d.Disks[0].Pct != 63 || len(d.Services) != 1 || !d.Services[0].Active ||
		d.OS != "Windows 11 Pro 10.0.26100" || *d.Patches != 2 || d.ReviewedPatches == nil || d.ClockSuspect {
		t.Fatalf("%+v %v", d, err)
	}
	for _, bad := range []string{``, `[]`, `{}`, `{"v":2}`, `{"cpu":1}`, `{"v":1,"cpu":"x"}`} {
		if _, err := readAgent([]byte(bad), now); err == nil {
			t.Error("se tomó:", bad)
		}
	}
	d, _ = readAgent([]byte(`{"v":1,"enviado":"2026-12-01T00:00:00Z","cpu":150,"ram":-1}`), now)
	if d.CPU != nil || d.RAM != nil || !d.ClockSuspect { // fuera de rango no se sabe; su hora muy lejos de la del servidor se dice
		t.Fatalf("%+v", d)
	}
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf(`{"nombre":"s%d","activo":true}`, i))
	}
	d, _ = readAgent([]byte(`{"v":1,"servicios":[`+strings.Join(many, ",")+`]}`), now)
	if len(d.Services) != 32 {
		t.Error(len(d.Services))
	}
}

// El módulo: solo los agentes que el núcleo conoce, un mensaje cada 30 s por agente, nada de más de 16 KB; lo tirado se cuenta.
func TestAgentsByMqtt(t *testing.T) {
	const me, other = "agente-0197a00000007000800000000000a1b2", "agente-0197a00000007000800000000000ffff"
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic != "tonatiuh/agente/+/estado" {
			return
		}
		fakebroker.PublishRetained(c, "tonatiuh/agente/"+me+"/estado", `{"v":1,"cpu":50}`) // viejo: se tira
		fakebroker.Publish(c, "tonatiuh/agente/"+me+"/estado", `{"v":1,"cpu":10}`)
		fakebroker.Publish(c, "tonatiuh/agente/"+me+"/estado", `{"v":1,"cpu":99}`)   // antes de 30 s: se tira
		fakebroker.Publish(c, "tonatiuh/agente/"+other+"/estado", `{"v":1,"cpu":5}`) // no es de nadie
		fakebroker.Publish(c, "tonatiuh/agente/"+me+"/estado", `{"v":1,"x":"`+strings.Repeat("a", 17<<10)+`"}`)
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
		return reading.Orders{Agents: []reading.OrderAgent{{User: me, Device: "0197a000-0000-7000-8000-00000000a1b2"}}}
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
	if len(last) != 1 || last[0].User != me || last[0].Device != "0197a000-0000-7000-8000-00000000a1b2" || *last[0].CPU != 10 || last[0].Dropped != 3 {
		t.Fatalf("%+v", last)
	}
}

// correr un rato el módulo con un solo agente y lo que el broker le manda al suscribirse; devuelve lo último que entregó.
func runAgent(t *testing.T, order reading.OrderAgent, message string) reading.AgentData {
	t.Helper()
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic == "tonatiuh/agente/+/estado" {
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

// Nada se decide con el reloj del agente. Uno con la hora una hora atrasada, después del acuse de su
// credencial, cuenta con la hora del servidor y el aviso de hora rara.
func TestAgentWithLateClockAccount(t *testing.T) {
	const me = "agente-0197a00000007000800000000000a1b2"
	late := time.Now().UTC().Add(-time.Hour)
	d := runAgent(t, reading.OrderAgent{User: me, Device: "0197a000-0000-7000-8000-00000000a1b2", Since: time.Now().Add(-time.Minute)},
		`{"v":1,"cpu":77,"enviado":"`+late.Format(time.RFC3339)+`"}`)
	if d.CPU == nil || *d.CPU != 77 || !d.ClockSuspect || time.Since(d.Read) > time.Minute {
		t.Fatalf("%+v", d)
	}
}

// Entre el alta y el acuse del host (mosquitto todavía no aplica la credencial), lo que llegue de ese
// usuario se tira y se cuenta: puede ser del revocado, o su retenido de antes de la baja llegado sin marca.
func TestBetweenEnrollAndAckDrops(t *testing.T) {
	const me = "agente-0197a00000007000800000000000a1b2"
	d := runAgent(t, reading.OrderAgent{User: me, Device: "0197a000-0000-7000-8000-00000000a1b2", Pending: true}, `{"v":1,"cpu":77}`)
	if d.CPU != nil || !d.Read.IsZero() || d.Dropped != 1 {
		t.Fatalf("%+v", d)
	}
}

// Lo que el recolector ya tenía de un usuario no se reentrega mientras su credencial (una alta nueva) está pendiente.
func TestPendingNotRedelivers(t *testing.T) {
	const me = "agente-0197a00000007000800000000000a1b2"
	var calls atomic.Int32
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		if topic == "tonatiuh/agente/+/estado" {
			fakebroker.Publish(c, "tonatiuh/agente/"+me+"/estado", `{"v":1,"cpu":77}`)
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
	orders := func() reading.Orders { // al recibir, vigente; al entregar, ya dieron de alta otra y está pendiente
		or := reading.OrderAgent{User: me, Device: "0197a000-0000-7000-8000-00000000a1b2", Since: time.Now().Add(-time.Minute)}
		if calls.Add(1) > 1 {
			or = reading.OrderAgent{User: me, Device: or.Device, Pending: true}
		}
		return reading.Orders{Agents: []reading.OrderAgent{or}}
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
		t.Fatalf("reentregó lo de antes: %d %+v", calls.Load(), last)
	}
}
