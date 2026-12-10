package audit

import (
	"strings"
	"testing"
)

// D6. What a rule must understand and does not is «unknown»; what opens something, «fails». Never «passes».
func TestStrict(t *testing.T) {
	const no, doubt, si = "fails", "unknown", "passes"
	set := func(q, p string) string {
		if !strings.Contains(good, q+"\n") {
			t.Fatal(q)
		}
		return strings.Replace(good, q+"\n", p+"\n", 1)
	}
	more := func(p string) string { return set("ntp server 192.0.2.1", "ntp server 192.0.2.1\n"+p) }
	acl := func(p string) string { return set("access-list 10 permit 192.0.2.61", p) }
	for i, c := range []struct{ id, cfg, want string }{
		{id: "S1", cfg: more("snmp-server host 192.0.2.5 vrf Mgmt version 2c secreta"), want: no},
		{id: "S1", cfg: more("snmp-server host 192.0.2.5 informs version 2c secreta"), want: no},
		{id: "S1", cfg: more("snmp-server host 192.0.2.5 vrf Mgmt version 3 priv u"), want: si},
		{id: "S1", cfg: more("snmp-server community-map x"), want: doubt},
		{id: "S1", cfg: more("snmp-server user u G v2c"), want: no},
		{id: "S1", cfg: more("snmp-server group G v2c"), want: no},
		{id: "S1", cfg: more("snmp-server contact community de la casa"), want: si},
		{id: "S2", cfg: more("snmp-server user u G v3 auth sha x"), want: no},
		{id: "S2", cfg: more("snmp-server user u G v3 auth sha x priv aes 128 y"), want: si},
		{id: "S2", cfg: more("snmp-server group G v3 raro"), want: doubt},
		{id: "S2", cfg: more("snmp-server host 192.0.2.5 vrf Mgmt version 3 noauth u"), want: no},
		{id: "S3", cfg: acl("access-list 10 permit any"), want: no},
		{id: "S3", cfg: acl("access-list 10 permit 0.0.0.0 255.255.255.255"), want: no},
		{id: "S3", cfg: acl("access-list 10 permit 192.0.2.0 0.0.0.255"), want: si},
		{id: "S3", cfg: acl("ip access-list standard 10\n 10 permit any"), want: no},
		{id: "S3", cfg: acl("ip access-list standard 10\n remark permit any\n 10 permit host 192.0.2.61\n deny any log"), want: si},
		{id: "S3", cfg: acl("ip access-list extended 10\n permit ip any any"), want: no},
		{id: "S3", cfg: acl("ip access-list extended 10\n permit tcp host 192.0.2.61 any eq 22"), want: doubt},
		{id: "S3", cfg: set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W access ipv6 X 10"), want: doubt},
		{id: "S3", cfg: set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W raro access 10"), want: doubt},
		{id: "S3", cfg: set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv context access write W"), want: no},
		{id: "S4", cfg: more("snmp-server view W ifAdminStatus.0 rarísimo"), want: doubt},
		{id: "S6", cfg: acl("access-list 10 permit any"), want: no},
		{id: "S6", cfg: set(" access-class 10 in", " access-class 10 in vrf-also"), want: si},
		{id: "S6", cfg: more("interface Vlan1\n ipv6 enable"), want: doubt},
		{id: "S6", cfg: more("line vty 5 15\n transport input ssh"), want: no},
		{id: "S8", cfg: more("ntp authentication-key 1 md5 secreta 7"), want: no},
		{id: "S8", cfg: more("crypto isakmp key secreta address 192.0.2.5"), want: no},
		{id: "S8", cfg: more("interface Vlan9\n ip ospf message-digest-key 1 md5 7 secreta"), want: no},
		{id: "S8", cfg: more("interface Vlan9\n standby 1 authentication md5 key-string 7 secreta"), want: no},
		{id: "S8", cfg: more("router bgp 1\n neighbor 192.0.2.5 password 7 secreta"), want: no},
		{id: "S8", cfg: more("enable password level 5 7 secreta"), want: no},
		{id: "S8", cfg: more("algo password raro"), want: doubt},
		{id: "S8", cfg: more("interface Vlan9\n description password 7 de broma"), want: si},
		{id: "S8", cfg: more("service password-encryption\nip ssh pubkey-chain\n username x\n key-hash ssh-rsa 7 A"), want: si},
		{id: "S8", cfg: more("username otro password 0 secreta"), want: no},
		{id: "S9", cfg: more("enable secret level 5 5 x"), want: no},
		{id: "S9", cfg: more("username otro secret 0 x"), want: doubt},
		{id: "S10", cfg: more("aaa authentication login default group radius local"), want: si},
		{id: "S10", cfg: set("aaa authentication login default local", "aaa authentication login default local none"), want: no},
		{id: "S10", cfg: set("aaa authentication login default local", "aaa authentication login default local enable"), want: doubt},
		{id: "S10", cfg: set("aaa authentication login default local", "aaa authentication login default raro"), want: doubt},
		{id: "S10", cfg: strings.Replace(good, "line con 0\n", "line con 0\n login authentication LIBRE\n", 1) + "aaa authentication login LIBRE none\n", want: no},
		{id: "S10", cfg: strings.Replace(good, "line con 0\n", "line con 0\n autocommand show version\n", 1), want: doubt},
		{id: "S11", cfg: strings.Replace(good, "exec-timeout 10 0", "exec-timeout 35791 0", 1), want: doubt},
		{id: "S11", cfg: strings.Replace(good, "exec-timeout 10 0", "exec-timeout 0 30", 1), want: si},
		{id: "S13", cfg: set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 2-4094"), want: no},
		{id: "S13", cfg: set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan except 7"), want: no},
		{id: "S13", cfg: set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan 1-2000\n switchport trunk allowed vlan add 2001-4094"), want: no},
		{id: "S13", cfg: set(" switchport trunk allowed vlan 1,10", " switchport trunk allowed vlan raro"), want: doubt},
		{id: "S13", cfg: more("interface Port-channel1\n switchport mode trunk"), want: no},
		{id: "S13", cfg: more("interface GigabitEthernet0/7\n switchport mode dynamic desirable"), want: no},
		{id: "S22", cfg: more("no logging trap"), want: no},
		{id: "S22", cfg: set("logging trap informational", "logging trap raro"), want: doubt},
		{id: "S22", cfg: set("logging host 192.0.2.61", "logging host 192.0.2.61 vrf Mgmt"), want: doubt},
		{id: "S22", cfg: set("logging host 192.0.2.61", "logging host pi.casa"), want: doubt},
		{id: "S22", cfg: more("logging rate-limit 1"), want: doubt},
		{id: "S22", cfg: more("logging source-interface Vlan1\nlogging buffered 65536\nno logging console"), want: si},
		{id: "S22", cfg: more("logging filter flash:x"), want: doubt},
		{id: "S16", cfg: set(" spanning-tree portfast edge", " spanning-tree portfast network"), want: no},
		{id: "S18", cfg: set(" spanning-tree portfast edge", " spanning-tree portfast raro"), want: doubt},
	} {
		x := review(t, c.cfg, ports)[c.id]
		has := si
		if len(x.Findings) > 0 {
			has = no
		} else if x.Reason != "" {
			has = doubt
		}
		if has != c.want {
			t.Errorf("%d %s: %s, expected %s", i, c.id, has, c.want)
		}
	}
}

// D8. Each finding has its id, always the same, and it fits.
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

// D7. The fingerprint carries the lines and the command.
func TestFingerprintCarriesCommand(t *testing.T) {
	de := func(cfg string) string { return review(t, cfg, ports)["S4"].Findings[0].Fingerprint }
	removes := func(s string, q ...string) string {
		for _, x := range q {
			s = strings.Replace(s, x+"\n", "", 1)
		}
		return s
	}
	if de(removes(good, "snmp-server view W vmMembershipEntry.2.10108 excluded")) == de(removes(good, "snmp-server view W vmMembershipEntry.2.10108 excluded", "snmp-server view W vmMembershipEntry.2.10107 excluded")) {
		t.Error("more is missing and the fingerprint is the same")
	}
}
