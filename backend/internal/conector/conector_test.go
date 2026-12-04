package conector

import (
	"slices"
	"testing"
)

func TestLaListaEsLaDelContratoEnSuOrden(t *testing.T) {
	l := Lista()
	var ids []string
	for _, f := range l {
		ids = append(ids, f.ID)
		if len(f.Fuentes) == 0 || f.Tope.LecturaKb <= 0 || f.Tope.MinimoS <= 0 || len(f.NoSabe) == 0 || f.Version == "" {
			t.Errorf("%s incompleta: %+v", f.ID, f)
		}
	}
	if want := []string{"cisco-ios", "cisco-ewc", "tapo", "dahua", "onvif", "rtsp", "bambu", "ipp", "pc", "agente", "github", "upnp", "tplink", "sondas", "internet", "velocidad", "pi", "syslog"}; !slices.Equal(ids, want) {
		t.Fatal(ids)
	}
	if f, _ := De("cisco-ewc"); !slices.Equal(f.Escribe, []string{"bloqueos"}) || f.Descubre != "macs" || !slices.Equal(f.Secretos["ejecutor"], []string{"ewc_ed25519", "ewc_usuario", "ewc_host", "ewc_intocables.json"}) {
		t.Fatalf("%+v", f)
	}
	if _, ok := De("otro"); ok {
		t.Fatal("no existe")
	}
}

func TestFaltaNombraLoRequeridoQueNoEsta(t *testing.T) {
	f, _ := De("cisco-ios")
	cfg := map[string]any{"switch": map[string]any{"host": "", "puerto": nil}}
	if got := f.Falta(cfg, map[string]bool{"SW_USUARIO": true}); !slices.Equal(got, []string{"switch.host", "SW_AUTH", "SW_PRIV"}) {
		t.Fatal(got) // switch.puerto es opcional; los de escribir no son de leer
	}
	cfg = map[string]any{"switch": map[string]any{"host": "192.0.2.1"}}
	if got := f.Falta(cfg, map[string]bool{"SW_USUARIO": true, "SW_AUTH": true, "SW_PRIV": true}); len(got) != 0 {
		t.Fatal(got)
	}
	s, _ := De("sondas")
	if got := s.Falta(map[string]any{"sondas": false}, nil); !slices.Equal(got, []string{"sondas"}) {
		t.Fatal(got)
	}
	if got := s.Falta(map[string]any{"sondas": true}, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestCadaFuenteDeQuien(t *testing.T) {
	if got := DeFuente("camaras"); !slices.Equal(got, []string{"tapo", "dahua", "onvif", "rtsp"}) {
		t.Fatal(got)
	}
	if got := DeFuente("vecinos"); !slices.Equal(got, []string{"cisco-ewc"}) {
		t.Fatal(got)
	}
}

// Lo obligatorio para leer es lo que el código de antes de los conectores (d2e5770) exigía al armar: sin eso fallaba y el recolector no
// arrancaba. Lo demás era opcional (el módulo corría y, si algo faltaba, fallaba al leer), y así se queda.
func TestObligatorioEsLoQueElCodigoExigia(t *testing.T) {
	quiero := map[string][]string{
		"cisco-ios": {"switch.host", "SW_USUARIO", "SW_AUTH", "SW_PRIV"}, // snmp.Nuevo
		"cisco-ewc": {"ewc.url", "ewc.huella"},                           // cisco.NuevoEWC; el usuario y la contraseña no se revisaban
		"tapo":      {"go2rtc"},                                          // «fuentesCamaras necesita go2rtc»
		"dahua":     {"go2rtc"},
		"onvif":     {"go2rtc"},
		"rtsp":      {"go2rtc"},
		"bambu":     {"bambu.servidor", "BAMBU_UID", "BAMBU_SERIE", "BAMBU_TOKEN"}, // bambu.NuevaCuenta
		"sondas":    {"sondas"},                                                    // el bloque mismo
		"internet":  {"internet"},
		"tplink":    {"tplink.url", "TPLINK_CONTRASENA"}, // 1.17: sin ellos no entra; el usuario es «admin» si falta
	}
	for _, f := range Lista() {
		if got := f.Requeridos(); !slices.Equal(got, quiero[f.ID]) {
			t.Errorf("%s: %v, quiero %v", f.ID, got, quiero[f.ID])
		}
	}
	g, _ := De("github")
	if got := g.Falta(map[string]any{"github": map[string]any{"url": "https://x"}}, nil); len(got) != 0 {
		t.Error("sin GITHUB_TOKEN corría:", got)
	}
}
