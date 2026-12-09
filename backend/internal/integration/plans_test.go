package integration

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"tonatiuh/backend/internal/snmp/fakeagent"
)

const archivesOid = ".1.3.6.1.4.1.9.9.96.1.1.1.1."

// copia hace de switch que manda su configuración por TFTP cuando se la piden. Con el candado del agente.
func (c *home) archive(v map[string]any, e fakeagent.Write) {
	row, there := strings.CutPrefix(e.OID, archivesOid+"14.")
	if !there || e.Value != 4 {
		return
	}
	name, _ := v[archivesOid+"6."+row].(string)
	cfg := fmt.Sprintf("version 15.2\nhostname SW\ninterface GigabitEthernet0/10\n description %v\n!\nend\n", v[".1.3.6.1.2.1.31.1.1.1.18.10110"])
	go c.send(name, cfg)
}

func (c *home) send(name, cfg string) {
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(5 * time.Second))
	a, _ := net.ResolveUDPAddr("udp4", c.tftp)
	u.WriteToUDP(append([]byte{0, 2}, name+"\x00octet\x00"...), a) // WRQ
	buf := make([]byte, 600)
	if _, de, err := u.ReadFromUDP(buf); err == nil { // ACK 0; cabe en un bloque
		u.WriteToUDP(append([]byte{0, 3, 0, 1}, cfg...), de)
		u.ReadFromUDP(buf)
	}
}

// conTFTP: el ejecutor vuelve con su puerto de copias, como con la capa tftp puesta.
func (c *home) withTFTP() {
	c.t.Helper()
	c.tftp = free(c.t, "udp4")
	d, err := os.ReadFile(c.rpath("ejecutor.json"))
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
	c.stop("ejecutor")
	c.launch("ejecutor")
}

// planes: un plan de punta a punta, y el ejecutor muerto a la mitad de otro: al volver regresa lo que alcanzó a hacer.
func (c *home) plans() {
	c.t.Helper()
	const alias, poe, oper = ".1.3.6.1.2.1.31.1.1.1.18.10110", ".1.3.6.1.2.1.105.1.1.1.3.1.10", ".1.3.6.1.2.1.2.2.1.8.10110"
	c.withTFTP()
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		c.archive(v, e)
		if e.OID == poe { // al quitarle la energía se cae; al regresarla, vuelve
			v[oper] = e.Value
		}
		return false, nil
	})
	dryRun := func() (fingerprint string) { // la foto tarda hasta un minuto en ver lo último que se escribió
		c.until("que la foto vea el puerto como está", 90*time.Second, func() bool {
			k, d := c.ask("GET", "/red/switch/puertos/Gi0%2F10/simulacro?plantilla=pc&descripcion=PC&leer=true", "admin", nil, nil)
			var m struct {
				Fingerprint string
				Cuts        bool
			}
			if json.Unmarshal(d, &m); k != 200 || m.Fingerprint == "" { // el ejecutor acaba de volver
				return false
			}
			fingerprint = m.Fingerprint
			return m.Cuts && strings.Contains(string(d), `"antes":"description puerto ejemplo"`)
		})
		return fingerprint
	}
	apply := func(p string) (int, string) {
		k, d := c.ask("POST", "/red/switch/puertos/Gi0%2F10/plan", "admin", map[string]any{"plantilla": "pc", "descripcion": "PC", "huella": dryRun(), "confirmado": true}, map[string]string{"X-Pin": p})
		var e struct{ Id string }
		json.Unmarshal(d, &e)
		return k, e.Id
	}
	how := func(id, text string) func() bool {
		return func() bool {
			k, d := c.ask("GET", "/red/planes/"+id, "lector", nil, nil)
			return k == 200 && strings.Contains(string(d), text)
		}
	}
	if k, _ := apply("000000"); k != 401 {
		c.t.Fatal(k)
	}
	k, id := apply(pin)
	if k != 202 {
		c.t.Fatal(k, c.log.String())
	}
	c.until("que espere el enlace", 15*time.Second, how(id, `"paso":"esperando_enlace"`))
	if c.ag.Value(alias) != "PC" || c.ag.Value(poe) != 2 {
		c.t.Fatal(c.ag.Writes())
	}
	p := c.procs["ejecutor"] // se muere sin avisar
	p.Process.Kill()
	p.Wait()
	before := len(c.ag.Writes())
	c.launch("ejecutor")
	c.until("que diga que hay que revisar", 30*time.Second, how(id, `"fase":"revisar"`))
	c.until("que diga por qué", time.Second, how(id, "se cortó a la mitad"))
	if l := c.ag.Writes(); len(l) != before {
		c.t.Fatal("escribió al arrancar", l[before:])
	}
	if k, d := c.ask("POST", "/red/planes/"+id+"/regresar", "admin", map[string]any{}, map[string]string{"X-Pin": pin}); k != 428 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("POST", "/red/planes/"+id+"/regresar", "admin", map[string]any{"confirmado": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.until("que se regrese", 30*time.Second, how(id, `"fase":"deshecha"`))
	if c.ag.Value(alias) != "puerto ejemplo" || c.ag.Value(poe) != 1 {
		c.t.Fatal(c.ag.Writes())
	}
	// ahora sin nada que se caiga: queda, se deshace y todo cuenta
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) { c.archive(v, e); return false, nil })
	if k, id = apply(pin); k != 202 {
		c.t.Fatal(k, c.log.String())
	}
	c.until("que quede", 40*time.Second, how(id, `"fase":"hecha"`))
	if k, d := c.ask("POST", "/red/planes/"+id+"/deshacer", "admin", map[string]any{"confirmado": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.until("que se deshaga", 40*time.Second, how(id, `"fase":"deshecha"`))
	if c.ag.Value(alias) != "puerto ejemplo" || c.ag.Value(poe) != 1 {
		c.t.Fatal(c.ag.Writes())
	}
	if k, d := c.ask("GET", "/operacion/linea-tiempo?tipo=plan", "lector", nil, nil); k != 200 || strings.Count(string(d), `"tipo":"plan","textos"`)+strings.Count(string(d), `Para PC en Gi0/10`) < 3 {
		c.t.Error(k, string(d))
	}
	if k, d := c.ask("POST", "/respaldos/switch", "admin", nil, nil); k != 200 {
		c.t.Error(k, string(d))
	}
	if k, d := c.ask("GET", "/operacion/auditoria", "lector", nil, nil); k != 200 || !strings.Contains(string(d), `"total":24`) {
		c.t.Error(k, string(d))
	}
	for _, e := range c.ag.Writes() {
		if strings.HasPrefix(e.OID, archivesOid+"4.") && e.Value != 1 { // 1: hacia afuera, por la red
			c.t.Error("un plan guardó o cargó configuración", e)
		}
	}
}
