package main

import (
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"

	"tonatiuh/backend/internal/ejecutor"
	"tonatiuh/backend/internal/registro"
)

// Los demás switches del ejecutor (1.12): uno mal puesto o sin sus secretos se queda solo de lectura y no detiene al ejecutor.
func TestOtrosSwitchesDelEjecutor(t *testing.T) {
	d := t.TempDir()
	var c config
	c.Diario = filepath.Join(d, "acciones.jsonl")
	c.LAN = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	ip := netip.MustParseAddr("192.0.2.50")
	c.Switch = netip.MustParseAddr("192.0.2.1")
	c.Switches = []otroSwitch{{Clave: "sotano", Switch: ip, Protegidos: filepath.Join(d, "p.json")}, {Clave: "bodega", Switch: ip}, {Clave: "ewc", Switch: ip},
		{Clave: "sotano", Switch: ip}, {Clave: "patio", Protegidos: "x"}, {Clave: "tplink", Switch: netip.MustParseAddr("192.0.2.60"), Protegidos: "x"},
		{Clave: "garaje", Switch: ip, Protegidos: "x"}, {Clave: "techo", Switch: c.Switch, Protegidos: "x"}} // garaje: IP de sotano; techo: la del principal
	s := map[string]registro.Secreto{"SW_SOTANO_RW_USUARIO": "u", "SW_SOTANO_RW_AUTH": "autenticacion", "SW_SOTANO_RW_PRIV": "privacidad"}
	for _, k := range []string{"TPLINK", "GARAJE", "TECHO"} {
		s["SW_"+k+"_RW_USUARIO"], s["SW_"+k+"_RW_AUTH"], s["SW_"+k+"_RW_PRIV"] = "u", "autenticacion", "privacidad"
	}
	otros, cerrar := armarOtros(c, s, ejecutor.NuevaGuardia("", nil), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer cerrar()
	var claves []string
	for _, o := range otros {
		claves = append(claves, o.Clave)
	}
	if !slices.Equal(claves, []string{"sotano"}) { // bodega sin secretos ni protegidos; ewc no vale; sotano repetido; patio sin dirección
		t.Fatal(claves)
	}
}
