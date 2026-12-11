package devices

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/texts/catalog"
)

// The contract test of contract/devices.yaml: its shape is the Device type (unknown fields are an error), and these are its rules.
func TestCatalogFollowsTheContract(t *testing.T) {
	src, err := os.ReadFile("../../../contract/devices.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(src, raw) {
		t.Fatal("devices.yaml is out of date: run backend/generate.sh")
	}
	var strict struct {
		Version  string            `yaml:"version"`
		Rules    []string          `yaml:"rules"`
		Levels   []string          `yaml:"levels"`
		Upcoming []string          `yaml:"upcoming"`
		Devices  map[string]Device `yaml:"devices"`
	}
	d := yaml.NewDecoder(bytes.NewReader(src))
	d.KnownFields(true)
	if err := d.Decode(&strict); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(strict.Levels, Levels) || !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(strict.Version) || len(strict.Rules) == 0 {
		t.Fatalf("%v %q", strict.Levels, strict.Version)
	}
	compiled := map[string]bool{}
	for _, c := range connector.List() {
		compiled[c.ID] = true
	}
	for _, u := range Upcoming() {
		if compiled[u] {
			t.Errorf("%s is compiled in: take it out of upcoming", u)
		}
	}
	var cy struct {
		Upcoming yaml.Node `yaml:"upcoming"`
	}
	if b, err := os.ReadFile("../../../contract/connectors.yaml"); err != nil || yaml.Unmarshal(b, &cy) != nil {
		t.Fatal(err)
	}
	var designed []string
	for i := 0; i < len(cy.Upcoming.Content); i += 2 {
		designed = append(designed, cy.Upcoming.Content[i].Value)
	}
	if !slices.Equal(designed, Upcoming()) {
		t.Fatalf("connectors.yaml upcoming %v, devices.yaml %v", designed, Upcoming())
	}
	es := map[string]struct {
		Text any `yaml:"text"`
	}{}
	if b, err := os.ReadFile("../../../contract/texts/es.yaml"); err != nil || yaml.Unmarshal(b, &es) != nil { // a plural text is {one, other}
		t.Fatal(err)
	}
	cat, keys, brands := catalog.Read(), map[string]bool{}, map[string]bool{}
	id, guide := regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`), regexp.MustCompile(`^docs/devices/[a-z0-9-]+\.md#[a-z0-9-]+$`)
	for _, x := range List() {
		brands[x.Brand] = true
		if !id.MatchString(x.ID) || x.Brand == "" || x.Family == "" || len(x.Models) == 0 || !guide.MatchString(x.Guide) || len(x.Sees) == 0 || len(x.Misses) == 0 || len(x.Steps) == 0 {
			t.Errorf("%s incomplete: %+v", x.ID, x)
		}
		for _, m := range x.Models {
			if _, err := path.Match(strings.ToLower(m), ""); err != nil || strings.TrimSpace(m) != m || m == "" {
				t.Errorf("%s: model pattern %q", x.ID, m)
			}
		}
		if !compiled[x.Connector] && !slices.Contains(Upcoming(), x.Connector) {
			t.Errorf("%s: connector %q is neither compiled in nor upcoming", x.ID, x.Connector)
		}
		if v := x.Verified; v != nil {
			// never more than was tested: an upcoming connector has not been tested yet, and every claim says on what and with which Tonatiuh
			if !slices.Contains(Levels, v.Level) || v.TestedOn == "" || !regexp.MustCompile(`^\d+\.\d+(\.\d+)?$`).MatchString(v.Tonatiuh) || !compiled[x.Connector] {
				t.Errorf("%s: verified %+v", x.ID, *v)
			}
		}
		k := "device." + x.ID + ".family" // the family is shown too: Spanish screens need its translation
		keys[k] = true
		if e, there := cat[k]; !there || e.Text != x.Family || es[k].Text == nil || es[k].Text == "" {
			t.Errorf("%s: en.yaml must say %q and es.yaml its translation", k, x.Family)
		}
		for part, l := range map[string][]string{"sees": x.Sees, "misses": x.Misses, "steps": x.Steps} {
			for i, en := range l {
				k := fmt.Sprintf("device.%s.%s.%d", x.ID, part, i)
				keys[k] = true
				if e, there := cat[k]; !there || e.Text != en || len(e.Data) != 0 || es[k].Text == nil || es[k].Text == "" {
					t.Errorf("%s: en.yaml must say %q and es.yaml its translation", k, en)
				}
			}
		}
	}
	keys["device.brand.any"] = true // «any» as a brand, translated
	if e, there := cat["device.brand.any"]; !there || es["device.brand.any"].Text == nil || e.Text == "" {
		t.Error("device.brand.any")
	}
	for k := range cat {
		if strings.HasPrefix(k, "device.") && !keys[k] {
			t.Errorf("%s: no device says it", k)
		}
	}
	// every brand the 0.4 design names, and something for whatever is not listed
	for _, b := range []string{"Cisco", "TP-Link", "Netgear", "MikroTik", "Ubiquiti", "OpenWrt", "GL.iNet", "OPNsense", "AVM", "Dahua", "Hikvision", "Bambu Lab", "D-Link", "Zyxel", "HPE Aruba", "any"} {
		if !brands[b] {
			t.Errorf("brand %s missing", b)
		}
	}
	if hasAddress(src) {
		t.Fatal("no addresses in the catalog")
	}
}

// The design's lab findings are said where they apply.
func TestLabFindingsAreLimitations(t *testing.T) {
	says := func(id, part string) {
		t.Helper()
		x, ok := From(id)
		if !ok || !slices.ContainsFunc(x.Misses, func(m string) bool { return strings.Contains(m, part) }) {
			t.Errorf("%s does not say %q: %v", id, part, x.Misses)
		}
	}
	says("opnsense", "Dnsmasq")
	says("tplink_omada", "statics")
	for _, id := range []string{"openwrt", "mikrotik"} {
		says(id, "radios")
	}
	for _, id := range []string{"ubiquiti_unifi", "tplink_omada"} { // audit 0.4 (D11): a controller's limit is that nothing was adopted
		says(id, "Nothing was adopted in the lab")
	}
}

// Audit 0.4 (K3, K6): within a brand, families do not overlap and a catch-all «*» comes after them, so the first match is the
// model's own family; Cisco's and Tapo's model numbers do not collide either.
func TestFirstMatchIsTheModelsFamily(t *testing.T) {
	first := func(brand, model string) string {
		for _, d := range List() {
			if (brand == "" && !slices.Contains(d.Models, "*") || d.Brand == brand) && d.Matches(model) { // no brand picked: catch-alls aside
				return d.ID
			}
		}
		return ""
	}
	var v struct { // contract/device-models.yaml: the same cases the web app's finder is checked against (verification 0.4, VK1, VK2)
		Cases []struct{ Brand, Model, First string }
	}
	d, err := os.ReadFile("../../../contract/device-models.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(d, &v); err != nil || len(v.Cases) < 20 {
		t.Fatal(len(v.Cases), err)
	}
	for _, c := range v.Cases {
		if got := first(c.Brand, c.Model); got != c.First {
			t.Errorf("%s %s: %s, want %s", c.Brand, c.Model, got, c.First)
		}
		if _, there := From(c.First); !there {
			t.Errorf("%s: no such entry", c.First)
		}
	}
	seen := map[string]bool{} // brands that already had their catch-all
	for _, d := range List() {
		if d.Brand == "any" {
			continue
		}
		if seen[d.Brand] {
			t.Errorf("%s comes after %s's catch-all", d.ID, d.Brand)
		}
		if slices.Contains(d.Models, "*") {
			seen[d.Brand] = true
			continue
		}
		for _, p := range d.Models { // a sample of each pattern matches only its own family within the brand
			sample := strings.NewReplacer("*", "x1", "?", "1", "[1-5]", "2", "[0-9]", "0", "[A-Z]", "W").Replace(p)
			for _, o := range List() {
				if o.ID != d.ID && o.Brand == d.Brand && !slices.Contains(o.Models, "*") && o.Matches(sample) {
					t.Errorf("%s (%s) also matches %s", sample, d.ID, o.ID)
				}
			}
		}
	}
}

func TestMatches(t *testing.T) {
	x, _ := From("tplink_easy_smart")
	if !x.Matches("tl-sg108e") || x.Matches("TL-SG3428") {
		t.Fatal(x.Models)
	}
	if o, _ := From("anything_else"); o.Connector != "discovery" || !o.Matches("whatever") {
		t.Fatal(o)
	}
}

var (
	address = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b|([0-9a-fA-F]{2}:){5}`)
	// a version right after the name of the product it was tested on («Omada Network Application 6.3.0.112» looks like an address)
	productVersion = regexp.MustCompile(`\b(OpenWrt|RouterOS|OPNsense|UniFi Network|Omada Network Application|Tonatiuh) \d+(\.\d+){1,3}\b`)
)

// hasAddress: an IP or a MAC anywhere in the catalog, a testedOn included; only a product's version is let through.
func hasAddress(src []byte) bool { return address.Match(productVersion.ReplaceAll(src, []byte("$1"))) }

func TestAddressGuard(t *testing.T) {
	for s, want := range map[string]bool{
		`testedOn: "Omada Network Application 6.3.0.112, in a VM"`: false,
		`testedOn: "OpenWrt 25.12.6 (x86-64, in a VM)"`:            false,
		`testedOn: "OpenWrt 25.12.6 at 192.0.2.1"`:                 true,
		`testedOn: "a router at 198.51.100.7"`:                     true,
		`testedOn: "version 6.3.0.112"`:                            true, // not after a product name: it could be anything
		`sees: ["its MAC 00:00:5e:00:53:01"]`:                      true,
	} {
		if hasAddress([]byte(s)) != want {
			t.Errorf("%s: %v", s, !want)
		}
	}
}

// Verification 0.4 (VD4): no vendor fact without a source: the netgear https port is the one its manual gives, not «5555».
func TestNoUnsourcedNetgearPort(t *testing.T) {
	for _, f := range []string{"../../../contract/devices.yaml", "../../../contract/connectors.yaml", "../../../contract/texts/en.yaml", "../../../contract/texts/es.yaml"} {
		d, _ := os.ReadFile(f)
		if strings.Contains(string(d), "5555") {
			t.Errorf("%s still says 5555", f)
		}
	}
}

// Verification 0.4 (VD6): the steps name the button as it reads, «Test connection» / «Probar conexión».
func TestStepsNameTheButton(t *testing.T) {
	es, err := os.ReadFile("../../../contract/texts/es.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range List() {
		for _, s := range d.Steps {
			if strings.Contains(s, "“Test”") {
				t.Errorf("%s: %s", d.ID, s)
			}
		}
	}
	if strings.Contains(string(es), "«Probar»") {
		t.Error("es.yaml still names «Probar»")
	}
}
