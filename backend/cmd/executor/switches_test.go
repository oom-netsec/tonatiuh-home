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

// The executor's other switches: one set up wrong or without its secrets stays read-only and does not stop the executor.
func TestOthersSwitchesOfExecutor(t *testing.T) {
	d := t.TempDir()
	var c config
	c.Journal = filepath.Join(d, "actions.jsonl")
	c.LAN = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	ip := netip.MustParseAddr("192.0.2.50")
	c.Switch = netip.MustParseAddr("192.0.2.1")
	c.Switches = []otherSwitch{{Key: "sotano", Switch: ip, Protected: filepath.Join(d, "p.json")}, {Key: "bodega", Switch: ip}, {Key: "ewc", Switch: ip},
		{Key: "sotano", Switch: ip}, {Key: "patio", Protected: "x"}, {Key: "tplink", Switch: netip.MustParseAddr("192.0.2.60"), Protected: "x"},
		{Key: "garaje", Switch: ip, Protected: "x"}, {Key: "techo", Switch: c.Switch, Protected: "x"}} // garaje: sotano's IP; techo: the main one's
	s := map[string]logging.Secret{"SW_SOTANO_RW_USER": "u", "SW_SOTANO_RW_AUTH": "authentication", "SW_SOTANO_RW_PRIV": "privacidad"}
	for _, k := range []string{"TPLINK", "GARAJE", "TECHO"} {
		s["SW_"+k+"_RW_USER"], s["SW_"+k+"_RW_AUTH"], s["SW_"+k+"_RW_PRIV"] = "u", "authentication", "privacidad"
	}
	others, closeFn := buildOthers(c, s, executor.NewGuard("", nil), nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer closeFn()
	var keys []string
	for _, o := range others {
		keys = append(keys, o.Key)
	}
	if !slices.Equal(keys, []string{"sotano"}) { // bodega without secrets or protected; ewc is invalid; sotano repeated; patio without an address
		t.Fatal(keys)
	}
}
