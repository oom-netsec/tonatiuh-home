package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
)

func (b *bench) sessionHow(role, method, rpath string, body any) (int, string) {
	b.t.Helper()
	w := b.ask(req{method: method, rpath: "/api/v1" + rpath, role: role, body: body})
	return w.Code, w.Body.String()
}

func newPanel(name string, pieces ...map[string]any) map[string]any {
	if pieces == nil {
		pieces = []map[string]any{{"id": "a", "tipo": "internet", "ancho": 1, "alto": 1}}
	}
	return map[string]any{"nombre": name, "piezas": pieces}
}

func TestPanelsOfEveryWho(t *testing.T) {
	b := newBench(t)
	var p api.Panel
	b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "lector", body: newPanel("Mío")}, &p)
	var j api.Panels
	b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "admin"}, &j)
	if len(j.Panels) != 0 {
		t.Fatal("el admin ve los del lector")
	}
	rpath := "/paneles/" + p.Id.String()
	keeps := map[string]any{"revision": 1, "nombre": "x", "piezas": []any{}}
	for _, m := range []string{"PUT", "DELETE"} { // ni el admin toca los de otro
		var c any
		if m == "PUT" {
			c = keeps
		}
		if k, _ := b.sessionHow("admin", m, rpath, c); k != 404 {
			t.Error(m, k)
		}
		if k, _ := b.sessionHow("pared", m, rpath, c); k != 403 {
			t.Error(m, k)
		}
	}
	b.good(req{method: "PUT", rpath: "/api/v1" + rpath, role: "lector", body: keeps}, &p)
	if p.Revision != 2 || p.Name != "x" {
		t.Fatalf("%+v", p)
	}
	if k, c := b.sessionHow("lector", "PUT", rpath, keeps); k != 409 || !strings.Contains(c, `"actual":{`) || !strings.Contains(c, `"revision":2`) {
		t.Error(k, c)
	}
	if k, _ := b.sessionHow("pared", "GET", "/paneles", nil); k != 403 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("lector", "DELETE", rpath, nil); k != 204 {
		t.Error(k)
	}
}

func TestPanelsOrderAndLimits(t *testing.T) {
	b := newBench(t)
	var l []string
	for i := range 12 {
		var p api.Panel
		b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "lector", body: newPanel(fmt.Sprint(i))}, &p)
		l = append(l, p.Id.String())
	}
	if k, _ := b.sessionHow("lector", "POST", "/paneles", newPanel("de más")); k != 409 {
		t.Error(k)
	}
	slices.Reverse(l)
	for name, c := range map[string]map[string]any{"falta uno": {"orden": l[1:], "abre": nil}, "repetido": {"orden": append(slices.Clone(l[1:]), l[1]), "abre": nil}, "abre ajeno": {"orden": l, "abre": "0197a000-0000-7000-8000-000000000001"}} {
		if k, _ := b.sessionHow("lector", "PUT", "/paneles/orden", c); k != 400 {
			t.Error(name, k)
		}
	}
	var j api.Panels
	b.good(req{method: "PUT", rpath: "/api/v1/paneles/orden", role: "lector", body: map[string]any{"orden": l, "abre": l[0]}}, &j)
	if j.Panels[0].Name != "11" || j.Opens.String() != l[0] {
		t.Fatalf("%+v", j)
	}
	b.sessionHow("lector", "DELETE", "/paneles/"+l[0], nil)
	b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "lector"}, &j)
	if j.Opens != nil || len(j.Panels) != 11 {
		t.Error("abre uno que ya no está")
	}
	// 64 KB entre todos, aunque cada uno quepa
	large := []map[string]any{}
	for i := range 24 {
		c := []string{}
		for k := range 16 {
			c = append(c, fmt.Sprintf("%02d%02d%s", i, k, strings.Repeat("x", 60)))
		}
		large = append(large, map[string]any{"id": fmt.Sprint("p", i), "tipo": "camaras", "ancho": 1, "alto": 1, "camaras": c})
	}
	k1, _ := b.sessionHow("lector", "PUT", "/paneles/"+l[1], map[string]any{"revision": 1, "nombre": "g", "piezas": large})
	k2, c := b.sessionHow("lector", "PUT", "/paneles/"+l[2], map[string]any{"revision": 1, "nombre": "g", "piezas": large})
	k3, _ := b.sessionHow("lector", "PUT", "/paneles/"+l[3], map[string]any{"revision": 1, "nombre": "g", "piezas": large})
	if k1 != 200 || k2 == 200 && k3 == 200 {
		t.Error(k1, k2, k3, c[:min(len(c), 200)])
	}
}

func TestPieces(t *testing.T) {
	b := newBench(t)
	e := "0197a000-0000-7000-8000-000000000001" // no existe: se guarda igual
	z := func(typ string, more map[string]any) map[string]any {
		m := map[string]any{"id": "a", "tipo": typ, "ancho": 4, "alto": 3}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	for i, c := range []struct {
		p map[string]any
		k int
	}{
		{z("camaras", map[string]any{"camaras": []string{"no-existe"}}), 201}, {z("camaras", nil), 400}, {z("camaras", map[string]any{"camaras": []string{}}), 400},
		{z("plano", nil), 201}, {z("plano", map[string]any{"piso": "pb"}), 201}, {z("plano", map[string]any{"metrica": "x"}), 400},
		{z("estados", map[string]any{"equipos": []string{e}}), 201}, {z("cifra", map[string]any{"metrica": "net.latencia"}), 201}, {z("cifra", nil), 400},
		{z("grafica", map[string]any{"metrica": "net.latencia"}), 400}, {z("grafica", map[string]any{"metrica": "net.latencia", "horas": 24}), 201}, {z("grafica", map[string]any{"metrica": "net.latencia", "horas": 169}), 400},
		{z("puerto", map[string]any{"puerto": "X1"}), 201}, {z("presencia", map[string]any{"personas": []string{e}}), 201}, {z("atender", map[string]any{"titulo": "Pendientes"}), 201},
		{z("html", nil), 400}, {z("internet", map[string]any{"ancho": 5}), 400}, {z("internet", map[string]any{"alto": 4}), 400}, {z("internet", map[string]any{"html": "<b>"}), 400}, {z("internet", map[string]any{"titulo": strings.Repeat("x", 41)}), 400},
	} {
		if k, r := b.sessionHow("lector", "POST", "/paneles", newPanel("x", c.p)); k != c.k {
			t.Error(i, k, r)
		}
		var j api.Panels
		b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "lector"}, &j)
		for _, p := range j.Panels {
			b.sessionHow("lector", "DELETE", "/paneles/"+p.Id.String(), nil)
		}
	}
	if k, _ := b.sessionHow("lector", "POST", "/paneles", newPanel("x", z("internet", nil), z("internet", nil))); k != 400 {
		t.Error("dos piezas con el mismo id", k)
	}
	n := newPanel("Dormir")
	n["escena"] = map[string]any{"tema": nil, "camaras": []string{"c-1"}, "icono": "luna"}
	if k, r := b.sessionHow("lector", "POST", "/paneles", n); k != 201 || !strings.Contains(r, `"tema":null`) {
		t.Error(k, r)
	}
}

func TestPanelOfWall(t *testing.T) {
	b := newBench(t)
	var notices []string
	b.s.Sets.Notify = func(u string, walls []string, panel string, _ int) {
		notices = append(notices, fmt.Sprint(len(walls), panel != ""))
	}
	var mine, del api.Panel
	b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "admin", body: newPanel("Sala")}, &mine)
	b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "lector", body: newPanel("Secreto")}, &del)
	var l api.ListWallKeys200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/paredes", role: "admin"}, &l)
	rpath := "/ajustes/paredes/" + l[0].Id.String() + "/panel"
	sees := func() string { _, c := b.sessionHow("pared", "GET", "/pared/panel", nil); return c }
	if c := sees(); !strings.Contains(c, `"panel":null`) {
		t.Fatal(c)
	}
	if k, _ := b.sessionHow("admin", "PUT", rpath, map[string]any{"panel": del.Id.String()}); k != 404 {
		t.Error("puso el de otra persona", k)
	}
	if k, _ := b.sessionHow("lector", "PUT", rpath, map[string]any{"panel": del.Id.String()}); k != 403 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("admin", "PUT", "/ajustes/paredes/no-es/panel", map[string]any{"panel": nil}); k != 404 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("admin", "PUT", rpath, map[string]any{"panel": mine.Id.String()}); k != 204 {
		t.Fatal(k)
	}
	if c := sees(); !strings.Contains(c, "Sala") || strings.Contains(c, "Secreto") {
		t.Error(c)
	}
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/paredes", role: "admin"}, &l)
	if l[0].Panel == nil || *l[0].Panel != mine.Id {
		t.Error(l[0])
	}
	for _, role := range []string{"admin", "lector"} {
		if k, _ := b.sessionHow(role, "GET", "/pared/panel", nil); k != 403 {
			t.Error(role, k)
		}
	}
	notices = nil
	b.sessionHow("admin", "DELETE", "/paneles/"+mine.Id.String(), nil)
	if c := sees(); !strings.Contains(c, `"panel":null`) || len(notices) != 1 || notices[0] != "1 true" {
		t.Error(c, notices)
	}
	// se van con la cuenta
	var us api.ListUsers200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/usuarios", role: "admin"}, &us)
	for _, u := range us {
		if u.Role == "lector" {
			if w := b.ask(req{method: "DELETE", rpath: "/api/v1/ajustes/usuarios/" + u.Id.String(), role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 204 {
				t.Fatal(w.Code, w.Body)
			}
			if j, err := b.s.Sets.De(ctx, u.Id.String()); err != nil || len(j.Panels) != 0 {
				t.Error(j, err)
			}
		}
	}
}

// flujoDe abre los eventos de una sesión; leer dice lo que le ha llegado.
func (b *bench) streamOf(role string) (read func() string) {
	b.t.Helper()
	c, end := context.WithCancel(ctx)
	w := &writer{h: http.Header{}}
	q := httptest.NewRequestWithContext(c, "GET", "http://"+host+prefix+"/eventos", nil)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	q.AddCookie(&http.Cookie{Name: cookie, Value: b.cookie[role]})
	ready := make(chan struct{})
	go func() { defer close(ready); b.h.ServeHTTP(w, q) }()
	b.t.Cleanup(func() { end(); <-ready })
	for range 200 {
		if strings.Contains(w.text(), "retry") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return w.text
}

type writer struct {
	mu sync.Mutex
	h  http.Header
	b  bytes.Buffer
}

func (e *writer) Header() http.Header { return e.h }
func (e *writer) WriteHeader(int)     {}
func (e *writer) Flush()              {}
func (e *writer) Write(d []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.b.Write(d)
}
func (e *writer) text() string { e.mu.Lock(); defer e.mu.Unlock(); return e.b.String() }

// Un panel se avisa solo a su cuenta y a la pared que lo enseña; un programado, a todos menos a la pared.
func TestEventsOfPanels(t *testing.T) {
	b := newBench(t)
	b.s.Sets.Notify = func(u string, walls []string, panel string, rev int) {
		b.center.PublishOnly("inventario", map[string]any{"objeto": "panel", "id": panel, "revision": rev}, append(walls, u)...)
	}
	var mine, other, del api.Panel
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "admin", body: newPanel("Sala")}, &mine)
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "admin", body: newPanel("Privado")}, &other)
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "lector", body: newPanel("Suyo")}, &del)
	var l api.ListWallKeys200JSONResponse
	b.good(req{method: "GET", rpath: prefix + "/ajustes/paredes", role: "admin"}, &l)
	if k, r := b.sessionHow("admin", "PUT", "/ajustes/paredes/"+l[0].Id.String()+"/panel", map[string]any{"panel": mine.Id.String()}); k != 204 {
		t.Fatal(k, r)
	}
	sees := map[string]func() string{}
	for _, role := range []string{"admin", "lector", "pared"} {
		sees[role] = b.streamOf(role)
	}
	save := func(role string, p api.Panel) {
		c := newPanel(p.Name)
		c["revision"] = 1
		if k, r := b.sessionHow(role, "PUT", "/paneles/"+p.Id.String(), c); k != 200 {
			t.Fatal(k, r)
		}
	}
	save("admin", mine)
	save("admin", other)
	save("lector", del)
	b.center.PublishWithoutWall("programada", map[string]any{"id": "prog"})
	b.center.Publish("inventario", map[string]any{"objeto": "fin"})
	for role, want := range map[string][4]bool{"admin": {true, true, false, true}, "lector": {false, false, true, true}, "pared": {true, false, false, false}} {
		for range 400 {
			if strings.Contains(sees[role](), `"fin"`) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		s := sees[role]()
		for i, x := range []string{mine.Id.String(), other.Id.String(), del.Id.String(), "event: programada"} {
			if strings.Contains(s, x) != want[i] {
				t.Error(role, i, s)
			}
		}
	}
}

func TestRepeatedCameras(t *testing.T) {
	b := newBench(t)
	if k, _ := b.sessionHow("lector", "POST", "/paneles", newPanel("x", map[string]any{"id": "a", "tipo": "camaras", "ancho": 1, "alto": 1, "camaras": []string{"c1", "c1"}})); k != 400 {
		t.Error(k)
	}
	n := newPanel("x")
	n["escena"] = map[string]any{"tema": nil, "camaras": []string{"c1", "c1"}, "icono": "luna"}
	if k, _ := b.sessionHow("lector", "POST", "/paneles", n); k != 400 {
		t.Error(k)
	}
}
