package series

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
)

var ctx = context.Background()

const t0 = int64(1_800_000_000) / 3600 * 3600

func nueva(t *testing.T) (*Series, func() *Series, *int64) {
	t.Helper()
	ruta, ahora := filepath.Join(t.TempDir(), "s.db"), t0
	b, err := base.Abrir(ctx, ruta, migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	reloj := func() time.Time { return time.Unix(ahora, 0) }
	abrir := func() *Series {
		s, err := Abrir(ctx, b, reloj, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return abrir(), abrir, &ahora
}

func filas(t *testing.T, s *Series, tabla string) (n int) {
	t.Helper()
	if err := s.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tabla).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMetricaSeGuardaSoloSiCambia(t *testing.T) {
	s, _, _ := nueva(t)
	for i := range int64(60) {
		v := 20.0
		if i >= 30 {
			v = 30
		}
		if err := s.Metricas(t0+i*60, map[string]float64{"sw.cpu": v + float64(i%2)}); err != nil {
			t.Fatal(err)
		}
		if err := s.Vaciar(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := filas(t, s, "metricas"); n != 2 {
		t.Fatalf("filas=%d", n)
	}
	m, err := s.Metrica(ctx, "sw.cpu", t0, t0+3600)
	want := []Tramo{{t0, t0 + 29*60, 20, t0 + 30*60}, {t0 + 30*60, t0 + 59*60, 30, 0}}
	if err != nil || !reflect.DeepEqual(m, want) {
		t.Fatalf("%v %v", m, err)
	}
	for range 20 {
		if err := s.Metricas(t0+7200, map[string]float64{"sw.inventada": 1, "sw.temperatura": 5}); err == nil {
			t.Fatal("aceptó una métrica que nadie usa")
		}
		if m, _ := s.Metrica(ctx, "sw.temperatura", t0+7200, t0+7300); len(m) != 1 {
			t.Fatal("una que sobra se llevó a las demás")
		}
	}
}

func TestHuecoCortaElTramo(t *testing.T) {
	s, _, _ := nueva(t)
	for _, ts := range []int64{t0, t0 + 60, t0 + 60 + 600} {
		s.Metricas(ts, map[string]float64{"sw.cpu": 5})
	}
	m, _ := s.Metrica(ctx, "sw.cpu", t0, t0+3600)
	s.Vaciar(ctx, true)
	m2, _ := s.Metrica(ctx, "sw.cpu", t0, t0+3600)
	if len(m2) != 2 || m2[0].Hasta != t0+60 {
		t.Fatalf("%v %v", m, m2)
	}
}

func TestAlargarEscribePocasVeces(t *testing.T) {
	s, _, _ := nueva(t)
	escrituras := 0
	for i := range int64(60) {
		s.Metricas(t0+i*60, map[string]float64{"sw.cpu": 5})
		a := s.metricas["sw.cpu"].persistida
		s.Vaciar(ctx, false)
		if s.metricas["sw.cpu"].persistida != a {
			escrituras++
		}
	}
	if escrituras > 12 {
		t.Fatalf("%d escrituras en una hora sin cambios", escrituras)
	}
}

func cliente(mac, ap string, rssi int) lectura.Cliente {
	return lectura.Cliente{MAC: mac, AP: ap, SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: rssi, SNR: 30, Mbps: 300, IP: "192.0.2.10"}
}

const a1, a2 = "00:00:5e:00:53:01", "00:00:5e:00:53:02"

func tipos(e []Evento) (r []string) {
	for _, x := range e {
		r = append(r, x.Tipo)
	}
	return r
}

func TestEventosWiFiYReinicio(t *testing.T) {
	s, abrir, _ := nueva(t)
	espera := func(e []Evento, w ...string) {
		t.Helper()
		if !reflect.DeepEqual(tipos(e), w) {
			t.Fatalf("%v, se esperaba %v", tipos(e), w)
		}
	}
	espera(s.WiFi(t0, []lectura.Cliente{cliente(a1, "Norte", -50)}), "nuevo", "conecta")
	espera(s.WiFi(t0+60, []lectura.Cliente{cliente(a1, "Norte", -52)}))
	espera(s.WiFi(t0+120, []lectura.Cliente{cliente(a1, "Sur", -60)}), "roaming")
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	s = abrir() // reinicio: no se inventan «nuevo» ni «conecta»
	espera(s.WiFi(t0+180, []lectura.Cliente{cliente(a1, "Sur", -60)}))
	espera(s.WiFi(t0+240, nil), "desconecta")
	espera(s.WiFi(t0+300, []lectura.Cliente{cliente(a1, "Sur", -60)}), "conecta")
	s.Vaciar(ctx, true)
	ev, err := s.Eventos(ctx, FiltroEventos{Objetos: []string{a1}, Limite: 2})
	if err != nil || len(ev) != 2 || ev[0].Tipo != "conecta" || ev[1].Tipo != "desconecta" {
		t.Fatalf("%v %v", ev, err)
	}
	ev, _ = s.Eventos(ctx, FiltroEventos{Objetos: []string{a1}, Antes: ev[1].N, Limite: 10})
	if len(ev) != 3 || ev[0].Tipo != "roaming" {
		t.Fatalf("%v", ev)
	}
}

func TestClientesEn(t *testing.T) {
	s, _, _ := nueva(t)
	for i := range int64(10) {
		c := []lectura.Cliente{cliente(a1, "Norte", -50)}
		if i < 5 {
			c = append(c, cliente(a2, "Sur", -70))
		}
		s.WiFi(t0+i*60, c)
	}
	for _, guardado := range []bool{false, true} {
		if guardado {
			s.Vaciar(ctx, true)
		} else {
			s.Vaciar(ctx, false)
		}
		c, cuando, err := s.ClientesEn(ctx, t0+3*60+10, 150)
		if err != nil || len(c) != 2 || cuando != t0+3*60+10 && cuando != t0+3*60 {
			t.Fatalf("%v %d %v", c, cuando-t0, err)
		}
		c, _, _ = s.ClientesEn(ctx, t0+8*60, 150)
		if len(c) != 1 || c[0].MAC != a1 {
			t.Fatalf("%v", c)
		}
		if c, cuando, _ := s.ClientesEn(ctx, t0+3600, 150); len(c) != 0 || cuando != 0 {
			t.Fatal("inventó clientes sin lectura cercana")
		}
	}
	m, _ := s.DeCliente(ctx, a1, t0, t0+3600)
	var seg int64
	for _, x := range m {
		seg += x.Segundos(t0, t0+3600)
	}
	if seg != 600 {
		t.Fatalf("10 lecturas son 10 minutos, no %d s", seg)
	}
}

func entero(n int64) *int64 { return &n }

func TestEventosSwitch(t *testing.T) {
	s, abrir, _ := nueva(t)
	p := func(estado string, mbps int, poe string, macs ...string) lectura.Puerto {
		r := lectura.Puerto{Puerto: "Gi0/9", Estado: estado, Mbps: mbps, PoE: &lectura.PoE{Estado: poe}, Segundos: 60, EntradaBps: entero(800), SalidaBps: entero(1600), Errores: entero(1), Descartes: entero(2)}
		for _, m := range macs {
			r.MACs = append(r.MACs, lectura.MACPuerto{MAC: m, IP: "192.0.2.7"})
		}
		return r
	}
	no := func(string) bool { return false }
	if e := s.Switch(t0, []lectura.Puerto{p("arriba", 1000, "entregando")}, "Gi0/3", no); len(e) != 0 {
		t.Fatal("la primera lectura solo fija el punto de partida", e)
	}
	e := s.Switch(t0+60, []lectura.Puerto{p("arriba", 100, "entregando", a1)}, "Gi0/3", no)
	if !reflect.DeepEqual(tipos(e), []string{"velocidad", "mac_nueva"}) || *e[0].De != "1000" {
		t.Fatal(tipos(e))
	}
	s.Vaciar(ctx, true)
	s = abrir()
	e = s.Switch(t0+120, []lectura.Puerto{p("abajo", 0, "buscando")}, "Gi0/3", no)
	if !reflect.DeepEqual(tipos(e), []string{"puerto", "poe"}) {
		t.Fatal(tipos(e))
	}
	s.Vaciar(ctx, true)
	sum, err := s.SumaPuertos(ctx, t0, t0+3600)
	if err != nil || len(sum) != 1 || sum[0].Errores != 2 || sum[0].Bytes != 2400*120/8 {
		t.Fatalf("%+v %v", sum, err)
	}
	if v := s.Vistos()[a1]; v.Donde != "switch Gi0/9" {
		t.Fatalf("%+v", v)
	}
}

func TestEnVivoNoLlenaLaSD(t *testing.T) {
	s, _, _ := nueva(t)
	for i := range int64(60) { // 10 min leyendo cada 10 s
		s.Switch(t0+i*10, []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", Segundos: 10, EntradaBps: entero(100), SalidaBps: entero(0)}}, "", func(string) bool { return false })
	}
	s.Vaciar(ctx, true)
	if n := filas(t, s, "puertos_muestras"); n != 10 {
		t.Fatalf("filas=%d", n)
	}
}

func TestPorHoraYRetencion(t *testing.T) {
	s, _, ahora := nueva(t)
	for i := range int64(120) {
		v := 10.0
		if i >= 30 {
			v = 50
		}
		s.Metricas(t0+i*60, map[string]float64{"sw.cpu": v})
	}
	s.WiFi(t0, []lectura.Cliente{cliente(a1, "Norte", -50)})
	s.WiFi(t0+60, nil)
	*ahora = t0 + 7300
	for range 2 { // repetirlo no duplica
		if err := s.Mantener(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.MetricaHoras(ctx, "sw.cpu", t0, t0+7200)
	if err != nil || len(h) != 2 || h[0].Min != 10 || h[0].Max != 50 || math.Abs(h[0].Prom-30) > .01 || h[0].Segundos != 3600 {
		t.Fatalf("%+v %v", h, err)
	}
	*ahora = t0 + 31*Dia
	s.Mantener(ctx, false)
	if filas(t, s, "metricas") == 0 || filas(t, s, "muestras") == 0 {
		t.Fatal("podó sin confiar en la hora")
	}
	s.Mantener(ctx, true)
	if filas(t, s, "metricas") != 0 || filas(t, s, "muestras") != 0 || filas(t, s, "metricas_hora") != 2 || filas(t, s, "eventos") != 3 {
		t.Fatal("30 días crudo, 6 meses lo demás")
	}
	*ahora = t0 + 184*Dia
	s.Mantener(ctx, true)
	if filas(t, s, "metricas_hora") != 0 || filas(t, s, "eventos") != 0 || filas(t, s, "vistos") != 0 || len(s.Vistos()) != 0 {
		t.Fatal("pasó de 6 meses")
	}
}

func TestPromediosPonderados(t *testing.T) {
	s, _, _ := nueva(t)
	for i := range int64(10) {
		v := 0.0
		if i == 9 {
			v = 100
		}
		s.Metricas(t0+i*60, map[string]float64{"ap.Norte.5.uso_canal": v})
	}
	s.Vaciar(ctx, true)
	p, err := s.Promedios(ctx, "ap.*.uso_canal", t0)
	if err != nil || p["ap.Norte.5.uso_canal"] != 10 {
		t.Fatalf("%v %v", p, err)
	}
	if u, _ := Unidad("sw.Gi0/9.entrada"); u != "bit/s" {
		t.Fatal(u)
	}
}

func TestBaseOcupadaNoPierdeNiCrece(t *testing.T) {
	s, _, _ := nueva(t)
	s.Metricas(t0, map[string]float64{"sw.cpu": 1})
	cancelado, cancelar := context.WithCancel(ctx)
	cancelar()
	if s.Vaciar(cancelado, true) == nil {
		t.Fatal("no falló")
	}
	if err := s.Vaciar(ctx, true); err != nil || filas(t, s, "metricas") != 1 {
		t.Fatal("se perdió lo que no se pudo escribir", err)
	}
	for i := range int64(maxPendiente + 10) {
		s.mu.Lock()
		s.encolar("SELECT ?", i)
		s.mu.Unlock()
	}
	if len(s.pendientes) != maxPendiente || s.Descartadas != 10 {
		t.Fatal(len(s.pendientes), s.Descartadas)
	}
}

// Quien lee o recibe no espera a la SD: mientras otra escritura tiene la base, la memoria sigue libre, y lo que entra entonces no se pierde.
func TestEscribirNoDetieneALosQueLeen(t *testing.T) {
	s, _, _ := nueva(t)
	mac := "00:00:5e:00:53:01"
	ver := func(ts int64, puerto string) {
		s.Switch(ts, []lectura.Puerto{{Puerto: puerto, Estado: "arriba", Mbps: 1000, MACs: []lectura.MACPuerto{{MAC: mac}}}}, "", func(string) bool { return false })
	}
	ver(t0, "Gi0/1")
	ocupada, soltar := make(chan struct{}), make(chan struct{})
	go s.b.Tx(ctx, func(base.Consultor) error { close(ocupada); <-soltar; return nil })
	<-ocupada
	vaciado := make(chan error, 1)
	go func() { vaciado <- s.Vaciar(ctx, true) }()
	time.Sleep(100 * time.Millisecond) // ya espera la base
	leido := make(chan struct{})
	go func() { s.Vistos(); ver(t0, "Gi0/2"); close(leido) }()
	select {
	case <-leido:
	case <-time.After(2 * time.Second):
		t.Error("leer esperó a que se escribiera")
	}
	close(soltar)
	if err := <-vaciado; err != nil {
		t.Fatal(err)
	}
	<-leido
	if err := s.Vaciar(ctx, false); err != nil {
		t.Fatal(err)
	}
	var p string
	if err := s.b.Lee().QueryRowContext(ctx, "SELECT puerto FROM mac_puerto WHERE mac = ?", mac).Scan(&p); err != nil || p != "Gi0/2" {
		t.Error("el cambio que entró mientras se escribía no se guardó", p, err)
	}
}

func TestClavesQueSalenDeLoGuardado(t *testing.T) {
	s, _, reloj := nueva(t)
	for i := range int64(3) {
		*reloj += 60
		s.Switch(*reloj, []lectura.Puerto{{Puerto: "Gi0/5", Estado: "arriba", EntradaBps: entero(1), SalidaBps: entero(1), Errores: entero(0), Descartes: entero(10 * i), Segundos: 60}}, "", func(string) bool { return false })
		s.WiFi(*reloj, []lectura.Cliente{cliente("00:00:5e:00:53:01", "Norte", -50)})
	}
	for k, u := range map[string]string{"sw.Gi0/5.descartes": "paquetes/h", "wifi.00:00:5e:00:53:01.rssi": "dBm", "host.bajo_voltaje": "0/1"} {
		if x, hay := Unidad(k); !hay || x != u {
			t.Error(k, x, hay)
		}
	}
	for _, k := range []string{"wifi.x.rssi", "wifi.02:00:5E:00:00:01.rssi", "sw.Gi0/5.otro"} {
		if _, hay := Unidad(k); hay {
			t.Error(k)
		}
	}
	for _, k := range []string{"sw.Gi0/5.descartes", "wifi.00:00:5e:00:53:01.rssi"} {
		if !slices.Contains(s.Claves(), k) {
			t.Error("no se ofrece", k, s.Claves())
		}
	}
	antes := len(s.metricas)
	if err := s.Vaciar(ctx, true); err != nil || len(s.metricas) != antes || filas(t, s, "metricas") != 0 {
		t.Error("salen de lo que ya se guarda: ni una fila más", err)
	}
}

// Lo que no se midió no baja el promedio de señal ni cuenta como tiempo en una banda.
func TestSenalesSinMedicion(t *testing.T) {
	s, _, reloj := nueva(t)
	const a, b = "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	for _, v := range []int{-100, -50, -50} {
		*reloj += 60
		s.WiFi(*reloj, []lectura.Cliente{cliente(a, "Norte", v), cliente(b, "Norte", -100)})
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	l, err := s.Senales(ctx, t0)
	if err != nil || len(l) != 1 || l[0].MAC != a || l[0].Prom != -50 {
		t.Fatalf("%+v %v", l, err)
	}
}

// Lo no medido nunca se une con lo medido, en ningún sentido: ni se inventa una medición ni se pierde.
func TestLoNoMedidoNoSeUne(t *testing.T) {
	base := lectura.Cliente{MAC: "00:00:5e:00:53:01", AP: "Norte", SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: -97, SNR: 4, Mbps: 100}
	con := func(f func(*lectura.Cliente)) lectura.Cliente { c := base; f(&c); return c }
	for que, p := range map[string][2]lectura.Cliente{
		"rssi": {con(func(c *lectura.Cliente) { c.RSSI = lectura.SinSenal }), base},
		"snr":  {con(func(c *lectura.Cliente) { c.SNR = 0 }), base},
		"mbps": {con(func(c *lectura.Cliente) { c.Mbps = 0 }), base},
	} {
		for _, l := range [][2]lectura.Cliente{p, {p[1], p[0]}} {
			s, _, reloj := nueva(t)
			for _, c := range l {
				*reloj += 60
				s.WiFi(*reloj, []lectura.Cliente{c})
			}
			if err := s.Vaciar(ctx, true); err != nil {
				t.Fatal(err)
			}
			tr, err := s.DeCliente(ctx, base.MAC, t0, *reloj+1)
			if err != nil || len(tr) != 2 {
				t.Errorf("%s: %d tramos %v", que, len(tr), err)
			}
		}
	}
	s, _, reloj := nueva(t)
	for _, c := range []lectura.Cliente{base, con(func(c *lectura.Cliente) { c.RSSI, c.SNR, c.Mbps = -95, 6, 80 })} {
		*reloj += 60
		s.WiFi(*reloj, []lectura.Cliente{c})
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if tr, _ := s.DeCliente(ctx, base.MAC, t0, *reloj+1); len(tr) != 1 {
		t.Error("lo parecido y medido sí se junta", len(tr))
	}
}

// Solo una banda que se sabe cuenta como más rápida; que falte la señal no borra la banda.
func TestBandaRapida(t *testing.T) {
	s, _, reloj := nueva(t)
	m := func(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
	*reloj += 60
	s.WiFi(*reloj, []lectura.Cliente{
		{MAC: m(1), AP: "N", Banda: "5 GHz", RSSI: -60},                         // por omisión, sin canal
		{MAC: m(2), AP: "N", RSSI: -60},                                         // del historial: vacía
		{MAC: m(3), AP: "N", Banda: "2.4 GHz", Canal: 6, RSSI: -60},             //
		{MAC: m(4), AP: "N", Banda: "5 GHz", Canal: 36, RSSI: lectura.SinSenal}, // sí
		{MAC: m(5), AP: "N", Banda: "6 GHz", RSSI: -60},                         // sí: sale del tipo de radio
		{MAC: m(6), AP: "N", Banda: "?", Canal: 36, RSSI: -60}})
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	r, err := s.EnBandaRapida(ctx, t0)
	if err != nil || !reflect.DeepEqual(r, map[string]bool{m(4): true, m(5): true}) {
		t.Fatal(r, err)
	}
}

// B3: con lecturas más seguidas que CadaLectura (switch cada 10 s, Wi-Fi cada 30 s), un tramo no puede pasar del siguiente:
// una hora nunca suma más de 3600 s.
func TestLecturasSeguidasNoInflanLaHora(t *testing.T) {
	s, _, ahora := nueva(t)
	for i := range int64(360) {
		s.Metricas(t0+i*10, map[string]float64{"sw.cpu": float64(10 + 80*(i%2))})
	}
	for i := range int64(120) {
		ap := "Norte"
		if i%2 == 1 {
			ap = "Sur"
		}
		s.WiFi(t0+i*30, []lectura.Cliente{cliente(a1, ap, -50)})
	}
	*ahora = t0 + 3700
	if err := s.Mantener(ctx, true); err != nil {
		t.Fatal(err)
	}
	if h, err := s.MetricaHoras(ctx, "sw.cpu", t0, t0+3600); err != nil || len(h) != 1 || h[0].Segundos > 3600 {
		t.Fatalf("hora: %+v %v", h, err)
	}
	tr, err := s.Metrica(ctx, "sw.cpu", t0, t0+3600)
	var suma int64
	for _, x := range tr {
		suma += x.Peso(t0, t0+3600)
	}
	if err != nil || suma > 3600 {
		t.Fatalf("tramos: %d s %v", suma, err)
	}
	w, err := s.DeCliente(ctx, a1, t0, t0+3600)
	suma = 0
	for _, x := range w {
		suma += x.Segundos(t0, t0+3600)
	}
	if err != nil || suma > 3600 {
		t.Fatalf("wifi: %d s %v", suma, err)
	}
}

// B6: una inundación de MACs en un puerto de orilla no crea una entrada y un evento por cada una sin fin.
func TestInundacionDeMACsConTope(t *testing.T) {
	s, _, _ := nueva(t)
	s.Switch(t0, []lectura.Puerto{{Puerto: "Gi0/5", Estado: "arriba"}}, "Gi0/3", func(string) bool { return false })
	var nuevas int
	for l := range int64(20) {
		p := lectura.Puerto{Puerto: "Gi0/5", Estado: "arriba"}
		for i := range 1000 {
			p.MACs = append(p.MACs, lectura.MACPuerto{MAC: fmt.Sprintf("00:00:5e:%02x:%02x:%02x", l, i/256, i%256)})
		}
		for _, e := range s.Switch(t0+60*(l+1), []lectura.Puerto{p}, "Gi0/3", func(string) bool { return false }) {
			if e.Tipo == "mac_nueva" {
				nuevas++
			}
		}
	}
	if len(s.macPuerto) > maxMACs || nuevas > 20*maxNuevasPorLectura {
		t.Fatal(len(s.macPuerto), nuevas)
	}
}

// Al llegar al tope no se ciega el detector. Sale la vista hace más tiempo (nunca una del inventario), la nueva
// entra, y queda dicho cuándo se topó.
func TestTopeDeMACsDesalojaLaMasVieja(t *testing.T) {
	s, _, _ := nueva(t)
	conocida := "00:00:5e:00:53:c0"
	s.Inventariadas(func(m string) bool { return m == conocida })
	no := func(string) bool { return false }
	lee := func(ts int64, macs ...string) []Evento {
		p := lectura.Puerto{Puerto: "Gi0/5", Estado: "arriba"}
		for _, m := range macs {
			p.MACs = append(p.MACs, lectura.MACPuerto{MAC: m})
		}
		return s.Switch(ts, []lectura.Puerto{p}, "Gi0/3", no)
	}
	lee(t0)
	lee(t0+1, conocida) // la del inventario, la primera de todas
	for i := range maxMACs - 1 {
		lee(t0+2+int64(i), fmt.Sprintf("00:00:5e:00:%02x:%02x", i/256, i%256))
	}
	if s.TopeMACs() != 0 {
		t.Fatal("todavía no se topa")
	}
	nueva := "00:00:5e:00:53:c1"
	ev := lee(t0+5000, nueva)
	if !slices.ContainsFunc(ev, func(e Evento) bool { return e.Tipo == "mac_nueva" && e.Objeto == nueva }) {
		t.Fatal("la nueva no se vio:", ev)
	}
	if s.macPuerto[nueva] == nil || s.macPuerto[conocida] == nil || s.macPuerto["00:00:5e:00:53:c2"] != nil || len(s.macPuerto) > maxMACs {
		t.Fatal("no salió la más vieja que no es del inventario", len(s.macPuerto))
	}
	if s.TopeMACs() != t0+5000 {
		t.Fatal(s.TopeMACs())
	}
}

// Audit 0.3 D3: a while with the clock ahead left an hourly summary in the future, and once the clock was right again no new hour was
// summarized until it caught up (300 minutes later: no rows; the 6-month reports stopped getting data).
func TestResumenPorHoraTrasRelojAdelantado(t *testing.T) {
	s, _, ahora := nueva(t)
	*ahora = t0 + 10*3600 // clock 10 h ahead
	s.Metricas(*ahora, map[string]float64{"sw.cpu": 99})
	*ahora += 3700
	if err := s.Mantener(ctx, false); err != nil {
		t.Fatal(err)
	}
	*ahora = t0 + 3*3600 // fixed: the right time again
	for i := range int64(120) {
		s.Metricas(*ahora+i*60, map[string]float64{"sw.cpu": 20})
	}
	*ahora += 3*3600 + 100
	if err := s.Mantener(ctx, false); err != nil {
		t.Fatal(err)
	}
	h, err := s.MetricaHoras(ctx, "sw.cpu", t0+3*3600, t0+5*3600)
	if err != nil || len(h) != 2 || h[0].Prom != 20 {
		t.Fatalf("the hours after the clock came back are summarized: %+v %v", h, err)
	}
}

// Audit 0.3: Vaciar was all or nothing: one write that can never succeed blocked the whole history, again on every try. Now the
// batch is retried one by one; what can't be written is dropped and counted, and the rest is saved.
func TestVaciarNoSeAtoraConUnaImposible(t *testing.T) {
	s, _, _ := nueva(t)
	s.Metricas(t0, map[string]float64{"sw.cpu": 5})
	s.mu.Lock()
	s.encolar("INSERT INTO no_existe VALUES (1)")
	s.mu.Unlock()
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if filas(t, s, "metricas") != 1 || s.Imposibles != 1 {
		t.Fatal("the rest is saved and the impossible one is counted:", filas(t, s, "metricas"), s.Imposibles)
	}
	s.Metricas(t0+3600, map[string]float64{"sw.cpu": 50})
	if err := s.Vaciar(ctx, true); err != nil || filas(t, s, "metricas") != 2 {
		t.Fatal("and it doesn't come back:", err)
	}
}

// Audit 0.3: past 2048 MACs, what the discoverer saw stopped being recorded without saying so. Now the oldest one that isn't an
// inventory device leaves (like the switch's edge MACs) and Salud is told (TopeMACs).
func TestVistosAlTopeDesalojaYAvisa(t *testing.T) {
	s, _, _ := nueva(t)
	macDe := func(i int) string { return fmt.Sprintf("00:00:5e:%02x:%02x:%02x", i>>16, (i>>8)&0xff, i&0xff) }
	s.Inventariadas(func(m string) bool { return m == macDe(0) })
	for i := range maxMACs {
		s.Descubiertos(t0+int64(i), []lectura.Observado{{IP: "192.0.2.10", MAC: macDe(i)}})
	}
	if s.TopeMACs() != 0 {
		t.Fatal("not at the limit yet")
	}
	ev := s.Descubiertos(t0+5000, []lectura.Observado{{IP: "192.0.2.11", MAC: macDe(maxMACs)}})
	if len(ev) != 1 || ev[0].Tipo != "mac_nueva" || s.TopeMACs() == 0 {
		t.Fatal("the new one enters and the limit is said:", ev, s.TopeMACs())
	}
	s.mu.Lock()
	_, inv := s.vistos[macDe(0)]
	_, vieja := s.vistos[macDe(1)]
	n := len(s.vistos)
	s.mu.Unlock()
	if !inv || vieja || n != maxMACs {
		t.Fatal("the oldest one that isn't in the inventory leaves:", inv, vieja, n)
	}
}
