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

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/reading"
)

const (
	serial = "SERIEDEPRUEBA01"
	token  = "ficha-muy-secreta-de-prueba"
)

var ctx = context.Background()

// nube simulada: MQTT con TLS y un certificado que solo esta prueba acepta.
func cloud(t *testing.T, b *fakebroker.Broker) Account {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	t.Cleanup(s.Close)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go b.Serve(l)
	return Account{Server: l.Addr().String(), UID: "1234", Serial: serial, ClientID: "tonatiuh-0011223344556677", Token: token, TLS: s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
}

func secret(t *testing.T, texts ...string) {
	t.Helper()
	for _, x := range texts {
		if strings.Contains(x, "secreta") || strings.Contains(x, serial) {
			t.Fatal("salió un secreto:", x)
		}
	}
}

func TestAccount(t *testing.T) {
	rpath := filepath.Join(t.TempDir(), "x", "bambu-client")
	s := map[string]logging.Secret{"BAMBU_UID": "1234", "BAMBU_SERIAL": serial, "BAMBU_TOKEN": token}
	a, err := NewAccount("us.mqtt.bambulab.com:8883", rpath, s)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewAccount("us.mqtt.bambulab.com:8883", rpath, s)
	if err != nil || a.ClientID != b.ClientID || !shapeID.MatchString(a.ClientID) {
		t.Fatal("el client_id debe conservarse", a.ClientID, b.ClientID, err)
	}
	if i, _ := os.Stat(rpath); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	if c, _ := NewAccount("us.mqtt.bambulab.com:8883", rpath+"2", s); c.ClientID == a.ClientID {
		t.Fatal("otra instalación, otro client_id")
	}
	os.WriteFile(rpath, nil, 0o600) // quedó vacío en un corte de luz
	if c, err := NewAccount("us.mqtt.bambulab.com:8883", rpath, s); err != nil || !shapeID.MatchString(c.ClientID) {
		t.Fatal(err)
	}
	for _, h := range []string{"", "us.mqtt.bambulab.com", "ajeno.test:8883", "us.mqtt.bambulab.com.ajeno.test:8883", "x@us.mqtt.bambulab.com:8883", "us.mqtt.bambulab.com:1883"} {
		if _, err := NewAccount(h, rpath, s); err == nil {
			t.Error("aceptó", h)
		}
	}
	for k, v := range map[string]logging.Secret{"BAMBU_UID": "u_1", "BAMBU_SERIAL": "SERIE/+/#", "BAMBU_TOKEN": "con espacio secreta y salto\n"} {
		m := map[string]logging.Secret{"BAMBU_UID": "1234", "BAMBU_SERIAL": serial, "BAMBU_TOKEN": token}
		m[k] = v
		if _, err := NewAccount("us.mqtt.bambulab.com:8883", rpath, m); err == nil {
			t.Error("aceptó", k)
		} else {
			secret(t, err.Error())
		}
	}
	secret(t, fmt.Sprintf("%v %+v", a.Token, a.Token))
}

const complete = `{"print":{"gcode_state":"RUNNING","mc_percent":42,"mc_remaining_time":60,"layer_num":50,"total_layer_num":120,"nozzle_temper":219.5,"nozzle_target_temper":220,"bed_temper":60,"bed_target_temper":60,
"subtask_name":"pieza","task_id":"777","print_error":50348044,"hms":[{"attr":50331904,"code":65543},{"attr":50331904,"code":65543}],"lights_report":[{"node":"work_light","mode":"flashing"},{"node":"chamber_light","mode":"on"}],
"ams":{"tray_now":"1","ams":[{"id":"0","humidity":"3","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF"},{"id":"1","tray_type":"PETG","tray_color":"111111FF"},{"id":"2"}]}]}}}`

func TestPartialAccumulates(t *testing.T) {
	a := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	e := newState()
	if d := e.data(a); d.Online || d.Read != nil || d.State != "unknown" || d.AMS == nil || d.Errors == nil {
		t.Fatalf("%+v", d)
	}
	set := func(s string) reading.BambuData {
		t.Helper()
		if _, ok := e.apply([]byte(s), a); !ok {
			t.Fatal("unreadable", s)
		}
		return e.data(a)
	}
	d := set(complete)
	j, _ := json.Marshal(d)
	const want = `{"online":true,"state":"printing","progress":42,"layer":50,"layers":120,"remainingS":3600,"ends":"2026-01-02T04:04:05Z","task":"pieza","cover":true,"nozzle":{"current":219.5,"target":220},"bed":{"current":60,"target":60},"light":true,` +
		`"ams":[{"tray":1,"material":"PLA","color":"#ff0000","active":false},{"tray":2,"material":"PETG","color":"#111111","active":true}],"amsHumidity":3,"errors":["Error 0300-400C","Aviso HMS_0300_0100_0001_0007"],"read":"2026-01-02T03:04:05Z"}`
	if string(j) != want {
		t.Fatalf("\n%s\n%s", j, want)
	}
	a = a.Add(time.Minute)
	d = set(`{"print":{"mc_percent":43,"mc_remaining_time":"59","nozzle_temper":"no sé","ams":{"tray_now":"0"}}}`)
	if *d.Progress != 43 || *d.RemainingS != 3540 || d.Nozzle.Current != 219.5 || !*d.Light || len(d.AMS) != 2 || !d.AMS[0].Active || *d.Task != "piece" || d.Ends.Minute() != 4 {
		t.Fatalf("reemplazó en vez de acumular: %+v", d)
	}
	d = set(`{"print":{"print_error":0,"hms":[],"lights_report":[{"node":"chamber_light","mode":"off"}],"ams":{"ams":[{"id":"0","tray":[{"id":"1"}]}]}}}`)
	if len(d.Errors) != 0 || *d.Light || len(d.AMS) != 1 {
		t.Fatalf("%+v", d)
	}
	if d = set(`{"print":{"gcode_state":"FINISH","task_id":"0"}}`); d.State != "finished" || d.RemainingS != nil || d.Ends != nil || d.Cover {
		t.Fatalf("%+v", d)
	}
	if d = set(`{"event":{"event":"client.disconnected"}}`); d.Online {
		t.Fatal("dice conectada")
	}
	if r, _ := e.apply([]byte(`{"event":{"event":"client.connected"}}`), a); !r || !e.data(a).Online {
		t.Fatal("no volvió")
	}
	if e.data(a.Add(quiet)).Online {
		t.Fatal("callada y conectada")
	}
}

func FuzzApply(f *testing.F) {
	f.Add([]byte(complete))
	f.Add([]byte(`{"print":{"ams":{"ams":[{"id":-1,"tray":[{"id":99}]},7]},"hms":[null,{"attr":-1,"code":1e99}],"lights_report":{}}}`))
	f.Fuzz(func(t *testing.T, d []byte) {
		e := newState()
		e.apply(d, time.Unix(1, 0))
		if _, err := json.Marshal(e.data(time.Unix(2, 0))); err != nil || len(e.ams) > maxPieces {
			t.Fatal(err)
		}
	})
}

type receipt struct {
	mu   sync.Mutex
	d    []reading.BambuData
	errs []error
}

func (r *receipt) set(d any, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.errs = append(r.errs, err)
	} else {
		r.d = append(r.d, d.(reading.BambuData))
	}
}

func (r *receipt) last() (n int, d reading.BambuData, errs int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n = len(r.d); n > 0 {
		d = r.d[n-1]
	}
	return n, d, len(r.errs)
}

func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pasó:", what)
}

func TestModuleSubscribesAsksAndReconnects(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	partial := complete
	b := &fakebroker.Broker{OnPublish: func(c net.Conn, topic, d string) {
		mu.Lock()
		defer mu.Unlock()
		conn = c
		fakebroker.Publish(c, "device/otra/report", `{"print":{"subtask_name":"ajena"}}`)
		fakebroker.Publish(c, "device/"+serial+"/report", partial)
	}}
	m := NewModule(cloud(t, b), time.Now)
	m.Every = 10 * time.Millisecond
	r := &receipt{}
	c, end := context.WithCancel(ctx)
	defer end()
	ended := make(chan error, 1)
	run := func() { go func() { ended <- m.Run(c, nil, r.set) }() }
	run()
	until(t, "primera entrega", func() bool { n, d, _ := r.last(); return n > 0 && *d.Task == "piece" })
	b.View(func() {
		p := b.Published["device/"+serial+"/request"]
		if b.User != "u_1234" || b.Password != token || b.ClientID != m.Account.ClientID || len(b.Topics) != 1 || b.Topics[0] != "device/"+serial+"/report" || len(p) != 1 || p[0] != requestAll || len(b.Published) != 1 {
			t.Errorf("%+v %+v", b.Topics, b.Published)
		}
	})
	if m.task() != "777" {
		t.Fatal(m.task())
	}
	mu.Lock()
	partial = `{"print":{"mc_percent":90}}`
	conn.Close() // se corta
	mu.Unlock()
	err := <-ended
	if err == nil || errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
	secret(t, err.Error())
	run() // lo que hace el motor
	until(t, "conserva lo sabido al reconectar", func() bool { _, d, _ := r.last(); return d.Progress != nil && *d.Progress == 90 && *d.Task == "piece" })
	end()
	<-ended
}

func TestLightSeesImmediately(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	b := &fakebroker.Broker{OnPublish: func(c net.Conn, _, _ string) { mu.Lock(); conn = c; mu.Unlock() }}
	m := NewModule(cloud(t, b), time.Now)
	m.Every = time.Hour
	r := &receipt{}
	c, end := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() { ended <- m.Run(c, nil, r.set) }()
	until(t, "conectar", func() bool { mu.Lock(); defer mu.Unlock(); return conn != nil })
	mu.Lock()
	fakebroker.Publish(conn, "device/"+serial+"/report", `{"print":{"lights_report":[{"node":"chamber_light","mode":"on"}]}}`)
	mu.Unlock()
	until(t, "entregar la luz", func() bool { n, d, _ := r.last(); return n == 1 && d.Light != nil && *d.Light })
	end()
	<-ended
}

// Cambios seguidos: lo que llega poco después de una entrega sale al cumplirse la espera, junto y sin aguardar al tic.
func TestConsecutiveLightNotWaitToTic(t *testing.T) {
	var mu sync.Mutex
	var conn net.Conn
	b := &fakebroker.Broker{OnPublish: func(c net.Conn, _, _ string) { mu.Lock(); conn = c; mu.Unlock() }}
	m := NewModule(cloud(t, b), time.Now)
	m.Every = time.Hour
	r := &receipt{}
	c, end := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() { ended <- m.Run(c, nil, r.set) }()
	until(t, "conectar", func() bool { mu.Lock(); defer mu.Unlock(); return conn != nil })
	light := func(mode string) {
		mu.Lock()
		defer mu.Unlock()
		fakebroker.Publish(conn, "device/"+serial+"/report", `{"print":{"lights_report":[{"node":"chamber_light","mode":"`+mode+`"}]}}`)
	}
	light("on")
	until(t, "entregar la primera", func() bool { n, _, _ := r.last(); return n == 1 })
	light("off")
	light("on")
	light("off")
	until(t, "entregar la última", func() bool { _, d, _ := r.last(); return d.Light != nil && !*d.Light })
	if n, _, _ := r.last(); n != 2 {
		t.Errorf("%d entregas: la espera no juntó los cambios", n)
	}
	end()
	<-ended
}

func TestRejectionNotRetries(t *testing.T) {
	for _, b := range []*fakebroker.Broker{{Code: 5}, {DenyTopics: true}} {
		m := NewModule(cloud(t, b), time.Now)
		r := &receipt{}
		c, end := context.WithCancel(ctx)
		ended := make(chan error, 1)
		go func() { ended <- m.Run(c, nil, r.set) }()
		until(t, "avisar", func() bool { _, _, n := r.last(); return n == 1 })
		select {
		case err := <-ended:
			t.Fatal("regresó: el motor reconectaría", err)
		case <-time.After(300 * time.Millisecond):
		}
		if !errors.Is(r.errs[0], ErrRejected) || !strings.Contains(r.errs[0].Error(), "Vuelve a vincular") {
			t.Fatal(r.errs)
		}
		secret(t, r.errs[0].Error())
		b.View(func() {
			if b.Connections != 1 {
				t.Error("conexiones:", b.Connections)
			}
		})
		end()
		if err := <-ended; err != nil {
			t.Fatal(err)
		}
	}
}

func TestForeignCertificate(t *testing.T) {
	c := cloud(t, &fakebroker.Broker{})
	c.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	if _, err := c.open(ctx); !errors.Is(err, errConnection) {
		t.Fatal(err)
	}
}

func TestLight(t *testing.T) {
	responds := func(f func(n, mode string) string) *fakebroker.Broker {
		return &fakebroker.Broker{OnPublish: func(c net.Conn, topic, d string) {
			var m struct {
				System struct {
					N    string `json:"sequence_id"`
					Com  string `json:"command"`
					Node string `json:"led_node"`
					Mode string `json:"led_mode"`
				} `json:"system"`
			}
			if json.Unmarshal([]byte(d), &m) != nil || topic != "device/"+serial+"/request" || m.System.Com != "ledctrl" || m.System.Node != "chamber_light" {
				t.Error(topic, d)
			}
			fakebroker.Publish(c, "device/"+serial+"/report", f(m.System.N, m.System.Mode))
		}}
	}
	for name, x := range map[string]struct {
		b *fakebroker.Broker
		e error
	}{
		"confirmada": {b: responds(func(n, _ string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"` + n + `","result":"success"}}`
		}), e: nil},
		"por reporte": {b: responds(func(_, m string) string {
			return `{"print":{"lights_report":[{"node":"chamber_light","mode":"` + m + `"}]}}`
		}), e: nil},
		"negada": {b: responds(func(n, _ string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"` + n + `","result":"failed"}}`
		}), e: ErrDenied},
		"de otro": {b: responds(func(string, string) string {
			return `{"system":{"command":"ledctrl","sequence_id":"x","result":"success"}}`
		}), e: ErrNoConfirm},
		"al revés": {b: responds(func(string, string) string {
			return `{"print":{"lights_report":[{"node":"chamber_light","mode":"other"}]}}`
		}), e: ErrNoConfirm},
		"rejected": {b: &fakebroker.Broker{Code: 5}, e: ErrRejected},
	} {
		for _, si := range []bool{true, false} {
			c, end := context.WithTimeout(ctx, 500*time.Millisecond)
			err := cloud(t, x.b).Light(c, si)
			end()
			if !errors.Is(err, x.e) || x.e == nil && err != nil {
				t.Error(name, si, err)
			}
			if err != nil {
				secret(t, err.Error())
			}
		}
	}
}

func img(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// tienda simulada: todo host acaba en el servidor de la prueba.
type store struct {
	mu       sync.Mutex
	asks     []string
	cover    string
	state    int
	body     []byte
	profiles map[string]string
}

func (x *store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.asks = append(x.asks, r.Host+r.URL.Path)
	x.profiles[r.Host] = r.Header.Get("Authorization")
	if r.Host == "api.bambulab.com" {
		if x.state != 0 {
			w.Header().Set("Location", "https://ajeno.test/")
			w.WriteHeader(x.state)
			return
		}
		fmt.Fprintf(w, `{"hits":[{"id":776,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/vieja.png"},{"id":777,"deviceId":"OTRA","cover":"https://public-cdn.bblmw.com/otra.png"},{"id":777,"deviceId":%q,"cover":%q}]}`, serial, serial, x.cover)
		return
	}
	w.Write(x.body)
}

func (x *store) requested() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string{}, x.asks...)
}

func covers(t *testing.T, x *store, log *slog.Logger) (*Covers, *time.Time) {
	t.Helper()
	x.profiles = map[string]string{}
	s := httptest.NewTLSServer(x)
	t.Cleanup(s.Close)
	floorPlan := httptest.NewServer(x)
	t.Cleanup(floorPlan.Close)
	h := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) { // ni sin cifrar se sale de la prueba
		return (&net.Dialer{}).DialContext(ctx, network, floorPlan.Listener.Addr().String())
	}, DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(ctx, network, s.Listener.Addr().String())
	}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	a := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	m := NewModule(Account{Serial: serial, Token: token}, func() time.Time { return a })
	m.e.apply([]byte(complete), a)
	return &Covers{Module: m, H: h, Log: log}, &a
}

func TestCover(t *testing.T) {
	x := &store{cover: "https://public-cdn.bblmw.com/buena.png?firma=secreta", body: img(t, 9)}
	p, _ := covers(t, x, slog.New(slog.DiscardHandler))
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if d, err := p.Fetch(ctx); err != nil || !bytes.Equal(d, x.body) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if l := x.requested(); len(l) != 2 || l[1] != "public-cdn.bblmw.com/buena.png" || x.profiles["api.bambulab.com"] != "Bearer "+token || x.profiles["public-cdn.bblmw.com"] != "" {
		t.Fatal("caché y token solo a la API:", l)
	}
	p.Module.e.apply([]byte(`{"print":{"task_id":"776"}}`), time.Now())
	if _, err := p.Fetch(ctx); err != nil || len(x.requested()) != 4 {
		t.Fatal("tarea nueva, portada nueva", err, x.requested())
	}
	p.Module.e.apply([]byte(`{"print":{"task_id":"0"}}`), time.Now())
	if _, err := p.Fetch(ctx); fault.From(err) == nil || fault.From(err).HTTP != 404 || len(x.requested()) != 4 {
		t.Fatal(err)
	}
}

func TestCoverOfEveryHost(t *testing.T) {
	if !slices.Contains(coverHosts, "or-cloud-model-prod.s3.us-west-2.amazonaws.com") { // visto en el servidor (2026-12)
		t.Error("falta el host de S3 sin dualstack")
	}
	for _, h := range coverHosts {
		x := &store{cover: "https://" + h + "/a.png?firma=secreta", body: img(t, 9)}
		p, _ := covers(t, x, slog.New(slog.DiscardHandler))
		if d, err := p.Fetch(ctx); err != nil || !bytes.Equal(d, x.body) || x.profiles[h] != "" {
			t.Error(h, err)
		}
	}
}

func TestBadCover(t *testing.T) {
	good := "https://public-cdn.bblmw.com/a.png?firma=secreta"
	for name, c := range map[string]struct {
		x         *store
		requested int
		http      int
	}{
		"host ajeno":      {x: &store{cover: "https://ajeno.test/a.png?firma=secreta"}, requested: 1, http: 503},
		"host parecido":   {x: &store{cover: "https://public-cdn.bblmw.com.ajeno.test/a.png"}, requested: 1, http: 503},
		"home":            {x: &store{cover: "https://127.0.0.1/a.png"}, requested: 1, http: 503},
		"otra región":     {x: &store{cover: "https://or-cloud-model-prod.s3.us-east-1.amazonaws.com/a.png"}, requested: 1, http: 503},
		"otro bucket":     {x: &store{cover: "https://ajeno.s3.us-west-2.amazonaws.com/or-cloud-model-prod/a.png"}, requested: 1, http: 503},
		"otro puerto":     {x: &store{cover: "https://public-cdn.bblmw.com:8443/a.png"}, requested: 1, http: 503},
		"con usuario":     {x: &store{cover: "https://public-cdn.bblmw.com@ajeno.test/a.png"}, requested: 1, http: 503},
		"sin cifrar":      {x: &store{cover: "http://public-cdn.bblmw.com/a.png", body: img(t, 9)}, requested: 1, http: 503},
		"sin portada":     {x: &store{}, requested: 1, http: 404},
		"redirige":        {x: &store{cover: good, state: 302}, requested: 1, http: 503},
		"enorme":          {x: &store{cover: good, body: append(img(t, 9), make([]byte, maxCover)...)}, requested: 2, http: 503},
		"lado enorme":     {x: &store{cover: good, body: img(t, maxSide+1)}, requested: 2, http: 503},
		"no es imagen":    {x: &store{cover: good, body: []byte("<svg onload=alert(1)>")}, requested: 2, http: 503},
		"token rechazado": {x: &store{cover: good, state: 401}, requested: 1, http: 503},
	} {
		var b bytes.Buffer
		p, a := covers(t, c.x, slog.New(slog.NewTextHandler(&b, nil)))
		for range 3 { // tras fallar no insiste
			d, err := p.Fetch(ctx)
			if f := fault.From(err); d != nil || f == nil || f.HTTP != c.http {
				t.Error(name, err)
				continue
			}
			secret(t, err.Error(), b.String())
		}
		if l := c.x.requested(); len(l) != c.requested {
			t.Error(name, l)
		}
		*a = a.Add(rest + time.Second)
		p.Fetch(ctx)
		other := 2 * c.requested
		if c.x.state == 401 { // rechazado: nunca
			other = c.requested
		}
		if l := c.x.requested(); len(l) != other {
			t.Error(name, "después de reposar:", l)
		}
	}
}
