package servidor

import (
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
)

func tplink19(b *banco, hace time.Duration) {
	mbps, en := 1201.0, int64(3600)
	baja := int64(8000)
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{
		{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Nombre: "Laptop", Banda: "5 GHz", Mbps: &mbps, ConectadoS: &en, SSID: "Casa-5G", BajadaBps: &baja},
		{MAC: "00:00:5e:00:53:63", IP: "192.0.2.63", Nombre: "PC", Cableado: true}, // por cable al TP-Link: no es Wi-Fi
	}}, hace)
}

// 1.19: los clientes del TP-Link con velocidad, «conectado desde» y SSID en la lista; la ficha con «ahora» del TP-Link; no bloqueables.
func TestClientesDelTplinkCompletos(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tplink19(b, 0)
	leido := b.ahora().Truncate(time.Second)
	var l []api.ClienteWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes?ap=TP-Link%20estudio", rol: "lector"}, &l)
	i := slices.IndexFunc(l, func(c api.ClienteWifi) bool { return c.Mac == "00:00:5e:00:53:62" })
	if i < 0 || l[i].Mbps == nil || *l[i].Mbps != 1201 || l[i].Ssid == nil || *l[i].Ssid != "Casa-5G" || l[i].Desde == nil || l[i].Desde.Sub(leido.Add(-time.Hour)).Abs() > 2*time.Second || l[i].Bloqueable {
		t.Fatalf("%+v", l)
	}
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/00:00:5e:00:53:62", rol: "lector"}, &f)
	a := f.Ahora
	if f.Conexion != api.FichaWifiConexionTplink || f.Bloqueable || a == nil || a.Ap != "TP-Link estudio" || a.Mbps == nil || *a.Mbps != 1201 || a.Ssid == nil || *a.Ssid != "Casa-5G" ||
		a.ConectadoDesde == nil || a.Rssi != nil || a.Snr != nil || a.Canal != nil || a.Ip == nil || *a.Ip != "192.0.2.62" || f.Tplink == nil {
		t.Fatalf("%+v %+v", f, a)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/00:00:5e:00:53:62", rol: "pared"}, &f)
	if f.Ahora == nil || f.Ahora.Ip != nil || f.Historia != nil {
		t.Fatalf("pared: %+v", f.Ahora)
	}
}

// 1.19: las lecturas del TP-Link van a la historia como las del controlador (AP «TP-Link estudio», banda, SSID, sin señal), y una
// lectura del controlador no las borra; el expediente deja de decir «sin Wi-Fi»; «dónde se vio» es «vía TP-Link estudio».
func TestTplinkEnLaHistoria(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tplink19(b, 0)
	for range 3 { // el controlador sigue leyendo cada minuto: los del TP-Link siguen (su lectura vale dos vueltas)
		b.pasa(time.Minute)
		b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(1), AP: "Norte", SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30}}, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var x struct {
		PorAp, PorBanda map[string]int
		Ssids           []string
		Salidas         int
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/expediente/00:00:5e:00:53:62", rol: "lector"}, &x)
	if x.PorAp["TP-Link estudio"] == 0 || x.PorBanda["5 GHz"] == 0 || !slices.Contains(x.Ssids, "Casa-5G") || x.Salidas != 0 {
		t.Fatalf("%+v", x)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/expediente/00:00:5e:00:53:63", rol: "lector"}); w.Code != 404 {
		t.Fatal("el de cable al TP-Link entró al Wi-Fi:", w.Code)
	}
	var pa []struct {
		Mac    string
		Textos map[string]struct{ Clave string }
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/por-aprobar", rol: "lector"}, &pa)
	for _, p := range pa {
		if p.Mac == "00:00:5e:00:53:62" && p.Textos["donde"].Clave != "lugar.tplink" {
			t.Fatalf("%+v", p)
		}
	}
	b.pasa(16 * time.Minute) // el TP-Link se lee otra vez y ya no está: se fue
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{}}, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/expediente/00:00:5e:00:53:62", rol: "lector"}, &x)
	if x.Salidas != 1 {
		t.Fatalf("salidas: %+v", x)
	}
}

// 1.19: bloquear una MAC que ahora solo ve el TP-Link da 409 (solo se bloquea lo que ve el controlador Cisco).
func TestBloquearLoDelTplinkEs409(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.conWifi(t)
	b.wifiCon(lectura.Cliente{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Banda: "5 GHz", Canal: 36})
	tplink19(b, 0)
	c, e, _ := b.bloqueo(map[string]any{"accion": "bloquear", "mac": "00:00:5e:00:53:62", "nombre": nil, "motivo": "prueba", "confirmado": true}, pinWifi)
	if c != 409 || e.Textos == nil || (*e.Textos)["mensaje"].Clave != "error.bloqueo.solo_cisco" {
		t.Fatal(c, e)
	}
}

// Revisión de 1.19 (regla de 1.16: lo no medido es hueco): tres vueltas del TP-Link en «ocupado» dejan a sus clientes en hueco, sin
// desconexión; la siguiente lectura buena sigue la historia.
func TestTplinkSinLeerEsHueco(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	ewc := func() {
		b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(1), AP: "Norte", SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30}}, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
	}
	inicio := b.ahora()
	for min := 0; min <= 70; min += 2 { // el controlador mide todo el rato
		switch {
		case min == 0 || min == 60:
			tplink19(b, 0)
		case min == 16 || min == 30 || min == 46: // tres vueltas en las que el dueño tiene la página abierta
			if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Tplink, Cuando: b.ahora(), CadaS: 900, Error: lectura.TplinkOcupado}); err != nil {
				t.Fatal(err)
			}
		}
		ewc()
		b.pasa(2 * time.Minute)
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var x struct{ Salidas int }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/expediente/00:00:5e:00:53:62", rol: "lector"}, &x)
	if x.Salidas != 0 {
		t.Fatal("salió como ido sin medirse:", x)
	}
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/00:00:5e:00:53:62?horas=2", rol: "lector"}, &f)
	h := f.Historia
	if f.Conexion != api.FichaWifiConexionTplink || h == nil || len(h.Desconexiones) != 0 || len(h.Huecos) == 0 || len(h.Senal) < 2 {
		t.Fatalf("%+v %+v", f.Conexion, h)
	}
	var hueco bool // el rato sin leer el TP-Link es hueco
	for _, z := range h.Huecos {
		if z.Hasta.Sub(z.Desde) >= 30*time.Minute {
			hueco = true
		}
	}
	if !hueco {
		t.Fatalf("huecos: %+v", h.Huecos)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + mac(1) + "?horas=2", rol: "lector"}, &f)
	for _, z := range f.Historia.Huecos { // al del controlador no le cambia nada: su único hueco es antes de que el controlador midiera
		if z.Hasta.After(inicio.Add(time.Minute)) || len(f.Historia.Desconexiones) != 0 {
			t.Fatalf("el del controlador: %+v", f.Historia)
		}
	}
}

func eventosDe(t *testing.T, b *banco, mac string, tipos ...string) int {
	t.Helper()
	ev, err := b.s.Series.Eventos(ctx, series.FiltroEventos{Desde: 0, Objetos: []string{mac}, Tipos: tipos})
	if err != nil {
		t.Fatal(err)
	}
	return len(ev)
}

func ewc19(b *banco, l ...lectura.Cliente) {
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: l, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
}

// Revisión de 1.19 (A): un cliente del controlador, 12 min sin lectura del controlador, y llega el lote del TP-Link: nadie sale ido.
func TestLoteDelTplinkNoCierraLoDelControlador(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	ewc19(b, lectura.Cliente{MAC: mac(1), AP: "Norte", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30})
	b.pasa(12 * time.Minute)
	tplink19(b, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventosDe(t, b, mac(1), "desconecta"); n != 0 {
		t.Fatal("el lote del TP-Link dio por ido al del controlador:", n)
	}
}

// Revisión de 1.19 (2): a quien ven los dos lo lleva el controlador (no se duplica ni brinca); si la lectura del controlador ya no está
// vigente, el TP-Link sí lo toma.
func TestQuienVenLosDosLoLlevaElControlador(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	doble := "00:00:5e:00:53:62" // el de tplink19
	ewc19(b, lectura.Cliente{MAC: doble, AP: "Norte", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30})
	tplink19(b, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventosDe(t, b, doble, "roaming", "desconecta"); n != 0 {
		t.Fatal("brincó al TP-Link con el controlador viéndolo:", n)
	}
	b.pasa(4 * time.Minute) // el controlador ya no está vigente
	tplink19(b, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventosDe(t, b, doble, "roaming"); n != 1 {
		t.Fatal("con el controlador viejo, el TP-Link no lo tomó:", n)
	}
}

// Revisión de 1.19 (3): un cliente del TP-Link no hereda los huecos del controlador: sin controlador y con el TP-Link leído cada 15 min,
// su historia no tiene huecos ni desconexiones.
func TestHuecosDeSuFuente(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	inicio := b.ahora()
	for range 5 {
		tplink19(b, 0)
		b.pasa(15 * time.Minute)
	}
	tplink19(b, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/00:00:5e:00:53:62?horas=2", rol: "lector"}, &f)
	for _, z := range f.Historia.Huecos {
		if z.Hasta.After(inicio.Add(time.Minute)) {
			t.Fatalf("hueco del controlador en uno del TP-Link: %+v", f.Historia.Huecos)
		}
	}
	if len(f.Historia.Desconexiones) != 0 || len(f.Historia.Senal) != 1 {
		t.Fatalf("%+v", f.Historia)
	}
}

// Revisión de 1.19 (6): visto solo en el TP-Link no cuenta como visto en el Wi-Fi; y con el TP-Link sin leer más de 30 min, si lo
// último que lo vio fue el TP-Link, bloquearlo sigue dando 409.
func TestSoloCiscoConElTplinkViejo(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.conWifi(t)
	b.wifiCon(lectura.Cliente{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Banda: "5 GHz", Canal: 36})
	tplink19(b, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if visto, err := b.s.vistaEnWifi(ctx, "00:00:5e:00:53:62"); err != nil || visto {
		t.Fatal("lo del TP-Link contó como visto en el Wi-Fi:", visto, err)
	}
	b.pasa(40 * time.Minute)
	b.wifiCon(lectura.Cliente{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Banda: "5 GHz", Canal: 36})
	c, e, _ := b.bloqueo(map[string]any{"accion": "bloquear", "mac": "00:00:5e:00:53:62", "nombre": nil, "motivo": "prueba", "confirmado": true}, pinWifi)
	if c != 409 || e.Textos == nil || (*e.Textos)["mensaje"].Clave != "error.bloqueo.solo_cisco" {
		t.Fatal(c, e)
	}
}

// Ajuste de 1.19 (real.sh): solo_cisco se revisa antes que la configuración del ejecutor: sin bloqueos configurados, bloquear una MAC
// que solo ve el TP-Link sigue dando 409 solo_cisco, no 503.
func TestSoloCiscoSinBloqueosConfigurados(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tplink19(b, 0)
	c, e, _ := b.bloqueo(map[string]any{"accion": "bloquear", "mac": "00:00:5e:00:53:62", "nombre": nil, "motivo": "prueba", "confirmado": true}, pinWifi)
	if c != 409 || e.Textos == nil || (*e.Textos)["mensaje"].Clave != "error.bloqueo.solo_cisco" {
		t.Fatal(c, e)
	}
}

// Revisión de 1.20 (E): en la ficha, el mínimo de desconexión de un cliente del TP-Link es su ritmo: cambiar de banda entre dos vueltas
// no es «desconectado».
func TestFichaTplinkConSuRitmo(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tel := "00:00:5e:00:53:64"
	lee := func(banda string) {
		b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{{MAC: tel, IP: "192.0.2.64", Banda: banda}}}, 0)
	}
	for _, banda := range []string{"5 GHz", "5 GHz", "2.4 GHz", "2.4 GHz"} {
		lee(banda)
		b.pasa(15 * time.Minute)
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + tel + "?horas=2", rol: "lector"}, &f)
	if f.Historia == nil || len(f.Historia.Senal) != 2 || len(f.Historia.Desconexiones) != 0 {
		t.Fatalf("%+v", f.Historia)
	}
}
