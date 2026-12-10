package audit

import (
	"maps"
	"strings"
	"testing"
)

func verdict(x Result) string {
	switch {
	case len(x.Findings) > 0:
		return "no cumple"
	case x.Reason != "":
		return "no se sabe"
	}
	return "cumple"
}

var portRules = []string{"S13", "S14", "S15", "S16", "S17", "S18", "S19", "S20"}

// Audit 0.3 D1: the port rules gave «cumple» on switches whose interfaces have other names. The same switch with Fast, stacked,
// 2.5/5/25/40/100 G or abbreviated names gives the same verdict; an interface name we don't know is «no se sabe», never «cumple».
func TestNamesOfInterfaceOfIos(t *testing.T) {
	bad := strings.Replace(good, " switchport trunk allowed vlan 1,10\n", "", 1) // S13 finds something
	base := map[string]map[string]Result{"good": review(t, good, ports), "malo": review(t, bad, ports)}
	for _, n := range []struct{ length, short string }{
		{length: "FastEthernet0/", short: "Fa0/"}, {length: "GigabitEthernet1/0/", short: "Gi1/0/"}, {length: "TenGigabitEthernet2/1/", short: "Te2/1/"}, {length: "TwoGigabitEthernet1/0/", short: "Tw1/0/"},
		{length: "FiveGigabitEthernet1/0/", short: "Fi1/0/"}, {length: "TwentyFiveGigE1/1/", short: "Twe1/1/"}, {length: "FortyGigabitEthernet1/1/", short: "Fo1/1/"}, {length: "HundredGigE1/1/", short: "Hu1/1/"},
		{length: "Gi1/0/", short: "Gi1/0/"}, {length: "Fa0/", short: "Fa0/"},
	} {
		p := map[string]Port{}
		for k, v := range maps.All(ports) {
			p[strings.Replace(k, "Gi0/", n.short, 1)] = v
		}
		for name, cfg := range map[string]string{"good": good, "malo": bad} {
			r := review(t, strings.ReplaceAll(cfg, "interface GigabitEthernet0/", "interface "+n.length), p)
			for _, id := range portRules {
				if a, z := verdict(base[name][id]), verdict(r[id]); a != z {
					t.Errorf("%s %s %s: %s, with GigabitEthernet0/ %s", n.length, name, id, z, a)
				}
			}
			if name == "malo" && (len(r["S13"].Findings) == 0 || r["S13"].Findings[0].Port != n.short+"5") {
				t.Errorf("%s: S13 %+v", n.length, r["S13"].Findings)
			}
		}
	}
	for _, odd := range []string{"Wombat0/", "GigabitEthernet0/0/0/", "Port-channel0/"} {
		r := review(t, strings.ReplaceAll(good, "interface GigabitEthernet0/", "interface "+odd), ports)
		for _, id := range portRules {
			if verdict(r[id]) == "cumple" {
				t.Errorf("%s %s: an unknown interface name is never «cumple»", odd, id)
			}
		}
	}
}
