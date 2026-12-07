package conector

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

	"tonatiuh/backend/internal/fallo"
)

// 0.2: los bloques de lectura los escribe el núcleo en ajustes/conectores.json; el recolector los lee y rearma solo el que cambió.

// ArchivoBloques en la carpeta de ajustes (junto a ajustes.json), 0640: el recolector lo lee por grupo. Sin secretos.
const ArchivoBloques = "conectores.json"

// Bloque de lectura de un conector: sus campos (con punto, como en conectores.yaml), cuándo y quién lo puso.
type Bloque struct {
	Campos   map[string]any `json:"campos"`
	Cambiado time.Time      `json:"cambiado"`
	Quien    string         `json:"quien"`
	// Descartado: lo que se migró de recolector.json y no pasa la validación (por qué). El recolector no lo arma; hay que ponerlo otra vez.
	Descartado string `json:"descartado,omitempty"`
}

// Campo de un bloque; Secreto, su nombre. Sin valores.
type Campo struct {
	Nombre, Tipo string
	Opcional     bool
}
type Secreto struct {
	Nombre   string
	Opcional bool
}

//go:embed etiquetas.yaml
var etiquetasCrudas []byte // las líneas conector.campo.* y conector.secreto.* de contrato/textos/es.yaml; generar.sh las pone

var etiquetas = func() map[string]string {
	var d map[string]struct {
		Texto string `yaml:"texto"`
	}
	if err := yaml.Unmarshal(etiquetasCrudas, &d); err != nil {
		panic(err)
	}
	r := map[string]string{}
	for k, v := range d {
		r[k] = v.Texto
	}
	return r
}()

// ClaveCampo y ClaveSecreto: su texto en el catálogo (conector.campo.switch_host, conector.secreto.sw_auth).
func ClaveCampo(n string) string {
	return "conector.campo." + strings.ToLower(strings.ReplaceAll(n, ".", "_"))
}
func ClaveSecreto(n string) string { return "conector.secreto." + strings.ToLower(n) }

// Etiqueta en español de esa clave; vacía si no está.
func Etiqueta(clave string) string { return etiquetas[clave] }

// instalacion: lo que pone el instalador, no el usuario.
func instalacion(nombre, tipo string) bool {
	return tipo == "ruta" || nombre == "go2rtc" || nombre == "syslog.escucha"
}

// DeLectura: el recolector lo lee (lo demás es solo del ejecutor).
func (f Ficha) DeLectura() bool { return f.Configuracion["recolector"] != nil }

// DeFabrica: corre sin bloque (velocidad, según lo que se contestó en el primer arranque).
func (f Ficha) DeFabrica() bool {
	return slices.Contains([]string{"descubrimiento", "host", "sondas", "internet", "velocidad"}, f.ID)
}

// SaleAInternet: su lectura sale de la red de la casa.
func (f Ficha) SaleAInternet() bool { return f.ID == "internet" || f.ID == "velocidad" }

// Campos del bloque de lectura, en el orden del archivo, sin los de la instalación.
func (f Ficha) Campos() []Campo {
	var r []Campo
	for _, n := range f.orden {
		t := f.Configuracion["recolector"][n]
		if tipo, opc := strings.CutSuffix(t, "?"); !instalacion(n, tipo) {
			r = append(r, Campo{n, tipo, opc})
		}
	}
	return r
}

// SecretosDeLectura, en el orden del archivo.
func (f Ficha) SecretosDeLectura() []Secreto {
	var r []Secreto
	for _, s := range f.Secretos["recolector"] {
		n, opc := strings.CutSuffix(s, "?")
		r = append(r, Secreto{n, opc})
	}
	return r
}

// secretoDeOtroSwitch: los de los demás switches de cisco-ios (SW_<CLAVE>_USUARIO, _AUTH, _PRIV).
var secretoDeOtroSwitch = regexp.MustCompile(`^SW_[A-Z0-9_]{1,24}_(USUARIO|AUTH|PRIV)$`)

// TieneSecreto: ese nombre es de este conector.
func (f Ficha) TieneSecreto(n string) bool {
	return slices.ContainsFunc(f.SecretosDeLectura(), func(s Secreto) bool { return s.Nombre == n }) ||
		f.ID == "cisco-ios" && secretoDeOtroSwitch.MatchString(n)
}

func malCampo(n string) *fallo.Fallo {
	return fallo.Invalido("campo", "%s no es válido", n).T("error.conector.campo", "campo", n)
}

// Validar un bloque propuesto: cada campo contra su tipo y cada secreto que sea suyo. Los secretos solo se nombran.
func (f Ficha) Validar(campos map[string]any, secretos map[string]*string) error {
	tipos := map[string]string{}
	for _, c := range f.Campos() {
		tipos[c.Nombre] = c.Tipo
	}
	for _, n := range slicesSorted(campos) {
		t, hay := tipos[n]
		if !hay {
			return fallo.Invalido("de_mas", "%s no es de este conector", n).T("error.conector.de_mas", "campo", n)
		}
		if campos[n] != nil && !valido(t, n, campos[n]) {
			return malCampo(n)
		}
	}
	for _, n := range slicesSorted(secretos) {
		if !f.TieneSecreto(n) {
			return fallo.Invalido("de_mas", "%s no es de este conector", n).T("error.conector.de_mas", "campo", n)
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

func texto(v any, max int) (string, bool) {
	s, ok := v.(string)
	return s, ok && s != "" && len(s) <= max && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func puerto(v any) bool {
	n, ok := v.(float64)
	return ok && n == math.Trunc(n) && n >= 1 && n <= 65535
}

func ipv4(v any) bool {
	s, ok := texto(v, 15)
	a, err := netip.ParseAddr(s)
	return ok && err == nil && a.Is4()
}

func valido(tipo, nombre string, v any) bool {
	switch tipo {
	case "ip":
		return ipv4(v)
	case "puerto":
		if nombre == "tplink.puerto" { // el del switch donde cuelga (Gi1/0/5)
			_, ok := texto(v, 64)
			return ok
		}
		return puerto(v)
	case "url":
		s, ok := texto(v, 512)
		u, err := url.Parse(s)
		return ok && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
	case "huella":
		s, ok := texto(v, 64)
		_, err := hex.DecodeString(s)
		return ok && len(s) == 64 && err == nil
	case "direccion":
		s, ok := texto(v, 260)
		h, p, err := net.SplitHostPort(s)
		n, _ := strconv.Atoi(p)
		return ok && err == nil && h != "" && n >= 1 && n <= 65535
	case "texto":
		_, ok := texto(v, 256)
		return ok
	case "mac":
		s, ok := texto(v, 17)
		_, err := net.ParseMAC(s)
		return ok && err == nil
	case "si":
		_, ok := v.(bool)
		return ok
	case "campos", "mapa":
		m, ok := v.(map[string]any)
		if !ok || len(m) > 64 {
			return false
		}
		for k, x := range m {
			if _, ok := texto(x, 512); !ok || k == "" || len(k) > 64 {
				return false
			}
		}
		return true
	case "lista": // los demás switches: [{clave, host, puerto?}], a lo más 8
		l, ok := v.([]any)
		if !ok || len(l) > 8 {
			return false
		}
		for _, x := range l {
			m, ok := x.(map[string]any)
			if !ok || !ipv4(m["host"]) || m["puerto"] != nil && !puerto(m["puerto"]) {
				return false
			}
			if _, ok := texto(m["clave"], 24); !ok || len(m) > 3 || len(m) == 3 && m["puerto"] == nil {
				return false
			}
		}
		return true
	}
	return false
}

// MismoDestino: los campos que dicen adónde se conecta (ip, url, direccion y lista) son iguales en los dos bloques. Solo con el
// mismo destino se pueden usar los secretos guardados.
func (f Ficha) MismoDestino(a, b map[string]any) bool {
	for _, c := range f.Campos() {
		if (c.Tipo == "ip" || c.Tipo == "url" || c.Tipo == "direccion" || c.Tipo == "lista") && !reflect.DeepEqual(a[c.Nombre], b[c.Nombre]) {
			return false
		}
	}
	return true
}

// camposDeLectura de todos los conectores: los que, migrado, ya no se toman de recolector.json.
func camposDeLectura() map[string]bool {
	r := map[string]bool{}
	for _, f := range lista {
		for _, c := range f.Campos() {
			r[c.Nombre] = true
		}
	}
	return r
}

// Heredados: los bloques que había en recolector.json (antes de 0.2), por conector: los campos que traía. Un conector cuenta si
// trae alguno de sus campos o el bloque que los contiene (upnp: {} enciende upnp).
func Heredados(base map[string]any) map[string]map[string]any {
	r := map[string]map[string]any{}
	for _, f := range lista {
		var b map[string]any
		for _, c := range f.Campos() {
			padre, _, anidado := strings.Cut(c.Nombre, ".")
			v, hay := buscar(base, c.Nombre), false
			if _, hay = base[padre].(map[string]any); hay && anidado || v != nil {
				if b == nil {
					b = map[string]any{}
				}
				if v != nil {
					b[c.Nombre] = v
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
func (f Ficha) Mezclar(base map[string]any, bloque map[string]any, migrado bool) map[string]any {
	var r map[string]any
	j, _ := json.Marshal(base)
	_ = json.Unmarshal(j, &r)
	if r == nil {
		r = map[string]any{}
	}
	if migrado {
		for n := range camposDeLectura() {
			padre, hijo, anidado := strings.Cut(n, ".")
			if !anidado {
				delete(r, n)
				continue
			}
			if m, ok := r[padre].(map[string]any); ok {
				delete(m, hijo)
				if len(m) == 0 {
					delete(r, padre)
				}
			}
		}
	}
	if bloque != nil {
		for _, c := range f.Campos() {
			if padre, _, anidado := strings.Cut(c.Nombre, "."); anidado && r[padre] == nil {
				r[padre] = map[string]any{}
			}
		}
		for n, v := range bloque {
			padre, hijo, anidado := strings.Cut(n, ".")
			if !anidado {
				r[n] = v
				continue
			}
			m, ok := r[padre].(map[string]any)
			if !ok {
				m = map[string]any{}
				r[padre] = m
			}
			if v != nil {
				m[hijo] = v
			}
		}
	}
	return r
}

// Suyo: de una configuración (como mapa), lo que este conector lee de ella (todos sus campos, también los de la instalación, y si
// están los objetos que los contienen). Con eso se sabe si cambió algo suyo.
func (f Ficha) Suyo(m map[string]any) map[string]any {
	r := map[string]any{}
	for _, n := range f.orden {
		r[n] = buscar(m, n)
		if padre, _, anidado := strings.Cut(n, "."); anidado {
			_, r[padre+"{}"] = m[padre].(map[string]any)
		}
	}
	return r
}

// LeerBloques de ajustes/conectores.json; hay dice si existe (si no, no se ha migrado).
func LeerBloques(ruta string) (b map[string]Bloque, hay bool, err error) {
	d, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Bloque{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var x struct {
		Bloques map[string]Bloque `json:"bloques"`
	}
	if err := json.Unmarshal(d, &x); err != nil {
		return nil, true, err
	}
	if x.Bloques == nil {
		x.Bloques = map[string]Bloque{}
	}
	return x.Bloques, true, nil
}

// EscribirBloques entero, de una vez (0640).
func EscribirBloques(ruta string, b map[string]Bloque) error {
	j, err := json.MarshalIndent(struct {
		Bloques map[string]Bloque `json:"bloques"`
	}{b}, "", "  ")
	if err != nil {
		return err
	}
	n := ruta + ".nuevo"
	_ = os.Remove(n)
	return errors.Join(os.WriteFile(n, j, 0o640), os.Chmod(n, 0o640), os.Rename(n, ruta))
}
