package servidor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/wsd"
)

// Contrato 1.13: un flujo rtsp u onvif se da de alta y se lee con lo suyo; uno Tapo sale como hoy (sin ruta, puerto ni perfil).
func TestAltaDeCamaraGenerica(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct {
		Id     string
		Flujos []map[string]any
	}
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Patio", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "rtsp", "canal": nil, "secreto": "falta", "ruta": "/stream1", "puerto": 8554}}}}, &e)
	if len(e.Flujos) != 1 || e.Flujos[0]["ruta"] != "/stream1" || e.Flujos[0]["puerto"] != float64(8554) {
		t.Fatalf("%+v", e)
	}
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Pasillo", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "onvif", "canal": nil, "secreto": "falta", "perfil": "perfil_2"}}}}, &e)
	if e.Flujos[0]["perfil"] != "perfil_2" {
		t.Fatalf("%+v", e)
	}
	w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Garaje", "tipo": "camara",
		"flujos": []map[string]any{{"tipo": "tapo", "canal": nil, "secreto": "falta"}}}})
	var x struct{ Flujos []json.RawMessage }
	json.Unmarshal(w.Body.Bytes(), &x)
	if w.Code != 201 || len(x.Flujos) != 1 || strings.Contains(string(x.Flujos[0]), "ruta") || strings.Contains(string(x.Flujos[0]), "perfil") {
		t.Fatal(w.Code, w.Body)
	}
}

// Probar una cámara: solo a una IP de la casa; lo que contesta el recolector, con su motivo en dos idiomas; la contraseña no vuelve.
func TestProbarCamara(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	cuerpo := func(ip string) map[string]any {
		return map[string]any{"ip": ip, "tipo": "onvif", "usuario": "lector", "contrasena": "secreto-camara-prueba"}
	}
	for _, ip := range []string{"8.8.8.8", "10.9.9.9", "127.0.0.1", "192.0.2.0", "192.0.2.255"} {
		if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/camaras/probar", rol: "admin", cuerpo: cuerpo(ip)}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.camara.ip_fuera") {
			t.Errorf("%s: %d %s", ip, w.Code, w.Body)
		}
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/camaras/probar", rol: "admin", cuerpo: map[string]any{"ip": "192.0.2.40", "tipo": "rtsp", "ruta": "/s?pwd=x", "usuario": "u", "contrasena": "c"}}); w.Code != 400 || !strings.Contains(w.Body.String(), "error.equipo.ruta_clave") {
		t.Error(w.Code, w.Body)
	}
	if len(b.re.probada) != 0 {
		t.Fatal("se probó fuera de la casa o con la clave en la ruta", b.re.probada)
	}
	b.re.prueba = casa.Resultado{Motivo: "credencial", Perfiles: []casa.PerfilPrueba{}, Basica: true}
	var r struct {
		Ok, Basica bool
		Motivo     *string
		Textos     map[string]struct{ Clave string }
	}
	w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/camaras/probar", rol: "admin", cuerpo: cuerpo("192.0.2.40")})
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 200 || r.Ok || !r.Basica || r.Motivo == nil || *r.Motivo != "La cámara no aceptó el usuario o la contraseña" || r.Textos["motivo"].Clave != "camara.prueba.credencial" {
		t.Fatal(w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "secreto-camara-prueba") || len(b.re.probada) != 1 || b.re.probada[0].Contrasena != "secreto-camara-prueba" {
		t.Fatal(w.Body, b.re.probada)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/camaras/probar", rol: "lector", cuerpo: cuerpo("192.0.2.40")}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// Una prueba a la vez en toda la casa.
func TestProbarUnaALaVez(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	probando.Lock()
	defer probando.Unlock()
	w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/camaras/probar", rol: "admin", cuerpo: map[string]any{"ip": "192.0.2.40", "tipo": "onvif", "usuario": "u", "contrasena": "c"}})
	if w.Code != 429 || !strings.Contains(w.Body.String(), "error.camara.probar_uno") {
		t.Fatal(w.Code, w.Body)
	}
}

// Descubrir solo propone: cada una dice si ya es un equipo (por su IP o su MAC).
func TestCamarasDescubiertas(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Patio", "tipo": "camara",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.40"}}}}, &e)
	ahora := time.Now().UTC().Truncate(time.Second)
	b.re.wsd = wsd.Resultado{Preguntado: ahora, Camaras: []wsd.Camara{{IP: "192.0.2.40", Puerto: 80, Nombre: "Camara patio", Visto: ahora}, {IP: "192.0.2.41", Puerto: 8000, Hardware: "IPC-EJ", Visto: ahora}}}
	for _, p := range []pedido{{metodo: "GET", ruta: "/api/v1/camaras/descubiertas", rol: "admin"}, {metodo: "POST", ruta: "/api/v1/camaras/descubrir", rol: "admin"}} {
		var r struct {
			Cuando *time.Time
			Datos  []struct {
				Ip, Mac, Nombre, Hardware, Equipo *string
				Puerto                            int
			}
		}
		b.bien(p, &r)
		if r.Cuando == nil || !r.Cuando.Equal(ahora) || len(r.Datos) != 2 || *r.Datos[0].Equipo != e.Id || *r.Datos[0].Nombre != "Camara patio" || r.Datos[0].Hardware != nil ||
			r.Datos[1].Equipo != nil || r.Datos[1].Puerto != 8000 || *r.Datos[1].Hardware != "IPC-EJ" {
			t.Errorf("%s: %+v", p.ruta, r)
		}
	}
	b.re.wsd = wsd.Resultado{}
	var r struct {
		Cuando *time.Time
		Datos  []any
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/camaras/descubiertas", rol: "admin"}, &r)
	if r.Cuando != nil || r.Datos == nil {
		t.Errorf("%+v", r)
	}
}
