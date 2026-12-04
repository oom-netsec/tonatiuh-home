package integracion

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"tonatiuh/backend/internal/snmp/agentefalso"
)

const oidCopias = ".1.3.6.1.4.1.9.9.96.1.1.1.1."

// copia hace de switch que manda su configuración por TFTP cuando se la piden. Con el candado del agente.
func (c *casa) copia(v map[string]any, e agentefalso.Escritura) {
	fila, hay := strings.CutPrefix(e.OID, oidCopias+"14.")
	if !hay || e.Valor != 4 {
		return
	}
	nombre, _ := v[oidCopias+"6."+fila].(string)
	cfg := fmt.Sprintf("version 15.2\nhostname SW\ninterface GigabitEthernet0/10\n description %v\n!\nend\n", v[".1.3.6.1.2.1.31.1.1.1.18.10110"])
	go c.mandar(nombre, cfg)
}

func (c *casa) mandar(nombre, cfg string) {
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(5 * time.Second))
	a, _ := net.ResolveUDPAddr("udp4", c.tftp)
	u.WriteToUDP(append([]byte{0, 2}, nombre+"\x00octet\x00"...), a) // WRQ
	buf := make([]byte, 600)
	if _, de, err := u.ReadFromUDP(buf); err == nil { // ACK 0; cabe en un bloque
		u.WriteToUDP(append([]byte{0, 3, 0, 1}, cfg...), de)
		u.ReadFromUDP(buf)
	}
}

// conTFTP: el ejecutor vuelve con su puerto de copias, como con la capa tftp puesta.
func (c *casa) conTFTP() {
	c.t.Helper()
	c.tftp = libre(c.t, "udp4")
	d, err := os.ReadFile(c.ruta("ejecutor.json"))
	if err != nil {
		c.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(d, &m); err != nil {
		c.t.Fatal(err)
	}
	m["tftp"], m["ipPropia"] = c.tftp, "127.0.0.1"
	c.config("ejecutor.json", m)
	c.t.Setenv("TFTP_PUBLICADO", "si")
	c.parar("ejecutor")
	c.lanzar("ejecutor")
}

// planes: un plan de punta a punta, y el ejecutor muerto a la mitad de otro: al volver regresa lo que alcanzó a hacer.
func (c *casa) planes() {
	c.t.Helper()
	const alias, poe, oper = ".1.3.6.1.2.1.31.1.1.1.18.10110", ".1.3.6.1.2.1.105.1.1.1.3.1.10", ".1.3.6.1.2.1.2.2.1.8.10110"
	c.conTFTP()
	c.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		c.copia(v, e)
		if e.OID == poe { // al quitarle la energía se cae; al regresarla, vuelve
			v[oper] = e.Valor
		}
		return false, nil
	})
	simulacro := func() (huella string) { // la foto tarda hasta un minuto en ver lo último que se escribió
		c.hasta("que la foto vea el puerto como está", 90*time.Second, func() bool {
			k, d := c.pedir("GET", "/red/switch/puertos/Gi0%2F10/simulacro?plantilla=pc&descripcion=PC&leer=true", "admin", nil, nil)
			var m struct {
				Huella string
				Corta  bool
			}
			if json.Unmarshal(d, &m); k != 200 || m.Huella == "" { // el ejecutor acaba de volver
				return false
			}
			huella = m.Huella
			return m.Corta && strings.Contains(string(d), `"antes":"description puerto ejemplo"`)
		})
		return huella
	}
	aplicar := func(p string) (int, string) {
		k, d := c.pedir("POST", "/red/switch/puertos/Gi0%2F10/plan", "admin", map[string]any{"plantilla": "pc", "descripcion": "PC", "huella": simulacro(), "confirmado": true}, map[string]string{"X-Pin": p})
		var e struct{ Id string }
		json.Unmarshal(d, &e)
		return k, e.Id
	}
	como := func(id, texto string) func() bool {
		return func() bool {
			k, d := c.pedir("GET", "/red/planes/"+id, "lector", nil, nil)
			return k == 200 && strings.Contains(string(d), texto)
		}
	}
	if k, _ := aplicar("000000"); k != 401 {
		c.t.Fatal(k)
	}
	k, id := aplicar(pin)
	if k != 202 {
		c.t.Fatal(k, c.log.String())
	}
	c.hasta("que espere el enlace", 15*time.Second, como(id, `"paso":"esperando_enlace"`))
	if c.ag.Valor(alias) != "PC" || c.ag.Valor(poe) != 2 {
		c.t.Fatal(c.ag.Escrituras())
	}
	p := c.procs["ejecutor"] // se muere sin avisar
	p.Process.Kill()
	p.Wait()
	antes := len(c.ag.Escrituras())
	c.lanzar("ejecutor")
	c.hasta("que diga que hay que revisar", 30*time.Second, como(id, `"fase":"revisar"`))
	c.hasta("que diga por qué", time.Second, como(id, "se cortó a la mitad"))
	if l := c.ag.Escrituras(); len(l) != antes {
		c.t.Fatal("escribió al arrancar", l[antes:])
	}
	if k, d := c.pedir("POST", "/red/planes/"+id+"/regresar", "admin", map[string]any{}, map[string]string{"X-Pin": pin}); k != 428 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.pedir("POST", "/red/planes/"+id+"/regresar", "admin", map[string]any{"confirmado": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.hasta("que se regrese", 30*time.Second, como(id, `"fase":"deshecha"`))
	if c.ag.Valor(alias) != "puerto ejemplo" || c.ag.Valor(poe) != 1 {
		c.t.Fatal(c.ag.Escrituras())
	}
	// ahora sin nada que se caiga: queda, se deshace y todo cuenta
	c.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) { c.copia(v, e); return false, nil })
	if k, id = aplicar(pin); k != 202 {
		c.t.Fatal(k, c.log.String())
	}
	c.hasta("que quede", 40*time.Second, como(id, `"fase":"hecha"`))
	if k, d := c.pedir("POST", "/red/planes/"+id+"/deshacer", "admin", map[string]any{"confirmado": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.hasta("que se deshaga", 40*time.Second, como(id, `"fase":"deshecha"`))
	if c.ag.Valor(alias) != "puerto ejemplo" || c.ag.Valor(poe) != 1 {
		c.t.Fatal(c.ag.Escrituras())
	}
	if k, d := c.pedir("GET", "/operacion/linea-tiempo?tipo=plan", "lector", nil, nil); k != 200 || strings.Count(string(d), `"tipo":"plan","textos"`)+strings.Count(string(d), `Para PC en Gi0/10`) < 3 {
		c.t.Error(k, string(d))
	}
	if k, d := c.pedir("POST", "/respaldos/switch", "admin", nil, nil); k != 200 {
		c.t.Error(k, string(d))
	}
	if k, d := c.pedir("GET", "/operacion/auditoria", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"total":24`) {
		c.t.Error(k, string(d))
	}
	for _, e := range c.ag.Escrituras() {
		if strings.HasPrefix(e.OID, oidCopias+"4.") && e.Valor != 1 { // 1: hacia afuera, por la red
			c.t.Error("un plan guardó o cargó configuración", e)
		}
	}
}
