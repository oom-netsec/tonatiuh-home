package connector

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
)

func TestFieldsOfReadingWithoutOfInstallation(t *testing.T) {
	f, _ := From("cisco-ios")
	if got := f.Fields(); !slices.Equal(got, []Field{{"switch.host", "ip", false}, {"switch.port", "port", true}, {"switches", "list", true}}) {
		t.Fatal(got)
	}
	if got := f.ReadingSecrets(); !slices.Equal(got, []Secret{{"SW_USER", false}, {"SW_AUTH", false}, {"SW_PRIV", false}}) {
		t.Fatal(got)
	}
	for _, id := range []string{"tapo", "syslog", "discovery", "host"} { // go2rtc, syslog.listen and the paths are set by the installer
		f, _ := From(id)
		for _, c := range f.Fields() {
			if c.Type == "path" || c.Name == "go2rtc" || c.Name == "syslog.listen" {
				t.Errorf("%s: %+v", id, c)
			}
		}
	}
	var factory, internet []string
	for _, f := range List() {
		if f.FactoryDefault() {
			factory = append(factory, f.ID)
		}
		if f.InternetToExits() {
			internet = append(internet, f.ID)
		}
	}
	if !slices.Equal(factory, []string{"probes", "internet", "speedtest", "host", "discovery"}) || !slices.Equal(internet, []string{"internet", "speedtest"}) {
		t.Fatal(factory, internet)
	}
}

func keyName(err error) string {
	var f *fault.Failed
	if !errors.As(err, &f) || f.Text == nil {
		return "?"
	}
	c, _ := f.Text.Data["field"].(string)
	return f.Text.Key + ":" + c
}

func TestValidateByType(t *testing.T) {
	ios, _ := From("cisco-ios")
	good := map[string]any{"switch.host": "192.0.2.1", "switch.port": float64(1161), "switches": []any{map[string]any{"key": "patio", "host": "192.0.2.3"}}}
	if err := ios.Validate(good, map[string]*string{"SW_USER": new("u"), "SW_AUTH": nil, "SW_PATIO_PRIV": new("p")}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		f       string
		fields  map[string]any
		secrets map[string]*string
		want    string
	}{
		{f: "cisco-ios", fields: map[string]any{"switch.host": "nadie"}, secrets: nil, want: "error.connector.field:switch.host"},
		{f: "cisco-ios", fields: map[string]any{"switch.host": "2001:db8::1"}, secrets: nil, want: "error.connector.field:switch.host"},
		{f: "cisco-ios", fields: map[string]any{"switch.port": float64(70000)}, secrets: nil, want: "error.connector.field:switch.port"},
		{f: "cisco-ios", fields: map[string]any{"switch.port": 1.5}, secrets: nil, want: "error.connector.field:switch.port"},
		{f: "cisco-ios", fields: map[string]any{"switches": []any{map[string]any{"key": "a", "host": "x"}}}, secrets: nil, want: "error.connector.field:switches"},
		{f: "cisco-ios", fields: map[string]any{"go2rtc": "unix:/x"}, secrets: nil, want: "error.connector.too_many:go2rtc"},
		{f: "cisco-ios", fields: nil, secrets: map[string]*string{"EWC_USER": new("u")}, want: "error.connector.too_many:EWC_USER"},
		{f: "cisco-ewc", fields: map[string]any{"ewc.url": "https://u:p@192.0.2.2/"}, secrets: nil, want: "error.connector.field:ewc.url"},
		{f: "cisco-ewc", fields: map[string]any{"ewc.url": "ftp://192.0.2.2/"}, secrets: nil, want: "error.connector.field:ewc.url"},
		{f: "cisco-ewc", fields: map[string]any{"ewc.fingerprint": "abc"}, secrets: nil, want: "error.connector.field:ewc.fingerprint"},
		{f: "pc", fields: map[string]any{"computer.broker": "192.0.2.5"}, secrets: nil, want: "error.connector.field:computer.broker"},
		{f: "pc", fields: map[string]any{"computer.mac": "nada"}, secrets: nil, want: "error.connector.field:computer.mac"},
		{f: "pc", fields: map[string]any{"computer.fields": map[string]any{"cpu": 3}}, secrets: nil, want: "error.connector.field:computer.fields"},
		{f: "probes", fields: map[string]any{"probes": "yes"}, secrets: nil, want: "error.connector.field:probes"},
		{f: "syslog", fields: map[string]any{"syslog.listen": ":514"}, secrets: nil, want: "error.connector.too_many:syslog.listen"},
	}
	for _, c := range cases {
		f, _ := From(c.f)
		if got := keyName(f.Validate(c.fields, c.secrets)); got != c.want {
			t.Errorf("%s %v %v: %s, want %s", c.f, c.fields, c.secrets, got, c.want)
		}
	}
	ok := map[string]map[string]any{
		"cisco-ewc": {"ewc.url": "https://192.0.2.2/restconf/data/", "ewc.fingerprint": strings.Repeat("aB", 32)},
		"pc":        {"computer.broker": "192.0.2.5:8883", "computer.mac": "00:00:5E:00:53:01", "computer.topic": "pc/state", "computer.fields": map[string]any{"cpu": "c"}},
		"tplink":    {"tplink.url": "http://192.0.2.7", "tplink.port": "Gi1/0/5"},
		"probes":    {"probes": false},
		"tapo":      {"cameraSources": map[string]any{"cam": "rtsp://192.0.2.8:8554/cam"}},
	}
	for id, c := range ok {
		f, _ := From(id)
		if err := f.Validate(c, nil); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestBlocksOverConfiguration(t *testing.T) {
	base := map[string]any{"socket": "/run/r.sock", "go2rtc": "unix:/v.sock", "modem": "192.0.2.254", "upnp": map[string]any{},
		"switch": map[string]any{"host": "192.0.2.1"}, "probes": false, "syslog": map[string]any{"listen": ":514", "folder": "/s", "maxMb": float64(9)}}
	h := Legacy(base)
	if len(h["cisco-ios"]) != 1 || h["cisco-ios"]["switch.host"] != "192.0.2.1" || h["probes"]["probes"] != false || h["upnp"] == nil || h["upnp"]["modem"] != "192.0.2.254" {
		t.Fatal(h)
	}
	if _, there := h["syslog"]; there {
		t.Fatal("syslog has no reading fields: it belongs to the installation", h)
	}
	// Not migrated, collector.json rules; migrated, its reading fields don't count and each connector is built with its block on top.
	ios, _ := From("cisco-ios")
	upnp, _ := From("upnp")
	if m := ios.Mix(base, nil, false); m["switch"] == nil {
		t.Fatal(m)
	}
	m := upnp.Mix(base, map[string]any{"upnp.description": "http://192.0.2.254/d.xml"}, true)
	if m["switch"] != nil || m["modem"] != nil || m["probes"] != nil || m["socket"] != "/run/r.sock" || m["go2rtc"] != "unix:/v.sock" {
		t.Fatal(m)
	}
	if m["upnp"].(map[string]any)["description"] != "http://192.0.2.254/d.xml" || m["syslog"].(map[string]any)["maxMb"] != float64(9) {
		t.Fatal(m)
	}
	if m := upnp.Mix(base, map[string]any{"modem": "192.0.2.253"}, true); m["upnp"] == nil || m["modem"] != "192.0.2.253" {
		t.Fatal("a block with upnp fields turns it on even without upnp.*", m)
	}
	if base["switch"] == nil || base["modem"] != "192.0.2.254" {
		t.Fatal("doesn't touch the base", base)
	}
}

func TestFileOfBlocks(t *testing.T) {
	r := filepath.Join(t.TempDir(), BlocksFile)
	if b, there, err := ReadBlocks(r); err != nil || there || len(b) != 0 {
		t.Fatal(b, there, err)
	}
	c := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := WriteBlocks(r, map[string]Block{"tplink": {Fields: map[string]any{"tplink.url": "http://192.0.2.7"}, Changed: c, Who: "ana"}}); err != nil {
		t.Fatal(err)
	}
	if i, _ := os.Stat(r); i.Mode().Perm() != 0o640 {
		t.Fatal(i.Mode())
	}
	b, there, err := ReadBlocks(r)
	if err != nil || !there || !b["tplink"].Changed.Equal(c) || b["tplink"].Fields["tplink.url"] != "http://192.0.2.7" {
		t.Fatal(b, there, err)
	}
}

func TestEveryFieldAndSecretHasLabel(t *testing.T) {
	for _, f := range List() {
		for _, c := range f.Fields() {
			if Label(FieldKey(c.Name)) == "" {
				t.Errorf("%s: %s without a label", f.ID, c.Name)
			}
		}
		for _, s := range f.ReadingSecrets() {
			if Label(SecretKey(s.Name)) == "" {
				t.Errorf("%s: %s without a label", f.ID, s.Name)
			}
		}
	}
	if Label("connector.secret.sw_auth") != "SNMPv3 authentication key" { // labels.yaml: the canonical (English) labels
		t.Fatal(Label("connector.secret.sw_auth"))
	}
}

// Audit 0.2: texts carry no control characters (a line break in a field) and maps have a limit.
func TestTextsWithoutControlAndMapsWithLimit(t *testing.T) {
	pc, _ := From("pc")
	for _, v := range []string{"pc\nestado", "pc\x00", "pc\x7f"} {
		if keyName(pc.Validate(map[string]any{"computer.topic": v}, nil)) != "error.connector.field:computer.topic" {
			t.Errorf("%q", v)
		}
	}
	m := map[string]any{}
	for i := range 64 {
		m[fmt.Sprint("k", i)] = "v"
	}
	if err := pc.Validate(map[string]any{"computer.fields": m}, nil); err != nil {
		t.Fatal("64 yes:", err)
	}
	m["k64"] = "v"
	if keyName(pc.Validate(map[string]any{"computer.fields": m}, nil)) != "error.connector.field:computer.fields" {
		t.Fatal("65 no")
	}
}
