package audit

import (
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/texts/catalog"
)

// buena cumple todo lo que se puede cumplir.
const good = `version 15.2
service timestamps log datetime msec
hostname SW
enable secret 9 x
username jefe privilege 15 secret 9 x
aaa new-model
aaa authentication login default local
ip ssh version 2
no ip http server
spanning-tree portfast edge bpduguard default
interface GigabitEthernet0/1
 description modem
 switchport mode access
interface GigabitEthernet0/5
 description AP
 switchport trunk allowed vlan 1,10
 switchport trunk native vlan 99
 switchport mode trunk
interface GigabitEthernet0/9
 description PC
 switchport mode access
 spanning-tree portfast edge
interface GigabitEthernet0/16
 switchport mode access
 shutdown
logging trap informational
logging host 192.0.2.61
snmp-server group LEE v3 priv read V access 10
snmp-server group ESCRIBE v3 priv write W access 10
snmp-server view W ifAdminStatus included
snmp-server view W ifAdminStatus.10107 excluded
snmp-server view W vmMembershipEntry.2 included
snmp-server view W vmMembershipEntry.2.10108 excluded
snmp-server view W vmMembershipEntry.2.10107 excluded
snmp-server view W pethPsePortAdminEnable included
snmp-server view W pethPsePortAdminEnable.1.7 excluded
snmp-server view W ccCopyTable included
snmp-server tftp-server-list 20
access-list 10 permit 192.0.2.61
ntp server 192.0.2.1
archive
 log config
  logging enable
line con 0
 exec-timeout 10 0
 login local
line vty 0 4
 access-class 10 in
 exec-timeout 10 0
 login local
 transport input ssh
end
`

// protegidos de prueba (como los de protegidos.json): Gi0/7 no se apaga, ni su PoE, ni su VLAN; Gi0/8 solo no cambia de VLAN.
var protected = map[string]Protected{"Gi0/7": {IfIndex: 10107, N: 7, Blocks: []string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "vlan"}}, "Gi0/8": {IfIndex: 10108, N: 8, Blocks: []string{"vlan"}}}

var ports = map[string]Port{"Gi0/1": {Up: true, FromNetwork: true, Untouchable: true}, "Gi0/5": {Up: true, IsAP: true}, "Gi0/9": {Up: true, Final: true}, "Gi0/16": {DownS: 30 * 24 * 3600}}

func review(t *testing.T, cfg string, p map[string]Port) map[string]Result {
	t.Helper()
	l := strings.Split(strings.TrimSuffix(cfg, "\n"), "\n")
	cappedCount := make([]string, len(l))
	for i := range l {
		cappedCount[i] = "T" + l[i]
	}
	r := map[string]Result{}
	for _, x := range Review(Data{Lines: l, Capped: cappedCount, Ports: p, Pi: []string{"192.0.2.61"}, Protected: protected}) {
		r[x.ID] = x
		for _, h := range x.Findings {
			for _, and := range h.Lines {
				if !strings.HasPrefix(and.Text, "T") || cappedCount[and.N-1] != and.Text {
					t.Error(x.ID, "enseña sin tapar", and)
				}
			}
			if h.Command == nil || h.Missing != (len(h.Lines) == 0) || len(h.ID) > 64 {
				t.Errorf("%s: %+v", x.ID, h)
			}
		}
	}
	return r
}

func TestGood(t *testing.T) {
	r := review(t, good, ports)
	if len(r) != 24 {
		t.Fatal(len(r))
	}
	for id, x := range r {
		if len(x.Findings) > 0 || (x.Reason != "") != (id == "S24") {
			t.Errorf("%s: %+v %s", id, x.Findings, x.Reason)
		}
	}
	for _, x := range Rules {
		c := catalog.Read()
		if c[x.TitleKey].Text != x.Title || c[x.WhyKey].Text != x.Why || x.TitleKey != "auditoria."+strings.ToLower(x.ID)+".titulo" {
			t.Error(x.ID, "su texto no es el del catálogo")
		}
	}
}

func TestEveryRule(t *testing.T) {
	removes := func(q string) string { return strings.Replace(good, q+"\n", "", 1) }
	set := func(q, p string) string { return strings.Replace(good, q+"\n", p+"\n", 1) }
	for i, c := range []struct{ id, cfg, finding, timeline string }{
		{"S1", set("ntp server 192.0.2.1", "ntp server 192.0.2.1\nsnmp-server community secreta RO"), "S1", "community"},
		{"S2", set("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v3 auth read V access 10"), "S2.LEE", "group LEE"},
		{"S2", set("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v2c"), "S2.LEE", "group LEE"},
		{"S3", set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W"), "S3.ESCRIBE", "group ESCRIBE"},
		{"S4", removes("snmp-server view W ifAdminStatus.10107 excluded"), "S4.W", "ifAdminStatus included"},
		{"S4", removes("snmp-server view W vmMembershipEntry.2.10108 excluded"), "S4.W", "vmMembershipEntry.2 included"},
		{"S4", removes("snmp-server view W pethPsePortAdminEnable.1.7 excluded"), "S4.W", "pethPse"},
		{"S4", removes("snmp-server tftp-server-list 20"), "S4.W", "ccCopyTable"},
		{"S4", set("snmp-server view W ccCopyTable included", "snmp-server view W iso included"), "S4.W", "iso"},
		{"S5", set(" transport input ssh", " transport input telnet ssh"), "S5.line_vty_0_4", "telnet"},
		{"S5", set(" transport input ssh", " transport input all"), "S5.line_vty_0_4", "all"},
		{"S6", removes(" access-class 10 in"), "S6.line_vty_0_4", ""},
		{"S7", set("no ip http server", "ip http server"), "S7", "ip http server"},
		{"S8", set("enable secret 9 x", "enable password x"), "S8.enable", "enable password"},
		{"S8", set("username jefe privilege 15 secret 9 x", "username jefe privilege 15 password 7 x"), "S8.username_jefe", "username"},
		{"S8", set(" access-class 10 in", " access-class 10 in\n password 7 x"), "S8.line_vty_0_4", "password 7"},
		{"S9", set("enable secret 9 x", "enable secret 5 x"), "S9.enable", "secret 5"},
		{"S10", strings.Replace(removes("aaa new-model"), " login local", " login", 1), "S10.line_con_0", "login"},
		{"S11", strings.Replace(good, "exec-timeout 10 0", "exec-timeout 0 0", 1), "S11.line_con_0", "exec-timeout 0 0"},
		{"S12", set("ip ssh version 2", "ip ssh version 1"), "S12", "version 1"},
		{"S13", removes(" switchport trunk allowed vlan 1,10"), "S13.Gi0-5", "mode trunk"},
		{"S15", strings.Replace(good, "switchport mode access", "switchport mode dynamic auto", 1), "S15.Gi0-1", "dynamic"},
		{"S16", removes(" spanning-tree portfast edge"), "S16.Gi0-9", ""},
		{"S17", set(" description modem", " description modem\n spanning-tree portfast"), "S17.Gi0-1", "portfast"},
		{"S18", removes("spanning-tree portfast edge bpduguard default"), "S18.Gi0-9", ""},
		{"S19", removes(" shutdown"), "S19.Gi0-16", ""},
		{"S20", removes(" description PC"), "S20.Gi0-9", ""},
		{"S21", removes("ntp server 192.0.2.1"), "S21.ntp", ""},
		{"S21", removes("service timestamps log datetime msec"), "S21.service_timestamps", ""},
		{"S22", set("logging host 192.0.2.61", "logging host 192.0.2.99"), "S22.logging_host", "192.0.2.99"},
		{"S22", set("logging trap informational", "logging trap errors"), "S22.logging_trap", "errors"},
		{"S23", removes("  logging enable"), "S23", ""},
	} {
		x := review(t, c.cfg, ports)[c.id]
		if len(x.Findings) != 1 || x.Findings[0].ID != c.finding {
			t.Errorf("%d %s: %+v %s", i, c.id, x.Findings, x.Reason)
			continue
		}
		h := x.Findings[0]
		if (c.timeline == "") != h.Missing || c.timeline != "" && !strings.Contains(h.Lines[0].Text, c.timeline) {
			t.Errorf("%d %s: %+v", i, c.id, h)
		}
		for _, l := range h.Command {
			if strings.Contains(l, "secreta") {
				t.Error(c.id, "el comando trae el secreto")
			}
		}
	}
	if x := review(t, removes("spanning-tree portfast edge bpduguard default"), ports)["S18"].Findings[0]; x.Template != "pc" {
		t.Error(x)
	}
}

// Lo que IOS no escribe no es «no se cumple».
func TestNotKnows(t *testing.T) {
	removes := func(q string) string { return strings.Replace(good, q+"\n", "", 1) }
	for id, cfg := range map[string]string{"S5": removes(" transport input ssh"), "S7": removes("no ip http server"), "S10": strings.Replace(removes("aaa new-model"), " login local\n", "", 1), "S12": removes("ip ssh version 2"),
		"S14": removes(" switchport trunk native vlan 99"), "S15": strings.Replace(good, " switchport mode access\n", "", 1)} {
		if x := review(t, cfg, ports)[id]; x.Reason != Factory || len(x.Findings) > 0 {
			t.Errorf("%s: %+v", id, x)
		}
	}
	r := review(t, good, nil) // sin lectura del switch
	for _, id := range []string{"S16", "S17", "S19", "S20"} {
		if r[id].Reason != UnknownSees {
			t.Error(id, r[id])
		}
	}
}

func TestAccount(t *testing.T) {
	r := func(id, g, reason string, findings ...string) (x Result) {
		x.ID, x.Severity, x.Reason = id, g, reason
		for _, h := range findings {
			x.Findings = append(x.Findings, Finding{ID: h})
		}
		return x
	}
	l := []Result{r("S1", "alta", ""), r("S2", "media", "", "S2.a", "S2.b"), r("S3", "baja", ""), r("S4", "alta", Factory)}
	view := func(muted ...string) (int, int, int) {
		a, b, n := Account(l, func(h Finding) bool { return slices.Contains(muted, h.ID) })
		if n == nil {
			return a, b, -1
		}
		return a, b, *n
	}
	if a, b, n := view(); a != 3 || b != 2 || n != 73 { // 11 de 15
		t.Error(a, b, n)
	}
	if _, _, n := view("S2.a"); n != 73 { // queda otro sin silenciar
		t.Error(n)
	}
	if _, _, n := view("S2.a", "S2.b"); n != 100 {
		t.Error(n)
	}
	l = l[3:]
	if a, _, n := view(); a != 0 || n != -1 {
		t.Error(a, n)
	}
}

func TestUnusualConfiguration(t *testing.T) {
	for _, cfg := range []string{"", " suelto\n", "!\n!\n", "line vty 0 4", strings.Repeat("interface GigabitEthernet0/1\n x\n", 3), "snmp-server group\nsnmp-server view\nusername\nlogging\n"} {
		review(t, cfg, ports)
	}
}
