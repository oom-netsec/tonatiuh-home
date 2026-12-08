package red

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

	"tonatiuh/backend/internal/lectura"
)

var ctx = context.Background()

func TestSondas(t *testing.T) {
	n := 0
	s := Sondas{
		Eco: func(_ context.Context, ip string, sec int) (time.Duration, error) {
			if ip == "192.0.2.1" || (ip == "192.0.2.2" && sec == 1) {
				return 2 * time.Millisecond, nil
			}
			return 0, errors.New("tiempo agotado")
		},
		Tocar: func(_ context.Context, ip string, _ int) (time.Duration, error) {
			n++
			if ip == "192.0.2.4" {
				return time.Millisecond, nil
			}
			return 0, syscall.ECONNREFUSED
		},
	}
	x, err := s.Leer(ctx, lectura.Ordenes{Objetivos: []lectura.Objetivo{{Equipo: "a", IP: "192.0.2.1", Tipo: "ping"}, {Equipo: "b", IP: "192.0.2.2", Tipo: "ping"},
		{Equipo: "c", IP: "192.0.2.3", Tipo: "ping"}, {Equipo: "d", IP: "192.0.2.4", Tipo: "tcp", Puerto: 1}, {Equipo: "e", IP: "192.0.2.5", Tipo: "tcp", Puerto: 1}}})
	r := x.([]lectura.Sonda)
	if err != nil || !r[0].OK || *r[0].LatenciaMs != 2 || !r[1].OK || r[1].PerdidaPct != 66 || r[2].OK || r[2].PerdidaPct != 100 || !r[3].OK || r[4].OK {
		t.Fatalf("%+v %v", r, err)
	}
	s.Eco = func(context.Context, string, int) (time.Duration, error) { return 0, syscall.EACCES }
	if _, err := s.Leer(ctx, lectura.Ordenes{Objetivos: []lectura.Objetivo{{IP: "192.0.2.1", Tipo: "ping"}}}); err == nil {
		t.Fatal("sin permiso de ping no es «todo se cayó»")
	}
}

func TestEcoDeVerdad(t *testing.T) {
	if _, err := Eco(ctx, "127.0.0.1", 1); err != nil {
		t.Skip("este kernel no deja ping sin privilegios: ", err)
	}
	if _, err := Eco(ctx, "no", 1); err == nil {
		t.Fatal("IP inválida")
	}
}

// La pérdida se mide sobre las últimas 10 lecturas (30 intentos), no de tres en tres.
func TestPerdidaSobreDiezLecturas(t *testing.T) {
	n, falla := 0, func(int) bool { return false }
	i := &Internet{Modem: "192.0.2.1", Tocar: func(_ context.Context, ip string, _ int) (time.Duration, error) {
		if ip != "1.1.1.1" {
			return 0, nil
		}
		n++
		if falla(n) {
			return 0, errors.New("perdido")
		}
		return time.Millisecond, nil
	}}
	leer := func() float64 {
		x, err := i.Leer(ctx, lectura.Ordenes{})
		if err != nil {
			t.Fatal(err)
		}
		return *x.(lectura.DatosInternet).PerdidaPct
	}
	for range 9 {
		leer()
	}
	falla = func(n int) bool { return n == 28 }
	if p := leer(); p != 3.3 {
		t.Fatal(p)
	}
	for k := range 10 {
		want := 3.3
		if k == 9 {
			want = 0 // ya salió de la ventana
		}
		if p := leer(); p != want {
			t.Fatal(k, p)
		}
	}
	c, fin := context.WithCancel(ctx)
	fin()
	falla = func(int) bool { return true }
	if _, err := i.Leer(c, lectura.Ordenes{}); err == nil {
		t.Fatal("cortada")
	}
	falla = func(int) bool { return false }
	if p := leer(); p != 0 {
		t.Fatal("una lectura que no terminó no cuenta", p)
	}
}

// Un corte de un minuto ensucia el porcentaje 10 lecturas, pero lo reciente solo 3.
func TestPerdidaReciente(t *testing.T) {
	var mal bool
	i := &Internet{Modem: "192.0.2.1", Tocar: func(context.Context, string, int) (time.Duration, error) {
		if mal {
			return 0, errors.New("cortado")
		}
		return time.Millisecond, nil
	}}
	leer := func() (float64, float64) {
		x, err := i.Leer(ctx, lectura.Ordenes{})
		if err != nil {
			t.Fatal(err)
		}
		d := x.(lectura.DatosInternet)
		return *d.PerdidaPct, *d.PerdidaRecientePct
	}
	for range 9 {
		leer()
	}
	mal = true
	if a, b := leer(); a != 10 || b != 33.3 {
		t.Fatal(a, b)
	}
	mal = false
	for k, w := range []float64{33.3, 33.3, 0} {
		if a, b := leer(); a != 10 || b != w {
			t.Fatal(k, a, b)
		}
	}
}

func TestInternet(t *testing.T) {
	arriba := map[string]error{}
	i := &Internet{Modem: "192.0.2.1", Tocar: func(_ context.Context, ip string, _ int) (time.Duration, error) {
		return 12 * time.Millisecond, arriba[ip]
	}}
	leer := func() lectura.DatosInternet {
		x, err := i.Leer(ctx, lectura.Ordenes{})
		if err != nil {
			t.Fatal(err)
		}
		return x.(lectura.DatosInternet)
	}
	if d := leer(); !d.EnLinea || !d.Modem || *d.LatenciaMs != 12 || *d.PerdidaPct != 0 {
		t.Fatalf("%+v", d)
	}
	no := errors.New("sin ruta")
	arriba["1.1.1.1"] = no
	if d := leer(); !d.EnLinea {
		t.Fatal("8.8.8.8 sí contesta")
	}
	arriba["8.8.8.8"] = no
	arriba["192.0.2.1"] = syscall.ECONNREFUSED
	if d := leer(); d.EnLinea || !d.Modem || d.LatenciaMs != nil || *d.PerdidaPct != 33.3 {
		t.Fatalf("rechazar también es contestar: %+v", d)
	}
}

func TestVelocidad(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__down" {
			w.Write(make([]byte, 1_000_000))
			return
		}
		io.Copy(io.Discard, r.Body)
	}))
	defer s.Close()
	x, err := Velocidad{URL: s.URL, H: s.Client()}.Leer(ctx, lectura.Ordenes{})
	if d := x.(lectura.DatosVelocidad); err != nil || d.BajadaMbps <= 0 || d.SubidaMbps <= 0 {
		t.Fatalf("%+v %v", d, err)
	}
	marca, t0 := filepath.Join(t.TempDir(), "velocidad"), time.Now()
	v := Velocidad{URL: s.URL, H: s.Client(), Marca: marca}
	if v.Falta(4*time.Hour, t0) != 0 {
		t.Fatal("nunca se ha medido")
	}
	if _, err := v.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal(err)
	}
	if f := v.Falta(4*time.Hour, time.Now().Add(time.Hour)); f < 170*time.Minute || f > 3*time.Hour+time.Minute {
		t.Fatal("reiniciar vuelve a cargar la línea", f)
	}
	if v.Falta(4*time.Hour, time.Now().Add(5*time.Hour)) != 0 || v.Falta(4*time.Hour, t0.Add(-9*time.Hour)) != 0 {
		t.Fatal("ya toca, o la hora no era buena")
	}
	mal := httptest.NewServer(http.NotFoundHandler())
	defer mal.Close()
	if _, err := (Velocidad{URL: mal.URL, H: mal.Client()}).Leer(ctx, lectura.Ordenes{}); err == nil {
		t.Fatal("un 404 no es velocidad cero")
	}
}

func TestConsumo(t *testing.T) {
	total := uint32(4294967000)
	ajeno := false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desc.xml" {
			ctl := "/ctl/wan"
			if ajeno {
				ctl = "http://198.51.100.9/ctl"
			}
			fmt.Fprintf(w, `<root xmlns="urn:x"><device><serviceList><service><serviceType>otro</serviceType><controlURL>/no</controlURL></service>
				<service><serviceType>%s</serviceType><controlURL>%s</controlURL></service></serviceList></device></root>`, servicioWAN, ctl)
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
	ahora := time.Unix(1_800_000_000, 0)
	c := NuevoConsumo(u.Hostname(), s.URL+"/desc.xml", s.Client(), func() time.Time { return ahora })
	if x, err := c.Leer(ctx, lectura.Ordenes{}); x != nil || err != nil {
		t.Fatal(x, err)
	}
	total += 1_500_000 // da la vuelta: el anterior estaba cerca del máximo
	ahora = ahora.Add(60 * time.Second)
	x, err := c.Leer(ctx, lectura.Ordenes{})
	if d := x.(lectura.DatosConsumo); err != nil || d.BajadaBps != 200_000 {
		t.Fatalf("%+v %v", d, err)
	}
	total, ahora = 0, ahora.Add(time.Second) // el módem reinició
	if x, err := c.Leer(ctx, lectura.Ordenes{}); x != nil || err != nil {
		t.Fatal(x, err)
	}
	total, ahora = 2_000_000_000, ahora.Add(60*time.Second) // a media cuenta (la guarda también a 60 s)
	c.Leer(ctx, lectura.Ordenes{})
	total, ahora = 1000, ahora.Add(60*time.Second) // y reinició: no es una vuelta del contador
	if x, err := c.Leer(ctx, lectura.Ordenes{}); x != nil || err != nil {
		t.Fatal("reinicio tomado por vuelta:", x, err)
	}
	ajeno = true
	if _, err := NuevoConsumo(u.Hostname(), s.URL+"/desc.xml", s.Client(), time.Now).Leer(ctx, lectura.Ordenes{}); err == nil {
		t.Fatal("siguió una dirección ajena al módem")
	}
	if _, err := NuevoConsumo("192.0.2.1", s.URL+"/desc.xml", s.Client(), time.Now).Leer(ctx, lectura.Ordenes{}); err == nil {
		t.Fatal("la descripción no es del módem")
	}
}

// Desde el contenedor la respuesta del descubrimiento no vuelve (NAT): vale la dirección configurada, y descubrir es solo el plan B.
func TestConsumoDireccionConfigurada(t *testing.T) {
	mandado := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/desc.xml":
			fmt.Fprintf(w, `<root><service><serviceType>%s</serviceType><controlURL>/ctl</controlURL></service></root>`, servicioWAN)
		case r.URL.Path == "/manda":
			http.Redirect(w, r, mandado, http.StatusFound)
		case strings.Contains(r.Header.Get("SOAPAction"), "Received"):
			io.WriteString(w, `<R><NewTotalBytesReceived>1</NewTotalBytesReceived></R>`)
		case r.URL.Path == "/ctl":
			io.WriteString(w, `<R><NewTotalBytesSent>1</NewTotalBytesSent></R>`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	mandado = s.URL + "/desc.xml"
	buena := s.URL + "/desc.xml"
	for _, x := range []struct {
		nombre, configurada, hallada string
		veces                        int
		bien                         bool
	}{
		{"la configurada basta", buena, "", 0, true},
		{"sin configurar se descubre", "", buena, 1, true},
		{"la configurada ya no está", s.URL + "/vieja.xml", buena, 1, true},
		{"la configurada es ajena", "http://198.51.100.9/desc.xml", buena, 1, true},
		{"redirige", s.URL + "/manda", s.URL + "/manda", 1, false},
		{"la hallada es ajena", "", "http://198.51.100.9/desc.xml", 1, false},
	} {
		t.Run(x.nombre, func(t *testing.T) {
			n := 0
			c := NuevoConsumo("127.0.0.1", x.configurada, s.Client(), time.Now)
			c.descubrir = func(context.Context, string) (string, error) { n++; return x.hallada, nil }
			if _, err := c.Leer(ctx, lectura.Ordenes{}); (err == nil) != x.bien || n != x.veces {
				t.Fatal(err, n)
			}
		})
	}
	for ip, bien := range map[string]bool{"192.168.1.1": true, "10.0.0.1": true, "198.51.100.9": false, "modem.ejemplo": false} {
		if _, err := NuevoConsumo(ip, "", s.Client(), time.Now).propia("http://" + ip + ":52869/gatedesc.xml"); (err == nil) != bien {
			t.Error(ip, err)
		}
	}
}

func TestSSDP(t *testing.T) {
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
func TestConsumoConexionCortada(t *testing.T) {
	var cortes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/desc.xml" {
			fmt.Fprintf(w, `<root><service><serviceType>%s</serviceType><controlURL>/ctl</controlURL></service></root>`, servicioWAN)
			return
		}
		if cortes.Add(-1) >= 0 {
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
	c := NuevoConsumo("127.0.0.1", s.URL+"/desc.xml", s.Client(), time.Now)
	cortes.Store(1)
	if _, err := c.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal("un corte se reintenta", err)
	}
	cortes.Store(2)
	if _, err := c.Leer(ctx, lectura.Ordenes{}); err == nil {
		t.Fatal("una sola vez: dos cortes seguidos sí son una falla")
	}
}

// 0.2: sin objetivos se entrega una lectura vacía (la fuente está ok con «nada que medir»), no nada (quedaba en «no se sabe»).
func TestSondasSinObjetivosEntreganVacio(t *testing.T) {
	d, err := Sondas{}.Leer(context.Background(), lectura.Ordenes{})
	if l, es := d.([]lectura.Sonda); err != nil || !es || l == nil || len(l) != 0 {
		t.Fatalf("%#v %v", d, err)
	}
}

// Audit 0.3: past the time limit the whole reading was lost, also the targets already measured. Now those are delivered, with an error
// that says how many weren't measured (the motor keeps a reading with data and error: it serves halfway); the rest is not «down».
func TestSondasParcialesAlTope(t *testing.T) {
	s := Sondas{
		Eco: func(ctx context.Context, ip string, _ int) (time.Duration, error) {
			if ip == "192.0.2.9" { // this one takes longer than the limit
				<-ctx.Done()
				return 0, ctx.Err()
			}
			return time.Millisecond, nil
		},
		Tocar: func(context.Context, string, int) (time.Duration, error) { return time.Millisecond, nil },
	}
	c, fin := context.WithTimeout(ctx, 200*time.Millisecond)
	defer fin()
	x, err := s.Leer(c, lectura.Ordenes{Objetivos: []lectura.Objetivo{{Equipo: "a", IP: "192.0.2.1", Tipo: "ping"}, {Equipo: "lento", IP: "192.0.2.9", Tipo: "ping"},
		{Equipo: "d", IP: "192.0.2.4", Tipo: "tcp", Puerto: 1}}})
	r, _ := x.([]lectura.Sonda)
	if err == nil || !strings.Contains(err.Error(), "1 de 3") || len(r) != 2 || r[0].Equipo != "a" || !r[0].OK || r[1].Equipo != "d" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSondasNingunaATiempo(t *testing.T) {
	s := Sondas{Eco: func(ctx context.Context, _ string, _ int) (time.Duration, error) { <-ctx.Done(); return 0, ctx.Err() }}
	c, fin := context.WithTimeout(ctx, 50*time.Millisecond)
	defer fin()
	if x, err := s.Leer(c, lectura.Ordenes{Objetivos: []lectura.Objetivo{{Equipo: "a", IP: "192.0.2.1", Tipo: "ping"}}}); x != nil || err == nil {
		t.Fatal("none measured is an error without data, not an empty reading:", x, err)
	}
}
