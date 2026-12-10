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
		{MAC: "00:00:5e:00:53:63", IP: "192.0.2.63", Name: "PC", Wired: true}, // wired to the TP-Link: not Wi-Fi
	}}, ago)
}

// The TP-Link's clients with speed, «connected since» and SSID in the list; the detail with «now» from the TP-Link; not blockable.
func TestClientsOfCompleteTplink(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	wasRead := b.now().Truncate(time.Second)
	var l []api.WifiClient
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients?ap=TP-Link", role: "viewer"}, &l)
	i := slices.IndexFunc(l, func(c api.WifiClient) bool { return c.Mac == "00:00:5e:00:53:62" })
	if i < 0 || l[i].Mbps == nil || *l[i].Mbps != 1201 || l[i].Ssid == nil || *l[i].Ssid != "Casa-5G" || l[i].Since == nil || l[i].Since.Sub(wasRead.Add(-time.Hour)).Abs() > 2*time.Second || l[i].Blockable {
		t.Fatalf("%+v", l)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/00:00:5e:00:53:62", role: "viewer"}, &f)
	a := f.Now
	if f.Connection != api.WifiClientDetailConnectionTplink || f.Blockable || a == nil || a.Ap != "TP-Link" || a.Mbps == nil || *a.Mbps != 1201 || a.Ssid == nil || *a.Ssid != "Casa-5G" ||
		a.ConnectedSince == nil || a.Rssi != nil || a.Snr != nil || a.Channel != nil || a.Ip == nil || *a.Ip != "192.0.2.62" || f.Tplink == nil {
		t.Fatalf("%+v %+v", f, a)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/00:00:5e:00:53:62", role: "wall"}, &f)
	if f.Now == nil || f.Now.Ip != nil || f.History != nil {
		t.Fatalf("wall: %+v", f.Now)
	}
}

// The TP-Link's readings go into the history like the controller's (AP «TP-Link», band, SSID, no signal), and a controller
// reading doesn't erase them; the record stops saying «no Wi-Fi»; «where it was seen» is «via TP-Link».
func TestTplinkInHistory(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	for range 3 { // the controller keeps reading every minute: the TP-Link's stay (its reading is valid for two rounds)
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
		t.Fatal("the one wired to the TP-Link got into the Wi-Fi:", w.Code)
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
	b.passes(16 * time.Minute) // the TP-Link is read again and it isn't there: it left
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{}}, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/record/00:00:5e:00:53:62", role: "viewer"}, &x)
	if x.Exits != 1 {
		t.Fatalf("exits: %+v", x)
	}
}

// Blocking a MAC that only the TP-Link sees now gives 409 (only what the Cisco controller sees can be blocked).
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

// Three TP-Link rounds in «busy» leave its clients in a gap, without a
// disconnection; the next good reading continues the history.
func TestTplinkWithoutReadIsGap(t *testing.T) {
	b := newBench(t)
	b.fill()
	ewc := func() {
		b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{{MAC: mac(1), AP: "Norte", SSID: "network", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}}, APs: []reading.AP{{Name: "Norte", Radios: []reading.Radio{}}}}, 0)
	}
	start := b.now()
	for min := 0; min <= 70; min += 2 { // the controller measures the whole time
		switch {
		case min == 0 || min == 60:
			tplink19(b, 0)
		case min == 16 || min == 30 || min == 46: // three rounds in which the owner has the page open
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
		t.Fatal("came out as gone without being measured:", x)
	}
	var f api.WifiClientDetail
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/00:00:5e:00:53:62?hours=2", role: "viewer"}, &f)
	h := f.History
	if f.Connection != api.WifiClientDetailConnectionTplink || h == nil || len(h.Disconnections) != 0 || len(h.Gaps) == 0 || len(h.Signal) < 2 {
		t.Fatalf("%+v %+v", f.Connection, h)
	}
	var gap bool // the while without reading the TP-Link is a gap
	for _, z := range h.Gaps {
		if z.Until.Sub(z.Since) >= 30*time.Minute {
			gap = true
		}
	}
	if !gap {
		t.Fatalf("gaps: %+v", h.Gaps)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + mac(1) + "?hours=2", role: "viewer"}, &f)
	for _, z := range f.History.Gaps { // nothing changes for the controller's one: its only gap is before the controller measured
		if z.Until.After(start.Add(time.Minute)) || len(f.History.Disconnections) != 0 {
			t.Fatalf("the controller's one: %+v", f.History)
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

// A controller client, 12 min without a controller reading, and the TP-Link's batch arrives: nobody comes out gone.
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
		t.Fatal("the TP-Link's batch took the controller's one as gone:", n)
	}
}

// One both see is carried by the controller (not duplicated, doesn't jump); if the controller's reading is no longer
// current, the TP-Link takes it.
func TestWhoSeeTwoCarriesController(t *testing.T) {
	b := newBench(t)
	b.fill()
	double := "00:00:5e:00:53:62" // the one from tplink19
	ewc19(b, reading.Client{MAC: double, AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30})
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventsOf(t, b, double, "roaming", "disconnected"); n != 0 {
		t.Fatal("jumped to the TP-Link while the controller sees it:", n)
	}
	b.passes(4 * time.Minute) // the controller is no longer current
	tplink19(b, 0)
	if err := b.s.Series.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if n := eventsOf(t, b, double, "roaming"); n != 1 {
		t.Fatal("with the old controller, the TP-Link didn't take it:", n)
	}
}

// A TP-Link client doesn't inherit the controller's gaps: without the controller and with the TP-Link read every 15 min,
// its history has no gaps or disconnections.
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
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/00:00:5e:00:53:62?hours=2", role: "viewer"}, &f)
	for _, z := range f.History.Gaps {
		if z.Until.After(start.Add(time.Minute)) {
			t.Fatalf("controller gap in a TP-Link one: %+v", f.History.Gaps)
		}
	}
	if len(f.History.Disconnections) != 0 || len(f.History.Signal) != 1 {
		t.Fatalf("%+v", f.History)
	}
}

// Seen only on the TP-Link doesn't count as seen on the Wi-Fi; and with the TP-Link unread for more than 30 min, if the
// last to see it was the TP-Link, blocking it still gives 409.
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
		t.Fatal("the TP-Link's one counted as seen on the Wi-Fi:", seen, err)
	}
	b.passes(40 * time.Minute)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77", Band: "5 GHz", Channel: 36})
	c, e, _ := b.block(map[string]any{"action": "block", "mac": "00:00:5e:00:53:62", "name": nil, "reason": "test", "confirmed": true}, pinWifi)
	if c != 409 || e.Texts == nil || (*e.Texts)["message"].Key != "error.block.cisco_only" {
		t.Fatal(c, e)
	}
}

// cisco_only is checked before the executor's configuration: with blocking not configured, blocking a MAC
// only the TP-Link sees still gives 409 cisco_only, not 503.
func TestOnlyCiscoWithoutConfiguredBlocks(t *testing.T) {
	b := newBench(t)
	b.fill()
	tplink19(b, 0)
	c, e, _ := b.block(map[string]any{"action": "block", "mac": "00:00:5e:00:53:62", "name": nil, "reason": "test", "confirmed": true}, pinWifi)
	if c != 409 || e.Texts == nil || (*e.Texts)["message"].Key != "error.block.cisco_only" {
		t.Fatal(c, e)
	}
}

// In the detail, a TP-Link client's minimum disconnection is its pace: changing band between two rounds
// is not «disconnected».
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
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + tel + "?hours=2", role: "viewer"}, &f)
	if f.History == nil || len(f.History.Signal) != 2 || len(f.History.Disconnections) != 0 {
		t.Fatalf("%+v", f.History)
	}
}
