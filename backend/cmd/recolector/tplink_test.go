package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tonatiuh/backend/internal/modulos/tplink/tplinkfalso"
)

// recolector -tplink-una-vez (revisión de 1.17): entra, lee, sale y dice cuántos clientes y si cerró; nada de la contraseña ni de los
// clientes. Usa la misma marca que el módulo: tras una contraseña mala, tampoco entra.
func TestTplinkUnaVez(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "secreta-del-dueño", Clientes: []tplinkfalso.Cliente{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	d := t.TempDir()
	sec := filepath.Join(d, "secretos")
	if err := os.WriteFile(sec, []byte("TPLINK_CONTRASENA=secreta-del-dueño\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(d, "recolector.json")
	if err := os.WriteFile(cfg, []byte(`{"secretos": "`+sec+`", "almacen": "`+d+`", "tplink": {"url": "`+a.URL()+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var w strings.Builder
	if err := tplinkUnaVez(cfg, &w); err != nil || w.String() != "certificación: ninguna\nclientes: 1\nsesión cerrada: sí\n" || a.Entradas != 1 || a.Salidas != 1 {
		t.Fatalf("%v %q", err, w.String())
	}
	if strings.Contains(w.String(), "secreta") {
		t.Fatal(w.String())
	}
	if err := os.WriteFile(sec, []byte("TPLINK_CONTRASENA=mala\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := tplinkUnaVez(cfg, &w); err == nil {
			t.Fatal("con la mala, sin error")
		}
	}
	if n := strings.Count(strings.Join(a.Tocados, " "), "form=login"); n != 2 {
		t.Fatal("la mala se intentó más de una vez:", n)
	}
	if err := tplinkUnaVez(filepath.Join(d, "no-hay"), &w); err == nil {
		t.Fatal("sin configuración, sin error")
	}
}
