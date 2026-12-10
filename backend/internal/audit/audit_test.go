package audit

import (
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/texts/catalog"
)

// good passes everything that can be passed.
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

// protected ports for tests (like those of protected.json): Gi0/7 is not shut down, nor its PoE, nor its VLAN; Gi0/8 only does not change VLAN.
var protected = map[string]Protected{"Gi0/7": {IfIndex: 10107, N: 7, Blocks: []string{"off", "bounce", "poe_off", "poe_restart", "vlan"}}, "Gi0/8": {IfIndex: 10108, N: 8, Blocks: []string{"vlan"}}}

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
			for _, y := range h.Lines {
				if !strings.HasPrefix(y.Text, "T") || cappedCount[y.N-1] != y.Text {
					t.Error(x.ID, "shows uncapped", y)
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
		if c[x.TitleKey].Text != x.Title || c[x.WhyKey].Text != x.Why || x.TitleKey != "audit."+strings.ToLower(x.ID)+".title" {
			t.Error(x.ID, "its text is not the catalog's")
		}
	}
}

func TestEveryRule(t *testing.T) {
	removes := func(q string) string { return strings.Replace(good, q+"\n", "", 1) }
	set := func(q, p string) string { return strings.Replace(good, q+"\n", p+"\n", 1) }
	for i, c := range []struct{ id, cfg, finding, timeline string }{
		{id: "S1", cfg: set("ntp server 192.0.2.1", "ntp server 192.0.2.1\nsnmp-server community secreta RO"), finding: "S1", timeline: "community"},
		{id: "S2", cfg: set("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v3 auth read V access 10"), finding: "S2.LEE", timeline: "group LEE"},
		{id: "S2", cfg: set("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v2c"), finding: "S2.LEE", timeline: "group LEE"},
		{id: "S3", cfg: set("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W"), finding: "S3.ESCRIBE", timeline: "group ESCRIBE"},
		{id: "S4", cfg: removes("snmp-server view W ifAdminStatus.10107 excluded"), finding: "S4.W", timeline: "ifAdminStatus included"},
		{id: "S4", cfg: removes("snmp-server view W vmMembershipEntry.2.10108 excluded"), finding: "S4.W", timeline: "vmMembershipEntry.2 included"},
		{id: "S4", cfg: removes("snmp-server view W pethPsePortAdminEnable.1.7 excluded"), finding: "S4.W", timeline: "pethPse"},
		{id: "S4", cfg: removes("snmp-server tftp-server-list 20"), finding: "S4.W", timeline: "ccCopyTable"},
		{id: "S4", cfg: set("snmp-server view W ccCopyTable included", "snmp-server view W iso included"), finding: "S4.W", timeline: "iso"},
		{id: "S5", cfg: set(" transport input ssh", " transport input telnet ssh"), finding: "S5.line_vty_0_4", timeline: "telnet"},
		{id: "S5", cfg: set(" transport input ssh", " transport input all"), finding: "S5.line_vty_0_4", timeline: "all"},
		{id: "S6", cfg: removes(" access-class 10 in"), finding: "S6.line_vty_0_4", timeline: ""},
		{id: "S7", cfg: set("no ip http server", "ip http server"), finding: "S7", timeline: "ip http server"},
		{id: "S8", cfg: set("enable secret 9 x", "enable password x"), finding: "S8.enable", timeline: "enable password"},
		{id: "S8", cfg: set("username jefe privilege 15 secret 9 x", "username jefe privilege 15 password 7 x"), finding: "S8.username_jefe", timeline: "username"},
		{id: "S8", cfg: set(" access-class 10 in", " access-class 10 in\n password 7 x"), finding: "S8.line_vty_0_4", timeline: "password 7"},
		{id: "S9", cfg: set("enable secret 9 x", "enable secret 5 x"), finding: "S9.enable", timeline: "secret 5"},
		{id: "S10", cfg: strings.Replace(removes("aaa new-model"), " login local", " login", 1), finding: "S10.line_con_0", timeline: "login"},
		{id: "S11", cfg: strings.Replace(good, "exec-timeout 10 0", "exec-timeout 0 0", 1), finding: "S11.line_con_0", timeline: "exec-timeout 0 0"},
		{id: "S12", cfg: set("ip ssh version 2", "ip ssh version 1"), finding: "S12", timeline: "version 1"},
		{id: "S13", cfg: removes(" switchport trunk allowed vlan 1,10"), finding: "S13.Gi0-5", timeline: "mode trunk"},
		{id: "S15", cfg: strings.Replace(good, "switchport mode access", "switchport mode dynamic auto", 1), finding: "S15.Gi0-1", timeline: "dynamic"},
		{id: "S16", cfg: removes(" spanning-tree portfast edge"), finding: "S16.Gi0-9", timeline: ""},
		{id: "S17", cfg: set(" description modem", " description modem\n spanning-tree portfast"), finding: "S17.Gi0-1", timeline: "portfast"},
		{id: "S18", cfg: removes("spanning-tree portfast edge bpduguard default"), finding: "S18.Gi0-9", timeline: ""},
		{id: "S19", cfg: removes(" shutdown"), finding: "S19.Gi0-16", timeline: ""},
		{id: "S20", cfg: removes(" description PC"), finding: "S20.Gi0-9", timeline: ""},
		{id: "S21", cfg: removes("ntp server 192.0.2.1"), finding: "S21.ntp", timeline: ""},
		{id: "S21", cfg: removes("service timestamps log datetime msec"), finding: "S21.service_timestamps", timeline: ""},
		{id: "S22", cfg: set("logging host 192.0.2.61", "logging host 192.0.2.99"), finding: "S22.logging_host", timeline: "192.0.2.99"},
		{id: "S22", cfg: set("logging trap informational", "logging trap errors"), finding: "S22.logging_trap", timeline: "errors"},
		{id: "S23", cfg: removes("  logging enable"), finding: "S23", timeline: ""},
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
				t.Error(c.id, "the command carries the secret")
			}
		}
	}
	if x := review(t, removes("spanning-tree portfast edge bpduguard default"), ports)["S18"].Findings[0]; x.Template != "pc" {
		t.Error(x)
	}
}

// What IOS does not write is not «fails».
func TestNotKnows(t *testing.T) {
	removes := func(q string) string { return strings.Replace(good, q+"\n", "", 1) }
	for id, cfg := range map[string]string{"S5": removes(" transport input ssh"), "S7": removes("no ip http server"), "S10": strings.Replace(removes("aaa new-model"), " login local\n", "", 1), "S12": removes("ip ssh version 2"),
		"S14": removes(" switchport trunk native vlan 99"), "S15": strings.Replace(good, " switchport mode access\n", "", 1)} {
		if x := review(t, cfg, ports)[id]; x.Reason != Factory || len(x.Findings) > 0 {
			t.Errorf("%s: %+v", id, x)
		}
	}
	r := review(t, good, nil) // without a switch reading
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
	l := []Result{r("S1", "high", ""), r("S2", "medium", "", "S2.a", "S2.b"), r("S3", "low", ""), r("S4", "high", Factory)}
	view := func(muted ...string) (int, int, int) {
		a, b, n := Account(l, func(h Finding) bool { return slices.Contains(muted, h.ID) })
		if n == nil {
			return a, b, -1
		}
		return a, b, *n
	}
	if a, b, n := view(); a != 3 || b != 2 || n != 73 { // 11 of 15
		t.Error(a, b, n)
	}
	if _, _, n := view("S2.a"); n != 73 { // another one is still unsilenced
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
