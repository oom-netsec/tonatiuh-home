package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/wsd"
)

// Un flujo rtsp u onvif se da de alta y se lee con lo suyo; uno Tapo sale como hoy (sin ruta, puerto ni perfil).
func TestEnrollOfGenericCamera(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct {
		Id      string
		Streams []map[string]any
	}
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Patio", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "rtsp", "canal": nil, "secreto": "falta", "ruta": "/stream1", "puerto": 8554}}}}, &e)
	if len(e.Streams) != 1 || e.Streams[0]["ruta"] != "/stream1" || e.Streams[0]["puerto"] != float64(8554) {
		t.Fatalf("%+v", e)
	}
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Pasillo", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "onvif", "canal": nil, "secreto": "falta", "perfil": "perfil_2"}}}}, &e)
	if e.Streams[0]["perfil"] != "perfil_2" {
		t.Fatalf("%+v", e)
	}
	w := b.ask(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Garaje", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "tapo", "canal": nil, "secreto": "falta"}}}})
	var x struct{ Streams []json.RawMessage }
	json.Unmarshal(w.Body.Bytes(), &x)
	if w.Code != 201 || len(x.Streams) != 1 || strings.Contains(string(x.Streams[0]), "ruta") || strings.Contains(string(x.Streams[0]), "perfil") {
		t.Fatal(w.Code, w.Body)
	}
}

// Probar una cámara: solo a una IP de la casa; lo que contesta el recolector, con su motivo en dos idiomas; la contraseña no vuelve.
func TestTestCamera(t *testing.T) {
	b := newBench(t)
	b.fill()
	body := func(ip string) map[string]any {
		return map[string]any{"ip": ip, "tipo": "onvif", "usuario": "lector", "contrasena": "secreto-camara-prueba"}
	}
	for _, ip := range []string{"8.8.8.8", "10.9.9.9", "127.0.0.1", "192.0.2.0", "192.0.2.255"} {
		if w := b.ask(req{method: "POST", rpath: "/api/v1/camaras/probar", role: "admin", body: body(ip)}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.camara.ip_fuera") {
			t.Errorf("%s: %d %s", ip, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/camaras/probar", role: "admin", body: map[string]any{"ip": "192.0.2.40", "tipo": "rtsp", "ruta": "/s?pwd=x", "usuario": "u", "contrasena": "c"}}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.equipo.ruta_clave") {
		t.Error(w.Code, w.Body)
	}
	if len(b.re.testedOne) != 0 {
		t.Fatal("se probó fuera de la casa o con la clave en la ruta", b.re.testedOne)
	}
	b.re.test = home.Result{Reason: "credencial", Profiles: []home.TestProfile{}, Basic: true}
	var r struct {
		Ok, Basic bool
		Reason    *string
		Texts     map[string]struct{ Key string }
	}
	w := b.ask(req{method: "POST", rpath: "/api/v1/camaras/probar", role: "admin", body: body("192.0.2.40")})
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || r.Ok || !r.Basic || r.Reason == nil || *r.Reason != "La cámara no aceptó el usuario o la contraseña" || r.Texts["motivo"].Key != "camara.prueba.credencial" {
		t.Fatal(w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "secreto-camara-prueba") || len(b.re.testedOne) != 1 || b.re.testedOne[0].Password != "secreto-camara-prueba" {
		t.Fatal(w.Body, b.re.testedOne)
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/camaras/probar", role: "lector", body: body("192.0.2.40")}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// Una prueba a la vez en toda la casa.
func TestTestAToTime(t *testing.T) {
	b := newBench(t)
	b.fill()
	underTest.Lock()
	defer underTest.Unlock()
	w := b.ask(req{method: "POST", rpath: "/api/v1/camaras/probar", role: "admin", body: map[string]any{"ip": "192.0.2.40", "tipo": "onvif", "usuario": "u", "contrasena": "c"}})
	if w.Code != 429 || !strings.Contains(w.Body.String(), "error.camara.probar_uno") {
		t.Fatal(w.Code, w.Body)
	}
}

// Descubrir solo propone: cada una dice si ya es un equipo (por su IP o su MAC).
func TestDiscoveredCameras(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Patio", "tipo": "camara",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.40"}}}}, &e)
	now := time.Now().UTC().Truncate(time.Second)
	b.re.wsd = wsd.Result{Asked: now, Cameras: []wsd.Camera{{IP: "192.0.2.40", Port: 80, Name: "Camara patio", Seen: now}, {IP: "192.0.2.41", Port: 8000, Hardware: "IPC-EJ", Seen: now}}}
	for _, p := range []req{{method: "GET", rpath: "/api/v1/camaras/descubiertas", role: "admin"}, {method: "POST", rpath: "/api/v1/camaras/descubrir", role: "admin"}} {
		var r struct {
			When *time.Time
			Data []struct {
				Ip, Mac, Name, Hardware, Device *string
				Port                            int
			}
		}
		b.good(p, &r)
		if r.When == nil || !r.When.Equal(now) || len(r.Data) != 2 || *r.Data[0].Device != e.Id || *r.Data[0].Name != "Camara patio" || r.Data[0].Hardware != nil ||
			r.Data[1].Device != nil || r.Data[1].Port != 8000 || *r.Data[1].Hardware != "IPC-EJ" {
			t.Errorf("%s: %+v", p.rpath, r)
		}
	}
	b.re.wsd = wsd.Result{}
	var r struct {
		When *time.Time
		Data []any
	}
	b.good(req{method: "GET", rpath: "/api/v1/camaras/descubiertas", role: "admin"}, &r)
	if r.When != nil || r.Data == nil {
		t.Errorf("%+v", r)
	}
}
