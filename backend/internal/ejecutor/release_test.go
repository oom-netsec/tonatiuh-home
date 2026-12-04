package ejecutor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"tonatiuh/backend/internal/controlador"
	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/ordenes"
)

// Lo que deja operar.sh ewc (release/pi/ewc.py), tal cual: json.dumps(indent=1) con un salto al final, y usuario y huella con el suyo.
const intocablesDeRelease = `[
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

func TestFormatoDeRelease(t *testing.T) {
	w := conWifi(t)
	if err := os.WriteFile(w.c.Intocables(), []byte(intocablesDeRelease), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ewc_ed25519.anterior", "ewc_ed25519.apagada-20261201T000000Z", "ewc_host.anterior"} { // lo que Release deja al lado
		if err := os.WriteFile(filepath.Join(w.c.Carpeta, n), []byte("basura"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w.arranca()
	v := w.b.Ver(context.Background(), true)
	if v.Estado != "listo" || len(v.Faltan) != 0 || v.Intocables == nil || len(*v.Intocables) != 2 || (*v.Intocables)[0].Porque != "esta Pi (eth0)" || (*v.Intocables)[0].Nombre != "" {
		t.Fatalf("%+v", v)
	}
	_, err := w.pide("bloquear", laPi)
	w.falla(err, "error.bloqueo.intocable")
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha {
		t.Fatal(err, c)
	}
	// usuario y huella salen de sus archivos, de verdad
	if err := os.WriteFile(filepath.Join(w.c.Carpeta, "ewc_usuario"), []byte("otro-usuario\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.e.Con(func(e *ewcfalso.Controlador) { e.Usuario = "tonatiuh-wifi" })
	if c, err := w.pide("desbloquear", tableta); err != nil || c.Fase != ordenes.Fallo || c.Textos["detalle"].Clave != "error.controlador.llave" {
		t.Error("entró con otro usuario", err, c)
	}
	ewcfalso.Escribir(t, w.c.Carpeta, "ewc_usuario", "tonatiuh-wifi\n")
	ewcfalso.Escribir(t, w.c.Carpeta, "ewc_host", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n")
	w.pasa(2 * 60e9)
	if v := w.b.Ver(context.Background(), true); v.Estado != "huella" {
		t.Errorf("la huella sale de ewc_host: %+v", v)
	}
	for n, f := range map[string]string{"usuario": "ewc_usuario", "huella": "ewc_host", "llave": "ewc_ed25519", "intocables": "ewc_intocables.json"} {
		x := filepath.Join(w.c.Carpeta, f)
		if err := os.Rename(x, x+".fuera"); err != nil {
			t.Fatal(err)
		}
		if v := w.b.Ver(context.Background(), true); v.Estado != "no_configurado" || !slices.Equal(v.Faltan, []string{n}) {
			t.Errorf("%s: %+v", n, v)
		}
		if err := os.Rename(x+".fuera", x); err != nil {
			t.Fatal(err)
		}
	}
}

// Solo IP_EWC:22: el ejecutor no se conecta a cualquier puerto.
func TestSoloPuerto22(t *testing.T) {
	for d, bien := range map[string]bool{"192.168.1.2:22": true, "10.0.0.2:22": true, "192.168.1.2:2222": false, "192.168.1.2:80": false, "8.8.8.8:22": false, "ewc.local:22": false, "192.168.1.2": false, "[fd00::2]:22": false, "": false} {
		f := (controlador.Config{Direccion: d}).Faltan()
		if slices.Contains(f, "direccion") == bien {
			t.Error(d, f)
		}
	}
}
