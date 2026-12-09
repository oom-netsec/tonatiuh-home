package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/orders"
)

// bloqueos en el Wi-Fi entre los servicios de verdad: apagado, puesto, muerto a la mitad y quitado.
func (c *home) blocks(mac, point string) {
	c.t.Helper()
	view := func() (x struct {
		State      string
		Blocked    *[]struct{ Mac, Who string }
		InProgress *struct{ Id string }
	}) {
		c.t.Helper()
		k, d := c.ask("GET", "/red/wifi/bloqueos", "lector", nil, nil)
		if err := json.Unmarshal(d, &x); k != 200 || err != nil {
			c.t.Fatal(k, string(d))
		}
		return x
	}
	if x := view(); x.State != "no_configurado" || x.Blocked != nil {
		c.t.Fatalf("%+v", x)
	}
	e, err := fakeewc.New()
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(e.Close)
	sec := filepath.Dir(c.rpath("rw.env")) // junto a los secretos, como lo deja operar.sh ewc
	e.Secrets(c.t, sec, `[{"mac":"00:00:5e:00:53:01","porque":"este servidor (eth0)"}]`)
	private, err := os.ReadFile(filepath.Join(sec, "ewc_ed25519"))
	if err != nil {
		c.t.Fatal(err)
	}
	var m map[string]any
	j, err := os.ReadFile(c.rpath("ejecutor.json"))
	if err != nil || json.Unmarshal(j, &m) != nil {
		c.t.Fatal(err)
	}
	m["ewc"] = map[string]string{"direccion": e.Dir}
	c.config("ejecutor.json", m)
	c.stop("ejecutor")
	c.launch("ejecutor")
	c.until("que el ejecutor lo vea", 15*time.Second, func() bool {
		k, d := c.ask("GET", "/red/wifi/bloqueos", "lector", nil, nil)
		return k == 200 && strings.Contains(string(d), `"listo"`)
	})
	asks := func(action string) string {
		c.t.Helper()
		body := map[string]any{"accion": action, "mac": mac, "nombre": nil, "motivo": "prueba", "confirmado": true}
		for range 2 { // si tiene nombre, la primera lo dice
			k, d := c.ask("POST", "/red/wifi/bloqueos", "admin", body, map[string]string{"X-Pin": pin})
			var r struct {
				Id     string
				Detail struct{ Current *string }
			}
			_ = json.Unmarshal(d, &r)
			if k == 409 && r.Detail.Current != nil {
				body["nombre"] = *r.Detail.Current
				continue
			}
			if k != 202 {
				c.t.Fatal(k, string(d))
			}
			return r.Id
		}
		c.t.Fatal("no lo aceptó")
		return ""
	}
	ends := func(id, phase string) {
		c.t.Helper()
		c.until(phase, 30*time.Second, func() bool {
			_, d := c.ask("GET", "/red/wifi/bloqueos/cambios/"+id, "lector", nil, nil)
			return strings.Contains(string(d), `"fase":"`+phase+`"`)
		})
	}
	id := asks("bloquear")
	ends(id, "hecha")
	if f, there := e.List()[point]; !there || f.Description != orders.Brand(id) {
		c.t.Fatal(e.List())
	}
	if x := view(); x.Blocked == nil || len(*x.Blocked) != 1 || (*x.Blocked)[0].Who != "admin" {
		c.t.Fatalf("%+v", x)
	}
	if k, _ := c.ask("GET", "/red/wifi/bloqueos", "", nil, nil); k != 401 {
		c.t.Error(k)
	}
	// el ejecutor se muere con la orden dada y sin saber cómo quedó: al volver no la repite y queda por revisar
	e.With(func(e *fakeewc.Controller) { e.Silences = "no wireless" })
	n := len(e.Orders())
	id = asks("desbloquear")
	c.until("que la mande", 15*time.Second, func() bool { return len(e.Orders()) > n })
	p := c.procs["ejecutor"]
	p.Process.Kill()
	p.Wait()
	e.With(func(e *fakeewc.Controller) { e.Silences = "" })
	c.launch("ejecutor")
	ends(id, "revisar")
	if or := e.Orders(); len(or) != n+1 {
		c.t.Error("la repitió", or)
	}
	c.until("leer de nuevo", 15*time.Second, func() bool { x := view(); return x.Blocked != nil && len(*x.Blocked) == 0 })
	if _, d := c.ask("GET", "/operacion/linea-tiempo", "lector", nil, nil); !strings.Contains(string(d), "linea.bloqueo.bloquear") {
		c.t.Error("no está en la línea de tiempo")
	}
	if strings.Contains(c.log.String(), strings.Split(string(private), "\n")[2]) {
		c.t.Error("salió la llave en los logs")
	}
}
