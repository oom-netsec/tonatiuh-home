package server

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// 0.2, add a device: what each read connector asks for.
func TestTypesOfConnector(t *testing.T) {
	b := newBench(t)
	if w := b.ask(req{method: "GET", rpath: prefix + "/connectors/types", role: "viewer"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	var l []struct {
		Id              string
		FactoryDefault  bool
		InternetToExits bool `json:"reachesInternet"`
		Fields          []struct {
			Name, Type, Label string
			Optional          bool
			Texts             map[string]struct{ Key string }
			Items             *struct {
				Fields []struct {
					Name, Type, Label, Default string
					Choices                    []string
					When                       map[string]string
				}
				Secrets []struct {
					Name, Label string
					When        map[string]string
					Texts       map[string]struct{ Key string }
				}
			}
		}
		Secrets []struct {
			Name     string
			Optional bool
			Texts    map[string]struct{ Key string }
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/connectors/types", role: "admin"}, &l)
	por := map[string]int{}
	for i, x := range l {
		por[x.Id] = i
	}
	tp := l[por["tplink"]]
	if len(tp.Fields) != 2 || tp.Fields[0].Name != "tplink.url" || tp.Fields[0].Type != "url" || tp.Fields[0].Optional || tp.Fields[0].Texts["label"].Key != "connector.field.tplink_url" || !strings.HasPrefix(tp.Fields[0].Label, "TP-Link web page URL") {
		t.Fatalf("%+v", tp)
	}
	if len(tp.Secrets) != 2 || tp.Secrets[0].Name != "TPLINK_USER" || !tp.Secrets[0].Optional || tp.Secrets[1].Texts["label"].Key != "connector.secret.tplink_password" {
		t.Fatalf("%+v", tp.Secrets)
	}
	if v := l[por["speedtest"]]; !v.FactoryDefault || !v.InternetToExits || l[por["tplink"]].FactoryDefault {
		t.Fatalf("%+v", v)
	}
	sn := l[por["snmp"]].Fields // audit 0.4 (K1): each device's fields and secrets, for the form
	if len(sn) != 1 || sn[0].Items == nil || len(sn[0].Items.Fields) != 5 || sn[0].Items.Fields[3].Name != "version" || sn[0].Items.Fields[3].Default != "v3" ||
		sn[0].Items.Fields[4].When["version"] != "v3" || sn[0].Items.Fields[1].Label != "Switch IP" {
		t.Fatalf("%+v", sn)
	}
	if s := sn[0].Items.Secrets; len(s) != 4 || s[3].Name != "SNMP_{KEY}_COMMUNITY" || s[3].When["version"] != "v2c" || s[0].Texts["label"].Key != "connector.secret.snmp_user" || s[0].Label == "" {
		t.Fatalf("%+v", s)
	}
	if tp.Fields[0].Items != nil {
		t.Fatal("items only for a list")
	}
	for _, c := range l[por["tapo"]].Fields {
		if c.Name == "go2rtc" {
			t.Fatal("go2rtc is set up by the installer")
		}
	}
}

// The blocks: the first time the ones in collector.json are migrated; then set, remove and the reload. No secret is stored in the
// core or shows up in the audit log.
func TestBlocksOfConnector(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{"ipp": {"printer.ip": "192.0.2.6"}, "pc": {"computer.broker": "192.0.2.5:1883"}, "agent": {"computer.broker": "192.0.2.5:1883"}}
	b.re.assigned = map[string]bool{"MQTT_USER": true, "MQTT_PASSWORD": true}
	var l []struct {
		Id      string
		Fields  map[string]any
		Secrets map[string]bool
		Who     string
		Reload  struct{ State string }
	}
	b.good(req{method: "GET", rpath: prefix + "/connectors/blocks", role: "admin"}, &l)
	if len(l) != 3 || l[0].Id != "ipp" || l[0].Fields["printer.ip"] != "192.0.2.6" || l[0].Who != "migration" || l[0].Reload.State != "pending" || !l[1].Secrets["MQTT_USER"] {
		t.Fatalf("%+v", l)
	}
	file := filepath.Join(b.settings, connector.BlocksFile)
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal(i, err)
	}
	b.re.legacy = map[string]map[string]any{"tplink": {"tplink.url": "http://192.0.2.99"}}
	b.good(req{method: "GET", rpath: prefix + "/connectors/blocks", role: "admin"}, &l)
	if len(l) != 3 {
		t.Fatal("migrated only once", l)
	}

	var x struct {
		Id      string
		Secrets map[string]bool
		Changed time.Time
		Reload  struct{ State string }
	}
	b.good(req{method: "PUT", rpath: prefix + "/connectors/tplink/block", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secrets": map[string]any{"TPLINK_PASSWORD": "muy-secreta"}}}, &x)
	if x.Id != "tplink" || !x.Secrets["TPLINK_PASSWORD"] || x.Secrets["TPLINK_USER"] || x.Reload.State != "pending" {
		t.Fatalf("%+v", x)
	}
	if len(b.re.secrets) != 1 || *b.re.secrets[0]["TPLINK_PASSWORD"] != "muy-secreta" {
		t.Fatal(b.re.secrets)
	}
	d, _ := os.ReadFile(file)
	a, _ := b.bit.Page(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if strings.Contains(string(d), "muy-secreta") || strings.Contains(string(j), "muy-secreta") || !strings.Contains(string(j), "TPLINK_PASSWORD") || !strings.Contains(string(j), "connectors migrated") {
		t.Fatal(string(d), string(j))
	}
	// The collector already set it up with this block: up to date.
	changed := x.Changed
	b.re.connectors = []collector.ConnectorState{{ID: "tplink", State: "running", Missing: []string{}, Block: &changed, Armed: &changed}}
	var cs []struct {
		Id     string
		Reload struct {
			State string
			Armed *time.Time
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/settings/connectors", role: "admin"}, &cs)
	for _, c := range cs {
		if c.Id == "tplink" && (c.Reload.State != "up_to_date" || c.Reload.Armed == nil) || c.Id == "ipp" && c.Reload.State != "pending" || c.Id == "host" && c.Reload.State != "pending" {
			t.Fatalf("%+v", c)
		}
	}

	for _, c := range []struct {
		rpath   string
		body    map[string]any
		code    int
		keyName string
	}{
		{rpath: "tplink", body: map[string]any{"fields": map[string]any{"tplink.url": "ftp://x"}}, code: 400, keyName: "error.connector.field"},
		{rpath: "tplink", body: map[string]any{"fields": map[string]any{"go2rtc": "unix:/x"}}, code: 400, keyName: "error.connector.too_many"},
		{rpath: "tplink", body: map[string]any{"fields": map[string]any{}, "secrets": map[string]any{"SW_AUTH": "x"}}, code: 400, keyName: "error.connector.too_many"},
		{rpath: "github", body: map[string]any{"fields": map[string]any{}}, code: 404, keyName: "error.connector.not_found"},
	} {
		w := b.ask(req{method: "PUT", rpath: prefix + "/connectors/" + c.rpath + "/block", role: "admin", body: c.body})
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.keyName) {
			t.Error(c.rpath, c.body, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "PUT", rpath: prefix + "/connectors/tplink/block", role: "viewer", body: map[string]any{"fields": map[string]any{}}}); w.Code != 403 {
		t.Fatal(w.Code)
	}

	// Removing pc: its MQTT secrets stay, because agent (with a block) uses them; tplink's are removed with it.
	b.re.secrets = nil
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/connectors/pc/block", role: "admin"}); w.Code != 204 || len(b.re.secrets) != 0 {
		t.Fatal(w.Code, b.re.secrets)
	}
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/connectors/tplink/block", role: "admin"}); w.Code != 204 || len(b.re.secrets) != 1 {
		t.Fatal(w.Code, b.re.secrets)
	}
	if s := b.re.secrets[0]; len(s) != 2 || s["TPLINK_USER"] != nil || s["TPLINK_PASSWORD"] != nil {
		t.Fatal(s)
	}
	b.good(req{method: "GET", rpath: prefix + "/connectors/blocks", role: "admin"}, &l)
	if slices.ContainsFunc(l, func(x struct {
		Id      string
		Fields  map[string]any
		Secrets map[string]bool
		Who     string
		Reload  struct{ State string }
	}) bool {
		return x.Id == "tplink" || x.Id == "pc"
	}) {
		t.Fatal(l)
	}
	// Without the collector, a secret can't be saved: 409 and the block doesn't change.
	b.re.err = signing.ErrNoService
	w := b.ask(req{method: "PUT", rpath: prefix + "/connectors/bambu/block", role: "admin", body: map[string]any{"fields": map[string]any{"bambu.server": "https://192.0.2.8"}, "secrets": map[string]any{"BAMBU_TOKEN": "t"}}})
	if w.Code != 409 || strings.Contains(mustRead(file), "bambu") {
		t.Fatal(w.Code, w.Body)
	}
}

func mustRead(r string) string { d, _ := os.ReadFile(r); return string(d) }

// Test: the collector reads once; past the limit it says so with its text; one at a time is enforced by the collector (429).
func TestTestConnector(t *testing.T) {
	b := newBench(t)
	msg := "The test took longer than 30 s"
	b.re.connectorTest = collector.Test{Error: &msg, Time: true, Read: []collector.Read{}}
	var p struct {
		Ok    bool
		Error string
		Texts map[string]struct{ Key string }
	}
	b.good(req{method: "POST", rpath: prefix + "/connectors/tplink/test", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"}, "secrets": map[string]any{"TPLINK_PASSWORD": "c"}}}, &p)
	if p.Ok || p.Error != msg || p.Texts["error"].Key != "error.connector.test_timeout" || !slices.Contains(b.re.requested, "POST /connectors/tplink/test") {
		t.Fatalf("%+v %v", p, b.re.requested)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/connectors/tplink/test", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": 3}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
	b.re.err = signing.ErrNoService
	if w := b.ask(req{method: "POST", rpath: prefix + "/connectors/ipp/test", role: "admin", body: map[string]any{"fields": map[string]any{}}}); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
}

// Verification 0.4 (VC4): testing a router or controller over plain http says so, whether it worked or not; https and other
// connectors don't.
func TestTestOverHTTPSaysClearText(t *testing.T) {
	b := newBench(t)
	msg := "OpenWrt didn't accept the user or password (rpcd login): refused"
	for body, want := range map[string]bool{"http://192.0.2.1": true, "https://192.0.2.1": false} {
		b.re.connectorTest = collector.Test{Error: &msg, Read: []collector.Read{}}
		var p struct{ Unknowns []string }
		fields := map[string]any{"openwrt.url": body}
		if !want {
			fields["openwrt.fingerprint"] = strings.Repeat("ab", 32)
		}
		b.good(req{method: "POST", rpath: prefix + "/connectors/openwrt/test", role: "admin", body: map[string]any{"fields": fields, "secrets": map[string]any{"OPENWRT_USER": "u", "OPENWRT_PASSWORD": "p"}}}, &p)
		if slices.Contains(p.Unknowns, "http_clear_text") != want {
			t.Errorf("%s: %v", body, p.Unknowns)
		}
	}
	var p struct{ Unknowns []string }
	b.good(req{method: "POST", rpath: prefix + "/connectors/tplink/test", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"}, "secrets": map[string]any{"TPLINK_PASSWORD": "c"}}}, &p)
	if len(p.Unknowns) != 0 {
		t.Error("only the router and controller connectors", p.Unknowns)
	}
}

// Audit 0.2 #1: saved secrets only go to the saved destination. With another destination, the required ones go in the body (otherwise
// 400 without opening anything) and the optional ones that don't come aren't used.
func TestTestNotSendsSecretsToOtherDestination(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	b.good(req{method: "PUT", rpath: prefix + "/connectors/tplink/block", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secrets": map[string]any{"TPLINK_USER": "u", "TPLINK_PASSWORD": "guardada"}}}, nil)
	b.re.connectorTest = collector.Test{OK: true, Read: []collector.Read{}}
	test := func(id string, body map[string]any) (int, string) {
		w := b.ask(req{method: "POST", rpath: prefix + "/connectors/" + id + "/test", role: "admin", body: body})
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		id   string
		body map[string]any
	}{
		{id: "tplink", body: map[string]any{"fields": map[string]any{"tplink.url": "http://198.51.100.9"}}},
		{id: "tplink", body: map[string]any{"fields": map[string]any{}}}, // no destination is not the saved one
		{id: "cisco-ios", body: map[string]any{"fields": map[string]any{"switch.host": "198.51.100.9"}}},
	} {
		if k, s := test(c.id, c.body); k != 400 || !strings.Contains(s, "error.connector.other_destination") {
			t.Fatal(c, k, s)
		}
	}
	if len(b.re.tested) != 0 {
		t.Fatal("nothing was opened:", b.re.tested)
	}
	// Same destination: the saved ones apply (not sent as null).
	if k, s := test("tplink", map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"}}); k != 200 || len(b.re.tested) != 1 || b.re.tested[0]["secrets"] != nil && len(b.re.tested[0]["secrets"].(map[string]*string)) != 0 {
		t.Fatal(k, s, b.re.tested)
	}
	// Another destination with the password in the body: the saved (optional) user doesn't travel.
	if k, s := test("tplink", map[string]any{"fields": map[string]any{"tplink.url": "http://198.51.100.9"}, "secrets": map[string]any{"TPLINK_PASSWORD": "otra"}}); k != 200 {
		t.Fatal(k, s)
	}
	s := b.re.tested[1]["secrets"].(map[string]*string)
	if u, there := s["TPLINK_USER"]; !there || u != nil || *s["TPLINK_PASSWORD"] != "otra" {
		t.Fatal(s)
	}
}

// Audit 0.2 #5: what fails validation when migrating isn't lost silently: it stays in the audit log as dropped and its reload says
// failed (the collector treats it as having no block).
func TestMigrationDroppedRecords(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{"cisco-ios": {"switch.host": "switch.lan"}, "ipp": {"printer.ip": "192.0.2.6"}}
	var l []struct {
		Id     string
		Fields map[string]any
		Reload struct {
			State string
			Error *string
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/connectors/blocks", role: "admin"}, &l)
	if len(l) != 2 || l[0].Id != "cisco-ios" || l[0].Reload.State != "failed" || l[0].Reload.Error == nil || !strings.Contains(*l[0].Reload.Error, "switch.host") || l[0].Fields["switch.host"] != "switch.lan" {
		t.Fatalf("%+v", l)
	}
	a, _ := b.bit.Page(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if !strings.Contains(string(j), "dropped: cisco-ios") {
		t.Fatal(string(j))
	}
	// Setting it right fixes it.
	var x struct{ Reload struct{ State string } }
	b.good(req{method: "PUT", rpath: prefix + "/connectors/cisco-ios/block", role: "admin", body: map[string]any{"fields": map[string]any{"switch.host": "192.0.2.1"}}}, &x)
	if x.Reload.State != "pending" {
		t.Fatal(x)
	}
}

// Audit 0.2 #9: no half states. If connectors.json can't be written, the secrets aren't sent.
func TestBlockWithoutStatesToAverages(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	b.good(req{method: "GET", rpath: prefix + "/connectors/blocks", role: "admin"}, nil) // migrates: the file already exists
	os.Chmod(b.settings, 0o500)
	defer os.Chmod(b.settings, 0o750)
	w := b.ask(req{method: "PUT", rpath: prefix + "/connectors/tplink/block", role: "admin", body: map[string]any{"fields": map[string]any{"tplink.url": "http://192.0.2.7"}, "secrets": map[string]any{"TPLINK_PASSWORD": "c"}}})
	if w.Code/100 == 2 || len(b.re.secrets) != 0 {
		t.Fatal(w.Code, b.re.secrets)
	}
}

// Audit 0.3 N3: /settings/connectors gave the viewer the connector's error as is (addresses, users); like /settings/sources, only the
// admin sees it whole.
func TestConnectorsCapsErrorToViewer(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "bambu", State: "incomplete", Missing: []string{}, Error: "dial tcp 192.0.2.8:8883: usuario-raro rechazado"}}
	if s := b.ask(req{method: "GET", rpath: prefix + "/settings/connectors", role: "admin"}).Body.String(); !strings.Contains(s, "192.0.2.8") {
		t.Fatalf("the admin sees it: %.300s", s)
	}
	w := b.ask(req{method: "GET", rpath: prefix + "/settings/connectors", role: "viewer"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.8") || strings.Contains(w.Body.String(), "usuario-raro") {
		t.Fatalf("%d %.2000s", w.Code, w.Body)
	}
}

// Verification 0.4 (VK3, VK8): a switch row's secrets follow the row. Removing the block or the row deletes them; the same key with
// another host doesn't use them; untouched rows keep theirs on save and on Test.
func TestItemSecretsFollowTheirRow(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	dev := func(rows ...[2]string) map[string]any {
		l := []any{}
		for _, r := range rows {
			l = append(l, map[string]any{"key": r[0], "host": r[1]})
		}
		return map[string]any{"snmp.devices": l}
	}
	v3 := func(k string) map[string]any {
		return map[string]any{"SNMP_" + k + "_USER": "u", "SNMP_" + k + "_AUTH": "authentication", "SNMP_" + k + "_PRIV": "privacidad"}
	}
	both := v3("A")
	maps.Copy(both, v3("B"))
	put := func(fields map[string]any, sec map[string]any) map[string]*string {
		t.Helper()
		b.re.secrets = nil
		b.good(req{method: "PUT", rpath: prefix + "/connectors/snmp/block", role: "admin", body: map[string]any{"fields": fields, "secrets": sec}}, nil)
		if len(b.re.secrets) == 0 {
			return nil
		}
		return b.re.secrets[0]
	}
	put(dev([2]string{"a", "192.0.2.1"}, [2]string{"b", "192.0.2.2"}), both)
	// b gone, a untouched: b's go, a's stay
	if s := put(dev([2]string{"a", "192.0.2.1"}), map[string]any{}); s == nil || s["SNMP_B_USER"] != nil || len(s) != 4 || slices.ContainsFunc(slices.Collect(maps.Keys(s)), func(n string) bool { return strings.HasPrefix(n, "SNMP_A_") }) {
		t.Fatal(s)
	}
	// a now elsewhere, its secrets not typed: they go
	if s := put(dev([2]string{"a", "192.0.2.9"}), map[string]any{}); s == nil || s["SNMP_A_USER"] != nil {
		t.Fatal(s)
	}
	put(dev([2]string{"a", "192.0.2.9"}, [2]string{"b", "192.0.2.2"}), both)
	// Test: b untouched lends its saved ones; c new must bring its own
	b.re.connectorTest = collector.Test{OK: true, Read: []collector.Read{}}
	if w := b.ask(req{method: "POST", rpath: prefix + "/connectors/snmp/test", role: "admin", body: map[string]any{"fields": dev([2]string{"a", "192.0.2.9"}, [2]string{"b", "192.0.2.2"}, [2]string{"c", "192.0.2.3"})}}); w.Code != 400 || !strings.Contains(w.Body.String(), "SNMP_C_USER") {
		t.Fatal(w.Code, w.Body)
	}
	b.re.tested = nil
	b.good(req{method: "POST", rpath: prefix + "/connectors/snmp/test", role: "admin", body: map[string]any{"fields": dev([2]string{"a", "192.0.2.9"}, [2]string{"b", "192.0.2.7"}), "secrets": v3("B")}}, nil)
	sent, _ := b.re.tested[0]["secrets"].(map[string]*string)
	if _, nulled := sent["SNMP_A_USER"]; nulled || sent["SNMP_B_USER"] == nil {
		t.Fatal("a untouched keeps its saved ones; b changed brings its own", sent)
	}
	// removing the block deletes every row's
	b.re.secrets = nil
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/connectors/snmp/block", role: "admin"}); w.Code != 204 || len(b.re.secrets) != 1 || len(b.re.secrets[0]) != 8 || b.re.secrets[0]["SNMP_A_USER"] != nil {
		t.Fatal(w.Code, b.re.secrets)
	}
}

// Verification 0.4 (VK4, VC5, VK5, VK6): a key another connector's list already has is refused at save; the form gets the reserved
// keys from the API; removing a router connector drops its last reading from /network/controllers.
func TestKeysAcrossConnectorsAndRemoval(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	b.good(req{method: "PUT", rpath: prefix + "/connectors/cisco-ios/block", role: "admin", body: map[string]any{"fields": map[string]any{"switch.host": "192.0.2.1",
		"switches": []any{map[string]any{"key": "garage", "host": "192.0.2.3"}}}}}, nil)
	w := b.ask(req{method: "PUT", rpath: prefix + "/connectors/snmp/block", role: "admin", body: map[string]any{"fields": map[string]any{"snmp.devices": []any{map[string]any{"key": "garage", "host": "192.0.2.4"}}}}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "error.connector.key_used") {
		t.Fatal(w.Code, w.Body)
	}
	var types []struct {
		Id     string
		Fields []struct {
			Items *struct {
				Fields []struct {
					Name     string
					Reserved []string
				}
			}
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/connectors/types", role: "admin"}, &types)
	for _, x := range types {
		if x.Id == "snmp" && !slices.Equal(x.Fields[0].Items.Fields[0].Reserved, connector.ReservedKeys()) {
			t.Fatalf("%+v", x.Fields[0].Items.Fields[0])
		}
	}
	d := reading.NewNetworkData()
	j, _ := json.Marshal(d)
	b.good(req{method: "PUT", rpath: prefix + "/connectors/openwrt/block", role: "admin", body: map[string]any{"fields": map[string]any{"openwrt.url": "http://192.0.2.1"}, "secrets": map[string]any{"OPENWRT_USER": "u", "OPENWRT_PASSWORD": "p"}}}, nil)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "openwrt", When: b.now(), EveryS: 60, Data: j}); err != nil {
		t.Fatal(err)
	}
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/connectors/openwrt/block", role: "admin"}); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if _, there := b.v.Snapshot().Controllers["openwrt"]; there {
		t.Fatal("a removed connector's last reading is still shown")
	}
}
