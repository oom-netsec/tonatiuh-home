package integracion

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

	"tonatiuh/backend/internal/firma"
	modcasa "tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/onvif/onviffalso"
	"tonatiuh/backend/internal/snmp/agentefalso"
	"tonatiuh/backend/internal/wsd"
)

const secretoCam = "secreto-camara-integracion"

// Contrato 1.13 (revisión del arquitecto): la contraseña de una cámara va a go2rtc dentro de la URL del flujo, y a ningún otro lado. Se
// busca en los registros de los tres servicios, en lo que contesta cada lectura, en la bitácora exportada y en las bases de datos.
func TestNingunaSalidaDiceLaContrasenaDeUnaCamara(t *testing.T) {
	c := &casa{t: t, d: t.TempDir(), procs: map[string]*exec.Cmd{}, galleta: map[string]string{}, ag: agente(t)}
	t.Cleanup(func() {
		for _, p := range c.procs {
			p.Process.Kill()
			p.Wait()
		}
	})
	c.compilar()
	var mu sync.Mutex
	puestas := map[string]string{} // go2rtc de mentira: lo que le ponen
	zocalo := c.ruta("g.sock")
	l, err := net.Listen("unix", zocalo)
	if err != nil {
		t.Fatal(err)
	}
	g := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "PUT" {
			puestas[r.URL.Query().Get("name")] = r.URL.Query().Get("src")
			return
		}
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	g.Listener = l
	g.Start()
	defer g.Close()
	puerto := libre(t, "tcp")
	c.url = "http://" + puerto
	llave := func(n string) string { return c.archivo(n, strings.Repeat(n, 12)) }
	kr, ke := llave("llave-r"), llave("llave-e")
	c.archivo("pin.env", "PIN_HASH="+hashPIN+hashDe(t)+"\n")
	c.config("nucleo.json", map[string]any{"escucha": puerto, "hosts": []string{"tonatiuh.local"}, "puertas": []string{}, "zona": "Etc/GMT+6", "datos": c.ruta("datos"), "syslog": c.ruta("syslog"), "oui": "", "ancla": c.ruta("ancla.json"),
		"avisos":  filepath.Dir(c.archivo("copias.json", `{"cuando":"2026-11-30T03:00:00+00:00","llaves":1}`)),
		"interno": c.ruta("n.sock"), "recolector": map[string]string{"socket": c.ruta("r.sock"), "llave": kr}, "ejecutor": map[string]string{"socket": c.ruta("e.sock"), "llave": ke}})
	c.config("ejecutor.json", map[string]any{"socket": c.ruta("e.sock"), "llave": ke, "secretos": c.archivo("rw.env", "SW_RW_USUARIO=prueba\nSW_RW_AUTH="+agentefalso.Auth+"\nSW_RW_PRIV="+agentefalso.Priv+"\n"), "pin": c.ruta("pin.env"),
		"protegidos": c.ruta("protegidos.json"), "diario": c.ruta("acciones.jsonl"), "switch": "127.0.0.1", "puerto": json.Number(fmt.Sprint(c.ag.Puerto)), "tftp": "127.0.0.1:0", "lan": []string{"127.0.0.0/8", "192.0.2.0/24"}, "vpn": []string{}})
	c.config("recolector.json", map[string]any{"socket": c.ruta("r.sock"), "llave": kr, "nucleo": c.ruta("n.sock"), "almacen": c.ruta("camaras"), "sombra": false, "modem": "127.0.0.1", "sondas": false, "internet": false,
		"secretos": c.archivo("ro.env", ""), "go2rtc": "unix:" + zocalo, "wsd": map[string]string{"carpeta": c.ruta("wsd")}})
	os.MkdirAll(c.ruta("wsd"), 0o700) // lo que dejaría «recolector -wsd» en la red de la Pi
	if err := wsd.Escribir(c.ruta("wsd"), wsd.Resultado{Preguntado: time.Now().UTC(), Camaras: []wsd.Camara{{IP: "192.0.2.31", Puerto: 80, Nombre: "Patio", Visto: time.Now().UTC()}}}); err != nil {
		t.Fatal(err)
	}
	if d, err := exec.Command(c.ruta("bin/nucleo"), "-config", c.ruta("nucleo.json"), "-importar", "../importador/testdata/inventario.yaml", "-casa", "../importador/testdata/casa.yaml", "-protegidos", c.ruta("protegidos.json")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, d)
	}
	c.cuentas()
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.lanzar(n)
	}
	c.hasta("que conteste", 15*time.Second, func() bool { k, _ := c.pedir("GET", "/viva", "", nil, nil); return k == 200 })
	if k, d := c.pedir("POST", "/sesion", "admin", map[string]string{"usuario": "admin", "contrasena": clave}, nil); k != 200 {
		t.Fatal(k, string(d))
	}
	// una cámara rtsp nueva, y la contraseña de las dos
	k, d := c.pedir("POST", "/equipos", "admin", map[string]any{"nombre": "Patio", "tipo": "camara", "interfaces": []any{map[string]any{"mac": "00:00:5e:00:53:31", "modoIp": "fija", "ipEsperada": "192.0.2.31"}},
		"flujos": []map[string]any{{"tipo": "rtsp", "canal": nil, "secreto": "falta", "ruta": "/stream1"}}}, nil)
	var e struct{ Id string }
	if json.Unmarshal(d, &e); k != 201 {
		t.Fatal(k, string(d))
	}
	k, d = c.pedir("GET", "/equipos?q=DVR", "admin", nil, nil)
	var l2 struct{ Datos []struct{ Id string } }
	if json.Unmarshal(d, &l2); k != 200 || len(l2.Datos) == 0 {
		t.Fatal(k, string(d))
	}
	for _, id := range []string{e.Id, l2.Datos[0].Id} {
		if k, d := c.pedir("PUT", "/equipos/"+id+"/secreto", "admin", map[string]string{"usuario": "admin", "contrasena": secretoCam}, nil); k != 204 {
			t.Fatal(k, string(d))
		}
	}
	c.hasta("que go2rtc reciba los dos flujos con su contraseña", 90*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, u := range puestas {
			if strings.Contains(u, secretoCam) {
				n++
			}
		}
		return n >= 2
	})
	// probar con la contraseña: lo que contesta no la trae
	k, d = c.pedir("POST", "/camaras/probar", "admin", map[string]any{"ip": "192.0.2.31", "tipo": "rtsp", "ruta": "/x", "puerto": 1, "usuario": "admin", "contrasena": secretoCam}, nil)
	salidas := map[string][]byte{"probar": d}
	if k != 200 {
		t.Fatal(k, string(d))
	}
	// un aparato hostil que repite la contraseña en lo que dice y en la URI, probado directo en el recolector (127.0.0.1 no es de la casa:
	// el núcleo no lo dejaría, y eso ya tiene su prueba)
	hostil := onviffalso.Nueva(t, &onviffalso.Camara{Usuario: "admin", Contrasena: secretoCam, Info: [4]string{secretoCam, secretoCam, secretoCam, secretoCam},
		Perfiles: []onviffalso.Perfil{{Token: secretoCam, Nombre: secretoCam, Codec: "H264", Ancho: 1, Alto: 1}},
		URI:      func(h, _ string) string { return "rtsp://" + h + ":554/" + secretoCam }})
	hp, _ := strconv.Atoi(strings.Split(hostil.Dir(), ":")[1])
	llaveR, err := firma.LeerLlave(kr)
	if err != nil {
		t.Fatal(err)
	}
	var r json.RawMessage
	if err := firma.NuevoCliente(c.ruta("r.sock"), llaveR).Pedir(ctx, "POST", "/camaras/probar", modcasa.Prueba{IP: "127.0.0.1", Tipo: "onvif", Puerto: hp, Usuario: "admin", Contrasena: secretoCam}, &r); err != nil {
		t.Fatal(err)
	}
	salidas["probar hostil"] = r
	if !strings.Contains(string(r), "‹oculto›") {
		t.Fatal("el hostil no contestó lo que se esperaba:", string(r))
	}
	for _, r := range []string{"/equipos", "/equipos/" + e.Id, "/equipos/" + l2.Datos[0].Id, "/equipos/" + e.Id + "/revisiones", "/camaras", "/ajustes/fuentes", "/ajustes/conectores",
		"/operacion/bitacora", "/operacion/bitacora/exportar", "/operacion/salud", "/operacion/incidentes", "/red/eventos", "/operacion/linea-tiempo", "/equipos/por-aprobar", "/camaras/descubiertas"} {
		k, d := c.pedir("GET", r, "admin", nil, nil)
		if k != 200 {
			t.Logf("%s: %d", r, k)
		}
		salidas[r] = d
	}
	_, salidas["descubrir"] = c.pedir("POST", "/camaras/descubrir", "admin", nil, nil) // recién preguntado: 429
	for _, n := range []string{"ejecutor", "nucleo", "recolector"} {
		c.parar(n)
	}
	salidas["registros"] = []byte(c.log.String())
	filepath.WalkDir(c.ruta("datos"), func(r string, x fs.DirEntry, err error) error {
		if err == nil && !x.IsDir() {
			d, _ := os.ReadFile(r)
			salidas[r] = d
		}
		return nil
	})
	for de, d := range salidas {
		if bytes.Contains(d, []byte(secretoCam)) {
			t.Errorf("la contraseña de la cámara salió en %s", de)
		}
	}
}
