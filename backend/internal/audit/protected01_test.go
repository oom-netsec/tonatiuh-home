package audit

import (
	"strings"
	"testing"
)

// The exclusions of the SNMP write views come from each house's protected ports, not from fixed ports.
func TestSeenExcludesProtected(t *testing.T) {
	cfg := func(excludes bool) []string {
		c := "snmp-server group ESC v3 priv write W access 10\nsnmp-server view W ifAdminStatus included\n"
		if excludes {
			c += "snmp-server view W ifAdminStatus.10107 excluded\n"
		}
		return strings.Split(strings.TrimSuffix(c, "\n"), "\n")
	}
	s4 := func(l []string, p map[string]Protected) []Finding {
		for _, x := range Review(Data{Lines: l, Capped: l, Ports: ports, Protected: p}) {
			if x.ID == "S4" {
				return x.Findings
			}
		}
		t.Fatal("no S4")
		return nil
	}
	only7 := map[string]Protected{"Gi0/7": {IfIndex: 10107, N: 7, Blocks: []string{"off"}}}
	if h := s4(cfg(false), only7); len(h) != 1 || !strings.Contains(strings.Join(h[0].Command, "\n"), "snmp-server view W ifAdminStatus.10107 excluded") {
		t.Fatal("the view that does not exclude Gi0/7 is a finding", h)
	}
	if h := s4(cfg(true), only7); len(h) != 0 {
		t.Fatal("the one that excludes it is not", h)
	}
	if h := s4(cfg(false), nil); len(h) != 0 {
		t.Fatal("without protected ports no port has to be excluded", h)
	}
	if h := s4(cfg(false), map[string]Protected{"Gi0/8": {IfIndex: 10108, N: 8, Blocks: []string{"vlan"}}}); len(h) != 0 {
		t.Fatal("a port that only blocks the VLAN is not excluded from the state", h)
	}
}
