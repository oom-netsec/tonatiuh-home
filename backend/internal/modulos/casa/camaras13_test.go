package casa

import (
	"context"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/onvif/onviffalso"
)

// Contrato 1.13: una cámara rtsp va a go2rtc con su ruta y su puerto, y la viva se toca en ese puerto.
func TestCamaraRTSP(t *testing.T) {
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	var tocados []int
	c := camaras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		tocados = append(tocados, p)
		return 0, nil
	})
	a.Poner(camaraID, Credencial{"u", "secreta"})
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: "192.0.2.10", Tipo: "rtsp", Ruta: "/stream1?x=1", Puerto: 8554, Flujo: camaraID}}}
	x, err := c.Leer(ctx, o)
	if err != nil || g.flujos[camaraID] != "rtsp://u:secreta@192.0.2.10:8554/stream1?x=1" || !x.([]lectura.DatosCamara)[0].OK || !slices.Equal(tocados, []int{8554}) {
		t.Fatal(g.flujos, tocados, err)
	}
	o.Camaras[0].Puerto = 0 // sin él, 554
	c.Leer(ctx, o)
	if g.flujos[camaraID] != "rtsp://u:secreta@192.0.2.10:554/stream1?x=1" {
		t.Fatal(g.flujos)
	}
}

// Una cámara onvif: se le pregunta la URL una vez (no en cada repaso de 15 s), con el perfil de menor resolución si no se pide otro;
// sale su versión, y una que falla no estorba a las demás.
func TestCamaraONVIF(t *testing.T) {
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "Principal", Codec: "H264", Ancho: 1920, Alto: 1080}, {Token: "p2", Nombre: "Sub", Codec: "H264", Ancho: 640, Alto: 360}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	puerto, _ := strconv.Atoi(p)
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	var tocados []int
	c := camaras(t, g, a, nil, func(_ context.Context, _ string, p int) (time.Duration, error) {
		tocados = append(tocados, p)
		return 0, nil
	})
	a.Poner(camaraID, Credencial{"lector", "secreto-camara-prueba"})
	a.Poner(otraID, Credencial{"lector", "otra-que-no-es"})
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: ip, Tipo: "onvif", Puerto: puerto, Flujo: camaraID}, {Equipo: otraID, IP: ip, Tipo: "onvif", Puerto: puerto, Flujo: otraID}}}
	x, err := c.Leer(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	d := x.([]lectura.DatosCamara)
	if g.flujos[camaraID] != "rtsp://lector:secreto-camara-prueba@"+ip+":554/p2" || !d[0].OK || d[0].Version == nil || d[0].Version.Modelo != "IPC-1" || d[0].Version.Version != "V2.1" || d[0].Version.Fuente != "onvif" {
		t.Fatalf("%+v %v", d, g.flujos)
	}
	if _, hay := g.flujos[otraID]; hay || d[1].OK { // contraseña mala: sin flujo, y no estorba
		t.Fatal(g.flujos, d)
	}
	if !slices.Contains(tocados, 554) {
		t.Error("la viva se toca en el puerto de su video", tocados)
	}
	antes := len(cam.Pedidas())
	c.Reponer(ctx, o)
	c.Leer(ctx, o)
	n := 0
	for _, op := range cam.Pedidas()[antes:] {
		if op == "GetStreamUri" {
			n++
		}
	}
	if n > 1 { // la buena no se vuelve a preguntar; la mala, a lo más una vez por lectura
		t.Error(cam.Pedidas()[antes:])
	}
	perfil := "p1"
	o.Camaras[0].Perfil = perfil // cambió en el inventario: se vuelve a preguntar
	c.Leer(ctx, o)
	if g.flujos[camaraID] != "rtsp://lector:secreto-camara-prueba@"+ip+":554/p1" {
		t.Fatal(g.flujos)
	}
}

// Una cámara ONVIF que da su video en un puerto que no es del flujo ni de la lista: sin flujo (revisión de 1.13).
func TestCamaraONVIFPuertoRaro(t *testing.T) {
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "x", Codec: "H264", Ancho: 1, Alto: 1}},
		URI: func(h, _ string) string { return "rtsp://" + h + ":9999/x" }})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	puerto, _ := strconv.Atoi(p)
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	c := camaras(t, g, a, nil, bien)
	a.Poner(camaraID, Credencial{"lector", "c"})
	c.Leer(ctx, lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: ip, Tipo: "onvif", Puerto: puerto, Flujo: camaraID}}})
	if _, hay := g.flujos[camaraID]; hay {
		t.Fatal(g.flujos)
	}
	r := Probar(ctx, Prueba{IP: ip, Tipo: "onvif", Puerto: puerto, Usuario: "lector", Contrasena: "c"}, []int{puerto, 9998})
	if r.OK || r.Motivo != "otra_direccion" {
		t.Fatalf("%+v", r)
	}
}

// Una cámara ONVIF caída no frena a las demás: se les pregunta a la vez, cada una con su tope (revisión de 1.13).
func TestCamarasONVIFEnParalelo(t *testing.T) {
	antes := onvifTope
	onvifTope = 400 * time.Millisecond
	t.Cleanup(func() { onvifTope = antes })
	muda, err := net.Listen("tcp", "127.0.0.1:0") // acepta y no contesta
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { muda.Close() })
	_, mp, _ := strings.Cut(muda.Addr().String(), ":")
	pm, _ := strconv.Atoi(mp)
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "x", Codec: "H264", Ancho: 1, Alto: 1}}})
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	puerto, _ := strconv.Atoi(p)
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	c := camaras(t, g, a, nil, bien)
	const tercera = "0197a000-0000-7000-8000-000000000003"
	const cuarta = "0197a000-0000-7000-8000-000000000004"
	for _, id := range []string{camaraID, otraID, tercera, cuarta} {
		a.Poner(id, Credencial{"lector", "c"})
	}
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: otraID, IP: "127.0.0.1", Tipo: "onvif", Puerto: pm, Flujo: otraID}, {Equipo: tercera, IP: "127.0.0.1", Tipo: "onvif", Puerto: pm, Flujo: tercera},
		{Equipo: camaraID, IP: ip, Tipo: "onvif", Puerto: puerto, Flujo: camaraID}, {Equipo: cuarta, IP: "192.0.2.12", Tipo: "tapo", Flujo: cuarta}}}
	ini := time.Now()
	if _, err := c.Leer(ctx, o); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(ini); d > 2*onvifTope { // dos mudas una tras otra serían 2 topes, más la buena
		t.Error("una tras otra:", d)
	}
	if g.flujos[camaraID] == "" || g.flujos[cuarta] == "" {
		t.Fatal(g.flujos)
	}
}

// 1.16: si el núcleo dice que la contraseña falta (cambió la IP sin PIN), la guardada no se usa: iría a la dirección nueva.
func TestSinSecretoNoUsaLaGuardada(t *testing.T) {
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	c := camaras(t, g, a, nil, func(context.Context, string, int) (time.Duration, error) { return 0, nil })
	a.Poner(camaraID, Credencial{"u", "secreta"})
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: "192.0.2.99", Tipo: "rtsp", Ruta: "/stream1", Flujo: camaraID, SinSecreto: true}}}
	c.Leer(ctx, o)
	if strings.Contains(g.flujos[camaraID], "secreta") {
		t.Fatal(g.flujos)
	}
}
