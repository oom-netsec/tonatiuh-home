package auditoria

import (
	"maps"
	"strings"
	"testing"
)

func veredicto(x Resultado) string {
	switch {
	case len(x.Hallazgos) > 0:
		return "no cumple"
	case x.Motivo != "":
		return "no se sabe"
	}
	return "cumple"
}

var reglasDePuerto = []string{"S13", "S14", "S15", "S16", "S17", "S18", "S19", "S20"}

// Audit 0.3 D1: the port rules gave «cumple» on switches whose interfaces have other names. The same switch with Fast, stacked,
// 2.5/5/25/40/100 G or abbreviated names gives the same verdict; an interface name we don't know is «no se sabe», never «cumple».
func TestNombresDeInterfazDeIOS(t *testing.T) {
	malo := strings.Replace(buena, " switchport trunk allowed vlan 1,10\n", "", 1) // S13 finds something
	base := map[string]map[string]Resultado{"buena": revisar(t, buena, puertos), "malo": revisar(t, malo, puertos)}
	for _, n := range []struct{ largo, corto string }{
		{"FastEthernet0/", "Fa0/"}, {"GigabitEthernet1/0/", "Gi1/0/"}, {"TenGigabitEthernet2/1/", "Te2/1/"}, {"TwoGigabitEthernet1/0/", "Tw1/0/"},
		{"FiveGigabitEthernet1/0/", "Fi1/0/"}, {"TwentyFiveGigE1/1/", "Twe1/1/"}, {"FortyGigabitEthernet1/1/", "Fo1/1/"}, {"HundredGigE1/1/", "Hu1/1/"},
		{"Gi1/0/", "Gi1/0/"}, {"Fa0/", "Fa0/"},
	} {
		p := map[string]Puerto{}
		for k, v := range maps.All(puertos) {
			p[strings.Replace(k, "Gi0/", n.corto, 1)] = v
		}
		for nombre, cfg := range map[string]string{"buena": buena, "malo": malo} {
			r := revisar(t, strings.ReplaceAll(cfg, "interface GigabitEthernet0/", "interface "+n.largo), p)
			for _, id := range reglasDePuerto {
				if a, z := veredicto(base[nombre][id]), veredicto(r[id]); a != z {
					t.Errorf("%s %s %s: %s, with GigabitEthernet0/ %s", n.largo, nombre, id, z, a)
				}
			}
			if nombre == "malo" && (len(r["S13"].Hallazgos) == 0 || r["S13"].Hallazgos[0].Puerto != n.corto+"5") {
				t.Errorf("%s: S13 %+v", n.largo, r["S13"].Hallazgos)
			}
		}
	}
	for _, raro := range []string{"Wombat0/", "GigabitEthernet0/0/0/", "Port-channel0/"} {
		r := revisar(t, strings.ReplaceAll(buena, "interface GigabitEthernet0/", "interface "+raro), puertos)
		for _, id := range reglasDePuerto {
			if veredicto(r[id]) == "cumple" {
				t.Errorf("%s %s: an unknown interface name is never «cumple»", raro, id)
			}
		}
	}
}
