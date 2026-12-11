package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

func build(t *testing.T, cfg string, s map[string]logging.Secret) ([]collector.Module, map[string]collector.ConnectorState) {
	t.Helper()
	d := t.TempDir()
	var c config
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		t.Fatal(err)
	}
	c.Store = d
	mods, _, _, states := modules(slog.New(slog.NewTextHandler(io.Discard, nil)), c, s, home.Store{Folder: d})
	r := map[string]collector.ConnectorState{}
	for _, e := range states {
		r[e.ID] = e
	}
	return mods, r
}

func TestAConnectorBadNotTombstoneToRest(t *testing.T) {
	mods, e := build(t, `{"switch": {"host": "192.0.2.1"}, "bambu": {"server": "otro.example:8883"}, "printer": {"ip": "192.0.2.6"},
		"cameraSources": {"x": "rtsp://192.0.2.9/a"}}`, map[string]logging.Secret{"SW_USER": "u"})
	var sources []string
	for _, m := range mods {
		sources = append(sources, m.Source)
	}
	if !slices.Contains(sources, "printer") || slices.Contains(sources, "switch") || slices.Contains(sources, "bambu") {
		t.Fatal(sources)
	}
	if x := e["cisco-ios"]; x.State != "incomplete" || !slices.Equal(x.Missing, []string{"SW_AUTH", "SW_PRIV"}) || x.Error != "missing SW_AUTH and SW_PRIV" {
		t.Errorf("%+v", x)
	}
	if x := e["bambu"]; x.State != "incomplete" || !slices.Equal(x.Missing, []string{"BAMBU_UID", "BAMBU_SERIAL", "BAMBU_TOKEN"}) {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"tapo", "dahua"} { // cameraSources without go2rtc: both, because they are the same module
		if x := e[id]; x.State != "incomplete" || !slices.Equal(x.Missing, []string{"go2rtc"}) || x.Error != "missing go2rtc" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	if x := e["ipp"]; x.State != "running" || len(x.Missing) != 0 || x.Error != "" {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"cisco-ewc", "pc", "upnp", "syslog"} {
		if e[id].State != "off" {
			t.Errorf("%s: %+v", id, e[id])
		}
	}
	if len(e) != len(connector.List()) {
		t.Error(len(e))
	}
	// what fails while building, with everything required set, also stays in its connector
	_, e = build(t, `{"bambu": {"server": "otro.example:8883"}}`, map[string]logging.Secret{"BAMBU_UID": "1", "BAMBU_SERIAL": "01S00A000000000", "BAMBU_TOKEN": "t"})
	if x := e["bambu"]; x.State != "incomplete" || len(x.Missing) != 0 || !strings.Contains(x.Error, "something.mqtt.bambulab.com") {
		t.Errorf("%+v", x)
	}
}

func TestEveryModuleCarriesOfItsConnector(t *testing.T) {
	mods, e := build(t, completeConfig(t.TempDir()), completeSecrets)
	for _, m := range mods {
		f, ok := connector.From(m.Connector)
		_, sw := reading.SwitchKey(m.Source) // an snmp device is one more switch
		if !ok || !slices.Contains(f.Sources, m.Source) && !(m.Connector == "snmp" && sw) || m.ReadingKb != f.Limit.ReadingKb || m.Min != time.Duration(f.Limit.MinS)*time.Second {
			t.Errorf("%s: %+v", m.Source, m)
		}
	}
	for id, x := range e {
		if x.State != "running" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	var ids []string
	for _, f := range connector.List() {
		ids = append(ids, f.ID)
	}
	o := slices.Clone(order)
	slices.Sort(o)
	slices.Sort(ids)
	if !slices.Equal(o, ids) {
		t.Error(order)
	}
}

// The other switches are read separately, each with its own source; one without its secrets does not stop the main one being read.
func TestOthersSwitchesReadEveryOneWithItsSource(t *testing.T) {
	base := map[string]logging.Secret{"SW_USER": "u", "SW_AUTH": "authentication", "SW_PRIV": "privacidad"}
	all := maps.Clone(base)
	maps.Copy(all, map[string]logging.Secret{"SW_SOTANO_USER": "u", "SW_SOTANO_AUTH": "authentication", "SW_SOTANO_PRIV": "privacidad",
		"SW_PATIO_2_USER": "u", "SW_PATIO_2_AUTH": "authentication", "SW_PATIO_2_PRIV": "privacidad"})
	cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"key": "sotano", "host": "192.0.2.3"}, {"key": "patio-2", "host": "192.0.2.4", "port": 1161}]}`
	sources := func(mods []collector.Module) (r []string) {
		for _, m := range mods {
			if m.Connector != "cisco-ios" { // the factory-default ones always run
				continue
			}
			if m.Every != time.Minute || m.Live != 10*time.Second {
				t.Errorf("%+v", m)
			}
			r = append(r, m.Source)
		}
		return r
	}
	mods, e := build(t, cfg, all)
	if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].State != "running" {
		t.Fatal(f, e["cisco-ios"])
	}
	mods, e = build(t, cfg, base) // without its own: its source stays, and each reading says what it lacks
	if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].State != "running" {
		t.Fatal(f, e["cisco-ios"])
	}
	if _, err := mods[1].Read(t.Context(), reading.Orders{}); err == nil || err.Error() != "missing SW_SOTANO_USER, SW_SOTANO_AUTH and SW_SOTANO_PRIV" {
		t.Error(err)
	}
	// a badly set one is left out on its own, and the connector says why; the main one and the others go on
	for bad, why := range map[string]string{
		`{"key": "ewc", "host": "192.0.2.5"}`:    "ewc",
		`{"key": "switch", "host": "192.0.2.5"}`: "switch",
		`{"key": "tplink", "host": "192.0.2.5"}`: "tplink",
		`{"key": "Sotano", "host": "192.0.2.5"}`: "Sotano",
		`{"key": "sotano", "host": "192.0.2.6"}`: "sotano", // repeated
		`{"key": "bodega", "host": ""}`:          "bodega",
		`{"key": "bodega", "host": "192.0.2.1"}`: "192.0.2.1", // the main one's
		`{"key": "bodega", "host": "192.0.2.3"}`: "192.0.2.3", // another one's
	} {
		cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"key": "sotano", "host": "192.0.2.3"}, ` + bad + `]}`
		mods, e := build(t, cfg, all)
		if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano"}) || e["cisco-ios"].State != "running" || !strings.Contains(e["cisco-ios"].Error, why) {
			t.Errorf("%s: %v %+v", bad, f, e["cisco-ios"])
		}
	}
	nine := `{"switch": {"host": "192.0.2.1"}, "switches": [`
	for i := range 9 {
		nine += fmt.Sprintf(`{"key": "s%d", "host": "192.0.2.%d"},`, i, 10+i)
	}
	mods, e = build(t, strings.TrimSuffix(nine, ",")+`]}`, all)
	if len(sources(mods)) != 9 || !strings.Contains(e["cisco-ios"].Error, "s8") { // the main one and 8; the ninth left out
		t.Errorf("%d %+v", len(mods), e["cisco-ios"])
	}
}

// 0.1: with nothing configured the factory-default ones run; the speed test, according to what was answered at first start.
func TestOnOfFactory(t *testing.T) {
	_, e := build(t, `{}`, nil)
	for _, f := range connector.List() {
		want := "off"
		if slices.Contains([]string{"probes", "internet", "host", "speedtest", "discovery"}, f.ID) {
			want = "running"
		}
		if e[f.ID].State != want {
			t.Errorf("%s: %+v", f.ID, e[f.ID])
		}
	}
	mods, _ := build(t, `{}`, nil)
	for _, m := range mods {
		if m.Source == "speedtest" { // before first start nobody said yes: it does not go out to the internet
			if x, err := m.Read(t.Context(), reading.Orders{}); x != nil || err != nil {
				t.Error("not answered yet, it does not measure", x, err)
			}
		}
	}
	d := t.TempDir()
	aj := filepath.Join(d, "settings.json")
	os.WriteFile(aj, []byte(`{"language":"es","speed":false}`), 0o644)
	if _, e = build(t, `{"settings": "`+aj+`"}`, nil); e["speedtest"].State != "off" {
		t.Error("declined:", e["speedtest"])
	}
	os.WriteFile(aj, []byte(`{"language":"es","speed":true}`), 0o644)
	mods, e = build(t, `{"settings": "`+aj+`"}`, nil)
	if e["speedtest"].State != "running" {
		t.Fatal(e["speedtest"])
	}
	os.WriteFile(aj, []byte(`{"language":"es","speed":false}`), 0o644) // the setup wizard changed it with the collector already running
	for _, m := range mods {
		if m.Source == "speedtest" {
			if x, err := m.Read(t.Context(), reading.Orders{}); err != nil || x != nil {
				t.Error("it does not measure if it was declined", x, err)
			}
		}
	}
}

// 0.1: discovery reads what the discovery service left in its socket.
func TestDiscoveryReadsOfSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/observed" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"devices":[{"ip":"192.0.2.40","mac":"00:00:5e:00:53:a0","name":"Equipo 1"}]}`)
	}))
	mods, e := build(t, `{"discovery": {"socket": "`+sock+`"}}`, nil)
	if e["discovery"].State != "running" {
		t.Fatal(e["discovery"])
	}
	for _, m := range mods {
		if m.Source != reading.ObservedSet {
			continue
		}
		x, err := m.Read(t.Context(), reading.Orders{})
		if d, _ := x.(reading.ObservedData); err != nil || len(d.Devices) != 1 || d.Devices[0].Name != "Equipo 1" {
			t.Fatal(x, err)
		}
		return
	}
	t.Fatal("no observed module")
}

// 0.4 snmp: each device is one more switch, with its source sw-<key>; v3 if the version is missing, v2c by community and flagged as
// clear text. A key cisco-ios already uses, or a bad one, is left out on its own; one without its secrets says what it lacks.
func TestSNMPDevicesAreMoreSwitches(t *testing.T) {
	a := fakeagent.New(t, map[string]any{".1.3.6.1.2.1.2.2.1.3.1": 6, ".1.3.6.1.2.1.31.1.1.1.1.1": "ge1", ".1.3.6.1.2.1.2.2.1.8.1": 1, ".1.3.6.1.2.1.31.1.1.1.15.1": 1000})
	c := fakeagent.NewSHA256(t, map[string]any{".1.3.6.1.2.1.2.2.1.3.1": 6, ".1.3.6.1.2.1.31.1.1.1.1.1": "ge1", ".1.3.6.1.2.1.2.2.1.8.1": 1})
	b := fakeagent.New(t, map[string]any{".1.3.6.1.2.1.2.2.1.3.1": 6, ".1.3.6.1.2.1.31.1.1.1.1.1": "ge1", ".1.3.6.1.2.1.2.2.1.8.1": 1, ".1.3.6.1.2.1.31.1.1.1.15.1": 1000})
	b.SetCommunity("made-up-community")
	s := map[string]logging.Secret{"SNMP_GARAGE_USER": fakeagent.User, "SNMP_GARAGE_AUTH": fakeagent.Auth, "SNMP_GARAGE_PRIV": fakeagent.Priv, "SNMP_ATTIC_COMMUNITY": "made-up-community",
		"SNMP_LOFT_USER": fakeagent.User, "SNMP_LOFT_AUTH": fakeagent.Auth, "SNMP_LOFT_PRIV": fakeagent.Priv,
		"SW_SOTANO_USER": "u", "SW_SOTANO_AUTH": "authentication", "SW_SOTANO_PRIV": "privacidad"}
	cfg := fmt.Sprintf(`{"switches": [{"key": "sotano", "host": "192.0.2.3"}], "snmp": {"devices": [{"key": "garage", "host": "127.0.0.1", "port": %d}, {"key": "attic", "host": "localhost", "port": %d, "version": "v2c"},
		{"key": "sotano", "host": "192.0.2.9"}, {"key": "Bad", "host": "192.0.2.10"}, {"key": "shed", "host": "192.0.2.11"}, {"key": "loft", "host": "127.0.0.1", "port": %d}]}}`, a.Port, b.Port, c.Port)
	mods, e := build(t, cfg, s)
	got := map[string]collector.Module{}
	for _, m := range mods {
		if m.Connector == "snmp" {
			got[m.Source] = m
		}
	}
	if len(got) != 4 || e["snmp"].State != "running" || !strings.Contains(e["snmp"].Error, "sotano") || !strings.Contains(e["snmp"].Error, "Bad") {
		t.Fatal(slices.Collect(maps.Keys(got)), e["snmp"])
	}
	for src, v2c := range map[string]bool{"sw-garage": false, "sw-attic": true, "sw-loft": false} { // loft: v3 with SHA-256, found by itself
		m := got[src]
		if m.Every != time.Minute || m.Live != 10*time.Second {
			t.Errorf("%s: %+v", src, m)
		}
		x, err := m.Read(t.Context(), reading.Orders{})
		if err != nil {
			t.Fatal(src, err)
		}
		b, _ := json.Marshal(x)
		var d struct {
			Host     string
			Ports    []reading.Port
			Unknowns []string
		}
		_ = json.Unmarshal(b, &d)
		if len(d.Ports) != 1 || d.Ports[0].Port != "ge1" || d.Host == "" || slices.Contains(d.Unknowns, "clear_text") != v2c {
			t.Errorf("%s: %s", src, b)
		}
	}
	if _, err := got["sw-shed"].Read(t.Context(), reading.Orders{}); err == nil || err.Error() != "missing SNMP_SHED_USER, SNMP_SHED_AUTH and SNMP_SHED_PRIV" {
		t.Error(err)
	}
}

// 0.4: the agents' broker is the one the installer sets up unless the block says another.
func TestAgentsBrokerDefault(t *testing.T) {
	var c config
	if err := json.Unmarshal([]byte(`{"computer": {}}`), &c); err != nil {
		t.Fatal(err)
	}
	if o := agentsMQTT(c, nil); o.Dir != "mosquitto:1883" || o.ClientID != "tonatiuh-agents" {
		t.Fatal(o.Dir)
	}
	c.Computer.Broker = "192.0.2.40:1883"
	if o := agentsMQTT(c, nil); o.Dir != "192.0.2.40:1883" {
		t.Fatal(o.Dir)
	}
}

// 0.4: privacy des only when the block says so, flagged as weak; a v3 device on AES that reads nothing suggests des only if the
// switch has no AES. Never a fallback by itself.
func TestSNMPPrivacyDES(t *testing.T) {
	values := map[string]any{".1.3.6.1.2.1.2.2.1.3.1": 6, ".1.3.6.1.2.1.31.1.1.1.1.1": "ge1", ".1.3.6.1.2.1.2.2.1.8.1": 1}
	a := fakeagent.NewWith(t, values, fakeagent.Options{DES: true})
	s := map[string]logging.Secret{"SNMP_OLD_USER": fakeagent.User, "SNMP_OLD_AUTH": fakeagent.Auth, "SNMP_OLD_PRIV": fakeagent.Priv,
		"SNMP_AES_USER": fakeagent.User, "SNMP_AES_AUTH": fakeagent.Auth, "SNMP_AES_PRIV": fakeagent.Priv}
	cfg := fmt.Sprintf(`{"snmp": {"devices": [{"key": "old", "host": "127.0.0.1", "port": %d, "privacy": "des"}, {"key": "aes", "host": "localhost", "port": %d}]}}`, a.Port, a.Port)
	mods, _ := build(t, cfg, s)
	got := map[string]collector.Module{}
	for _, m := range mods {
		got[m.Source] = m
	}
	x, err := got["sw-old"].Read(t.Context(), reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(x)
	if !strings.Contains(string(b), `"des_privacy"`) {
		t.Fatalf("DES is flagged: %s", b)
	}
	if _, err := got["sw-aes"].Read(t.Context(), reading.Orders{}); err == nil || !strings.Contains(err.Error(), "privacy: des") {
		t.Fatalf("the default stays AES and only suggests des: %v", err)
	}
}

// Audit 0.4 (D1) and verification (VC4): a router or controller over http says so at once, in its state, before any reading works;
// over https it doesn't.
func TestControllerOverHTTPSaysItAtOnce(t *testing.T) {
	for cfg, plain := range map[string]bool{`{"netgear": {"url": "http://127.0.0.1:5000"}}`: true, `{"openwrt": {"url": "http://127.0.0.1"}}`: true,
		`{"mikrotik": {"url": "http://127.0.0.1"}, "openwrt": {"url": "https://127.0.0.1", "fingerprint": "` + strings.Repeat("ab", 32) + `"}}`: true} {
		_, e := build(t, cfg, map[string]logging.Secret{"NETGEAR_PASSWORD": "made-up", "OPENWRT_USER": "u", "OPENWRT_PASSWORD": "p", "MIKROTIK_USER": "u", "MIKROTIK_PASSWORD": "p"})
		for id, x := range e {
			if x.State != "running" || id != "netgear" && id != "openwrt" && id != "mikrotik" {
				continue
			}
			http := !strings.Contains(cfg, `"`+id+`": {"url": "https`)
			if strings.Contains(x.Error, "travel unencrypted") != (plain && http) {
				t.Errorf("%s %s: %q", cfg, id, x.Error)
			}
		}
	}
}

// Audit 0.4: a controller read over plain http says so (C11); refused credentials deliver nothing, so the engine backs off (C5).
func TestControllerSaysClearTextAndRefusal(t *testing.T) {
	ok := func(context.Context) (reading.NetworkData, error) { return reading.NewNetworkData(), nil }
	for url, plain := range map[string]bool{"http://192.0.2.1:5000": true, "HTTP://192.0.2.1": true, "https://192.0.2.1": false} {
		x, _ := controller(url, ok)(t.Context(), reading.Orders{})
		if slices.Contains(x.(reading.NetworkData).Unknowns, "http_clear_text") != plain {
			t.Errorf("%s: %v", url, x)
		}
	}
	no := func(context.Context) (reading.NetworkData, error) {
		return reading.NewNetworkData(), fmt.Errorf("wrong password: %w", reading.ErrRefused)
	}
	if x, err := controller("https://192.0.2.1", no)(t.Context(), reading.Orders{}); x != nil || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(x, err)
	}
	down := func(context.Context) (reading.NetworkData, error) {
		return reading.NewNetworkData(), errors.New("connection refused")
	}
	if x, err := controller("https://192.0.2.1", down)(t.Context(), reading.Orders{}); x != nil || err == nil { // VC1: an empty reading would «disconnect» everyone
		t.Fatal("a failed read delivered a reading", x, err)
	}
}

// Audit 0.4 (C23): a v3 device never falls back to a community that happens to be stored: without its v3 secrets it says what is
// missing, even if the switch would answer that community.
func TestV3NeverUsesAStoredCommunity(t *testing.T) {
	a := fakeagent.New(t, map[string]any{".1.3.6.1.2.1.2.2.1.3.1": 6, ".1.3.6.1.2.1.31.1.1.1.1.1": "ge1", ".1.3.6.1.2.1.2.2.1.8.1": 1})
	a.SetCommunity("made-up-community")
	mods, _ := build(t, fmt.Sprintf(`{"snmp": {"devices": [{"key": "garage", "host": "127.0.0.1", "port": %d}]}}`, a.Port), map[string]logging.Secret{"SNMP_GARAGE_COMMUNITY": "made-up-community"})
	for _, m := range mods {
		if m.Source != "sw-garage" {
			continue
		}
		if _, err := m.Read(t.Context(), reading.Orders{}); err == nil || !strings.Contains(err.Error(), "USER") {
			t.Fatal("a v3 device read with a community", err)
		}
		return
	}
	t.Fatal("no sw-garage module")
}
