package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/registro"
)

func armar(t *testing.T, cfg string, s map[string]registro.Secreto) ([]recolector.Modulo, map[string]recolector.EstadoConector) {
	t.Helper()
	d := t.TempDir()
	var c config
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		t.Fatal(err)
	}
	c.Almacen = d
	mods, _, _, estados := modulos(slog.New(slog.NewTextHandler(io.Discard, nil)), c, s, casa.Almacen{Carpeta: d})
	r := map[string]recolector.EstadoConector{}
	for _, e := range estados {
		r[e.ID] = e
	}
	return mods, r
}

func TestUnConectorMalNoTumbaALosDemas(t *testing.T) {
	mods, e := armar(t, `{"switch": {"host": "192.0.2.1"}, "bambu": {"servidor": "otro.example:8883"}, "github": {"url": "https://127.0.0.1", "repos": ["org/x"]},
		"fuentesCamaras": {"x": "rtsp://192.0.2.9/a"}}`, map[string]registro.Secreto{"SW_USUARIO": "u", "GITHUB_TOKEN": "t"})
	if len(mods) != 1 || mods[0].Fuente != "github" {
		t.Fatal(mods)
	}
	if x := e["cisco-ios"]; x.Estado != "incompleto" || !slices.Equal(x.Falta, []string{"SW_AUTH", "SW_PRIV"}) || x.Error != "faltan SW_AUTH y SW_PRIV" {
		t.Errorf("%+v", x)
	}
	if x := e["bambu"]; x.Estado != "incompleto" || !slices.Equal(x.Falta, []string{"BAMBU_UID", "BAMBU_SERIE", "BAMBU_TOKEN"}) {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"tapo", "dahua"} { // fuentesCamaras sin go2rtc: los dos, porque son el mismo módulo
		if x := e[id]; x.Estado != "incompleto" || !slices.Equal(x.Falta, []string{"go2rtc"}) || x.Error != "falta go2rtc" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	if x := e["github"]; x.Estado != "corre" || len(x.Falta) != 0 || x.Error != "" {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"cisco-ewc", "ipp", "pc", "upnp", "sondas", "internet", "velocidad", "pi", "syslog"} {
		if e[id].Estado != "apagado" {
			t.Errorf("%s: %+v", id, e[id])
		}
	}
	if len(e) != len(conector.Lista()) {
		t.Error(len(e))
	}
	// lo que falla al armar, con todo lo requerido puesto, también se queda en su conector
	_, e = armar(t, `{"bambu": {"servidor": "otro.example:8883"}}`, map[string]registro.Secreto{"BAMBU_UID": "1", "BAMBU_SERIE": "01S00A000000000", "BAMBU_TOKEN": "t"})
	if x := e["bambu"]; x.Estado != "incompleto" || len(x.Falta) != 0 || !strings.Contains(x.Error, "algo.mqtt.bambulab.com") {
		t.Errorf("%+v", x)
	}
}

func TestCadaModuloLlevaLoDeSuConector(t *testing.T) {
	mods, e := armar(t, configCompleta(t.TempDir()), secretosCompletos)
	for _, m := range mods {
		f, ok := conector.De(m.Conector)
		if !ok || !slices.Contains(f.Fuentes, m.Fuente) || m.LecturaKb != f.Tope.LecturaKb || m.Minimo != time.Duration(f.Tope.MinimoS)*time.Second {
			t.Errorf("%s: %+v", m.Fuente, m)
		}
	}
	for id, x := range e {
		if x.Estado != "corre" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	var ids []string
	for _, f := range conector.Lista() {
		ids = append(ids, f.ID)
	}
	o := slices.Clone(orden)
	slices.Sort(o)
	slices.Sort(ids)
	if !slices.Equal(o, ids) {
		t.Error(orden)
	}
}

// La plantilla de la casa (release/sitio/recolector.json) tal cual, con los secretos que deja tomar_secretos.py: los que «hacen falta» y,
// aparte, también los opcionales. Lo que corría con d2e5770 tiene que seguir corriendo.
func TestLaPlantillaDeLaCasaCorreComoAntes(t *testing.T) {
	d, err := os.ReadFile("../../../release/sitio/recolector.json")
	if err != nil {
		t.Fatal(err)
	}
	var molde map[string]json.RawMessage // como rellenar.py con SWITCHES vacía: sin otros switches, el molde de «switches» se quita
	if err := json.Unmarshal(d, &molde); err != nil {
		t.Fatal(err)
	}
	delete(molde, "switches")
	if d, err = json.Marshal(molde); err != nil {
		t.Fatal(err)
	}
	cfg := os.Expand(string(d), func(v string) string {
		return map[string]string{"IP_SWITCH": "192.0.2.1", "IP_EWC": "192.0.2.2", "HUELLA_EWC": strings.Repeat("ab", 32), "IP_MODEM": "192.0.2.254", "URL_VELOCIDAD": "https://192.0.2.9",
			"UPNP_MODEM": "http://192.0.2.254:5000/desc.xml", "MQTT": "192.0.2.5:1883", "MAC_PC": "00:00:5e:00:53:99", "IP_IMPRESORA": "192.0.2.6", "URL_GITHUB": "https://192.0.2.7",
			"SERVIDOR_BAMBU": "us.mqtt.bambulab.com:8883"}[v]
	})
	hacenFalta := map[string]registro.Secreto{"SW_USUARIO": "u", "SW_AUTH": "autenticacion", "SW_PRIV": "privacidad", "EWC_USUARIO": "u", "EWC_CONTRASENA": "c"}
	todos := maps.Clone(hacenFalta)
	maps.Copy(todos, map[string]registro.Secreto{"GITHUB_TOKEN": "t", "MQTT_USUARIO": "u", "MQTT_CONTRASENA": "c", "BAMBU_UID": "1234567", "BAMBU_SERIE": "01S00A000000000", "BAMBU_TOKEN": "t"})
	_, e := armar(t, cfg, todos)
	for _, f := range conector.Lista() {
		if e[f.ID].Estado != "corre" && f.ID != "tplink" { // tplink: la plantilla de la casa no lo trae todavía (Release, 1.17)
			t.Errorf("con todos: %s %+v", f.ID, e[f.ID])
		}
	}
	_, e = armar(t, cfg, hacenFalta)
	for _, f := range conector.Lista() {
		quiero := "corre"
		if f.ID == "bambu" { // sin sus secretos, antes no arrancaba el recolector; ahora solo él no corre
			quiero = "incompleto"
		}
		if e[f.ID].Estado != quiero && f.ID != "tplink" {
			t.Errorf("con los que hacen falta: %s %+v", f.ID, e[f.ID])
		}
	}
}

// Contrato 1.12: los demás switches se leen aparte, cada uno con su fuente; uno sin sus secretos no deja de leer al principal.
func TestOtrosSwitchesSeLeenCadaUnoConSuFuente(t *testing.T) {
	base := map[string]registro.Secreto{"SW_USUARIO": "u", "SW_AUTH": "autenticacion", "SW_PRIV": "privacidad"}
	todos := maps.Clone(base)
	maps.Copy(todos, map[string]registro.Secreto{"SW_SOTANO_USUARIO": "u", "SW_SOTANO_AUTH": "autenticacion", "SW_SOTANO_PRIV": "privacidad",
		"SW_PATIO_2_USUARIO": "u", "SW_PATIO_2_AUTH": "autenticacion", "SW_PATIO_2_PRIV": "privacidad"})
	cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"clave": "sotano", "host": "192.0.2.3"}, {"clave": "patio-2", "host": "192.0.2.4", "puerto": 1161}]}`
	fuentes := func(mods []recolector.Modulo) (r []string) {
		for _, m := range mods {
			if m.Conector != "cisco-ios" || m.Cada != time.Minute || m.EnVivo != 10*time.Second {
				t.Errorf("%+v", m)
			}
			r = append(r, m.Fuente)
		}
		return r
	}
	mods, e := armar(t, cfg, todos)
	if f := fuentes(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].Estado != "corre" {
		t.Fatal(f, e["cisco-ios"])
	}
	mods, e = armar(t, cfg, base) // sin los suyos: se queda su fuente, y cada lectura dice qué le falta
	if f := fuentes(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].Estado != "corre" {
		t.Fatal(f, e["cisco-ios"])
	}
	if _, err := mods[1].Leer(t.Context(), lectura.Ordenes{}); err == nil || err.Error() != "faltan SW_SOTANO_USUARIO, SW_SOTANO_AUTH y SW_SOTANO_PRIV" {
		t.Error(err)
	}
	// uno mal puesto queda fuera solo él, y el conector dice por qué; el principal y los demás siguen (revisión de 1.12)
	for mal, porque := range map[string]string{
		`{"clave": "ewc", "host": "192.0.2.5"}`:    "ewc",
		`{"clave": "switch", "host": "192.0.2.5"}`: "switch",
		`{"clave": "tplink", "host": "192.0.2.5"}`: "tplink",
		`{"clave": "Sotano", "host": "192.0.2.5"}`: "Sotano",
		`{"clave": "sotano", "host": "192.0.2.6"}`: "sotano", // repetida
		`{"clave": "bodega", "host": ""}`:          "bodega",
		`{"clave": "bodega", "host": "192.0.2.1"}`: "192.0.2.1", // la del principal
		`{"clave": "bodega", "host": "192.0.2.3"}`: "192.0.2.3", // la de otro
	} {
		cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"clave": "sotano", "host": "192.0.2.3"}, ` + mal + `]}`
		mods, e := armar(t, cfg, todos)
		if f := fuentes(mods); !slices.Equal(f, []string{"switch", "sw-sotano"}) || e["cisco-ios"].Estado != "corre" || !strings.Contains(e["cisco-ios"].Error, porque) {
			t.Errorf("%s: %v %+v", mal, f, e["cisco-ios"])
		}
	}
	nueve := `{"switch": {"host": "192.0.2.1"}, "switches": [`
	for i := range 9 {
		nueve += fmt.Sprintf(`{"clave": "s%d", "host": "192.0.2.%d"},`, i, 10+i)
	}
	mods, e = armar(t, strings.TrimSuffix(nueve, ",")+`]}`, todos)
	if len(mods) != 9 || !strings.Contains(e["cisco-ios"].Error, "s8") { // el principal y 8; el noveno fuera
		t.Errorf("%d %+v", len(mods), e["cisco-ios"])
	}
}
