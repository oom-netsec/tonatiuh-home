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

// La contraseña de una cámara va a go2rtc dentro de la URL del flujo, y a ningún otro lado. Se
// busca en los registros de los tres servicios, en lo que contesta cada lectura, en la bitácora exportada y en las bases de datos.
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
	set := map[string]string{} // go2rtc de mentira: lo que le ponen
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
	c.config("nucleo.json", map[string]any{"escucha": port, "hosts": []string{"tonatiuh.local"}, "puertas": []string{}, "zona": "Etc/GMT+6", "datos": c.rpath("datos"), "syslog": c.rpath("syslog"), "oui": "", "ancla": c.rpath("ancla.json"),
		"avisos":  filepath.Dir(c.file("copias.json", `{"cuando":"2026-11-30T03:00:00+00:00","llaves":1}`)),
		"interno": c.rpath("n.sock"), "recolector": map[string]string{"socket": c.rpath("r.sock"), "llave": kr}, "ejecutor": map[string]string{"socket": c.rpath("e.sock"), "llave": ke}})
	c.config("ejecutor.json", map[string]any{"socket": c.rpath("e.sock"), "llave": ke, "secretos": c.file("rw.env", "SW_RW_USUARIO=prueba\nSW_RW_AUTH="+fakeagent.Auth+"\nSW_RW_PRIV="+fakeagent.Priv+"\n"), "pin": c.rpath("pin.env"),
		"protegidos": c.rpath("protegidos.json"), "diario": c.rpath("acciones.jsonl"), "switch": "127.0.0.1", "puerto": json.Number(fmt.Sprint(c.ag.Port)), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8", "192.0.2.0/24"}, "vpn": []string{}})
	c.config("recolector.json", map[string]any{"socket": c.rpath("r.sock"), "llave": kr, "nucleo": c.rpath("n.sock"), "almacen": c.rpath("camaras"), "sombra": false, "modem": "127.0.0.1", "sondas": false, "internet": false,
		"secretos": c.file("ro.env", ""), "go2rtc": "unix:" + socket, "wsd": map[string]string{"carpeta": c.rpath("wsd")}})
	os.MkdirAll(c.rpath("wsd"), 0o700) // lo que deja el descubridor en la carpeta compartida
	if err := wsd.Write(c.rpath("wsd"), wsd.Result{Asked: time.Now().UTC(), Cameras: []wsd.Camera{{IP: "192.0.2.31", Port: 80, Name: "Patio", Seen: time.Now().UTC()}}}); err != nil {
		t.Fatal(err)
	}
	if d, err := exec.Command(c.rpath("bin/nucleo"), "-config", c.rpath("nucleo.json"), "-importar", "../importador/testdata/inventario.yaml", "-casa", "../importador/testdata/casa.yaml", "-protegidos", c.rpath("protegidos.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.accounts()
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.launch(n)
	}
	c.until("que conteste", 15*time.Second, func() bool { k, _ := c.ask("GET", "/viva", "", nil, nil); return k == 200 })
	if k, d := c.ask("POST", "/sesion", "admin", map[string]string{"usuario": "admin", "contrasena": keyName}, nil); k != 200 {
		t.Fatal(k, string(d))
	}
	// una cámara rtsp nueva, y la contraseña de las dos
	k, d := c.ask("POST", "/equipos", "admin", map[string]any{"nombre": "Patio", "tipo": "camara", "interfaces": []any{map[string]any{"mac": "00:00:5e:00:53:31", "modoIp": "fija", "ipEsperada": "192.0.2.31"}},
		"flujos": []map[string]any{{"tipo": "rtsp", "canal": nil, "secreto": "falta", "ruta": "/stream1"}}}, nil)
	var e struct{ Id string }
	if json.Unmarshal(d, &e); k != 201 {
		t.Fatal(k, string(d))
	}
	k, d = c.ask("GET", "/equipos?q=DVR", "admin", nil, nil)
	var l2 struct{ Data []struct{ Id string } }
	if json.Unmarshal(d, &l2); k != 200 || len(l2.Data) == 0 {
		t.Fatal(k, string(d))
	}
	for _, id := range []string{e.Id, l2.Data[0].Id} {
		if k, d := c.ask("PUT", "/equipos/"+id+"/secreto", "admin", map[string]string{"usuario": "admin", "contrasena": camSecret}, nil); k != 204 {
			t.Fatal(k, string(d))
		}
	}
	c.until("que go2rtc reciba los dos flujos con su contraseña", 90*time.Second, func() bool {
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
	// probar con la contraseña: lo que contesta no la trae
	k, d = c.ask("POST", "/camaras/probar", "admin", map[string]any{"ip": "192.0.2.31", "tipo": "rtsp", "ruta": "/x", "puerto": 1, "usuario": "admin", "contrasena": camSecret}, nil)
	exits := map[string][]byte{"probar": d}
	if k != 200 {
		t.Fatal(k, string(d))
	}
	// un aparato hostil que repite la contraseña en lo que dice y en la URI, probado directo en el recolector (127.0.0.1 no es de la casa:
	// el núcleo no lo dejaría, y eso ya tiene su prueba)
	hostile := fakeonvif.New(t, &fakeonvif.Camera{User: "admin", Password: camSecret, Info: [4]string{camSecret, camSecret, camSecret, camSecret},
		Profiles: []fakeonvif.Profile{{Token: camSecret, Name: camSecret, Codec: "H264", Width: 1, Height: 1}},
		URI:      func(h, _ string) string { return "rtsp://" + h + ":554/" + camSecret }})
	hp, _ := strconv.Atoi(strings.Split(hostile.Dir(), ":")[1])
	rKey, err := signing.ReadKey(kr)
	if err != nil {
		t.Fatal(err)
	}
	var r json.RawMessage
	if err := signing.NewClient(c.rpath("r.sock"), rKey).Request(ctx, "POST", "/camaras/probar", modcasa.Test{IP: "127.0.0.1", Type: "onvif", Port: hp, User: "admin", Password: camSecret}, &r); err != nil {
		t.Fatal(err)
	}
	exits["probar hostil"] = r
	if !strings.Contains(string(r), "‹oculto›") {
		t.Fatal("el hostil no contestó lo que se esperaba:", string(r))
	}
	for _, r := range []string{"/equipos", "/equipos/" + e.Id, "/equipos/" + l2.Data[0].Id, "/equipos/" + e.Id + "/revisiones", "/camaras", "/ajustes/fuentes", "/ajustes/conectores",
		"/operacion/bitacora", "/operacion/bitacora/exportar", "/operacion/salud", "/operacion/incidentes", "/red/eventos", "/operacion/linea-tiempo", "/equipos/por-aprobar", "/camaras/descubiertas"} {
		k, d := c.ask("GET", r, "admin", nil, nil)
		if k != 200 {
			t.Logf("%s: %d", r, k)
		}
		exits[r] = d
	}
	_, exits["descubrir"] = c.ask("POST", "/camaras/descubrir", "admin", nil, nil) // recién preguntado: 429
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.stop(n)
	}
	exits["registros"] = []byte(c.log.String())
	filepath.WalkDir(c.rpath("datos"), func(r string, x fs.DirEntry, err error) error {
		if err == nil && !x.IsDir() {
			d, _ := os.ReadFile(r)
			exits[r] = d
		}
		return nil
	})
	for de, d := range exits {
		if bytes.Contains(d, []byte(camSecret)) {
			t.Errorf("la contraseña de la cámara salió en %s", de)
		}
	}
}
