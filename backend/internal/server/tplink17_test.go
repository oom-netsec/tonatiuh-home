package server

import (
	"strings"
	"time"

	"testing"
	"tonatiuh/backend/internal/api"

	"tonatiuh/backend/internal/modules/tplink"
	"tonatiuh/backend/internal/reading"
)

// Lo que cuelga del puerto del TP-Link (el de la MAC del Router del inventario, con la IP de
// tplink.url por la ARP) sale «vía TP-Link»; el propio TP-Link no. Lo guardado antes de deducirlo no se reetiqueta. Movido a
// Gi0/7, lo de Gi0/13 ya no.
func TestMovedTplinkOfPort(t *testing.T) {
	b := newBench(t)
	ids := b.fill()
	tp, before, behind, other := mac(8), "00:00:5e:00:53:70", "00:00:5e:00:53:71", "00:00:5e:00:53:72"
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{tp: "192.0.2.70"}, Ports: []reading.Port{
		{Port: "Gi0/7", State: "up", MACs: []reading.MACPort{{MAC: tp}, {MAC: before}}}}}, 0)
	b.passes(2 * time.Minute)
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{}}, 0)
	b.batch(reading.Switch, reading.SwitchData{ARP: map[string]string{tp: "192.0.2.70"}, Ports: []reading.Port{
		{Port: "Gi0/13", State: "up", MACs: []reading.MACPort{{MAC: other}}},
		{Port: "Gi0/7", State: "up", MACs: []reading.MACPort{{MAC: tp}, {MAC: behind}}}}}, 0)
	var pa []struct {
		Mac   string
		Texts map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/devices/pending", role: "viewer"}, &pa)
	where := map[string]string{}
	for _, x := range pa {
		where[x.Mac] = x.Texts["where"].Key
	}
	if where[behind] != "location.tplink" || where[other] != "location.switch" || where[before] != "location.switch" {
		t.Fatal(where)
	}
	var e struct {
		Interfaces []struct {
			Where *string
			Texts map[string]struct{ Key string }
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/devices/" + ids["Router"], role: "viewer"}, &e)
	if len(e.Interfaces) != 1 || e.Interfaces[0].Texts["where"].Key != "location.switch" {
		t.Fatalf("el propio TP-Link: %+v", e)
	}
	var h []struct {
		Mac   string
		Where string
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/search?q=" + tp, role: "viewer"}, &h)
	for _, x := range h {
		if x.Mac == tp && strings.Contains(x.Where, "TP-Link") {
			t.Fatalf("el propio TP-Link en la búsqueda: %+v", h)
		}
	}
}

// La lista del Wi-Fi: calidad con la peor de RSSI y SNR, los datos del controlador, y los clientes del TP-Link «vía TP-Link»
// (sin señal ni calidad).
func TestClientsWifiWithTplink(t *testing.T) {
	b := newBench(t)
	b.fill()
	two, ten := 2, 10
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: "00:00:5e:00:53:61", IP: "192.0.2.61", AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 12, Mbps: 400,
		Protocol: "802.11ax", Streams: &two, VLAN: &ten, Authentication: "WPA2-PSK"}}, APs: []reading.AP{{Name: "Norte", MACRadio: "00:00:5e:00:53:90", Radios: []reading.Radio{}}}}, 0)
	low := int64(1000)
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Name: "Tele", Band: "5 GHz", DownloadBps: &low}}}, 0)
	var l []struct {
		Mac, Ap                  string
		Quality, Via, Protocol   *string
		Rssi, Streams, Vlan      *int
		Authentication, Ip, Name *string
		Blockable                bool
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}, &l)
	if len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	if !l[0].Blockable || l[1].Blockable { // Solo los del controlador se bloquean
		t.Fatalf("bloqueable: %+v", l)
	}
	w, tp := l[0], l[1]
	if w.Mac != "00:00:5e:00:53:61" || *w.Quality != "bad" || *w.Protocol != "802.11ax" || *w.Streams != 2 || *w.Vlan != 10 || *w.Authentication != "WPA2-PSK" || (w.Via != nil && *w.Via != "ewc") {
		t.Fatalf("del controlador: %+v", w)
	}
	if tp.Mac != "00:00:5e:00:53:62" || tp.Ap != "TP-Link" || tp.Via == nil || *tp.Via != "tplink" || tp.Rssi != nil || tp.Quality != nil || *tp.Ip != "192.0.2.62" {
		t.Fatalf("del TP-Link: %+v", tp)
	}
	l = nil //: la pared, como en la ficha, sin IP, VLAN ni autenticación (tampoco la IP del cliente del TP-Link)
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "wall"}, &l)
	if len(l) != 2 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Authentication != nil || l[1].Ip != nil || *l[1].Via != "tplink" || *l[0].Protocol != "802.11ax" {
		t.Fatalf("pared: %+v", l)
	}
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/sin-identificar", role: "wall"}, &l)
	if len(l) == 0 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Authentication != nil {
		t.Fatalf("sin identificar, pared: %+v", l)
	}
	b.passes(25 * time.Minute) // se lee cada 15 min: dos vueltas aún es «ahora»
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{}, APs: []reading.AP{}}, 0)
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" {
		t.Fatalf("a los 25 min: %+v", l)
	}
	b.passes(6 * time.Minute)
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}, &l)
	if len(l) != 0 {
		t.Fatalf("pasadas dos vueltas sigue: %+v", l)
	}
}

// La ficha Wi-Fi de un cliente: cómo está, su calidad y su historia; la pared, lo mínimo. Uno del TP-Link, sin señal. Una MAC
// que no se ha visto, 404.
func TestTokenWifi(t *testing.T) {
	b := newBench(t)
	b.fill()
	tel := "00:00:5e:00:53:61"
	ini := b.now().Add(-2 * time.Hour).Unix()
	for i := int64(0); i < 60; i++ { // una hora en el Sur y luego en el Norte
		ap := "Sur"
		if i >= 30 {
			ap = "Norte"
		}
		b.s.Series.WiFi(ini+i*60, []reading.Client{{MAC: tel, AP: ap, SSID: "home", Channel: 36, RSSI: -70, SNR: 28, Mbps: 400}})
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	two, ten := 2, 10
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: tel, IP: "192.0.2.61", AP: "Norte", SSID: "home", Channel: 36, RSSI: -70, SNR: 28, Mbps: 400,
		Protocol: "802.11ax", Streams: &two, VLAN: &ten, Authentication: "WPA2-PSK"}}, APs: []reading.AP{{Name: "Norte", MACRadio: "00:00:5e:00:53:90", Radios: []reading.Radio{}}}}, 0)
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + tel + "?hours=3", role: "viewer"}, &f)
	if f.Connection != api.WifiClientDetailConnectionWifi || !f.Blockable || f.Now == nil || f.Now.Ap != "Norte" || *f.Now.Ip != "192.0.2.61" || *f.Now.Vlan != 10 || *f.Now.Quality.Level != "regular" ||
		*f.Now.Quality.ByRssi != "regular" || *f.Now.Quality.BySnr != "good" || *f.Now.Protocol != "802.11ax" {
		t.Fatalf("ahora: %+v", f.Now)
	}
	if f.History == nil || len(f.History.ApChanges) != 1 || f.History.ApChanges[0].From != "Sur" || f.History.ApChanges[0].To != "Norte" || len(f.History.Signal) < 2 ||
		len(f.History.Disconnections) != 0 { // el rato sin lectura del controlador es hueco, no desconexión
		t.Fatalf("historia: %+v", f.History)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + tel, role: "wall"}, &f)
	if f.Now == nil || f.Now.Ip != nil || f.Now.Vlan != nil || f.Now.Authentication != nil || f.History != nil {
		t.Fatalf("la pared ve de más: %+v %+v", f.Now, f.History)
	}

	tv := "00:00:5e:00:53:62"
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: tv, IP: "192.0.2.62", Name: "Tele", Band: "5 GHz"}}}, 0)
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + tv, role: "viewer"}, &f)
	if f.Connection != api.WifiClientDetailConnectionTplink || f.Blockable || f.Now == nil || f.Now.Ap != "TP-Link" || f.Now.Rssi != nil || // «ahora» del TP-Link
		f.Tplink == nil || f.Tplink.Rssi != nil || (*f.Tplink.Texts)["note"].Key != "tplink.no_signal" {
		t.Fatalf("del TP-Link: %+v %+v", f, f.Tplink)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/00:00:5e:00:53:6f", role: "viewer"}); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}

// «ocupado» deja la fuente en aviso con su texto (lo ve también el lector: no trae nada secreto); «bloqueado» la deja caída y
// Salud lo dice.
func TestBusyTplinkBlockedAnd(t *testing.T) {
	b := newBench(t)
	sends := func(err error) {
		if _, e := b.v.Receive(ctx, reading.Batch{Source: reading.Tplink, When: b.now(), EveryS: 300, Error: err.Error()}); e != nil {
			t.Fatal(e)
		}
	}
	source := func() api.Source {
		var l []api.Source
		b.good(req{method: "GET", rpath: "/api/v1/settings/fuentes", role: "viewer"}, &l)
		for _, f := range l {
			if f.Id == reading.Tplink {
				return f
			}
		}
		t.Fatal("sin la fuente tplink", l)
		return api.Source{}
	}
	sends(tplink.ErrBusy)
	if f := source(); f.State != api.SourceStateWarning || f.Texts == nil || (*f.Texts)["error"].Key != "tplink.busy" {
		t.Fatalf("ocupado: %+v", f)
	}
	sends(tplink.ErrOwnSession) //: la sesión que quedó abierta es nuestra: aviso, y no «otra sesión»
	if f := source(); f.State != api.SourceStateWarning || f.Texts == nil || (*f.Texts)["error"].Key != "tplink.own_session" {
		t.Fatalf("sesión propia: %+v", f)
	}
	sends(tplink.ErrBlocked)
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.blocked" {
		t.Fatalf("bloqueado: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/salud", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_blocked"`) {
		t.Fatal(w.Body)
	}
	sends(tplink.ErrPassword) //: caída, con su porqué, y Salud lo dice
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.password" || f.Error == nil || *f.Error != reading.TplinkPassword {
		t.Fatalf("contraseña: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/salud", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_password"`) {
		t.Fatal(w.Body)
	}
	sends(tplink.ErrRejection) // Un 403 al entrar, contraseña o protocolo; caída, con su porqué propio, y Salud lo dice
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.rejection" || f.Error == nil || *f.Error != reading.TplinkRejection {
		t.Fatalf("rechazo: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/salud", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_rejection"`) {
		t.Fatal(w.Body)
	}
}

// Cuenta la desconexión que ya venía del principio del rango y la que sigue abierta (se fue y no ha vuelto), las dos
// con el controlador midiendo.
func TestOpenDisconnectionsAndOfStart(t *testing.T) {
	b := newBench(t)
	now := b.now().Unix() / 60 * 60
	tel, other, newer := "00:00:5e:00:53:72", "00:00:5e:00:53:71", "00:00:5e:00:53:73"
	for ts := now - 3*3600; ts <= now; ts += 60 { // el controlador mide todo el rato (otro cliente siempre)
		l := []reading.Client{{MAC: other, AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 30, Mbps: 400}}
		if ts >= now-180*60 && ts < now-150*60 || ts >= now-90*60 && ts < now-60*60 { // el teléfono: antes del rango y media hora en él
			l = append(l, reading.Client{MAC: tel, AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 30, Mbps: 400})
		}
		if ts >= now-30*60 { // uno que llegó a media tarde: lo de antes no es desconexión, no existía
			l = append(l, reading.Client{MAC: newer, AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 30, Mbps: 400})
		}
		b.s.Series.WiFi(ts, l)
		if err := b.s.Series.Metrics(ts, map[string]float64{"ap.Norte.clients": float64(len(l))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	b.fill()
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + tel + "?hours=2", role: "viewer"}, &f)
	if f.History == nil || len(f.History.Disconnections) != 2 {
		t.Fatalf("%+v", f.History)
	}
	d0, d1 := f.History.Disconnections[0], f.History.Disconnections[1]
	if !d0.Since.Equal(f.History.Since) || d0.Until.Unix() != now-90*60 {
		t.Fatalf("la del principio: %+v desde %v", d0, f.History.Since)
	}
	if d1.Since.Unix() < now-61*60 || d1.Since.Unix() > now-55*60 || !d1.Until.Equal(f.History.Until) {
		t.Fatalf("la abierta: %+v hasta %v", d1, f.History.Until)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + other + "?hours=2", role: "viewer"}, &f)
	if len(f.History.Disconnections) != 0 { // el que siempre estuvo, ninguna
		t.Fatalf("%+v", f.History.Disconnections)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + newer + "?hours=2", role: "viewer"}, &f)
	if len(f.History.Disconnections) != 0 {
		t.Fatalf("el nuevo: %+v", f.History.Disconnections)
	}
}

// Sin datos del EWC, la lista del Wi-Fi da los clientes del TP-Link leídos hace menos de dos vueltas;
// 503 solo si no hay ni uno ni otro.
func TestClientsWifiOnlyWithTplink(t *testing.T) {
	b := newBench(t)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}); w.Code != 503 {
		t.Fatal("sin nada:", w.Code, w.Body)
	}
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Band: "5 GHz"}}}, 0)
	var l []struct{ Mac, Ap string }
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" || l[0].Ap != "TP-Link" {
		t.Fatalf("%+v", l)
	}
	b.passes(31 * time.Minute)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clientes", role: "viewer"}); w.Code != 503 {
		t.Fatal("con el TP-Link viejo:", w.Code, w.Body)
	}
}
