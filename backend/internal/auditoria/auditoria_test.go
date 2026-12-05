package auditoria

import (
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/textos/catalogo"
)

// buena cumple todo lo que se puede cumplir.
const buena = `version 15.2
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
var protegidos = map[string]Protegido{"Gi0/7": {IfIndex: 10107, N: 7, Bloquea: []string{"apagar", "bounce", "poe_apagar", "poe_reiniciar", "vlan"}}, "Gi0/8": {IfIndex: 10108, N: 8, Bloquea: []string{"vlan"}}}

var puertos = map[string]Puerto{"Gi0/1": {Arriba: true, DeRed: true, Intocable: true}, "Gi0/5": {Arriba: true, EsAP: true}, "Gi0/9": {Arriba: true, Final: true}, "Gi0/16": {CaidoS: 30 * 24 * 3600}}

func revisar(t *testing.T, cfg string, p map[string]Puerto) map[string]Resultado {
	t.Helper()
	l := strings.Split(strings.TrimSuffix(cfg, "\n"), "\n")
	tapados := make([]string, len(l))
	for i := range l {
		tapados[i] = "T" + l[i]
	}
	r := map[string]Resultado{}
	for _, x := range Revisar(Datos{Renglones: l, Tapados: tapados, Puertos: p, Pi: []string{"192.0.2.61"}, Protegidos: protegidos}) {
		r[x.ID] = x
		for _, h := range x.Hallazgos {
			for _, y := range h.Lineas {
				if !strings.HasPrefix(y.Texto, "T") || tapados[y.N-1] != y.Texto {
					t.Error(x.ID, "enseña sin tapar", y)
				}
			}
			if h.Comando == nil || h.Falta != (len(h.Lineas) == 0) || len(h.ID) > 64 {
				t.Errorf("%s: %+v", x.ID, h)
			}
		}
	}
	return r
}

func TestBuena(t *testing.T) {
	r := revisar(t, buena, puertos)
	if len(r) != 24 {
		t.Fatal(len(r))
	}
	for id, x := range r {
		if len(x.Hallazgos) > 0 || (x.Motivo != "") != (id == "S24") {
			t.Errorf("%s: %+v %s", id, x.Hallazgos, x.Motivo)
		}
	}
	for _, x := range Reglas {
		c := catalogo.Leer()
		if c[x.ClaveTitulo].Texto != x.Titulo || c[x.ClavePorque].Texto != x.Porque || x.ClaveTitulo != "auditoria."+strings.ToLower(x.ID)+".titulo" {
			t.Error(x.ID, "su texto no es el del catálogo")
		}
	}
}

func TestCadaRegla(t *testing.T) {
	quita := func(q string) string { return strings.Replace(buena, q+"\n", "", 1) }
	pon := func(q, p string) string { return strings.Replace(buena, q+"\n", p+"\n", 1) }
	for i, c := range []struct{ id, cfg, hallazgo, linea string }{
		{"S1", pon("ntp server 192.0.2.1", "ntp server 192.0.2.1\nsnmp-server community secreta RO"), "S1", "community"},
		{"S2", pon("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v3 auth read V access 10"), "S2.LEE", "group LEE"},
		{"S2", pon("snmp-server group LEE v3 priv read V access 10", "snmp-server group LEE v2c"), "S2.LEE", "group LEE"},
		{"S3", pon("snmp-server group ESCRIBE v3 priv write W access 10", "snmp-server group ESCRIBE v3 priv write W"), "S3.ESCRIBE", "group ESCRIBE"},
		{"S4", quita("snmp-server view W ifAdminStatus.10107 excluded"), "S4.W", "ifAdminStatus included"},
		{"S4", quita("snmp-server view W vmMembershipEntry.2.10108 excluded"), "S4.W", "vmMembershipEntry.2 included"},
		{"S4", quita("snmp-server view W pethPsePortAdminEnable.1.7 excluded"), "S4.W", "pethPse"},
		{"S4", quita("snmp-server tftp-server-list 20"), "S4.W", "ccCopyTable"},
		{"S4", pon("snmp-server view W ccCopyTable included", "snmp-server view W iso included"), "S4.W", "iso"},
		{"S5", pon(" transport input ssh", " transport input telnet ssh"), "S5.line_vty_0_4", "telnet"},
		{"S5", pon(" transport input ssh", " transport input all"), "S5.line_vty_0_4", "all"},
		{"S6", quita(" access-class 10 in"), "S6.line_vty_0_4", ""},
		{"S7", pon("no ip http server", "ip http server"), "S7", "ip http server"},
		{"S8", pon("enable secret 9 x", "enable password x"), "S8.enable", "enable password"},
		{"S8", pon("username jefe privilege 15 secret 9 x", "username jefe privilege 15 password 7 x"), "S8.username_jefe", "username"},
		{"S8", pon(" access-class 10 in", " access-class 10 in\n password 7 x"), "S8.line_vty_0_4", "password 7"},
		{"S9", pon("enable secret 9 x", "enable secret 5 x"), "S9.enable", "secret 5"},
		{"S10", strings.Replace(quita("aaa new-model"), " login local", " login", 1), "S10.line_con_0", "login"},
		{"S11", strings.Replace(buena, "exec-timeout 10 0", "exec-timeout 0 0", 1), "S11.line_con_0", "exec-timeout 0 0"},
		{"S12", pon("ip ssh version 2", "ip ssh version 1"), "S12", "version 1"},
		{"S13", quita(" switchport trunk allowed vlan 1,10"), "S13.Gi0-5", "mode trunk"},
		{"S15", strings.Replace(buena, "switchport mode access", "switchport mode dynamic auto", 1), "S15.Gi0-1", "dynamic"},
		{"S16", quita(" spanning-tree portfast edge"), "S16.Gi0-9", ""},
		{"S17", pon(" description modem", " description modem\n spanning-tree portfast"), "S17.Gi0-1", "portfast"},
		{"S18", quita("spanning-tree portfast edge bpduguard default"), "S18.Gi0-9", ""},
		{"S19", quita(" shutdown"), "S19.Gi0-16", ""},
		{"S20", quita(" description PC"), "S20.Gi0-9", ""},
		{"S21", quita("ntp server 192.0.2.1"), "S21.ntp", ""},
		{"S21", quita("service timestamps log datetime msec"), "S21.service_timestamps", ""},
		{"S22", pon("logging host 192.0.2.61", "logging host 192.0.2.99"), "S22.logging_host", "192.0.2.99"},
		{"S22", pon("logging trap informational", "logging trap errors"), "S22.logging_trap", "errors"},
		{"S23", quita("  logging enable"), "S23", ""},
	} {
		x := revisar(t, c.cfg, puertos)[c.id]
		if len(x.Hallazgos) != 1 || x.Hallazgos[0].ID != c.hallazgo {
			t.Errorf("%d %s: %+v %s", i, c.id, x.Hallazgos, x.Motivo)
			continue
		}
		h := x.Hallazgos[0]
		if (c.linea == "") != h.Falta || c.linea != "" && !strings.Contains(h.Lineas[0].Texto, c.linea) {
			t.Errorf("%d %s: %+v", i, c.id, h)
		}
		for _, l := range h.Comando {
			if strings.Contains(l, "secreta") {
				t.Error(c.id, "el comando trae el secreto")
			}
		}
	}
	if x := revisar(t, quita("spanning-tree portfast edge bpduguard default"), puertos)["S18"].Hallazgos[0]; x.Plantilla != "pc" {
		t.Error(x)
	}
}

// Lo que IOS no escribe no es «no se cumple».
func TestNoSeSabe(t *testing.T) {
	quita := func(q string) string { return strings.Replace(buena, q+"\n", "", 1) }
	for id, cfg := range map[string]string{"S5": quita(" transport input ssh"), "S7": quita("no ip http server"), "S10": strings.Replace(quita("aaa new-model"), " login local\n", "", 1), "S12": quita("ip ssh version 2"),
		"S14": quita(" switchport trunk native vlan 99"), "S15": strings.Replace(buena, " switchport mode access\n", "", 1)} {
		if x := revisar(t, cfg, puertos)[id]; x.Motivo != Fabrica || len(x.Hallazgos) > 0 {
			t.Errorf("%s: %+v", id, x)
		}
	}
	r := revisar(t, buena, nil) // sin lectura del switch
	for _, id := range []string{"S16", "S17", "S19", "S20"} {
		if r[id].Motivo != NoSeVe {
			t.Error(id, r[id])
		}
	}
}

func TestCuenta(t *testing.T) {
	r := func(id, g, motivo string, hallazgos ...string) (x Resultado) {
		x.ID, x.Gravedad, x.Motivo = id, g, motivo
		for _, h := range hallazgos {
			x.Hallazgos = append(x.Hallazgos, Hallazgo{ID: h})
		}
		return x
	}
	l := []Resultado{r("S1", "alta", ""), r("S2", "media", "", "S2.a", "S2.b"), r("S3", "baja", ""), r("S4", "alta", Fabrica)}
	ver := func(mudos ...string) (int, int, int) {
		a, b, n := Cuenta(l, func(h Hallazgo) bool { return slices.Contains(mudos, h.ID) })
		if n == nil {
			return a, b, -1
		}
		return a, b, *n
	}
	if a, b, n := ver(); a != 3 || b != 2 || n != 73 { // 11 de 15
		t.Error(a, b, n)
	}
	if _, _, n := ver("S2.a"); n != 73 { // queda otro sin silenciar
		t.Error(n)
	}
	if _, _, n := ver("S2.a", "S2.b"); n != 100 {
		t.Error(n)
	}
	l = l[3:]
	if a, _, n := ver(); a != 0 || n != -1 {
		t.Error(a, n)
	}
}

func TestConfiguracionRara(t *testing.T) {
	for _, cfg := range []string{"", " suelto\n", "!\n!\n", "line vty 0 4", strings.Repeat("interface GigabitEthernet0/1\n x\n", 3), "snmp-server group\nsnmp-server view\nusername\nlogging\n"} {
		revisar(t, cfg, puertos)
	}
}
