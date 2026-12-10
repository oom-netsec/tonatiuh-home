package connector

import (
	"slices"
	"testing"
)

func TestListIsOfContractInItsOrder(t *testing.T) {
	l := List()
	var ids []string
	for _, f := range l {
		ids = append(ids, f.ID)
		if len(f.Sources) == 0 || f.Limit.ReadingKb <= 0 || f.Limit.MinS <= 0 || len(f.NotKnows) == 0 || f.Version == "" {
			t.Errorf("%s incomplete: %+v", f.ID, f)
		}
	}
	if want := []string{"cisco-ios", "cisco-ewc", "tapo", "dahua", "onvif", "rtsp", "bambu", "ipp", "pc", "agent", "upnp", "tplink", "snmp", "openwrt", "mikrotik", "opnsense", "unifi", "omada", "tr064", "netgear", "probes", "internet", "speedtest", "host", "discovery", "syslog"}; !slices.Equal(ids, want) {
		t.Fatal(ids)
	}
	if f, _ := From("cisco-ewc"); !slices.Equal(f.Writes, []string{"blocks"}) || !slices.Equal(f.Discovers, []string{"macs"}) || !slices.Equal(f.Secrets["executor"], []string{"ewc_ed25519", "ewc_user", "ewc_host", "ewc_untouchables.json"}) {
		t.Fatalf("%+v", f)
	}
	if _, ok := From("other"); ok {
		t.Fatal("does not exist")
	}
}

func TestMissingRequiredNamesThatNotIs(t *testing.T) {
	f, _ := From("cisco-ios")
	cfg := map[string]any{"switch": map[string]any{"host": "", "port": nil}}
	if got := f.Missing(cfg, map[string]bool{"SW_USER": true}); !slices.Equal(got, []string{"switch.host", "SW_AUTH", "SW_PRIV"}) {
		t.Fatal(got) // switch.port is optional; the write ones are not for reading
	}
	cfg = map[string]any{"switch": map[string]any{"host": "192.0.2.1"}}
	if got := f.Missing(cfg, map[string]bool{"SW_USER": true, "SW_AUTH": true, "SW_PRIV": true}); len(got) != 0 {
		t.Fatal(got)
	}
	s, _ := From("probes")
	if got := s.Missing(map[string]any{}, nil); len(got) != 0 {
		t.Fatal("factory default: runs without a block", got)
	}
	if got := s.Missing(map[string]any{"probes": true}, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestEverySourceOfWho(t *testing.T) {
	if got := FromSource("cameras"); !slices.Equal(got, []string{"tapo", "dahua", "onvif", "rtsp", "discovery"}) {
		t.Fatal(got)
	}
	if got := FromSource("neighbors"); !slices.Equal(got, []string{"cisco-ewc"}) {
		t.Fatal(got)
	}
}

// What is required to read is what the connector needs to be built; without it, it stays incomplete. The rest is optional (the module runs and,
// if something is missing, it fails when reading). The factory-default ones (probes, internet, host, discovery) require nothing.
func TestRequiredIsThatCodeRequired(t *testing.T) {
	want := map[string][]string{
		"cisco-ios": {"switch.host", "SW_USER", "SW_AUTH", "SW_PRIV"}, // snmp.New
		"cisco-ewc": {"ewc.url", "ewc.fingerprint"},                   // cisco.NewEWC; the user and password were not checked
		"tapo":      {"go2rtc"},                                       // «cameraSources needs go2rtc»
		"dahua":     {"go2rtc"},
		"onvif":     {"go2rtc"},
		"rtsp":      {"go2rtc"},
		"bambu":     {"bambu.server", "BAMBU_UID", "BAMBU_SERIAL", "BAMBU_TOKEN"}, // bambu.NewAccount
		"tplink":    {"tplink.url", "TPLINK_PASSWORD"},                            // Without them it doesn't log in; the user is «admin» if missing
		"snmp":      {"snmp.devices"},
		"openwrt":   {"openwrt.url", "OPENWRT_USER", "OPENWRT_PASSWORD"}, // openwrt.New takes them; the fingerprint only for https
		"mikrotik":  {"mikrotik.url", "MIKROTIK_USER", "MIKROTIK_PASSWORD"},
		"netgear":   {"netgear.url", "NETGEAR_PASSWORD"},
		"tr064":     {"tr064.url", "TR064_PASSWORD"},
		"omada":     {"omada.url", "omada.id", "OMADA_CLIENT_ID", "OMADA_CLIENT_SECRET"},
		"unifi":     {"unifi.url", "UNIFI_USER", "UNIFI_PASSWORD"},
		"opnsense":  {"opnsense.url", "OPNSENSE_KEY", "OPNSENSE_SECRET"}, // each device's secrets are said by its own source (as cisco-ios's other switches)
	}
	for _, f := range List() {
		if got := f.Required(); !slices.Equal(got, want[f.ID]) {
			t.Errorf("%s: %v, want %v", f.ID, got, want[f.ID])
		}
	}
}

// snmp: devices [{key, host, port?, version?}] (v3 if missing), at most 8; secrets per device, never another connector's.
func TestSNMPBlock(t *testing.T) {
	f, ok := From("snmp")
	if !ok || !slices.Equal(f.Sources, []string{"snmp"}) {
		t.Fatal(f)
	}
	dev := func(m map[string]any) map[string]any { return map[string]any{"snmp.devices": []any{m}} }
	for _, good := range []map[string]any{dev(map[string]any{"key": "garage", "host": "192.0.2.30"}), dev(map[string]any{"key": "garage", "host": "192.0.2.30", "port": float64(1161), "version": "v2c"}),
		dev(map[string]any{"key": "garage", "host": "192.0.2.30", "version": "v3"}), dev(map[string]any{"key": "garage", "host": "192.0.2.30", "privacy": "des"}),
		dev(map[string]any{"key": "garage", "host": "192.0.2.30", "version": "v3", "privacy": "aes"})} {
		if err := f.Validate(good, nil); err != nil {
			t.Errorf("%v: %v", good, err)
		}
	}
	for _, bad := range []map[string]any{dev(map[string]any{"key": "garage", "host": "192.0.2.30", "version": "v1"}),
		dev(map[string]any{"key": "garage", "host": "192.0.2.30", "privacy": "3des"}), dev(map[string]any{"key": "garage", "host": "192.0.2.30", "version": "v2c", "privacy": "des"}), dev(map[string]any{"key": "garage", "host": "192.0.2.30", "community": "x"}),
		dev(map[string]any{"key": "Garage!", "host": "192.0.2.30"}), dev(map[string]any{"host": "192.0.2.30"})} {
		if err := f.Validate(bad, nil); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	c, _ := From("cisco-ios")
	if err := c.Validate(map[string]any{"switches": []any{map[string]any{"key": "a", "host": "192.0.2.3", "version": "v3"}}}, nil); err == nil {
		t.Error("version is only snmp's")
	}
	for n, own := range map[string]bool{"SNMP_GARAGE_USER": true, "SNMP_GARAGE_AUTH": true, "SNMP_GARAGE_PRIV": true, "SNMP_GARAGE_COMMUNITY": true, "SW_GARAGE_USER": false, "SNMP_X_TOKEN": false} {
		if f.SecretHas(n) != own {
			t.Errorf("%s: %v", n, !own)
		}
	}
	if c.SecretHas("SNMP_GARAGE_USER") {
		t.Error("not cisco-ios's")
	}
}
