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

// Lo que deja operar.sh ewc (release/pi/ewc.py), tal cual: json.dumps(indent=1) con un salto al final, y usuario y huella con el suyo.
const releaseUntouchables = `[
 {
  "mac": "00:00:5e:00:53:01",
  "porque": "esta Pi (eth0)"
 },
 {
  "mac": "00:00:5e:00:53:02",
  "porque": "Switch (switch)"
 }
]
`

func TestFormatOfRelease(t *testing.T) {
	w := withWifi(t)
	if err := os.WriteFile(w.c.Untouchables(), []byte(releaseUntouchables), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ewc_ed25519.anterior", "ewc_ed25519.apagada-20261201T000000Z", "ewc_host.anterior"} { // lo que Release deja al lado
		if err := os.WriteFile(filepath.Join(w.c.Folder, n), []byte("basura"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.starts()
	v := w.b.View(context.Background(), true)
	if v.State != "listo" || len(v.Missing) != 0 || v.Untouchables == nil || len(*v.Untouchables) != 2 || (*v.Untouchables)[0].Why != "esta Pi (eth0)" || (*v.Untouchables)[0].Name != "" {
		t.Fatalf("%+v", v)
	}
	_, err := w.asks("bloquear", pi)
	w.failure(err, "error.bloqueo.intocable")
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done {
		t.Fatal(err, c)
	}
	// usuario y huella salen de sus archivos, de verdad
	if err := os.WriteFile(filepath.Join(w.c.Folder, "ewc_usuario"), []byte("otro-usuario\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.e.With(func(e *fakeewc.Controller) { e.User = "tonatiuh-wifi" })
	if c, err := w.asks("desbloquear", tablet); err != nil || c.Phase != orders.Failed || c.Texts["detalle"].Key != "error.controlador.llave" {
		t.Error("entró con otro usuario", err, c)
	}
	fakeewc.Write(t, w.c.Folder, "ewc_usuario", "tonatiuh-wifi\n")
	fakeewc.Write(t, w.c.Folder, "ewc_host", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n")
	w.passes(2 * 60e9)
	if v := w.b.View(context.Background(), true); v.State != "huella" {
		t.Errorf("la huella sale de ewc_host: %+v", v)
	}
	for n, f := range map[string]string{"usuario": "ewc_usuario", "huella": "ewc_host", "llave": "ewc_ed25519", "intocables": "ewc_intocables.json"} {
		x := filepath.Join(w.c.Folder, f)
		if err := os.Rename(x, x+".fuera"); err != nil {
			t.Fatal(err)
		}
		if v := w.b.View(context.Background(), true); v.State != "no_configurado" || !slices.Equal(v.Missing, []string{n}) {
			t.Errorf("%s: %+v", n, v)
		}
		if err := os.Rename(x+".fuera", x); err != nil {
			t.Fatal(err)
		}
	}
}

// Solo IP_EWC:22: el ejecutor no se conecta a cualquier puerto.
func TestOnlyPort22(t *testing.T) {
	for d, good := range map[string]bool{"192.168.1.2:22": true, "10.0.0.2:22": true, "192.168.1.2:2222": false, "192.168.1.2:80": false, "8.8.8.8:22": false, "ewc.local:22": false, "192.168.1.2": false, "[fd00::2]:22": false, "": false} {
		f := (controller.Config{Address: d}).Missing()
		if slices.Contains(f, "direccion") == good {
			t.Error(d, f)
		}
	}
}
