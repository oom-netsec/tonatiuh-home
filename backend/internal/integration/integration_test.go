// Package integration starts the three real binaries against simulated devices: SNMPv3, RESTCONF, MQTT, IPP, GitHub and syslog.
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
	v[".1.3.6.1.2.1.17.4.3.1.2.0.0.94.0.83.16"], v[".1.3.6.1.2.1.17.4.3.1.3.0.0.94.0.83.16"] = 8, 3
	a := fakeagent.New(t, v)
	a.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if strings.HasPrefix(e.OID, ".1.3.6.1.4.1.9.9.96.") { // this switch does not copy its configuration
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
			c.t.Errorf("%s did not stop cleanly: %v\n%s", n, err, c.log.String())
		}
	case <-time.After(20 * time.Second):
		p.Process.Kill()
		c.t.Errorf("%s did not stop", n)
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
	c.t.Fatalf("not achieved: %s\n%s", what, c.log.String())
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
	c.config("core.json", map[string]any{"listen": port, "hosts": []string{"tonatiuh.local"}, "trustedProxies": []string{}, "timezone": "Etc/GMT+6", "data": c.rpath("data"), "syslog": c.rpath("syslog"), "oui": "", "anchor": c.rpath("anchor.json"),
		"settings": filepath.Dir(c.rpath("settings.json")), // the folder of settings.json and connectors.json, the same the collector reads (0.2)
		"notices":  filepath.Dir(c.file("archives.json", `{"when":"2026-11-30T03:00:00+00:00","llaves":1,"warning":"falta la llave de respaldo 2"}`)),
		"internal": c.rpath("n.sock"), "collector": map[string]string{"socket": c.rpath("r.sock"), "key": kr}, "executor": map[string]string{"socket": c.rpath("e.sock"), "key": ke}})
	sp := fmt.Sprint(c.ag.Port)
	c.config("executor.json", map[string]any{"socket": c.rpath("e.sock"), "key": ke, "secrets": c.file("rw.env", "SW_RW_USER="+fakeagent.User+"\nSW_RW_AUTH="+fakeagent.Auth+"\nSW_RW_PRIV="+fakeagent.Priv+"\n"), "pin": c.rpath("pin.env"),
		"protected": c.rpath("protected.json"), "journal": c.rpath("actions.jsonl"), "switch": "127.0.0.1", "port": json.Number(sp), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8"}, "vpn": []string{}})
	c.config("collector.json", map[string]any{"socket": c.rpath("r.sock"), "key": kr, "core": c.rpath("n.sock"), "store": c.rpath("cameras"), "shadow": false, "modem": "127.0.0.1", "probes": false, "internet": false, "settings": c.file("settings.json", `{"language":"es","speed":false}`),
		"secrets": c.file("ro.env", "SW_USER="+fakeagent.User+"\nSW_AUTH="+fakeagent.Auth+"\nSW_PRIV="+fakeagent.Priv+"\nEWC_USER=lector\nEWC_PASSWORD="+eSecret+"\nMQTT_USER=pc\nMQTT_PASSWORD="+mqSecret+"\n"),
		"switch":  map[string]any{"host": "127.0.0.1", "port": json.Number(sp)}, "ewc": map[string]string{"url": ewc, "fingerprint": fingerprint},
		"computer": map[string]any{"broker": ml.Addr().String(), "topic": "pc/state", "mac": "00:00:5e:00:53:99", "fields": map[string]string{"cpu": "cpu", "ram": "ram"}}, "host": map[string]string{"root": "/", "disk": "/"},
		"syslog": map[string]string{"listen": sys, "folder": c.rpath("syslog")}})

	if d, err := exec.Command(c.rpath("bin/core"), "-config", c.rpath("core.json"), "-import", "../importer/testdata/inventario.yaml", "-home", "../importer/testdata/casa.yaml", "-protected", c.rpath("protected.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.accounts()
	for _, n := range []string{"executor", "core", "collector"} {
		c.launch(n)
	}
	c.until("it answers", 15*time.Second, func() bool { k, _ := c.ask("GET", "/live", "", nil, nil); return k == 200 })
	for _, u := range []string{"admin", "viewer"} {
		if k, d := c.ask("POST", "/session", u, map[string]string{"user": u, "password": keyName}, nil); k != 200 {
			t.Fatal(k, string(d))
		}
	}
	has := func(rpath, text string) func() bool {
		return func() bool {
			k, d := c.ask("GET", rpath, "viewer", nil, nil)
			return k == 200 && strings.Contains(string(d), text)
		}
	}
	c.until("read the switch", 20*time.Second, has("/network/switch", `"port":"Gi0/12"`))
	c.until("read the Wi-Fi", 20*time.Second, has("/network/wifi/clients", "00:00:5e:00:53:aa"))
	c.until("read the host", 20*time.Second, has("/operations/host", "diskPct"))
	c.until("receive MQTT", 20*time.Second, has("/settings/sources", `"id":"computer"`))
	c.until("see in Health that the switch is not backed up automatically", 45*time.Second, has("/operations/health", `"what":"Not being backed up automatically: port 69`))
	c.until("know in Backups, before asking, that it can't be read live", 45*time.Second, has("/backups", `"live":false,"liveUnavailable":"The running configuration can't be read yet`))
	c.until("see the archives warning in Health", 20*time.Second, has("/operations/health", `"what":"falta la llave de respaldo 2"`))
	c.until("see the protected ports", 20*time.Second, has("/network/switch", `"warning":"enlace con el servidor"`))
	// parity before writing anything: after an action, how the port looks depends on whether it has been read again
	c.until("read the sources for the parity test", 20*time.Second, has("/settings/sources", `"id":"syslog"`))
	c.parity()
	c.connectors()

	// an action end to end: role → signature → PIN → SNMP → reread → audit log
	action := func(p string, body map[string]any) (int, string) {
		k, d := c.ask("POST", "/actions", "admin", body, map[string]string{"X-Pin": p})
		var e struct{ Id, Code string }
		json.Unmarshal(d, &e)
		return k, e.Id + e.Code
	}
	if k, x := action("000000", map[string]any{"action": "off", "port": "Gi0/9"}); k != 401 {
		t.Fatal(k, x)
	}
	if k, x := action(pin, map[string]any{"action": "off", "port": "Gi0/7", "confirmed": true}); k != 403 || x != "protected" {
		t.Fatal(k, x)
	}
	if k, x := action(pin, map[string]any{"action": "off", "port": "Gi0/8"}); k != 428 {
		t.Fatal(k, x)
	}
	k, id := action(pin, map[string]any{"action": "off", "port": "Gi0/9"})
	if k != 202 {
		t.Fatal(k, id)
	}
	c.until("the action finishes", 10*time.Second, has("/actions/"+id, `"phase":"done"`))
	if c.ag.Value(".1.3.6.1.2.1.2.2.1.7.10109") != 2 || c.ag.Value(".1.3.6.1.2.1.2.2.1.7.10107") != 1 {
		t.Fatal(c.ag.Writes())
	}
	c.until("back up the EWC (the automatic one may have gone first)", 30*time.Second, func() bool { k, _ := c.ask("POST", "/backups/ewc", "admin", nil, nil); return k == 200 })
	c.until("compare the EWC", 5*time.Second, func() bool {
		k, d := c.ask("GET", "/backups/ewc/compare?a=running&b=running", "admin", nil, nil)
		return k == 200 && strings.Contains(string(d), `"rows"`)
	})
	if k, _ := c.ask("GET", "/backups/ewc/compare?a=running&b=running", "viewer", nil, nil); k != 403 {
		t.Fatal(k)
	}

	c.scheduled()
	c.blocks("00:00:5e:00:53:aa", "0000.5e00.53aa")
	c.printer3D(kr)
	c.progress(action)

	// the core restarts: nothing is lost, the collector and the executor go on
	c.stop("core")
	c.launch("core")
	c.until("it comes back", 15*time.Second, func() bool { k, _ := c.ask("GET", "/live", "", nil, nil); return k == 200 })
	c.until("go on with the same session and data", 80*time.Second, has("/network/switch", `"unsaved":true`))
	c.until("receive again", 80*time.Second, has("/network/switch", `"port":"Gi0/12"`))
	c.plans()
	if k, d := c.ask("GET", "/operations/auditLog/verification", "viewer", nil, nil); k != 200 || !strings.Contains(string(d), `"intact":true`) {
		t.Fatal(k, string(d))
	}
	t.Logf("RSS at rest (amd64): core %d MB, collector %d MB, executor %d MB", c.rss("core"), c.rss("collector"), c.rss("executor"))
	if s := c.rss("core") + c.rss("collector") + c.rss("executor"); s > 250 {
		t.Errorf("the three add up to %d MB: the limit is 250", s)
	}
	for _, n := range []string{"collector", "core", "executor"} {
		c.stop(n)
	}
	if d, err := exec.Command(c.rpath("bin/core"), "-config", c.rpath("core.json"), "-verify").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, d)
	}
	all := c.log.String()
	filepath.WalkDir(c.rpath("data"), func(r string, d os.DirEntry, err error) error {
		if i, e := d.Info(); e == nil && i.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: permissions %v", r, i.Mode())
		}
		return err
	})
	for _, s := range []string{pin, keyName, eSecret, mqSecret, fakeagent.Auth, fakeagent.Priv, c.cookie["admin"]} {
		if strings.Contains(all, s) {
			t.Errorf("a secret came out in the logs")
		}
	}
	if strings.Contains(all, "panic") {
		t.Error(all)
	}
}

// progress: the action is seen with its steps on two screens and on the wall; the core restarts halfway, it is still seen, and it finishes only once.
func (c *home) progress(action func(string, map[string]any) (int, string)) {
	c.t.Helper()
	const oper = ".1.3.6.1.2.1.2.2.1.8.10112"
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if p, there := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); there {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = 2 // the link does not come back until the test says so
		}
		return false, nil
	})
	k, d := c.ask("POST", "/settings/walls", "admin", map[string]any{"name": "Cocina", "language": "en"}, map[string]string{"X-Pin": pin})
	var l struct{ Key string }
	if json.Unmarshal(d, &l); k != 201 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("POST", "/session/wall", "wall", map[string]string{"key": l.Key}, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	ctx, end := context.WithTimeout(ctx, 60*time.Second)
	defer end()
	hears := func(role string) func() string { // the «action» events it receives
		q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/events", nil)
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
				if s.Text() == "event: action" && s.Scan() {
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
	screens := []func() string{hears("admin"), hears("viewer"), hears("wall")}
	k, id := action(pin, map[string]any{"action": "bounce", "port": "Gi0/12"})
	if k != 202 {
		c.t.Fatal(k, id)
	}
	has := func(role, text string) func() bool {
		return func() bool {
			_, d := c.ask("GET", "/home", role, nil, nil)
			i := strings.Index(string(d), `"action":{`)
			return i >= 0 && strings.Contains(string(d)[i:], text)
		}
	}
	c.until("see it on the wall, joining halfway", 8*time.Second, has("wall", `"step":"waiting"`))
	c.until("and who sent it", time.Second, has("viewer", `"who":"admin"`))
	for _, p := range screens {
		c.until("every screen hears it start and change step", 8*time.Second, func() bool {
			return strings.Contains(p(), `"step":"waiting"`) && strings.Contains(p(), `"durationS":65`)
		})
	}
	if k, _ := action(pin, map[string]any{"action": "off", "port": "Gi0/9"}); k != 409 {
		c.t.Fatal("while it runs another one can't start", k)
	}
	c.stop("core")
	c.launch("core")
	c.until("it comes back", 15*time.Second, func() bool { k, _ := c.ask("GET", "/live", "", nil, nil); return k == 200 })
	c.until("the action is still seen after the restart", 15*time.Second, has("wall", `"step":"waiting_for_link"`))
	c.until("with who sent it", time.Second, has("admin", `"who":"admin"`))
	other := hears("viewer")
	c.ag.Set(oper, 1)
	c.until("it is heard finishing", 15*time.Second, func() bool { return strings.Contains(other(), `"phase":"done"`) })
	c.until("and it is no longer seen", 5*time.Second, func() bool {
		_, d := c.ask("GET", "/home", "wall", nil, nil)
		return strings.Contains(string(d), `"action":null`)
	})
	if n := strings.Count(other(), `"phase":"done"`); n != 1 {
		c.t.Fatal(n, other())
	}
	for _, p := range screens {
		for _, no := range []string{pin, `"value"`, `"since"`} {
			if strings.Contains(p(), no) {
				c.t.Errorf("%s came out", no)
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

// printer3D: the signed batch reaches the API and the live stream, and the light reaches the executor (which here does not have it configured: the real cloud is not touched).
func (c *home) printer3D(key string) {
	c.t.Helper()
	if k, d := c.ask("POST", "/devices", "admin", map[string]any{"name": "Impresora de ejemplo", "type": "printer3d"}, nil); k != 201 && k != 200 {
		c.t.Fatal(k, string(d))
	}
	k, err := signing.ReadKey(key)
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, end := context.WithTimeout(ctx, 20*time.Second)
	defer end()
	q, _ := http.NewRequestWithContext(ctx, "GET", c.url+"/api/v1/events", nil)
	q.Host = "tonatiuh.local"
	q.AddCookie(&http.Cookie{Name: "__Host-tonatiuh", Value: c.cookie["viewer"]})
	w, err := http.DefaultClient.Do(q)
	if err != nil || w.StatusCode != 200 {
		c.t.Fatal(w, err)
	}
	defer w.Body.Close()
	si := true
	j, _ := json.Marshal(reading.BambuData{Online: true, State: "printing", Light: &si, AMS: []reading.Tray{}, Errors: []string{}})
	if err := signing.NewClient(c.rpath("n.sock"), k).Request(ctx, "POST", "/batches", reading.Batch{Source: reading.Bambu, When: time.Now().UTC(), EveryS: 60, Data: j}, nil); err != nil {
		c.t.Fatal(err)
	}
	s := bufio.NewScanner(w.Body)
	s.Buffer(nil, 1<<20)
	seen := false
	for !seen && s.Scan() {
		if s.Text() == "event: bambu" {
			seen = s.Scan() && strings.Contains(s.Text()+"\n"+func() string { s.Scan(); return s.Text() }(), `"state":"printing"`)
		}
	}
	if !seen {
		c.t.Fatal("the event did not come out", s.Err())
	}
	if k, d := c.ask("GET", "/devices/bambu", "viewer", nil, nil); k != 200 || !strings.Contains(string(d), `"light":true`) {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("PUT", "/devices/bambu/light", "admin", map[string]bool{"on": false}, nil); k != 503 || !strings.Contains(string(d), "isn't configured in the executor") {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("GET", "/devices/bambu/cover", "viewer", nil, nil); k != 404 {
		c.t.Fatal(k, string(d))
	}
}

func (c *home) accounts() {
	b, err := db.Open(ctx, c.rpath("data/operations.db"), migrations.Operations, time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	defer b.Close()
	s, err := sessions.New(ctx, b, auditlog.New(b, c.rpath("anchor.json"), time.Now), time.Now)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, u := range []string{"admin", "viewer"} {
		p := keyName
		if _, err := s.Create(ctx, sessions.Data{User: u, Name: u, Role: u, Password: &p}, "test", "127.0.0.1"); err != nil {
			c.t.Fatal(err)
		}
	}
}

// scheduled: scheduled changes are created, seen and cancelled between the two real services; with the core running, the layout is not touched.
func (c *home) scheduled() {
	c.t.Helper()
	k, d := c.ask("POST", "/scheduledChanges", "admin", map[string]any{"action": "bounce", "port": "Gi0/12", "when": map[string]any{"type": "weekly", "hour": "04:00", "days": []string{"monday"}}, "confirmed": true}, map[string]string{"X-Pin": pin})
	if k == 503 && strings.Contains(string(d), "error.scheduled_change.clock") {
		c.t.Log("this machine's clock is not synchronized: scheduling is not tested")
	} else {
		var x struct{ Id string }
		if err := json.Unmarshal(d, &x); k != 201 || err != nil {
			c.t.Fatal(k, string(d))
		}
		if k, d := c.ask("DELETE", "/scheduledChanges/"+x.Id, "admin", nil, nil); k != 204 {
			c.t.Fatal(k, string(d))
		}
		if d, err := os.ReadFile(c.rpath("scheduledChanges.json")); err != nil || strings.TrimSpace(string(d)) != "[]" {
			c.t.Fatal(string(d), err)
		}
	}
	if k, d := c.ask("GET", "/scheduledChanges", "viewer", nil, nil); k != 200 {
		c.t.Fatal(k, string(d))
	}
	if d, err := exec.Command(c.rpath("bin/core"), "-config", c.rpath("core.json"), "-layout", "../importer/testdata/casa.yaml").CombinedOutput(); err == nil || !strings.Contains(string(d), "stop the core") {
		c.t.Fatalf("%v %s", err, d)
	}
}
