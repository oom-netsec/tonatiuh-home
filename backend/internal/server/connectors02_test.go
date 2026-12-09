package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/signing"
)

// 0.2, agregar aparato: qué pide cada conector de lectura.
func TestTypesOfConnector(t *testing.T) {
	b := newBench(t)
	if w := b.ask(req{method: "GET", rpath: prefix + "/conectores/tipos", role: "lector"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	var l []struct {
		Id                              string
		FactoryDefault, InternetToExits bool
		Fields                          []struct {
			Name, Type, Label string
			Optional          bool
			Texts             map[string]struct{ Key string }
		}
		Secrets []struct {
			Name     string
			Optional bool
			Texts    map[string]struct{ Key string }
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/conectores/tipos", role: "admin"}, &l)
	por := map[string]int{}
	for i, x := range l {
		por[x.Id] = i
	}
	tp := l[por["tplink"]]
	if len(tp.Fields) != 2 || tp.Fields[0].Name != "tplink.url" || tp.Fields[0].Type != "url" || tp.Fields[0].Optional || tp.Fields[0].Texts["etiqueta"].Key != "conector.campo.tplink_url" || !strings.HasPrefix(tp.Fields[0].Label, "URL de la página del TP-Link") {
		t.Fatalf("%+v", tp)
	}
	if len(tp.Secrets) != 2 || tp.Secrets[0].Name != "TPLINK_USUARIO" || !tp.Secrets[0].Optional || tp.Secrets[1].Texts["etiqueta"].Key != "conector.secreto.tplink_contrasena" {
		t.Fatalf("%+v", tp.Secrets)
	}
	if v := l[por["velocidad"]]; !v.FactoryDefault || !v.InternetToExits || l[por["tplink"]].FactoryDefault {
		t.Fatalf("%+v", v)
	}
	for _, c := range l[por["tapo"]].Fields {
		if c.Name == "go2rtc" {
			t.Fatal("go2rtc lo pone el instalador")
		}
	}
}

// Los bloques: la primera vez se migran los de recolector.json; luego, poner, quitar y el rearme. Ningún secreto se guarda en el
// núcleo ni sale en la bitácora.
func TestBlocksOfConnector(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{"ipp": {"impresora.ip": "192.0.2.6"}, "pc": {"computadora.broker": "192.0.2.5:1883"}, "agente": {"computadora.broker": "192.0.2.5:1883"}}
	b.re.assigned = map[string]bool{"MQTT_USUARIO": true, "MQTT_CONTRASENA": true}
	var l []struct {
		Id      string
		Fields  map[string]any
		Secrets map[string]bool
		Who     string
		Reload  struct{ State string }
	}
	b.good(req{method: "GET", rpath: prefix + "/conectores/bloques", role: "admin"}, &l)
	if len(l) != 3 || l[0].Id != "ipp" || l[0].Fields["impresora.ip"] != "192.0.2.6" || l[0].Who != "migración" || l[0].Reload.State != "pendiente" || !l[1].Secrets["MQTT_USUARIO"] {
		t.Fatalf("%+v", l)
	}
	file := filepath.Join(b.settings, connector.BlocksFile)
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal(i, err)
	}
	b.re.legacy = map[string]map[string]any{"tplink": {"tplink.url": "http://192.0.2.99"}}
	b.good(req{method: "GET", rpath: prefix + "/conectores/bloques", role: "admin"}, &l)
	if len(l) != 3 {
		t.Fatal("se migra una sola vez", l)
	}

	var x struct {
		Id      string
		Secrets map[string]bool
		Changed time.Time
		Reload  struct{ State string }
	}
	b.good(req{method: "PUT", rpath: prefix + "/conectores/tplink/bloque", role: "admin", body: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secretos": map[string]any{"TPLINK_CONTRASENA": "muy-secreta"}}}, &x)
	if x.Id != "tplink" || !x.Secrets["TPLINK_CONTRASENA"] || x.Secrets["TPLINK_USUARIO"] || x.Reload.State != "pendiente" {
		t.Fatalf("%+v", x)
	}
	if len(b.re.secrets) != 1 || *b.re.secrets[0]["TPLINK_CONTRASENA"] != "muy-secreta" {
		t.Fatal(b.re.secrets)
	}
	d, _ := os.ReadFile(file)
	a, _ := b.bit.Page(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if strings.Contains(string(d), "muy-secreta") || strings.Contains(string(j), "muy-secreta") || !strings.Contains(string(j), "TPLINK_CONTRASENA") || !strings.Contains(string(j), "conectores migrados") {
		t.Fatal(string(d), string(j))
	}
	// El recolector ya lo armó con este bloque: al día.
	changed := x.Changed
	b.re.connectors = []collector.ConnectorState{{ID: "tplink", State: "corre", Missing: []string{}, Block: &changed, Armed: &changed}}
	var cs []struct {
		Id     string
		Reload struct {
			State string
			Armed *time.Time
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/ajustes/conectores", role: "admin"}, &cs)
	for _, c := range cs {
		if c.Id == "tplink" && (c.Reload.State != "al_dia" || c.Reload.Armed == nil) || c.Id == "ipp" && c.Reload.State != "pendiente" || c.Id == "host" && c.Reload.State != "pendiente" {
			t.Fatalf("%+v", c)
		}
	}

	for _, c := range []struct {
		rpath   string
		body    map[string]any
		code    int
		keyName string
	}{
		{"tplink", map[string]any{"campos": map[string]any{"tplink.url": "ftp://x"}}, 400, "error.conector.campo"},
		{"tplink", map[string]any{"campos": map[string]any{"go2rtc": "unix:/x"}}, 400, "error.conector.de_mas"},
		{"tplink", map[string]any{"campos": map[string]any{}, "secretos": map[string]any{"SW_AUTH": "x"}}, 400, "error.conector.de_mas"},
		{"github", map[string]any{"campos": map[string]any{}}, 404, "error.conector.no_existe"},
	} {
		w := b.ask(req{method: "PUT", rpath: prefix + "/conectores/" + c.rpath + "/bloque", role: "admin", body: c.body})
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.keyName) {
			t.Error(c.rpath, c.body, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "PUT", rpath: prefix + "/conectores/tplink/bloque", role: "lector", body: map[string]any{"campos": map[string]any{}}}); w.Code != 403 {
		t.Fatal(w.Code)
	}

	// Quitar pc: sus secretos MQTT siguen, porque agente (con bloque) los usa; los de tplink se quitan con él.
	b.re.secrets = nil
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/conectores/pc/bloque", role: "admin"}); w.Code != 204 || len(b.re.secrets) != 0 {
		t.Fatal(w.Code, b.re.secrets)
	}
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/conectores/tplink/bloque", role: "admin"}); w.Code != 204 || len(b.re.secrets) != 1 {
		t.Fatal(w.Code, b.re.secrets)
	}
	if s := b.re.secrets[0]; len(s) != 2 || s["TPLINK_USUARIO"] != nil || s["TPLINK_CONTRASENA"] != nil {
		t.Fatal(s)
	}
	b.good(req{method: "GET", rpath: prefix + "/conectores/bloques", role: "admin"}, &l)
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
	// Sin recolector, un secreto no se puede guardar: 409 y el bloque no cambia.
	b.re.err = signing.ErrNoService
	w := b.ask(req{method: "PUT", rpath: prefix + "/conectores/bambu/bloque", role: "admin", body: map[string]any{"campos": map[string]any{"bambu.servidor": "https://192.0.2.8"}, "secretos": map[string]any{"BAMBU_TOKEN": "t"}}})
	if w.Code != 409 || strings.Contains(mustRead(file), "bambu") {
		t.Fatal(w.Code, w.Body)
	}
}

func mustRead(r string) string { d, _ := os.ReadFile(r); return string(d) }

// Probar: el recolector lee una vez; pasado el tope lo dice con su texto; una a la vez la cuida el recolector (429).
func TestTestConnector(t *testing.T) {
	b := newBench(t)
	msg := "La prueba tardó más de 30 s"
	b.re.connectorTest = collector.Test{Error: &msg, Time: true, Read: []collector.Read{}}
	var p struct {
		Ok    bool
		Error string
		Texts map[string]struct{ Key string }
	}
	b.good(req{method: "POST", rpath: prefix + "/conectores/tplink/probar", role: "admin", body: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "c"}}}, &p)
	if p.Ok || p.Error != msg || p.Texts["error"].Key != "error.conector.prueba_tiempo" || !slices.Contains(b.re.requested, "POST /conectores/tplink/probar") {
		t.Fatalf("%+v %v", p, b.re.requested)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/conectores/tplink/probar", role: "admin", body: map[string]any{"campos": map[string]any{"tplink.url": 3}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
	b.re.err = signing.ErrNoService
	if w := b.ask(req{method: "POST", rpath: prefix + "/conectores/ipp/probar", role: "admin", body: map[string]any{"campos": map[string]any{}}}); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
}

// Auditoría 0.2 #1: los secretos guardados solo van al destino guardado. Con otro destino, los obligatorios van en el cuerpo (si no,
// 400 sin abrir nada) y los opcionales que no vienen no se usan.
func TestTestNotSendsSecretsToOtherDestination(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	b.good(req{method: "PUT", rpath: prefix + "/conectores/tplink/bloque", role: "admin", body: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"},
		"secretos": map[string]any{"TPLINK_USUARIO": "u", "TPLINK_CONTRASENA": "guardada"}}}, nil)
	b.re.connectorTest = collector.Test{OK: true, Read: []collector.Read{}}
	test := func(id string, body map[string]any) (int, string) {
		w := b.ask(req{method: "POST", rpath: prefix + "/conectores/" + id + "/probar", role: "admin", body: body})
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		id   string
		body map[string]any
	}{
		{"tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://198.51.100.9"}}},
		{"tplink", map[string]any{"campos": map[string]any{}}}, // sin destino no es el guardado
		{"cisco-ios", map[string]any{"campos": map[string]any{"switch.host": "198.51.100.9"}}},
	} {
		if k, s := test(c.id, c.body); k != 400 || !strings.Contains(s, "error.conector.otro_destino") {
			t.Fatal(c, k, s)
		}
	}
	if len(b.re.tested) != 0 {
		t.Fatal("no se abrió nada:", b.re.tested)
	}
	// Mismo destino: los guardados valen (no se mandan nulos).
	if k, s := test("tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}}); k != 200 || len(b.re.tested) != 1 || b.re.tested[0]["secretos"] != nil && len(b.re.tested[0]["secretos"].(map[string]*string)) != 0 {
		t.Fatal(k, s, b.re.tested)
	}
	// Otro destino con la contraseña en el cuerpo: el usuario guardado (opcional) no viaja.
	if k, s := test("tplink", map[string]any{"campos": map[string]any{"tplink.url": "http://198.51.100.9"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "otra"}}); k != 200 {
		t.Fatal(k, s)
	}
	s := b.re.tested[1]["secretos"].(map[string]*string)
	if u, there := s["TPLINK_USUARIO"]; !there || u != nil || *s["TPLINK_CONTRASENA"] != "otra" {
		t.Fatal(s)
	}
}

// Auditoría 0.2 #5: lo que no pasa la validación al migrar no se pierde en silencio: queda en la bitácora como descartado y su rearme
// dice fallo (el recolector lo trata como sin bloque).
func TestMigrationDroppedRecords(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{"cisco-ios": {"switch.host": "switch.lan"}, "ipp": {"impresora.ip": "192.0.2.6"}}
	var l []struct {
		Id     string
		Fields map[string]any
		Reload struct {
			State string
			Error *string
		}
	}
	b.good(req{method: "GET", rpath: prefix + "/conectores/bloques", role: "admin"}, &l)
	if len(l) != 2 || l[0].Id != "cisco-ios" || l[0].Reload.State != "fallo" || l[0].Reload.Error == nil || !strings.Contains(*l[0].Reload.Error, "switch.host") || l[0].Fields["switch.host"] != "switch.lan" {
		t.Fatalf("%+v", l)
	}
	a, _ := b.bit.Page(ctx, 0, 50)
	j, _ := json.Marshal(a)
	if !strings.Contains(string(j), "descartados: cisco-ios") {
		t.Fatal(string(j))
	}
	// Ponerlo bien lo arregla.
	var x struct{ Reload struct{ State string } }
	b.good(req{method: "PUT", rpath: prefix + "/conectores/cisco-ios/bloque", role: "admin", body: map[string]any{"campos": map[string]any{"switch.host": "192.0.2.1"}}}, &x)
	if x.Reload.State != "pendiente" {
		t.Fatal(x)
	}
}

// Auditoría 0.2 #9: sin estados a medias. Si conectores.json no se puede escribir, los secretos no se mandan.
func TestBlockWithoutStatesToAverages(t *testing.T) {
	b := newBench(t)
	b.re.legacy = map[string]map[string]any{}
	b.good(req{method: "GET", rpath: prefix + "/conectores/bloques", role: "admin"}, nil) // migra: el archivo ya existe
	os.Chmod(b.settings, 0o500)
	defer os.Chmod(b.settings, 0o750)
	w := b.ask(req{method: "PUT", rpath: prefix + "/conectores/tplink/bloque", role: "admin", body: map[string]any{"campos": map[string]any{"tplink.url": "http://192.0.2.7"}, "secretos": map[string]any{"TPLINK_CONTRASENA": "c"}}})
	if w.Code/100 == 2 || len(b.re.secrets) != 0 {
		t.Fatal(w.Code, b.re.secrets)
	}
}

// Audit 0.3 N3: /ajustes/conectores gave the reader the connector's error as is (addresses, users); like /ajustes/fuentes, only the
// admin sees it whole.
func TestConnectorsCapsErrorToViewer(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "bambu", State: "incompleto", Missing: []string{}, Error: "dial tcp 192.0.2.8:8883: usuario-raro rechazado"}}
	if s := b.ask(req{method: "GET", rpath: prefix + "/ajustes/conectores", role: "admin"}).Body.String(); !strings.Contains(s, "192.0.2.8") {
		t.Fatalf("the admin sees it: %.300s", s)
	}
	w := b.ask(req{method: "GET", rpath: prefix + "/ajustes/conectores", role: "lector"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.8") || strings.Contains(w.Body.String(), "usuario-raro") {
		t.Fatalf("%d %.2000s", w.Code, w.Body)
	}
}
