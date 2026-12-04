package casa

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/mqtt/brokerfalso"
)

// Contrato 1.14: lo que publica un agente (agentes.yaml), y lo que no se toma.
func TestLeerAgente(t *testing.T) {
	ahora := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	d, err := leerAgente([]byte(`{"v":1,"enviado":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"encendido_h":30.2,"discos":[{"nombre":"C:","pct":63,"libre_gb":180}],"servicios":[{"nombre":"sshd","activo":true}],"so":{"nombre":"Windows 11 Pro","version":"10.0.26100"},"parches":{"pendientes":2,"revisado":"2026-12-02T06:00:00Z"},"otro":1}`), ahora)
	if err != nil || *d.CPU != 12.5 || *d.RAM != 41 || *d.EncendidoH != 30.2 || len(d.Discos) != 1 || *d.Discos[0].Pct != 63 || len(d.Servicios) != 1 || !d.Servicios[0].Activo ||
		d.SO != "Windows 11 Pro 10.0.26100" || *d.Parches != 2 || d.ParchesRevisado == nil || d.HoraRara {
		t.Fatalf("%+v %v", d, err)
	}
	for _, malo := range []string{``, `[]`, `{}`, `{"v":2}`, `{"cpu":1}`, `{"v":1,"cpu":"x"}`} {
		if _, err := leerAgente([]byte(malo), ahora); err == nil {
			t.Error("se tomó:", malo)
		}
	}
	d, _ = leerAgente([]byte(`{"v":1,"enviado":"2026-12-01T00:00:00Z","cpu":150,"ram":-1}`), ahora)
	if d.CPU != nil || d.RAM != nil || !d.HoraRara { // fuera de rango no se sabe; su hora muy lejos de la de la Pi se dice
		t.Fatalf("%+v", d)
	}
	var muchos []string
	for i := range 40 {
		muchos = append(muchos, fmt.Sprintf(`{"nombre":"s%d","activo":true}`, i))
	}
	d, _ = leerAgente([]byte(`{"v":1,"servicios":[`+strings.Join(muchos, ",")+`]}`), ahora)
	if len(d.Servicios) != 32 {
		t.Error(len(d.Servicios))
	}
}

// El módulo: solo los agentes que el núcleo conoce, un mensaje cada 30 s por agente, nada de más de 16 KB; lo tirado se cuenta.
func TestAgentesPorMQTT(t *testing.T) {
	const yo, otro = "agente-0197a00000007000800000000000a1b2", "agente-0197a00000007000800000000000ffff"
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		if tema != "tonatiuh/agente/+/estado" {
			return
		}
		brokerfalso.PublicarRetenido(c, "tonatiuh/agente/"+yo+"/estado", `{"v":1,"cpu":50}`) // viejo: se tira
		brokerfalso.Publicar(c, "tonatiuh/agente/"+yo+"/estado", `{"v":1,"cpu":10}`)
		brokerfalso.Publicar(c, "tonatiuh/agente/"+yo+"/estado", `{"v":1,"cpu":99}`)  // antes de 30 s: se tira
		brokerfalso.Publicar(c, "tonatiuh/agente/"+otro+"/estado", `{"v":1,"cpu":5}`) // no es de nadie
		brokerfalso.Publicar(c, "tonatiuh/agente/"+yo+"/estado", `{"v":1,"x":"`+strings.Repeat("a", 17<<10)+`"}`)
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	c, fin := context.WithTimeout(ctx, 2*time.Second)
	defer fin()
	var mu sync.Mutex
	var ultimo []lectura.DatosAgente
	m := Agentes{MQTT: mqtt.Opciones{Dir: l.Addr().String(), Usuario: "u", Contrasena: "p"}, Ahora: time.Now}
	ordenes := func() lectura.Ordenes {
		return lectura.Ordenes{Agentes: []lectura.AgenteOrden{{Usuario: yo, Equipo: "0197a000-0000-7000-8000-00000000a1b2"}}}
	}
	go func() { time.Sleep(400 * time.Millisecond); fin() }()
	m.Correr(c, ordenes, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			ultimo = d.([]lectura.DatosAgente)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if len(ultimo) != 1 || ultimo[0].Usuario != yo || ultimo[0].Equipo != "0197a000-0000-7000-8000-00000000a1b2" || *ultimo[0].CPU != 10 || ultimo[0].Descartados != 3 {
		t.Fatalf("%+v", ultimo)
	}
}

// correr un rato el módulo con un solo agente y lo que el broker le manda al suscribirse; devuelve lo último que entregó.
func correrAgente(t *testing.T, orden lectura.AgenteOrden, mensaje string) lectura.DatosAgente {
	t.Helper()
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		if tema == "tonatiuh/agente/+/estado" {
			brokerfalso.Publicar(c, "tonatiuh/agente/"+orden.Usuario+"/estado", mensaje)
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	c, fin := context.WithTimeout(ctx, 2*time.Second)
	defer fin()
	var mu sync.Mutex
	var ultimo []lectura.DatosAgente
	m := Agentes{MQTT: mqtt.Opciones{Dir: l.Addr().String(), Usuario: "u", Contrasena: "p"}, Ahora: time.Now}
	go func() { time.Sleep(400 * time.Millisecond); fin() }()
	m.Correr(c, func() lectura.Ordenes { return lectura.Ordenes{Agentes: []lectura.AgenteOrden{orden}} }, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			ultimo = d.([]lectura.DatosAgente)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if len(ultimo) != 1 {
		t.Fatalf("%+v", ultimo)
	}
	return ultimo[0]
}

// Revisión de 1.16 (salida c): nada se decide con el reloj del agente. Uno con la hora una hora atrasada, después del acuse de su
// credencial, cuenta con la hora de la Pi y el aviso de hora rara.
func TestAgenteConElRelojAtrasadoCuenta(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	atrasado := time.Now().UTC().Add(-time.Hour)
	d := correrAgente(t, lectura.AgenteOrden{Usuario: yo, Equipo: "0197a000-0000-7000-8000-00000000a1b2", Desde: time.Now().Add(-time.Minute)},
		`{"v":1,"cpu":77,"enviado":"`+atrasado.Format(time.RFC3339)+`"}`)
	if d.CPU == nil || *d.CPU != 77 || !d.HoraRara || time.Since(d.Leido) > time.Minute {
		t.Fatalf("%+v", d)
	}
}

// Revisión de 1.16 (salida c): entre el alta y el acuse del host (mosquitto todavía no aplica la credencial), lo que llegue de ese
// usuario se tira y se cuenta: puede ser del revocado, o su retenido de antes de la baja llegado sin marca.
func TestEntreAltaYAcuseSeTira(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	d := correrAgente(t, lectura.AgenteOrden{Usuario: yo, Equipo: "0197a000-0000-7000-8000-00000000a1b2", Pendiente: true}, `{"v":1,"cpu":77}`)
	if d.CPU != nil || !d.Leido.IsZero() || d.Descartados != 1 {
		t.Fatalf("%+v", d)
	}
}

// Revisión de 1.16: lo que el recolector ya tenía de un usuario no se reentrega mientras su credencial (una alta nueva) está pendiente.
func TestPendienteNoReentrega(t *testing.T) {
	const yo = "agente-0197a00000007000800000000000a1b2"
	var llamadas atomic.Int32
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		if tema == "tonatiuh/agente/+/estado" {
			brokerfalso.Publicar(c, "tonatiuh/agente/"+yo+"/estado", `{"v":1,"cpu":77}`)
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	c, fin := context.WithTimeout(ctx, 2*time.Second)
	defer fin()
	var mu sync.Mutex
	var ultimo []lectura.DatosAgente
	m := Agentes{MQTT: mqtt.Opciones{Dir: l.Addr().String(), Usuario: "u", Contrasena: "p"}, Ahora: time.Now}
	ordenes := func() lectura.Ordenes { // al recibir, vigente; al entregar, ya dieron de alta otra y está pendiente
		o := lectura.AgenteOrden{Usuario: yo, Equipo: "0197a000-0000-7000-8000-00000000a1b2", Desde: time.Now().Add(-time.Minute)}
		if llamadas.Add(1) > 1 {
			o = lectura.AgenteOrden{Usuario: yo, Equipo: o.Equipo, Pendiente: true}
		}
		return lectura.Ordenes{Agentes: []lectura.AgenteOrden{o}}
	}
	go func() { time.Sleep(400 * time.Millisecond); fin() }()
	m.Correr(c, ordenes, func(d any, err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			ultimo = d.([]lectura.DatosAgente)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if llamadas.Load() < 2 || len(ultimo) != 1 || ultimo[0].CPU != nil || !ultimo[0].Leido.IsZero() {
		t.Fatalf("reentregó lo de antes: %d %+v", llamadas.Load(), ultimo)
	}
}
