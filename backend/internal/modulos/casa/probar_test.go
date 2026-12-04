package casa

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/onvif/onviffalso"
)

// Probar una cámara antes de darla de alta (1.13): lee lo mismo que se leería, sin guardar nada; solo a los puertos permitidos.
func TestProbarCamara(t *testing.T) {
	video, _ := rtspFalso(t, "lector", "secreto-camara-prueba")
	vh, vp, _ := net.SplitHostPort(video)
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "Principal", Codec: "H264", Ancho: 1920, Alto: 1080}, {Token: "p2", Nombre: "Sub", Codec: "H264", Ancho: 640, Alto: 360}},
		URI:      func(string, string) string { return "rtsp://" + vh + ":" + vp + "/sub" }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	onvifP, _ := strconv.Atoi(p)
	videoP, _ := strconv.Atoi(vp)
	puertos := []int{onvifP, videoP}
	r := Probar(ctx, Prueba{IP: ip, Tipo: "onvif", Puerto: onvifP, Usuario: "lector", Contrasena: "secreto-camara-prueba"}, puertos)
	if !r.OK || r.Modelo != "IPC-1" || r.Version != "V2.1" || r.Serie != "EJ01" || len(r.Perfiles) != 2 || r.Elegido != "p2" || r.Codec != "H264" || r.Motivo != "" {
		t.Fatalf("%+v", r)
	}
	r = Probar(ctx, Prueba{IP: ip, Tipo: "onvif", Puerto: onvifP, Usuario: "lector", Contrasena: "otra"}, puertos)
	if r.OK || r.Motivo != "credencial" {
		t.Fatalf("%+v", r)
	}
	r = Probar(ctx, Prueba{IP: ip, Tipo: "onvif", Puerto: onvifP, Usuario: "lector", Contrasena: "secreto-camara-prueba"}, []int{onvifP}) // su video, en un puerto no permitido
	if r.OK || r.Motivo != "otra_direccion" {
		t.Fatalf("%+v", r)
	}
	ruta := "/sub"
	r = Probar(ctx, Prueba{IP: vh, Tipo: "rtsp", Puerto: videoP, Ruta: &ruta, Usuario: "lector", Contrasena: "secreto-camara-prueba"}, puertos)
	if !r.OK || r.Codec != "H264" || r.Modelo != "" {
		t.Fatalf("%+v", r)
	}
	r = Probar(ctx, Prueba{IP: vh, Tipo: "rtsp", Puerto: 9, Ruta: &ruta, Usuario: "lector", Contrasena: "x"}, puertos) // puerto no permitido: no se intenta
	if r.OK || r.Motivo != "otra_direccion" {
		t.Fatalf("%+v", r)
	}
	for _, mal := range []string{"a\"b", "a\nb", ""} {
		if r := Probar(ctx, Prueba{IP: vh, Tipo: "rtsp", Puerto: videoP, Ruta: &ruta, Usuario: mal, Contrasena: "x"}, puertos); r.OK || r.Motivo != "no_entiendo" {
			t.Errorf("%q: %+v", mal, r)
		}
	}
	// a lo más 10 s en total, aunque la cámara no conteste nunca
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	_, mp, _ := net.SplitHostPort(l.Addr().String())
	muda, _ := strconv.Atoi(mp)
	ini := time.Now()
	ctx2, fin := context.WithTimeout(ctx, 300*time.Millisecond)
	defer fin()
	if r := Probar(ctx2, Prueba{IP: "127.0.0.1", Tipo: "onvif", Puerto: muda, Usuario: "u", Contrasena: "c"}, []int{muda}); r.OK || r.Motivo != "no_contesta" || time.Since(ini) > 2*time.Second {
		t.Errorf("%+v %v", r, time.Since(ini))
	}
	if TopeProbar != 10*time.Second {
		t.Error(TopeProbar)
	}
}

// La prueba viaja del núcleo al recolector en JSON: la contraseña tiene que llegar tal cual (un registro.Secreto llegaría oculto).
func TestPruebaLlevaLaContrasena(t *testing.T) {
	d, _ := json.Marshal(Prueba{IP: "192.0.2.1", Tipo: "onvif", Usuario: "u", Contrasena: "secreto-camara-prueba"})
	var p Prueba
	if json.Unmarshal(d, &p); p.Contrasena != "secreto-camara-prueba" {
		t.Fatal(string(d))
	}
}

// Un aparato hostil que devuelve la contraseña en lo que dice de sí y en la URI: lo que contesta probar no la trae (revisión de 1.13).
func TestProbarContraUnHostil(t *testing.T) {
	const clave = "secreto-camara-hostil"
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: clave, Info: [4]string{clave, "modelo " + clave, clave, clave},
		Perfiles: []onviffalso.Perfil{{Token: clave, Nombre: clave, Codec: clave, Ancho: 1, Alto: 1}},
		URI:      func(h, _ string) string { return "rtsp://lector:" + clave + "@" + h + ":554/" + clave }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	n, _ := strconv.Atoi(p)
	r := Probar(ctx, Prueba{IP: ip, Tipo: "onvif", Puerto: n, Usuario: "lector", Contrasena: clave}, []int{n, 554})
	d, _ := json.Marshal(r)
	if strings.Contains(string(d), clave) {
		t.Fatal(string(d))
	}
	if r.Motivo != "otra_direccion" || r.Fabricante != "‹oculto›" { // la URI con usuario y contraseña no se acepta
		t.Fatalf("%+v", r)
	}
}
