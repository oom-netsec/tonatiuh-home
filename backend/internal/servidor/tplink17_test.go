package servidor

import (
	"strings"
	"time"

	"testing"
	"tonatiuh/backend/internal/api"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/tplink"
)

// 1.17 (ajuste del arquitecto) y su revisión: lo que cuelga del puerto del TP-Link (el de la MAC del Router del inventario, con la IP de
// tplink.url por la ARP) sale «vía TP-Link estudio»; el propio TP-Link no. Lo guardado antes de deducirlo no se reetiqueta. Movido a
// Gi0/7, lo de Gi0/3 ya no.
func TestTplinkMovidoDePuerto(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	tp, antes, detras, otro := mac(8), "00:00:5e:00:53:70", "00:00:5e:00:53:71", "00:00:5e:00:53:72"
	b.lote(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{tp: "192.0.2.70"}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: tp}, {MAC: antes}}}}}, 0)
	b.pasa(2 * time.Minute)
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{}}, 0)
	b.lote(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{tp: "192.0.2.70"}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/3", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: otro}}},
		{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: tp}, {MAC: detras}}}}}, 0)
	var pa []struct {
		Mac    string
		Textos map[string]struct{ Clave string }
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/por-aprobar", rol: "lector"}, &pa)
	donde := map[string]string{}
	for _, x := range pa {
		donde[x.Mac] = x.Textos["donde"].Clave
	}
	if donde[detras] != "lugar.tplink" || donde[otro] != "lugar.switch" || donde[antes] != "lugar.switch" {
		t.Fatal(donde)
	}
	var e struct {
		Interfaces []struct {
			Donde  *string
			Textos map[string]struct{ Clave string }
		}
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + ids["Router"], rol: "lector"}, &e)
	if len(e.Interfaces) != 1 || e.Interfaces[0].Textos["donde"].Clave != "lugar.switch" {
		t.Fatalf("el propio TP-Link: %+v", e)
	}
	var h []struct {
		Mac   string
		Donde string
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/buscar?q=" + tp, rol: "lector"}, &h)
	for _, x := range h {
		if x.Mac == tp && strings.Contains(x.Donde, "TP-Link") {
			t.Fatalf("el propio TP-Link en la búsqueda: %+v", h)
		}
	}
}

// 1.17: la lista del Wi-Fi: calidad con la peor de RSSI y SNR, los datos del controlador, y los clientes del TP-Link «vía TP-Link
// estudio» (sin señal ni calidad).
func TestClientesWifiConTplink(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	dos, diez := 2, 10
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: "00:00:5e:00:53:61", IP: "192.0.2.61", AP: "Norte", SSID: "casa", Canal: 36, RSSI: -60, SNR: 12, Mbps: 400,
		Protocolo: "802.11ax", Flujos: &dos, VLAN: &diez, Autenticacion: "WPA2-PSK"}}, APs: []lectura.AP{{Nombre: "Norte", MACRadio: "00:00:5e:00:53:90", Radios: []lectura.Radio{}}}}, 0)
	baja := int64(1000)
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Nombre: "Tele", Banda: "5 GHz", BajadaBps: &baja}}}, 0)
	var l []struct {
		Mac, Ap                   string
		Calidad, Via, Protocolo   *string
		Rssi, Flujos, Vlan        *int
		Autenticacion, Ip, Nombre *string
		Bloqueable                bool
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}, &l)
	if len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	if !l[0].Bloqueable || l[1].Bloqueable { // 1.19: solo los del controlador se bloquean
		t.Fatalf("bloqueable: %+v", l)
	}
	w, tp := l[0], l[1]
	if w.Mac != "00:00:5e:00:53:61" || *w.Calidad != "mala" || *w.Protocolo != "802.11ax" || *w.Flujos != 2 || *w.Vlan != 10 || *w.Autenticacion != "WPA2-PSK" || (w.Via != nil && *w.Via != "ewc") {
		t.Fatalf("del controlador: %+v", w)
	}
	if tp.Mac != "00:00:5e:00:53:62" || tp.Ap != "TP-Link estudio" || tp.Via == nil || *tp.Via != "tplink" || tp.Rssi != nil || tp.Calidad != nil || *tp.Ip != "192.0.2.62" {
		t.Fatalf("del TP-Link: %+v", tp)
	}
	l = nil // revisión de 1.17: la pared, como en la ficha, sin IP, VLAN ni autenticación (tampoco la IP del cliente del TP-Link)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "pared"}, &l)
	if len(l) != 2 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Autenticacion != nil || l[1].Ip != nil || *l[1].Via != "tplink" || *l[0].Protocolo != "802.11ax" {
		t.Fatalf("pared: %+v", l)
	}
	l = nil
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/sin-identificar", rol: "pared"}, &l)
	if len(l) == 0 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Autenticacion != nil {
		t.Fatalf("sin identificar, pared: %+v", l)
	}
	b.pasa(25 * time.Minute) // se lee cada 15 min: dos vueltas aún es «ahora»
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{}, APs: []lectura.AP{}}, 0)
	l = nil
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" {
		t.Fatalf("a los 25 min: %+v", l)
	}
	b.pasa(6 * time.Minute)
	l = nil
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}, &l)
	if len(l) != 0 {
		t.Fatalf("pasadas dos vueltas sigue: %+v", l)
	}
}

// 1.17: la ficha Wi-Fi de un cliente: cómo está, su calidad y su historia; la pared, lo mínimo. Uno del TP-Link, sin señal. Una MAC
// que no se ha visto, 404.
func TestFichaWifi(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tel := "00:00:5e:00:53:61"
	ini := b.ahora().Add(-2 * time.Hour).Unix()
	for i := int64(0); i < 60; i++ { // una hora en el Sur y luego en el Norte
		ap := "Sur"
		if i >= 30 {
			ap = "Norte"
		}
		b.s.Series.WiFi(ini+i*60, []lectura.Cliente{{MAC: tel, AP: ap, SSID: "casa", Canal: 36, RSSI: -70, SNR: 28, Mbps: 400}})
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	dos, diez := 2, 10
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: tel, IP: "192.0.2.61", AP: "Norte", SSID: "casa", Canal: 36, RSSI: -70, SNR: 28, Mbps: 400,
		Protocolo: "802.11ax", Flujos: &dos, VLAN: &diez, Autenticacion: "WPA2-PSK"}}, APs: []lectura.AP{{Nombre: "Norte", MACRadio: "00:00:5e:00:53:90", Radios: []lectura.Radio{}}}}, 0)
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + tel + "?horas=3", rol: "lector"}, &f)
	if f.Conexion != api.FichaWifiConexionWifi || !f.Bloqueable || f.Ahora == nil || f.Ahora.Ap != "Norte" || *f.Ahora.Ip != "192.0.2.61" || *f.Ahora.Vlan != 10 || *f.Ahora.Calidad.Nivel != "regular" ||
		*f.Ahora.Calidad.PorRssi != "regular" || *f.Ahora.Calidad.PorSnr != "buena" || *f.Ahora.Protocolo != "802.11ax" {
		t.Fatalf("ahora: %+v", f.Ahora)
	}
	if f.Historia == nil || len(f.Historia.CambiosAp) != 1 || f.Historia.CambiosAp[0].De != "Sur" || f.Historia.CambiosAp[0].A != "Norte" || len(f.Historia.Senal) < 2 ||
		len(f.Historia.Desconexiones) != 0 { // el rato sin lectura del controlador es hueco, no desconexión
		t.Fatalf("historia: %+v", f.Historia)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + tel, rol: "pared"}, &f)
	if f.Ahora == nil || f.Ahora.Ip != nil || f.Ahora.Vlan != nil || f.Ahora.Autenticacion != nil || f.Historia != nil {
		t.Fatalf("la pared ve de más: %+v %+v", f.Ahora, f.Historia)
	}

	tv := "00:00:5e:00:53:62"
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{{MAC: tv, IP: "192.0.2.62", Nombre: "Tele", Banda: "5 GHz"}}}, 0)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + tv, rol: "lector"}, &f)
	if f.Conexion != api.FichaWifiConexionTplink || f.Bloqueable || f.Ahora == nil || f.Ahora.Ap != "TP-Link estudio" || f.Ahora.Rssi != nil || // 1.19: «ahora» del TP-Link
		f.Tplink == nil || f.Tplink.Rssi != nil || (*f.Tplink.Textos)["nota"].Clave != "tplink.sin_senal" {
		t.Fatalf("del TP-Link: %+v %+v", f, f.Tplink)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/00:00:5e:00:53:6f", rol: "lector"}); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}

// 1.17: «ocupado» deja la fuente en aviso con su texto (lo ve también el lector: no trae nada secreto); «bloqueado» la deja caída y
// Salud lo dice.
func TestTplinkOcupadoYBloqueado(t *testing.T) {
	b := nuevoBanco(t)
	manda := func(err error) {
		if _, e := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Tplink, Cuando: b.ahora(), CadaS: 300, Error: err.Error()}); e != nil {
			t.Fatal(e)
		}
	}
	fuente := func() api.Fuente {
		var l []api.Fuente
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/fuentes", rol: "lector"}, &l)
		for _, f := range l {
			if f.Id == lectura.Tplink {
				return f
			}
		}
		t.Fatal("sin la fuente tplink", l)
		return api.Fuente{}
	}
	manda(tplink.ErrOcupado)
	if f := fuente(); f.Estado != api.FuenteEstadoAviso || f.Textos == nil || (*f.Textos)["error"].Clave != "tplink.ocupado" {
		t.Fatalf("ocupado: %+v", f)
	}
	manda(tplink.ErrSesionPropia) // revisión de 1.17: la sesión que quedó abierta es nuestra: aviso, y no «otra sesión»
	if f := fuente(); f.Estado != api.FuenteEstadoAviso || f.Textos == nil || (*f.Textos)["error"].Clave != "tplink.sesion_propia" {
		t.Fatalf("sesión propia: %+v", f)
	}
	manda(tplink.ErrBloqueado)
	if f := fuente(); f.Estado != api.FuenteEstadoCaido || (*f.Textos)["error"].Clave != "tplink.bloqueado" {
		t.Fatalf("bloqueado: %+v", f)
	}
	b.pasa(31 * time.Second)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/salud", rol: "lector"}); !strings.Contains(w.Body.String(), `"regla":"tplink_bloqueado"`) {
		t.Fatal(w.Body)
	}
	manda(tplink.ErrContrasena) // revisión de 1.17: caída, con su porqué, y Salud lo dice
	if f := fuente(); f.Estado != api.FuenteEstadoCaido || (*f.Textos)["error"].Clave != "tplink.contrasena" || f.Error == nil || *f.Error != lectura.TplinkContrasena {
		t.Fatalf("contraseña: %+v", f)
	}
	b.pasa(31 * time.Second)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/salud", rol: "lector"}); !strings.Contains(w.Body.String(), `"regla":"tplink_contrasena"`) {
		t.Fatal(w.Body)
	}
	manda(tplink.ErrRechazo) // 1.18: un 403 al entrar, contraseña o protocolo; caída, con su porqué propio, y Salud lo dice
	if f := fuente(); f.Estado != api.FuenteEstadoCaido || (*f.Textos)["error"].Clave != "tplink.rechazo" || f.Error == nil || *f.Error != lectura.TplinkRechazo {
		t.Fatalf("rechazo: %+v", f)
	}
	b.pasa(31 * time.Second)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/salud", rol: "lector"}); !strings.Contains(w.Body.String(), `"regla":"tplink_rechazo"`) {
		t.Fatal(w.Body)
	}
}

// Revisión de 1.17: cuenta la desconexión que ya venía del principio del rango y la que sigue abierta (se fue y no ha vuelto), las dos
// con el controlador midiendo.
func TestDesconexionesAbiertaYDelPrincipio(t *testing.T) {
	b := nuevoBanco(t)
	ahora := b.ahora().Unix() / 60 * 60
	tel, otro, nuevo := "00:00:5e:00:53:72", "00:00:5e:00:53:71", "00:00:5e:00:53:73"
	for ts := ahora - 3*3600; ts <= ahora; ts += 60 { // el controlador mide todo el rato (otro cliente siempre)
		l := []lectura.Cliente{{MAC: otro, AP: "Norte", SSID: "casa", Canal: 36, RSSI: -60, SNR: 30, Mbps: 400}}
		if ts >= ahora-180*60 && ts < ahora-150*60 || ts >= ahora-90*60 && ts < ahora-60*60 { // el teléfono: antes del rango y media hora en él
			l = append(l, lectura.Cliente{MAC: tel, AP: "Norte", SSID: "casa", Canal: 36, RSSI: -60, SNR: 30, Mbps: 400})
		}
		if ts >= ahora-30*60 { // uno que llegó a media tarde: lo de antes no es desconexión, no existía
			l = append(l, lectura.Cliente{MAC: nuevo, AP: "Norte", SSID: "casa", Canal: 36, RSSI: -60, SNR: 30, Mbps: 400})
		}
		b.s.Series.WiFi(ts, l)
		if err := b.s.Series.Metricas(ts, map[string]float64{"ap.Norte.clientes": float64(len(l))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	b.llenar()
	var f api.FichaWifi
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + tel + "?horas=2", rol: "lector"}, &f)
	if f.Historia == nil || len(f.Historia.Desconexiones) != 2 {
		t.Fatalf("%+v", f.Historia)
	}
	d0, d1 := f.Historia.Desconexiones[0], f.Historia.Desconexiones[1]
	if !d0.Desde.Equal(f.Historia.Desde) || d0.Hasta.Unix() != ahora-90*60 {
		t.Fatalf("la del principio: %+v desde %v", d0, f.Historia.Desde)
	}
	if d1.Desde.Unix() < ahora-61*60 || d1.Desde.Unix() > ahora-55*60 || !d1.Hasta.Equal(f.Historia.Hasta) {
		t.Fatalf("la abierta: %+v hasta %v", d1, f.Historia.Hasta)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + otro + "?horas=2", rol: "lector"}, &f)
	if len(f.Historia.Desconexiones) != 0 { // el que siempre estuvo, ninguna
		t.Fatalf("%+v", f.Historia.Desconexiones)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes/" + nuevo + "?horas=2", rol: "lector"}, &f)
	if len(f.Historia.Desconexiones) != 0 {
		t.Fatalf("el nuevo: %+v", f.Historia.Desconexiones)
	}
}

// Revisión de 1.17: sin lectura del TP-Link nadie sale «vía TP-Link», pero la presencia del estudio sigue contando por Gi0/3, como antes
// de 1.17; con el puerto deducido, por ese.
func TestPresenciaConGi03DeRespaldo(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	tel := mac(1) // el Teléfono del inventario se sigue para la presencia
	b.lote(lectura.Switch, lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/3", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: tel}}}}}, 0)
	ahora := b.ahora().Unix()
	if l, err := b.s.Series.Cable(ctx, tel, ahora-60, ahora+60); err != nil || len(l) != 1 || l[0].Puerto != "Gi0/3" {
		t.Fatal("sin TP-Link, por Gi0/3:", l, err)
	}
	if p := b.s.informe().PuertoTplink; p != "" {
		t.Fatal("sin TP-Link no hay puerto deducido:", p)
	}
	b.pasa(time.Minute)
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{}}, 0)
	b.lote(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{mac(8): "192.0.2.70"}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/3", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: tel}}},
		{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: mac(8)}}}}}, 0)
	ahora = b.ahora().Unix()
	if l, _ := b.s.Series.Cable(ctx, tel, ahora-30, ahora+60); len(l) != 0 || b.s.informe().PuertoTplink != "Gi0/7" {
		t.Fatal("con el puerto deducido, Gi0/3 ya no es el estudio:", l, b.s.informe().PuertoTplink)
	}
}

// 1.17 (hueco que halló Release): sin datos del EWC, la lista del Wi-Fi da los clientes del TP-Link leídos hace menos de dos vueltas;
// 503 solo si no hay ni uno ni otro.
func TestClientesWifiSoloConTplink(t *testing.T) {
	b := nuevoBanco(t)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}); w.Code != 503 {
		t.Fatal("sin nada:", w.Code, w.Body)
	}
	b.lote(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.70", Clientes: []lectura.ClienteTplink{{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Banda: "5 GHz"}}}, 0)
	var l []struct{ Mac, Ap string }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" || l[0].Ap != "TP-Link estudio" {
		t.Fatalf("%+v", l)
	}
	b.pasa(31 * time.Minute)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/clientes", rol: "lector"}); w.Code != 503 {
		t.Fatal("con el TP-Link viejo:", w.Code, w.Body)
	}
}
