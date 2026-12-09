package audit

import (
	"strings"
	"testing"
)

// D6. Lo que una regla debe entender y no entiende es «no se sabe»; lo que abre, «no cumple». Nunca «cumple».
func TestStrict(t *testing.T) {
	const not, doubt, yes = "no cumple", "no se sabe", "cumple"
	set := func(q, p string) string {
		if !strings.Contains(good, q+"\n") {
			t.Fatal(q)
		}
		return strings.Replace(good, q+"\n", p+"\n", 1)
	}
	more := func(p string) string { return set("ntp server 192.0.2.1", "ntp server 192.0.2.1\n"+p) }
	acl := func(p string) string { return set("access-list 10 permit 192.0.2.61", p) }
	for i, c := range []struct{ id, cfg, want string }{
		{"S1", more("snmp-server host 192.0.2.5 vrf Mgmt version 2c secreta"), not},
		{"S1", more("snmp-server host 192.0.2.5 informs version 2c secreta"), not},
		{"S1", more("snmp-server host 192.0.2.5 vrf Mgmt version 3 priv u"), yes},
		{"S1", more("snmp-server community-map x"), doubt},
		{"S1", more("snmp-server user u G v2c"), not},
		{"S1", more("snmp-server group G v2c"), not},
		{"S1", more("snmp-server contact community de la casa"), yes},
		{"S2", more("snmp-server user u G v3 auth sha x"), not},
		{"S2", more("snmp-server user u G v3 auth sha x priv aes 128 y"), yes},
		{"S2", more("snmp-server group G v3 raro"), doubt},
		{"S2", more("snmp-server host 192.0.2.5 vrf Mgmt version 3 noauth u"), not},
		{"S3", acl("access-list 10 permit any"), not},
		{"S3", acl("access-list 10 permit 0.0.0.0 255.255.255.255"), not},
		{"S3", acl("access-list 10 permit 192.0.2.0 0.0.0.255"), yes},
		{"S3", acl("ip access-list standard 10\n 10 permit any"), not},
		{"S3", acl("ip access-list standard 10\n remark permit any\n 10 permit host 192.0.2.61\n deny any log"), yes},
		{"S3", acl("ip access-list extended 10\n permit ip any any"), not},
		{"S3", acl("ip access-list extended 10\n permit tcp host 192.0.2.61 any eq 22"), doubt},
		{"S3", set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W access ipv6 X 10"), doubt},
		{"S3", set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W raro access 10"), doubt},
		{"S3", set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv context access write W"), not},
		{"S4", more("snmp-server view W ifAdminStatus.0 rarísimo"), doubt},
		{"S6", acl("access-list 10 permit any"), not},
		{"S6", set(" access-class 10 in", " access-class 10 in vrf-also"), yes},
		{"S6", more("interface Vlan1\n ipv6 enable"), doubt},
		{"S6", more("line vty 5 15\n transport input ssh"), not},
		{"S8", more("ntp authentication-key 1 md5 secreta 7"), not},
		{"S8", more("crypto isakmp key secreta address 192.0.2.5"), not},
		{"S8", more("interface Vlan9\n ip ospf message-digest-key 1 md5 7 secreta"), not},
		{"S8", more("interface Vlan9\n standby 1 authentication md5 key-string 7 secreta"), not},
		{"S8", more("router bgp 1\n neighbor 192.0.2.5 password 7 secreta"), not},
		{"S8", more("enable password level 5 7 secreta"), not},
		{"S8", more("algo password raro"), doubt},
		{"S8", more("interface Vlan9\n description password 7 de broma"), yes},
		{"S8", more("service password-encryption\nip ssh pubkey-chain\n username x\n key-hash ssh-rsa 7 A"), yes},
		{"S8", more("username otro password 0 secreta"), not},
		{"S9", more("enable secret level 5 5 x"), not},
		{"S9", more("username otro secret 0 x"), doubt},
		{"S10", more("aaa authentication login default group radius local"), yes},
		{"S10", set("aaa authentication login default local", "aaa authentication login default local none"), not},
		{"S10", set("aaa authentication login default local", "aaa authentication login default local enable"), doubt},
		{"S10", set("aaa authentication login default local", "aaa authentication login default raro"), doubt},
		{"S10", strings.Replace(good, "line con 0\n", "line con 0\n login authentication LIBRE\n", 1) + "aaa authentication login LIBRE none\n", not},
		{"S10", strings.Replace(good, "line con 0\n", "line con 0\n autocommand show version\n", 1), doubt},
		{"S11", strings.Replace(good, "exec-timeout 10 0", "exec-timeout 35791 0", 1), doubt},
		{"S11", strings.Replace(good, "exec-timeout 10 0", "exec-timeout 0 30", 1), yes},
		{"S13", set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 2-4094"), not},
		{"S13", set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan except 7"), not},
		{"S13", set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 1-2000\n switchport trunk allowed vlan add 2001-4094"), not},
		{"S13", set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan raro"), doubt},
		{"S13", more("interface Port-channel1\n switchport mode trunk"), not},
		{"S13", more("interface GigabitEthernet0/7\n switchport mode dynamic desirable"), not},
		{"S22", more("no logging trap"), not},
		{"S22", set("logging trap informational", "logging trap raro"), doubt},
		{"S22", set("logging host 192.0.2.61", "logging host 192.0.2.61 vrf Mgmt"), doubt},
		{"S22", set("logging host 192.0.2.61", "logging host pi.casa"), doubt},
		{"S22", more("logging rate-limit 1"), doubt},
		{"S22", more("logging source-interface Vlan1\nlogging buffered 65536\nno logging console"), yes},
		{"S22", more("logging filter flash:x"), doubt},
		{"S16", set(" spanning-tree portfast edge", " spanning-tree portfast network"), not},
		{"S18", set(" spanning-tree portfast edge", " spanning-tree portfast raro"), doubt},
	} {
		x := review(t, c.cfg, ports)[c.id]
		has := yes
		if len(x.Findings) > 0 {
			has = not
		} else if x.Reason != "" {
			has = doubt
		}
		if has != c.want {
			t.Errorf("%d %s: %s, se esperaba %s", i, c.id, has, c.want)
		}
	}
}

// D8. Cada hallazgo, su id, siempre el mismo, y que quepa.
func TestUniqueId(t *testing.T) {
	cfg := good + "snmp-server group G v2c\nsnmp-server group G v3 auth\nline vty 5 15\nusername a/b nopassword\nusername a-b nopassword\nusername " + strings.Repeat("x", 80) + "1 nopassword\nusername " + strings.Repeat("x", 80) + "2 nopassword\nradius-server key 7 a\nradius-server host h key 7 b\n"
	view := func() map[string]string {
		ids := map[string]string{}
		for _, x := range review(t, cfg, ports) {
			for _, h := range x.Findings {
				if _, there := ids[h.ID]; there || len(h.ID) > 64 {
					t.Error(h.ID)
				}
				ids[h.ID] = h.Fingerprint
			}
		}
		return ids
	}
	a, b := view(), view()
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
func TestFingerprintCarriesCommand(t *testing.T) {
	de := func(cfg string) string { return review(t, cfg, ports)["S4"].Findings[0].Fingerprint }
	removes := func(s string, q ...string) string {
		for _, x := range q {
			s = strings.Replace(s, x+"\n", "", 1)
		}
		return s
	}
	if de(removes(good, "snmp-server view W vmMembershipEntry.2.10108 excluded")) == de(removes(good, "snmp-server view W vmMembershipEntry.2.10108 excluded", "snmp-server view W vmMembershipEntry.2.10107 excluded")) {
		t.Error("falta más y la huella es la misma")
	}
}
