package syslogred

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
)

var ctx = context.Background()

func TestInterpretar(t *testing.T) {
	t0 := time.Date(2026, 11, 20, 21, 3, 11, 402_000_000, time.FixedZone("", -6*3600))
	m, ok := Interpretar([]byte("<187>123: *Nov 20 21:03:11.398: %LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up\n"), "192.0.2.2", "switch", t0)
	if !ok || m.Facilidad != "local7" || m.Severidad != 3 || m.Nivel != "err" || m.Cisco != "LINK-3-UPDOWN" || m.Texto != "Interface GigabitEthernet0/5, changed state to up" ||
		m.Crudo != "123: *Nov 20 21:03:11.398: %LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up" || !m.Cuando().Equal(t0) {
		t.Fatalf("%+v", m)
	}
	if _, ok := Interpretar([]byte("<191>debug"), "", "x", t0); ok {
		t.Fatal("guardó debug")
	}
	for _, d := range []string{"", "<", "<>", "<999>x", "<-1>x", "sin pri", "\xff\xfe", strings.Repeat("a", 9000)} {
		m, ok := Interpretar([]byte(d), "", "x", t0)
		if _, err := json.Marshal(m); err != nil || (ok && len(m.Crudo) > maxMensaje) {
			t.Fatalf("%q", d)
		}
	}
}

func FuzzInterpretar(f *testing.F) {
	f.Add([]byte("<187>%A-1-B: x"))
	f.Fuzz(func(t *testing.T, d []byte) { Interpretar(d, "i", "e", time.Unix(0, 0)) })
}

func recibir(t *testing.T, ordenes lectura.Ordenes, ahora func() time.Time, f func(net.Conn)) (string, *Receptor) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &Receptor{Carpeta: t.TempDir(), Ahora: ahora}
	cx, fin := context.WithCancel(ctx)
	listo := make(chan error, 1)
	go func() { listo <- r.atender(cx, c, func() lectura.Ordenes { return ordenes }, func(any, error) {}) }()
	s, err := net.Dial("udp4", c.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	f(s)
	time.Sleep(200 * time.Millisecond)
	fin()
	if err := <-listo; err != nil {
		t.Fatal(err)
	}
	return r.Carpeta, r
}

func TestReceptorSoloEmisores(t *testing.T) {
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	o := lectura.Ordenes{Emisores: []lectura.Emisor{{IP: "127.0.0.1", Nombre: "switch"}}}
	d, _ := recibir(t, o, func() time.Time { return hoy }, func(c net.Conn) {
		for range 400 {
			fmt.Fprint(c, "<189>%LINK-3-UPDOWN: Interface GigabitEthernet0/5, changed state to up") // CONFIG_I no cuenta en el cupo
		}
	})
	b, err := os.ReadFile(filepath.Join(d, "switch/2026-11/2026-11-20.jsonl"))
	if err != nil || strings.Count(string(b), "\n") > porVentana || strings.Count(string(b), "\n") < 1 {
		t.Fatal(strings.Count(string(b), "\n"), err)
	}
	m, err := Entre(ctx, d, hoy.Add(-time.Hour), hoy.Add(time.Hour), "LINK-3-UPDOWN")
	if err != nil || len(m) != strings.Count(string(b), "\n") || m[0].Equipo != "switch" {
		t.Fatal(len(m), err)
	}
	for _, o := range []lectura.Ordenes{{}, {Emisores: []lectura.Emisor{{IP: "192.0.2.9", Nombre: "otro"}}}, {Emisores: []lectura.Emisor{{IP: "127.0.0.1", Nombre: "../fuera"}}}} {
		d, _ := recibir(t, o, time.Now, func(c net.Conn) { fmt.Fprint(c, "<189>x") })
		if l, _ := os.ReadDir(d); len(l) != 0 {
			t.Fatal("guardó de un desconocido", l)
		}
	}
}

func escribir(t *testing.T, d, equipo string, dia time.Time, n int, texto string) string {
	t.Helper()
	r := filepath.Join(d, equipo, dia.Format("2006-01"), dia.Format("2006-01-02")+".jsonl")
	os.MkdirAll(filepath.Dir(r), 0o755)
	var b strings.Builder
	for i := range n {
		m, _ := Interpretar([]byte("<190>%"+texto), "192.0.2.2", equipo, dia.Add(time.Duration(i)*time.Second))
		j, _ := json.Marshal(m)
		b.Write(append(j, '\n'))
	}
	b.WriteString("{renglón dañado\n")
	os.WriteFile(r, []byte(b.String()), 0o640)
	os.Chtimes(r, dia, dia)
	return r
}

// Un importador que se cortó deja su temporal: se quita cuando ya nadie lo escribe.
func TestOrdenarQuitaTemporales(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "switch/2026-06"), 0o750)
	ahora := time.Now()
	viejo, nuevo, ajeno := filepath.Join(d, "switch/2026-06/.previo-123"), filepath.Join(d, "switch/2026-06/.previo-456"), filepath.Join(d, "switch/2026-06/.otro")
	for _, r := range []string{viejo, nuevo, ajeno} {
		os.WriteFile(r, []byte("x"), 0o600)
	}
	for _, r := range []string{viejo, ajeno} {
		os.Chtimes(r, ahora, ahora.Add(-3*time.Hour))
	}
	if err := Ordenar(d, ahora, 0, true); err != nil {
		t.Fatal(err)
	}
	for r, queda := range map[string]bool{viejo: false, nuevo: true, ajeno: true} {
		if _, err := os.Stat(r); (err == nil) != queda {
			t.Error(r, err)
		}
	}
}

func TestOrdenarYLeerComprimidos(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	ayer, viejo, rancio := hoy.AddDate(0, 0, -1), hoy.AddDate(0, 0, -100), hoy.AddDate(0, 0, -190)
	escribir(t, d, "switch", hoy, 5, "A-6-B: hoy")
	escribir(t, d, "switch", ayer, 5, "A-6-B: ayer")
	escribir(t, d, "ewc", viejo, 5, "A-6-B: viejo")
	r := escribir(t, d, "ewc", rancio, 5, "A-6-B: rancio")
	os.WriteFile(filepath.Join(d, "LEEME.md"), []byte("x"), 0o644)
	if err := Ordenar(d, hoy.AddDate(3, 0, 0), 0, false); err != nil {
		t.Fatal(err)
	}
	if l, _ := filepath.Glob(filepath.Join(d, "*/*/*.jsonl")); len(l) != 4 {
		t.Fatal("borró sin confiar en la hora", l)
	}
	for range 2 {
		if err := Ordenar(d, hoy, 0, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(r); err == nil {
		t.Fatal("pasó de 6 meses")
	}
	if z, _ := filepath.Glob(filepath.Join(d, "*/*/*.zst")); len(z) != 2 {
		t.Fatal(z)
	}
	if _, err := os.Stat(filepath.Join(d, "LEEME.md")); err != nil {
		t.Fatal("borró lo ajeno")
	}
	m, err := Entre(ctx, d, viejo.Add(-time.Hour), hoy.Add(time.Hour), "A-6-B")
	if err != nil || len(m) != 15 || m[0].Texto != "viejo" || m[14].Texto != "hoy" {
		t.Fatal(len(m), err)
	}
	if err := ordenar(d, hoy, 1, true); err != nil {
		t.Fatal(err)
	}
	if m, _ = Entre(ctx, d, viejo, hoy.Add(time.Hour), "A-6-B"); len(m) != 5 {
		t.Fatal("el tope borra lo más viejo y nunca lo de hoy", len(m))
	}
	if err := Ordenar("/no/existe", hoy, 0, true); err != nil {
		t.Fatal(err)
	}
}

func TestRecientesPagina(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	escribir(t, d, "switch", hoy, 10, "A-6-B: s")
	escribir(t, d, "ewc", hoy, 10, "A-3-B: e")
	escribir(t, d, "ewc", hoy.AddDate(0, 0, -1), 10, "A-6-B: e")
	var todos []Mensaje
	p := Pedido{SevMaxima: 6, Limite: 7, Dias: 7}
	for {
		m, _, err := Recientes(ctx, d, hoy.Add(time.Hour), p)
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			break
		}
		todos = append(todos, m...)
		u := m[len(m)-1].Cuando()
		if !u.Equal(p.Antes) {
			p.Salta = 0
		}
		p.Antes = u
		for _, x := range m {
			if x.Cuando().Equal(u) {
				p.Salta++
			}
		}
	}
	if len(todos) != 30 {
		t.Fatal(len(todos))
	}
	for i := 1; i < len(todos); i++ {
		if todos[i].Cuando().After(todos[i-1].Cuando()) {
			t.Fatal("orden")
		}
	}
	if m, _, _ := Recientes(ctx, d, hoy.Add(time.Hour), Pedido{Emisor: "ewc", SevMaxima: 6, Limite: 100, Dias: 1}); len(m) != 10 {
		t.Fatal(len(m))
	}
	if m, _, err := Recientes(ctx, "/no/existe", hoy, Pedido{Limite: 1, Dias: 1}); err != nil || len(m) != 0 {
		t.Fatal(err)
	}
}

func TestUnRenglonEnormeNoEscondeLosDemas(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	r := filepath.Join(d, "switch", "2026-11", "2026-11-20.jsonl")
	os.MkdirAll(filepath.Dir(r), 0o755)
	var b strings.Builder
	for i, x := range []string{"%A-6-B: uno", "%A-6-B: " + strings.Repeat("<", 8100), "%A-6-B: dos"} {
		m, _ := Interpretar([]byte(x), "", "switch", hoy.Add(time.Duration(i)*time.Second))
		j, _ := json.Marshal(m)
		b.Write(append(j, '\n'))
		b.WriteString(strings.Repeat("x", 2*maxRenglon) + "A-6-B\n")
	}
	os.WriteFile(r, []byte(b.String()), 0o640)
	if m, err := Entre(ctx, d, hoy.Add(-time.Hour), hoy.Add(time.Hour), "A-6-B"); err != nil || len(m) != 3 || m[2].Texto != "dos" {
		t.Fatal(len(m), err)
	}
}

func TestElUltimoDeUnDiaLargoSale(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 0, 0, 0, 0, time.Local)
	r := escribir(t, d, "switch", hoy, 1, "A-6-B: x")
	l, _ := os.ReadFile(r)
	m, _ := Interpretar([]byte("%A-6-B: ultima"), "", "switch", hoy.Add(20*time.Hour))
	j, _ := json.Marshal(m)
	f, _ := os.Create(r)
	for range 210_000 {
		f.Write(l[:strings.IndexByte(string(l), '\n')+1])
	}
	f.Write(append(j, '\n'))
	f.Close()
	if m, _, err := Recientes(ctx, d, hoy.Add(21*time.Hour), Pedido{SevMaxima: 6, Limite: 1, Dias: 1}); err != nil || m[0].Texto != "ultima" {
		t.Fatal(m, err)
	}
}

func TestComprimirNoPierdeElDia(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	ayer := hoy.AddDate(0, 0, -1)
	escribir(t, d, "switch", ayer, 50, "A-6-B: antes")
	Ordenar(d, hoy, 0, true)
	escribir(t, d, "switch", ayer, 3, "A-6-B: despues") // el servidor arrancó con el reloj atrasado
	ver := func() int { m, _ := Entre(ctx, d, ayer.Add(-time.Hour), hoy, "A-6-B"); return len(m) }
	if ver() != 53 {
		t.Fatal("mientras conviven se ven los dos", ver())
	}
	if err := Ordenar(d, hoy, 0, true); err != nil || ver() != 53 {
		t.Fatal(ver(), err)
	}
}

func TestLoCalladoSeAlcanza(t *testing.T) {
	d := t.TempDir()
	hoy := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	escribir(t, d, "switch", hoy.AddDate(0, 0, -100), 3, "A-3-B: viejo")
	p, vueltas, n := Pedido{SevMaxima: 6, Limite: 10, Dias: 14}, 0, 0
	for {
		m, sigue, err := Recientes(ctx, d, hoy, p)
		if err != nil {
			t.Fatal(err)
		}
		n += len(m)
		if vueltas++; sigue.IsZero() {
			break
		}
		p.Antes = sigue
	}
	if n != 3 || vueltas > 15 {
		t.Fatal(n, vueltas)
	}
}

// El ruido de otros aparatos no calla al switch ni al EWC, y uno ruidoso no calla al otro.
func TestElRuidoNoCallaALosEmisores(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}, {IP: "192.0.2.3", Nombre: "ewc"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	manda := func(ip string, n int) {
		for range n {
			if err := r.llega([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP(ip)}, t0, em); err != nil {
				t.Fatal(err)
			}
		}
	}
	manda("192.0.2.99", 5000)
	manda("192.0.2.3", 5000)
	manda("192.0.2.2", 10)
	r.cerrarTodo()
	m, err := Entre(ctx, r.Carpeta, t0.Add(-time.Hour), t0.Add(time.Hour), "A-5-B")
	n := map[string]int{}
	for _, x := range m {
		n[x.Equipo]++
	}
	if err != nil || n["switch"] != 10 || n["ewc"] != porVentana || r.descartados.Load() != 5000-porVentana {
		t.Fatal(n, r.descartados.Load(), err)
	}
}

// B5: el cupo por ventana no acota el disco (30/s de 8 KB son ~42 GB al día). Cada emisor tiene un tope de bytes por día, que cuenta
// también lo que ya había en el archivo al arrancar.
func TestUnEmisorNoLlenaElDisco(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	grande := []byte("<189>%A-5-B: " + strings.Repeat("x", maxMensaje))
	for i := range topeDia/maxMensaje + 500 {
		if err := r.llega(grande, &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0.Add(time.Duration(i)*ventana/porVentana), em); err != nil {
			t.Fatal(err)
		}
	}
	r.cerrarTodo()
	i, err := os.Stat(filepath.Join(r.Carpeta, "switch", "2026-11", "2026-11-20.jsonl"))
	if err != nil || i.Size() > topeDia+2*maxMensaje {
		t.Fatal(i.Size(), err)
	}
	r2 := &Receptor{Carpeta: r.Carpeta, Ahora: time.Now, archivos: map[string]*archivo{}} // otro arranque el mismo día
	if err := r2.llega(grande, &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0.Add(time.Hour), em); err != nil {
		t.Fatal(err)
	}
	r2.cerrarTodo()
	if k, _ := os.Stat(filepath.Join(r.Carpeta, "switch", "2026-11", "2026-11-20.jsonl")); k.Size() != i.Size() {
		t.Fatal("tras arrancar empezó de cero", k.Size(), i.Size())
	}
}

// B4 (b): una ráfaga con la IP del switch no tira el CONFIG_I verdadero, ni por el cupo de la ventana ni por el del día.
func TestLaRafagaNoTiraElConfig(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	ruido := []byte("<189>%A-5-B: " + strings.Repeat("x", maxMensaje))
	for range topeDia/maxMensaje + 500 {
		if err := r.llega(ruido, de, t0, em); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.llega([]byte("<189>%SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.9)"), de, t0, em); err != nil {
		t.Fatal(err)
	}
	r.cerrarTodo()
	m, err := Entre(ctx, r.Carpeta, t0.Add(-time.Hour), t0.Add(time.Hour), "SYS-5-CONFIG_I")
	if err != nil || len(m) != 1 {
		t.Fatal(len(m), err)
	}
}

// El CONFIG_I tiene su tope por emisor y por minuto, no por día: una ráfaga de falsos solo ciega ese minuto, el
// de otro emisor no lo sufre, y queda dicho cuándo se topó (para Salud).
func TestTopeDelConfigPorMinuto(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}, {IP: "192.0.2.3", Nombre: "ewc"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	config := func(quien string) []byte {
		return []byte("<189>%SYS-5-CONFIG_I: Configured from console by " + quien + " on vty0 (192.0.2.9)")
	}
	manda := func(ip, quien string, cuando time.Time) {
		if err := r.llega(config(quien), &net.UDPAddr{IP: net.ParseIP(ip)}, cuando, em); err != nil {
			t.Fatal(err)
		}
	}
	for range 5000 { // la ráfaga, toda en el mismo minuto
		manda("192.0.2.2", "intruso", t0)
	}
	if r.configTopado.Load() != t0.Unix() {
		t.Fatal("no dijo que se topó", r.configTopado.Load())
	}
	manda("192.0.2.3", "ewc", t0)                    // otro emisor, el mismo minuto
	manda("192.0.2.2", "admin", t0.Add(time.Minute)) // el verdadero, al minuto siguiente
	r.cerrarTodo()
	m, err := Entre(ctx, r.Carpeta, t0.Add(-time.Hour), t0.Add(time.Hour), "SYS-5-CONFIG_I")
	n := map[string]int{}
	for _, x := range m {
		n[x.Equipo+" "+strings.Fields(x.Texto)[4]]++
	}
	if err != nil || n["switch intruso"] != porMinutoConfig || n["ewc ewc"] != 1 || n["switch admin"] != 1 {
		t.Fatal(n, err)
	}
}

// Al cambiar de día, el archivo del día anterior de ese emisor se cierra en cuanto llega el primero del nuevo.
func TestCambioDeDiaCierraElAnterior(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}}
	t0 := time.Date(2026, 11, 20, 23, 59, 50, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	for _, x := range []time.Time{t0, t0.Add(20 * time.Second)} {
		if err := r.llega([]byte("<189>%A-5-B: x"), de, x, em); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.archivos) != 1 {
		t.Fatal("siguen abiertos:", len(r.archivos))
	}
	r.cerrarTodo()
}

// Un CONFIG_I de verdad mide menos de 300 bytes. Solo uno de hasta 1 KB cuenta como CONFIG_I; uno más largo va al
// cupo normal, con su tope de bytes del día, así que una suplantación sostenida no escribe un GB al día.
func TestConfigLargoVaAlCupoNormal(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}}
	t0 := time.Date(2026, 11, 20, 0, 0, 0, 0, time.Local)
	de := &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}
	largo := []byte("<189>%SYS-5-CONFIG_I: Configured from console by " + strings.Repeat("x", 4000) + " on vty0")
	for i := range topeDia/4000 + 2000 { // 30 por minuto: no topan los 60/min de un CONFIG_I
		if err := r.llega(largo, de, t0.Add(time.Duration(i)*2*time.Second), em); err != nil {
			t.Fatal(err)
		}
	}
	r.cerrarTodo()
	i, err := os.Stat(filepath.Join(r.Carpeta, "switch", "2026-11", "2026-11-20.jsonl"))
	if err != nil || i.Size() > topeDia+2*maxMensaje {
		t.Fatal("el largo no tuvo tope de bytes:", i.Size(), err)
	}
	if err := r.llega([]byte("<189>%SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.9)"), de, t0.Add(20*time.Hour), em); err != nil {
		t.Fatal(err)
	}
	r.cerrarTodo()
	m, _ := Entre(ctx, r.Carpeta, t0.Add(19*time.Hour), t0.Add(21*time.Hour), "SYS-5-CONFIG_I")
	if len(m) != 1 {
		t.Fatal("el corto de verdad ya no entra:", len(m))
	}
}

// Audit 0.3: what came from a device that isn't an inventory emitter, or couldn't be read, was dropped without counting it. Now it
// is counted apart (Ajenos) and reported with the rest. (Plain UDP syslog can't prove who sent it: that's why only inventory
// emitters are stored at all.)
func TestSyslogCuentaLoAjeno(t *testing.T) {
	r := &Receptor{Carpeta: t.TempDir(), Ahora: time.Now, archivos: map[string]*archivo{}}
	em := []lectura.Emisor{{IP: "192.0.2.2", Nombre: "switch"}}
	t0 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	for range 3 {
		r.llega([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.99")}, t0, em) // not an emitter
	}
	r.llega([]byte("<191>debug: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0, em) // below the stored severity
	r.llega([]byte("<189>%A-5-B: x"), &net.UDPAddr{IP: net.ParseIP("192.0.2.2")}, t0, em)
	if d := r.datos(); d.Ajenos != 3 || d.Descartados != 1 || d.Guardados != 1 {
		t.Fatalf("%+v", d)
	}
}
