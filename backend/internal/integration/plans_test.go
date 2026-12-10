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

// archive acts as a switch that sends its configuration over TFTP when asked. With the agent's lock.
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
	if _, de, err := u.ReadFromUDP(buf); err == nil { // ACK 0; it fits in one block
		u.WriteToUDP(append([]byte{0, 3, 0, 1}, cfg...), de)
		u.ReadFromUDP(buf)
	}
}

// withTFTP: the executor comes back with its archives port, as with the tftp layer set.
func (c *home) withTFTP() {
	c.t.Helper()
	c.tftp = free(c.t, "udp4")
	d, err := os.ReadFile(c.rpath("executor.json"))
	if err != nil {
		c.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(d, &m); err != nil {
		c.t.Fatal(err)
	}
	m["tftp"], m["ownIp"] = c.tftp, "127.0.0.1"
	c.config("executor.json", m)
	c.t.Setenv("TFTP_PUBLISHED", "yes")
	c.stop("executor")
	c.launch("executor")
}

// plans: a plan end to end, and the executor killed halfway through another: when it comes back it reverts what it got to do.
func (c *home) plans() {
	c.t.Helper()
	const alias, poe, oper = ".1.3.6.1.2.1.31.1.1.1.18.10110", ".1.3.6.1.2.1.105.1.1.1.3.1.10", ".1.3.6.1.2.1.2.2.1.8.10110"
	c.withTFTP()
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		c.archive(v, e)
		if e.OID == poe { // removing its power takes it down; restoring it, brings it back
			v[oper] = e.Value
		}
		return false, nil
	})
	dryRun := func() (fingerprint string) { // the snapshot takes up to a minute to see the last thing written
		c.until("the snapshot sees the port as it is", 90*time.Second, func() bool {
			k, d := c.ask("GET", "/network/switch/ports/Gi0%2F10/dryRun?template=pc&description=PC&read=true", "admin", nil, nil)
			var m struct {
				Fingerprint string
				Cuts        bool
			}
			if json.Unmarshal(d, &m); k != 200 || m.Fingerprint == "" { // the executor has just come back
				return false
			}
			fingerprint = m.Fingerprint
			return m.Cuts && strings.Contains(string(d), `"before":"description puerto ejemplo"`)
		})
		return fingerprint
	}
	apply := func(p string) (int, string) {
		k, d := c.ask("POST", "/network/switch/ports/Gi0%2F10/plan", "admin", map[string]any{"template": "pc", "description": "PC", "fingerprint": dryRun(), "confirmed": true}, map[string]string{"X-Pin": p})
		var e struct{ Id string }
		json.Unmarshal(d, &e)
		return k, e.Id
	}
	how := func(id, text string) func() bool {
		return func() bool {
			k, d := c.ask("GET", "/network/plans/"+id, "viewer", nil, nil)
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
	c.until("it waits for the link", 15*time.Second, how(id, `"step":"waiting_for_link"`))
	if c.ag.Value(alias) != "PC" || c.ag.Value(poe) != 2 {
		c.t.Fatal(c.ag.Writes())
	}
	p := c.procs["executor"] // it dies without warning
	p.Process.Kill()
	p.Wait()
	before := len(c.ag.Writes())
	c.launch("executor")
	c.until("it says it needs review", 30*time.Second, how(id, `"phase":"review"`))
	c.until("it says why", time.Second, how(id, "cut off halfway"))
	if l := c.ag.Writes(); len(l) != before {
		c.t.Fatal("it wrote on start", l[before:])
	}
	if k, d := c.ask("POST", "/network/plans/"+id+"/revert", "admin", map[string]any{}, map[string]string{"X-Pin": pin}); k != 428 {
		c.t.Fatal(k, string(d))
	}
	if k, d := c.ask("POST", "/network/plans/"+id+"/revert", "admin", map[string]any{"confirmed": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.until("it is reverted", 30*time.Second, how(id, `"phase":"undone"`))
	if c.ag.Value(alias) != "puerto ejemplo" || c.ag.Value(poe) != 1 {
		c.t.Fatal(c.ag.Writes())
	}
	// now with nothing that goes down: it stays, it is undone and everything counts
	c.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) { c.archive(v, e); return false, nil })
	if k, id = apply(pin); k != 202 {
		c.t.Fatal(k, c.log.String())
	}
	c.until("it stays", 40*time.Second, how(id, `"phase":"done"`))
	if k, d := c.ask("POST", "/network/plans/"+id+"/undo", "admin", map[string]any{"confirmed": true}, map[string]string{"X-Pin": pin}); k != 202 {
		c.t.Fatal(k, string(d))
	}
	c.until("it is undone", 40*time.Second, how(id, `"phase":"undone"`))
	if c.ag.Value(alias) != "puerto ejemplo" || c.ag.Value(poe) != 1 {
		c.t.Fatal(c.ag.Writes())
	}
	if k, d := c.ask("GET", "/operations/timeline?type=plan", "viewer", nil, nil); k != 200 || strings.Count(string(d), `"type":"plan","texts"`)+strings.Count(string(d), `Para PC en Gi0/10`) < 3 {
		c.t.Error(k, string(d))
	}
	if k, d := c.ask("POST", "/backups/switch", "admin", nil, nil); k != 200 {
		c.t.Error(k, string(d))
	}
	if k, d := c.ask("GET", "/operations/audit", "viewer", nil, nil); k != 200 || !strings.Contains(string(d), `"total":24`) {
		c.t.Error(k, string(d))
	}
	for _, e := range c.ag.Writes() {
		if strings.HasPrefix(e.OID, archivesOid+"4.") && e.Value != 1 { // 1: outward, over the network
			c.t.Error("a plan saved or loaded configuration", e)
		}
	}
}
