package auditoria

import (
	"strings"
	"testing"
)

// Las exclusiones de las vistas SNMP de escritura salen de los protegidos de cada casa, no de puertos fijos.
func TestVistaExcluyeLosProtegidos(t *testing.T) {
	cfg := func(excluye bool) []string {
		c := "snmp-server group ESC v3 priv write W access 10\nsnmp-server view W ifAdminStatus included\n"
		if excluye {
			c += "snmp-server view W ifAdminStatus.10107 excluded\n"
		}
		return strings.Split(strings.TrimSuffix(c, "\n"), "\n")
	}
	s4 := func(l []string, p map[string]Protegido) []Hallazgo {
		for _, x := range Revisar(Datos{Renglones: l, Tapados: l, Puertos: puertos, Protegidos: p}) {
			if x.ID == "S4" {
				return x.Hallazgos
			}
		}
		t.Fatal("sin S4")
		return nil
	}
	solo7 := map[string]Protegido{"Gi0/7": {IfIndex: 10107, N: 7, Bloquea: []string{"apagar"}}}
	if h := s4(cfg(false), solo7); len(h) != 1 || !strings.Contains(strings.Join(h[0].Comando, "\n"), "snmp-server view W ifAdminStatus.10107 excluded") {
		t.Fatal("la vista que no excluye Gi0/7 es hallazgo", h)
	}
	if h := s4(cfg(true), solo7); len(h) != 0 {
		t.Fatal("la que lo excluye, no", h)
	}
	if h := s4(cfg(false), nil); len(h) != 0 {
		t.Fatal("sin protegidos no se exige excluir ningún puerto", h)
	}
	if h := s4(cfg(false), map[string]Protegido{"Gi0/8": {IfIndex: 10108, N: 8, Bloquea: []string{"vlan"}}}); len(h) != 0 {
		t.Fatal("un puerto que solo bloquea la VLAN no se excluye del estado", h)
	}
}
