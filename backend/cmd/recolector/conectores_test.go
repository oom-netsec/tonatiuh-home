package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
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
	mods, e := armar(t, `{"switch": {"host": "192.0.2.1"}, "bambu": {"servidor": "otro.example:8883"}, "impresora": {"ip": "192.0.2.6"},
		"fuentesCamaras": {"x": "rtsp://192.0.2.9/a"}}`, map[string]registro.Secreto{"SW_USUARIO": "u"})
	var fuentes []string
	for _, m := range mods {
		fuentes = append(fuentes, m.Fuente)
	}
	if !slices.Contains(fuentes, "impresora") || slices.Contains(fuentes, "switch") || slices.Contains(fuentes, "bambu") {
		t.Fatal(fuentes)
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
	if x := e["ipp"]; x.Estado != "corre" || len(x.Falta) != 0 || x.Error != "" {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"cisco-ewc", "pc", "upnp", "syslog"} {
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

// Contrato 1.12: los demás switches se leen aparte, cada uno con su fuente; uno sin sus secretos no deja de leer al principal.
func TestOtrosSwitchesSeLeenCadaUnoConSuFuente(t *testing.T) {
	base := map[string]registro.Secreto{"SW_USUARIO": "u", "SW_AUTH": "autenticacion", "SW_PRIV": "privacidad"}
	todos := maps.Clone(base)
	maps.Copy(todos, map[string]registro.Secreto{"SW_SOTANO_USUARIO": "u", "SW_SOTANO_AUTH": "autenticacion", "SW_SOTANO_PRIV": "privacidad",
		"SW_PATIO_2_USUARIO": "u", "SW_PATIO_2_AUTH": "autenticacion", "SW_PATIO_2_PRIV": "privacidad"})
	cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"clave": "sotano", "host": "192.0.2.3"}, {"clave": "patio-2", "host": "192.0.2.4", "puerto": 1161}]}`
	fuentes := func(mods []recolector.Modulo) (r []string) {
		for _, m := range mods {
			if m.Conector != "cisco-ios" { // los de fábrica corren siempre
				continue
			}
			if m.Cada != time.Minute || m.EnVivo != 10*time.Second {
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
	if len(fuentes(mods)) != 9 || !strings.Contains(e["cisco-ios"].Error, "s8") { // el principal y 8; el noveno fuera
		t.Errorf("%d %+v", len(mods), e["cisco-ios"])
	}
}

// 0.1: sin configurar nada corren los de fábrica; velocidad, según lo que se contestó en el primer arranque.
func TestEncendidosDeFabrica(t *testing.T) {
	_, e := armar(t, `{}`, nil)
	for _, f := range conector.Lista() {
		quiero := "apagado"
		if slices.Contains([]string{"sondas", "internet", "host", "velocidad", "descubrimiento"}, f.ID) {
			quiero = "corre"
		}
		if e[f.ID].Estado != quiero {
			t.Errorf("%s: %+v", f.ID, e[f.ID])
		}
	}
	mods, _ := armar(t, `{}`, nil)
	for _, m := range mods {
		if m.Fuente == "velocidad" { // antes del primer arranque nadie dijo que sí: no sale a internet
			if x, err := m.Leer(t.Context(), lectura.Ordenes{}); x != nil || err != nil {
				t.Error("sin contestar todavía no mide", x, err)
			}
		}
	}
	d := t.TempDir()
	aj := filepath.Join(d, "ajustes.json")
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":false}`), 0o644)
	if _, e = armar(t, `{"ajustes": "`+aj+`"}`, nil); e["velocidad"].Estado != "apagado" {
		t.Error("dijo que no:", e["velocidad"])
	}
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":true}`), 0o644)
	mods, e = armar(t, `{"ajustes": "`+aj+`"}`, nil)
	if e["velocidad"].Estado != "corre" {
		t.Fatal(e["velocidad"])
	}
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":false}`), 0o644) // lo cambió el asistente con el recolector ya corriendo
	for _, m := range mods {
		if m.Fuente == "velocidad" {
			if x, err := m.Leer(t.Context(), lectura.Ordenes{}); err != nil || x != nil {
				t.Error("no mide si se dijo que no", x, err)
			}
		}
	}
}

// 0.1: descubrimiento lee lo que el descubridor dejó en su socket.
func TestDescubrimientoLeeDelSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/observados" {
			w.WriteHeader(404)
			return
		}
		io.WriteString(w, `{"equipos":[{"ip":"192.0.2.40","mac":"00:00:5e:00:53:a0","nombre":"Laptop 1"}]}`)
	}))
	mods, e := armar(t, `{"descubridor": {"socket": "`+sock+`"}}`, nil)
	if e["descubrimiento"].Estado != "corre" {
		t.Fatal(e["descubrimiento"])
	}
	for _, m := range mods {
		if m.Fuente != lectura.Observados {
			continue
		}
		x, err := m.Leer(t.Context(), lectura.Ordenes{})
		if d, _ := x.(lectura.DatosObservados); err != nil || len(d.Equipos) != 1 || d.Equipos[0].Nombre != "Laptop 1" {
			t.Fatal(x, err)
		}
		return
	}
	t.Fatal("sin módulo de observados")
}
