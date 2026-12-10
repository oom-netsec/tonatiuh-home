package server

import (
	"testing"
)

// With the login slots full, a request with the cookie of a closed session gets 401,
// not 429: the limit only throttles logins.
func TestClosedCookieWithFullSlotIs401(t *testing.T) {
	b := newBench(t)
	b.withLimit = true
	login := func() (int, string) {
		w := b.ask(req{method: "POST", rpath: prefix + "/session", body: map[string]string{"user": "viewer", "password": keyName}})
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
		t.Fatal("the limit didn't fill:", c)
	}
	b.cookie["cerrada"] = first
	if w := b.ask(req{method: "DELETE", rpath: prefix + "/session", role: "cerrada"}); w.Code != 204 {
		t.Fatal("logout:", w.Code, w.Body)
	}
	for _, r := range []string{"/home", "/session", "/devices"} {
		if w := b.ask(req{method: "GET", rpath: prefix + r, role: "cerrada"}); w.Code != 401 {
			t.Errorf("%s with the closed cookie: %d %s", r, w.Code, w.Body)
		}
	}
}
