package servidor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/primer"
)

// primerBanco: un banco cuyo asistente sigue pendiente, con una CA de mentira.
func primerBanco(t *testing.T) (*banco, string) {
	b := nuevoBanco(t)
	d := filepath.Join(b.datos, "nueva")
	os.Mkdir(d, 0o700)
	p, err := primer.Abrir(d, b.ahora, false)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := os.ReadFile(filepath.Join(d, primer.ArchivoCodigo))
	b.s.Primer = p
	return b, strings.TrimSpace(string(c))
}

func TestPrimerArranque(t *testing.T) {
	b, c := primerBanco(t)
	ca := []byte("certificado de mentira")
	os.WriteFile(filepath.Join(b.datos, "ca.der"), ca, 0o644)
	b.s.c.CA = filepath.Join(b.datos, "ca.der")
	var e struct {
		Pendiente bool
		HuellaCA  string
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/primer-arranque"}, &e)
	h := sha256.Sum256(ca)
	if !e.Pendiente || e.HuellaCA != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	for range 5 {
		b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": "ZZZZZZZZ"}})
	}
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": c}})
	if w.Code != 429 || w.Header().Get("Retry-After") != "900" {
		t.Fatal("tope", w.Code, w.Header())
	}
	b.pasa(15 * time.Minute)
	var f struct{ Ficha string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": c}}, &f)
	termina := map[string]any{"ficha": f.Ficha, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357", "proveedor": "Mi Proveedor"}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: map[string]any{"ficha": "x" + f.Ficha, "admin": termina["admin"], "pin": "24681357"}}); w.Code != 401 {
		t.Fatal("ficha ajena", w.Code)
	}
	b.ej.caido = true
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code != 503 {
		t.Fatal("sin ejecutor", w.Code, w.Body)
	}
	b.ej.caido = false
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code != 204 {
		t.Fatal("la ficha seguía valiendo", w.Code, w.Body)
	}
	if b.ej.fijado != "24681357" {
		t.Fatal("el PIN va al ejecutor", b.ej.fijado)
	}
	if _, _, err := b.s.Sesiones.Entrar(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "prueba"); err != nil {
		t.Fatal("la cuenta admin existe", err)
	}
	var aj Ajustes
	if i, err := os.Stat(filepath.Join(b.ajustes, ArchivoAjustes)); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal("en su carpeta, legible por el recolector (grupo)", i, err)
	}
	d, _ := os.ReadFile(filepath.Join(b.ajustes, ArchivoAjustes))
	if json.Unmarshal(d, &aj); aj.Idioma != "es" || !aj.Velocidad || aj.Proveedor != "Mi Proveedor" {
		t.Fatal("idioma y velocidad por omisión", aj)
	}
	var pv struct{ Nombre *string }
	if b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/proveedor", rol: "lector"}, &pv); pv.Nombre == nil || *pv.Nombre != "Mi Proveedor" {
		t.Fatal(pv)
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/primer-arranque"}, &e)
	if e.Pendiente {
		t.Fatal("ya no")
	}
	for _, r := range []string{"/primer-arranque/reclamar", "/primer-arranque/terminar"} {
		if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + r, cuerpo: termina}); w.Code != 404 && w.Code != 400 {
			t.Fatal(r, w.Code)
		}
	}
	_ = firma.ErrSinServicio
}

// La CA de la puerta no se puede leer del disco (Caddy la guarda 0600 con otro usuario): se pide por la red interna.
func TestHuellaCAPorURL(t *testing.T) {
	b := nuevoBanco(t)
	ca := []byte("CA de la puerta")
	caida := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if caida || r.URL.Path != "/ca.crt" {
			w.WriteHeader(502)
			return
		}
		w.Write(ca)
	}))
	defer s.Close()
	b.s.c.CA = s.URL + "/ca.crt"
	var e struct{ HuellaCA string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/primer-arranque"}, &e)
	if h := sha256.Sum256(ca); e.HuellaCA != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	caida = true
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/primer-arranque"}); w.Code != 503 {
		t.Fatal("sin respuesta, 503", w.Code)
	}
	s.Close()
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/primer-arranque"}); w.Code != 503 {
		t.Fatal("sin puerta, 503", w.Code)
	}
}

// #2: si algo falla a la mitad, reintentar con la misma ficha termina bien (el PIN va al final y lo de antes no se repite).
func TestTerminarSeReintenta(t *testing.T) {
	b, c := primerBanco(t)
	var f struct{ Ficha string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": c}}, &f)
	termina := map[string]any{"ficha": f.Ficha, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}
	os.Chmod(b.ajustes, 0o500) // el disco falla después de crear la cuenta
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code/100 == 2 {
		t.Fatal("no debió terminar", w.Code)
	}
	if b.ej.fijado != "" {
		t.Fatal("el PIN va al final: con un paso fallido todavía no se fija")
	}
	os.Chmod(b.ajustes, 0o750)
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code != 204 {
		t.Fatal("el reintento con la misma ficha termina", w.Code, w.Body)
	}
	if b.ej.fijado != "24681357" {
		t.Fatal(b.ej.fijado)
	}
	if _, _, err := b.s.Sesiones.Entrar(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "prueba"); err != nil {
		t.Fatal(err)
	}
}

// Mutante: el PIN se fijó pero falló guardar el cierre; el reintento no lo vuelve a pedir (daría 409) y termina.
func TestTerminarTrasFijarElPIN(t *testing.T) {
	b, c := primerBanco(t)
	dir := filepath.Join(b.datos, "nueva")
	var f struct{ Ficha string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": c}}, &f)
	b.ej.err = func(ruta string) error {
		if ruta == "/pin/fijar" {
			os.Chmod(dir, 0o500) // el disco del primer arranque falla justo después de fijar el PIN
		}
		return nil
	}
	termina := map[string]any{"ficha": f.Ficha, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code/100 == 2 {
		t.Fatal("no debió terminar", w.Code)
	}
	b.ej.err = nil
	os.Chmod(dir, 0o700)
	if b.ej.fijado != "24681357" {
		t.Fatal("el PIN sí se fijó", b.ej.fijado)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: termina}); w.Code != 204 {
		t.Fatal("el reintento termina sin volver a fijar el PIN", w.Code, w.Body)
	}
}

// Reanudar (reinicio con admin y sin PIN): solo se fija el PIN; no se crea otra cuenta.
func TestReanudarNoCreaOtraCuenta(t *testing.T) {
	b, c := primerBanco(t)
	var f struct{ Ficha string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": c}}, &f)
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: map[string]any{"ficha": f.Ficha, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}}, nil)
	b.ej.fijado = "" // el ejecutor perdió el PIN (o nunca lo guardó)
	if err := b.s.Primer.Revisar(func() (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.datos, "nueva", primer.ArchivoCodigo))
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/reclamar", cuerpo: map[string]any{"codigo": strings.TrimSpace(string(d))}}, &f)
	antes, _ := b.s.Sesiones.Cuentas(ctx)
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/primer-arranque/terminar", cuerpo: map[string]any{"ficha": f.Ficha, "admin": map[string]any{"usuario": "otra", "contrasena": "otra-contrasena-larga"}, "pin": "13572468"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if despues, _ := b.s.Sesiones.Cuentas(ctx); len(despues) != len(antes) || b.ej.fijado != "13572468" {
		t.Fatal("solo el PIN", len(antes), len(despues), b.ej.fijado)
	}
}
