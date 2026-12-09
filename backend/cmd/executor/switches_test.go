package main

import (
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"

	"tonatiuh/backend/internal/executor"
	"tonatiuh/backend/internal/logging"
)

// Los demás switches del ejecutor: uno mal puesto o sin sus secretos se queda solo de lectura y no detiene al ejecutor.
func TestOthersSwitchesOfExecutor(t *testing.T) {
	d := t.TempDir()
	var c config
	c.Journal = filepath.Join(d, "acciones.jsonl")
	c.LAN = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	ip := netip.MustParseAddr("192.0.2.50")
	c.Switch = netip.MustParseAddr("192.0.2.1")
	c.Switches = []otherSwitch{{Key: "sotano", Switch: ip, Protected: filepath.Join(d, "p.json")}, {Key: "bodega", Switch: ip}, {Key: "ewc", Switch: ip},
		{Key: "sotano", Switch: ip}, {Key: "patio", Protected: "x"}, {Key: "tplink", Switch: netip.MustParseAddr("192.0.2.60"), Protected: "x"},
		{Key: "garaje", Switch: ip, Protected: "x"}, {Key: "techo", Switch: c.Switch, Protected: "x"}} // garaje: IP de sotano; techo: la del principal
	s := map[string]logging.Secret{"SW_SOTANO_RW_USUARIO": "u", "SW_SOTANO_RW_AUTH": "autenticacion", "SW_SOTANO_RW_PRIV": "privacidad"}
	for _, k := range []string{"TPLINK", "GARAJE", "TECHO"} {
		s["SW_"+k+"_RW_USUARIO"], s["SW_"+k+"_RW_AUTH"], s["SW_"+k+"_RW_PRIV"] = "u", "autenticacion", "privacidad"
	}
	others, closeFn := buildOthers(c, s, executor.NewGuard("", nil), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer closeFn()
	var keys []string
	for _, or := range others {
		keys = append(keys, or.Key)
	}
	if !slices.Equal(keys, []string{"sotano"}) { // bodega sin secretos ni protegidos; ewc no vale; sotano repetido; patio sin dirección
		t.Fatal(keys)
	}
}
