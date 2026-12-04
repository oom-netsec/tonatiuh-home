package onvif

import (
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/onvif/onviffalso"
	"tonatiuh/backend/internal/registro"
)

var ctx = context.Background()

// El cliente solo sabe las operaciones de contrato/camaras.yaml: ninguna escribe.
func TestSoloLasDeLaLista(t *testing.T) {
	d, err := os.ReadFile("../../../contrato/camaras.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		ONVIF map[string][]string `yaml:"onvif"`
	}
	if err := yaml.Unmarshal(d, &c); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.ONVIF, Operaciones) {
		t.Fatal(c.ONVIF, Operaciones)
	}
}

func cliente(cam *onviffalso.Camara, contrasena string) *Cliente {
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	puerto, _ := strconv.Atoi(p)
	return &Cliente{IP: ip, Puerto: puerto, Usuario: "lector", Contrasena: registro.Secreto(contrasena), H: &http.Client{Timeout: 2 * time.Second}, Ahora: time.Now}
}

func permitidas(t *testing.T, cam *onviffalso.Camara) {
	t.Helper()
	todas := slices.Concat(Operaciones["device"], Operaciones["media"])
	for _, o := range cam.Pedidas() {
		if !slices.Contains(todas, o) {
			t.Error("pidió", o)
		}
	}
}

func TestLeerUnaCamara(t *testing.T) {
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "Principal", Codec: "H264", Ancho: 1920, Alto: 1080}, {Token: "p2", Nombre: "Secundario", Codec: "H265", Ancho: 640, Alto: 360}}})
	c := cliente(cam, "secreto-camara-prueba")
	i, err := c.Info(ctx)
	if err != nil || i != (Info{"Ejemplo", "IPC-1", "V2.1", "EJ01"}) {
		t.Fatal(i, err)
	}
	l, err := c.Perfiles(ctx)
	if err != nil || len(l) != 2 || l[1] != (Perfil{"p2", "Secundario", "H265", 640, 360}) {
		t.Fatal(l, err)
	}
	if p, ok := Elegir(l, nil); !ok || p.Token != "p2" {
		t.Error("sin pedirlo, el de menor resolución:", p)
	}
	uno := "p1"
	if p, ok := Elegir(l, &uno); !ok || p.Token != "p1" {
		t.Error(p)
	}
	otro := "p9"
	if _, ok := Elegir(l, &otro); ok {
		t.Error("uno que no existe no se elige")
	}
	u, err := c.URI(ctx, "p2")
	if err != nil || u != "rtsp://127.0.0.1:554/p2" {
		t.Fatal(u, err)
	}
	permitidas(t, cam)
}

func TestContrasenaMala(t *testing.T) {
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "la-buena", Perfiles: []onviffalso.Perfil{{Token: "p1", Nombre: "x", Codec: "H264", Ancho: 1, Alto: 1}}})
	if _, err := cliente(cam, "otra").Perfiles(ctx); !errors.Is(err, ErrCredencial) {
		t.Fatal(err)
	}
}

// La URL de video tiene que ser exactamente la IP del equipo, por rtsp o rtsps; el servicio de medios, también en esa IP.
func TestSoloLaMismaDireccion(t *testing.T) {
	for _, u := range []string{"rtsp://192.0.2.99:554/x", "http://127.0.0.1/x", "rtsp://usuario:clave@127.0.0.1:554/x", "rtsp://127.0.0.1.ejemplo:554/x", "rtsp:///x", "x"} {
		cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", URI: func(string, string) string { return u }})
		if _, err := cliente(cam, "c").URI(ctx, "p"); !errors.Is(err, ErrOtraDireccion) {
			t.Errorf("%s: %v", u, err)
		}
	}
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", URI: func(h, _ string) string { return "rtsps://" + h + ":322/seguro?x=1" }})
	if u, err := cliente(cam, "c").URI(ctx, "p"); err != nil || u != "rtsps://127.0.0.1:322/seguro?x=1" {
		t.Error(u, err)
	}
	cam = onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", Media: "http://192.0.2.99/onvif/media_service"})
	if _, err := cliente(cam, "c").Perfiles(ctx); !errors.Is(err, ErrOtraDireccion) {
		t.Error(err)
	}
	// otra IP con el mismo puerto de la cámara: lo frena la IP, no el puerto (mutación onvif.go)
	cam = onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c"})
	_, p, _ := strings.Cut(cam.Dir(), ":")
	cam.Media = "http://192.0.2.99:" + p + "/onvif/media_service"
	if _, err := cliente(cam, "c").Perfiles(ctx); !errors.Is(err, ErrOtraDireccion) {
		t.Error("otra IP, mismo puerto:", err)
	}
}

// El servicio de medios y la URL de video, solo en los puertos permitidos (los del flujo o la lista); sin fragmento (revisión de 1.13).
func TestSoloPuertosPermitidos(t *testing.T) {
	uri := func(u string) func(string, string) string {
		return func(h, _ string) string { return strings.ReplaceAll(u, "{h}", h) }
	}
	for _, u := range []string{"rtsp://{h}:9999/x", "rtsp://{h}:554/x#otro", "rtsps://{h}:4433/x"} {
		cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", URI: uri(u)})
		if _, err := cliente(cam, "c").URI(ctx, "p"); !errors.Is(err, ErrOtraDireccion) {
			t.Errorf("%s: %v", u, err)
		}
	}
	cam := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", URI: uri("rtsp://{h}:8554/x")})
	c := cliente(cam, "c")
	c.Puertos = []int{8554}
	if u, err := c.URI(ctx, "p"); err != nil || u != "rtsp://127.0.0.1:8554/x" {
		t.Error("el que está en la lista sí:", u, err)
	}
	cam = onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "lector", Contrasena: "c", Media: "http://127.0.0.1:1/onvif/media_service"}) // la misma IP, otro puerto
	if _, err := cliente(cam, "c").Perfiles(ctx); !errors.Is(err, ErrOtraDireccion) {
		t.Error(err)
	}
}

func TestLimpioPorRunas(t *testing.T) {
	if s := limpio(strings.Repeat("ñ", 150)); !utf8.ValidString(s) || utf8.RuneCountInString(s) != 100 {
		t.Error(len(s))
	}
}
