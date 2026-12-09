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

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
)

func build(t *testing.T, cfg string, s map[string]logging.Secret) ([]collector.Module, map[string]collector.ConnectorState) {
	t.Helper()
	d := t.TempDir()
	var c config
	if err := json.Unmarshal([]byte(cfg), &c); err != nil {
		t.Fatal(err)
	}
	c.Store = d
	mods, _, _, states := modules(slog.New(slog.NewTextHandler(io.Discard, nil)), c, s, home.Store{Folder: d})
	r := map[string]collector.ConnectorState{}
	for _, e := range states {
		r[e.ID] = e
	}
	return mods, r
}

func TestAConnectorBadNotTombstoneToRest(t *testing.T) {
	mods, e := build(t, `{"switch": {"host": "192.0.2.1"}, "bambu": {"servidor": "otro.example:8883"}, "impresora": {"ip": "192.0.2.6"},
		"fuentesCamaras": {"x": "rtsp://192.0.2.9/a"}}`, map[string]logging.Secret{"SW_USUARIO": "u"})
	var sources []string
	for _, m := range mods {
		sources = append(sources, m.Source)
	}
	if !slices.Contains(sources, "impresora") || slices.Contains(sources, "switch") || slices.Contains(sources, "bambu") {
		t.Fatal(sources)
	}
	if x := e["cisco-ios"]; x.State != "incompleto" || !slices.Equal(x.Missing, []string{"SW_AUTH", "SW_PRIV"}) || x.Error != "faltan SW_AUTH y SW_PRIV" {
		t.Errorf("%+v", x)
	}
	if x := e["bambu"]; x.State != "incompleto" || !slices.Equal(x.Missing, []string{"BAMBU_UID", "BAMBU_SERIE", "BAMBU_TOKEN"}) {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"tapo", "dahua"} { // fuentesCamaras sin go2rtc: los dos, porque son el mismo módulo
		if x := e[id]; x.State != "incompleto" || !slices.Equal(x.Missing, []string{"go2rtc"}) || x.Error != "falta go2rtc" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	if x := e["ipp"]; x.State != "corre" || len(x.Missing) != 0 || x.Error != "" {
		t.Errorf("%+v", x)
	}
	for _, id := range []string{"cisco-ewc", "pc", "upnp", "syslog"} {
		if e[id].State != "apagado" {
			t.Errorf("%s: %+v", id, e[id])
		}
	}
	if len(e) != len(connector.List()) {
		t.Error(len(e))
	}
	// lo que falla al armar, con todo lo requerido puesto, también se queda en su conector
	_, e = build(t, `{"bambu": {"servidor": "otro.example:8883"}}`, map[string]logging.Secret{"BAMBU_UID": "1", "BAMBU_SERIE": "01S00A000000000", "BAMBU_TOKEN": "t"})
	if x := e["bambu"]; x.State != "incompleto" || len(x.Missing) != 0 || !strings.Contains(x.Error, "algo.mqtt.bambulab.com") {
		t.Errorf("%+v", x)
	}
}

func TestEveryModuleCarriesOfItsConnector(t *testing.T) {
	mods, e := build(t, completeConfig(t.TempDir()), completeSecrets)
	for _, m := range mods {
		f, ok := connector.De(m.Connector)
		if !ok || !slices.Contains(f.Sources, m.Source) || m.ReadingKb != f.Limit.ReadingKb || m.Min != time.Duration(f.Limit.MinS)*time.Second {
			t.Errorf("%s: %+v", m.Source, m)
		}
	}
	for id, x := range e {
		if x.State != "corre" {
			t.Errorf("%s: %+v", id, x)
		}
	}
	var ids []string
	for _, f := range connector.List() {
		ids = append(ids, f.ID)
	}
	or := slices.Clone(order)
	slices.Sort(or)
	slices.Sort(ids)
	if !slices.Equal(or, ids) {
		t.Error(order)
	}
}

// Los demás switches se leen aparte, cada uno con su fuente; uno sin sus secretos no deja de leer al principal.
func TestOthersSwitchesReadEveryOneWithItsSource(t *testing.T) {
	base := map[string]logging.Secret{"SW_USUARIO": "u", "SW_AUTH": "autenticacion", "SW_PRIV": "privacidad"}
	all := maps.Clone(base)
	maps.Copy(all, map[string]logging.Secret{"SW_SOTANO_USUARIO": "u", "SW_SOTANO_AUTH": "autenticacion", "SW_SOTANO_PRIV": "privacidad",
		"SW_PATIO_2_USUARIO": "u", "SW_PATIO_2_AUTH": "autenticacion", "SW_PATIO_2_PRIV": "privacidad"})
	cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"clave": "sotano", "host": "192.0.2.3"}, {"clave": "patio-2", "host": "192.0.2.4", "puerto": 1161}]}`
	sources := func(mods []collector.Module) (r []string) {
		for _, m := range mods {
			if m.Connector != "cisco-ios" { // los de fábrica corren siempre
				continue
			}
			if m.Every != time.Minute || m.Live != 10*time.Second {
				t.Errorf("%+v", m)
			}
			r = append(r, m.Source)
		}
		return r
	}
	mods, e := build(t, cfg, all)
	if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].State != "corre" {
		t.Fatal(f, e["cisco-ios"])
	}
	mods, e = build(t, cfg, base) // sin los suyos: se queda su fuente, y cada lectura dice qué le falta
	if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano", "sw-patio-2"}) || e["cisco-ios"].State != "corre" {
		t.Fatal(f, e["cisco-ios"])
	}
	if _, err := mods[1].Read(t.Context(), reading.Orders{}); err == nil || err.Error() != "faltan SW_SOTANO_USUARIO, SW_SOTANO_AUTH y SW_SOTANO_PRIV" {
		t.Error(err)
	}
	// uno mal puesto queda fuera solo él, y el conector dice por qué; el principal y los demás siguen
	for bad, why := range map[string]string{
		`{"clave": "ewc", "host": "192.0.2.5"}`:    "ewc",
		`{"clave": "switch", "host": "192.0.2.5"}`: "switch",
		`{"clave": "tplink", "host": "192.0.2.5"}`: "tplink",
		`{"clave": "Sotano", "host": "192.0.2.5"}`: "Sotano",
		`{"clave": "sotano", "host": "192.0.2.6"}`: "sotano", // repetida
		`{"clave": "bodega", "host": ""}`:          "bodega",
		`{"clave": "bodega", "host": "192.0.2.1"}`: "192.0.2.1", // la del principal
		`{"clave": "bodega", "host": "192.0.2.3"}`: "192.0.2.3", // la de otro
	} {
		cfg := `{"switch": {"host": "192.0.2.1"}, "switches": [{"clave": "sotano", "host": "192.0.2.3"}, ` + bad + `]}`
		mods, e := build(t, cfg, all)
		if f := sources(mods); !slices.Equal(f, []string{"switch", "sw-sotano"}) || e["cisco-ios"].State != "corre" || !strings.Contains(e["cisco-ios"].Error, why) {
			t.Errorf("%s: %v %+v", bad, f, e["cisco-ios"])
		}
	}
	nine := `{"switch": {"host": "192.0.2.1"}, "switches": [`
	for i := range 9 {
		nine += fmt.Sprintf(`{"clave": "s%d", "host": "192.0.2.%d"},`, i, 10+i)
	}
	mods, e = build(t, strings.TrimSuffix(nine, ",")+`]}`, all)
	if len(sources(mods)) != 9 || !strings.Contains(e["cisco-ios"].Error, "s8") { // el principal y 8; el noveno fuera
		t.Errorf("%d %+v", len(mods), e["cisco-ios"])
	}
}

// 0.1: sin configurar nada corren los de fábrica; velocidad, según lo que se contestó en el primer arranque.
func TestOnOfFactory(t *testing.T) {
	_, e := build(t, `{}`, nil)
	for _, f := range connector.List() {
		want := "apagado"
		if slices.Contains([]string{"sondas", "internet", "host", "velocidad", "descubrimiento"}, f.ID) {
			want = "corre"
		}
		if e[f.ID].State != want {
			t.Errorf("%s: %+v", f.ID, e[f.ID])
		}
	}
	mods, _ := build(t, `{}`, nil)
	for _, m := range mods {
		if m.Source == "velocidad" { // antes del primer arranque nadie dijo que sí: no sale a internet
			if x, err := m.Read(t.Context(), reading.Orders{}); x != nil || err != nil {
				t.Error("sin contestar todavía no mide", x, err)
			}
		}
	}
	d := t.TempDir()
	aj := filepath.Join(d, "ajustes.json")
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":false}`), 0o644)
	if _, e = build(t, `{"ajustes": "`+aj+`"}`, nil); e["velocidad"].State != "apagado" {
		t.Error("dijo que no:", e["velocidad"])
	}
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":true}`), 0o644)
	mods, e = build(t, `{"ajustes": "`+aj+`"}`, nil)
	if e["velocidad"].State != "corre" {
		t.Fatal(e["velocidad"])
	}
	os.WriteFile(aj, []byte(`{"idioma":"es","velocidad":false}`), 0o644) // lo cambió el asistente con el recolector ya corriendo
	for _, m := range mods {
		if m.Source == "velocidad" {
			if x, err := m.Read(t.Context(), reading.Orders{}); err != nil || x != nil {
				t.Error("no mide si se dijo que no", x, err)
			}
		}
	}
}

// 0.1: descubrimiento lee lo que el descubridor dejó en su socket.
func TestDiscoveryReadsOfSocket(t *testing.T) {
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
		io.WriteString(w, `{"equipos":[{"ip":"192.0.2.40","mac":"00:00:5e:00:53:a0","nombre":"Equipo 1"}]}`)
	}))
	mods, e := build(t, `{"descubridor": {"socket": "`+sock+`"}}`, nil)
	if e["descubrimiento"].State != "corre" {
		t.Fatal(e["descubrimiento"])
	}
	for _, m := range mods {
		if m.Source != reading.ObservedSet {
			continue
		}
		x, err := m.Read(t.Context(), reading.Orders{})
		if d, _ := x.(reading.ObservedData); err != nil || len(d.Devices) != 1 || d.Devices[0].Name != "Equipo 1" {
			t.Fatal(x, err)
		}
		return
	}
	t.Fatal("sin módulo de observados")
}
