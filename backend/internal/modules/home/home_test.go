package home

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

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/reading"
)

var ctx = context.Background()

func TestComputer(t *testing.T) {
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		fakebroker.Publish(c, topic, `{"cpu":12.5,"ram":"43","disco":200,"encendido_h":5,"sshd":"Running"}`)
		fakebroker.Publish(c, topic, `{"cpu":99}`) // demasiado seguido: se ignora
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	c, end := context.WithTimeout(ctx, 2*time.Second)
	defer end()
	var r []any
	m := Computer{MQTT: mqtt.Options{Dir: l.Addr().String(), User: "u", Password: "p"}, Topic: "pc/estado", MAC: "00:00:5e:00:53:05", Every: time.Minute, Now: time.Now,
		Fields: map[string]string{"cpu": "cpu", "ram": "ram", "disco": "disco", "encendidoH": "encendido_h", "ssh": "sshd"}}
	go func() { time.Sleep(300 * time.Millisecond); end() }()
	if err := m.Run(c, nil, func(d any, err error) { r = append(r, d) }); err == nil {
		t.Fatal("debió cortarse")
	}
	if len(r) != 1 {
		t.Fatal(len(r))
	}
	d := r[0].(reading.PCData)
	if *d.CPU != 12.5 || *d.RAM != 43 || d.Disk != nil || *d.OnH != 5 || !*d.SSH {
		t.Fatalf("%+v", d)
	}
	for _, bad := range []string{"", "[]", "x", "{}"} {
		if _, err := m.read([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

// El JSON plano de una PC tal cual, con dos discos (E: puede faltar) y el servicio como ON/OFF.
func TestRealComputer(t *testing.T) {
	disk := func(n string, p float64) reading.Disk { return reading.Disk{Name: n, Pct: &p} }
	old := map[string]string{"cpu": "cpu", "ram": "ram", "disco": "disco", "encendidoH": "encendido_h", "ssh": "sshd"} // lo que hoy trae recolector.json
	for _, fields := range []map[string]string{nil, old} {
		m := Computer{MAC: "00:00:5e:00:53:05", Fields: fields, Now: time.Now}
		d, err := m.read([]byte(`{"cpu":12.5,"ram":43,"disco_c":61,"disco_e":80.5,"encendido_h":5.2,"sshd":"ON"}`))
		if err != nil || *d.CPU != 12.5 || *d.RAM != 43 || d.Disk == nil || *d.Disk != 61 || *d.OnH != 5.2 || !*d.SSH || !reflect.DeepEqual(d.Disks, []reading.Disk{disk("C:", 61), disk("E:", 80.5)}) {
			t.Fatalf("%+v %v", d, err)
		}
		if d, err = m.read([]byte(`{"cpu":1,"ram":2,"disco_c":61,"encendido_h":5,"sshd":"OFF"}`)); err != nil || *d.SSH || !reflect.DeepEqual(d.Disks, []reading.Disk{disk("C:", 61)}) {
			t.Fatalf("%+v %v", d, err)
		}
		if d, err = m.read([]byte(`{"cpu":1,"disco_c":900}`)); err != nil || d.Disk != nil || len(d.Disks) != 1 || d.Disks[0].Pct != nil {
			t.Fatalf("un valor imposible no es un dato: %+v %v", d, err)
		}
	}
}

// Conectado y sin noticias de la PC: se dice, para que no quede en «desconocido» para siempre.
func TestQuietComputer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go (&fakebroker.Broker{}).Serve(l)
	c, end := context.WithTimeout(ctx, 500*time.Millisecond)
	defer end()
	r := make(chan any, 100)
	m := Computer{MQTT: mqtt.Options{Dir: l.Addr().String()}, Topic: "pc/estado", MAC: "00:00:5e:00:53:05", Every: 50 * time.Millisecond, Now: time.Now}
	m.Run(c, nil, func(d any, err error) { r <- d })
	if len(r) < 2 || len(r) > 6 {
		t.Fatal(len(r))
	}
	if d, is := (<-r).(reading.PCData); !is || d.MAC != m.MAC || !d.Read.IsZero() || d.CPU != nil {
		t.Fatalf("%+v", d)
	}
}

// Un estado ilegible es noticia de vida: lleva la hora y el motivo, al ritmo de siempre, y no se toma por silencio.
func TestUnreadableComputer(t *testing.T) {
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		for range 5 {
			fakebroker.Publish(c, topic, "{roto")
		}
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	c, end := context.WithTimeout(ctx, 500*time.Millisecond)
	defer end()
	m := Computer{MQTT: mqtt.Options{Dir: l.Addr().String()}, Topic: "pc/estado", MAC: "00:00:5e:00:53:05", Every: time.Minute, Now: time.Now}
	n := 0
	m.Run(c, nil, func(d any, err error) {
		n++
		if x, is := d.(reading.PCData); !is || x.MAC != m.MAC || x.Read.IsZero() || x.CPU != nil || err == nil {
			t.Errorf("%+v %v", d, err)
		}
	})
	if n != 1 {
		t.Error(n, "entregas")
	}
}

func ippResponse(state uint32, levels []int32) []byte {
	b := []byte{1, 1, 0, 0, 0, 0, 0, 1, 4}
	at := func(typ byte, name string, v []byte) {
		b = append(b, typ)
		b = binary.BigEndian.AppendUint16(b, uint16(len(name)))
		b = append(b, name...)
		b = binary.BigEndian.AppendUint16(b, uint16(len(v)))
		b = append(b, v...)
	}
	at(0x23, "printer-state", binary.BigEndian.AppendUint32(nil, state))
	for i, c := range []string{"#00FFFF", "#FF00FF", "#FFFF00", "#000000"} {
		n := ""
		if i == 0 {
			n = "marker-colors"
		}
		at(0x42, n, []byte(c))
	}
	for i, v := range levels {
		n := ""
		if i == 0 {
			n = "marker-levels"
		}
		at(0x21, n, binary.BigEndian.AppendUint32(nil, uint32(v)))
	}
	at(0x41, "printer-firmware-string-version", []byte("EJ 1.2"))
	return append(b, 3)
}

func TestPrinter(t *testing.T) {
	var exits []byte
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, _ := io.ReadAll(r.Body)
		if d[2] != 0 || d[3] != 0x0B || !strings.Contains(string(d), "marker-levels") || !strings.Contains(string(d), "ipp://") {
			w.WriteHeader(400)
			return
		}
		w.Write(exits)
	}))
	defer s.Close()
	i := Printer{URL: s.URL + "/ipp/print", IP: "192.0.2.76", H: s.Client()}
	exits = ippResponse(3, []int32{80, 0, -2, 55})
	x, err := i.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(reading.PrinterData)
	if len(d.Versions) != 1 || d.Versions[0].Version != "EJ 1.2" || d.Versions[0].IP != "192.0.2.76" || d.Versions[0].Source != "ipp" {
		t.Errorf("%+v", d.Versions)
	}
	if d.State != "lista" || len(d.Inks) != 4 || d.Inks[0].Color != "cian" || *d.Inks[1].Percentage != 0 || d.Inks[2].Percentage != nil || d.Inks[3].Color != "negro" {
		t.Fatalf("%+v", d)
	}
	for _, bad := range [][]byte{nil, {1, 1, 4, 0, 0, 0, 0, 1, 3}, exits[:40], {1, 1, 0, 0, 0, 0, 0, 1, 4, 0x21, 0xff, 0xff}} {
		exits = bad
		if _, err := i.Read(ctx, reading.Orders{}); err == nil {
			t.Fatalf("%v", bad)
		}
	}
}

func FuzzIpp(f *testing.F) {
	f.Add(ippResponse(3, []int32{1, 2}))
	f.Fuzz(func(t *testing.T, d []byte) {
		if a, err := readIPP(d); err == nil {
			Printer{}.build(a)
		}
	})
}

// go2rtcFalso guarda flujos y cuenta lo que se le pide.
type fakeGo2rtc struct {
	mu      sync.Mutex
	streams map[string]string
	read    int
	set     int
	probed  bool // pidió «?src=», que en go2rtc sí abre la conexión a la cámara
	down    bool
}

func (g *fakeGo2rtc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	q := r.URL.Query()
	if g.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch r.Method {
	case "PUT":
		g.set++
		g.streams[q.Get("name")] = q.Get("src")
	case "DELETE":
		if _, there := g.streams[q.Get("src")]; !there {
			w.WriteHeader(http.StatusBadRequest)
		}
		delete(g.streams, q.Get("src"))
	default:
		g.read++
		g.probed = g.probed || r.URL.RawQuery != "" || r.URL.Path != "/api/streams"
		m := map[string]any{}
		for k := range g.streams {
			m[k] = map[string]any{"producers": []any{map[string]any{"medias": []string{"video, recvonly, H264", "audio, recvonly, PCMA"}}}}
		}
		json.NewEncoder(w).Encode(m)
	}
}

func (g *fakeGo2rtc) with(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
}

func cameras(t *testing.T, g *fakeGo2rtc, a Store, sources map[string]string, touch func(context.Context, string, int) (time.Duration, error)) *Cameras {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "g.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(g)
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	c, err := NewCameras("unix:"+socket, a, sources, &http.Client{Timeout: time.Second}, touch)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const cameraID, otherID = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-000000000002"

func good(context.Context, string, int) (time.Duration, error) { return 0, nil }

func TestSourceOfCamera(t *testing.T) {
	const url = "rtsp://127.0.0.1:8554/tapo_sala"
	g := &fakeGo2rtc{streams: map[string]string{}}
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	c := cameras(t, g, a, map[string]string{cameraID: url}, good)
	or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.10", Type: "tapo", Stream: cameraID}, {Device: otherID, IP: "192.0.2.11", Type: "tapo", Stream: otherID}}}
	x, err := c.Read(ctx, or)
	if err != nil || g.streams[cameraID] != url || len(g.streams) != 1 || !x.([]reading.CameraData)[0].OK {
		t.Fatal("con fuente no hace falta contraseña", x, g.streams, err)
	}
	for _, id := range []string{cameraID, otherID} {
		if err := a.Set(id, Credential{"u", "secreta"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = c.Read(ctx, or); err != nil || g.streams[cameraID] != url || g.streams[otherID] != "rtsp://u:secreta@192.0.2.11:554/stream2" {
		t.Fatal("con fuente no se usa la contraseña; sin ella, directo como siempre", g.streams, err)
	}
	// una contraseña ilegible tampoco estorba a la que no la usa
	if err := os.WriteFile(filepath.Join(a.Folder, cameraID+".json"), []byte("roto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Read(ctx, or); err != nil {
		t.Fatal(err)
	}
	// una fuente es de una sola imagen: los canales de un DVR van directo
	d := reading.Orders{Cameras: []reading.Camera{{Device: otherID, IP: "192.0.2.11", Type: "dahua", Channel: 2, Stream: otherID + "-2"}}}
	g.streams = map[string]string{}
	c = cameras(t, g, a, map[string]string{otherID: url}, good)
	if _, err = c.Read(ctx, d); err != nil || !strings.Contains(g.streams[otherID+"-2"], "@192.0.2.11:554/cam/") {
		t.Fatal(g.streams, err)
	}
}

func TestSourceOfInvalidCamera(t *testing.T) {
	for _, u := range []string{"rtsp://127.0.0.1:8554/tapo_sala", "rtsp://192.168.0.2:8554/a", "rtsp://10.0.0.2:8554/a-b.c"} {
		if _, err := NewCameras("http://x", Store{}, map[string]string{cameraID: u}, http.DefaultClient, good); err != nil {
			t.Error(u, err)
		}
	}
	for _, u := range []string{
		"rtsp://u:secreta@192.168.0.2:8554/a", "rtsp://u@192.168.0.2:8554/a", "rtsp://@192.168.0.2:8554/a", "rtsp://192.168.0.2:8554/a?password=secreta", "rtsp://192.168.0.2:8554/a?", "rtsp://192.168.0.2:8554/a#secreta",
		"rtsp://192.168.0.2:8554/a#", "rtsp://192.168.0.2:8554/u:secreta@x", "rtsp://8.8.8.8:8554/a", "rtsp://camaras.local:8554/a", "rtsp://localhost:8554/a", "rtsp://0.0.0.0:8554/a", "rtsp://169.254.1.1:8554/a", "rtsp://[fd00::1]:8554/a",
		"rtsp://192.168.0.2:0/a", "rtsp://192.168.0.2/a", "rtsp://192.168.0.2:8554/", "rtsp://192.168.0.2:8554", "rtsp://192.168.0.2:8554/a/%2e%2e", "http://192.168.0.2:1984/a", "exec:secreta", "ffmpeg:rtsp://192.168.0.2:8554/a", "rtsp:secreta", "", "rtsp://192.168.0.2:x/secreta"} {
		if _, err := NewCameras("http://x", Store{}, map[string]string{cameraID: u}, http.DefaultClient, good); err == nil || strings.Contains(err.Error(), "secreta") {
			t.Errorf("%q: %v", u, err)
		}
	}
	if _, err := NewCameras("http://x", Store{}, map[string]string{"Cámara sala": "rtsp://127.0.0.1:8554/a"}, http.DefaultClient, good); err == nil {
		t.Error("la llave debe ser el id del equipo")
	}
}

func TestRestoresStreams(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{}}
	touched, throttles, entered := atomic.Int32{}, make(chan struct{}), make(chan struct{}, 1)
	touch := func(ctx context.Context, _ string, _ int) (time.Duration, error) {
		if touched.Add(1) == 3 { // en la segunda lectura: una cámara que tarda en contestar
			entered <- struct{}{}
			<-throttles
		}
		return 0, nil
	}
	c := cameras(t, g, Store{t.TempDir()}, map[string]string{cameraID: "rtsp://127.0.0.1:8554/a", otherID: "rtsp://127.0.0.1:8554/b"}, touch)
	or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.10", Type: "tapo", Stream: cameraID}, {Device: otherID, IP: "192.0.2.11", Type: "tapo", Stream: otherID}}}
	c.Restore(ctx, reading.Orders{})
	if g.read != 0 {
		t.Fatal("sin cámaras no hay qué preguntar")
	}
	if _, err := c.Read(ctx, or); err != nil || g.set != 2 {
		t.Fatal(g.set, err)
	}
	g.read = 0
	for range 4 { // todo en su lugar: una lista y nada más
		c.Restore(ctx, or)
	}
	if g.read != 4 || g.set != 2 || g.probed || touched.Load() != 2 {
		t.Fatal("solo se pregunta la lista", g.read, g.set, g.probed, touched.Load())
	}
	delete(g.streams, otherID)
	c.Restore(ctx, or)
	if g.set != 3 || len(g.streams) != 2 {
		t.Fatal("solo se repone el que falta", g.set, g.streams)
	}
	c.Restore(ctx, reading.Orders{Cameras: or.Cameras[:1]}) // quitar y cambiar son de Leer
	g.streams[cameraID] = "lo que sea"
	c.set[cameraID] = "otra"
	c.Restore(ctx, or)
	if g.set != 3 || len(g.streams) != 2 {
		t.Fatal("quitó o cambió lo que no faltaba", g.set, g.streams)
	}
	g.down = true
	c.Restore(ctx, or)
	g.down = false
	clear(g.streams)
	end := make(chan error)
	go func() { _, err := c.Read(ctx, or); end <- err }()
	<-entered
	g.with(func() { clear(g.streams) }) // se reinicia mientras una cámara no contesta
	ready := make(chan struct{})
	go func() { c.Restore(ctx, or); close(ready) }()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Error("una cámara lenta detiene la reposición")
	}
	close(throttles)
	if err := <-end; err != nil {
		t.Fatal(err)
	}
	<-ready
	if len(g.streams) != 2 || touched.Load() != 4 {
		t.Fatal("no repuso, o tocó las cámaras", g.streams, touched.Load())
	}
}

func TestWatchesStreamsEvery15s(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n, deliveries := 0, 0
		c, err := NewCameras("http://x", Store{}, map[string]string{cameraID: "rtsp://127.0.0.1:8554/a"}, &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			n++
			return nil, io.EOF // go2rtc caído: lo dice Leer, aquí se sigue intentando
		})}, good)
		if err != nil {
			t.Fatal(err)
		}
		cx, end := context.WithTimeout(ctx, 61*time.Second)
		defer end()
		or := reading.Orders{Cameras: []reading.Camera{{Device: cameraID, IP: "192.0.2.10", Type: "tapo", Stream: cameraID}}}
		if err := c.Watch(cx, func() reading.Orders { return or }, func(any, error) { deliveries++ }); err != nil || n != 4 || deliveries != 0 {
			t.Fatal(err, n, deliveries)
		}
	})
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCameras(t *testing.T) {
	g := &fakeGo2rtc{streams: map[string]string{"ajena": "rtsp://otra"}}
	set := g.streams
	a := Store{filepath.Join(t.TempDir(), "camaras")}
	live := error(nil)
	c := cameras(t, g, a, nil, func(context.Context, string, int) (time.Duration, error) { return 0, live })
	id := cameraID
	or := reading.Orders{Cameras: []reading.Camera{{Device: id, IP: "192.0.2.10", Type: "dahua", Channel: 2, Stream: "dvr_2"}}}
	x, err := c.Read(ctx, or)
	if err != nil || len(set) != 1 || x.([]reading.CameraData)[0].OK {
		t.Fatal("sin contraseña no se pone", set, err)
	}
	if err := a.Set(id, Credential{"u", "con/tra@ña"}); err != nil {
		t.Fatal(err)
	}
	if i, _ := os.Stat(filepath.Join(a.Folder, id+".json")); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	if err := a.Set("../x", Credential{}); err == nil {
		t.Fatal("se salió de la carpeta")
	}
	for range 2 {
		if x, err = c.Read(ctx, or); err != nil {
			t.Fatal(err)
		}
	}
	if g.set != 1 || set["dvr_2"] != "rtsp://u:con%2Ftra%40%C3%B1a@192.0.2.10:554/cam/realmonitor?channel=2&subtype=1" {
		t.Fatal(g.set, set)
	}
	if d := x.([]reading.CameraData)[0]; !d.OK || d.Codec != "h264" {
		t.Fatalf("%+v", d)
	}
	live = io.EOF
	if x, _ = c.Read(ctx, or); x.([]reading.CameraData)[0].OK {
		t.Fatal("no contesta y dice que sí")
	}
	if _, err = c.Read(ctx, reading.Orders{}); err != nil || len(set) != 1 || set["ajena"] == "" {
		t.Fatal("quita lo suyo y no lo ajeno", set, err)
	}
	if _, err = c.Read(ctx, or); err != nil {
		t.Fatal(err)
	}
	clear(set) // go2rtc se reinició: no guarda nada
	if _, err = c.Read(ctx, or); err != nil || set["dvr_2"] == "" {
		t.Fatal("no repuso el flujo", set, err)
	}
	clear(set)
	if _, err = c.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal("se atora quitando lo que go2rtc ya no tiene", err)
	}
	g.down = true
	if _, err := c.Read(ctx, or); err == nil || strings.Contains(err.Error(), "tra") {
		t.Fatal(err)
	}
}
