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
		pieces = []map[string]any{{"id": "a", "type": "internet", "width": 1, "height": 1}}
	}
	return map[string]any{"name": name, "pieces": pieces}
}

func TestPanelsOfEveryWho(t *testing.T) {
	b := newBench(t)
	var p api.Panel
	b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "viewer", body: newPanel("Mío")}, &p)
	var j api.Panels
	b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "admin"}, &j)
	if len(j.Panels) != 0 {
		t.Fatal("el admin ve los del lector")
	}
	rpath := "/paneles/" + p.Id.String()
	keeps := map[string]any{"revision": 1, "name": "x", "pieces": []any{}}
	for _, m := range []string{"PUT", "DELETE"} { // ni el admin toca los de otro
		var c any
		if m == "PUT" {
			c = keeps
		}
		if k, _ := b.sessionHow("admin", m, rpath, c); k != 404 {
			t.Error(m, k)
		}
		if k, _ := b.sessionHow("wall", m, rpath, c); k != 403 {
			t.Error(m, k)
		}
	}
	b.good(req{method: "PUT", rpath: "/api/v1" + rpath, role: "viewer", body: keeps}, &p)
	if p.Revision != 2 || p.Name != "x" {
		t.Fatalf("%+v", p)
	}
	if k, c := b.sessionHow("viewer", "PUT", rpath, keeps); k != 409 || !strings.Contains(c, `"current":{`) || !strings.Contains(c, `"revision":2`) {
		t.Error(k, c)
	}
	if k, _ := b.sessionHow("wall", "GET", "/paneles", nil); k != 403 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("viewer", "DELETE", rpath, nil); k != 204 {
		t.Error(k)
	}
}

func TestPanelsOrderAndLimits(t *testing.T) {
	b := newBench(t)
	var l []string
	for i := range 12 {
		var p api.Panel
		b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "viewer", body: newPanel(fmt.Sprint(i))}, &p)
		l = append(l, p.Id.String())
	}
	if k, _ := b.sessionHow("viewer", "POST", "/paneles", newPanel("de más")); k != 409 {
		t.Error(k)
	}
	slices.Reverse(l)
	for name, c := range map[string]map[string]any{"falta uno": {"order": l[1:], "opens": nil}, "repetido": {"order": append(slices.Clone(l[1:]), l[1]), "opens": nil}, "abre ajeno": {"order": l, "opens": "0197a000-0000-7000-8000-000000000001"}} {
		if k, _ := b.sessionHow("viewer", "PUT", "/paneles/order", c); k != 400 {
			t.Error(name, k)
		}
	}
	var j api.Panels
	b.good(req{method: "PUT", rpath: "/api/v1/paneles/order", role: "viewer", body: map[string]any{"order": l, "opens": l[0]}}, &j)
	if j.Panels[0].Name != "11" || j.Opens.String() != l[0] {
		t.Fatalf("%+v", j)
	}
	b.sessionHow("viewer", "DELETE", "/paneles/"+l[0], nil)
	b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "viewer"}, &j)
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
		large = append(large, map[string]any{"id": fmt.Sprint("p", i), "type": "cameras", "width": 1, "height": 1, "cameras": c})
	}
	k1, _ := b.sessionHow("viewer", "PUT", "/paneles/"+l[1], map[string]any{"revision": 1, "name": "g", "pieces": large})
	k2, c := b.sessionHow("viewer", "PUT", "/paneles/"+l[2], map[string]any{"revision": 1, "name": "g", "pieces": large})
	k3, _ := b.sessionHow("viewer", "PUT", "/paneles/"+l[3], map[string]any{"revision": 1, "name": "g", "pieces": large})
	if k1 != 200 || k2 == 200 && k3 == 200 {
		t.Error(k1, k2, k3, c[:min(len(c), 200)])
	}
}

func TestPieces(t *testing.T) {
	b := newBench(t)
	e := "0197a000-0000-7000-8000-000000000001" // no existe: se guarda igual
	z := func(typ string, more map[string]any) map[string]any {
		m := map[string]any{"id": "a", "type": typ, "width": 4, "height": 3}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	for i, c := range []struct {
		p map[string]any
		k int
	}{
		{p: z("cameras", map[string]any{"cameras": []string{"no-existe"}}), k: 201}, {p: z("cameras", nil), k: 400}, {p: z("cameras", map[string]any{"cameras": []string{}}), k: 400},
		{p: z("floorPlan", nil), k: 201}, {p: z("floorPlan", map[string]any{"floor": "pb"}), k: 201}, {p: z("floorPlan", map[string]any{"metric": "x"}), k: 400},
		{p: z("states", map[string]any{"devices": []string{e}}), k: 201}, {p: z("number", map[string]any{"metric": "net.latency"}), k: 201}, {p: z("number", nil), k: 400},
		{p: z("chart", map[string]any{"metric": "net.latency"}), k: 400}, {p: z("chart", map[string]any{"metric": "net.latency", "hours": 24}), k: 201}, {p: z("chart", map[string]any{"metric": "net.latency", "hours": 169}), k: 400},
		{p: z("port", map[string]any{"port": "X1"}), k: 201}, {p: z("presence", map[string]any{"people": []string{e}}), k: 201}, {p: z("serve", map[string]any{"title": "Pendientes"}), k: 201},
		{p: z("html", nil), k: 400}, {p: z("internet", map[string]any{"width": 5}), k: 400}, {p: z("internet", map[string]any{"height": 4}), k: 400}, {p: z("internet", map[string]any{"html": "<b>"}), k: 400}, {p: z("internet", map[string]any{"title": strings.Repeat("x", 41)}), k: 400},
	} {
		if k, r := b.sessionHow("viewer", "POST", "/paneles", newPanel("x", c.p)); k != c.k {
			t.Error(i, k, r)
		}
		var j api.Panels
		b.good(req{method: "GET", rpath: "/api/v1/paneles", role: "viewer"}, &j)
		for _, p := range j.Panels {
			b.sessionHow("viewer", "DELETE", "/paneles/"+p.Id.String(), nil)
		}
	}
	if k, _ := b.sessionHow("viewer", "POST", "/paneles", newPanel("x", z("internet", nil), z("internet", nil))); k != 400 {
		t.Error("dos piezas con el mismo id", k)
	}
	n := newPanel("Dormir")
	n["scene"] = map[string]any{"topic": nil, "cameras": []string{"c-1"}, "icon": "moon"}
	if k, r := b.sessionHow("viewer", "POST", "/paneles", n); k != 201 || !strings.Contains(r, `"topic":null`) {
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
	b.good(req{method: "POST", rpath: "/api/v1/paneles", role: "viewer", body: newPanel("Secreto")}, &del)
	var l api.ListWallKeys200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/settings/paredes", role: "admin"}, &l)
	rpath := "/settings/paredes/" + l[0].Id.String() + "/panel"
	ve := func() string { _, c := b.sessionHow("wall", "GET", "/wall/panel", nil); return c }
	if c := ve(); !strings.Contains(c, `"panel":null`) {
		t.Fatal(c)
	}
	if k, _ := b.sessionHow("admin", "PUT", rpath, map[string]any{"panel": del.Id.String()}); k != 404 {
		t.Error("puso el de otra persona", k)
	}
	if k, _ := b.sessionHow("viewer", "PUT", rpath, map[string]any{"panel": del.Id.String()}); k != 403 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("admin", "PUT", "/settings/paredes/no-es/panel", map[string]any{"panel": nil}); k != 404 {
		t.Error(k)
	}
	if k, _ := b.sessionHow("admin", "PUT", rpath, map[string]any{"panel": mine.Id.String()}); k != 204 {
		t.Fatal(k)
	}
	if c := ve(); !strings.Contains(c, "Sala") || strings.Contains(c, "Secreto") {
		t.Error(c)
	}
	b.good(req{method: "GET", rpath: "/api/v1/settings/paredes", role: "admin"}, &l)
	if l[0].Panel == nil || *l[0].Panel != mine.Id {
		t.Error(l[0])
	}
	for _, role := range []string{"admin", "viewer"} {
		if k, _ := b.sessionHow(role, "GET", "/wall/panel", nil); k != 403 {
			t.Error(role, k)
		}
	}
	notices = nil
	b.sessionHow("admin", "DELETE", "/paneles/"+mine.Id.String(), nil)
	if c := ve(); !strings.Contains(c, `"panel":null`) || len(notices) != 1 || notices[0] != "1 true" {
		t.Error(c, notices)
	}
	// se van con la cuenta
	var us api.ListUsers200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/settings/users", role: "admin"}, &us)
	for _, u := range us {
		if u.Role == "viewer" {
			if w := b.ask(req{method: "DELETE", rpath: "/api/v1/settings/users/" + u.Id.String(), role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 204 {
				t.Fatal(w.Code, w.Body)
			}
			if j, err := b.s.Sets.From(ctx, u.Id.String()); err != nil || len(j.Panels) != 0 {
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
		b.center.PublishOnly("inventory", map[string]any{"object": "panel", "id": panel, "revision": rev}, append(walls, u)...)
	}
	var mine, other, del api.Panel
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "admin", body: newPanel("Sala")}, &mine)
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "admin", body: newPanel("Privado")}, &other)
	b.good(req{method: "POST", rpath: prefix + "/paneles", role: "viewer", body: newPanel("Suyo")}, &del)
	var l api.ListWallKeys200JSONResponse
	b.good(req{method: "GET", rpath: prefix + "/settings/paredes", role: "admin"}, &l)
	if k, r := b.sessionHow("admin", "PUT", "/settings/paredes/"+l[0].Id.String()+"/panel", map[string]any{"panel": mine.Id.String()}); k != 204 {
		t.Fatal(k, r)
	}
	ve := map[string]func() string{}
	for _, role := range []string{"admin", "viewer", "wall"} {
		ve[role] = b.streamOf(role)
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
	save("viewer", del)
	b.center.PublishWithoutWall("scheduledChange", map[string]any{"id": "prog"})
	b.center.Publish("inventory", map[string]any{"object": "end"})
	for role, want := range map[string][4]bool{"admin": {true, true, false, true}, "viewer": {false, false, true, true}, "wall": {true, false, false, false}} {
		for range 400 {
			if strings.Contains(ve[role](), `"fin"`) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		s := ve[role]()
		for i, x := range []string{mine.Id.String(), other.Id.String(), del.Id.String(), "event: programada"} {
			if strings.Contains(s, x) != want[i] {
				t.Error(role, i, s)
			}
		}
	}
}

func TestRepeatedCameras(t *testing.T) {
	b := newBench(t)
	if k, _ := b.sessionHow("viewer", "POST", "/paneles", newPanel("x", map[string]any{"id": "a", "type": "cameras", "width": 1, "height": 1, "cameras": []string{"c1", "c1"}})); k != 400 {
		t.Error(k)
	}
	n := newPanel("x")
	n["scene"] = map[string]any{"topic": nil, "cameras": []string{"c1", "c1"}, "icon": "moon"}
	if k, _ := b.sessionHow("viewer", "POST", "/paneles", n); k != 400 {
		t.Error(k)
	}
}
