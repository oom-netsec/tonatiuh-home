package cisco

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

func agent(t *testing.T) (*fakeagent.Agent, *snmp.Client) {
	v := map[string]any{}
	set := func(table, suf string, x any) {
		oid := fast[table]
		if oid == "" {
			oid = slow[table]
		}
		v[oid+"."+suf] = x
	}
	set("name", "1", "Vl1")
	for i, e := range [][3]int{{1, 1, 1000}, {1, 2, 10}, {2, 2, 10}} { // admin, oper, mbps
		idx := fmt.Sprint(10101 + i)
		set("name", idx, fmt.Sprintf("Gi0/%d", i+1))
		set("description", idx, "puerto ejemplo")
		set("admin", idx, e[0])
		set("oper", idx, e[1])
		set("mbps", idx, e[2])
		set("duplex", idx, 3)
		set("vlan", idx, 1)
		set("trunk", idx, 2)
		set("change", idx, 5000)
		for _, k := range []string{"in_oct", "out_oct", "in_err", "out_desc"} {
			set(k, idx, int64(1000))
		}
		set("puente_if", fmt.Sprint(i+1), 10101+i)
	}
	set("start", "0", int64(100000))
	set("fdb_puerto", "0.0.94.0.83.9", 1)
	set("fdb_estado", "0.0.94.0.83.9", 3)
	set("fdb_puerto", "0.0.94.0.83.8", 1)
	set("fdb_estado", "0.0.94.0.83.8", 4) // the switch's own: doesn't count
	set("arp", "1.192.0.2.9", "\x00\x00\x5e\x00\x53\x09")
	set("cdp_id", "10102.7", "NORTE")
	set("cdp_puerto", "10102.7", "GigabitEthernet0")
	set("cdp_plataforma", "10102.7", "EJ")
	set("poe_estado", "1.1", 3)
	set("poe_clase", "1.1", 5)
	set("poe_mw", "1.1", 13449)
	set("poe_presupuesto", "1", 240)
	set("poe_usado", "1", 38)
	set("temperature", "1004", 52)
	set("cpu", "1", 24)
	set("stp", "0", 7)
	for _, n := range []int{1, 10, 1002} {
		set("vlans", fmt.Sprintf("1.%d", n), 1)
	}
	a := fakeagent.New(t, v)
	c, err := snmp.New(snmp.Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: fakeagent.Priv, Wait: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return a, c
}

func TestSwitchBySnmp(t *testing.T) {
	a, c := agent(t)
	now := time.Unix(1_800_000_000, 0)
	s := NewSwitch(c, func() time.Time { return now })
	s.Host = "192.0.2.2"
	x, err := s.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(reading.SwitchData)
	if d.Host != "192.0.2.2" { // with it, the core knows which inventory device each switch is
		t.Error(d.Host)
	}
	p := d.Ports[0]
	if len(d.Ports) != 3 || p.State != "up" || p.InBps != nil || p.PoE.Watts != 13.4 || p.PoE.Class != 4 || *p.ChangeAgoS != 950 ||
		!reflect.DeepEqual(p.MACs, []reading.MACPort{{MAC: mac(9), IP: "192.0.2.9"}}) {
		t.Fatalf("%+v", p)
	}
	if d.Ports[1].State != "down" || d.Ports[1].Mbps != 0 || d.Ports[1].Neighbor.Name != "NORTE" || d.Ports[2].State != "off" || d.Ports[2].PoE != nil {
		t.Fatalf("%+v", d.Ports)
	}
	if !reflect.DeepEqual(d.VLANs, []int{1, 10}) || *d.STPChanges != 7 || *d.Temperature != 52 || *d.OnS != 1000 {
		t.Fatalf("%+v", d)
	}
	a.Set(fast["in_oct"]+".10101", int64(1000+75_000))
	a.Set(fast["in_err"]+".10101", int64(1003))
	a.Set(slow["description"]+".10101", "otra") // within the minute it isn't reread
	now = now.Add(10 * time.Second)
	x, err = s.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	if p = x.(reading.SwitchData).Ports[0]; *p.InBps != 60_000 || *p.Errors != 3 || p.Seconds != 10 || p.Description != "puerto ejemplo" {
		t.Fatalf("%+v", p)
	}
	a.Set(fast["in_oct"]+".10101", int64(5)) // the switch reset its counters
	now = now.Add(60 * time.Second)
	x, _ = s.Read(ctx, reading.Orders{})
	if p = x.(reading.SwitchData).Ports[0]; p.InBps != nil || p.Description != "otra" {
		t.Fatalf("%+v", p)
	}
	a.Mute(true)
	if _, err := s.Read(ctx, reading.Orders{}); err == nil {
		t.Fatal("a mute switch is not a switch without ports")
	}
}

func ewcFake(t *testing.T, routes map[string]string) (*EWC, *[]string) {
	t.Helper()
	requested := &[]string{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		if r.Method != http.MethodGet || u != "viewer" || p != "secreta" {
			w.WriteHeader(401)
			return
		}
		*requested = append(*requested, r.URL.String())
		if v, there := routes["extras"]; there && strings.Contains(r.URL.RawQuery, "policy-data") { // the separate query
			if v == "" {
				w.WriteHeader(400)
				return
			}
			if v == "lenta" {
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return
			}
			w.Write([]byte(v))
			return
		}
		for k, v := range routes {
			if strings.HasSuffix(r.URL.Path, k) {
				if v == "" {
					w.WriteHeader(204)
					return
				}
				w.Write([]byte(v))
				return
			}
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(s.Close)
	h := sha256.Sum256(s.Certificate().Raw)
	e, err := NewEWC(s.URL+"/restconf/data/", "viewer", "secreta", hex.EncodeToString(h[:]))
	if err != nil {
		t.Fatal(err)
	}
	return e, requested
}

func TestEwcOddCases(t *testing.T) {
	aps := `{"x:capwap-data":[{"wtp-mac":"00:00:5e:00:53:01","name":"NORTE","ip-addr":"192.0.2.4"}]}`
	empty := map[string]string{"client-oper-data": "", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""}
	e, _ := ewcFake(t, empty)
	x, err := e.Read(ctx, reading.Orders{})
	if err != nil || len(x.(reading.WiFiData).Clients) != 0 || x.(reading.WiFiData).APs[0].Name != "Norte" {
		t.Fatalf("zero clients is a valid reading: %+v %v", x, err)
	}
	for name, routes := range map[string]map[string]string{
		"no APs": {"client-oper-data": "", "capwap-data": "", "radio-oper-data": "", "rrm-measurement": ""},
		"404":    {"client-oper-data": ""}, "not JSON": {"client-oper-data": "<html>", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""},
	} {
		e, _ := ewcFake(t, routes)
		if _, err := e.Read(ctx, reading.Orders{}); err == nil || strings.Contains(err.Error(), "secreta") {
			t.Fatal(name, err)
		}
	}
	e, _ = ewcFake(t, map[string]string{"client-oper-data": `{"x:client-oper-data":{"common-oper-data":[{"client-mac":"00:00:5E:00:53:09","ap-name":"SUR"}],
		"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","most-recent-rssi":-50,"speed":"866"}],"sisf-db-mac":[{"mac-addr":"00:00:5E:00:53:09","ipv4-binding":{"ip-key":{"ip-addr":"192.0.2.9"}}}]}}`,
		"capwap-data": aps, "radio-oper-data": "", "rrm-measurement": "", "rogue-data": `{"x:rogue-data":[{"rogue-address":"00:00:5e:00:53:01","last-channel":6,"max-detected-rssi":-60,"ap-name-max-rssi":"NORTE"},{"rogue-address":"00:00:5e:00:53:02"}]}`})
	x, err = e.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	if c := x.(reading.WiFiData).Clients[0]; c.MAC != mac(9) || c.Mbps != 866 || c.IP != "192.0.2.9" || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	v, err := e.Neighbors(ctx, reading.Orders{})
	if err != nil || len(v.([]reading.Neighbor)) != 1 || v.([]reading.Neighbor)[0].Band != "2.4 GHz" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestEwcOnlyItsCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	e, err := NewEWC(s.URL, "viewer", "secreta", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Read(ctx, reading.Orders{}); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"http://192.0.2.1", strings.Repeat("ab", 32)}, {"https://192.0.2.1", ""}} {
		if _, err := NewEWC(m[0], "l", "s", m[1]); err == nil {
			t.Fatal(m)
		}
	}
}

func TestConfigEwc(t *testing.T) {
	routes := map[string]string{}
	for _, m := range Models {
		routes[m] = `{"` + m + `":{"b":1,"a":2}}`
	}
	e, _ := ewcFake(t, routes)
	d, err := e.Config(ctx)
	if err != nil || strings.Count(string(d), "native:native") != 2 || strings.Index(string(d), `"a": 2`) > strings.Index(string(d), `"b": 1`) {
		t.Fatal(string(d), err)
	}
	delete(routes, Models[3])
	if _, err := e.Config(ctx); err == nil {
		t.Fatal("a missing model is not a complete config")
	}
}

// A MAC with several IPs: all are sent, so whoever knows which it should have can pick.
func TestSeveralIpsInAMac(t *testing.T) {
	m := snmp.Value{Text: "\x00\x00\x5e\x00\x53\x09"}
	d, _ := translate(tables{"arp": {"1.192.0.2.7": m, "1.192.0.2.155": m, "1.192.0.2.9": {Text: "\x00\x00\x5e\x00\x53\x0a"}}}, nil, 0)
	if l := d.IPs["00:00:5e:00:53:09"]; len(d.IPs) != 1 || !slices.Contains(l, "192.0.2.7") || !slices.Contains(l, "192.0.2.155") || d.ARP["00:00:5e:00:53:09"] != "192.0.2.155" {
		t.Fatal(d.IPs, d.ARP)
	}
}

// Protocol (from ewlc-ms-phy-type, in the same query), and separately spatial streams, VLAN and authentication. If the separate query
// fails (a field that version doesn't know), those stay empty and the clients are read anyway.
func TestEwcDataOfClient(t *testing.T) {
	aps := `{"x:capwap-data":[{"wtp-mac":"00:00:5e:00:53:01","name":"NORTE","ip-addr":"192.0.2.4"}]}`
	main := `{"x:client-oper-data":{"common-oper-data":[{"client-mac":"00:00:5E:00:53:09","ap-name":"SUR"}],
		"dot11-oper-data":[{"ms-mac-address":"00:00:5E:00:53:09","current-channel":36,"vap-ssid":"home","ewlc-ms-phy-type":"client-dot11ax-5ghz-prot"}],
		"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","most-recent-rssi":-50,"speed":"866"}]}}`
	extras := `{"x:client-oper-data":{"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","spatial-stream":2}],
		"policy-data":[{"mac":"00:00:5E:00:53:09","res-vlan-id":10}],
		"dot11-oper-data":[{"ms-mac-address":"00:00:5E:00:53:09","ms-wifi":{"wpa-version":"wpa2","auth-key-mgmt":"dot11-akm-psk"}}]}}`
	e, _ := ewcFake(t, map[string]string{"client-oper-data": main, "extras": extras, "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	x, err := e.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	c := x.(reading.WiFiData).Clients[0]
	if c.Protocol != "802.11ax" || c.Streams == nil || *c.Streams != 2 || c.VLAN == nil || *c.VLAN != 10 || c.Authentication != "WPA2-PSK" {
		t.Fatalf("%+v", c)
	}
	e, _ = ewcFake(t, map[string]string{"client-oper-data": main, "extras": "", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	if x, err = e.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal("the separate query brought down the reading:", err)
	}
	if c := x.(reading.WiFiData).Clients[0]; c.Protocol != "802.11ax" || c.Streams != nil || c.VLAN != nil || c.Authentication != "" || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	e, _ = ewcFake(t, map[string]string{"client-oper-data": main, "extras": "lenta", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	e.extrasDeadline = 100 * time.Millisecond // the separate one has its own deadline (15 s); if it is slow, only it stays null
	start := time.Now()
	if x, err = e.Read(ctx, reading.Orders{}); err != nil || time.Since(start) > 3*time.Second {
		t.Fatal("the slow query brought down or stalled the reading:", err, time.Since(start))
	}
	if c := x.(reading.WiFiData).Clients[0]; c.Streams != nil || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	if n, _ := NewEWC("https://192.0.2.1", "u", "c", strings.Repeat("ab", 32)); n.extrasDeadline != 15*time.Second {
		t.Fatal(n.extrasDeadline)
	}
}
