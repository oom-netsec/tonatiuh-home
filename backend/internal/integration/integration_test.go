// Package integracion arranca los tres binarios de verdad contra equipos simulados: SNMPv3, RESTCONF, MQTT, IPP, GitHub y syslog.
package integration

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

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

const (
	pin      = "482913"
	keyName  = "una contraseña larga"
	hashPIN  = "pbkdf2_sha256$1000$30313233343536373839616263646566$"
	mqSecret = "secreto-mqtt-prueba"
	eSecret  = "secreto-ewc-prueba"
)

var ctx = context.Background()

type out struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *out) Write(d []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(d) }
func (s *out) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type home struct {
	tftp   string
	t      *testing.T
	d      string
	log    out
	procs  map[string]*exec.Cmd
	url    string
	cookie map[string]string
	ag     *fakeagent.Agent
}

func (c *home) rpath(n string) string { return filepath.Join(c.d, n) }

func (c *home) file(n, v string) string {
	c.t.Helper()
	if err := os.WriteFile(c.rpath(n), []byte(v), 0o600); err != nil {
		c.t.Fatal(err)
	}
	return c.rpath(n)
}

func (c *home) config(n string, v any) string {
	j, err := json.Marshal(v)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.file(n, string(j))
}

func free(t *testing.T, network string) string {
	t.Helper()
	if network == "udp4" {
		p, err := net.ListenPacket(network, "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		return p.LocalAddr().String()
	}
	l, err := net.Listen(network, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func agent(t *testing.T) *fakeagent.Agent {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(100000), ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.1": 1, ".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": 20, ".1.3.6.1.4.1.9.9.13.1.3.1.3.1004": 50}
	for n := 1; n <= 12; n++ {
		i := fmt.Sprint(10100 + n)
		v[".1.3.6.1.2.1.31.1.1.1.1."+i] = fmt.Sprintf("Gi0/%d", n)
		v[".1.3.6.1.2.1.31.1.1.1.18."+i] = "puerto ejemplo"
		for _, or := range []string{"2.2.1.7", "2.2.1.8"} {
			v[".1.3.6.1.2.1."+or+"."+i] = 1
		}
		v[".1.3.6.1.2.1.31.1.1.1.15."+i] = 1000
		for _, or := range []string{"31.1.1.1.6", "31.1.1.1.10", "2.2.1.14", "2.2.1.19"} {
			v[".1.3.6.1.2.1."+or+"."+i] = int64(1000)
		}
		v[fmt.Sprintf(".1.3.6.1.2.1.105.1.1.1.6.1.%d", n)], v[fmt.Sprintf(".1.3.6.1.2.1.105.1.1.1.3.1.%d", n)] = 3, 1
		v[fmt.Sprintf(".1.3.6.1.2.1.17.1.4.1.2.%d", n)] = 10100 + n
		v[".1.3.6.1.4.1.9.9.68.1.2.2.1.2."+i] = 1
	}
	v[".1.3.6.1.2.1.17.4.3.1.2.0.0.94.0.83.16"], v[".1.3.6.1.2.1.17.4.3.1.3.0.0.94.0.83.16"] = 8, 3
	a := fakeagent.New(t, v)
	a.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if strings.HasPrefix(e.OID, ".1.3.6.1.4.1.9.9.96.") { // este switch no copia su configuración
			return false, errors.New("notWritable")
		}
		if p, there := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); there {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Value
		}
		return false, nil
	})
	return a
}

func ewcServer(t *testing.T) (string, string) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, p, _ := r.BasicAuth(); p != eSecret {
			w.WriteHeader(401)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "capwap-data"):
			io.WriteString(w, `{"x:c":[{"wtp-mac":"00:00:5e:00:53:04","name":"ARRIBA","ip-addr":"192.0.2.4"}]}`)
		case strings.HasSuffix(r.URL.Path, "client-oper-data"):
			io.WriteString(w, `{"x:c":{"common-oper-data":[{"client-mac":"00:00:5e:00:53:aa","ap-name":"ARRIBA"}],"traffic-stats":[{"ms-mac-address":"00:00:5e:00:53:aa","most-recent-rssi":-50}]}}`)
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

func (c *home) compile() {
	b := exec.Command("go", "build", "-o", c.d+"/bin/", "./cmd/...")
	b.Dir = "../.."
	if d, err := b.CombinedOutput(); err != nil {
		c.t.Fatalf("%v: %s", err, d)
	}
}

func (c *home) launch(n string) {
	c.t.Helper()
	p := exec.Command(c.rpath("bin/"+n), "-config", c.rpath(n+".json"))
	p.Stdout, p.Stderr = &c.log, &c.log
	if err := p.Start(); err != nil {
		c.t.Fatal(err)
	}
	c.procs[n] = p
}

func (c *home) stop(n string) {
	p := c.procs[n]
	delete(c.procs, n)
	p.Process.Signal(syscall.SIGTERM)
	end := make(chan error, 1)
	go func() { end <- p.Wait() }()
	select {
	case err := <-end:
		if err != nil {
			c.t.Errorf("%s no terminó bien: %v\n%s", n, err, c.log.String())
		}
	case <-time.After(20 * time.Second):
		p.Process.Kill()
		c.t.Errorf("%s no terminó", n)
	}
}

func (c *home) ask(method, rpath, role string, body any, cab map[string]string) (int, []byte) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		r = bytes.NewReader(j)
	}
	q, _ := http.NewRequest(method, c.url+"/api/v1"+rpath, r)
	q.Host = "tonatiuh.local"
	if r != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if g := c.cookie[role]; g != "" {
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
		if g.Name == "__Host-tonatiuh" && role != "" {
			c.cookie[role] = g.Value
		}
	}
	return w.StatusCode, d
}

func (c *home) until(what string, d time.Duration, f func() bool) {
	c.t.Helper()
	for t := time.Now(); time.Since(t) < d; time.Sleep(100 * time.Millisecond) {
		if f() {
			return
		}
	}
	c.t.Fatalf("no se logró: %s\n%s", what, c.log.String())
}

func (c *home) rss(n string) int {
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

func TestThreeServices(t *testing.T) {
	c := &home{t: t, d: t.TempDir(), procs: map[string]*exec.Cmd{}, cookie: map[string]string{}, ag: agent(t)}
	t.Cleanup(func() {
		for _, p := range c.procs {
			p.Process.Kill()
			p.Wait()
		}
	})
	c.compile()
	ewc, fingerprint := ewcServer(t)
	ml, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ml.Close()
	go (&fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, n net.Conn, topic string) {
		fakebroker.Publish(n, topic, `{"cpu":7,"ram":20}`)
	}}).Serve(ml)
	port, sys := free(t, "tcp"), free(t, "udp4")
	c.url = "http://" + port
	key := func(n string) string { return c.file(n, strings.Repeat(n, 12)) }
	kr, ke := key("llave-r"), key("llave-e")
	c.file("pin.env", "PIN_HASH="+hashPIN+hashOf(t)+"\n")
	c.config("nucleo.json", map[string]any{"escucha": port, "hosts": []string{"tonatiuh.local"}, "puertas": []string{}, "zona": "Etc/GMT+6", "datos": c.rpath("datos"), "syslog": c.rpath("syslog"), "oui": "", "ancla": c.rpath("ancla.json"),
		"ajustes": filepath.Dir(c.rpath("ajustes.json")), // la de ajustes.json y conectores.json, la misma que lee el recolector (0.2)
		"avisos":  filepath.Dir(c.file("copias.json", `{"cuando":"2026-11-30T03:00:00+00:00","llaves":1,"aviso":"falta la llave de respaldo 2"}`)),
		"interno": c.rpath("n.sock"), "recolector": map[string]string{"socket": c.rpath("r.sock"), "llave": kr}, "ejecutor": map[string]string{"socket": c.rpath("e.sock"), "llave": ke}})
	sp := fmt.Sprint(c.ag.Port)
	c.config("ejecutor.json", map[string]any{"socket": c.rpath("e.sock"), "llave": ke, "secretos": c.file("rw.env", "SW_RW_USUARIO=prueba\nSW_RW_AUTH="+fakeagent.Auth+"\nSW_RW_PRIV="+fakeagent.Priv+"\n"), "pin": c.rpath("pin.env"),
		"protegidos": c.rpath("protegidos.json"), "diario": c.rpath("acciones.jsonl"), "switch": "127.0.0.1", "puerto": json.Number(sp), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8"}, "vpn": []string{}})
	c.config("recolector.json", map[string]any{"socket": c.rpath("r.sock"), "llave": kr, "nucleo": c.rpath("n.sock"), "almacen": c.rpath("camaras"), "sombra": false, "modem": "127.0.0.1", "sondas": false, "internet": false, "ajustes": c.file("ajustes.json", `{"idioma":"es","velocidad":false}`),
		"secretos": c.file("ro.env", "SW_USUARIO=prueba\nSW_AUTH="+fakeagent.Auth+"\nSW_PRIV="+fakeagent.Priv+"\nEWC_USUARIO=lector\nEWC_CONTRASENA="+eSecret+"\nMQTT_USUARIO=pc\nMQTT_CONTRASENA="+mqSecret+"\n"),
		"switch":   map[string]any{"host": "127.0.0.1", "puerto": json.Number(sp)}, "ewc": map[string]string{"url": ewc, "huella": fingerprint},
		"computadora": map[string]any{"broker": ml.Addr().String(), "tema": "pc/estado", "mac": "00:00:5e:00:53:99", "campos": map[string]string{"cpu": "cpu", "ram": "ram"}}, "host": map[string]string{"raiz": "/", "disco": "/"},
		"syslog": map[string]string{"escucha": sys, "carpeta": c.rpath("syslog")}})

	if d, err := exec.Command(c.rpath("bin/nucleo"), "-config", c.rpath("nucleo.json"), "-importar", "../importador/testdata/inventario.yaml", "-casa", "../importador/testdata/casa.yaml", "-protegidos", c.rpath("protegidos.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.accounts()
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.launch(n)
	}
	c.until("que conteste", 15*time.Second, func() bool { k, _ := c.ask("GET", "/viva", "", nil, nil); return k == 200 })
	for _, u := range []string{"admin", "lector"} {
		if k, d := c.ask("POST", "/sesion", u, map[string]string{"usuario": u, "contrasena": keyName}, nil); k != 200 {
			t.Fatal(k, string(d))
		}
	}
	has := func(rpath, text string) func() bool {
		return func() bool {
			k, d := c.ask("GET", rpath, "lector", nil, nil)
			return k == 200 && strings.Contains(string(d), text)
		}
	}
	c.until("leer el switch", 20*time.Second, has("/red/switch", `"puerto":"Gi0/12"`))
	c.until("leer el Wi-Fi", 20*time.Second, has("/red/wifi/clientes", "00:00:5e:00:53:aa"))
	c.until("leer el host", 20*time.Second, has("/operacion/host", "discoPct"))
	c.until("recibir MQTT", 20*time.Second, has("/ajustes/fuentes", `"id":"computadora"`))
	c.until("ver en Salud que el switch no se respalda solo", 45*time.Second, has("/operacion/salud", `"que":"No se respalda solo: el puerto 69`))
	c.until("saber en Respaldos, antes de pedirlo, que no se puede leer en vivo", 45*time.Second, has("/respaldos", `"enVivo":false,"enVivoNo":"Todavía no se puede`))
	c.until("ver en Salud el aviso de las copias", 20*time.Second, has("/operacion/salud", `"que":"falta la llave de respaldo 2"`))
	c.until("ver protegidos", 20*time.Second, has("/red/switch", `"protegido":{"aviso":"enlace con el servidor"`))
	// paridad antes de escribir nada: después de una acción, cómo se ve el puerto depende de si ya se volvió a leer
	c.until("leer las fuentes de la prueba de paridad", 20*time.Second, has("/ajustes/fuentes", `"id":"syslog"`))
	c.parity()
	c.connectors()

	// una acción de punta a punta: rol → firma → PIN → SNMP → relectura → bitácora
	action := func(p string, body map[string]any) (int, string) {
		k, d := c.ask("POST", "/acciones", "admin", body, map[string]string{"X-Pin": p})
		var e struct{ Id, Code string }
		json.Unmarshal(d, &e)
		return k, e.Id + e.Code
	}
	if k, x := action("000000", map[string]any{"accion": "apagar", "puerto": "Gi0/9"}); k != 401 {
		t.Fatal(k, x)
	}
	if k, x := action(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/7", "confirmado": true}); k != 403 || x != "protegido" {
		t.Fatal(k, x)
	}
	if k, x := action(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/8"}); k != 428 {
		t.Fatal(k, x)
	}
	k, id := action(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/9"})
	if k != 202 {
		t.Fatal(k, id)
	}
	c.until("que termine la acción", 10*time.Second, has("/acciones/"+id, `"fase":"hecha"`))
	if c.ag.Value(".1.3.6.1.2.1.2.2.1.7.10109") != 2 || c.ag.Value(".1.3.6.1.2.1.2.2.1.7.10107") != 1 {
		t.Fatal(c.ag.Writes())
	}
	c.until("respaldar el EWC (el automático pudo ir primero)", 30*time.Second, func() bool { k, _ := c.ask("POST", "/respaldos/ewc", "admin", nil, nil); return k == 200 })
	c.until("comparar el EWC", 5*time.Second, func() bool {
		k, d := c.ask("GET", "/respaldos/ewc/comparar?a=ahora&b=ahora", "admin", nil, nil)
		return k == 200 && strings.Contains(string(d), `"filas"`)
	})
	if k, _ := c.ask("GET", "/respaldos/ewc/comparar?a=ahora&b=ahora", "lector", nil, nil); k != 403 {
		t.Fatal(k)
	}

	c.scheduled()
	c.blocks("00:00:5e:00:53:aa", "0000.5e00.53aa")
	c.printer3D(kr)
	c.progress(action)

	// el núcleo se reinicia: nada se pierde, el recolector y el ejecutor siguen
	c.stop("nucleo")
	c.launch("nucleo")
	c.until("que vuelva", 15*time.Second, func() bool { k, _ := c.ask("GET", "/viva", "", nil, nil); return k == 200 })
	c.until("seguir con la misma sesión y datos", 80*time.Second, has("/red/switch", `"sinGuardar":true`))
	c.until("volver a recibir", 80*time.Second, has("/red/switch", `"puerto":"Gi0/12"`))
	c.plans()
	if k, d := c.ask("GET", "/operacion/bitacora/verificacion", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"integra":true`) {
		t.Fatal(k, string(d))
	}
	t.Logf("RSS en reposo (amd64): núcleo %d MB, recolector %d MB, ejecutor %d MB", c.rss("nucleo"), c.rss("recolector"), c.rss("ejecutor"))
	if s := c.rss("nucleo") + c.rss("recolector") + c.rss("ejecutor"); s > 250 {
		t.Errorf("los tres suman %d MB: el tope es 250", s)
	}
	for _, n := range []string{"recolector", "nucleo", "ejecutor"} {
		c.stop(n)
	}
	if d, err := exec.Command(c.rpath("bin/nucleo"), "-config", c.rpath("nucleo.json"), "-verificar").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, d)
	}
	all := c.log.String()
	filepath.WalkDir(c.rpath("datos"), func(r string, d os.DirEntry, err error) error {
		if i, e := d.Info(); e == nil && i.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: permisos %v", r, i.Mode())
		}
		return err
	})
	for _, s := range []string{pin, keyName, eSecret, mqSecret, fakeagent.Auth, fakeagent.Priv, c.cookie["admin"]} {
		if strings.Contains(all, s) {
			t.Errorf("salió un secreto en los logs")
		}
	}
	if strings.Contains(all, "pánico") {
		t.Error(all)
	}
}

// progreso: la acción se ve con sus pasos en dos pantallas y en la pared; el núcleo se reinicia a la mitad, sigue viéndose, y termina una sola vez.
func (c *home) progress(action func(string, map[string]any) (int, string)) {
	c.t.Helper()
	const oper = ".1.3.6.1.2.1.2.2.1.8.10112"
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if p, there := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); there {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = 2 // el enlace no vuelve hasta que la prueba diga
		}
		return false, nil
	})
	k, d := c.ask("POST", "/ajustes/paredes", "admin", map[string]any{"nombre": "Cocina", "idioma": "en"}, map[string]string{"X-Pin": pin})
	var l struct{ Key string }
	if json.Unmarshal(d, &l); k != 201 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("POST", "/sesion/pared", "pared", map[string]string{"llave": l.Key}, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	ctx, end := context.WithTimeout(ctx, 60*time.Second)
	defer end()
	hears := func(role string) func() string { // los eventos «accion» que le llegan
		q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/eventos", nil)
		q.Host = "tonatiuh.local"
		q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: c.cookie[role]})
		w, err := http.DefaultClient.Do(q)
		if err != nil || w.StatusCode != 200 {
			c.t.Fatal(role, w, err)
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
	screens := []func() string{hears("admin"), hears("lector"), hears("pared")}
	k, id := action(pin, map[string]any{"accion": "bounce", "puerto": "Gi0/12"})
	if k != 202 {
		c.t.Fatal(k, id)
	}
	has := func(role, text string) func() bool {
		return func() bool {
			_, d := c.ask("GET", "/casa", role, nil, nil)
			i := strings.Index(string(d), `"accion":{`)
			return i >= 0 && strings.Contains(string(d)[i:], text)
		}
	}
	c.until("verla en la pared, entrando a media", 8*time.Second, has("pared", `"paso":"esperando"`))
	c.until("y quién la mandó", time.Second, has("lector", `"quien":"admin"`))
	for _, p := range screens {
		c.until("que cada pantalla la oiga empezar y cambiar de paso", 8*time.Second, func() bool { return strings.Contains(p(), `"paso":"esperando"`) && strings.Contains(p(), `"duraS":65`) })
	}
	if k, _ := action(pin, map[string]any{"accion": "apagar", "puerto": "Gi0/9"}); k != 409 {
		c.t.Fatal("mientras corre no se puede otra", k)
	}
	c.stop("nucleo")
	c.launch("nucleo")
	c.until("que vuelva", 15*time.Second, func() bool { k, _ := c.ask("GET", "/viva", "", nil, nil); return k == 200 })
	c.until("que la acción siga viéndose tras el reinicio", 15*time.Second, has("pared", `"paso":"esperando_enlace"`))
	c.until("con quien la mandó", time.Second, has("admin", `"quien":"admin"`))
	other := hears("lector")
	c.ag.Set(oper, 1)
	c.until("que se oiga terminar", 15*time.Second, func() bool { return strings.Contains(other(), `"fase":"hecha"`) })
	c.until("y deje de verse", 5*time.Second, func() bool {
		_, d := c.ask("GET", "/casa", "pared", nil, nil)
		return strings.Contains(string(d), `"accion":null`)
	})
	if n := strings.Count(other(), `"fase":"hecha"`); n != 1 {
		c.t.Fatal(n, other())
	}
	for _, p := range screens {
		for _, not := range []string{pin, `"valor"`, `"desde"`} {
			if strings.Contains(p(), not) {
				c.t.Errorf("salió %s", not)
			}
		}
	}
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if p, there := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); there {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Value
		}
		return false, nil
	})
}

// impresora3D: el lote firmado llega a la API y al flujo en vivo, y la luz llega al ejecutor (que aquí no la tiene configurada: la nube real no se toca).
func (c *home) printer3D(key string) {
	c.t.Helper()
	if k, d := c.ask("POST", "/equipos", "admin", map[string]any{"nombre": "Impresora de ejemplo", "tipo": "impresora3d"}, nil); k != 201 && k != 200 {
		c.t.Fatal(k, string(d))
	}
	k, err := signing.ReadKey(key)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, end := context.WithTimeout(ctx, 20*time.Second)
	defer end()
	q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/eventos", nil)
	q.Host = "tonatiuh.local"
	q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: c.cookie["lector"]})
	w, err := http.DefaultClient.Do(q)
	if err != nil || w.StatusCode != 200 {
		c.t.Fatal(w, err)
	}
	defer w.Body.Close()
	yes := true
	j, _ := json.Marshal(reading.BambuData{Online: true, State: "imprimiendo", Light: &yes, AMS: []reading.Tray{}, Errors: []string{}})
	if err := signing.NewClient(c.rpath("n.sock"), k).Request(ctx, "POST", "/lotes", reading.Batch{Source: reading.Bambu, When: time.Now().UTC(), EveryS: 60, Data: j}, nil); err != nil {
		c.t.Fatal(err)
	}
	s := bufio.NewScanner(w.Body)
	s.Buffer(nil, 1<<20)
	seen := false
	for !seen && s.Scan() {
		if s.Text() == "event: bambu" {
			seen = s.Scan() && strings.Contains(s.Text()+"\n"+func() string { s.Scan(); return s.Text() }(), `"estado":"imprimiendo"`)
		}
	}
	if !seen {
		c.t.Fatal("el evento no salió", s.Err())
	}
	if k, d := c.ask("GET", "/equipos/bambu", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"luz":true`) {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("PUT", "/equipos/bambu/luz", "admin", map[string]bool{"encendida": false}, nil); k != 503 || !strings.Contains(string(d), "no está configurada en el ejecutor") {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("GET", "/equipos/bambu/portada", "lector", nil, nil); k != 404 {
		c.t.Fatal(k, string(d))
	}
}

func (c *home) accounts() {
	b, err := db.Open(ctx, c.rpath("datos/operacion.db"), migrations.Operations, time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	defer b.Close()
	s, err := sessions.New(ctx, b, auditlog.New(b, c.rpath("ancla.json"), time.Now), time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, u := range []string{"admin", "lector"} {
		p := keyName
		if _, err := s.Create(ctx, sessions.Data{User: u, Name: u, Role: u, Password: &p}, "prueba", "127.0.0.1"); err != nil {
			c.t.Fatal(err)
		}
	}
}

// programados: se dan, se ven y se cancelan entre los dos servicios de verdad; con el núcleo corriendo, la maqueta no se toca.
func (c *home) scheduled() {
	c.t.Helper()
	k, d := c.ask("POST", "/programadas", "admin", map[string]any{"accion": "bounce", "puerto": "Gi0/12", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}, map[string]string{"X-Pin": pin})
	if k == 503 && strings.Contains(string(d), "error.programada.reloj") {
		c.t.Log("esta máquina no tiene la hora sincronizada: programar no se prueba")
	} else {
		var x struct{ Id string }
		if err := json.Unmarshal(d, &x); k != 201 || err != nil {
			c.t.Fatal(k, string(d))
		}
		if k, d := c.ask("DELETE", "/programadas/"+x.Id, "admin", nil, nil); k != 204 {
			c.t.Fatal(k, string(d))
		}
		if d, err := os.ReadFile(c.rpath("programadas.json")); err != nil || strings.TrimSpace(string(d)) != "[]" {
			c.t.Fatal(string(d), err)
		}
	}
	if k, d := c.ask("GET", "/programadas", "lector", nil, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	if d, err := exec.Command(c.rpath("bin/nucleo"), "-config", c.rpath("nucleo.json"), "-maqueta", "../importador/testdata/casa.yaml").CombinedOutput(); err == nil || !strings.Contains(string(d), "detén el núcleo") {
		c.t.Fatalf("%v %s", err, d)
	}
}
