package connector

import (
	"slices"
	"testing"
)

func TestListIsOfContractInItsOrder(t *testing.T) {
	l := List()
	var ids []string
	for _, f := range l {
		ids = append(ids, f.ID)
		if len(f.Sources) == 0 || f.Limit.ReadingKb <= 0 || f.Limit.MinS <= 0 || len(f.NotKnows) == 0 || f.Version == "" {
			t.Errorf("%s incompleta: %+v", f.ID, f)
		}
	}
	if want := []string{"cisco-ios", "cisco-ewc", "tapo", "dahua", "onvif", "rtsp", "bambu", "ipp", "pc", "agente", "upnp", "tplink", "sondas", "internet", "velocidad", "host", "descubrimiento", "syslog"}; !slices.Equal(ids, want) {
		t.Fatal(ids)
	}
	if f, _ := De("cisco-ewc"); !slices.Equal(f.Writes, []string{"bloqueos"}) || !slices.Equal(f.Discovers, []string{"macs"}) || !slices.Equal(f.Secrets["ejecutor"], []string{"ewc_ed25519", "ewc_usuario", "ewc_host", "ewc_intocables.json"}) {
		t.Fatalf("%+v", f)
	}
	if _, ok := De("otro"); ok {
		t.Fatal("no existe")
	}
}

func TestMissingRequiredNamesThatNotIs(t *testing.T) {
	f, _ := De("cisco-ios")
	cfg := map[string]any{"switch": map[string]any{"host": "", "puerto": nil}}
	if got := f.Missing(cfg, map[string]bool{"SW_USUARIO": true}); !slices.Equal(got, []string{"switch.host", "SW_AUTH", "SW_PRIV"}) {
		t.Fatal(got) // switch.puerto es opcional; los de escribir no son de leer
	}
	cfg = map[string]any{"switch": map[string]any{"host": "192.0.2.1"}}
	if got := f.Missing(cfg, map[string]bool{"SW_USUARIO": true, "SW_AUTH": true, "SW_PRIV": true}); len(got) != 0 {
		t.Fatal(got)
	}
	s, _ := De("sondas")
	if got := s.Missing(map[string]any{}, nil); len(got) != 0 {
		t.Fatal("de fábrica: sin bloque corre", got)
	}
	if got := s.Missing(map[string]any{"sondas": true}, nil); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestEverySourceOfWho(t *testing.T) {
	if got := FromSource("camaras"); !slices.Equal(got, []string{"tapo", "dahua", "onvif", "rtsp", "descubrimiento"}) {
		t.Fatal(got)
	}
	if got := FromSource("vecinos"); !slices.Equal(got, []string{"cisco-ewc"}) {
		t.Fatal(got)
	}
}

// Lo obligatorio para leer es lo que el conector necesita para armarse; sin eso queda incompleto. Lo demás es opcional (el módulo corre y,
// si algo falta, falla al leer). Los encendidos de fábrica (sondas, internet, host, descubrimiento) no exigen nada.
func TestRequiredIsThatCodeRequired(t *testing.T) {
	want := map[string][]string{
		"cisco-ios": {"switch.host", "SW_USUARIO", "SW_AUTH", "SW_PRIV"}, // snmp.Nuevo
		"cisco-ewc": {"ewc.url", "ewc.huella"},                           // cisco.NuevoEWC; el usuario y la contraseña no se revisaban
		"tapo":      {"go2rtc"},                                          // «fuentesCamaras necesita go2rtc»
		"dahua":     {"go2rtc"},
		"onvif":     {"go2rtc"},
		"rtsp":      {"go2rtc"},
		"bambu":     {"bambu.servidor", "BAMBU_UID", "BAMBU_SERIE", "BAMBU_TOKEN"}, // bambu.NuevaCuenta
		"tplink":    {"tplink.url", "TPLINK_CONTRASENA"},                           // Sin ellos no entra; el usuario es «admin» si falta
	}
	for _, f := range List() {
		if got := f.Required(); !slices.Equal(got, want[f.ID]) {
			t.Errorf("%s: %v, quiero %v", f.ID, got, want[f.ID])
		}
	}
}
