package auditoria

import (
	"strings"
	"testing"
)

// D6. Lo que una regla debe entender y no entiende es «no se sabe»; lo que abre, «no cumple». Nunca «cumple».
func TestEstricta(t *testing.T) {
	const no, duda, si = "no cumple", "no se sabe", "cumple"
	pon := func(q, p string) string {
		if !strings.Contains(buena, q+"\n") {
			t.Fatal(q)
		}
		return strings.Replace(buena, q+"\n", p+"\n", 1)
	}
	mas := func(p string) string { return pon("ntp server 192.0.2.1", "ntp server 192.0.2.1\n"+p) }
	acl := func(p string) string { return pon("access-list 10 permit 192.0.2.61", p) }
	for i, c := range []struct{ id, cfg, quiero string }{
		{"S1", mas("snmp-server host 192.0.2.5 vrf Mgmt version 2c secreta"), no},
		{"S1", mas("snmp-server host 192.0.2.5 informs version 2c secreta"), no},
		{"S1", mas("snmp-server host 192.0.2.5 vrf Mgmt version 3 priv u"), si},
		{"S1", mas("snmp-server community-map x"), duda},
		{"S1", mas("snmp-server user u G v2c"), no},
		{"S1", mas("snmp-server group G v2c"), no},
		{"S1", mas("snmp-server contact community de la casa"), si},
		{"S2", mas("snmp-server user u G v3 auth sha x"), no},
		{"S2", mas("snmp-server user u G v3 auth sha x priv aes 128 y"), si},
		{"S2", mas("snmp-server group G v3 raro"), duda},
		{"S2", mas("snmp-server host 192.0.2.5 vrf Mgmt version 3 noauth u"), no},
		{"S3", acl("access-list 10 permit any"), no},
		{"S3", acl("access-list 10 permit 0.0.0.0 255.255.255.255"), no},
		{"S3", acl("access-list 10 permit 192.0.2.0 0.0.0.255"), si},
		{"S3", acl("ip access-list standard 10\n 10 permit any"), no},
		{"S3", acl("ip access-list standard 10\n remark permit any\n 10 permit host 192.0.2.61\n deny any log"), si},
		{"S3", acl("ip access-list extended 10\n permit ip any any"), no},
		{"S3", acl("ip access-list extended 10\n permit tcp host 192.0.2.61 any eq 22"), duda},
		{"S3", pon("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W access ipv6 X 10"), duda},
		{"S3", pon("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W raro access 10"), duda},
		{"S3", pon("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv context access write W"), no},
		{"S4", mas("snmp-server view W ifAdminStatus.0 rarísimo"), duda},
		{"S6", acl("access-list 10 permit any"), no},
		{"S6", pon(" access-class 10 in", " access-class 10 in vrf-also"), si},
		{"S6", mas("interface Vlan1\n ipv6 enable"), duda},
		{"S6", mas("line vty 5 15\n transport input ssh"), no},
		{"S8", mas("ntp authentication-key 1 md5 secreta 7"), no},
		{"S8", mas("crypto isakmp key secreta address 192.0.2.5"), no},
		{"S8", mas("interface Vlan9\n ip ospf message-digest-key 1 md5 7 secreta"), no},
		{"S8", mas("interface Vlan9\n standby 1 authentication md5 key-string 7 secreta"), no},
		{"S8", mas("router bgp 1\n neighbor 192.0.2.5 password 7 secreta"), no},
		{"S8", mas("enable password level 5 7 secreta"), no},
		{"S8", mas("algo password raro"), duda},
		{"S8", mas("interface Vlan9\n description password 7 de broma"), si},
		{"S8", mas("service password-encryption\nip ssh pubkey-chain\n username x\n key-hash ssh-rsa 7 A"), si},
		{"S8", mas("username otro password 0 secreta"), no},
		{"S9", mas("enable secret level 5 5 x"), no},
		{"S9", mas("username otro secret 0 x"), duda},
		{"S10", mas("aaa authentication login default group radius local"), si},
		{"S10", pon("aaa authentication login default local", "aaa authentication login default local none"), no},
		{"S10", pon("aaa authentication login default local", "aaa authentication login default local enable"), duda},
		{"S10", pon("aaa authentication login default local", "aaa authentication login default raro"), duda},
		{"S10", strings.Replace(buena, "line con 0\n", "line con 0\n login authentication LIBRE\n", 1) + "aaa authentication login LIBRE none\n", no},
		{"S10", strings.Replace(buena, "line con 0\n", "line con 0\n autocommand show version\n", 1), duda},
		{"S11", strings.Replace(buena, "exec-timeout 10 0", "exec-timeout 35791 0", 1), duda},
		{"S11", strings.Replace(buena, "exec-timeout 10 0", "exec-timeout 0 30", 1), si},
		{"S13", pon(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 2-4094"), no},
		{"S13", pon(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan except 7"), no},
		{"S13", pon(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 1-2000\n switchport trunk allowed vlan add 2001-4094"), no},
		{"S13", pon(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan raro"), duda},
		{"S13", mas("interface Port-channel1\n switchport mode trunk"), no},
		{"S13", mas("interface GigabitEthernet0/7\n switchport mode dynamic desirable"), no},
		{"S22", mas("no logging trap"), no},
		{"S22", pon("logging trap informational", "logging trap raro"), duda},
		{"S22", pon("logging host 192.0.2.61", "logging host 192.0.2.61 vrf Mgmt"), duda},
		{"S22", pon("logging host 192.0.2.61", "logging host pi.casa"), duda},
		{"S22", mas("logging rate-limit 1"), duda},
		{"S22", mas("logging source-interface Vlan1\nlogging buffered 65536\nno logging console"), si},
		{"S22", mas("logging filter flash:x"), duda},
		{"S16", pon(" spanning-tree portfast edge", " spanning-tree portfast network"), no},
		{"S18", pon(" spanning-tree portfast edge", " spanning-tree portfast raro"), duda},
	} {
		x := revisar(t, c.cfg, puertos)[c.id]
		tiene := si
		if len(x.Hallazgos) > 0 {
			tiene = no
		} else if x.Motivo != "" {
			tiene = duda
		}
		if tiene != c.quiero {
			t.Errorf("%d %s: %s, se esperaba %s", i, c.id, tiene, c.quiero)
		}
	}
}

// D8. Cada hallazgo, su id, siempre el mismo, y que quepa.
func TestIDUnico(t *testing.T) {
	cfg := buena + "snmp-server group G v2c\nsnmp-server group G v3 auth\nline vty 5 15\nusername a/b nopassword\nusername a-b nopassword\nusername " + strings.Repeat("x", 80) + "1 nopassword\nusername " + strings.Repeat("x", 80) + "2 nopassword\nradius-server key 7 a\nradius-server host h key 7 b\n"
	ver := func() map[string]string {
		ids := map[string]string{}
		for _, x := range revisar(t, cfg, puertos) {
			for _, h := range x.Hallazgos {
				if _, hay := ids[h.ID]; hay || len(h.ID) > 64 {
					t.Error(h.ID)
				}
				ids[h.ID] = h.Huella
			}
		}
		return ids
	}
	a, b := ver(), ver()
	for k, v := range a {
		if b[k] != v {
			t.Error(k)
		}
	}
	if len(a) < 8 {
		t.Error(a)
	}
}

// D7. La huella lleva los renglones y el comando.
func TestHuellaLlevaElComando(t *testing.T) {
	de := func(cfg string) string { return revisar(t, cfg, puertos)["S4"].Hallazgos[0].Huella }
	quita := func(s string, q ...string) string {
		for _, x := range q {
			s = strings.Replace(s, x+"\n", "", 1)
		}
		return s
	}
	if de(quita(buena, "snmp-server view W vmMembershipEntry.2.10108 excluded")) == de(quita(buena, "snmp-server view W vmMembershipEntry.2.10108 excluded", "snmp-server view W vmMembershipEntry.2.10107 excluded")) {
		t.Error("falta más y la huella es la misma")
	}
}
