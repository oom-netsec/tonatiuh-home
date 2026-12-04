package servidor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	d, _ := os.ReadFile(filepath.Join(b.datos, ArchivoAjustes))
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
