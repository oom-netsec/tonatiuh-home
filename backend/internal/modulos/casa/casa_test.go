package casa

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/mqtt/brokerfalso"
)

var ctx = context.Background()

func TestComputadora(t *testing.T) {
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		brokerfalso.Publicar(c, tema, `{"cpu":12.5,"ram":"43","disco":200,"encendido_h":5,"sshd":"Running"}`)
		brokerfalso.Publicar(c, tema, `{"cpu":99}`) // demasiado seguido: se ignora
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	c, fin := context.WithTimeout(ctx, 2*time.Second)
	defer fin()
	var r []any
	m := Computadora{MQTT: mqtt.Opciones{Dir: l.Addr().String(), Usuario: "u", Contrasena: "p"}, Tema: "pc/estado", MAC: "00:00:5e:00:53:05", Cada: time.Minute, Ahora: time.Now,
		Campos: map[string]string{"cpu": "cpu", "ram": "ram", "disco": "disco", "encendidoH": "encendido_h", "ssh": "sshd"}}
	go func() { time.Sleep(300 * time.Millisecond); fin() }()
	if err := m.Correr(c, nil, func(d any, err error) { r = append(r, d) }); err == nil {
		t.Fatal("debió cortarse")
	}
	if len(r) != 1 {
		t.Fatal(len(r))
	}
	d := r[0].(lectura.DatosPC)
	if *d.CPU != 12.5 || *d.RAM != 43 || d.Disco != nil || *d.EncendidoH != 5 || !*d.SSH {
		t.Fatalf("%+v", d)
	}
	for _, malo := range []string{"", "[]", "x", "{}"} {
		if _, err := m.leer([]byte(malo)); err == nil {
			t.Fatal(malo)
		}
	}
}

// El JSON de laptop-1 tal cual: plano, con dos discos (E: puede faltar) y el servicio como ON/OFF.
func TestComputadoraReal(t *testing.T) {
	disco := func(n string, p float64) lectura.Disco { return lectura.Disco{Nombre: n, Pct: &p} }
	viejos := map[string]string{"cpu": "cpu", "ram": "ram", "disco": "disco", "encendidoH": "encendido_h", "ssh": "sshd"} // lo que hoy trae recolector.json
	for _, campos := range []map[string]string{nil, viejos} {
		m := Computadora{MAC: "00:00:5e:00:53:05", Campos: campos, Ahora: time.Now}
		d, err := m.leer([]byte(`{"cpu":12.5,"ram":43,"disco_c":61,"disco_e":80.5,"encendido_h":5.2,"sshd":"ON"}`))
		if err != nil || *d.CPU != 12.5 || *d.RAM != 43 || d.Disco == nil || *d.Disco != 61 || *d.EncendidoH != 5.2 || !*d.SSH || !reflect.DeepEqual(d.Discos, []lectura.Disco{disco("C:", 61), disco("E:", 80.5)}) {
			t.Fatalf("%+v %v", d, err)
		}
		if d, err = m.leer([]byte(`{"cpu":1,"ram":2,"disco_c":61,"encendido_h":5,"sshd":"OFF"}`)); err != nil || *d.SSH || !reflect.DeepEqual(d.Discos, []lectura.Disco{disco("C:", 61)}) {
			t.Fatalf("%+v %v", d, err)
		}
		if d, err = m.leer([]byte(`{"cpu":1,"disco_c":900}`)); err != nil || d.Disco != nil || len(d.Discos) != 1 || d.Discos[0].Pct != nil {
			t.Fatalf("un valor imposible no es un dato: %+v %v", d, err)
		}
	}
}

// Conectado y sin noticias de la PC: se dice, para que no quede en «desconocido» para siempre.
func TestComputadoraCallada(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go (&brokerfalso.Broker{}).Servir(l)
	c, fin := context.WithTimeout(ctx, 500*time.Millisecond)
	defer fin()
	r := make(chan any, 100)
	m := Computadora{MQTT: mqtt.Opciones{Dir: l.Addr().String()}, Tema: "pc/estado", MAC: "00:00:5e:00:53:05", Cada: 50 * time.Millisecond, Ahora: time.Now}
	m.Correr(c, nil, func(d any, err error) { r <- d })
	if len(r) < 2 || len(r) > 6 {
		t.Fatal(len(r))
	}
	if d, es := (<-r).(lectura.DatosPC); !es || d.MAC != m.MAC || !d.Leido.IsZero() || d.CPU != nil {
		t.Fatalf("%+v", d)
	}
}

// Un estado ilegible es noticia de vida: lleva la hora y el motivo, al ritmo de siempre, y no se toma por silencio.
func TestComputadoraIlegible(t *testing.T) {
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		for range 5 {
			brokerfalso.Publicar(c, tema, "{roto")
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	c, fin := context.WithTimeout(ctx, 500*time.Millisecond)
	defer fin()
	m := Computadora{MQTT: mqtt.Opciones{Dir: l.Addr().String()}, Tema: "pc/estado", MAC: "00:00:5e:00:53:05", Cada: time.Minute, Ahora: time.Now}
	n := 0
	m.Correr(c, nil, func(d any, err error) {
		n++
		if x, es := d.(lectura.DatosPC); !es || x.MAC != m.MAC || x.Leido.IsZero() || x.CPU != nil || err == nil {
			t.Errorf("%+v %v", d, err)
		}
	})
	if n != 1 {
		t.Error(n, "entregas")
	}
}

func respuestaIPP(estado uint32, niveles []int32) []byte {
	b := []byte{1, 1, 0, 0, 0, 0, 0, 1, 4}
	at := func(tipo byte, nombre string, v []byte) {
		b = append(b, tipo)
		b = binary.BigEndian.AppendUint16(b, uint16(len(nombre)))
		b = append(b, nombre...)
		b = binary.BigEndian.AppendUint16(b, uint16(len(v)))
		b = append(b, v...)
	}
	at(0x23, "printer-state", binary.BigEndian.AppendUint32(nil, estado))
	for i, c := range []string{"#00FFFF", "#FF00FF", "#FFFF00", "#000000"} {
		n := ""
		if i == 0 {
			n = "marker-colors"
		}
		at(0x42, n, []byte(c))
	}
	for i, v := range niveles {
		n := ""
		if i == 0 {
			n = "marker-levels"
		}
		at(0x21, n, binary.BigEndian.AppendUint32(nil, uint32(v)))
	}
	at(0x41, "printer-firmware-string-version", []byte("EJ 1.2"))
	return append(b, 3)
}

func TestImpresora(t *testing.T) {
	var sale []byte
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, _ := io.ReadAll(r.Body)
		if d[2] != 0 || d[3] != 0x0B || !strings.Contains(string(d), "marker-levels") || !strings.Contains(string(d), "ipp://") {
			w.WriteHeader(400)
			return
		}
		w.Write(sale)
	}))
	defer s.Close()
	i := Impresora{URL: s.URL + "/ipp/print", IP: "192.0.2.76", H: s.Client()}
	sale = respuestaIPP(3, []int32{80, 0, -2, 55})
	x, err := i.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(lectura.DatosImpresora)
	if len(d.Versiones) != 1 || d.Versiones[0].Version != "EJ 1.2" || d.Versiones[0].IP != "192.0.2.76" || d.Versiones[0].Fuente != "ipp" {
		t.Errorf("%+v", d.Versiones)
	}
	if d.Estado != "lista" || len(d.Tintas) != 4 || d.Tintas[0].Color != "cian" || *d.Tintas[1].Porcentaje != 0 || d.Tintas[2].Porcentaje != nil || d.Tintas[3].Color != "negro" {
		t.Fatalf("%+v", d)
	}
	for _, malo := range [][]byte{nil, {1, 1, 4, 0, 0, 0, 0, 1, 3}, sale[:40], {1, 1, 0, 0, 0, 0, 0, 1, 4, 0x21, 0xff, 0xff}} {
		sale = malo
		if _, err := i.Leer(ctx, lectura.Ordenes{}); err == nil {
			t.Fatalf("%v", malo)
		}
	}
}

func FuzzIPP(f *testing.F) {
	f.Add(respuestaIPP(3, []int32{1, 2}))
	f.Fuzz(func(t *testing.T, d []byte) {
		if a, err := leerIPP(d); err == nil {
			Impresora{}.armar(a)
		}
	})
}

// go2rtcFalso guarda flujos y cuenta lo que se le pide.
type go2rtcFalso struct {
	mu       sync.Mutex
	flujos   map[string]string
	leidas   int
	puestas  int
	sondeado bool // pidió «?src=», que en go2rtc sí abre la conexión a la cámara
	caido    bool
}

func (g *go2rtcFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	q := r.URL.Query()
	if g.caido {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch r.Method {
	case "PUT":
		g.puestas++
		g.flujos[q.Get("name")] = q.Get("src")
	case "DELETE":
		if _, hay := g.flujos[q.Get("src")]; !hay {
			w.WriteHeader(http.StatusBadRequest)
		}
		delete(g.flujos, q.Get("src"))
	default:
		g.leidas++
		g.sondeado = g.sondeado || r.URL.RawQuery != "" || r.URL.Path != "/api/streams"
		m := map[string]any{}
		for k := range g.flujos {
			m[k] = map[string]any{"producers": []any{map[string]any{"medias": []string{"video, recvonly, H264", "audio, recvonly, PCMA"}}}}
		}
		json.NewEncoder(w).Encode(m)
	}
}

func (g *go2rtcFalso) con(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
}

func camaras(t *testing.T, g *go2rtcFalso, a Almacen, fuentes map[string]string, tocar func(context.Context, string, int) (time.Duration, error)) *Camaras {
	t.Helper()
	zocalo := filepath.Join(t.TempDir(), "g.sock")
	l, err := net.Listen("unix", zocalo)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(g)
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	c, err := NuevasCamaras("unix:"+zocalo, a, fuentes, &http.Client{Timeout: time.Second}, tocar)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const camaraID, otraID = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-000000000002"

func bien(context.Context, string, int) (time.Duration, error) { return 0, nil }

func TestFuenteDeCamara(t *testing.T) {
	const url = "rtsp://127.0.0.1:8554/tapo_sala"
	g := &go2rtcFalso{flujos: map[string]string{}}
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	c := camaras(t, g, a, map[string]string{camaraID: url}, bien)
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: "192.0.2.10", Tipo: "tapo", Flujo: camaraID}, {Equipo: otraID, IP: "192.0.2.11", Tipo: "tapo", Flujo: otraID}}}
	x, err := c.Leer(ctx, o)
	if err != nil || g.flujos[camaraID] != url || len(g.flujos) != 1 || !x.([]lectura.DatosCamara)[0].OK {
		t.Fatal("con fuente no hace falta contraseña", x, g.flujos, err)
	}
	for _, id := range []string{camaraID, otraID} {
		if err := a.Poner(id, Credencial{"u", "secreta"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = c.Leer(ctx, o); err != nil || g.flujos[camaraID] != url || g.flujos[otraID] != "rtsp://u:secreta@192.0.2.11:554/stream2" {
		t.Fatal("con fuente no se usa la contraseña; sin ella, directo como siempre", g.flujos, err)
	}
	// una contraseña ilegible tampoco estorba a la que no la usa
	if err := os.WriteFile(filepath.Join(a.Carpeta, camaraID+".json"), []byte("roto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Leer(ctx, o); err != nil {
		t.Fatal(err)
	}
	// una fuente es de una sola imagen: los canales de un DVR van directo
	d := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: otraID, IP: "192.0.2.11", Tipo: "dahua", Canal: 2, Flujo: otraID + "-2"}}}
	g.flujos = map[string]string{}
	c = camaras(t, g, a, map[string]string{otraID: url}, bien)
	if _, err = c.Leer(ctx, d); err != nil || !strings.Contains(g.flujos[otraID+"-2"], "@192.0.2.11:554/cam/") {
		t.Fatal(g.flujos, err)
	}
}

func TestFuenteDeCamaraInvalida(t *testing.T) {
	for _, u := range []string{"rtsp://127.0.0.1:8554/tapo_sala", "rtsp://192.168.0.2:8554/a", "rtsp://10.0.0.2:8554/a-b.c"} {
		if _, err := NuevasCamaras("http://x", Almacen{}, map[string]string{camaraID: u}, http.DefaultClient, bien); err != nil {
			t.Error(u, err)
		}
	}
	for _, u := range []string{
		"rtsp://u:secreta@192.168.0.2:8554/a", "rtsp://u@192.168.0.2:8554/a", "rtsp://@192.168.0.2:8554/a", "rtsp://192.168.0.2:8554/a?password=secreta", "rtsp://192.168.0.2:8554/a?", "rtsp://192.168.0.2:8554/a#secreta",
		"rtsp://192.168.0.2:8554/a#", "rtsp://192.168.0.2:8554/u:secreta@x", "rtsp://8.8.8.8:8554/a", "rtsp://camaras.local:8554/a", "rtsp://localhost:8554/a", "rtsp://0.0.0.0:8554/a", "rtsp://169.254.1.1:8554/a", "rtsp://[fd00::1]:8554/a",
		"rtsp://192.168.0.2:0/a", "rtsp://192.168.0.2/a", "rtsp://192.168.0.2:8554/", "rtsp://192.168.0.2:8554", "rtsp://192.168.0.2:8554/a/%2e%2e", "http://192.168.0.2:1984/a", "exec:secreta", "ffmpeg:rtsp://192.168.0.2:8554/a", "rtsp:secreta", "", "rtsp://192.168.0.2:x/secreta"} {
		if _, err := NuevasCamaras("http://x", Almacen{}, map[string]string{camaraID: u}, http.DefaultClient, bien); err == nil || strings.Contains(err.Error(), "secreta") {
			t.Errorf("%q: %v", u, err)
		}
	}
	if _, err := NuevasCamaras("http://x", Almacen{}, map[string]string{"Cámara sala": "rtsp://127.0.0.1:8554/a"}, http.DefaultClient, bien); err == nil {
		t.Error("la llave debe ser el id del equipo")
	}
}

func TestReponeFlujos(t *testing.T) {
	g := &go2rtcFalso{flujos: map[string]string{}}
	tocadas, frena, entro := atomic.Int32{}, make(chan struct{}), make(chan struct{}, 1)
	tocar := func(ctx context.Context, _ string, _ int) (time.Duration, error) {
		if tocadas.Add(1) == 3 { // en la segunda lectura: una cámara que tarda en contestar
			entro <- struct{}{}
			<-frena
		}
		return 0, nil
	}
	c := camaras(t, g, Almacen{t.TempDir()}, map[string]string{camaraID: "rtsp://127.0.0.1:8554/a", otraID: "rtsp://127.0.0.1:8554/b"}, tocar)
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: "192.0.2.10", Tipo: "tapo", Flujo: camaraID}, {Equipo: otraID, IP: "192.0.2.11", Tipo: "tapo", Flujo: otraID}}}
	c.Reponer(ctx, lectura.Ordenes{})
	if g.leidas != 0 {
		t.Fatal("sin cámaras no hay qué preguntar")
	}
	if _, err := c.Leer(ctx, o); err != nil || g.puestas != 2 {
		t.Fatal(g.puestas, err)
	}
	g.leidas = 0
	for range 4 { // todo en su lugar: una lista y nada más
		c.Reponer(ctx, o)
	}
	if g.leidas != 4 || g.puestas != 2 || g.sondeado || tocadas.Load() != 2 {
		t.Fatal("solo se pregunta la lista", g.leidas, g.puestas, g.sondeado, tocadas.Load())
	}
	delete(g.flujos, otraID)
	c.Reponer(ctx, o)
	if g.puestas != 3 || len(g.flujos) != 2 {
		t.Fatal("solo se repone el que falta", g.puestas, g.flujos)
	}
	c.Reponer(ctx, lectura.Ordenes{Camaras: o.Camaras[:1]}) // quitar y cambiar son de Leer
	g.flujos[camaraID] = "lo que sea"
	c.puestas[camaraID] = "otra"
	c.Reponer(ctx, o)
	if g.puestas != 3 || len(g.flujos) != 2 {
		t.Fatal("quitó o cambió lo que no faltaba", g.puestas, g.flujos)
	}
	g.caido = true
	c.Reponer(ctx, o)
	g.caido = false
	clear(g.flujos)
	fin := make(chan error)
	go func() { _, err := c.Leer(ctx, o); fin <- err }()
	<-entro
	g.con(func() { clear(g.flujos) }) // se reinicia mientras una cámara no contesta
	listo := make(chan struct{})
	go func() { c.Reponer(ctx, o); close(listo) }()
	select {
	case <-listo:
	case <-time.After(3 * time.Second):
		t.Error("una cámara lenta detiene la reposición")
	}
	close(frena)
	if err := <-fin; err != nil {
		t.Fatal(err)
	}
	<-listo
	if len(g.flujos) != 2 || tocadas.Load() != 4 {
		t.Fatal("no repuso, o tocó las cámaras", g.flujos, tocadas.Load())
	}
}

func TestVigilaFlujosCada15s(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n, entregas := 0, 0
		c, err := NuevasCamaras("http://x", Almacen{}, map[string]string{camaraID: "rtsp://127.0.0.1:8554/a"}, &http.Client{Transport: transporte(func(r *http.Request) (*http.Response, error) {
			n++
			return nil, io.EOF // go2rtc caído: lo dice Leer, aquí se sigue intentando
		})}, bien)
		if err != nil {
			t.Fatal(err)
		}
		cx, fin := context.WithTimeout(ctx, 61*time.Second)
		defer fin()
		o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: camaraID, IP: "192.0.2.10", Tipo: "tapo", Flujo: camaraID}}}
		if err := c.Vigilar(cx, func() lectura.Ordenes { return o }, func(any, error) { entregas++ }); err != nil || n != 4 || entregas != 0 {
			t.Fatal(err, n, entregas)
		}
	})
}

type transporte func(*http.Request) (*http.Response, error)

func (f transporte) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCamaras(t *testing.T) {
	g := &go2rtcFalso{flujos: map[string]string{"ajena": "rtsp://otra"}}
	puestas := g.flujos
	a := Almacen{filepath.Join(t.TempDir(), "camaras")}
	viva := error(nil)
	c := camaras(t, g, a, nil, func(context.Context, string, int) (time.Duration, error) { return 0, viva })
	id := camaraID
	o := lectura.Ordenes{Camaras: []lectura.Camara{{Equipo: id, IP: "192.0.2.10", Tipo: "dahua", Canal: 2, Flujo: "dvr_2"}}}
	x, err := c.Leer(ctx, o)
	if err != nil || len(puestas) != 1 || x.([]lectura.DatosCamara)[0].OK {
		t.Fatal("sin contraseña no se pone", puestas, err)
	}
	if err := a.Poner(id, Credencial{"u", "con/tra@ña"}); err != nil {
		t.Fatal(err)
	}
	if i, _ := os.Stat(filepath.Join(a.Carpeta, id+".json")); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	if err := a.Poner("../x", Credencial{}); err == nil {
		t.Fatal("se salió de la carpeta")
	}
	for range 2 {
		if x, err = c.Leer(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	if g.puestas != 1 || puestas["dvr_2"] != "rtsp://u:con%2Ftra%40%C3%B1a@192.0.2.10:554/cam/realmonitor?channel=2&subtype=1" {
		t.Fatal(g.puestas, puestas)
	}
	if d := x.([]lectura.DatosCamara)[0]; !d.OK || d.Codec != "h264" {
		t.Fatalf("%+v", d)
	}
	viva = io.EOF
	if x, _ = c.Leer(ctx, o); x.([]lectura.DatosCamara)[0].OK {
		t.Fatal("no contesta y dice que sí")
	}
	if _, err = c.Leer(ctx, lectura.Ordenes{}); err != nil || len(puestas) != 1 || puestas["ajena"] == "" {
		t.Fatal("quita lo suyo y no lo ajeno", puestas, err)
	}
	if _, err = c.Leer(ctx, o); err != nil {
		t.Fatal(err)
	}
	clear(puestas) // go2rtc se reinició: no guarda nada
	if _, err = c.Leer(ctx, o); err != nil || puestas["dvr_2"] == "" {
		t.Fatal("no repuso el flujo", puestas, err)
	}
	clear(puestas)
	if _, err = c.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal("se atora quitando lo que go2rtc ya no tiene", err)
	}
	g.caido = true
	if _, err := c.Leer(ctx, o); err == nil || strings.Contains(err.Error(), "tra") {
		t.Fatal(err)
	}
}

