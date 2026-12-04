package firma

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

	"tonatiuh/backend/internal/fallo"
)

var llave = Llave("0123456789abcdef0123456789abcdef")

func TestPideYResponde(t *testing.T) {
	s := filepath.Join(t.TempDir(), "x.sock")
	l, err := Escuchar(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Escuchar(s); err == nil {
		t.Fatal("dos servicios en el mismo socket")
	}
	srv := &http.Server{Handler: Exigir(llave, time.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x map[string]string
		if err := Leer(r, &x); err != nil {
			Responder(w, err)
			return
		}
		if x["a"] == "mal" {
			Responder(w, fallo.Conflicto("ocupado", "Hay otra"))
			return
		}
		Responder(w, map[string]string{"eco": x["a"] + r.URL.Query().Get("q")})
	}))}
	go srv.Serve(l)
	defer srv.Close()
	c := NuevoCliente(s, llave)
	var r map[string]string
	if err := c.Pedir(context.Background(), "POST", "/x?q=z", map[string]string{"a": "hola"}, &r); err != nil || r["eco"] != "holaz" {
		t.Fatal(r, err)
	}
	if f := fallo.De(c.Pedir(context.Background(), "POST", "/x", map[string]string{"a": "mal"}, &r)); f == nil || f.HTTP != 409 || f.Codigo != "ocupado" {
		t.Fatal(f)
	}
	if f := fallo.De(NuevoCliente(s, Llave("otra-llave-otra-llave-otra-llave-")).Pedir(context.Background(), "POST", "/x", map[string]string{}, nil)); f == nil || f.HTTP != 401 {
		t.Fatal("aceptó otra llave", f)
	}
}

func TestNoSeRepiteNiCaducaNiSeAltera(t *testing.T) {
	h := Exigir(llave, time.Now, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	manda := func(t0 time.Time, cuerpo, firmado, unico string) int {
		ts := strconv.FormatInt(t0.Unix(), 10)
		r := httptest.NewRequest("POST", "/a", io.NopCloser(bytes.NewReader([]byte(cuerpo))))
		r.Header.Set(cabecera, ts+" "+unico+" "+llave.suma("POST", "/a", ts, unico, []byte(firmado)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	a := time.Now()
	for i, c := range []struct{ da, w int }{
		{manda(a, "x", "x", "1"), 204}, {manda(a, "x", "x", "1"), 401}, {manda(a, "y", "x", "2"), 401},
		{manda(a.Add(-time.Minute), "x", "x", "3"), 401}, {manda(a.Add(time.Minute), "x", "x", "4"), 401},
	} {
		if c.da != c.w {
			t.Errorf("%d: %d", i, c.da)
		}
	}
}

func TestLlave(t *testing.T) {
	r := filepath.Join(t.TempDir(), "k")
	os.WriteFile(r, llave, 0o644)
	if _, err := LeerLlave(r); err == nil {
		t.Fatal("aceptó una llave que otros pueden leer")
	}
	os.Chmod(r, 0o600)
	if k, err := LeerLlave(r); err != nil || string(k) != string(llave) {
		t.Fatal(err)
	}
	os.WriteFile(r, []byte("corta"), 0o600)
	if _, err := LeerLlave(r); err == nil {
		t.Fatal("aceptó una llave corta")
	}
}

// Mutación firma.go: con el mapa de números únicos lleno de los de la ventana, uno nuevo se rechaza: dejarlo pasar sin recordarlo
// permitiría repetirlo.
func TestUnicosLlenos(t *testing.T) {
	h := Exigir(llave, time.Now, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	manda := func(unico string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/a", nil)
		r.Header.Set(cabecera, ts+" "+unico+" "+llave.suma("POST", "/a", ts, unico, nil))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for i := range maxUnicos {
		if w := manda(strconv.Itoa(i)); w.Code != 204 {
			t.Fatal(i, w.Code)
		}
	}
	if w := manda("otro"); w.Code != 401 || !bytes.Contains(w.Body.Bytes(), []byte("firma_repetida")) {
		t.Fatal(w.Code, w.Body)
	}
}
