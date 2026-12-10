package server

import (
	"strings"
	"time"

	"testing"
	"tonatiuh/backend/internal/api"

	"tonatiuh/backend/internal/modules/tplink"
	"tonatiuh/backend/internal/reading"
)

// What hangs off the TP-Link's port (the one with the inventory Router's MAC, with tplink.url's IP via the ARP) comes out
// «via TP-Link»; the TP-Link itself doesn't. What was stored before deducing it isn't relabeled. Moved to Gi0/7, what is on Gi0/13
// no longer does.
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
		t.Fatalf("the TP-Link itself: %+v", e)
	}
	var h []struct {
		Mac   string
		Where string
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/search?q=" + tp, role: "viewer"}, &h)
	for _, x := range h {
		if x.Mac == tp && strings.Contains(x.Where, "TP-Link") {
			t.Fatalf("the TP-Link itself in the search: %+v", h)
		}
	}
}

// The Wi-Fi list: quality with the worst of RSSI and SNR, the controller's data, and the TP-Link's clients «via TP-Link»
// (without signal or quality).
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
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}, &l)
	if len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	if !l[0].Blockable || l[1].Blockable { // Only the controller's can be blocked
		t.Fatalf("blockable: %+v", l)
	}
	w, tp := l[0], l[1]
	if w.Mac != "00:00:5e:00:53:61" || *w.Quality != "bad" || *w.Protocol != "802.11ax" || *w.Streams != 2 || *w.Vlan != 10 || *w.Authentication != "WPA2-PSK" || (w.Via != nil && *w.Via != "ewc") {
		t.Fatalf("from the controller: %+v", w)
	}
	if tp.Mac != "00:00:5e:00:53:62" || tp.Ap != "TP-Link" || tp.Via == nil || *tp.Via != "tplink" || tp.Rssi != nil || tp.Quality != nil || *tp.Ip != "192.0.2.62" {
		t.Fatalf("from the TP-Link: %+v", tp)
	}
	l = nil // the wall, as in the detail, without IP, VLAN or authentication (nor the TP-Link client's IP)
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "wall"}, &l)
	if len(l) != 2 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Authentication != nil || l[1].Ip != nil || *l[1].Via != "tplink" || *l[0].Protocol != "802.11ax" {
		t.Fatalf("wall: %+v", l)
	}
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/unidentified", role: "wall"}, &l)
	if len(l) == 0 || l[0].Ip != nil || l[0].Vlan != nil || l[0].Authentication != nil {
		t.Fatalf("unidentified, wall: %+v", l)
	}
	b.passes(25 * time.Minute) // read every 15 min: two rounds is still «now»
	b.batch(reading.WiFi, reading.WiFiData{Clients: []reading.Client{}, APs: []reading.AP{}}, 0)
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" {
		t.Fatalf("at 25 min: %+v", l)
	}
	b.passes(6 * time.Minute)
	l = nil
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}, &l)
	if len(l) != 0 {
		t.Fatalf("still there after two rounds: %+v", l)
	}
}

// A client's Wi-Fi detail: how it is, its quality and its history; the wall, the minimum. One from the TP-Link, without signal. A
// MAC that hasn't been seen, 404.
func TestTokenWifi(t *testing.T) {
	b := newBench(t)
	b.fill()
	tel := "00:00:5e:00:53:61"
	ini := b.now().Add(-2 * time.Hour).Unix()
	for i := int64(0); i < 60; i++ { // an hour on Sur and then on Norte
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
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + tel + "?hours=3", role: "viewer"}, &f)
	if f.Connection != api.WifiClientDetailConnectionWifi || !f.Blockable || f.Now == nil || f.Now.Ap != "Norte" || *f.Now.Ip != "192.0.2.61" || *f.Now.Vlan != 10 || *f.Now.Quality.Level != "regular" ||
		*f.Now.Quality.ByRssi != "regular" || *f.Now.Quality.BySnr != "good" || *f.Now.Protocol != "802.11ax" {
		t.Fatalf("now: %+v", f.Now)
	}
	if f.History == nil || len(f.History.ApChanges) != 1 || f.History.ApChanges[0].From != "Sur" || f.History.ApChanges[0].To != "Norte" || len(f.History.Signal) < 2 ||
		len(f.History.Disconnections) != 0 { // the while without a controller reading is a gap, not a disconnection
		t.Fatalf("history: %+v", f.History)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + tel, role: "wall"}, &f)
	if f.Now == nil || f.Now.Ip != nil || f.Now.Vlan != nil || f.Now.Authentication != nil || f.History != nil {
		t.Fatalf("the wall sees too much: %+v %+v", f.Now, f.History)
	}

	tv := "00:00:5e:00:53:62"
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: tv, IP: "192.0.2.62", Name: "Tele", Band: "5 GHz"}}}, 0)
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + tv, role: "viewer"}, &f)
	if f.Connection != api.WifiClientDetailConnectionTplink || f.Blockable || f.Now == nil || f.Now.Ap != "TP-Link" || f.Now.Rssi != nil || // «now» from the TP-Link
		f.Tplink == nil || f.Tplink.Rssi != nil || (*f.Tplink.Texts)["note"].Key != "tplink.no_signal" {
		t.Fatalf("from the TP-Link: %+v %+v", f, f.Tplink)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clients/00:00:5e:00:53:6f", role: "viewer"}); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}

// «busy» leaves the source in warning with its text (the viewer sees it too: it carries nothing secret); «blocked» leaves it down
// and Health says so.
func TestBusyTplinkBlockedAnd(t *testing.T) {
	b := newBench(t)
	sends := func(err error) {
		if _, e := b.v.Receive(ctx, reading.Batch{Source: reading.Tplink, When: b.now(), EveryS: 300, Error: err.Error()}); e != nil {
			t.Fatal(e)
		}
	}
	source := func() api.Source {
		var l []api.Source
		b.good(req{method: "GET", rpath: "/api/v1/settings/sources", role: "viewer"}, &l)
		for _, f := range l {
			if f.Id == reading.Tplink {
				return f
			}
		}
		t.Fatal("without the tplink source", l)
		return api.Source{}
	}
	sends(tplink.ErrBusy)
	if f := source(); f.State != api.SourceStateWarning || f.Texts == nil || (*f.Texts)["error"].Key != "tplink.busy" {
		t.Fatalf("busy: %+v", f)
	}
	sends(tplink.ErrOwnSession) // the session left open is ours: warning, and not «another session»
	if f := source(); f.State != api.SourceStateWarning || f.Texts == nil || (*f.Texts)["error"].Key != "tplink.own_session" {
		t.Fatalf("own session: %+v", f)
	}
	sends(tplink.ErrBlocked)
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.blocked" {
		t.Fatalf("blocked: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/health", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_blocked"`) {
		t.Fatal(w.Body)
	}
	sends(tplink.ErrPassword) // down, with its reason, and Health says so
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.password" || f.Error == nil || *f.Error != reading.TplinkPassword {
		t.Fatalf("password: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/health", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_password"`) {
		t.Fatal(w.Body)
	}
	sends(tplink.ErrRejection) // A 403 on login, password or protocol; down, with its own reason, and Health says so
	if f := source(); f.State != api.SourceStateDown || (*f.Texts)["error"].Key != "tplink.rejection" || f.Error == nil || *f.Error != reading.TplinkRejection {
		t.Fatalf("rejection: %+v", f)
	}
	b.passes(31 * time.Second)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/health", role: "viewer"}); !strings.Contains(w.Body.String(), `"rule":"tplink_rejection"`) {
		t.Fatal(w.Body)
	}
}

// Counts the disconnection that came from the start of the span and the one still open (it left and hasn't come back), both
// with the controller measuring.
func TestOpenDisconnectionsAndOfStart(t *testing.T) {
	b := newBench(t)
	now := b.now().Unix() / 60 * 60
	tel, other, newer := "00:00:5e:00:53:72", "00:00:5e:00:53:71", "00:00:5e:00:53:73"
	for ts := now - 3*3600; ts <= now; ts += 60 { // the controller measures the whole time (another client always)
		l := []reading.Client{{MAC: other, AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 30, Mbps: 400}}
		if ts >= now-180*60 && ts < now-150*60 || ts >= now-90*60 && ts < now-60*60 { // the phone: before the span and half an hour in it
			l = append(l, reading.Client{MAC: tel, AP: "Norte", SSID: "home", Channel: 36, RSSI: -60, SNR: 30, Mbps: 400})
		}
		if ts >= now-30*60 { // one that arrived mid-afternoon: what came before is not a disconnection, it didn't exist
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
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + tel + "?hours=2", role: "viewer"}, &f)
	if f.History == nil || len(f.History.Disconnections) != 2 {
		t.Fatalf("%+v", f.History)
	}
	d0, d1 := f.History.Disconnections[0], f.History.Disconnections[1]
	if !d0.Since.Equal(f.History.Since) || d0.Until.Unix() != now-90*60 {
		t.Fatalf("the one at the start: %+v since %v", d0, f.History.Since)
	}
	if d1.Since.Unix() < now-61*60 || d1.Since.Unix() > now-55*60 || !d1.Until.Equal(f.History.Until) {
		t.Fatalf("the open one: %+v until %v", d1, f.History.Until)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + other + "?hours=2", role: "viewer"}, &f)
	if len(f.History.Disconnections) != 0 { // the one that was always there, none
		t.Fatalf("%+v", f.History.Disconnections)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients/" + newer + "?hours=2", role: "viewer"}, &f)
	if len(f.History.Disconnections) != 0 {
		t.Fatalf("the new one: %+v", f.History.Disconnections)
	}
}

// Without EWC data, the Wi-Fi list gives the TP-Link's clients read less than two rounds ago;
// 503 only if there is neither.
func TestClientsWifiOnlyWithTplink(t *testing.T) {
	b := newBench(t)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}); w.Code != 503 {
		t.Fatal("with nothing:", w.Code, w.Body)
	}
	b.batch(reading.Tplink, reading.TplinkData{IP: "192.0.2.70", Clients: []reading.TplinkClient{{MAC: "00:00:5e:00:53:62", IP: "192.0.2.62", Band: "5 GHz"}}}, 0)
	var l []struct{ Mac, Ap string }
	b.good(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}, &l)
	if len(l) != 1 || l[0].Mac != "00:00:5e:00:53:62" || l[0].Ap != "TP-Link" {
		t.Fatalf("%+v", l)
	}
	b.passes(31 * time.Minute)
	if w := b.ask(req{method: "GET", rpath: "/api/v1/network/wifi/clients", role: "viewer"}); w.Code != 503 {
		t.Fatal("with the old TP-Link:", w.Code, w.Body)
	}
}
