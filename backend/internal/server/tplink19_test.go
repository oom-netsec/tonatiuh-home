package server

import (
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

func tplink19(b *bench, ago time.Duration) {
	mbps, en := 1201.0, int64(3600)
	low := int64(8000)
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{
		{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Name: "Laptop", Band: "5 GHz", Mbps: &mbps, ConnectedS: &en, SSID: "Casa-5G", DownloadBps: &low},
		{MAC: "00:00:5e:00:53:63", IP: "192.0.2.63", Name: "PC", Wired: true}, // por cable al TP-Link: no es Wi-Fi
	}}, ago)
}

// Los clientes del TP-Link con velocidad, «conectado desde» y SSID en la lista; la ficha con «ahora» del TP-Link; no bloqueables.
func TestClientsOfCompleteTplink(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	wasRead := b.now().Truncate(time.Second)
	var l []api.WifiClient
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes?ap=TP-Link", role: "viewer"}, &l)
	i := slices.IndexFunc(l, func(c api.WifiClient) bool { return c.Mac == "00:00:5e:00:53:62" })
	if i < 0 || l[i].Mbps == nil || *l[i].Mbps != 1201 || l[i].Ssid == nil || *l[i].Ssid != "Casa-5G" || l[i].Since == nil || l[i].Since.Sub(wasRead.Add(-time.Hour)).Abs() > 2*time.Second || l[i].Blockable {
		t.Fatalf("%+v", l)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/00:00:5e:00:53:62", role: "viewer"}, &f)
	a := f.Now
	if f.Connection != api.WifiClientDetailConnectionTplink || f.Blockable || a == nil || a.Ap != "TP-Link" || a.Mbps == nil || *a.Mbps != 1201 || a.Ssid == nil || *a.Ssid != "Casa-5G" ||
		a.ConnectedSince == nil || a.Rssi != nil || a.Snr != nil || a.Channel != nil || a.Ip == nil || *a.Ip != "192.0.2.62" || f.Tplink == nil {
		t.Fatalf("%+v %+v", f, a)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/00:00:5e:00:53:62", role: "wall"}, &f)
	if f.Now == nil || f.Now.Ip != nil || f.History != nil {
		t.Fatalf("pared: %+v", f.Now)
	}
}

// Las lecturas del TP-Link van a la historia como las del controlador (AP «TP-Link», banda, SSID, sin señal), y una
// lectura del controlador no las borra; el expediente deja de decir «sin Wi-Fi»; «dónde se vio» es «vía TP-Link».
func TestTplinkInHistory(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	for range 3 { // el controlador sigue leyendo cada minuto: los del TP-Link siguen (su lectura vale dos vueltas)
		b.passes(time.Minute)
		b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var x struct {
		ByAp, ByBand map[string]int
		Ssids        []string
		Exits        int
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/record/00:00:5e:00:53:62", role: "viewer"}, &x)
	if x.ByAp["TP-Link"] == 0 || x.ByBand["5 GHz"] == 0 || !slices.Contains(x.Ssids, "Casa-5G") || x.Exits != 0 {
		t.Fatalf("%+v", x)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/record/00:00:5e:00:53:63", role: "viewer"}); w.Code != 404 {
		t.Fatal("el de cable al TP-Link entró al Wi-Fi:", w.Code)
	}
	var pa []struct {
		Mac   string
		Texts map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/devices/pending", role: "viewer"}, &pa)
	for _, p := range pa {
		if p.Mac == "00:00:5e:00:53:62" && p.Texts["where"].Key != "location.tplink" {
			t.Fatalf("%+v", p)
		}
	}
	b.passes(16 * time.Minute) // el TP-Link se lee otra vez y ya no está: se fue
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{}}, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/record/00:00:5e:00:53:62", role: "viewer"}, &x)
	if x.Exits != 1 {
		t.Fatalf("salidas: %+v", x)
	}
}

// Bloquear una MAC que ahora solo ve el TP-Link da 409 (solo se bloquea lo que ve el controlador Cisco).
func TestBlockOfTplinkIs409(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.withWifi(t)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Band: "5 GHz", Channel: 36})
	tplink19(b, 0)
	c, e, _ := b.block(map[string]any{"action": "block", "mac": "00:00:5e:00:53:62", "name": nil, "reason": "test", "confirmed": true}, pinWifi)
	if c != 409 || e.Texts == nil || (*e.Texts)["message"].Key != "error.block.cisco_only" {
		t.Fatal(c, e)
	}
}

// Tres vueltas del TP-Link en «ocupado» dejan a sus clientes en hueco, sin
// desconexión; la siguiente lectura buena sigue la historia.
func TestTplinkWithoutReadIsGap(t *testing.T) {
	b := newBench(t)
	b.fill()
	ewc := func() {
		b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	}
	start := b.now()
	for min := 0; min <= 70; min += 2 { // el controlador mide todo el rato
		switch {
		case min == 0 || min == 60:
			tplink19(b, 0)
		case min == 16 || min == 30 || min == 46: // tres vueltas en las que el dueño tiene la página abierta
			if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Tplink, When: b.now(), EveryS: 900, Error: reading.TplinkBusy}); err != nil {
				t.Fatal(err)
			}
		}
		ewc()
		b.passes(2 * time.Minute)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var x struct{ Exits int }
	b.good(req{method: "GET", rpath: "/api/v1/network/record/00:00:5e:00:53:62", role: "viewer"}, &x)
	if x.Exits != 0 {
		t.Fatal("salió como ido sin medirse:", x)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/00:00:5e:00:53:62?hours=2", role: "viewer"}, &f)
	h := f.History
	if f.Connection != api.WifiClientDetailConnectionTplink || h == nil || len(h.Disconnections) != 0 || len(h.Gaps) == 0 || len(h.Signal) < 2 {
		t.Fatalf("%+v %+v", f.Connection, h)
	}
	var gap bool // el rato sin leer el TP-Link es hueco
	for _, z := range h.Gaps {
		if z.Until.Sub(z.Since) >= 30*time.Minute {
			gap = true
		}
	}
	if !gap {
		t.Fatalf("huecos: %+v", h.Gaps)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + mac(1) + "?hours=2", role: "viewer"}, &f)
	for _, z := range f.History.Gaps { // al del controlador no le cambia nada: su único hueco es antes de que el controlador midiera
		if z.Until.After(start.Add(time.Minute)) || len(f.History.Disconnections) != 0 {
			t.Fatalf("el del controlador: %+v", f.History)
		}
	}
}

func eventsOf(t *testing.T, b *bench, mac string, types ...string) int {
	t.Helper()
	ev, err := b.s.Series.Events(ctx, series.EventsFilter{Since: 0, Objects: []string{mac}, Types: types})
	if err != nil {
		t.Fatal(err)
	}
	return len(ev)
}

func ewc19(b *bench, l ...reading.Client) {
	b.batch(reading.WiFi, reading.WiFiData{Clients: l, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
}

// Un cliente del controlador, 12 min sin lectura del controlador, y llega el lote del TP-Link: nadie sale ido.
func TestBatchOfTplinkNotClosesOfController(t *testing.T) {
	b := newBench(t)
	b.fill()
	ewc19(b, reading.Client{MAC: mac(1), AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30})
	b.passes(12 * time.Minute)
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventsOf(t, b, mac(1), "disconnected"); n != 0 {
		t.Fatal("el lote del TP-Link dio por ido al del controlador:", n)
	}
}

// A quien ven los dos lo lleva el controlador (no se duplica ni brinca); si la lectura del controlador ya no está
// vigente, el TP-Link sí lo toma.
func TestWhoSeeTwoCarriesController(t *testing.T) {
	b := newBench(t)
	b.fill()
	double := "00:00:5e:00:53:62" // el de tplink19
	ewc19(b, reading.Client{MAC: double, AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30})
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventsOf(t, b, double, "roaming", "disconnected"); n != 0 {
		t.Fatal("brincó al TP-Link con el controlador viéndolo:", n)
	}
	b.passes(4 * time.Minute) // el controlador ya no está vigente
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventsOf(t, b, double, "roaming"); n != 1 {
		t.Fatal("con el controlador viejo, el TP-Link no lo tomó:", n)
	}
}

// Un cliente del TP-Link no hereda los huecos del controlador: sin controlador y con el TP-Link leído cada 15 min,
// su historia no tiene huecos ni desconexiones.
func TestGapsOfItsSource(t *testing.T) {
	b := newBench(t)
	b.fill()
	start := b.now()
	for range 5 {
		tplink19(b, 0)
		b.passes(15 * time.Minute)
	}
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/00:00:5e:00:53:62?hours=2", role: "viewer"}, &f)
	for _, z := range f.History.Gaps {
		if z.Until.After(start.Add(time.Minute)) {
			t.Fatalf("hueco del controlador en uno del TP-Link: %+v", f.History.Gaps)
		}
	}
	if len(f.History.Disconnections) != 0 || len(f.History.Signal) != 1 {
		t.Fatalf("%+v", f.History)
	}
}

// Visto solo en el TP-Link no cuenta como visto en el Wi-Fi; y con el TP-Link sin leer más de 30 min, si lo
// último que lo vio fue el TP-Link, bloquearlo sigue dando 409.
func TestOnlyCiscoWithOldTplink(t *testing.T) {
	b := newBench(t)
	b.fill()
	b.withWifi(t)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Band: "5 GHz", Channel: 36})
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if seen, err := b.s.seenInWifi(ctx, "00:00:5e:00:53:62"); err != nil || seen {
		t.Fatal("lo del TP-Link contó como visto en el Wi-Fi:", seen, err)
	}
	b.passes(40 * time.Minute)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Band: "5 GHz", Channel: 36})
	c, e, _ := b.block(map[string]any{"action": "block", "mac": "00:00:5e:00:53:62", "name": nil, "reason": "test", "confirmed": true}, pinWifi)
	if c != 409 || e.Texts == nil || (*e.Texts)["message"].Key != "error.block.cisco_only" {
		t.Fatal(c, e)
	}
}

// Solo_cisco se revisa antes que la configuración del ejecutor: sin bloqueos configurados, bloquear una MAC
// que solo ve el TP-Link sigue dando 409 solo_cisco, no 503.
func TestOnlyCiscoWithoutConfiguredBlocks(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	c, e, _ := b.block(map[string]any{"action": "block", "mac": "00:00:5e:00:53:62", "name": nil, "reason": "test", "confirmed": true}, pinWifi)
	if c != 409 || e.Texts == nil || (*e.Texts)["message"].Key != "error.block.cisco_only" {
		t.Fatal(c, e)
	}
}

// En la ficha, el mínimo de desconexión de un cliente del TP-Link es su ritmo: cambiar de banda entre dos vueltas
// no es «desconectado».
func TestTokenTplinkWithItsRate(t *testing.T) {
	b := newBench(t)
	b.fill()
	tel := "00:00:5e:00:53:64"
	reads := func(band string) {
		b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: tel, IP: "192.0.2.64", Band: band}}}, 0)
	}
	for _, band := range []string{"5 GHz", "5 GHz", "2.4 GHz", "2.4 GHz"} {
		reads(band)
		b.passes(15 * time.Minute)
	}
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clientes/" + tel + "?hours=2", role: "viewer"}, &f)
	if f.History == nil || len(f.History.Signal) != 2 || len(f.History.Disconnections) != 0 {
		t.Fatalf("%+v", f.History)
	}
}
