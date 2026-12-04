// Package integracion arranca los tres binarios de verdad contra equipos simulados: SNMPv3, RESTCONF, MQTT, IPP, GitHub y syslog.
package integracion

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/mqtt/brokerfalso"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

const (
	pin       = "482913"
	clave     = "una contraseña larga"
	hashPIN   = "pbkdf2_sha256$1000$30313233343536373839616263646566$"
	secretoMQ = "secreto-mqtt-prueba"
	secretoGH = "ficha-github-prueba"
	secretoE  = "secreto-ewc-prueba"
)

var ctx = context.Background()

type salida struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *salida) Write(d []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(d) }
func (s *salida) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type casa struct {
	tftp    string
	t       *testing.T
	d       string
	log     salida
	procs   map[string]*exec.Cmd
	url     string
	galleta map[string]string
	ag      *agentefalso.Agente
}

func (c *casa) ruta(n string) string { return filepath.Join(c.d, n) }

func (c *casa) archivo(n, v string) string {
	c.t.Helper()
	if err := os.WriteFile(c.ruta(n), []byte(v), 0o600); err != nil {
		c.t.Fatal(err)
	}
	return c.ruta(n)
}

func (c *casa) config(n string, v any) string {
	j, err := json.Marshal(v)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.archivo(n, string(j))
}

func libre(t *testing.T, red string) string {
	t.Helper()
	if red == "udp4" {
		p, err := net.ListenPacket(red, "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		return p.LocalAddr().String()
	}
	l, err := net.Listen(red, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func agente(t *testing.T) *agentefalso.Agente {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(100000), ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.1": 1, ".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": 20, ".1.3.6.1.4.1.9.9.13.1.3.1.3.1004": 50}
	for n := 1; n <= 12; n++ {
		i := fmt.Sprint(10100 + n)
		v[".1.3.6.1.2.1.31.1.1.1.1."+i] = fmt.Sprintf("Gi0/%d", n)
		v[".1.3.6.1.2.1.31.1.1.1.18."+i] = "puerto ejemplo"
		for _, o := range []string{"2.2.1.7", "2.2.1.8"} {
			v[".1.3.6.1.2.1."+o+"."+i] = 1
		}
		v[".1.3.6.1.2.1.31.1.1.1.15."+i] = 1000
		for _, o := range []string{"31.1.1.1.6", "31.1.1.1.10", "2.2.1.14", "2.2.1.19"} {
			v[".1.3.6.1.2.1."+o+"."+i] = int64(1000)
		}
		v[fmt.Sprintf(".1.3.6.1.2.1.105.1.1.1.6.1.%d", n)], v[fmt.Sprintf(".1.3.6.1.2.1.105.1.1.1.3.1.%d", n)] = 3, 1
		v[fmt.Sprintf(".1.3.6.1.2.1.17.1.4.1.2.%d", n)] = 10100 + n
		v[".1.3.6.1.4.1.9.9.68.1.2.2.1.2."+i] = 1
	}
	v[".1.3.6.1.2.1.17.4.3.1.2.2.0.94.0.0.16"], v[".1.3.6.1.2.1.17.4.3.1.3.2.0.94.0.0.16"] = 8, 3
	a := agentefalso.Nuevo(t, v)
	a.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if strings.HasPrefix(e.OID, ".1.3.6.1.4.1.9.9.96.") { // este switch no copia su configuración
			return false, errors.New("notWritable")
		}
		if p, hay := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); hay {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Valor
		}
		return false, nil
	})
	return a
}

func servidorEWC(t *testing.T) (string, string) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, p, _ := r.BasicAuth(); p != secretoE {
			w.WriteHeader(401)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "capwap-data"):
			io.WriteString(w, `{"x:c":[{"wtp-mac":"00:00:5e:00:53:04","name":"NORTE","ip-addr":"192.0.2.4"}]}`)
		case strings.HasSuffix(r.URL.Path, "client-oper-data"):
			io.WriteString(w, `{"x:c":{"common-oper-data":[{"client-mac":"00:00:5e:00:53:aa","ap-name":"NORTE"}],"traffic-stats":[{"ms-mac-address":"00:00:5e:00:53:aa","most-recent-rssi":-50}]}}`)
		case strings.Contains(r.URL.Path, "native"), strings.Contains(r.URL.Path, "-cfg:"):
			io.WriteString(w, `{"hostname":"EWC","enable":{"secret":"muy-oculto"}}`)
		default:
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(s.Close)
	h := sha256.Sum256(s.Certificate().Raw)
	return s.URL + "/restconf/data/", hex.EncodeToString(h[:])
}

func (c *casa) compilar() {
	b := exec.Command("go", "build", "-o", c.d+"/bin/", "./cmd/...")
	b.Dir = "../.."
	if d, err := b.CombinedOutput(); err != nil {
		c.t.Fatalf("%v: %s", err, d)
	}
}

func (c *casa) lanzar(n string) {
	c.t.Helper()
	p := exec.Command(c.ruta("bin/"+n), "-config", c.ruta(n+".json"))
	p.Stdout, p.Stderr = &c.log, &c.log
	if err := p.Start(); err != nil {
		c.t.Fatal(err)
	}
	c.procs[n] = p
}

func (c *casa) parar(n string) {
	p := c.procs[n]
	delete(c.procs, n)
	p.Process.Signal(syscall.SIGTERM)
	fin := make(chan error, 1)
	go func() { fin <- p.Wait() }()
	select {
	case err := <-fin:
		if err != nil {
			c.t.Errorf("%s no terminó bien: %v\n%s", n, err, c.log.String())
		}
	case <-time.After(20 * time.Second):
		p.Process.Kill()
		c.t.Errorf("%s no terminó", n)
	}
}

func (c *casa) pedir(metodo, ruta, rol string, cuerpo any, cab map[string]string) (int, []byte) {
	c.t.Helper()
	var r io.Reader
	if cuerpo != nil {
		j, _ := json.Marshal(cuerpo)
		r = bytes.NewReader(j)
	}
	q, _ := http.NewRequest(metodo, c.url+"/api/v1"+ruta, r)
	q.Host = "tonatiuh.local"
	if r != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if g := c.galleta[rol]; g != "" {
		q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: g})
	}
	for k, v := range cab {
		q.Header.Set(k, v)
	}
	w, err := http.DefaultClient.Do(q)
	if err != nil {
		return 0, nil
	}
	defer w.Body.Close()
	d, _ := io.ReadAll(w.Body)
	for _, g := range w.Cookies() {
		if g.Name == "__Host-tonatiuh" && rol != "" {
			c.galleta[rol] = g.Value
		}
	}
	return w.StatusCode, d
}

func (c *casa) hasta(que string, d time.Duration, f func() bool) {
	c.t.Helper()
	for t := time.Now(); time.Since(t) < d; time.Sleep(100 * time.Millisecond) {
		if f() {
			return
		}
	}
	c.t.Fatalf("no se logró: %s\n%s", que, c.log.String())
}

func (c *casa) rss(n string) int {
	d, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", c.procs[n].Process.Pid))
	if err != nil {
		return 0
	}
	var kb int
	if m := regexp.MustCompile(`VmRSS:\s+(\d+)`).FindSubmatch(d); m != nil {
		fmt.Sscan(string(m[1]), &kb)
	}
	return kb / 1024
}

func TestLosTresServicios(t *testing.T) {
	c := &casa{t: t, d: t.TempDir(), procs: map[string]*exec.Cmd{}, galleta: map[string]string{}, ag: agente(t)}
	t.Cleanup(func() {
		for _, p := range c.procs {
			p.Process.Kill()
			p.Wait()
		}
	})
	c.compilar()
	ewc, huella := servidorEWC(t)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/notifications") {
			io.WriteString(w, "[]")
			return
		}
		io.WriteString(w, "{}")
	}))
	defer gh.Close()
	ml, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ml.Close()
	go (&brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, n net.Conn, tema string) {
		brokerfalso.Publicar(n, tema, `{"cpu":7,"ram":20}`)
	}}).Servir(ml)
	puerto, sys := libre(t, "tcp"), libre(t, "udp4")
	c.url = "http://" + puerto
	llave := func(n string) string { return c.archivo(n, strings.Repeat(n, 12)) }
	kr, ke := llave("llave-r"), llave("llave-e")
	c.archivo("pin.env", "PIN_HASH="+hashPIN+hashDe(t)+"\n")
	c.config("nucleo.json", map[string]any{"escucha": puerto, "hosts": []string{"tonatiuh.local"}, "puertas": []string{}, "zona": "Etc/GMT+6", "datos": c.ruta("datos"), "syslog": c.ruta("syslog"), "oui": "", "ancla": c.ruta("ancla.json"),
		"avisos":  filepath.Dir(c.archivo("copias.json", `{"cuando":"2026-11-30T03:00:00+00:00","llaves":1,"aviso":"falta la llave de la Pi 2"}`)),
		"interno": c.ruta("n.sock"), "recolector": map[string]string{"socket": c.ruta("r.sock"), "llave": kr}, "ejecutor": map[string]string{"socket": c.ruta("e.sock"), "llave": ke}})
	sp := fmt.Sprint(c.ag.Puerto)
	c.config("ejecutor.json", map[string]any{"socket": c.ruta("e.sock"), "llave": ke, "secretos": c.archivo("rw.env", "SW_RW_USUARIO=prueba\nSW_RW_AUTH="+agentefalso.Auth+"\nSW_RW_PRIV="+agentefalso.Priv+"\n"), "pin": c.ruta("pin.env"),
		"protegidos": c.ruta("protegidos.json"), "diario": c.ruta("acciones.jsonl"), "switch": "127.0.0.1", "puerto": json.Number(sp), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8"}, "vpn": []string{}})
	c.config("recolector.json", map[string]any{"socket": c.ruta("r.sock"), "llave": kr, "nucleo": c.ruta("n.sock"), "almacen": c.ruta("camaras"), "sombra": false, "modem": "127.0.0.1", "sondas": false, "internet": false,
		"secretos": c.archivo("ro.env", "SW_USUARIO=prueba\nSW_AUTH="+agentefalso.Auth+"\nSW_PRIV="+agentefalso.Priv+"\nEWC_USUARIO=lector\nEWC_CONTRASENA="+secretoE+"\nMQTT_USUARIO=pc\nMQTT_CONTRASENA="+secretoMQ+"\nGITHUB_TOKEN="+secretoGH+"\n"),
		"switch":   map[string]any{"host": "127.0.0.1", "puerto": json.Number(sp)}, "ewc": map[string]string{"url": ewc, "huella": huella}, "github": map[string]any{"url": gh.URL, "repos": []string{"org/ejemplo"}},
		"computadora": map[string]any{"broker": ml.Addr().String(), "tema": "pc/estado", "mac": "00:00:5e:00:53:99", "campos": map[string]string{"cpu": "cpu", "ram": "ram"}}, "pi": map[string]string{"raiz": "/", "disco": "/"},
		"syslog": map[string]string{"escucha": sys, "carpeta": c.ruta("syslog")}})

	if d, err := exec.Command(c.ruta("bin/nucleo"), "-config", c.ruta("nucleo.json"), "-importar", "../importador/testdata/inventario.yaml", "-casa", "../importador/testdata/casa.yaml", "-protegidos", c.ruta("protegidos.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.cuentas()
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.lanzar(n)
	}
	c.hasta("que conteste", 15*time.Second, func() bool { k, _ := c.pedir("GET", "/viva", "", nil, nil); return k == 200 })
	for _, u := range []string{"admin", "lector"} {
		if k, d := c.pedir("POST", "/sesion", u, map[string]string{"usuario": u, "contrasena": clave}, nil); k != 200 {
			t.Fatal(k, string(d))
		}
	}
	tiene := func(ruta, texto string) func() bool {
		return func() bool {
			k, d := c.pedir("GET", ruta, "lector", nil, nil)
			return k == 200 && strings.Contains(string(d), texto)
		}
	}
	c.hasta("leer el switch", 20*time.Second, tiene("/red/switch", `"puerto":"Gi0/12"`))
	c.hasta("leer el Wi-Fi", 20*time.Second, tiene("/red/wifi/clientes", "00:00:5e:00:53:aa"))
	c.hasta("leer la Pi", 20*time.Second, tiene("/operacion/pi", "discoPct"))
	c.hasta("leer GitHub", 20*time.Second, tiene("/ajustes/fuentes", `"id":"github"`))
	c.hasta("recibir MQTT", 20*time.Second, tiene("/ajustes/fuentes", `"id":"computadora"`))
	c.hasta("ver en Salud que el switch no se respalda solo", 45*time.Second, tiene("/operacion/salud", `"que":"No se respalda solo: el puerto 69`))
	c.hasta("saber en Respaldos, antes de pedirlo, que no se puede leer en vivo", 45*time.Second, tiene("/respaldos", `"enVivo":false,"enVivoNo":"Todavía no se puede`))
	c.hasta("ver en Salud el aviso de las copias", 20*time.Second, tiene("/operacion/salud", `"que":"falta la llave de la Pi 2"`))
	c.hasta("ver protegidos", 20*time.Second, tiene("/red/switch", `"protegido":{"aviso":"por aquí llega la Pi"`))
	// paridad antes de escribir nada: después de una acción, cómo se ve el puerto depende de si ya se volvió a leer
	c.hasta("leer las fuentes de la prueba de paridad", 20*time.Second, tiene("/ajustes/fuentes", `"id":"syslog"`))
	c.paridad()
	c.conectores()

	// una acción de punta a punta: rol → firma → PIN → SNMP → relectura → bitácora
	accion := func(p string, cuerpo map[string]any) (int, string) {
		k, d := c.pedir("POST", "/acciones", "admin", cuerpo, map[string]string{"X-Pin": p})
		var e struct{ Id, Codigo string }
		json.Unmarshal(d, &e)
		return k, e.Id + e.Codigo
	}
	if k, x := accion("000000", map[string]any{"accion": "apagar", "puerto": "Gi0/9"}); k != 401 {
		t.Fatal(k, x)
	}
	if k, x := accion(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/3", "confirmado": true}); k != 403 || x != "protegido" {
		t.Fatal(k, x)
	}
	if k, x := accion(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/1"}); k != 428 {
		t.Fatal(k, x)
	}
	k, id := accion(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/9"})
	if k != 202 {
		t.Fatal(k, id)
	}
	c.hasta("que termine la acción", 10*time.Second, tiene("/acciones/"+id, `"fase":"hecha"`))
	if c.ag.Valor(".1.3.6.1.2.1.2.2.1.7.10109") != 2 || c.ag.Valor(".1.3.6.1.2.1.2.2.1.7.10103") != 1 {
		t.Fatal(c.ag.Escrituras())
	}
	c.hasta("respaldar el EWC (el automático pudo ir primero)", 30*time.Second, func() bool { k, _ := c.pedir("POST", "/respaldos/ewc", "admin", nil, nil); return k == 200 })
	c.hasta("comparar el EWC", 5*time.Second, func() bool {
		k, d := c.pedir("GET", "/respaldos/ewc/comparar?a=ahora&b=ahora", "admin", nil, nil)
		return k == 200 && strings.Contains(string(d), `"filas"`)
	})
	if k, _ := c.pedir("GET", "/respaldos/ewc/comparar?a=ahora&b=ahora", "lector", nil, nil); k != 403 {
		t.Fatal(k)
	}

	c.programados()
	c.bloqueos("00:00:5e:00:53:aa", "0000.5e00.53aa")
	c.impresora3D(kr)
	c.progreso(accion)

	// el núcleo se reinicia: nada se pierde, el recolector y el ejecutor siguen
	c.parar("nucleo")
	c.lanzar("nucleo")
	c.hasta("que vuelva", 15*time.Second, func() bool { k, _ := c.pedir("GET", "/viva", "", nil, nil); return k == 200 })
	c.hasta("seguir con la misma sesión y datos", 80*time.Second, tiene("/red/switch", `"sinGuardar":true`))
	c.hasta("volver a recibir", 80*time.Second, tiene("/red/switch", `"puerto":"Gi0/12"`))
	c.planes()
	if k, d := c.pedir("GET", "/operacion/bitacora/verificacion", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"integra":true`) {
		t.Fatal(k, string(d))
	}
	t.Logf("RSS en reposo (amd64): núcleo %d MB, recolector %d MB, ejecutor %d MB", c.rss("nucleo"), c.rss("recolector"), c.rss("ejecutor"))
	if s := c.rss("nucleo") + c.rss("recolector") + c.rss("ejecutor"); s > 250 {
		t.Errorf("los tres suman %d MB: el tope es 250", s)
	}
	for _, n := range []string{"recolector", "nucleo", "ejecutor"} {
		c.parar(n)
	}
	if d, err := exec.Command(c.ruta("bin/nucleo"), "-config", c.ruta("nucleo.json"), "-verificar").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, d)
	}
	todo := c.log.String()
	filepath.WalkDir(c.ruta("datos"), func(r string, d os.DirEntry, err error) error {
		if i, e := d.Info(); e == nil && i.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: permisos %v", r, i.Mode())
		}
		return err
	})
	for _, s := range []string{pin, clave, secretoE, secretoMQ, secretoGH, agentefalso.Auth, agentefalso.Priv, c.galleta["admin"]} {
		if strings.Contains(todo, s) {
			t.Errorf("salió un secreto en los logs")
		}
	}
	if strings.Contains(todo, "pánico") {
		t.Error(todo)
	}
}

// progreso: la acción se ve con sus pasos en dos pantallas y en la pared; el núcleo se reinicia a la mitad, sigue viéndose, y termina una sola vez.
func (c *casa) progreso(accion func(string, map[string]any) (int, string)) {
	c.t.Helper()
	const oper = ".1.3.6.1.2.1.2.2.1.8.10112"
	c.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if p, hay := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); hay {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = 2 // el enlace no vuelve hasta que la prueba diga
		}
		return false, nil
	})
	k, d := c.pedir("POST", "/ajustes/paredes", "admin", map[string]any{"nombre": "Cocina", "idioma": "en"}, map[string]string{"X-Pin": pin})
	var l struct{ Llave string }
	if json.Unmarshal(d, &l); k != 201 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.pedir("POST", "/sesion/pared", "pared", map[string]string{"llave": l.Llave}, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	ctx, fin := context.WithTimeout(ctx, 60*time.Second)
	defer fin()
	oye := func(rol string) func() string { // los eventos «accion» que le llegan
		q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/eventos", nil)
		q.Host = "tonatiuh.local"
		q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: c.galleta[rol]})
		w, err := http.DefaultClient.Do(q)
		if err != nil || w.StatusCode != 200 {
			c.t.Fatal(rol, w, err)
		}
		var mu sync.Mutex
		var b strings.Builder
		go func() {
			defer w.Body.Close()
			s := bufio.NewScanner(w.Body)
			s.Buffer(nil, 1<<20)
			for s.Scan() {
				if s.Text() == "event: accion" && s.Scan() {
					t := s.Text()
					if !strings.HasPrefix(t, "data:") && s.Scan() {
						t = s.Text()
					}
					mu.Lock()
					b.WriteString(t + "\n")
					mu.Unlock()
				}
			}
		}()
		return func() string { mu.Lock(); defer mu.Unlock(); return b.String() }
	}
	pantallas := []func() string{oye("admin"), oye("lector"), oye("pared")}
	k, id := accion(pin, map[string]any{"accion": "bounce", "puerto": "Gi0/12"})
	if k != 202 {
		c.t.Fatal(k, id)
	}
	tiene := func(rol, texto string) func() bool {
		return func() bool {
			_, d := c.pedir("GET", "/casa", rol, nil, nil)
			i := strings.Index(string(d), `"accion":{`)
			return i >= 0 && strings.Contains(string(d)[i:], texto)
		}
	}
	c.hasta("verla en la pared, entrando a media", 8*time.Second, tiene("pared", `"paso":"esperando"`))
	c.hasta("y quién la mandó", time.Second, tiene("lector", `"quien":"admin"`))
	for _, p := range pantallas {
		c.hasta("que cada pantalla la oiga empezar y cambiar de paso", 8*time.Second, func() bool { return strings.Contains(p(), `"paso":"esperando"`) && strings.Contains(p(), `"duraS":65`) })
	}
	if k, _ := accion(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/9"}); k != 409 {
		c.t.Fatal("mientras corre no se puede otra", k)
	}
	c.parar("nucleo")
	c.lanzar("nucleo")
	c.hasta("que vuelva", 15*time.Second, func() bool { k, _ := c.pedir("GET", "/viva", "", nil, nil); return k == 200 })
	c.hasta("que la acción siga viéndose tras el reinicio", 15*time.Second, tiene("pared", `"paso":"esperando_enlace"`))
	c.hasta("con quien la mandó", time.Second, tiene("admin", `"quien":"admin"`))
	otra := oye("lector")
	c.ag.Poner(oper, 1)
	c.hasta("que se oiga terminar", 15*time.Second, func() bool { return strings.Contains(otra(), `"fase":"hecha"`) })
	c.hasta("y deje de verse", 5*time.Second, func() bool {
		_, d := c.pedir("GET", "/casa", "pared", nil, nil)
		return strings.Contains(string(d), `"accion":null`)
	})
	if n := strings.Count(otra(), `"fase":"hecha"`); n != 1 {
		c.t.Fatal(n, otra())
	}
	for _, p := range pantallas {
		for _, no := range []string{pin, `"valor"`, `"desde"`} {
			if strings.Contains(p(), no) {
				c.t.Errorf("salió %s", no)
			}
		}
	}
	c.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if p, hay := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); hay {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Valor
		}
		return false, nil
	})
}

// impresora3D: el lote firmado llega a la API y al flujo en vivo, y la luz llega al ejecutor (que aquí no la tiene configurada: la nube real no se toca).
func (c *casa) impresora3D(llave string) {
	c.t.Helper()
	if k, d := c.pedir("POST", "/equipos", "admin", map[string]any{"nombre": "Impresora de ejemplo", "tipo": "impresora3d"}, nil); k != 201 && k != 200 {
		c.t.Fatal(k, string(d))
	}
	k, err := firma.LeerLlave(llave)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/eventos", nil)
	q.Host = "tonatiuh.local"
	q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: c.galleta["lector"]})
	w, err := http.DefaultClient.Do(q)
	if err != nil || w.StatusCode != 200 {
		c.t.Fatal(w, err)
	}
	defer w.Body.Close()
	si := true
	j, _ := json.Marshal(lectura.DatosBambu{EnLinea: true, Estado: "imprimiendo", Luz: &si, AMS: []lectura.Bandeja{}, Errores: []string{}})
	if err := firma.NuevoCliente(c.ruta("n.sock"), k).Pedir(ctx, "POST", "/lotes", lectura.Lote{Fuente: lectura.Bambu, Cuando: time.Now().UTC(), CadaS: 60, Datos: j}, nil); err != nil {
		c.t.Fatal(err)
	}
	s := bufio.NewScanner(w.Body)
	s.Buffer(nil, 1<<20)
	visto := false
	for !visto && s.Scan() {
		if s.Text() == "event: bambu" {
			visto = s.Scan() && strings.Contains(s.Text()+"\n"+func() string { s.Scan(); return s.Text() }(), `"estado":"imprimiendo"`)
		}
	}
	if !visto {
		c.t.Fatal("el evento no salió", s.Err())
	}
	if k, d := c.pedir("GET", "/equipos/bambu", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"luz":true`) {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.pedir("PUT", "/equipos/bambu/luz", "admin", map[string]bool{"encendida": false}, nil); k != 503 || !strings.Contains(string(d), "no está configurada en el ejecutor") {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.pedir("GET", "/equipos/bambu/portada", "lector", nil, nil); k != 404 {
		c.t.Fatal(k, string(d))
	}
}

func (c *casa) cuentas() {
	b, err := base.Abrir(ctx, c.ruta("datos/operacion.db"), migraciones.Operacion, time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	defer b.Cerrar()
	s, err := sesiones.Nuevo(ctx, b, bitacora.Nueva(b, c.ruta("ancla.json"), time.Now), time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, u := range []string{"admin", "lector"} {
		p := clave
		if _, err := s.Crear(ctx, sesiones.Datos{Usuario: u, Nombre: u, Rol: u, Contrasena: &p}, "prueba", "127.0.0.1"); err != nil {
			c.t.Fatal(err)
		}
	}
}

// programados: se dan, se ven y se cancelan entre los dos servicios de verdad; con el núcleo corriendo, la maqueta no se toca.
func (c *casa) programados() {
	c.t.Helper()
	k, d := c.pedir("POST", "/programadas", "admin", map[string]any{"accion": "bounce", "puerto": "Gi0/12", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}, map[string]string{"X-Pin": pin})
	if k == 503 && strings.Contains(string(d), "error.programada.reloj") {
		c.t.Log("esta máquina no tiene la hora sincronizada: programar no se prueba")
	} else {
		var x struct{ Id string }
		if err := json.Unmarshal(d, &x); k != 201 || err != nil {
			c.t.Fatal(k, string(d))
		}
		if k, d := c.pedir("DELETE", "/programadas/"+x.Id, "admin", nil, nil); k != 204 {
			c.t.Fatal(k, string(d))
		}
		if d, err := os.ReadFile(c.ruta("programadas.json")); err != nil || strings.TrimSpace(string(d)) != "[]" {
			c.t.Fatal(string(d), err)
		}
	}
	if k, d := c.pedir("GET", "/programadas", "lector", nil, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	if d, err := exec.Command(c.ruta("bin/nucleo"), "-config", c.ruta("nucleo.json"), "-maqueta", "../importador/testdata/casa.yaml").CombinedOutput(); err == nil || !strings.Contains(string(d), "detén el núcleo") {
		c.t.Fatalf("%v %s", err, d)
	}
}
