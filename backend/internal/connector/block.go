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
)

// 0.2: los bloques de lectura los escribe el núcleo en ajustes/conectores.json; el recolector los lee y rearma solo el que cambió.

// ArchivoBloques en la carpeta de ajustes (junto a ajustes.json), 0640: el recolector lo lee por grupo. Sin secretos.
const BlocksFile = "connectors.json"

// Bloque de lectura de un conector: sus campos (con punto, como en conectores.yaml), cuándo y quién lo puso.
type Block struct {
	Fields  map[string]any `json:"fields"`
	Changed time.Time      `json:"changed"`
	Who     string         `json:"who"`
	// Descartado: lo que se migró de recolector.json y no pasa la validación (por qué). El recolector no lo arma; hay que ponerlo otra vez.
	Dropped string `json:"dropped,omitempty"`
}

// Campo de un bloque; Secreto, su nombre. Sin valores.
type Field struct {
	Name, Type string
	Optional   bool
}
type Secret struct {
	Name     string
	Optional bool
}

//go:embed labels.yaml
var rawLabels []byte // las líneas conector.campo.* y conector.secreto.* de contrato/textos/es.yaml; generar.sh las pone

var labels = func() map[string]string {
	var d map[string]struct {
		Text string `yaml:"text"`
	}
	if err := yaml.Unmarshal(rawLabels, &d); err != nil {
		panic(err)
	}
	r := map[string]string{}
	for k, v := range d {
		r[k] = v.Text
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

// Etiqueta en español de esa clave; vacía si no está.
func Label(keyName string) string { return labels[keyName] }

// instalacion: lo que pone el instalador, no el usuario.
func installation(name, typ string) bool {
	return typ == "path" || name == "go2rtc" || name == "syslog.listen"
}

// DeLectura: el recolector lo lee (lo demás es solo del ejecutor).
func (f Token) FromReading() bool { return f.Configuration["collector"] != nil }

// DeFabrica: corre sin bloque (velocidad, según lo que se contestó en el primer arranque).
func (f Token) FactoryDefault() bool {
	return slices.Contains([]string{"discovery", "host", "probes", "internet", "speedtest"}, f.ID)
}

// SaleAInternet: su lectura sale de la red de la casa.
func (f Token) InternetToExits() bool { return f.ID == "internet" || f.ID == "speedtest" }

// Campos del bloque de lectura, en el orden del archivo, sin los de la instalación.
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

// SecretosDeLectura, en el orden del archivo.
func (f Token) ReadingSecrets() []Secret {
	var r []Secret
	for _, s := range f.Secrets["collector"] {
		n, opc := strings.CutSuffix(s, "?")
		r = append(r, Secret{n, opc})
	}
	return r
}

// secretoDeOtroSwitch: los de los demás switches de cisco-ios (SW_<CLAVE>_USUARIO, _AUTH, _PRIV).
var otherSwitchSecret = regexp.MustCompile(`^SW_[A-Z0-9_]{1,24}_(USER|AUTH|PRIV)$`)

// TieneSecreto: ese nombre es de este conector.
func (f Token) SecretHas(n string) bool {
	return slices.ContainsFunc(f.ReadingSecrets(), func(s Secret) bool { return s.Name == n }) ||
		f.ID == "cisco-ios" && otherSwitchSecret.MatchString(n)
}

func badField(n string) *fault.Failed {
	return fault.Invalid("field", "%s no es válido", n).T("error.connector.field", "field", n)
}

// Validar un bloque propuesto: cada campo contra su tipo y cada secreto que sea suyo. Los secretos solo se nombran.
func (f Token) Validate(fields map[string]any, secrets map[string]*string) error {
	types := map[string]string{}
	for _, c := range f.Fields() {
		types[c.Name] = c.Type
	}
	for _, n := range slicesSorted(fields) {
		t, there := types[n]
		if !there {
			return fault.Invalid("too_many", "%s no es de este conector", n).T("error.connector.too_many", "field", n)
		}
		if fields[n] != nil && !valid(t, n, fields[n]) {
			return badField(n)
		}
	}
	for _, n := range slicesSorted(secrets) {
		if !f.SecretHas(n) {
			return fault.Invalid("too_many", "%s no es de este conector", n).T("error.connector.too_many", "field", n)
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
		if name == "tplink.port" { // el del switch donde cuelga (Gi1/0/5)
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
	case "list": // los demás switches: [{clave, host, puerto?}], a lo más 8
		l, ok := v.([]any)
		if !ok || len(l) > 8 {
			return false
		}
		for _, x := range l {
			m, ok := x.(map[string]any)
			if !ok || !ipv4(m["host"]) || m["port"] != nil && !port(m["port"]) {
				return false
			}
			if _, ok := text(m["key"], 24); !ok || len(m) > 3 || len(m) == 3 && m["port"] == nil {
				return false
			}
		}
		return true
	}
	return false
}

// MismoDestino: los campos que dicen adónde se conecta (ip, url, direccion y lista) son iguales en los dos bloques. Solo con el
// mismo destino se pueden usar los secretos guardados.
func (f Token) SameDestination(a, b map[string]any) bool {
	for _, c := range f.Fields() {
		if (c.Type == "ip" || c.Type == "url" || c.Type == "address" || c.Type == "list") && !reflect.DeepEqual(a[c.Name], b[c.Name]) {
			return false
		}
	}
	return true
}

// camposDeLectura de todos los conectores: los que, migrado, ya no se toman de recolector.json.
func readingFields() map[string]bool {
	r := map[string]bool{}
	for _, f := range list {
		for _, c := range f.Fields() {
			r[c.Name] = true
		}
	}
	return r
}

// Heredados: los bloques que había en recolector.json (antes de 0.2), por conector: los campos que traía. Un conector cuenta si
// trae alguno de sus campos o el bloque que los contiene (upnp: {} enciende upnp).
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

// Mezclar: la configuración con que se arma el conector. Migrado, de recolector.json solo queda lo de la instalación, y encima va el
// bloque del conector (nil: sin bloque). Un bloque crea los objetos de sus campos (upnp.descripcion crea upnp), así se sabe que está.
// No toca base.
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

// Suyo: de una configuración (como mapa), lo que este conector lee de ella (todos sus campos, también los de la instalación, y si
// están los objetos que los contienen). Con eso se sabe si cambió algo suyo.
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

// LeerBloques de ajustes/conectores.json; hay dice si existe (si no, no se ha migrado).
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

// EscribirBloques entero, de una vez (0640).
func WriteBlocks(rpath string, b map[string]Block) error {
	j, err := json.MarshalIndent(struct {
		Blocks map[string]Block `json:"blocks"`
	}{Blocks: b}, "", "  ")
	if err != nil {
		return err
	}
	return atomic.Write(rpath, j, 0o640) // all or nothing (audit 0.3 E2)
}
