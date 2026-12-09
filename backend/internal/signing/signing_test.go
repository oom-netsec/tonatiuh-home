package signing

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
)

var key = Key("0123456789abcdef0123456789abcdef")

func TestAsksAndResponds(t *testing.T) {
	s := filepath.Join(t.TempDir(), "x.sock")
	l, err := Listen(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(s); err == nil {
		t.Fatal("dos servicios en el mismo socket")
	}
	srv := &http.Server{Handler: Require(key, time.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x map[string]string
		if err := Read(r, &x); err != nil {
			Respond(w, err)
			return
		}
		if x["a"] == "mal" {
			Respond(w, fault.Conflict("ocupado", "Hay otra"))
			return
		}
		Respond(w, map[string]string{"eco": x["a"] + r.URL.Query().Get("q")})
	}))}
	go srv.Serve(l)
	defer srv.Close()
	c := NewClient(s, key)
	var r map[string]string
	if err := c.Request(context.Background(), "POST", "/x?q=z", map[string]string{"a": "hola"}, &r); err != nil || r["eco"] != "holaz" {
		t.Fatal(r, err)
	}
	if f := fault.De(c.Request(context.Background(), "POST", "/x", map[string]string{"a": "mal"}, &r)); f == nil || f.HTTP != 409 || f.Code != "ocupado" {
		t.Fatal(f)
	}
	if f := fault.De(NewClient(s, Key("otra-llave-otra-llave-otra-llave-")).Request(context.Background(), "POST", "/x", map[string]string{}, nil)); f == nil || f.HTTP != 401 {
		t.Fatal("aceptó otra llave", f)
	}
}

func TestNotRepeatsNorExpiresNorTampers(t *testing.T) {
	h := Require(key, time.Now, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	sends := func(t0 time.Time, body, signed, unique string) int {
		ts := strconv.FormatInt(t0.Unix(), 10)
		r := httptest.NewRequest("POST", "/a", io.NopCloser(bytes.NewReader([]byte(body))))
		r.Header.Set(header, ts+" "+unique+" "+key.sum("POST", "/a", ts, unique, []byte(signed)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	a := time.Now()
	for i, c := range []struct{ gives, w int }{
		{sends(a, "x", "x", "1"), 204}, {sends(a, "x", "x", "1"), 401}, {sends(a, "y", "x", "2"), 401},
		{sends(a.Add(-time.Minute), "x", "x", "3"), 401}, {sends(a.Add(time.Minute), "x", "x", "4"), 401},
	} {
		if c.gives != c.w {
			t.Errorf("%d: %d", i, c.gives)
		}
	}
}

func TestKey(t *testing.T) {
	r := filepath.Join(t.TempDir(), "k")
	os.WriteFile(r, key, 0o644)
	if _, err := ReadKey(r); err == nil {
		t.Fatal("aceptó una llave que otros pueden leer")
	}
	os.Chmod(r, 0o600)
	if k, err := ReadKey(r); err != nil || string(k) != string(key) {
		t.Fatal(err)
	}
	os.WriteFile(r, []byte("corta"), 0o600)
	if _, err := ReadKey(r); err == nil {
		t.Fatal("aceptó una llave corta")
	}
}

// Mutación firma.go: con el mapa de números únicos lleno de los de la ventana, uno nuevo se rechaza: dejarlo pasar sin recordarlo
// permitiría repetirlo.
func TestUniqueFull(t *testing.T) {
	h := Require(key, time.Now, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sends := func(unique string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/a", nil)
		r.Header.Set(header, ts+" "+unique+" "+key.sum("POST", "/a", ts, unique, nil))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for i := range maxUnique {
		if w := sends(strconv.Itoa(i)); w.Code != 204 {
			t.Fatal(i, w.Code)
		}
	}
	if w := sends("otro"); w.Code != 401 || !bytes.Contains(w.Body.Bytes(), []byte("firma_repetida")) {
		t.Fatal(w.Code, w.Body)
	}
}
