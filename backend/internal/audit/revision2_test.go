package audit

import (
	"strings"
	"testing"
)

// 7. Nada de «cumple» sin saberlo: no cumple, o no se sabe.
func TestFakeWithoutPasses(t *testing.T) {
	removes := func(q string) string { return strings.Replace(good, q+"\n", "", 1) }
	set := func(q, p string) string {
		if !strings.Contains(good, q+"\n") {
			t.Fatal(q)
		}
		return strings.Replace(good, q+"\n", p+"\n", 1)
	}
	more := func(p string) string { return set("ntp server 192.0.2.1", "ntp server 192.0.2.1\n"+p) }
	const not, doubt = "no cumple", "no se sabe"
	for i, c := range []struct{ id, cfg, want string }{
		{"S1", more("snmp-server host 192.0.2.5 version 2c secreta"), not},
		{"S1", more("snmp-server host 192.0.2.5 secreta"), not},
		{"S1", more("snmp-server host 192.0.2.5 traps version 1 secreta"), not},
		{"S2", more("snmp-server host 192.0.2.5 version 3 auth u"), not},
		{"S3", set("access-list 10 permit 192.0.2.61", "access-list 11 permit 192.0.2.61"), doubt},
		{"S4", more("snmp-server view W ifEntry included"), not},
		{"S4", more("snmp-server view W interfaces included"), not},
		{"S4", more("snmp-server view W ciscoMgmt included"), not},
		{"S4", more("snmp-server view W algoRaro included"), doubt},
		{"S4", more("snmp-server view W 1.3.6.1.2.1.2.2.1.7 included"), doubt},
		{"S4", more("snmp-server group X v3 priv write v1default access 10"), not},
		{"S4", more("snmp-server group X v3 priv write NOESTA access 10"), doubt},
		{"S6", set(" access-class 10 in", " access-class 10 out"), not},
		{"S6", set(" access-class 10 in", " access-class NOESTA in"), doubt},
		{"S8", more("radius-server key 7 secreta"), not},
		{"S8", more("radius server R\n key 7 secreta"), not},
		{"S8", more("tacacs-server host 192.0.2.5 key secreta"), not},
		{"S8", more("username otro nopassword"), not},
		{"S8", more("key chain K\n key 1\n  key-string 7 secreta"), not},
		{"S10", more("aaa authentication login default none"), not},
		{"S10", more("aaa authentication login default line"), not},
		{"S10", more("aaa authentication login default group radius none"), not},
		{"S10", removes("aaa authentication login default local"), doubt},
		{"S11", strings.Replace(good, "exec-timeout 10 0", "no exec-timeout", 1), not},
		{"S13", set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 1-4094"), not},
		{"S16", set(" spanning-tree portfast edge", " spanning-tree portfast disable"), not},
		{"S16", strings.Replace(set(" spanning-tree portfast edge", " spanning-tree portfast disable"), "ntp server", "spanning-tree portfast edge default\nntp server", 1), not},
		{"S17", more("spanning-tree portfast default"), not},
		{"S18", set(" spanning-tree portfast edge", " spanning-tree portfast edge\n spanning-tree bpduguard disable"), not},
		{"S18", strings.Replace(set(" spanning-tree portfast edge", " no shutdown"), "spanning-tree portfast edge bpduguard default", "spanning-tree portfast default", 1), not},
		{"S18", set(" spanning-tree portfast edge", " source template X"), doubt},
		{"S22", more("no logging on"), not},
		{"S22", set("logging host 192.0.2.61", "logging host 192.0.2.61 discriminator D"), doubt},
	} {
		x := review(t, c.cfg, ports)[c.id]
		has := "cumple"
		if len(x.Findings) > 0 {
			has = not
		} else if x.Reason != "" {
			has = doubt
		}
		if has != c.want {
			t.Errorf("%d %s: %s, se esperaba %s", i, c.id, has, c.want)
		}
	}
	// sin saber cuál es el servidor no se afirma que los mensajes le llegan
	l := strings.Split(good, "\n")
	for _, x := range Review(Data{Lines: l, Capped: l, Ports: ports, Protected: protected}) {
		if x.ID == "S22" && x.Reason == "" {
			t.Error("S22 sin el servidor")
		}
	}
	// de un puerto del que no se sabe nada no se afirma nada
	r := review(t, good, map[string]Port{})
	for _, id := range []string{"S16", "S17", "S19", "S20"} {
		if r[id].Reason == "" {
			t.Error(id, "sin foto del puerto")
		}
	}
}

// Lo que dice un aviso no es configuración.
func TestWarningNotIsConfiguration(t *testing.T) {
	cfg := strings.Replace(good, "line con 0\n", "banner motd ^C\nsnmp-server community x RO\nline vty 0 4\n transport input telnet\n^C\nline con 0\n", 1)
	for id, x := range review(t, cfg, ports) {
		if len(x.Findings) > 0 {
			t.Error(id, x.Findings)
		}
	}
	if x := review(t, strings.Replace(good, "line con 0\n", "banner motd #hola#\nsnmp-server community x RO\nline con 0\n", 1), ports)["S1"]; len(x.Findings) != 1 {
		t.Error("un aviso de un renglón se comió lo demás")
	}
}

func TestLimitOfFindings(t *testing.T) {
	var b strings.Builder
	for range 5000 {
		b.WriteString("snmp-server community x RO\nradius-server key 7 x\nline vty 0 4\n transport input telnet\n")
	}
	for id, x := range review(t, b.String(), ports) {
		if len(x.Findings) > maxFindings {
			t.Error(id, len(x.Findings))
		}
		for _, h := range x.Findings {
			if len(h.Lines) > maxLines {
				t.Error(id, len(h.Lines))
			}
		}
	}
}
