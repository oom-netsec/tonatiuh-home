package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/wsd"
)

// Instalación nueva, sin importar: no hay prefijo en el inventario, y la red de la casa es la subred que reporta el descubridor. Un
// prefijo importado sigue mandando.
func TestNetworkOfHomeWithoutImport(t *testing.T) {
	b := newBench(t)
	now := time.Now().UTC()
	b.re.wsd = wsd.Result{Asked: now, Cameras: []wsd.Camera{{IP: "192.0.2.40", Port: 80, Seen: now}, {IP: "198.51.100.5", Port: 80, Seen: now}}}
	discovered := func() string {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: prefix + "/camaras/descubiertas", role: "admin"})
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	test := func(ip string) bool { // ¿se rechaza por estar fuera de la casa?
		t.Helper()
		w := b.ask(req{method: "POST", rpath: prefix + "/camaras/probar", role: "admin", body: map[string]any{"ip": ip, "tipo": "onvif", "usuario": "lector", "contrasena": "secreto-camara-prueba"}})
		return strings.Contains(w.Body.String(), "error.camara.ip_fuera")
	}
	if s := discovered(); strings.Contains(s, "192.0.2.40") {
		t.Fatal("sin red conocida, ninguna:", s)
	}
	b.batch(reading.ObservedSet, reading.ObservedData{Network: "192.0.2.0/24", Devices: []reading.Observed{}}, 0)
	if s := discovered(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("las de la subred del descubridor, y solo esas:", s)
	}
	if !test("198.51.100.5") || test("192.0.2.40") {
		t.Fatal("se prueba lo de la subred y solo eso")
	}
	for _, bad := range []string{"0.0.0.0/0", "basura", ""} { // una que no sirve no borra la buena
		b.batch(reading.ObservedSet, reading.ObservedData{Network: bad, Devices: []reading.Observed{}}, 0)
	}
	if s := discovered(); !strings.Contains(s, "192.0.2.40") {
		t.Fatal("se quedó la última buena:", s)
	}
	b.fill() // importa la red: manda la del inventario
	b.batch(reading.ObservedSet, reading.ObservedData{Network: "198.51.100.0/24", Devices: []reading.Observed{}}, 0)
	if s := discovered(); !strings.Contains(s, "192.0.2.40") || strings.Contains(s, "198.51.100.5") {
		t.Fatal("el prefijo importado manda:", s)
	}
}

// De 0.1 a 0.2: ajustes.json estaba en datos; si en la carpeta de ajustes no hay, se copia (0640, el recolector lo lee por grupo), se
// anota en la bitácora y el viejo se queda. Una sola vez.
func TestSettingsFrom01MoveToTheirFolder(t *testing.T) {
	b := newBench(t)
	old, newer := filepath.Join(b.data, SettingsFile), filepath.Join(b.settings, SettingsFile)
	os.WriteFile(old, []byte(`{"idioma":"en","velocidad":false}`), 0o600)
	if err := b.s.MoveSettings(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := os.ReadFile(newer)
	i, _ := os.Stat(newer)
	if err != nil || string(d) != `{"idioma":"en","velocidad":false}` || i.Mode().Perm() != 0o640 {
		t.Fatal(string(d), err, i)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("el viejo se queda")
	}
	os.WriteFile(old, []byte(`{"idioma":"es"}`), 0o600)
	if err := b.s.MoveSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(newer); string(d) != `{"idioma":"en","velocidad":false}` {
		t.Fatal("con ajustes en su carpeta, no se toca:", string(d))
	}
	a, _ := b.bit.Page(ctx, 0, 50)
	n := 0
	for _, x := range a {
		if x.What == "ajustes movidos" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("un asiento:", n)
	}
}
