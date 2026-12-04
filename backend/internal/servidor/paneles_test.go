package servidor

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

func (b *banco) comoSesion(rol, metodo, ruta string, cuerpo any) (int, string) {
	b.t.Helper()
	w := b.pedir(pedido{metodo: metodo, ruta: "/api/v1" + ruta, rol: rol, cuerpo: cuerpo})
	return w.Code, w.Body.String()
}

func panelNuevo(nombre string, piezas ...map[string]any) map[string]any {
	if piezas == nil {
		piezas = []map[string]any{{"id": "a", "tipo": "internet", "ancho": 1, "alto": 1}}
	}
	return map[string]any{"nombre": nombre, "piezas": piezas}
}

func TestPanelesDeCadaQuien(t *testing.T) {
	b := nuevoBanco(t)
	var p api.Panel
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/paneles", rol: "lector", cuerpo: panelNuevo("Mío")}, &p)
	var j api.Paneles
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/paneles", rol: "admin"}, &j)
	if len(j.Paneles) != 0 {
		t.Fatal("el admin ve los del lector")
	}
	ruta := "/paneles/" + p.Id.String()
	guarda := map[string]any{"revision": 1, "nombre": "x", "piezas": []any{}}
	for _, m := range []string{"PUT", "DELETE"} { // ni el admin toca los de otro
		var c any
		if m == "PUT" {
			c = guarda
		}
		if k, _ := b.comoSesion("admin", m, ruta, c); k != 404 {
			t.Error(m, k)
		}
		if k, _ := b.comoSesion("pared", m, ruta, c); k != 403 {
			t.Error(m, k)
		}
	}
	b.bien(pedido{metodo: "PUT", ruta: "/api/v1" + ruta, rol: "lector", cuerpo: guarda}, &p)
	if p.Revision != 2 || p.Nombre != "x" {
		t.Fatalf("%+v", p)
	}
	if k, c := b.comoSesion("lector", "PUT", ruta, guarda); k != 409 || !strings.Contains(c, `"actual":{`) || !strings.Contains(c, `"revision":2`) {
		t.Error(k, c)
	}
	if k, _ := b.comoSesion("pared", "GET", "/paneles", nil); k != 403 {
		t.Error(k)
	}
	if k, _ := b.comoSesion("lector", "DELETE", ruta, nil); k != 204 {
		t.Error(k)
	}
}

func TestPanelesOrdenYTopes(t *testing.T) {
	b := nuevoBanco(t)
	var l []string
	for i := range 12 {
		var p api.Panel
		b.bien(pedido{metodo: "POST", ruta: "/api/v1/paneles", rol: "lector", cuerpo: panelNuevo(fmt.Sprint(i))}, &p)
		l = append(l, p.Id.String())
	}
	if k, _ := b.comoSesion("lector", "POST", "/paneles", panelNuevo("de más")); k != 409 {
		t.Error(k)
	}
	slices.Reverse(l)
	for nombre, c := range map[string]map[string]any{"falta uno": {"orden": l[1:], "abre": nil}, "repetido": {"orden": append(slices.Clone(l[1:]), l[1]), "abre": nil}, "abre ajeno": {"orden": l, "abre": "0197a000-0000-7000-8000-000000000001"}} {
		if k, _ := b.comoSesion("lector", "PUT", "/paneles/orden", c); k != 400 {
			t.Error(nombre, k)
		}
	}
	var j api.Paneles
	b.bien(pedido{metodo: "PUT", ruta: "/api/v1/paneles/orden", rol: "lector", cuerpo: map[string]any{"orden": l, "abre": l[0]}}, &j)
	if j.Paneles[0].Nombre != "11" || j.Abre.String() != l[0] {
		t.Fatalf("%+v", j)
	}
	b.comoSesion("lector", "DELETE", "/paneles/"+l[0], nil)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/paneles", rol: "lector"}, &j)
	if j.Abre != nil || len(j.Paneles) != 11 {
		t.Error("abre uno que ya no está")
	}
	// 64 KB entre todos, aunque cada uno quepa
	grande := []map[string]any{}
	for i := range 24 {
		c := []string{}
		for k := range 16 {
			c = append(c, fmt.Sprintf("%02d%02d%s", i, k, strings.Repeat("x", 60)))
		}
		grande = append(grande, map[string]any{"id": fmt.Sprint("p", i), "tipo": "camaras", "ancho": 1, "alto": 1, "camaras": c})
	}
	k1, _ := b.comoSesion("lector", "PUT", "/paneles/"+l[1], map[string]any{"revision": 1, "nombre": "g", "piezas": grande})
	k2, c := b.comoSesion("lector", "PUT", "/paneles/"+l[2], map[string]any{"revision": 1, "nombre": "g", "piezas": grande})
	k3, _ := b.comoSesion("lector", "PUT", "/paneles/"+l[3], map[string]any{"revision": 1, "nombre": "g", "piezas": grande})
	if k1 != 200 || k2 == 200 && k3 == 200 {
		t.Error(k1, k2, k3, c[:min(len(c), 200)])
	}
}

func TestPiezas(t *testing.T) {
	b := nuevoBanco(t)
	e := "0197a000-0000-7000-8000-000000000001" // no existe: se guarda igual
	z := func(tipo string, mas map[string]any) map[string]any {
		m := map[string]any{"id": "a", "tipo": tipo, "ancho": 4, "alto": 3}
		for k, v := range mas {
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
		if k, r := b.comoSesion("lector", "POST", "/paneles", panelNuevo("x", c.p)); k != c.k {
			t.Error(i, k, r)
		}
		var j api.Paneles
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/paneles", rol: "lector"}, &j)
		for _, p := range j.Paneles {
			b.comoSesion("lector", "DELETE", "/paneles/"+p.Id.String(), nil)
		}
	}
	if k, _ := b.comoSesion("lector", "POST", "/paneles", panelNuevo("x", z("internet", nil), z("internet", nil))); k != 400 {
		t.Error("dos piezas con el mismo id", k)
	}
	n := panelNuevo("Dormir")
	n["escena"] = map[string]any{"tema": nil, "camaras": []string{"c-1"}, "icono": "luna"}
	if k, r := b.comoSesion("lector", "POST", "/paneles", n); k != 201 || !strings.Contains(r, `"tema":null`) {
		t.Error(k, r)
	}
}

func TestPanelDePared(t *testing.T) {
	b := nuevoBanco(t)
	var avisos []string
	b.s.Juegos.Avisar = func(u string, paredes []string, panel string, _ int) {
		avisos = append(avisos, fmt.Sprint(len(paredes), panel != ""))
	}
	var mio, del api.Panel
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/paneles", rol: "admin", cuerpo: panelNuevo("Sala")}, &mio)
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/paneles", rol: "lector", cuerpo: panelNuevo("Secreto")}, &del)
	var l api.ListarLlavesPared200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/paredes", rol: "admin"}, &l)
	ruta := "/ajustes/paredes/" + l[0].Id.String() + "/panel"
	ve := func() string { _, c := b.comoSesion("pared", "GET", "/pared/panel", nil); return c }
	if c := ve(); !strings.Contains(c, `"panel":null`) {
		t.Fatal(c)
	}
	if k, _ := b.comoSesion("admin", "PUT", ruta, map[string]any{"panel": del.Id.String()}); k != 404 {
		t.Error("puso el de otra persona", k)
	}
	if k, _ := b.comoSesion("lector", "PUT", ruta, map[string]any{"panel": del.Id.String()}); k != 403 {
		t.Error(k)
	}
	if k, _ := b.comoSesion("admin", "PUT", "/ajustes/paredes/no-es/panel", map[string]any{"panel": nil}); k != 404 {
		t.Error(k)
	}
	if k, _ := b.comoSesion("admin", "PUT", ruta, map[string]any{"panel": mio.Id.String()}); k != 204 {
		t.Fatal(k)
	}
	if c := ve(); !strings.Contains(c, "Sala") || strings.Contains(c, "Secreto") {
		t.Error(c)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/paredes", rol: "admin"}, &l)
	if l[0].Panel == nil || *l[0].Panel != mio.Id {
		t.Error(l[0])
	}
	for _, rol := range []string{"admin", "lector"} {
		if k, _ := b.comoSesion(rol, "GET", "/pared/panel", nil); k != 403 {
			t.Error(rol, k)
		}
	}
	avisos = nil
	b.comoSesion("admin", "DELETE", "/paneles/"+mio.Id.String(), nil)
	if c := ve(); !strings.Contains(c, `"panel":null`) || len(avisos) != 1 || avisos[0] != "1 true" {
		t.Error(c, avisos)
	}
	// se van con la cuenta
	var us api.ListarUsuarios200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/usuarios", rol: "admin"}, &us)
	for _, u := range us {
		if u.Rol == "lector" {
			if w := b.pedir(pedido{metodo: "DELETE", ruta: "/api/v1/ajustes/usuarios/" + u.Id.String(), rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 204 {
				t.Fatal(w.Code, w.Body)
			}
			if j, err := b.s.Juegos.De(ctx, u.Id.String()); err != nil || len(j.Paneles) != 0 {
				t.Error(j, err)
			}
		}
	}
}

// flujoDe abre los eventos de una sesión; leer dice lo que le ha llegado.
func (b *banco) flujoDe(rol string) (leer func() string) {
	b.t.Helper()
	c, fin := context.WithCancel(ctx)
	w := &escritor{h: http.Header{}}
	q := httptest.NewRequestWithContext(c, "GET", "http://"+host+prefijo+"/eventos", nil)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	q.AddCookie(&http.Cookie{Name: galleta, Value: b.galleta[rol]})
	listo := make(chan struct{})
	go func() { defer close(listo); b.h.ServeHTTP(w, q) }()
	b.t.Cleanup(func() { fin(); <-listo })
	for range 200 {
		if strings.Contains(w.texto(), "retry") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return w.texto
}

type escritor struct {
	mu sync.Mutex
	h  http.Header
	b  bytes.Buffer
}

func (e *escritor) Header() http.Header { return e.h }
func (e *escritor) WriteHeader(int)     {}
func (e *escritor) Flush()              {}
func (e *escritor) Write(d []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.b.Write(d)
}
func (e *escritor) texto() string { e.mu.Lock(); defer e.mu.Unlock(); return e.b.String() }

// Un panel se avisa solo a su cuenta y a la pared que lo enseña; un programado, a todos menos a la pared.
func TestEventosDePaneles(t *testing.T) {
	b := nuevoBanco(t)
	b.s.Juegos.Avisar = func(u string, paredes []string, panel string, rev int) {
		b.centro.PublicarSolo("inventario", map[string]any{"objeto": "panel", "id": panel, "revision": rev}, append(paredes, u)...)
	}
	var mio, otro, del api.Panel
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/paneles", rol: "admin", cuerpo: panelNuevo("Sala")}, &mio)
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/paneles", rol: "admin", cuerpo: panelNuevo("Privado")}, &otro)
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/paneles", rol: "lector", cuerpo: panelNuevo("Suyo")}, &del)
	var l api.ListarLlavesPared200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/paredes", rol: "admin"}, &l)
	if k, r := b.comoSesion("admin", "PUT", "/ajustes/paredes/"+l[0].Id.String()+"/panel", map[string]any{"panel": mio.Id.String()}); k != 204 {
		t.Fatal(k, r)
	}
	ve := map[string]func() string{}
	for _, rol := range []string{"admin", "lector", "pared"} {
		ve[rol] = b.flujoDe(rol)
	}
	guardar := func(rol string, p api.Panel) {
		c := panelNuevo(p.Nombre)
		c["revision"] = 1
		if k, r := b.comoSesion(rol, "PUT", "/paneles/"+p.Id.String(), c); k != 200 {
			t.Fatal(k, r)
		}
	}
	guardar("admin", mio)
	guardar("admin", otro)
	guardar("lector", del)
	b.centro.PublicarSinPared("programada", map[string]any{"id": "prog"})
	b.centro.Publicar("inventario", map[string]any{"objeto": "fin"})
	for rol, quiero := range map[string][4]bool{"admin": {true, true, false, true}, "lector": {false, false, true, true}, "pared": {true, false, false, false}} {
		for range 400 {
			if strings.Contains(ve[rol](), `"fin"`) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		s := ve[rol]()
		for i, x := range []string{mio.Id.String(), otro.Id.String(), del.Id.String(), "event: programada"} {
			if strings.Contains(s, x) != quiero[i] {
				t.Error(rol, i, s)
			}
		}
	}
}

func TestCamarasRepetidas(t *testing.T) {
	b := nuevoBanco(t)
	if k, _ := b.comoSesion("lector", "POST", "/paneles", panelNuevo("x", map[string]any{"id": "a", "tipo": "camaras", "ancho": 1, "alto": 1, "camaras": []string{"c1", "c1"}})); k != 400 {
		t.Error(k)
	}
	n := panelNuevo("x")
	n["escena"] = map[string]any{"tema": nil, "camaras": []string{"c1", "c1"}, "icono": "luna"}
	if k, _ := b.comoSesion("lector", "POST", "/paneles", n); k != 400 {
		t.Error(k)
	}
}
