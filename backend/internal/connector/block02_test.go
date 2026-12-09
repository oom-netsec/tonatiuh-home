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
	f, _ := De("cisco-ios")
	if got := f.Fields(); !slices.Equal(got, []Field{{"switch.host", "ip", false}, {"switch.puerto", "puerto", true}, {"switches", "lista", true}}) {
		t.Fatal(got)
	}
	if got := f.ReadingSecrets(); !slices.Equal(got, []Secret{{"SW_USUARIO", false}, {"SW_AUTH", false}, {"SW_PRIV", false}}) {
		t.Fatal(got)
	}
	for _, id := range []string{"tapo", "syslog", "descubrimiento", "host"} { // go2rtc, syslog.escucha y las rutas los pone el instalador
		f, _ := De(id)
		for _, c := range f.Fields() {
			if c.Type == "ruta" || c.Name == "go2rtc" || c.Name == "syslog.escucha" {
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
	if !slices.Equal(factory, []string{"sondas", "internet", "velocidad", "host", "descubrimiento"}) || !slices.Equal(internet, []string{"internet", "velocidad"}) {
		t.Fatal(factory, internet)
	}
}

func keyName(err error) string {
	var f *fault.Failed
	if !errors.As(err, &f) || f.Text == nil {
		return "?"
	}
	c, _ := f.Text.Data["campo"].(string)
	return f.Text.Key + ":" + c
}

func TestValidateByType(t *testing.T) {
	ios, _ := De("cisco-ios")
	good := map[string]any{"switch.host": "192.0.2.1", "switch.puerto": float64(1161), "switches": []any{map[string]any{"clave": "patio", "host": "192.0.2.3"}}}
	if err := ios.Validate(good, map[string]*string{"SW_USUARIO": new("u"), "SW_AUTH": nil, "SW_PATIO_PRIV": new("p")}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		f       string
		fields  map[string]any
		secrets map[string]*string
		want    string
	}{
		{"cisco-ios", map[string]any{"switch.host": "nadie"}, nil, "error.conector.campo:switch.host"},
		{"cisco-ios", map[string]any{"switch.host": "2001:db8::1"}, nil, "error.conector.campo:switch.host"},
		{"cisco-ios", map[string]any{"switch.puerto": float64(70000)}, nil, "error.conector.campo:switch.puerto"},
		{"cisco-ios", map[string]any{"switch.puerto": 1.5}, nil, "error.conector.campo:switch.puerto"},
		{"cisco-ios", map[string]any{"switches": []any{map[string]any{"clave": "a", "host": "x"}}}, nil, "error.conector.campo:switches"},
		{"cisco-ios", map[string]any{"go2rtc": "unix:/x"}, nil, "error.conector.de_mas:go2rtc"},
		{"cisco-ios", nil, map[string]*string{"EWC_USUARIO": new("u")}, "error.conector.de_mas:EWC_USUARIO"},
		{"cisco-ewc", map[string]any{"ewc.url": "https://u:p@192.0.2.2/"}, nil, "error.conector.campo:ewc.url"},
		{"cisco-ewc", map[string]any{"ewc.url": "ftp://192.0.2.2/"}, nil, "error.conector.campo:ewc.url"},
		{"cisco-ewc", map[string]any{"ewc.huella": "abc"}, nil, "error.conector.campo:ewc.huella"},
		{"pc", map[string]any{"computadora.broker": "192.0.2.5"}, nil, "error.conector.campo:computadora.broker"},
		{"pc", map[string]any{"computadora.mac": "nada"}, nil, "error.conector.campo:computadora.mac"},
		{"pc", map[string]any{"computadora.campos": map[string]any{"cpu": 3}}, nil, "error.conector.campo:computadora.campos"},
		{"sondas", map[string]any{"sondas": "si"}, nil, "error.conector.campo:sondas"},
		{"syslog", map[string]any{"syslog.escucha": ":514"}, nil, "error.conector.de_mas:syslog.escucha"},
	}
	for _, c := range cases {
		f, _ := De(c.f)
		if got := keyName(f.Validate(c.fields, c.secrets)); got != c.want {
			t.Errorf("%s %v %v: %s, quiero %s", c.f, c.fields, c.secrets, got, c.want)
		}
	}
	ok := map[string]map[string]any{
		"cisco-ewc": {"ewc.url": "https://192.0.2.2/restconf/data/", "ewc.huella": strings.Repeat("aB", 32)},
		"pc":        {"computadora.broker": "192.0.2.5:8883", "computadora.mac": "00:00:5E:00:53:01", "computadora.tema": "pc/estado", "computadora.campos": map[string]any{"cpu": "c"}},
		"tplink":    {"tplink.url": "http://192.0.2.7", "tplink.puerto": "Gi1/0/5"},
		"sondas":    {"sondas": false},
		"tapo":      {"fuentesCamaras": map[string]any{"cam": "rtsp://192.0.2.8:8554/cam"}},
	}
	for id, c := range ok {
		f, _ := De(id)
		if err := f.Validate(c, nil); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestBlocksOverConfiguration(t *testing.T) {
	base := map[string]any{"socket": "/run/r.sock", "go2rtc": "unix:/v.sock", "modem": "192.0.2.254", "upnp": map[string]any{},
		"switch": map[string]any{"host": "192.0.2.1"}, "sondas": false, "syslog": map[string]any{"escucha": ":514", "carpeta": "/s", "topeMb": float64(9)}}
	h := Legacy(base)
	if len(h["cisco-ios"]) != 1 || h["cisco-ios"]["switch.host"] != "192.0.2.1" || h["sondas"]["sondas"] != false || h["upnp"] == nil || h["upnp"]["modem"] != "192.0.2.254" {
		t.Fatal(h)
	}
	if _, there := h["syslog"]; there {
		t.Fatal("syslog no tiene campos de lectura: es de la instalación", h)
	}
	// Sin migrar, recolector.json manda; migrado, sus campos de lectura no cuentan y cada conector se arma con su bloque encima.
	ios, _ := De("cisco-ios")
	upnp, _ := De("upnp")
	if m := ios.Mix(base, nil, false); m["switch"] == nil {
		t.Fatal(m)
	}
	m := upnp.Mix(base, map[string]any{"upnp.descripcion": "http://192.0.2.254/d.xml"}, true)
	if m["switch"] != nil || m["modem"] != nil || m["sondas"] != nil || m["socket"] != "/run/r.sock" || m["go2rtc"] != "unix:/v.sock" {
		t.Fatal(m)
	}
	if m["upnp"].(map[string]any)["descripcion"] != "http://192.0.2.254/d.xml" || m["syslog"].(map[string]any)["topeMb"] != float64(9) {
		t.Fatal(m)
	}
	if m := upnp.Mix(base, map[string]any{"modem": "192.0.2.253"}, true); m["upnp"] == nil || m["modem"] != "192.0.2.253" {
		t.Fatal("un bloque con campos de upnp lo enciende aunque no traiga upnp.*", m)
	}
	if base["switch"] == nil || base["modem"] != "192.0.2.254" {
		t.Fatal("no toca la base", base)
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
				t.Errorf("%s: %s sin etiqueta", f.ID, c.Name)
			}
		}
		for _, s := range f.ReadingSecrets() {
			if Label(SecretKey(s.Name)) == "" {
				t.Errorf("%s: %s sin etiqueta", f.ID, s.Name)
			}
		}
	}
	if Label("conector.secreto.sw_auth") != "Clave de autenticación SNMPv3" {
		t.Fatal(Label("conector.secreto.sw_auth"))
	}
}

// Auditoría 0.2: los textos no llevan caracteres de control (un salto de línea en un campo) y los mapas tienen tope.
func TestTextsWithoutControlAndMapsWithLimit(t *testing.T) {
	pc, _ := De("pc")
	for _, v := range []string{"pc\nestado", "pc\x00", "pc\x7f"} {
		if keyName(pc.Validate(map[string]any{"computadora.tema": v}, nil)) != "error.conector.campo:computadora.tema" {
			t.Errorf("%q", v)
		}
	}
	m := map[string]any{}
	for i := range 64 {
		m[fmt.Sprint("k", i)] = "v"
	}
	if err := pc.Validate(map[string]any{"computadora.campos": m}, nil); err != nil {
		t.Fatal("64 sí:", err)
	}
	m["k64"] = "v"
	if keyName(pc.Validate(map[string]any{"computadora.campos": m}, nil)) != "error.conector.campo:computadora.campos" {
		t.Fatal("65 no")
	}
}
