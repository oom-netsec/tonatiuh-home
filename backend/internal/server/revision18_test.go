package server

import (
	"testing"
)

// Con el cupo de entradas lleno, una petición con la galleta de una sesión ya cerrada da 401,
// no 429: el cupo solo frena el login.
func TestClosedCookieWithFullSlotIs401(t *testing.T) {
	b := newBench(t)
	b.withLimit = true
	login := func() (int, string) {
		w := b.ask(req{method: "POST", rpath: prefix + "/sesion", body: map[string]string{"usuario": "lector", "contrasena": keyName}})
		g := ""
		if c := w.Result().Cookies(); len(c) > 0 {
			g = c[0].Value
		}
		return w.Code, g
	}
	_, first := login()
	for range 30 {
		if c, _ := login(); c == 429 {
			break
		}
	}
	if c, _ := login(); c != 429 {
		t.Fatal("el cupo no se llenó:", c)
	}
	b.cookie["cerrada"] = first
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/sesion", role: "cerrada"}); w.Code != 204 {
		t.Fatal("cerrar:", w.Code, w.Body)
	}
	for _, r := range []string{"/casa", "/sesion", "/equipos"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "cerrada"}); w.Code != 401 {
			t.Errorf("%s con la galleta cerrada: %d %s", r, w.Code, w.Body)
		}
	}
}
