package net

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

var ctx = context.Background()

func TestProbes(t *testing.T) {
	n := 0
	s := Probes{
		Eco: func(_ context.Context, ip string, sec int) (time.Duration, error) {
			if ip == "192.0.2.1" || (ip == "192.0.2.2" && sec == 1) {
				return 2 * time.Millisecond, nil
			}
			return 0, errors.New("tiempo agotado")
		},
		Touch: func(_ context.Context, ip string, _ int) (time.Duration, error) {
			n++
			if ip == "192.0.2.4" {
				return time.Millisecond, nil
			}
			return 0, syscall.ECONNREFUSED
		},
	}
	x, err := s.Read(ctx, reading.Orders{Targets: []reading.Target{{Device: "a", IP: "192.0.2.1", Type: "ping"}, {Device: "b", IP: "192.0.2.2", Type: "ping"},
		{Device: "c", IP: "192.0.2.3", Type: "ping"}, {Device: "d", IP: "192.0.2.4", Type: "tcp", Port: 1}, {Device: "e", IP: "192.0.2.5", Type: "tcp", Port: 1}}})
	r := x.([]reading.Probe)
	if err != nil || !r[0].OK || *r[0].LatencyMs != 2 || !r[1].OK || r[1].LossPct != 66 || r[2].OK || r[2].LossPct != 100 || !r[3].OK || r[4].OK {
		t.Fatalf("%+v %v", r, err)
	}
	s.Eco = func(context.Context, string, int) (time.Duration, error) { return 0, syscall.EACCES }
	if _, err := s.Read(ctx, reading.Orders{Targets: []reading.Target{{IP: "192.0.2.1", Type: "ping"}}}); err == nil {
		t.Fatal("sin permiso de ping no es «todo se cayó»")
	}
}

func TestEcoOfTruth(t *testing.T) {
	if _, err := Eco(ctx, "127.0.0.1", 1); err != nil {
		t.Skip("este kernel no deja ping sin privilegios: ", err)
	}
	if _, err := Eco(ctx, "no", 1); err == nil {
		t.Fatal("IP inválida")
	}
}

// La pérdida se mide sobre las últimas 10 lecturas (30 intentos), no de tres en tres.
func TestLossOverTenReadings(t *testing.T) {
	n, failure := 0, func(int) bool { return false }
	i := &Internet{Modem: "192.0.2.1", Touch: func(_ context.Context, ip string, _ int) (time.Duration, error) {
		if ip != "1.1.1.1" {
			return 0, nil
		}
		n++
		if failure(n) {
			return 0, errors.New("perdido")
		}
		return time.Millisecond, nil
	}}
	read := func() float64 {
		x, err := i.Read(ctx, reading.Orders{})
		if err != nil {
			t.Fatal(err)
		}
		return *x.(reading.InternetData).LossPct
	}
	for range 9 {
		read()
	}
	failure = func(n int) bool { return n == 28 }
	if p := read(); p != 3.3 {
		t.Fatal(p)
	}
	for k := range 10 {
		want := 3.3
		if k == 9 {
			want = 0 // ya salió de la ventana
		}
		if p := read(); p != want {
			t.Fatal(k, p)
		}
	}
	c, end := context.WithCancel(ctx)
	end()
	failure = func(int) bool { return true }
	if _, err := i.Read(c, reading.Orders{}); err == nil {
		t.Fatal("cortada")
	}
	failure = func(int) bool { return false }
	if p := read(); p != 0 {
		t.Fatal("una lectura que no terminó no cuenta", p)
	}
}

// Un corte de un minuto ensucia el porcentaje 10 lecturas, pero lo reciente solo 3.
func TestRecentLoss(t *testing.T) {
	var bad bool
	i := &Internet{Modem: "192.0.2.1", Touch: func(context.Context, string, int) (time.Duration, error) {
		if bad {
			return 0, errors.New("cortado")
		}
		return time.Millisecond, nil
	}}
	read := func() (float64, float64) {
		x, err := i.Read(ctx, reading.Orders{})
		if err != nil {
			t.Fatal(err)
		}
		d := x.(reading.InternetData)
		return *d.LossPct, *d.RecentLossPct
	}
	for range 9 {
		read()
	}
	bad = true
	if a, b := read(); a != 10 || b != 33.3 {
		t.Fatal(a, b)
	}
	bad = false
	for k, w := range []float64{33.3, 33.3, 0} {
		if a, b := read(); a != 10 || b != w {
			t.Fatal(k, a, b)
		}
	}
}

func TestInternet(t *testing.T) {
	up := map[string]error{}
	i := &Internet{Modem: "192.0.2.1", Touch: func(_ context.Context, ip string, _ int) (time.Duration, error) {
		return 12 * time.Millisecond, up[ip]
	}}
	read := func() reading.InternetData {
		x, err := i.Read(ctx, reading.Orders{})
		if err != nil {
			t.Fatal(err)
		}
		return x.(reading.InternetData)
	}
	if d := read(); !d.Online || !d.Modem || *d.LatencyMs != 12 || *d.LossPct != 0 {
		t.Fatalf("%+v", d)
	}
	no := errors.New("sin ruta")
	up["1.1.1.1"] = no
	if d := read(); !d.Online {
		t.Fatal("8.8.8.8 sí contesta")
	}
	up["8.8.8.8"] = no
	up["192.0.2.1"] = syscall.ECONNREFUSED
	if d := read(); d.Online || !d.Modem || d.LatencyMs != nil || *d.LossPct != 33.3 {
		t.Fatalf("rechazar también es contestar: %+v", d)
	}
}

func TestSpeed(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__down" {
			w.Write(make([]byte, 1_000_000))
			return
		}
		io.Copy(io.Discard, r.Body)
	}))
	defer s.Close()
	x, err := Speed{URL: s.URL, H: s.Client()}.Read(ctx, reading.Orders{})
	if d := x.(reading.SpeedData); err != nil || d.DownloadMbps <= 0 || d.UploadMbps <= 0 {
		t.Fatalf("%+v %v", d, err)
	}
	brand, t0 := filepath.Join(t.TempDir(), "speed"), time.Now()
	v := Speed{URL: s.URL, H: s.Client(), Brand: brand}
	if v.Missing(4*time.Hour, t0) != 0 {
		t.Fatal("nunca se ha medido")
	}
	if _, err := v.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal(err)
	}
	if f := v.Missing(4*time.Hour, time.Now().Add(time.Hour)); f < 170*time.Minute || f > 3*time.Hour+time.Minute {
		t.Fatal("reiniciar vuelve a cargar la línea", f)
	}
	if v.Missing(4*time.Hour, time.Now().Add(5*time.Hour)) != 0 || v.Missing(4*time.Hour, t0.Add(-9*time.Hour)) != 0 {
		t.Fatal("ya toca, o la hora no era buena")
	}
	bad := httptest.NewServer(http.NotFoundHandler())
	defer bad.Close()
	if _, err := (Speed{URL: bad.URL, H: bad.Client()}).Read(ctx, reading.Orders{}); err == nil {
		t.Fatal("un 404 no es velocidad cero")
	}
}

func TestUsage(t *testing.T) {
	total := uint32(4294967000)
	foreign := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desc.xml" {
			ctl := "/ctl/wan"
			if foreign {
				ctl = "http://198.51.100.9/ctl"
			}
			fmt.Fprintf(w, `<root xmlns="urn:x"><device><serviceList><service><serviceType>otro</serviceType><controlURL>/no</controlURL></service>
				<service><serviceType>%s</serviceType><controlURL>%s</controlURL></service></serviceList></device></root>`, wanService, ctl)
			return
		}
		a := r.Header.Get("SOAPAction")
		for _, x := range []string{"Received", "Sent"} {
			if strings.HasSuffix(a, "GetTotalBytes"+x+`"`) {
				fmt.Fprintf(w, `<s:Envelope xmlns:s="x"><s:Body><u:R xmlns:u="y"><NewTotalBytes%s>%d</NewTotalBytes%s></u:R></s:Body></s:Envelope>`, x, total, x)
			}
		}
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	now := time.Unix(1_800_000_000, 0)
	c := NewUsage(u.Hostname(), s.URL+"/desc.xml", s.Client(), func() time.Time { return now })
	if x, err := c.Read(ctx, reading.Orders{}); x != nil || err != nil {
		t.Fatal(x, err)
	}
	total += 1_500_000 // da la vuelta: el anterior estaba cerca del máximo
	now = now.Add(60 * time.Second)
	x, err := c.Read(ctx, reading.Orders{})
	if d := x.(reading.UsageData); err != nil || d.DownloadBps != 200_000 {
		t.Fatalf("%+v %v", d, err)
	}
	total, now = 0, now.Add(time.Second) // el módem reinició
	if x, err := c.Read(ctx, reading.Orders{}); x != nil || err != nil {
		t.Fatal(x, err)
	}
	total, now = 2_000_000_000, now.Add(60*time.Second) // a media cuenta (la guarda también a 60 s)
	c.Read(ctx, reading.Orders{})
	total, now = 1000, now.Add(60*time.Second) // y reinició: no es una vuelta del contador
	if x, err := c.Read(ctx, reading.Orders{}); x != nil || err != nil {
		t.Fatal("reinicio tomado por vuelta:", x, err)
	}
	foreign = true
	if _, err := NewUsage(u.Hostname(), s.URL+"/desc.xml", s.Client(), time.Now).Read(ctx, reading.Orders{}); err == nil {
		t.Fatal("siguió una dirección ajena al módem")
	}
	if _, err := NewUsage("192.0.2.1", s.URL+"/desc.xml", s.Client(), time.Now).Read(ctx, reading.Orders{}); err == nil {
		t.Fatal("la descripción no es del módem")
	}
}

// Desde el contenedor la respuesta del descubrimiento no vuelve (NAT): vale la dirección configurada, y descubrir es solo el plan B.
func TestUsageConfiguredAddress(t *testing.T) {
	sent := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/desc.xml":
			fmt.Fprintf(w, `<root><service><serviceType>%s</serviceType><controlURL>/ctl</controlURL></service></root>`, wanService)
		case r.URL.Path == "/manda":
			http.Redirect(w, r, sent, http.StatusFound)
		case strings.Contains(r.Header.Get("SOAPAction"), "Received"):
			io.WriteString(w, `<R><NewTotalBytesReceived>1</NewTotalBytesReceived></R>`)
		case r.URL.Path == "/ctl":
			io.WriteString(w, `<R><NewTotalBytesSent>1</NewTotalBytesSent></R>`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	sent = s.URL + "/desc.xml"
	good := s.URL + "/desc.xml"
	for _, x := range []struct {
		name, configured, found string
		times                   int
		good                    bool
	}{
		{name: "la configurada basta", configured: good, found: "", times: 0, good: true},
		{name: "sin configurar se descubre", configured: "", found: good, times: 1, good: true},
		{name: "la configurada ya no está", configured: s.URL + "/vieja.xml", found: good, times: 1, good: true},
		{name: "la configurada es ajena", configured: "http://198.51.100.9/desc.xml", found: good, times: 1, good: true},
		{name: "redirige", configured: s.URL + "/manda", found: s.URL + "/manda", times: 1, good: false},
		{name: "la hallada es ajena", configured: "", found: "http://198.51.100.9/desc.xml", times: 1, good: false},
	} {
		t.Run(x.name, func(t *testing.T) {
			n := 0
			c := NewUsage("127.0.0.1", x.configured, s.Client(), time.Now)
			c.discover = func(context.Context, string) (string, error) { n++; return x.found, nil }
			if _, err := c.Read(ctx, reading.Orders{}); (err == nil) != x.good || n != x.times {
				t.Fatal(err, n)
			}
		})
	}
	for ip, good := range map[string]bool{"192.168.1.1": true, "10.0.0.1": true, "198.51.100.9": false, "modem.example": false} {
		if _, err := NewUsage(ip, "", s.Client(), time.Now).own("http://" + ip + ":52869/gatedesc.xml"); (err == nil) != good {
			t.Error(ip, err)
		}
	}
}

func TestSsdp(t *testing.T) {
	p, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	go func() {
		b := make([]byte, 1024)
		if n, de, err := p.ReadFrom(b); err == nil && strings.HasPrefix(string(b[:n]), "M-SEARCH") {
			p.WriteTo([]byte("HTTP/1.1 200 OK\r\nLOCATION: http://192.0.2.1:5000/d.xml\r\n\r\n"), de)
		}
	}()
	if l, err := ssdp(ctx, p.LocalAddr().String()); err != nil || l != "http://192.0.2.1:5000/d.xml" {
		t.Fatal(l, err)
	}
}

// El módem cierra la conexión que se iba a reusar, o corta una: se pide otra vez por una nueva y no es una falla.
func TestUsageCutConnection(t *testing.T) {
	var cuts atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desc.xml" {
			fmt.Fprintf(w, `<root><service><serviceType>%s</serviceType><controlURL>/ctl</controlURL></service></root>`, wanService)
			return
		}
		if cuts.Add(-1) >= 0 {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		for _, x := range []string{"Received", "Sent"} {
			if strings.Contains(r.Header.Get("SOAPAction"), "GetTotalBytes"+x) {
				fmt.Fprintf(w, `<R><NewTotalBytes%s>1</NewTotalBytes%s></R>`, x, x)
			}
		}
	}))
	defer s.Close()
	c := NewUsage("127.0.0.1", s.URL+"/desc.xml", s.Client(), time.Now)
	cuts.Store(1)
	if _, err := c.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal("un corte se reintenta", err)
	}
	cuts.Store(2)
	if _, err := c.Read(ctx, reading.Orders{}); err == nil {
		t.Fatal("una sola vez: dos cortes seguidos sí son una falla")
	}
}

// 0.2: sin objetivos se entrega una lectura vacía (la fuente está ok con «nada que medir»), no nada (quedaba en «no se sabe»).
func TestProbesWithoutTargetsEmptyDeliver(t *testing.T) {
	d, err := Probes{}.Read(context.Background(), reading.Orders{})
	if l, es := d.([]reading.Probe); err != nil || !es || l == nil || len(l) != 0 {
		t.Fatalf("%#v %v", d, err)
	}
}

// Audit 0.3: past the time limit the whole reading was lost, also the targets already measured. Now those are delivered, with an error
// that says how many weren't measured (the motor keeps a reading with data and error: it serves halfway); the rest is not «down».
func TestPartialProbesToLimit(t *testing.T) {
	s := Probes{
		Eco: func(ctx context.Context, ip string, _ int) (time.Duration, error) {
			if ip == "192.0.2.9" { // this one takes longer than the limit
				<-ctx.Done()
				return 0, ctx.Err()
			}
			return time.Millisecond, nil
		},
		Touch: func(context.Context, string, int) (time.Duration, error) { return time.Millisecond, nil },
	}
	c, end := context.WithTimeout(ctx, 200*time.Millisecond)
	defer end()
	x, err := s.Read(c, reading.Orders{Targets: []reading.Target{{Device: "a", IP: "192.0.2.1", Type: "ping"}, {Device: "slow", IP: "192.0.2.9", Type: "ping"},
		{Device: "d", IP: "192.0.2.4", Type: "tcp", Port: 1}}})
	r, _ := x.([]reading.Probe)
	if err == nil || !strings.Contains(err.Error(), "1 de 3") || len(r) != 2 || r[0].Device != "a" || !r[0].OK || r[1].Device != "d" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestProbesNoneToTime(t *testing.T) {
	s := Probes{Eco: func(ctx context.Context, _ string, _ int) (time.Duration, error) { <-ctx.Done(); return 0, ctx.Err() }}
	c, end := context.WithTimeout(ctx, 50*time.Millisecond)
	defer end()
	if x, err := s.Read(c, reading.Orders{Targets: []reading.Target{{Device: "a", IP: "192.0.2.1", Type: "ping"}}}); x != nil || err == nil {
		t.Fatal("none measured is an error without data, not an empty reading:", x, err)
	}
}
