package auditoria

import (
	"strings"
	"testing"
)

// 7. Nada de «cumple» sin saberlo: no cumple, o no se sabe.
func TestSinFalsosCumple(t *testing.T) {
	quita := func(q string) string { return strings.Replace(buena, q+"\n", "", 1) }
	pon := func(q, p string) string {
		if !strings.Contains(buena, q+"\n") {
			t.Fatal(q)
		}
		return strings.Replace(buena, q+"\n", p+"\n", 1)
	}
	mas := func(p string) string { return pon("ntp server 192.0.2.1", "ntp server 192.0.2.1\n"+p) }
	const no, duda = "no cumple", "no se sabe"
	for i, c := range []struct{ id, cfg, quiero string }{
		{"S1", mas("snmp-server host 192.0.2.5 version 2c secreta"), no},
		{"S1", mas("snmp-server host 192.0.2.5 secreta"), no},
		{"S1", mas("snmp-server host 192.0.2.5 traps version 1 secreta"), no},
		{"S2", mas("snmp-server host 192.0.2.5 version 3 auth u"), no},
		{"S3", pon("access-list 10 permit 192.0.2.61", "access-list 11 permit 192.0.2.61"), duda},
		{"S4", mas("snmp-server view W ifEntry included"), no},
		{"S4", mas("snmp-server view W interfaces included"), no},
		{"S4", mas("snmp-server view W ciscoMgmt included"), no},
		{"S4", mas("snmp-server view W algoRaro included"), duda},
		{"S4", mas("snmp-server view W 1.3.6.1.2.1.2.2.1.7 included"), duda},
		{"S4", mas("snmp-server group X v3 priv write v1default access 10"), no},
		{"S4", mas("snmp-server group X v3 priv write NOESTA access 10"), duda},
		{"S6", pon(" access-class 10 in", " access-class 10 out"), no},
		{"S6", pon(" access-class 10 in", " access-class NOESTA in"), duda},
		{"S8", mas("radius-server key 7 secreta"), no},
		{"S8", mas("radius server R\n key 7 secreta"), no},
		{"S8", mas("tacacs-server host 192.0.2.5 key secreta"), no},
		{"S8", mas("username otro nopassword"), no},
		{"S8", mas("key chain K\n key 1\n  key-string 7 secreta"), no},
		{"S10", mas("aaa authentication login default none"), no},
		{"S10", mas("aaa authentication login default line"), no},
		{"S10", mas("aaa authentication login default group radius none"), no},
		{"S10", quita("aaa authentication login default local"), duda},
		{"S11", strings.Replace(buena, "exec-timeout 10 0", "no exec-timeout", 1), no},
		{"S13", pon(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 1-4094"), no},
		{"S16", pon(" spanning-tree portfast edge", " spanning-tree portfast disable"), no},
		{"S16", strings.Replace(pon(" spanning-tree portfast edge", " spanning-tree portfast disable"), "ntp server", "spanning-tree portfast edge default\nntp server", 1), no},
		{"S17", mas("spanning-tree portfast default"), no},
		{"S18", pon(" spanning-tree portfast edge", " spanning-tree portfast edge\n spanning-tree bpduguard disable"), no},
		{"S18", strings.Replace(pon(" spanning-tree portfast edge", " no shutdown"), "spanning-tree portfast edge bpduguard default", "spanning-tree portfast default", 1), no},
		{"S18", pon(" spanning-tree portfast edge", " source template X"), duda},
		{"S22", mas("no logging on"), no},
		{"S22", pon("logging host 192.0.2.61", "logging host 192.0.2.61 discriminator D"), duda},
	} {
		x := revisar(t, c.cfg, puertos)[c.id]
		tiene := "cumple"
		if len(x.Hallazgos) > 0 {
			tiene = no
		} else if x.Motivo != "" {
			tiene = duda
		}
		if tiene != c.quiero {
			t.Errorf("%d %s: %s, se esperaba %s", i, c.id, tiene, c.quiero)
		}
	}
	// sin saber cuál es el servidor no se afirma que los mensajes le llegan
	l := strings.Split(buena, "\n")
	for _, x := range Revisar(Datos{Renglones: l, Tapados: l, Puertos: puertos, Protegidos: protegidos}) {
		if x.ID == "S22" && x.Motivo == "" {
			t.Error("S22 sin el servidor")
		}
	}
	// de un puerto del que no se sabe nada no se afirma nada
	r := revisar(t, buena, map[string]Puerto{})
	for _, id := range []string{"S16", "S17", "S19", "S20"} {
		if r[id].Motivo == "" {
			t.Error(id, "sin foto del puerto")
		}
	}
}

// Lo que dice un aviso no es configuración.
func TestAvisoNoEsConfiguracion(t *testing.T) {
	cfg := strings.Replace(buena, "line con 0\n", "banner motd ^C\nsnmp-server community x RO\nline vty 0 4\n transport input telnet\n^C\nline con 0\n", 1)
	for id, x := range revisar(t, cfg, puertos) {
		if len(x.Hallazgos) > 0 {
			t.Error(id, x.Hallazgos)
		}
	}
	if x := revisar(t, strings.Replace(buena, "line con 0\n", "banner motd #hola#\nsnmp-server community x RO\nline con 0\n", 1), puertos)["S1"]; len(x.Hallazgos) != 1 {
		t.Error("un aviso de un renglón se comió lo demás")
	}
}

func TestTopeDeHallazgos(t *testing.T) {
	var b strings.Builder
	for range 5000 {
		b.WriteString("snmp-server community x RO\nradius-server key 7 x\nline vty 0 4\n transport input telnet\n")
	}
	for id, x := range revisar(t, b.String(), puertos) {
		if len(x.Hallazgos) > maxHallazgos {
			t.Error(id, len(x.Hallazgos))
		}
		for _, h := range x.Hallazgos {
			if len(h.Lineas) > maxLineas {
				t.Error(id, len(h.Lineas))
			}
		}
	}
}
