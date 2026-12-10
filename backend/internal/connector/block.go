package connector

import (
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/atomic"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
)

// 0.2: the reading blocks are written by the core to settings/connectors.json; the collector reads them and reloads only the one that changed.

// BlocksFile in the settings folder (next to settings.json), 0640: the collector reads it through its group. No secrets.
const BlocksFile = "connectors.json"

// Block is a connector's reading block: its fields (dotted, as in connectors.yaml), when and who set it.
type Block struct {
	Fields  map[string]any `json:"fields"`
	Changed time.Time      `json:"changed"`
	Who     string         `json:"who"`
	// Dropped: what was migrated from collector.json and doesn't pass validation (why). The collector doesn't build it; it has to be set again.
	Dropped string `json:"dropped,omitempty"`
}

// Field of a block; Secret, its name. No values.
type Field struct {
	Name, Type string
	Optional   bool
}
type Secret struct {
	Name     string
	Optional bool
}

//go:embed labels.yaml
var rawLabels []byte // the connector.field.* and connector.secret.* lines of contract/texts/en.yaml (canonical); generate.sh puts them here

var labels = func() map[string]string {
	var r map[string]string
	if err := yaml.Unmarshal(rawLabels, &r); err != nil {
		panic(err)
	}
	return r
}()

// FieldKey and SecretKey: their text in the catalog (connector.field.switch_host, connector.field.camera_sources, connector.secret.sw_auth).
func FieldKey(n string) string {
	var b strings.Builder
	for i, r := range strings.ReplaceAll(n, ".", "_") {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return "connector.field." + b.String()
}
func SecretKey(n string) string { return "connector.secret." + strings.ToLower(n) }

// Label in Spanish for that key; empty if it isn't there.
func Label(keyName string) string { return labels[keyName] }

// installation: what the installer sets, not the user.
func installation(name, typ string) bool {
	return typ == "path" || name == "go2rtc" || name == "syslog.listen"
}

// FromReading: the collector reads it (the rest is only the executor's).
func (f Token) FromReading() bool { return f.Configuration["collector"] != nil }

// FactoryDefault: runs without a block (speedtest, according to what was answered at first run).
func (f Token) FactoryDefault() bool {
	return slices.Contains([]string{"discovery", "host", "probes", "internet", "speedtest"}, f.ID)
}

// InternetToExits: its reading leaves the home network.
func (f Token) InternetToExits() bool { return f.ID == "internet" || f.ID == "speedtest" }

// Fields of the reading block, in file order, without the installation ones.
func (f Token) Fields() []Field {
	var r []Field
	for _, n := range f.order {
		t := f.Configuration["collector"][n]
		if typ, opc := strings.CutSuffix(t, "?"); !installation(n, typ) {
			r = append(r, Field{n, typ, opc})
		}
	}
	return r
}

// ReadingSecrets, in file order.
func (f Token) ReadingSecrets() []Secret {
	var r []Secret
	for _, s := range f.Secrets["collector"] {
		n, opc := strings.CutSuffix(s, "?")
		r = append(r, Secret{n, opc})
	}
	return r
}

// otherSwitchSecret: those of the other cisco-ios switches (SW_<KEY>_USER, _AUTH, _PRIV); snmpSecret, those of each snmp device.
var otherSwitchSecret, snmpSecret = regexp.MustCompile(`^SW_[A-Z0-9_]{1,24}_(USER|AUTH|PRIV)$`), regexp.MustCompile(`^SNMP_[A-Z0-9_]{1,24}_(USER|AUTH|PRIV|COMMUNITY)$`)

// SecretHas: that name belongs to this connector.
func (f Token) SecretHas(n string) bool {
	return slices.ContainsFunc(f.ReadingSecrets(), func(s Secret) bool { return s.Name == n }) ||
		f.ID == "cisco-ios" && otherSwitchSecret.MatchString(n) || f.ID == "snmp" && snmpSecret.MatchString(n)
}

func badField(n string) *fault.Failed {
	return fault.Invalid("field", "%s isn't valid", n).T("error.connector.field", "field", n)
}

// Validate a proposed block: each field against its type and each secret that is its own. Secrets are only named.
func (f Token) Validate(fields map[string]any, secrets map[string]*string) error {
	types := map[string]string{}
	for _, c := range f.Fields() {
		types[c.Name] = c.Type
	}
	for _, n := range slicesSorted(fields) {
		t, there := types[n]
		if !there {
			return fault.Invalid("too_many", "%s doesn't belong to this connector", n).T("error.connector.too_many", "field", n)
		}
		if fields[n] != nil && !valid(t, n, fields[n]) {
			return badField(n)
		}
	}
	for _, n := range slicesSorted(secrets) {
		if !f.SecretHas(n) {
			return fault.Invalid("too_many", "%s doesn't belong to this connector", n).T("error.connector.too_many", "field", n)
		}
	}
	return nil
}

func slicesSorted[V any](m map[string]V) []string {
	r := make([]string, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	slices.Sort(r)
	return r
}

func text(v any, max int) (string, bool) {
	s, ok := v.(string)
	return s, ok && s != "" && len(s) <= max && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func port(v any) bool {
	n, ok := v.(float64)
	return ok && n == math.Trunc(n) && n >= 1 && n <= 65535
}

func ipv4(v any) bool {
	s, ok := text(v, 15)
	a, err := netip.ParseAddr(s)
	return ok && err == nil && a.Is4()
}

func valid(typ, name string, v any) bool {
	switch typ {
	case "ip":
		return ipv4(v)
	case "port":
		if name == "tplink.port" { // the switch port it hangs from (Gi1/0/5)
			_, ok := text(v, 64)
			return ok
		}
		return port(v)
	case "url":
		s, ok := text(v, 512)
		u, err := url.Parse(s)
		return ok && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
	case "fingerprint":
		s, ok := text(v, 64)
		_, err := hex.DecodeString(s)
		return ok && len(s) == 64 && err == nil
	case "address":
		s, ok := text(v, 260)
		h, p, err := net.SplitHostPort(s)
		n, _ := strconv.Atoi(p)
		return ok && err == nil && h != "" && n >= 1 && n <= 65535
	case "text":
		_, ok := text(v, 256)
		return ok
	case "mac":
		s, ok := text(v, 17)
		_, err := net.ParseMAC(s)
		return ok && err == nil
	case "yes":
		_, ok := v.(bool)
		return ok
	case "fields", "map":
		m, ok := v.(map[string]any)
		if !ok || len(m) > 64 {
			return false
		}
		for k, x := range m {
			if _, ok := text(x, 512); !ok || k == "" || len(k) > 64 {
				return false
			}
		}
		return true
	case "list": // the other switches: [{key, host, port?}], at most 8; snmp's also take version?: v3 | v2c and privacy?: aes | des
		l, ok := v.([]any)
		if !ok || len(l) > 8 {
			return false
		}
		for _, x := range l {
			m, ok := x.(map[string]any)
			if !ok || !ipv4(m["host"]) || m["port"] != nil && !port(m["port"]) {
				return false
			}
			known := 2 // key and host
			for _, k := range []string{"port", "version", "privacy"} {
				if _, there := m[k]; there {
					known++
				}
			}
			if _, there := m["version"]; there && (name != "snmp.devices" || m["version"] != "v3" && m["version"] != "v2c") {
				return false
			}
			if _, there := m["privacy"]; there && (name != "snmp.devices" || m["version"] == "v2c" || m["privacy"] != "aes" && m["privacy"] != "des") {
				return false // v3's privacy: aes (also if missing) or des, never chosen by itself
			}
			k, ok := text(m["key"], 24)
			if !ok || len(m) != known || name == "snmp.devices" && !reading.OtherSwitchKey(k) { // snmp is new: its keys are checked here, not later
				return false
			}
		}
		return true
	}
	return false
}

// SameDestination: the fields that say where it connects (ip, url, address and list) are equal in both blocks. Only with the
// same destination can the saved secrets be used.
func (f Token) SameDestination(a, b map[string]any) bool {
	for _, c := range f.Fields() {
		if (c.Type == "ip" || c.Type == "url" || c.Type == "address" || c.Type == "list") && !reflect.DeepEqual(a[c.Name], b[c.Name]) {
			return false
		}
	}
	return true
}

// readingFields of all connectors: those that, once migrated, are no longer taken from collector.json.
func readingFields() map[string]bool {
	r := map[string]bool{}
	for _, f := range list {
		for _, c := range f.Fields() {
			r[c.Name] = true
		}
	}
	return r
}

// Legacy: the blocks that were in collector.json (before 0.2), per connector: the fields they carried. A connector counts if
// it carries any of its fields or the block that holds them (upnp: {} turns upnp on).
func Legacy(base map[string]any) map[string]map[string]any {
	r := map[string]map[string]any{}
	for _, f := range list {
		var b map[string]any
		for _, c := range f.Fields() {
			parent, _, nested := strings.Cut(c.Name, ".")
			v, there := search(base, c.Name), false
			if _, there = base[parent].(map[string]any); there && nested || v != nil {
				if b == nil {
					b = map[string]any{}
				}
				if v != nil {
					b[c.Name] = v
				}
			}
		}
		if b != nil {
			r[f.ID] = b
		}
	}
	return r
}

// Mix: the configuration the connector is built with. Once migrated, only the installation's part of collector.json remains, and the
// connector's block goes on top (nil: no block). A block creates the objects of its fields (upnp.description creates upnp), so it is known to be there.
// It doesn't touch base.
func (f Token) Mix(base map[string]any, blk map[string]any, migrated bool) map[string]any {
	var r map[string]any
	j, _ := json.Marshal(base)
	_ = json.Unmarshal(j, &r)
	if r == nil {
		r = map[string]any{}
	}
	if migrated {
		for n := range readingFields() {
			parent, child, nested := strings.Cut(n, ".")
			if !nested {
				delete(r, n)
				continue
			}
			if m, ok := r[parent].(map[string]any); ok {
				delete(m, child)
				if len(m) == 0 {
					delete(r, parent)
				}
			}
		}
	}
	if blk != nil {
		for _, c := range f.Fields() {
			if parent, _, nested := strings.Cut(c.Name, "."); nested && r[parent] == nil {
				r[parent] = map[string]any{}
			}
		}
		for n, v := range blk {
			parent, child, nested := strings.Cut(n, ".")
			if !nested {
				r[n] = v
				continue
			}
			m, ok := r[parent].(map[string]any)
			if !ok {
				m = map[string]any{}
				r[parent] = m
			}
			if v != nil {
				m[child] = v
			}
		}
	}
	return r
}

// Its: from a configuration (as a map), what this connector reads from it (all its fields, the installation ones too, and whether
// the objects that hold them are there). With that it is known whether anything of its own changed.
func (f Token) Its(m map[string]any) map[string]any {
	r := map[string]any{}
	for _, n := range f.order {
		r[n] = search(m, n)
		if parent, _, nested := strings.Cut(n, "."); nested {
			_, r[parent+"{}"] = m[parent].(map[string]any)
		}
	}
	return r
}

// ReadBlocks from settings/connectors.json; there says whether it exists (if not, it hasn't been migrated).
func ReadBlocks(rpath string) (b map[string]Block, there bool, err error) {
	d, err := os.ReadFile(rpath)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Block{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var x struct {
		Blocks map[string]Block `json:"blocks"`
	}
	if err := json.Unmarshal(d, &x); err != nil {
		return nil, true, err
	}
	if x.Blocks == nil {
		x.Blocks = map[string]Block{}
	}
	return x.Blocks, true, nil
}

// WriteBlocks whole, at once (0640).
func WriteBlocks(rpath string, b map[string]Block) error {
	j, err := json.MarshalIndent(struct {
		Blocks map[string]Block `json:"blocks"`
	}{Blocks: b}, "", "  ")
	if err != nil {
		return err
	}
	return atomic.Write(rpath, j, 0o640) // all or nothing (audit 0.3 E2)
}
