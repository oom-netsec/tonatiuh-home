package server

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

	"tonatiuh/backend/internal/firstrun"
	"tonatiuh/backend/internal/signing"
)

// primerBanco: un banco cuyo asistente sigue pendiente, con una CA de mentira.
func firstBench(t *testing.T) (*bench, string) {
	b := newBench(t)
	d := filepath.Join(b.data, "nueva")
	os.Mkdir(d, 0o700)
	p, err := firstrun.Open(d, b.now, false)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := os.ReadFile(filepath.Join(d, firstrun.CodeFile))
	b.s.First = p
	return b, strings.TrimSpace(string(c))
}

func TestFirstStart(t *testing.T) {
	b, c := firstBench(t)
	ca := []byte("certificado de mentira")
	os.WriteFile(filepath.Join(b.data, "ca.der"), ca, 0o644)
	b.s.c.CA = filepath.Join(b.data, "ca.der")
	var e struct {
		Pending       bool
		CAFingerprint string
	}
	b.good(req{method: "GET", rpath: prefix + "/primer-arranque"}, &e)
	h := sha256.Sum256(ca)
	if !e.Pending || e.CAFingerprint != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	for range 5 {
		b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": "ZZZZZZZZ"}})
	}
	w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": c}})
	if w.Code != 429 || w.Header().Get("Retry-After") != "900" {
		t.Fatal("tope", w.Code, w.Header())
	}
	b.passes(15 * time.Minute)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": c}}, &f)
	ends := map[string]any{"ficha": f.Token, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357", "proveedor": "Mi Proveedor"}
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: map[string]any{"ficha": "x" + f.Token, "admin": ends["admin"], "pin": "24681357"}}); w.Code != 401 {
		t.Fatal("ficha ajena", w.Code)
	}
	b.eg.down = true
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code != 503 {
		t.Fatal("sin ejecutor", w.Code, w.Body)
	}
	b.eg.down = false
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code != 204 {
		t.Fatal("la ficha seguía valiendo", w.Code, w.Body)
	}
	if b.eg.pinned != "24681357" {
		t.Fatal("el PIN va al ejecutor", b.eg.pinned)
	}
	if _, _, err := b.s.Sessions.Login(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "prueba"); err != nil {
		t.Fatal("la cuenta admin existe", err)
	}
	var aj Settings
	if i, err := os.Stat(filepath.Join(b.settings, SettingsFile)); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal("en su carpeta, legible por el recolector (grupo)", i, err)
	}
	d, _ := os.ReadFile(filepath.Join(b.settings, SettingsFile))
	if json.Unmarshal(d, &aj); aj.Language != "en" || !aj.Speed || aj.Provider != "Mi Proveedor" {
		t.Fatal("idioma y velocidad por omisión", aj)
	}
	var pv struct{ Name *string }
	if b.good(req{method: "GET", rpath: prefix + "/operacion/proveedor", role: "lector"}, &pv); pv.Name == nil || *pv.Name != "Mi Proveedor" {
		t.Fatal(pv)
	}
	b.good(req{method: "GET", rpath: prefix + "/primer-arranque"}, &e)
	if e.Pending {
		t.Fatal("ya no")
	}
	for _, r := range []string{"/primer-arranque/reclamar", "/primer-arranque/terminar"} {
		if w := b.ask(req{method: "POST", rpath: prefix + r, body: ends}); w.Code != 404 && w.Code != 400 {
			t.Fatal(r, w.Code)
		}
	}
	_ = signing.ErrNoService
}

// La CA de la puerta no se puede leer del disco (Caddy la guarda 0600 con otro usuario): se pide por la red interna.
func TestFingerprintCaByUrl(t *testing.T) {
	b := newBench(t)
	ca := []byte("CA de la puerta")
	outage := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if outage || r.URL.Path != "/ca.crt" {
			w.WriteHeader(502)
			return
		}
		w.Write(ca)
	}))
	defer s.Close()
	b.s.c.CA = s.URL + "/ca.crt"
	var e struct{ CAFingerprint string }
	b.good(req{method: "GET", rpath: prefix + "/primer-arranque"}, &e)
	if h := sha256.Sum256(ca); e.CAFingerprint != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	outage = true
	if w := b.ask(req{method: "GET", rpath: prefix + "/primer-arranque"}); w.Code != 503 {
		t.Fatal("sin respuesta, 503", w.Code)
	}
	s.Close()
	if w := b.ask(req{method: "GET", rpath: prefix + "/primer-arranque"}); w.Code != 503 {
		t.Fatal("sin puerta, 503", w.Code)
	}
}

// #2: si algo falla a la mitad, reintentar con la misma ficha termina bien (el PIN va al final y lo de antes no se repite).
func TestFinishRetries(t *testing.T) {
	b, c := firstBench(t)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": c}}, &f)
	ends := map[string]any{"ficha": f.Token, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}
	os.Chmod(b.settings, 0o500) // el disco falla después de crear la cuenta
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code/100 == 2 {
		t.Fatal("no debió terminar", w.Code)
	}
	if b.eg.pinned != "" {
		t.Fatal("el PIN va al final: con un paso fallido todavía no se fija")
	}
	os.Chmod(b.settings, 0o750)
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code != 204 {
		t.Fatal("el reintento con la misma ficha termina", w.Code, w.Body)
	}
	if b.eg.pinned != "24681357" {
		t.Fatal(b.eg.pinned)
	}
	if _, _, err := b.s.Sessions.Login(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "prueba"); err != nil {
		t.Fatal(err)
	}
}

// Mutante: el PIN se fijó pero falló guardar el cierre; el reintento no lo vuelve a pedir (daría 409) y termina.
func TestFinishAfterSetPin(t *testing.T) {
	b, c := firstBench(t)
	dir := filepath.Join(b.data, "nueva")
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": c}}, &f)
	b.eg.err = func(rpath string) error {
		if rpath == "/pin/fijar" {
			os.Chmod(dir, 0o500) // el disco del primer arranque falla justo después de fijar el PIN
		}
		return nil
	}
	ends := map[string]any{"ficha": f.Token, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code/100 == 2 {
		t.Fatal("no debió terminar", w.Code)
	}
	b.eg.err = nil
	os.Chmod(dir, 0o700)
	if b.eg.pinned != "24681357" {
		t.Fatal("el PIN sí se fijó", b.eg.pinned)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: ends}); w.Code != 204 {
		t.Fatal("el reintento termina sin volver a fijar el PIN", w.Code, w.Body)
	}
}

// Reanudar (reinicio con admin y sin PIN): solo se fija el PIN; no se crea otra cuenta.
func TestResumeNotCreatesOtherAccount(t *testing.T) {
	b, c := firstBench(t)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": c}}, &f)
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: map[string]any{"ficha": f.Token, "admin": map[string]any{"usuario": "duena", "contrasena": "una-contrasena-larga"}, "pin": "24681357"}}, nil)
	b.eg.pinned = "" // el ejecutor perdió el PIN (o nunca lo guardó)
	if err := b.s.First.Review(func() (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.data, "nueva", firstrun.CodeFile))
	b.good(req{method: "POST", rpath: prefix + "/primer-arranque/reclamar", body: map[string]any{"codigo": strings.TrimSpace(string(d))}}, &f)
	before, _ := b.s.Sessions.Accounts(ctx)
	if w := b.ask(req{method: "POST", rpath: prefix + "/primer-arranque/terminar", body: map[string]any{"ficha": f.Token, "admin": map[string]any{"usuario": "otra", "contrasena": "otra-contrasena-larga"}, "pin": "13572468"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if after, _ := b.s.Sessions.Accounts(ctx); len(after) != len(before) || b.eg.pinned != "13572468" {
		t.Fatal("solo el PIN", len(before), len(after), b.eg.pinned)
	}
}
