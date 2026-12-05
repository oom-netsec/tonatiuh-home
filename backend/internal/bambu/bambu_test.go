package bambu

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt/brokerfalso"
	"tonatiuh/backend/internal/registro"
)

const (
	serie = "SERIEDEPRUEBA01"
	ficha = "ficha-muy-secreta-de-prueba"
)

var ctx = context.Background()

// nube simulada: MQTT con TLS y un certificado que solo esta prueba acepta.
func nube(t *testing.T, b *brokerfalso.Broker) Cuenta {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	t.Cleanup(s.Close)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go b.Servir(l)
	return Cuenta{Servidor: l.Addr().String(), UID: "1234", Serie: serie, ClienteID: "tonatiuh-0011223344556677", Token: ficha, TLS: s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
}

func secreto(t *testing.T, textos ...string) {
	t.Helper()
	for _, x := range textos {
		if strings.Contains(x, "secreta") || strings.Contains(x, serie) {
			t.Fatal("salió un secreto:", x)
		}
	}
}

func TestCuenta(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "x", "bambu-cliente")
	s := map[string]registro.Secreto{"BAMBU_UID": "1234", "BAMBU_SERIE": serie, "BAMBU_TOKEN": ficha}
	a, err := NuevaCuenta("us.mqtt.bambulab.com:8883", ruta, s)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NuevaCuenta("us.mqtt.bambulab.com:8883", ruta, s)
	if err != nil || a.ClienteID != b.ClienteID || !formaID.MatchString(a.ClienteID) {
		t.Fatal("el client_id debe conservarse", a.ClienteID, b.ClienteID, err)
	}
	if i, _ := os.Stat(ruta); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	if c, _ := NuevaCuenta("us.mqtt.bambulab.com:8883", ruta+"2", s); c.ClienteID == a.ClienteID {
		t.Fatal("otra instalación, otro client_id")
	}
	os.WriteFile(ruta, nil, 0o600) // quedó vacío en un corte de luz
	if c, err := NuevaCuenta("us.mqtt.bambulab.com:8883", ruta, s); err != nil || !formaID.MatchString(c.ClienteID) {
		t.Fatal(err)
	}
	for _, h := range []string{"", "us.mqtt.bambulab.com", "ajeno.test:8883", "us.mqtt.bambulab.com.ajeno.test:8883", "x@us.mqtt.bambulab.com:8883", "us.mqtt.bambulab.com:1883"} {
		if _, err := NuevaCuenta(h, ruta, s); err == nil {
			t.Error("aceptó", h)
		}
	}
	for k, v := range map[string]registro.Secreto{"BAMBU_UID": "u_1", "BAMBU_SERIE": "SERIE/+/#", "BAMBU_TOKEN": "con espacio secreta y salto\n"} {
		m := map[string]registro.Secreto{"BAMBU_UID": "1234", "BAMBU_SERIE": serie, "BAMBU_TOKEN": ficha}
		m[k] = v
		if _, err := NuevaCuenta("us.mqtt.bambulab.com:8883", ruta, m); err == nil {
			t.Error("aceptó", k)
		} else {
			secreto(t, err.Error())
		}
	}
	secreto(t, fmt.Sprintf("%v %+v", a.Token, a.Token))
}

const completo = `{"print":{"gcode_state":"RUNNING","mc_percent":42,"mc_remaining_time":60,"layer_num":50,"total_layer_num":120,"nozzle_temper":219.5,"nozzle_target_temper":220,"bed_temper":60,"bed_target_temper":60,
"subtask_name":"pieza","task_id":"777","print_error":50348044,"hms":[{"attr":50331904,"code":65543},{"attr":50331904,"code":65543}],"lights_report":[{"node":"work_light","mode":"flashing"},{"node":"chamber_light","mode":"on"}],
"ams":{"tray_now":"1","ams":[{"id":"0","humidity":"3","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF"},{"id":"1","tray_type":"PETG","tray_color":"111111FF"},{"id":"2"}]}]}}}`

func TestAcumulaParciales(t *testing.T) {
	a := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	e := nuevoEstado()
	if d := e.datos(a); d.EnLinea || d.Leido != nil || d.Estado != "desconocido" || d.AMS == nil || d.Errores == nil {
		t.Fatalf("%+v", d)
	}
	poner := func(s string) lectura.DatosBambu {
		t.Helper()
		if _, ok := e.aplicar([]byte(s), a); !ok {
			t.Fatal("ilegible", s)
		}
		return e.datos(a)
	}
	d := poner(completo)
	j, _ := json.Marshal(d)
	const quiero = `{"enLinea":true,"estado":"imprimiendo","avance":42,"capa":50,"capas":120,"restanteS":3600,"termina":"2026-01-02T04:04:05Z","tarea":"pieza","portada":true,"boquilla":{"actual":219.5,"objetivo":220},"cama":{"actual":60,"objetivo":60},"luz":true,` +
		`"ams":[{"bandeja":1,"material":"PLA","color":"#ff0000","activa":false},{"bandeja":2,"material":"PETG","color":"#111111","activa":true}],"humedadAms":3,"errores":["Error 0300-400C","Aviso HMS_0300_0100_0001_0007"],"leido":"2026-01-02T03:04:05Z"}`
	if string(j) != quiero {
		t.Fatalf("\n%s\n%s", j, quiero)
	}
	a = a.Add(time.Minute)
	d = poner(`{"print":{"mc_percent":43,"mc_remaining_time":"59","nozzle_temper":"no sé","ams":{"tray_now":"0"}}}`)
	if *d.Avance != 43 || *d.RestanteS != 3540 || d.Boquilla.Actual != 219.5 || !*d.Luz || len(d.AMS) != 2 || !d.AMS[0].Activa || *d.Tarea != "pieza" || d.Termina.Minute() != 4 {
		t.Fatalf("reemplazó en vez de acumular: %+v", d)
	}
	d = poner(`{"print":{"print_error":0,"hms":[],"lights_report":[{"node":"chamber_light","mode":"off"}],"ams":{"ams":[{"id":"0","tray":[{"id":"1"}]}]}}}`)
	if len(d.Errores) != 0 || *d.Luz || len(d.AMS) != 1 {
		t.Fatalf("%+v", d)
	}
	if d = poner(`{"print":{"gcode_state":"FINISH","task_id":"0"}}`); d.Estado != "terminada" || d.RestanteS != nil || d.Termina != nil || d.Portada {
		t.Fatalf("%+v", d)
	}
	if d = poner(`{"event":{"event":"client.disconnected"}}`); d.EnLinea {
		t.Fatal("dice conectada")
	}
	if r, _ := e.aplicar([]byte(`{"event":{"event":"client.connected"}}`), a); !r || !e.datos(a).EnLinea {
		t.Fatal("no volvió")
	}
	if e.datos(a.Add(callada)).EnLinea {
		t.Fatal("callada y conectada")
	}
}

func FuzzAplicar(f *testing.F) {
	f.Add([]byte(completo))
	f.Add([]byte(`{"print":{"ams":{"ams":[{"id":-1,"tray":[{"id":99}]},7]},"hms":[null,{"attr":-1,"code":1e99}],"lights_report":{}}}`))
	f.Fuzz(func(t *testing.T, d []byte) {
		e := nuevoEstado()
		e.aplicar(d, time.Unix(1, 0))
		if _, err := json.Marshal(e.datos(time.Unix(2, 0))); err != nil || len(e.ams) > maxPiezas {
			t.Fatal(err)
		}
	})
}

type recibo struct {
	mu   sync.Mutex
	d    []lectura.DatosBambu
	errs []error
}

func (r *recibo) poner(d any, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.errs = append(r.errs, err)
	} else {
		r.d = append(r.d, d.(lectura.DatosBambu))
	}
}

func (r *recibo) ultimo() (n int, d lectura.DatosBambu, errs int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n = len(r.d); n > 0 {
		d = r.d[n-1]
	}
	return n, d, len(r.errs)
}

func hasta(t *testing.T, que string, f func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pasó:", que)
}

func TestModuloSeSuscribePideYReconecta(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	parcial := completo
	b := &brokerfalso.Broker{AlPublicar: func(c net.Conn, tema, d string) {
		mu.Lock()
		defer mu.Unlock()
		conn = c
		brokerfalso.Publicar(c, "device/otra/report", `{"print":{"subtask_name":"ajena"}}`)
		brokerfalso.Publicar(c, "device/"+serie+"/report", parcial)
	}}
	m := NuevoModulo(nube(t, b), time.Now)
	m.Cada = 10 * time.Millisecond
	r := &recibo{}
	c, fin := context.WithCancel(ctx)
	defer fin()
	acabo := make(chan error, 1)
	correr := func() { go func() { acabo <- m.Correr(c, nil, r.poner) }() }
	correr()
	hasta(t, "primera entrega", func() bool { n, d, _ := r.ultimo(); return n > 0 && *d.Tarea == "pieza" })
	b.Ver(func() {
		p := b.Publicado["device/"+serie+"/request"]
		if b.Usuario != "u_1234" || b.Contrasena != ficha || b.ClienteID != m.Cuenta.ClienteID || len(b.Temas) != 1 || b.Temas[0] != "device/"+serie+"/report" || len(p) != 1 || p[0] != pedirTodo || len(b.Publicado) != 1 {
			t.Errorf("%+v %+v", b.Temas, b.Publicado)
		}
	})
	if m.tarea() != "777" {
		t.Fatal(m.tarea())
	}
	mu.Lock()
	parcial = `{"print":{"mc_percent":90}}`
	conn.Close() // se corta
	mu.Unlock()
	err := <-acabo
	if err == nil || errors.Is(err, ErrRechazada) {
		t.Fatal(err)
	}
	secreto(t, err.Error())
	correr() // lo que hace el motor
	hasta(t, "conserva lo sabido al reconectar", func() bool { _, d, _ := r.ultimo(); return d.Avance != nil && *d.Avance == 90 && *d.Tarea == "pieza" })
	fin()
	<-acabo
}

func TestLaLuzSeVeEnseguida(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	b := &brokerfalso.Broker{AlPublicar: func(c net.Conn, _, _ string) { mu.Lock(); conn = c; mu.Unlock() }}
	m := NuevoModulo(nube(t, b), time.Now)
	m.Cada = time.Hour
	r := &recibo{}
	c, fin := context.WithCancel(ctx)
	acabo := make(chan error, 1)
	go func() { acabo <- m.Correr(c, nil, r.poner) }()
	hasta(t, "conectar", func() bool { mu.Lock(); defer mu.Unlock(); return conn != nil })
	mu.Lock()
	brokerfalso.Publicar(conn, "device/"+serie+"/report", `{"print":{"lights_report":[{"node":"chamber_light","mode":"on"}]}}`)
	mu.Unlock()
	hasta(t, "entregar la luz", func() bool { n, d, _ := r.ultimo(); return n == 1 && d.Luz != nil && *d.Luz })
	fin()
	<-acabo
}

// Cambios seguidos: lo que llega poco después de una entrega sale al cumplirse la espera, junto y sin aguardar al tic.
func TestLaLuzSeguidaNoEsperaAlTic(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	b := &brokerfalso.Broker{AlPublicar: func(c net.Conn, _, _ string) { mu.Lock(); conn = c; mu.Unlock() }}
	m := NuevoModulo(nube(t, b), time.Now)
	m.Cada = time.Hour
	r := &recibo{}
	c, fin := context.WithCancel(ctx)
	acabo := make(chan error, 1)
	go func() { acabo <- m.Correr(c, nil, r.poner) }()
	hasta(t, "conectar", func() bool { mu.Lock(); defer mu.Unlock(); return conn != nil })
	luz := func(modo string) {
		mu.Lock()
		defer mu.Unlock()
		brokerfalso.Publicar(conn, "device/"+serie+"/report", `{"print":{"lights_report":[{"node":"chamber_light","mode":"`+modo+`"}]}}`)
	}
	luz("on")
	hasta(t, "entregar la primera", func() bool { n, _, _ := r.ultimo(); return n == 1 })
	luz("off")
	luz("on")
	luz("off")
	hasta(t, "entregar la última", func() bool { _, d, _ := r.ultimo(); return d.Luz != nil && !*d.Luz })
	if n, _, _ := r.ultimo(); n != 2 {
		t.Errorf("%d entregas: la espera no juntó los cambios", n)
	}
	fin()
	<-acabo
}

func TestRechazoNoSeReintenta(t *testing.T) {
	for _, b := range []*brokerfalso.Broker{{Codigo: 5}, {NegarTemas: true}} {
		m := NuevoModulo(nube(t, b), time.Now)
		r := &recibo{}
		c, fin := context.WithCancel(ctx)
		acabo := make(chan error, 1)
		go func() { acabo <- m.Correr(c, nil, r.poner) }()
		hasta(t, "avisar", func() bool { _, _, n := r.ultimo(); return n == 1 })
		select {
		case err := <-acabo:
			t.Fatal("regresó: el motor reconectaría", err)
		case <-time.After(300 * time.Millisecond):
		}
		if !errors.Is(r.errs[0], ErrRechazada) || !strings.Contains(r.errs[0].Error(), "Vuelve a vincular") {
			t.Fatal(r.errs)
		}
		secreto(t, r.errs[0].Error())
		b.Ver(func() {
			if b.Conexiones != 1 {
				t.Error("conexiones:", b.Conexiones)
			}
		})
		fin()
		if err := <-acabo; err != nil {
			t.Fatal(err)
		}
	}
}

func TestCertificadoAjeno(t *testing.T) {
	c := nube(t, &brokerfalso.Broker{})
	c.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	if _, err := c.abrir(ctx); !errors.Is(err, errConexion) {
		t.Fatal(err)
	}
}

func TestLuz(t *testing.T) {
	responde := func(f func(n, modo string) string) *brokerfalso.Broker {
		return &brokerfalso.Broker{AlPublicar: func(c net.Conn, tema, d string) {
			var m struct {
				System struct {
					N    string `json:"sequence_id"`
					Com  string `json:"command"`
					Nodo string `json:"led_node"`
					Modo string `json:"led_mode"`
				} `json:"system"`
			}
			if json.Unmarshal([]byte(d), &m) != nil || tema != "device/"+serie+"/request" || m.System.Com != "ledctrl" || m.System.Nodo != "chamber_light" {
				t.Error(tema, d)
			}
			brokerfalso.Publicar(c, "device/"+serie+"/report", f(m.System.N, m.System.Modo))
		}}
	}
	for nombre, x := range map[string]struct {
		b *brokerfalso.Broker
		e error
	}{
		"confirmada": {responde(func(n, _ string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"` + n + `","result":"success"}}`
		}), nil},
		"por reporte": {responde(func(_, m string) string {
			return `{"print":{"lights_report":[{"node":"chamber_light","mode":"` + m + `"}]}}`
		}), nil},
		"negada": {responde(func(n, _ string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"` + n + `","result":"failed"}}`
		}), ErrNegada},
		"de otro": {responde(func(string, string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"x","result":"success"}}`
		}), ErrSinConfirmar},
		"al revés": {responde(func(string, string) string {
			return `{"print":{"lights_report":[{"node":"chamber_light","mode":"otro"}]}}`
		}), ErrSinConfirmar},
		"rechazada": {&brokerfalso.Broker{Codigo: 5}, ErrRechazada},
	} {
		for _, si := range []bool{true, false} {
			c, fin := context.WithTimeout(ctx, 500*time.Millisecond)
			err := nube(t, x.b).Luz(c, si)
			fin()
			if !errors.Is(err, x.e) || x.e == nil && err != nil {
				t.Error(nombre, si, err)
			}
			if err != nil {
				secreto(t, err.Error())
			}
		}
	}
}

func imagen(t *testing.T, lado int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, lado, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tienda simulada: todo host acaba en el servidor de la prueba.
type tienda struct {
	mu     sync.Mutex
	pide   []string
	cover  string
	estado int
	cuerpo []byte
	fichas map[string]string
}

func (x *tienda) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.pide = append(x.pide, r.Host+r.URL.Path)
	x.fichas[r.Host] = r.Header.Get("Authorization")
	if r.Host == "api.bambulab.com" {
		if x.estado != 0 {
			w.Header().Set("Location", "https://ajeno.test/")
			w.WriteHeader(x.estado)
			return
		}
		fmt.Fprintf(w, `{"hits":[{"id":776,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/vieja.png"},{"id":777,"deviceId":"OTRA","cover":"https://public-cdn.bblmw.com/otra.png"},{"id":777,"deviceId":%q,"cover":%q}]}`, serie, serie, x.cover)
		return
	}
	w.Write(x.cuerpo)
}

func (x *tienda) pidio() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string{}, x.pide...)
}

func portadas(t *testing.T, x *tienda, log *slog.Logger) (*Portadas, *time.Time) {
	t.Helper()
	x.fichas = map[string]string{}
	s := httptest.NewTLSServer(x)
	t.Cleanup(s.Close)
	plano := httptest.NewServer(x)
	t.Cleanup(plano.Close)
	h := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, red, _ string) (net.Conn, error) { // ni sin cifrar se sale de la prueba
		return (&net.Dialer{}).DialContext(ctx, red, plano.Listener.Addr().String())
	}, DialTLSContext: func(ctx context.Context, red, _ string) (net.Conn, error) {
		return (&tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, red, s.Listener.Addr().String())
	}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	a := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m := NuevoModulo(Cuenta{Serie: serie, Token: ficha}, func() time.Time { return a })
	m.e.aplicar([]byte(completo), a)
	return &Portadas{Modulo: m, H: h, Log: log}, &a
}

func TestPortada(t *testing.T) {
	x := &tienda{cover: "https://public-cdn.bblmw.com/buena.png?firma=secreta", cuerpo: imagen(t, 9)}
	p, _ := portadas(t, x, slog.New(slog.DiscardHandler))
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if d, err := p.Traer(ctx); err != nil || !bytes.Equal(d, x.cuerpo) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if l := x.pidio(); len(l) != 2 || l[1] != "public-cdn.bblmw.com/buena.png" || x.fichas["api.bambulab.com"] != "Bearer "+ficha || x.fichas["public-cdn.bblmw.com"] != "" {
		t.Fatal("caché y token solo a la API:", l)
	}
	p.Modulo.e.aplicar([]byte(`{"print":{"task_id":"776"}}`), time.Now())
	if _, err := p.Traer(ctx); err != nil || len(x.pidio()) != 4 {
		t.Fatal("tarea nueva, portada nueva", err, x.pidio())
	}
	p.Modulo.e.aplicar([]byte(`{"print":{"task_id":"0"}}`), time.Now())
	if _, err := p.Traer(ctx); fallo.De(err) == nil || fallo.De(err).HTTP != 404 || len(x.pidio()) != 4 {
		t.Fatal(err)
	}
}

func TestPortadaDeCadaHost(t *testing.T) {
	if !slices.Contains(hostsPortada, "or-cloud-model-prod.s3.us-west-2.amazonaws.com") { // visto en el servidor (2026-12)
		t.Error("falta el host de S3 sin dualstack")
	}
	for _, h := range hostsPortada {
		x := &tienda{cover: "https://" + h + "/a.png?firma=secreta", cuerpo: imagen(t, 9)}
		p, _ := portadas(t, x, slog.New(slog.DiscardHandler))
		if d, err := p.Traer(ctx); err != nil || !bytes.Equal(d, x.cuerpo) || x.fichas[h] != "" {
			t.Error(h, err)
		}
	}
}

func TestPortadaMala(t *testing.T) {
	buena := "https://public-cdn.bblmw.com/a.png?firma=secreta"
	for nombre, c := range map[string]struct {
		x     *tienda
		pidio int
		http  int
	}{
		"host ajeno":      {&tienda{cover: "https://ajeno.test/a.png?firma=secreta"}, 1, 503},
		"host parecido":   {&tienda{cover: "https://public-cdn.bblmw.com.ajeno.test/a.png"}, 1, 503},
		"casa":            {&tienda{cover: "https://127.0.0.1/a.png"}, 1, 503},
		"otra región":     {&tienda{cover: "https://or-cloud-model-prod.s3.us-east-1.amazonaws.com/a.png"}, 1, 503},
		"otro bucket":     {&tienda{cover: "https://ajeno.s3.us-west-2.amazonaws.com/or-cloud-model-prod/a.png"}, 1, 503},
		"otro puerto":     {&tienda{cover: "https://public-cdn.bblmw.com:8443/a.png"}, 1, 503},
		"con usuario":     {&tienda{cover: "https://public-cdn.bblmw.com@ajeno.test/a.png"}, 1, 503},
		"sin cifrar":      {&tienda{cover: "http://public-cdn.bblmw.com/a.png", cuerpo: imagen(t, 9)}, 1, 503},
		"sin portada":     {&tienda{}, 1, 404},
		"redirige":        {&tienda{cover: buena, estado: 302}, 1, 503},
		"enorme":          {&tienda{cover: buena, cuerpo: append(imagen(t, 9), make([]byte, maxPortada)...)}, 2, 503},
		"lado enorme":     {&tienda{cover: buena, cuerpo: imagen(t, maxLado+1)}, 2, 503},
		"no es imagen":    {&tienda{cover: buena, cuerpo: []byte("<svg onload=alert(1)>")}, 2, 503},
		"token rechazado": {&tienda{cover: buena, estado: 401}, 1, 503},
	} {
		var b bytes.Buffer
		p, a := portadas(t, c.x, slog.New(slog.NewTextHandler(&b, nil)))
		for range 3 { // tras fallar no insiste
			d, err := p.Traer(ctx)
			if f := fallo.De(err); d != nil || f == nil || f.HTTP != c.http {
				t.Error(nombre, err)
				continue
			}
			secreto(t, err.Error(), b.String())
		}
		if l := c.x.pidio(); len(l) != c.pidio {
			t.Error(nombre, l)
		}
		*a = a.Add(reposo + time.Second)
		p.Traer(ctx)
		otra := 2 * c.pidio
		if c.x.estado == 401 { // rechazado: nunca
			otra = c.pidio
		}
		if l := c.x.pidio(); len(l) != otra {
			t.Error(nombre, "después de reposar:", l)
		}
	}
}
