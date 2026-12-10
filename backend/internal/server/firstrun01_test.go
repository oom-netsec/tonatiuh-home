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

// firstBench: a bench whose wizard is still pending, with a fake CA.
func firstBench(t *testing.T) (*bench, string) {
	b := newBench(t)
	d := filepath.Join(b.data, "new")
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
	b.good(req{method: "GET", rpath: prefix + "/first-run"}, &e)
	h := sha256.Sum256(ca)
	if !e.Pending || e.CAFingerprint != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	for range 5 {
		b.ask(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": "ZZZZZZZZ"}})
	}
	w := b.ask(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": c}})
	if w.Code != 429 || w.Header().Get("Retry-After") != "900" {
		t.Fatal("limit", w.Code, w.Header())
	}
	b.passes(15 * time.Minute)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": c}}, &f)
	ends := map[string]any{"token": f.Token, "admin": map[string]any{"user": "duena", "password": "una-contrasena-larga"}, "pin": "24681357", "provider": "Mi Proveedor"}
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: map[string]any{"token": "x" + f.Token, "admin": ends["admin"], "pin": "24681357"}}); w.Code != 401 {
		t.Fatal("someone else's token", w.Code)
	}
	b.ej.down = true
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code != 503 {
		t.Fatal("without executor", w.Code, w.Body)
	}
	b.ej.down = false
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code != 204 {
		t.Fatal("the token was still valid", w.Code, w.Body)
	}
	if b.ej.pinned != "24681357" {
		t.Fatal("the PIN goes to the executor", b.ej.pinned)
	}
	if _, _, err := b.s.Sessions.Login(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "test"); err != nil {
		t.Fatal("the admin account exists", err)
	}
	var aj Settings
	if i, err := os.Stat(filepath.Join(b.settings, SettingsFile)); err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal("in its folder, readable by the collector (group)", i, err)
	}
	d, _ := os.ReadFile(filepath.Join(b.settings, SettingsFile))
	if json.Unmarshal(d, &aj); aj.Language != "en" || !aj.Speed || aj.Provider != "Mi Proveedor" {
		t.Fatal("default language and speed test", aj)
	}
	var pv struct{ Name *string }
	if b.good(req{method: "GET", rpath: prefix + "/operations/provider", role: "viewer"}, &pv); pv.Name == nil || *pv.Name != "Mi Proveedor" {
		t.Fatal(pv)
	}
	b.good(req{method: "GET", rpath: prefix + "/first-run"}, &e)
	if e.Pending {
		t.Fatal("not anymore")
	}
	for _, r := range []string{"/first-run/claim", "/first-run/finish"} {
		if w := b.ask(req{method: "POST", rpath: prefix + r, body: ends}); w.Code != 404 && w.Code != 400 {
			t.Fatal(r, w.Code)
		}
	}
	_ = signing.ErrNoService
}

// The edge's CA can't be read from disk (Caddy keeps it 0600 under another user): it is requested over the internal network.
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
	b.good(req{method: "GET", rpath: prefix + "/first-run"}, &e)
	if h := sha256.Sum256(ca); e.CAFingerprint != hex.EncodeToString(h[:]) {
		t.Fatal(e)
	}
	outage = true
	if w := b.ask(req{method: "GET", rpath: prefix + "/first-run"}); w.Code != 503 {
		t.Fatal("no answer, 503", w.Code)
	}
	s.Close()
	if w := b.ask(req{method: "GET", rpath: prefix + "/first-run"}); w.Code != 503 {
		t.Fatal("no edge, 503", w.Code)
	}
}

// #2: if something fails halfway, retrying with the same token finishes fine (the PIN goes last and what came before is not repeated).
func TestFinishRetries(t *testing.T) {
	b, c := firstBench(t)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": c}}, &f)
	ends := map[string]any{"token": f.Token, "admin": map[string]any{"user": "duena", "password": "una-contrasena-larga"}, "pin": "24681357"}
	os.Chmod(b.settings, 0o500) // the disk fails after the account is created
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code/100 == 2 {
		t.Fatal("it should not have finished", w.Code)
	}
	if b.ej.pinned != "" {
		t.Fatal("the PIN goes last: with a failed step it is not set yet")
	}
	os.Chmod(b.settings, 0o750)
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code != 204 {
		t.Fatal("the retry with the same token finishes", w.Code, w.Body)
	}
	if b.ej.pinned != "24681357" {
		t.Fatal(b.ej.pinned)
	}
	if _, _, err := b.s.Sessions.Login(ctx, "duena", "una-contrasena-larga", "192.0.2.9", "test"); err != nil {
		t.Fatal(err)
	}
}

// Mutant: the PIN was set but saving the finish failed; the retry does not ask for it again (it would give 409) and finishes.
func TestFinishAfterSetPin(t *testing.T) {
	b, c := firstBench(t)
	dir := filepath.Join(b.data, "new")
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": c}}, &f)
	b.ej.err = func(rpath string) error {
		if rpath == "/pin/set" {
			os.Chmod(dir, 0o500) // the first-run disk fails right after the PIN is set
		}
		return nil
	}
	ends := map[string]any{"token": f.Token, "admin": map[string]any{"user": "duena", "password": "una-contrasena-larga"}, "pin": "24681357"}
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code/100 == 2 {
		t.Fatal("it should not have finished", w.Code)
	}
	b.ej.err = nil
	os.Chmod(dir, 0o700)
	if b.ej.pinned != "24681357" {
		t.Fatal("the PIN was set", b.ej.pinned)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: ends}); w.Code != 204 {
		t.Fatal("the retry finishes without setting the PIN again", w.Code, w.Body)
	}
}

// Resume (restart with an admin and no PIN): only the PIN is set; no other account is created.
func TestResumeNotCreatesOtherAccount(t *testing.T) {
	b, c := firstBench(t)
	var f struct{ Token string }
	b.good(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": c}}, &f)
	b.good(req{method: "POST", rpath: prefix + "/first-run/finish", body: map[string]any{"token": f.Token, "admin": map[string]any{"user": "duena", "password": "una-contrasena-larga"}, "pin": "24681357"}}, nil)
	b.ej.pinned = "" // the executor lost the PIN (or never saved it)
	if err := b.s.First.Review(func() (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.data, "new", firstrun.CodeFile))
	b.good(req{method: "POST", rpath: prefix + "/first-run/claim", body: map[string]any{"code": strings.TrimSpace(string(d))}}, &f)
	before, _ := b.s.Sessions.Accounts(ctx)
	if w := b.ask(req{method: "POST", rpath: prefix + "/first-run/finish", body: map[string]any{"token": f.Token, "admin": map[string]any{"user": "otra", "password": "otra-contrasena-larga"}, "pin": "13572468"}}); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if after, _ := b.s.Sessions.Accounts(ctx); len(after) != len(before) || b.ej.pinned != "13572468" {
		t.Fatal("only the PIN", len(before), len(after), b.ej.pinned)
	}
}
