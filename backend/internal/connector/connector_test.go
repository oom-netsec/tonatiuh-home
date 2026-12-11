package connector

import (
	"slices"
	"strings"
	"testing"
	"tonatiuh/backend/internal/reading"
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
	if !ok || !slices.Equal(f.Sources, []string{"sw-<key>"}) { // one per device (audit 0.4, C21)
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

// Audit 0.4 (K1): every list field declares its items, so a form can ask for each element's fields and secrets; the validator and
// the secrets accepted are the ones declared.
func TestItemsDeclareEveryListField(t *testing.T) {
	for _, f := range List() {
		for _, c := range f.Fields() {
			it, there := f.Items[c.Name]
			if (c.Type == "list") != there {
				t.Errorf("%s.%s: list %v, items %v", f.ID, c.Name, c.Type == "list", there)
			}
			if !there {
				continue
			}
			names := map[string]ItemField{}
			for _, x := range it.Fields {
				names[x.Name] = x
				if !slices.Contains([]string{"key", "ip", "port", "choice"}, x.Type) || x.Type == "choice" && (len(x.Choices) == 0 || x.Default != "" && !slices.Contains(x.Choices, x.Default)) {
					t.Errorf("%s.%s.%s: %+v", f.ID, c.Name, x.Name, x)
				}
				if Label(ItemFieldKey(c.Name, x.Name)) == "" {
					t.Errorf("%s: no label", ItemFieldKey(c.Name, x.Name))
				}
			}
			if names["key"].Type != "key" || names["key"].Optional {
				t.Errorf("%s.%s: every element has a required key", f.ID, c.Name)
			}
			for _, s := range it.Secrets {
				if strings.Count(s.Name, "{KEY}") != 1 || !f.SecretHas(SecretName(s.Name, "core-2")) || Label(ItemSecretKey(s.Name)) == "" {
					t.Errorf("%s: %s", f.ID, s.Name)
				}
				for k, v := range s.When {
					if !slices.Contains(names[k].Choices, v) {
						t.Errorf("%s: when %s=%s is not a choice", s.Name, k, v)
					}
				}
			}
		}
		for n := range f.Items {
			if !slices.ContainsFunc(f.Fields(), func(c Field) bool { return c.Name == n }) {
				t.Errorf("%s: items for %s, which is not a field", f.ID, n)
			}
		}
	}
	s, _ := From("snmp")
	if SecretName("SNMP_{KEY}_USER", "core-2") != "SNMP_CORE_2_USER" || ItemSecretKey("SNMP_{KEY}_USER") != "connector.secret.snmp_user" || ItemFieldKey("snmp.devices", "host") != "connector.field.snmp_devices.host" {
		t.Fatal("names")
	}
	dev := map[string]any{"snmp": map[string]any{"devices": []any{map[string]any{"key": "core-2", "host": "192.0.2.30"}}}}
	if m := s.Missing(dev, nil); len(m) != 0 { // a device without its secrets is left out on its own, the others read (collector)
		t.Fatal(m)
	}
}

// Audit 0.4: a fingerprint with colons is valid (C13), and a changed fingerprint is another destination, so the saved secrets are
// not reused for it (C15).
func TestFingerprintFormsAndDestination(t *testing.T) {
	o, _ := From("openwrt")
	fp := strings.Repeat("ab", 32)
	colons := strings.TrimSuffix(strings.Repeat("AB:", 32), ":")
	for _, v := range []string{fp, colons} {
		if err := o.Validate(map[string]any{"openwrt.url": "https://192.0.2.1", "openwrt.fingerprint": v}, nil); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	a := map[string]any{"openwrt.url": "https://192.0.2.1", "openwrt.fingerprint": fp}
	if !o.SameDestination(a, map[string]any{"openwrt.url": "https://192.0.2.1", "openwrt.fingerprint": colons}) {
		t.Error("the same fingerprint written with colons")
	}
	if o.SameDestination(a, map[string]any{"openwrt.url": "https://192.0.2.1", "openwrt.fingerprint": strings.Repeat("cd", 32)}) {
		t.Error("another certificate is another destination")
	}
}

// Verification 0.4 (VK3, VK8): a row's secrets follow the row. A row gone, or the same key with another destination (host, port,
// version), leaves its secrets stale; untouched rows keep theirs, whatever happens to the others.
func TestStaleItemSecrets(t *testing.T) {
	s, _ := From("snmp")
	row := func(k, host string, extra ...any) map[string]any {
		m := map[string]any{"key": k, "host": host}
		for i := 0; i+1 < len(extra); i += 2 {
			m[extra[i].(string)] = extra[i+1]
		}
		return m
	}
	block := func(rows ...map[string]any) map[string]any {
		l := []any{}
		for _, r := range rows {
			l = append(l, r)
		}
		return map[string]any{"snmp.devices": l}
	}
	old := block(row("a", "192.0.2.1"), row("b", "192.0.2.2"), row("c", "192.0.2.3"), row("d", "192.0.2.4"))
	now := block(row("a", "192.0.2.1", "privacy", "des"), row("b", "192.0.2.9"), row("d", "192.0.2.4", "version", "v2c"), row("e", "192.0.2.5"))
	got := s.StaleItemSecrets(old, now)
	want := []string{"SNMP_B_AUTH", "SNMP_B_COMMUNITY", "SNMP_B_PRIV", "SNMP_B_USER", "SNMP_C_AUTH", "SNMP_C_COMMUNITY", "SNMP_C_PRIV", "SNMP_C_USER",
		"SNMP_D_AUTH", "SNMP_D_COMMUNITY", "SNMP_D_PRIV", "SNMP_D_USER"} // a: privacy is not a destination; e: new, nothing saved
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if all := s.StaleItemSecrets(old, nil); len(all) != 16 {
		t.Fatal("removing the block leaves every row's secrets stale", all)
	}
	if n := s.NeededItemSecrets(old, now); !slices.Equal(n, []string{"SNMP_B_AUTH", "SNMP_B_PRIV", "SNMP_B_USER", "SNMP_D_COMMUNITY", "SNMP_E_AUTH", "SNMP_E_PRIV", "SNMP_E_USER"}) {
		t.Fatal(n)
	}
	if !s.SameDestination(old, now) {
		t.Error("lists are judged row by row, not as a whole")
	}
}

// Verification 0.4 (VK4, VK5): one reserved-key list, the contract's, the same the core uses; a list's keys are unique; a required
// list is not empty.
func TestReservedKeysAndListRules(t *testing.T) {
	if !slices.Equal(ReservedKeys(), reading.ReservedKeys()) || !slices.Contains(ReservedKeys(), "ewc") {
		t.Fatal(ReservedKeys(), reading.ReservedKeys())
	}
	s, _ := From("snmp")
	two := []any{map[string]any{"key": "a", "host": "192.0.2.1"}, map[string]any{"key": "a", "host": "192.0.2.2"}}
	if s.Validate(map[string]any{"snmp.devices": two}, nil) == nil {
		t.Error("a repeated key")
	}
	if s.Validate(map[string]any{"snmp.devices": []any{}}, nil) == nil {
		t.Error("a required list left empty")
	}
	c, _ := From("cisco-ios")
	if err := c.Validate(map[string]any{"switch.host": "192.0.2.1", "switches": []any{}}, nil); err != nil {
		t.Error("an optional list may be empty", err)
	}
}
