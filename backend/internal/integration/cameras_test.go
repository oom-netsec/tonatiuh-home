package integration

import (
	"bytes"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"encoding/json"
	"fmt"

	modcasa "tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/onvif/fakeonvif"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp/fakeagent"
	"tonatiuh/backend/internal/wsd"
)

const camSecret = "secreto-camara-integracion"

// A camera's password goes to go2rtc inside the stream URL, and nowhere else. It is
// searched for in the three services' logs, in what each reading answers, in the exported audit log and in the databases.
func TestNoneOutSaysPasswordOfACamera(t *testing.T) {
	c := &home{t: t, d: t.TempDir(), procs: map[string]*exec.Cmd{}, cookie: map[string]string{}, ag: agent(t)}
	t.Cleanup(func() {
		for _, p := range c.procs {
			p.Process.Kill()
			p.Wait()
		}
	})
	c.compile()
	var mu sync.Mutex
	set := map[string]string{} // fake go2rtc: what it is given
	socket := c.rpath("g.sock")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	g := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "PUT" {
			set[r.URL.Query().Get("name")] = r.URL.Query().Get("src")
			return
		}
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	g.Listener = l
	g.Start()
	defer g.Close()
	port := free(t, "tcp")
	c.url = "http://" + port
	key := func(n string) string { return c.file(n, strings.Repeat(n, 12)) }
	kr, ke := key("llave-r"), key("llave-e")
	c.file("pin.env", "PIN_HASH="+hashPIN+hashOf(t)+"\n")
	c.config("core.json", map[string]any{"listen": port, "hosts": []string{"tonatiuh.local"}, "trustedProxies": []string{}, "timezone": "Asia/Kolkata", "data": c.rpath("data"), "syslog": c.rpath("syslog"), "oui": "", "anchor": c.rpath("anchor.json"),
		"notices":  filepath.Dir(c.file("archives.json", `{"when":"2026-11-30T03:00:00+00:00","llaves":1}`)),
		"internal": c.rpath("n.sock"), "collector": map[string]string{"socket": c.rpath("r.sock"), "key": kr}, "executor": map[string]string{"socket": c.rpath("e.sock"), "key": ke}})
	c.config("executor.json", map[string]any{"socket": c.rpath("e.sock"), "key": ke, "secrets": c.file("rw.env", "SW_RW_USER="+fakeagent.User+"\nSW_RW_AUTH="+fakeagent.Auth+"\nSW_RW_PRIV="+fakeagent.Priv+"\n"), "pin": c.rpath("pin.env"),
		"protected": c.rpath("protected.json"), "journal": c.rpath("actions.jsonl"), "switch": "127.0.0.1", "port": json.Number(fmt.Sprint(c.ag.Port)), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8", "192.0.2.0/24"}, "vpn": []string{}})
	c.config("collector.json", map[string]any{"socket": c.rpath("r.sock"), "key": kr, "core": c.rpath("n.sock"), "store": c.rpath("cameras"), "shadow": false, "modem": "127.0.0.1", "probes": false, "internet": false,
		"secrets": c.file("ro.env", ""), "go2rtc": "unix:" + socket, "wsd": map[string]string{"folder": c.rpath("wsd")}})
	os.MkdirAll(c.rpath("wsd"), 0o700) // what discovery leaves in the shared folder
	if err := wsd.Write(c.rpath("wsd"), wsd.Result{Asked: time.Now().UTC(), Cameras: []wsd.Camera{{IP: "192.0.2.31", Port: 80, Name: "Patio", Seen: time.Now().UTC()}}}); err != nil {
		t.Fatal(err)
	}
	if d, err := exec.Command(c.rpath("bin/core"), "-config", c.rpath("core.json"), "-import", "../importer/testdata/inventario.yaml", "-home", "../importer/testdata/casa.yaml", "-protected", c.rpath("protected.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.accounts()
	for _, n := range []string{"executor", "core", "collector"} {
		c.launch(n)
	}
	c.until("it answers", 15*time.Second, func() bool { k, _ := c.ask("GET", "/live", "", nil, nil); return k == 200 })
	if k, d := c.ask("POST", "/session", "admin", map[string]string{"user": "admin", "password": keyName}, nil); k != 200 {
		t.Fatal(k, string(d))
	}
	// a new rtsp camera, and the password of both
	k, d := c.ask("POST", "/devices", "admin", map[string]any{"name": "Patio", "type": "camera", "interfaces": []any{map[string]any{"mac": "00:00:5e:00:53:31", "ipMode": "fixed", "expectedIp": "192.0.2.31"}},
		"streams": []map[string]any{{"type": "rtsp", "channel": nil, "secret": "missing", "path": "/stream1"}}}, nil)
	var e struct{ Id string }
	if json.Unmarshal(d, &e); k != 201 {
		t.Fatal(k, string(d))
	}
	k, d = c.ask("GET", "/devices?q=DVR", "admin", nil, nil)
	var l2 struct{ Data []struct{ Id string } }
	if json.Unmarshal(d, &l2); k != 200 || len(l2.Data) == 0 {
		t.Fatal(k, string(d))
	}
	for _, id := range []string{e.Id, l2.Data[0].Id} {
		if k, d := c.ask("PUT", "/devices/"+id+"/secret", "admin", map[string]string{"user": "admin", "password": camSecret}, nil); k != 204 {
			t.Fatal(k, string(d))
		}
	}
	c.until("go2rtc receives both streams with their password", 90*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, u := range set {
			if strings.Contains(u, camSecret) {
				n++
			}
		}
		return n >= 2
	})
	// test with the password: what it answers does not carry it
	k, d = c.ask("POST", "/cameras/test", "admin", map[string]any{"ip": "192.0.2.31", "type": "rtsp", "path": "/x", "port": 1, "user": "admin", "password": camSecret}, nil)
	exits := map[string][]byte{"test": d}
	if k != 200 {
		t.Fatal(k, string(d))
	}
	// a hostile device that repeats the password in what it says and in the URI, tested directly on the collector (127.0.0.1 is not part of the home:
	// the core would not allow it, and that already has its test)
	hostile := fakeonvif.New(t, &fakeonvif.Camera{User: "admin", Password: camSecret, Info: [4]string{camSecret, camSecret, camSecret, camSecret},
		Profiles: []fakeonvif.Profile{{Token: camSecret, Name: camSecret, Codec: "H264", Width: 1, Height: 1}},
		URI:      func(h, _ string) string { return "rtsp://" + h + ":554/" + camSecret }})
	hp, _ := strconv.Atoi(strings.Split(hostile.Dir(), ":")[1])
	rKey, err := signing.ReadKey(kr)
	if err != nil {
		t.Fatal(err)
	}
	var r json.RawMessage
	if err := signing.NewClient(c.rpath("r.sock"), rKey).Request(ctx, "POST", "/cameras/test", modcasa.Test{IP: "127.0.0.1", Type: "onvif", Port: hp, User: "admin", Password: camSecret}, &r); err != nil {
		t.Fatal(err)
	}
	exits["test hostile"] = r
	if !strings.Contains(string(r), "‹hidden›") {
		t.Fatal("the hostile one did not answer what was expected:", string(r))
	}
	for _, r := range []string{"/devices", "/devices/" + e.Id, "/devices/" + l2.Data[0].Id, "/devices/" + e.Id + "/revisions", "/cameras", "/settings/sources", "/settings/connectors",
		"/operations/auditLog", "/operations/auditLog/export", "/operations/health", "/operations/incidents", "/network/events", "/operations/timeline", "/devices/pending", "/cameras/discovered"} {
		k, d := c.ask("GET", r, "admin", nil, nil)
		if k != 200 {
			t.Logf("%s: %d", r, k)
		}
		exits[r] = d
	}
	_, exits["discover"] = c.ask("POST", "/cameras/discover", "admin", nil, nil) // just asked: 429
	for _, n := range []string{"executor", "core", "collector"} {
		c.stop(n)
	}
	exits["logs"] = []byte(c.log.String())
	filepath.WalkDir(c.rpath("data"), func(r string, x fs.DirEntry, err error) error {
		if err == nil && !x.IsDir() {
			d, _ := os.ReadFile(r)
			exits[r] = d
		}
		return nil
	})
	for de, d := range exits {
		if bytes.Contains(d, []byte(camSecret)) {
			t.Errorf("the camera's password came out in %s", de)
		}
	}
}
