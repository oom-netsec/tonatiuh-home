package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
func id(n int) string  { return fmt.Sprintf("0197a000-0000-7000-8000-%012d", n) }

type bench struct {
	t    *testing.T
	v    *LiveHub
	s    *series.Series
	now  time.Time
	av   []string
	open func() *LiveHub
}

func f(v float64) *float64 { return &v }

var f64 = f

func newer(t *testing.T) *bench {
	t.Helper()
	x := &bench{t: t, now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	clock := func() time.Time { return x.now }
	d := t.TempDir()
	or, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Open(ctx, filepath.Join(d, "s.db"), migrations.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { or.Close(); b.Close() })
	inv, err := inventory.Open(ctx, or, auditlog.New(or, "", clock), clock, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	var eq []*inventory.Device
	n := 0
	adds := func(name, typ, watch, rule, ip string, turnsoff, quality bool) *inventory.Device {
		n++
		m := mac(n)
		e := &inventory.Device{ID: id(n), Name: name, Type: typ, Icon: typ, Stage: inventory.InUse, Monitoring: inventory.Monitoring{Type: watch, PurposeToTurnsoff: turnsoff, Quality: quality},
			Interfaces: []inventory.Interface{{ID: id(100 + n), MAC: &m, IPMode: "dhcp"}}}
		if rule != "" {
			e.NetworkRole.Rule = &rule
		}
		if ip != "" {
			e.Interfaces[0].IPMode, e.Interfaces[0].ExpectedIP = "fija", &ip
		}
		eq = append(eq, e)
		return e
	}
	adds("Simple", "tv", "ping", "", "192.0.2.1", false, false)           // 1
	adds("Apagable", "tv", "ping", "", "192.0.2.2", true, false)          // 2
	adds("Calidad", "modem", "ping", "", "192.0.2.3", false, true)        // 3
	adds("Switch", "switch", "ping", "switch", "192.0.2.4", false, false) // 4
	k := 1
	adds("Cámara", "dvr", "fuente", "camaras", "192.0.2.5", false, false).Streams = []inventory.Stream{{Type: "dahua", Channel: &k, Secret: "puesto"}, {Type: "dahua", Channel: func() *int { k := 2; return &k }()}} // 5
	adds("PC", "computadora", "fuente", "computadora", "", false, false)                                                                                                                                              // 6
	adds("HP", "impresora", "ping", "impresora", "192.0.2.7", false, false)                                                                                                                                           // 7
	adds("Pi", "servidor", "ninguna", "fijo", "", false, false)                                                                                                                                                       // 8
	adds("Internet", "internet", "fuente", "internet", "", false, false)                                                                                                                                              // 9
	adds("Nada", "iot", "ninguna", "", "", false, false)                                                                                                                                                              // 10
	adds("DHCP", "tv", "ping", "", "", false, false)                                                                                                                                                                  // 11
	e := adds("EWC", "controlador", "ping", "", "192.0.2.12", false, false)                                                                                                                                           // 12
	e.NetworkRole.SyslogSender = true
	adds("Lazo", "tv", "ping", "", "127.0.0.1", false, false) // 13: nunca se vigila a sí misma
	if err := inv.Import(ctx, inventory.Actor{}, inventory.Import{Devices: eq, Network: inventory.Network{Prefix: "192.0.2.0/24", DHCPSince: "192.0.2.71", Until: 80}, Diagram: inventory.Diagram{ID: "principal"}}); err != nil {
		t.Fatal(err)
	}
	if x.s, err = series.Open(ctx, b, clock, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	x.open = func() *LiveHub {
		v, err := New(ctx, x.s, inv.Snapshot, clock, slog.New(slog.DiscardHandler), Notices{
			State:   func(e, s string, _ time.Time) { x.av = append(x.av, "estado "+e[len(e)-2:]+" "+s) },
			Traffic: func(time.Time, []reading.Port) { x.av = append(x.av, "trafico") }, Network: func(e series.Event) { x.av = append(x.av, e.Type) },
			Change: func(q string) { x.av = append(x.av, "cambio "+q) }, Source: func(and Source) { x.av = append(x.av, "fuente "+and.ID+" "+and.State) }})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x.v = x.open()
	return x
}

func (x *bench) batch(source string, d any, e string) (reading.Orders, error) {
	j, _ := json.Marshal(d)
	if e != "" {
		j = nil
	}
	return x.v.Receive(ctx, reading.Batch{Source: source, When: x.now, EveryS: 60, Data: j, Error: e})
}

func (x *bench) sends(source string, d any) reading.Orders {
	x.t.Helper()
	or, err := x.batch(source, d, "")
	if err != nil {
		x.t.Fatal(source, err)
	}
	return or
}

func (x *bench) is(n int, w string) {
	x.t.Helper()
	if e, _ := x.v.State(id(n)); e != w {
		x.t.Errorf("equipo %d: %s, se esperaba %s", n, e, w)
	}
}

func probe(n int, ok bool, ms, loss float64) reading.Probe {
	s := reading.Probe{Device: id(n), OK: ok, LossPct: loss}
	if ok {
		s.LatencyMs = f(ms)
	}
	return s
}

func TestStates(t *testing.T) {
	x := newer(t)
	for n := range 10 {
		if n+1 != 8 {
			x.is(n+1, "desconocido") // sin datos no se inventa que cayó
		}
	}
	x.sends(reading.Probes, []reading.Probe{probe(1, true, 1, 0), probe(2, false, 0, 100), probe(3, true, 200, 0), probe(4, true, 1, 0), probe(7, true, 1, 0)})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(20), Temperature: f(50)})
	x.sends(reading.Printer, reading.PrinterData{State: "lista"})
	x.sends(reading.Cameras, []reading.CameraData{{Stream: id(5) + "-1", OK: true}, {Stream: id(5) + "-2"}})
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f(1), Read: x.now})
	x.sends(reading.Internet, reading.InternetData{Online: true, Modem: true, LatencyMs: f(10), LossPct: f(0)})
	for n, w := range map[int]string{1: "ok", 2: "aviso", 3: "aviso", 4: "ok", 5: "aviso", 6: "ok", 7: "ok", 8: "ok", 9: "ok", 10: "desconocido"} {
		x.is(n, w)
	}
	x.sends(reading.Probes, []reading.Probe{probe(1, false, 0, 100), probe(3, true, 5, 33), probe(4, true, 1, 0), probe(7, false, 0, 100)})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(90)})
	x.sends(reading.Cameras, []reading.CameraData{})
	x.sends(reading.Internet, reading.InternetData{Modem: true})
	for n, w := range map[int]string{1: "caido", 3: "aviso", 4: "aviso", 5: "caido", 7: "aviso", 9: "caido"} {
		x.is(n, w)
	}
	x.sends(reading.Probes, []reading.Probe{probe(4, false, 0, 100)})
	x.is(4, "caido")
	x.now = x.now.Add(11 * time.Minute)
	x.v.Watch()
	x.is(1, "desconocido") // las sondas dejaron de llegar: ya no se sabe
	x.is(6, "desconocido") // y a la PC ya nadie la escucha
	for range 11 {
		x.sends(reading.PC, reading.PCData{MAC: mac(6)})
		x.now = x.now.Add(time.Minute)
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6)})
	x.is(6, "caido")
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	v := x.open() // el estado y su «desde» sobreviven a un reinicio
	if e, d := v.State(id(6)); e != "caido" || d == nil || !d.Equal(x.now) {
		t.Fatal(e, d)
	}
}

// Tras reiniciar con la PC apagada: pasado el tiempo de espera es caída, o aviso si se apaga a propósito. Sin quien escuche no se sabe.
func TestOffComputerSinceStart(t *testing.T) {
	x := newer(t)
	quiet := reading.PCData{MAC: mac(6)}
	for range 9 {
		x.sends(reading.PC, quiet)
		x.is(6, "desconocido")
		x.now = x.now.Add(time.Minute)
	}
	x.now = x.now.Add(2 * time.Minute)
	x.sends(reading.PC, quiet)
	x.is(6, "caido")
	if _, there := x.v.Snapshot().PC(x.v.inv().Device(id(6))); there {
		t.Error("no hay datos que mostrar")
	}
	e := x.v.inv().Device(id(6))
	f, fu := x.v.Snapshot(), map[string]Source{reading.PC: {State: "ok"}}
	tolerated, alone := *e, *e
	tolerated.Monitoring.PurposeToTurnsoff = true
	alone.Monitoring.Type = "ninguna"
	if n := stateOf(&tolerated, f, fu, x.now); n != "aviso" {
		t.Error("se apaga a propósito:", n)
	}
	if n := stateOf(&alone, f, fu, x.now); n != "desconocido" {
		t.Error("sin vigilar:", n)
	}
	if n := stateOf(e, f, map[string]Source{reading.PC: {State: "caido"}}, x.now); n != "desconocido" {
		t.Error("nadie escucha:", n)
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.is(6, "ok")
	x.sends(reading.PC, quiet)
	if d, there := x.v.Snapshot().PC(e); !there || d.CPU == nil {
		t.Error("callarse un rato no borra lo último que dijo")
	}
	x.is(6, "ok")
}

// Dada de alta en la interfaz (sin regla) y vigilada por su fuente: su estado sale de lo que reporta. Con ping, del ping.
func TestComputerWithoutRuleHasState(t *testing.T) {
	x := newer(t)
	e := *x.v.inv().Device(id(6))
	e.NetworkRole.Rule = nil
	fu := map[string]Source{reading.PC: {State: "ok"}, reading.Probes: {State: "ok"}}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	is := func(what, w string) {
		t.Helper()
		if n := stateOf(&e, x.v.Snapshot(), fu, x.now); n != w {
			t.Errorf("%s: %s, se esperaba %s", what, n, w)
		}
	}
	is("reportó", "ok")
	x.now = x.now.Add(11 * time.Minute)
	is("se calló", "caido")
	e.Monitoring.Type = "ping"
	x.sends(reading.Probes, []reading.Probe{probe(6, true, 1, 0)})
	is("por ping", "ok")
	other := "en_linea"
	e.Monitoring.Type, e.NetworkRole.Rule = "fuente", &other
	is("con otra regla", "desconocido")
}

// La PC habla, se calla y además se pierde el broker: sin quien escuche no se sabe, y al volver el reloj empieza de cero.
func TestComputerAndDownBroker(t *testing.T) {
	x := newer(t)
	quiet := reading.PCData{MAC: mac(6)}
	pass := func(n int, silence bool) {
		for range n {
			x.now = x.now.Add(time.Minute)
			if silence {
				x.sends(reading.PC, quiet)
			} else {
				x.v.Watch()
			}
		}
	}
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.is(6, "ok")
	pass(11, true)
	x.is(6, "caido") // hablaba, se escucha y calla
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	pass(20, false)
	x.is(6, "desconocido") // el que se cayó es el broker
	pass(1, true)
	x.is(6, "desconocido") // volvió el broker: aún no pasa el tiempo de espera
	pass(9, true)
	x.is(6, "desconocido")
	pass(2, true)
	x.is(6, "caido")
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	x.is(6, "ok")
}

// Callada desde las 12:00 y broker caído 8 horas: el tiempo sin escuchar no cuenta como silencio.
func TestSilenceAccountOnlyListening(t *testing.T) {
	for what, cut := range map[string]func(*bench){
		"sin lotes":    func(x *bench) { x.now = x.now.Add(8 * time.Hour) },
		"con su error": func(x *bench) { x.now = x.now.Add(2 * time.Minute); x.batch(reading.PC, nil, "sin conexión") },
	} {
		x := newer(t)
		quiet := reading.PCData{MAC: mac(6)}
		for range 9 {
			x.sends(reading.PC, quiet)
			x.now = x.now.Add(time.Minute)
		}
		cut(x)
		for k := range 11 {
			x.now = x.now.Add(time.Minute)
			x.sends(reading.PC, quiet)
			if e, _ := x.v.State(id(6)); e != "desconocido" {
				t.Fatalf("%s, minuto %d: %s", what, k, e)
			}
		}
		x.now = x.now.Add(time.Minute)
		x.sends(reading.PC, quiet)
		x.is(6, "caido")
	}
}

// Sin vigilar nunca es una caída, aunque antes hablara.
func TestComputerWithoutWatch(t *testing.T) {
	x := newer(t)
	e := *x.v.inv().Device(id(6))
	e.Monitoring.Type = "ninguna"
	x.sends(reading.PC, reading.PCData{MAC: mac(6), Read: x.now})
	x.now = x.now.Add(time.Hour)
	if n := stateOf(&e, x.v.Snapshot(), map[string]Source{reading.PC: {State: "ok"}}, x.now); n != "desconocido" {
		t.Error(n)
	}
}

// Habla, pero no se le entiende: está viva, y la fuente dice qué pasa.
func TestUnreadableComputer(t *testing.T) {
	x := newer(t)
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f64(1), Read: x.now})
	for range 30 {
		x.now = x.now.Add(time.Minute)
		j, _ := json.Marshal(reading.PCData{MAC: mac(6), Read: x.now})
		if _, err := x.v.Receive(ctx, reading.Batch{Source: reading.PC, When: x.now, EveryS: 60, Data: j, Error: "estado ilegible"}); err != nil {
			t.Fatal(err)
		}
	}
	x.is(6, "ok")
	if and := x.v.Sources()[0]; and.State != "aviso" || and.Error == nil || *and.Error != "estado ilegible" {
		t.Errorf("%+v", and)
	}
	if d, _ := x.v.Snapshot().PC(x.v.inv().Device(id(6))); d.CPU != nil || !d.Read.Equal(x.now) {
		t.Errorf("%+v", d)
	}
}

// El puerto de salida cambia en cada intento: no es otra noticia.
func TestSourceNotRepeatsByPort(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	x.av = nil
	for _, e := range []string{"read tcp 192.0.2.9:41234->192.0.2.1:1883: i/o timeout", "read tcp 192.0.2.9:55001->192.0.2.1:1883: i/o timeout", "read udp [2001:db8::9]:5000->[2001:db8::1]:53: i/o timeout", "read udp [2001:db8::9]:5001->[2001:db8::1]:53: i/o timeout"} {
		x.batch(reading.Host, nil, e)
	}
	n := 0
	for _, a := range x.av {
		if strings.HasPrefix(a, "fuente host") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d avisos", n)
	}
	if and := x.v.Sources()[0]; *and.Error != "read udp [2001:db8::1]:53: i/o timeout" {
		t.Error(*and.Error)
	}
}

// El porcentaje recuerda 10 min; el estado, solo lo reciente.
func TestInternetRecoversSoon(t *testing.T) {
	x := newer(t)
	for _, p := range []struct {
		ten, already float64
		w            string
	}{{0, 0, "ok"}, {10, 33.3, "aviso"}, {10, 0, "ok"}, {3.3, 11.1, "ok"}, {6.7, 11.1, "aviso"}} {
		x.sends(reading.Internet, map[string]any{"enLinea": true, "modem": true, "latenciaMs": 10, "perdidaPct": p.ten, "perdidaRecientePct": p.already})
		x.is(9, p.w)
	}
}

func TestVoltageOfHost(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	if slices.Contains(x.s.Keys(), "host.bajo_voltaje") {
		t.Error("lo que no se pudo leer no es un cero")
	}
	x.sends(reading.Host, reading.HostData{Undervoltage: new(true)})
	if l, err := x.s.Metric(ctx, "host.bajo_voltaje", x.now.Unix()-10, x.now.Unix()+10); err != nil || len(l) != 1 || l[0].V != 1 {
		t.Error(l, err)
	}
}

func TestSources(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	if _, err := x.batch(reading.Switch, nil, "SNMP: no contesta"); err != nil {
		t.Fatal(err)
	}
	state := func() (r []string) {
		for _, and := range x.v.Sources() {
			r = append(r, and.ID+" "+and.State)
		}
		return
	}
	if e := state(); !slices.Equal(e, []string{"host ok", "switch caido"}) {
		t.Fatal(e)
	}
	if x.v.Snapshot().Switch != nil {
		t.Fatal("un error no es una lectura vacía")
	}
	x.now = x.now.Add(4 * time.Minute)
	x.batch(reading.Host, nil, "falló")
	if e := state(); e[0] != "host aviso" {
		t.Fatal(e)
	}
	x.now = x.now.Add(10 * time.Minute)
	if e := state(); e[0] != "host caido" {
		t.Fatal(e)
	}
}

// Quien mira la página se entera de por qué falla, aunque el estado siga igual.
func TestSourceWarnsIfChangesError(t *testing.T) {
	x := newer(t)
	x.sends(reading.Host, reading.HostData{})
	notices := func() (n int) {
		for _, a := range x.av {
			if strings.HasPrefix(a, "fuente host") {
				n++
			}
		}
		return
	}
	for i, p := range []struct {
		error string
		n     int
	}{{"sin conexión", 1}, {"sin conexión", 2}, {"rechazada", 3}, {"rechazada", 3}} {
		if _, err := x.batch(reading.Host, nil, p.error); err != nil {
			t.Fatal(err)
		}
		if n := notices(); n != p.n {
			t.Errorf("paso %d (%s): %d avisos, se esperaban %d", i, p.error, n, p.n)
		}
	}
}

func TestInvalidRejects(t *testing.T) {
	x := newer(t)
	for i, l := range []reading.Batch{{Source: "otra", When: x.now}, {Source: reading.Host, When: x.now.Add(time.Hour)}, {Source: reading.Host, When: x.now.Add(-3 * time.Hour)},
		{Source: reading.Host, When: x.now, Data: []byte(`{"deMas":1}`)}, {Source: reading.Host, When: x.now, Data: []byte(`x`)}, {Source: reading.Host, When: x.now},
		{Source: reading.WiFi, When: x.now, Data: []byte(`{"clientes":[{"mac":"x","ap":"N"}],"aps":[]}`)}} {
		if _, err := x.v.Receive(ctx, l); fault.De(err) == nil || fault.De(err).HTTP != 400 {
			t.Error(i, err)
		}
	}
}

func TestOrders(t *testing.T) {
	x := newer(t)
	x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(11), IP: "192.0.2.111", AP: "N"}, {MAC: mac(1), IP: "192.0.2.99", AP: "N"}}})
	x.v.Live(true)
	or := x.sends(reading.Host, reading.HostData{})
	ip := map[string]string{}
	for _, and := range or.Targets {
		ip[and.Device] = and.IP
	}
	if ip[id(11)] != "192.0.2.111" || ip[id(1)] != "192.0.2.1" || ip[id(2)] != "192.0.2.2" {
		t.Fatal("sin IP fija se vigila donde está ahora; con ella, la que debe tener", ip)
	}
	if _, there := ip[id(13)]; there || len(ip) != 7 || !or.Live {
		t.Fatal(ip)
	}
	if len(or.Senders) != 1 || or.Senders[0] != (reading.Sender{IP: "192.0.2.12", Name: "ewc"}) {
		t.Fatal(or.Senders)
	}
	if len(or.Cameras) != 2 || or.Cameras[1].Stream != id(5)+"-2" || or.Cameras[1].Channel != 2 {
		t.Fatal(or.Cameras)
	}
	if or.Cameras[0].NoSecret || !or.Cameras[1].NoSecret { // Sin la contraseña puesta, el recolector no usa la guardada
		t.Fatal("sinSecreto:", or.Cameras)
	}
}

func TestOutagesOfInternet(t *testing.T) {
	x := newer(t)
	step := func(in, modem bool) {
		x.sends(reading.Internet, reading.InternetData{Online: in, Modem: modem})
		x.now = x.now.Add(time.Minute)
	}
	step(true, true)
	step(false, true)
	if x.v.OutageInProgress() == nil {
		t.Fatal("hay una en curso")
	}
	step(false, true)
	step(false, true)
	step(true, true)
	step(false, false) // ni el módem: no es de Proveedor
	step(true, true)
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	c, err := x.s.Outages(ctx, 0)
	if err != nil || len(c) != 1 || c[0].End-c[0].Start != 180 || x.v.OutageInProgress() != nil {
		t.Fatal(c, err)
	}
	step(false, true) // una lectura mala y luego horas sin recolector: no es una caída de horas
	x.now = x.now.Add(5 * time.Hour)
	if x.v.OutageInProgress() != nil {
		t.Fatal("dejó de medirse: no se sabe")
	}
	step(true, true)
	for range 60 {
		step(false, true)
	}
	x.s.Empty(ctx, true)
	x.v = x.open() // el núcleo se reinicia a media caída
	for range 59 {
		step(false, true)
	}
	step(true, true)
	x.s.Empty(ctx, true)
	if c, _ = x.s.Outages(ctx, 0); len(c) != 2 || c[0].End-c[0].Start != 119*60 {
		t.Fatal(c)
	}
}

func TestMetricsAndNotices(t *testing.T) {
	x := newer(t)
	n := func(v int64) *int64 { return &v }
	u := 40
	x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), AP: "N"}}, APs: []reading.AP{{Name: "N", Radios: []reading.Radio{{Band: "5 GHz", On: true, ChannelUse: &u}, {Band: "2.4 GHz"}}}}})
	x.sends(reading.Switch, reading.SwitchData{CPU: f(1), Ports: []reading.Port{{Port: "Gi0/9", State: "arriba", InBps: n(1), OutBps: n(2), Seconds: 60, PoE: &reading.PoE{State: "entregando", Watts: 9}}}})
	x.sends(reading.Usage, reading.UsageData{DownloadBps: 1})
	x.sends(reading.Speed, reading.SpeedData{DownloadMbps: 1})
	x.sends(reading.Probes, []reading.Probe{probe(3, true, 5, 0), {Device: "borrado", OK: true}})
	x.sends(reading.PC, reading.PCData{MAC: mac(6), CPU: f(1), RAM: f(2), Read: x.now})
	k := x.s.Keys()
	for _, w := range []string{"ap.N.clientes", "ap.N.5.uso_canal", "sw.cpu", "sw.Gi0/9.poe_uso_w", "sw.Gi0/9.entrada", "net.consumo_bajada", "net.bajada", "eq." + id(3) + ".latencia", "pc." + id(6) + ".cpu"} {
		if !slices.Contains(k, w) {
			t.Error("falta", w)
		}
	}
	for _, w := range []string{"trafico", "nuevo", "conecta", "cambio internet", "cambio resumen", "fuente ewc ok", "estado 03 ok"} {
		if !slices.Contains(x.av, w) {
			t.Error("no avisó", w, x.av)
		}
	}
}

// Con dos IP en la misma MAC (o una vieja) se vigila la que debe tener; verse solo en otra es un aviso, nunca una caída.
func TestExpectedIpSends(t *testing.T) {
	x := newer(t)
	sw := func(port bool, ips ...string) map[string]any {
		d := map[string]any{"vlans": []int{}, "puertos": []any{}, "arp": map[string]string{mac(1): ips[len(ips)-1]}}
		if port {
			d["puertos"] = []reading.Port{{Port: "Gi0/1", N: 1, State: "arriba", MACs: []reading.MACPort{{MAC: mac(1), IP: ips[len(ips)-1]}}}}
		}
		if len(ips) > 1 {
			d["ips"] = map[string][]string{mac(1): ips}
		}
		return d
	}
	watches := func(what string, or reading.Orders) {
		t.Helper()
		for _, and := range or.Targets {
			if and.Device == id(1) && and.IP != "192.0.2.1" {
				t.Error(what, and.IP)
			}
		}
	}
	watches("solo se ve la otra", x.sends(reading.Switch, sw(true, "192.0.2.155")))
	x.sends(reading.Probes, []reading.Probe{{Device: id(1)}})
	x.is(1, "aviso")
	x.sends(reading.Switch, sw(false, "192.0.2.155")) // la tabla ARP recuerda horas: no prueba que esté
	x.is(1, "caido")
	watches("tiene las dos", x.sends(reading.Switch, sw(true, "192.0.2.1", "192.0.2.155")))
	if f := x.v.Snapshot(); f.Switch.ARP[mac(1)] != "192.0.2.1" || f.Switch.Ports[0].MACs[0].IP != "192.0.2.1" {
		t.Error(f.Switch.ARP, f.Switch.Ports)
	}
	x.is(1, "caido") // está en la suya y no contesta
	x.sends(reading.Probes, []reading.Probe{{Device: id(1), OK: true}})
	x.is(1, "ok")
}

// La que se inventa sin DHCP, la de multidifusión y la de otra red no son la IP de nadie, ni pisan la buena.
func TestIpImpossible(t *testing.T) {
	x := newer(t)
	e := x.v.inv().Device(id(11))
	with := func(ip string) string {
		x.now = x.now.Add(time.Minute)
		x.sends(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(11), IP: ip, AP: "Norte"}}})
		return x.v.IPOf(e)
	}
	for _, ip := range []string{"192.0.2.69", "169.254.81.24", "224.0.0.5", "198.51.100.7", "0.0.0.0", "fe80::1", ""} {
		if r := with(ip); r != "192.0.2.69" {
			t.Error(ip, r)
		}
	}
	x.sends(reading.Switch, map[string]any{"vlans": []int{}, "puertos": []any{}, "arp": map[string]string{mac(11): "169.254.81.24"}})
	if r := x.v.IPOf(e); r != "192.0.2.69" || x.s.SeenAll()[mac(11)].IP != "192.0.2.69" {
		t.Error("ARP", r)
	}
}

func TestSpeedSurvivesToARestart(t *testing.T) {
	x := newer(t)
	if x.v.Snapshot().Speed != nil {
		t.Fatal()
	}
	x.sends(reading.Speed, reading.SpeedData{DownloadMbps: 300, UploadMbps: 90})
	if err := x.s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if f := x.open().Snapshot(); f.Speed == nil || f.Speed.DownloadMbps != 300 || f.Speed.UploadMbps != 90 || !f.SpeedIn.Equal(x.now) {
		t.Fatalf("%+v %v", f.Speed, f.SpeedIn)
	}
}

// Un fallo aislado no cambia el color de la fuente; dos seguidos, o una lectura a medias, sí.
func TestAIsolatedFailedNotIsWarning(t *testing.T) {
	x := newer(t)
	is := func(what, w string) {
		t.Helper()
		for _, f := range x.v.Sources() {
			if f.ID == reading.Usage && f.State != w {
				t.Errorf("%s: %s", what, f.State)
			}
		}
	}
	failure := func() { x.now = x.now.Add(time.Minute); x.batch(reading.Usage, nil, "EOF") }
	failure()
	is("nunca ha leído", "caido")
	x.sends(reading.Usage, reading.UsageData{})
	failure()
	is("una", "ok")
	failure()
	is("dos seguidas", "aviso")
	x.now = x.now.Add(time.Minute)
	x.sends(reading.Usage, reading.UsageData{})
	is("se repuso", "ok")
	j, _ := json.Marshal(reading.UsageData{})
	x.v.Receive(ctx, reading.Batch{Source: reading.Usage, When: x.now, EveryS: 60, Data: j, Error: "a medias"})
	is("a medias", "aviso")
	x.sends(reading.Usage, reading.UsageData{})
	x.v.Receive(ctx, reading.Batch{Source: reading.Usage, When: x.now, EveryS: 4 * 3600, Error: "EOF"})
	is("la siguiente es en horas", "aviso")
	x.sends(reading.Bambu, reading.BambuData{})
	x.batch(reading.Bambu, nil, "rechazada")
	if and := x.v.Sources()[0]; and.ID != reading.Bambu || and.State != "aviso" || and.Error == nil {
		t.Errorf("no lo repite: %+v", and)
	}
}

// Audit 0.3: a neighbor network's name is whatever someone else broadcasts: it arrives without control characters and at most 32
// bytes (an SSID's limit) before it is stored or shown.
func TestSsidCleanNeighbor(t *testing.T) {
	x := newer(t)
	x.sends(reading.Neighbors, []reading.Neighbor{{MAC: mac(50), SSID: "red\n\x1b[2Jajena" + strings.Repeat("x", 40), RSSI: -60, AP: "Norte", Band: "2.4 GHz", Channel: 6}})
	v := x.v.Snapshot().Neighbors
	if len(v) != 1 || strings.ContainsAny(v[0].SSID, "\n\x1b") || len(v[0].SSID) > 32 || !strings.HasPrefix(v[0].SSID, "red[2Jajena") {
		t.Fatalf("%+v", v)
	}
}

// Audit 0.3: the computers' maps were never emptied: a MAC that stops publishing (the block changed, the computer is gone) stayed
// forever. After a day without saying anything, it leaves.
func TestPcsThatAlreadyNotTalkLeave(t *testing.T) {
	x := newer(t)
	x.sends(reading.PC, reading.PCData{MAC: mac(60), CPU: new(1.0), Read: x.now})
	x.now = x.now.Add(25 * time.Hour)
	x.sends(reading.PC, reading.PCData{MAC: mac(61), CPU: new(2.0), Read: x.now})
	f := x.v.Snapshot()
	if _, there := f.PCs[mac(60)]; there || len(f.PCs) != 1 {
		t.Fatalf("%+v", f.PCs)
	}
	if _, there := f.ListenPCs[mac(60)]; there {
		t.Fatalf("%+v", f.ListenPCs)
	}
}
