package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tonatiuh/backend/internal/logging"
)

var completeSecrets = map[string]logging.Secret{"SW_USUARIO": "u", "SW_AUTH": "autenticacion", "SW_PRIV": "privacidad", "EWC_USUARIO": "u", "EWC_CONTRASENA": "c",
	"MQTT_USUARIO": "u", "MQTT_CONTRASENA": "c", "BAMBU_UID": "1234567", "BAMBU_SERIE": "01S00A000000000", "BAMBU_TOKEN": "t", "TPLINK_CONTRASENA": "c"}

func completeConfig(d string) string {
	return `{"modem": "127.0.0.1", "sondas": true, "internet": true, "switch": {"host": "127.0.0.1"}, "ewc": {"url": "https://127.0.0.1", "huella": "` + strings.Repeat("ab", 32) + `"},
		"velocidad": {"url": "https://127.0.0.1"}, "upnp": {"descripcion": "http://127.0.0.1:5000/desc.xml"},
		"computadora": {"broker": "127.0.0.1:1883", "tema": "pc/estado", "mac": "00:00:5e:00:53:99", "campos": {"cpu": "cpu"}},
		"impresora": {"ip": "127.0.0.1", "url": "ipp://127.0.0.1/ipp/print"},
		"host": {"raiz": "/", "disco": "/"}, "bambu": {"servidor": "us.mqtt.bambulab.com:8883"}, "go2rtc": "http://127.0.0.1:1984",
		"syslog": {"escucha": "127.0.0.1:0", "carpeta": "` + filepath.Join(d, "syslog") + `"}, "tplink": {"url": "http://127.0.0.1"}}`
}

// Paridad del paso 2 (conectores): con la configuración completa, el recolector agenda lo mismo que antes, con los mismos ritmos y topes.
// PARIDAD_ESCRIBIR=1 rehace testdata/modulos.txt: solo antes de un cambio que no debe cambiar nada.
func TestParityOfModules(t *testing.T) {
	mods, _ := build(t, completeConfig(t.TempDir()), completeSecrets)
	var b strings.Builder
	for _, m := range mods {
		mode := "leer"
		if m.Run != nil {
			mode = "correr"
		}
		fmt.Fprintf(&b, "%s %s cada=%s envivo=%s tope=%s esperaMax=%s retraso=%s lecturaKb=%d minimo=%s\n", m.Source, mode, m.Every, m.Live, m.Limit, m.MaxWait, m.Delay, m.ReadingKb, m.Min)
	}
	golden := filepath.Join("testdata", "modulos.txt")
	if os.Getenv("PARIDAD_ESCRIBIR") == "1" {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	before, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != b.String() {
		t.Errorf("cambió lo que se agenda:\n--- antes\n%s--- ahora\n%s", before, b.String())
	}
}
