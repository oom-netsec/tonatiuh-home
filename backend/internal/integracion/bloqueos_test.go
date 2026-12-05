package integracion

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/ordenes"
)

// bloqueos en el Wi-Fi entre los servicios de verdad: apagado, puesto, muerto a la mitad y quitado.
func (c *casa) bloqueos(mac, punto string) {
	c.t.Helper()
	ver := func() (x struct {
		Estado     string
		Bloqueados *[]struct{ Mac, Quien string }
		EnCurso    *struct{ Id string }
	}) {
		c.t.Helper()
		k, d := c.pedir("GET", "/red/wifi/bloqueos", "lector", nil, nil)
		if err := json.Unmarshal(d, &x); k != 200 || err != nil {
			c.t.Fatal(k, string(d))
		}
		return x
	}
	if x := ver(); x.Estado != "no_configurado" || x.Bloqueados != nil {
		c.t.Fatalf("%+v", x)
	}
	e, err := ewcfalso.Nuevo()
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(e.Cerrar)
	sec := filepath.Dir(c.ruta("rw.env")) // junto a los secretos, como lo deja operar.sh ewc
	e.Secretos(c.t, sec, `[{"mac":"00:00:5e:00:53:01","porque":"este servidor (eth0)"}]`)
	privada, err := os.ReadFile(filepath.Join(sec, "ewc_ed25519"))
	if err != nil {
		c.t.Fatal(err)
	}
	var m map[string]any
	j, err := os.ReadFile(c.ruta("ejecutor.json"))
	if err != nil || json.Unmarshal(j, &m) != nil {
		c.t.Fatal(err)
	}
	m["ewc"] = map[string]string{"direccion": e.Dir}
	c.config("ejecutor.json", m)
	c.parar("ejecutor")
	c.lanzar("ejecutor")
	c.hasta("que el ejecutor lo vea", 15*time.Second, func() bool {
		k, d := c.pedir("GET", "/red/wifi/bloqueos", "lector", nil, nil)
		return k == 200 && strings.Contains(string(d), `"listo"`)
	})
	pide := func(accion string) string {
		c.t.Helper()
		cuerpo := map[string]any{"accion": accion, "mac": mac, "nombre": nil, "motivo": "prueba", "confirmado": true}
		for range 2 { // si tiene nombre, la primera lo dice
			k, d := c.pedir("POST", "/red/wifi/bloqueos", "admin", cuerpo, map[string]string{"X-Pin": pin})
			var r struct {
				Id      string
				Detalle struct{ Actual *string }
			}
			_ = json.Unmarshal(d, &r)
			if k == 409 && r.Detalle.Actual != nil {
				cuerpo["nombre"] = *r.Detalle.Actual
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
	acaba := func(id, fase string) {
		c.t.Helper()
		c.hasta(fase, 30*time.Second, func() bool {
			_, d := c.pedir("GET", "/red/wifi/bloqueos/cambios/"+id, "lector", nil, nil)
			return strings.Contains(string(d), `"fase":"`+fase+`"`)
		})
	}
	id := pide("bloquear")
	acaba(id, "hecha")
	if f, hay := e.Lista()[punto]; !hay || f.Descripcion != ordenes.Marca(id) {
		c.t.Fatal(e.Lista())
	}
	if x := ver(); x.Bloqueados == nil || len(*x.Bloqueados) != 1 || (*x.Bloqueados)[0].Quien != "admin" {
		c.t.Fatalf("%+v", x)
	}
	if k, _ := c.pedir("GET", "/red/wifi/bloqueos", "", nil, nil); k != 401 {
		c.t.Error(k)
	}
	// el ejecutor se muere con la orden dada y sin saber cómo quedó: al volver no la repite y queda por revisar
	e.Con(func(e *ewcfalso.Controlador) { e.Calla = "no wireless" })
	n := len(e.Ordenes())
	id = pide("desbloquear")
	c.hasta("que la mande", 15*time.Second, func() bool { return len(e.Ordenes()) > n })
	p := c.procs["ejecutor"]
	p.Process.Kill()
	p.Wait()
	e.Con(func(e *ewcfalso.Controlador) { e.Calla = "" })
	c.lanzar("ejecutor")
	acaba(id, "revisar")
	if o := e.Ordenes(); len(o) != n+1 {
		c.t.Error("la repitió", o)
	}
	c.hasta("leer de nuevo", 15*time.Second, func() bool { x := ver(); return x.Bloqueados != nil && len(*x.Bloqueados) == 0 })
	if _, d := c.pedir("GET", "/operacion/linea-tiempo", "lector", nil, nil); !strings.Contains(string(d), "linea.bloqueo.bloquear") {
		c.t.Error("no está en la línea de tiempo")
	}
	if strings.Contains(c.log.String(), strings.Split(string(privada), "\n")[2]) {
		c.t.Error("salió la llave en los logs")
	}
}
