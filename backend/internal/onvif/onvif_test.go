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

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/onvif/fakeonvif"
)

var ctx = context.Background()

// El cliente solo sabe las operaciones de contrato/camaras.yaml: ninguna escribe.
func TestOnlyOfList(t *testing.T) {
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
	if !reflect.DeepEqual(c.ONVIF, Operations) {
		t.Fatal(c.ONVIF, Operations)
	}
}

func client(cam *fakeonvif.Camera, password string) *Client {
	ip, p, _ := strings.Cut(cam.Dir(), ":")
	port, _ := strconv.Atoi(p)
	return &Client{IP: ip, Port: port, User: "lector", Password: logging.Secret(password), H: &http.Client{Timeout: 2 * time.Second}, Now: time.Now}
}

func allowed(t *testing.T, cam *fakeonvif.Camera) {
	t.Helper()
	all := slices.Concat(Operations["device"], Operations["media"])
	for _, or := range cam.Requested() {
		if !slices.Contains(all, or) {
			t.Error("pidió", or)
		}
	}
}

func TestReadACamera(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "secreto-camara-prueba", Info: [4]string{"Ejemplo", "IPC-1", "V2.1", "EJ01"},
		Profiles: []fakeonvif.Profile{{Token: "p1", Name: "Principal", Codec: "H264", Width: 1920, Height: 1080}, {Token: "p2", Name: "Secundario", Codec: "H265", Width: 640, Height: 360}}})
	c := client(cam, "secreto-camara-prueba")
	i, err := c.Info(ctx)
	if err != nil || i != (Info{"Ejemplo", "IPC-1", "V2.1", "EJ01"}) {
		t.Fatal(i, err)
	}
	l, err := c.Profiles(ctx)
	if err != nil || len(l) != 2 || l[1] != (Profile{"p2", "Secundario", "H265", 640, 360}) {
		t.Fatal(l, err)
	}
	if p, ok := Choose(l, nil); !ok || p.Token != "p2" {
		t.Error("sin pedirlo, el de menor resolución:", p)
	}
	one := "p1"
	if p, ok := Choose(l, &one); !ok || p.Token != "p1" {
		t.Error(p)
	}
	other := "p9"
	if _, ok := Choose(l, &other); ok {
		t.Error("uno que no existe no se elige")
	}
	u, err := c.URI(ctx, "p2")
	if err != nil || u != "rtsp://127.0.0.1:554/p2" {
		t.Fatal(u, err)
	}
	allowed(t, cam)
}

func TestBadPassword(t *testing.T) {
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "la-buena", Profiles: []fakeonvif.Profile{{Token: "p1", Name: "x", Codec: "H264", Width: 1, Height: 1}}})
	if _, err := client(cam, "otra").Profiles(ctx); !errors.Is(err, ErrCredential) {
		t.Fatal(err)
	}
}

// La URL de video tiene que ser exactamente la IP del equipo, por rtsp o rtsps; el servicio de medios, también en esa IP.
func TestSameOnlyAddress(t *testing.T) {
	for _, u := range []string{"rtsp://192.0.2.99:554/x", "http://127.0.0.1/x", "rtsp://usuario:clave@127.0.0.1:554/x", "rtsp://127.0.0.1.ejemplo:554/x", "rtsp:///x", "x"} {
		cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", URI: func(string, string) string { return u }})
		if _, err := client(cam, "c").URI(ctx, "p"); !errors.Is(err, ErrOtherAddress) {
			t.Errorf("%s: %v", u, err)
		}
	}
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", URI: func(h, _ string) string { return "rtsps://" + h + ":322/seguro?x=1" }})
	if u, err := client(cam, "c").URI(ctx, "p"); err != nil || u != "rtsps://127.0.0.1:322/seguro?x=1" {
		t.Error(u, err)
	}
	cam = fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", Medium: "http://192.0.2.99/onvif/media_service"})
	if _, err := client(cam, "c").Profiles(ctx); !errors.Is(err, ErrOtherAddress) {
		t.Error(err)
	}
	// otra IP con el mismo puerto de la cámara: lo frena la IP, no el puerto (mutación onvif.go)
	cam = fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c"})
	_, p, _ := strings.Cut(cam.Dir(), ":")
	cam.Medium = "http://192.0.2.99:" + p + "/onvif/media_service"
	if _, err := client(cam, "c").Profiles(ctx); !errors.Is(err, ErrOtherAddress) {
		t.Error("otra IP, mismo puerto:", err)
	}
}

// El servicio de medios y la URL de video, solo en los puertos permitidos (los del flujo o la lista); sin fragmento.
func TestOnlyAllowedPorts(t *testing.T) {
	uri := func(u string) func(string, string) string {
		return func(h, _ string) string { return strings.ReplaceAll(u, "{h}", h) }
	}
	for _, u := range []string{"rtsp://{h}:9999/x", "rtsp://{h}:554/x#otro", "rtsps://{h}:4433/x"} {
		cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", URI: uri(u)})
		if _, err := client(cam, "c").URI(ctx, "p"); !errors.Is(err, ErrOtherAddress) {
			t.Errorf("%s: %v", u, err)
		}
	}
	cam := fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", URI: uri("rtsp://{h}:8554/x")})
	c := client(cam, "c")
	c.Ports = []int{8554}
	if u, err := c.URI(ctx, "p"); err != nil || u != "rtsp://127.0.0.1:8554/x" {
		t.Error("el que está en la lista sí:", u, err)
	}
	cam = fakeonvif.New(t, &fakeonvif.Camera{User: "lector", Password: "c", Medium: "http://127.0.0.1:1/onvif/media_service"}) // la misma IP, otro puerto
	if _, err := client(cam, "c").Profiles(ctx); !errors.Is(err, ErrOtherAddress) {
		t.Error(err)
	}
}

func TestCleanByRunes(t *testing.T) {
	if s := clean(strings.Repeat("ñ", 150)); !utf8.ValidString(s) || utf8.RuneCountInString(s) != 100 {
		t.Error(len(s))
	}
}
