package executor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/orders"
)

// What operar.sh ewc (release/pi/ewc.py) leaves, as is: json.dumps(indent=1) with a trailing newline, and user and fingerprint in their own files.
const releaseUntouchables = `[
 {
  "mac": "00:00:5e:00:53:01",
  "why": "esta Pi (eth0)"
 },
 {
  "mac": "00:00:5e:00:53:02",
  "why": "Switch (switch)"
 }
]
`

func TestFormatOfRelease(t *testing.T) {
	w := withWifi(t)
	if err := os.WriteFile(w.c.Untouchables(), []byte(releaseUntouchables), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ewc_ed25519.anterior", "ewc_ed25519.apagada-20261201T000000Z", "ewc_host.anterior"} { // what Release leaves next to it
		if err := os.WriteFile(filepath.Join(w.c.Folder, n), []byte("basura"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.starts()
	v := w.b.View(context.Background(), true)
	if v.State != "ready" || len(v.Missing) != 0 || v.Untouchables == nil || len(*v.Untouchables) != 2 || (*v.Untouchables)[0].Why != "esta Pi (eth0)" || (*v.Untouchables)[0].Name != "" {
		t.Fatalf("%+v", v)
	}
	_, err := w.asks("block", pi)
	w.failure(err, "error.block.untouchable")
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done {
		t.Fatal(err, c)
	}
	// user and fingerprint really come from their files
	if err := os.WriteFile(filepath.Join(w.c.Folder, "ewc_user"), []byte("otro-usuario\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.e.Con(func(e *fakeewc.Controller) { e.User = "tonatiuh-wifi" })
	if c, err := w.asks("unblock", tablet); err != nil || c.Phase != orders.Failed || c.Texts["detail"].Key != "error.controller.key" {
		t.Error("logged in with another user", err, c)
	}
	fakeewc.Write(t, w.c.Folder, "ewc_user", "tonatiuh-wifi\n")
	fakeewc.Write(t, w.c.Folder, "ewc_host", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n")
	w.passes(2 * 60e9)
	if v := w.b.View(context.Background(), true); v.State != "fingerprint" {
		t.Errorf("the fingerprint comes from ewc_host: %+v", v)
	}
	for n, f := range map[string]string{"user": "ewc_user", "fingerprint": "ewc_host", "key": "ewc_ed25519", "untouchables": "ewc_untouchables.json"} {
		x := filepath.Join(w.c.Folder, f)
		if err := os.Rename(x, x+".fuera"); err != nil {
			t.Fatal(err)
		}
		if v := w.b.View(context.Background(), true); v.State != "not_configured" || !slices.Equal(v.Missing, []string{n}) {
			t.Errorf("%s: %+v", n, v)
		}
		if err := os.Rename(x+".fuera", x); err != nil {
			t.Fatal(err)
		}
	}
}

// Only IP_EWC:22: the executor does not connect to just any port.
func TestOnlyPort22(t *testing.T) {
	for d, good := range map[string]bool{"192.168.1.2:22": true, "10.0.0.2:22": true, "192.168.1.2:2222": false, "192.168.1.2:80": false, "8.8.8.8:22": false, "ewc.local:22": false, "192.168.1.2": false, "[fd00::2]:22": false, "": false} {
		f := (controller.Config{Address: d}).Missing()
		if slices.Contains(f, "address") == good {
			t.Error(d, f)
		}
	}
}
