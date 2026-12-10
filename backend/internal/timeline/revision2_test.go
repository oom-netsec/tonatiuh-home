package timeline

import (
	"testing"
)

func failed(a Action) Action { a.Failed = true; return a }

// 6. Nunca a una persona si hay más de un candidato o el renglón no lo prueba.
func TestWithoutFakeAttribution(t *testing.T) {
	de := func(a Action, who string) Action { a.Who = who; return a }
	port := func(id, acc string, min float64, who string) Action {
		before, after := "up", "off"
		if acc == "on" {
			before, after = after, before
		}
		return Action{ID: id, Action: acc, Port: "Gi0/9", Before: before, After: after, Who: who, Since: "192.0.2.9", Start: a(min), End: a(min + .05)}
	}
	pi := []string{"192.0.2.61"}
	for name, c := range map[string]struct {
		f    Sources
		want string
	}{
		"SNMP desde otra dirección":      {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.99"), SNMP: true}}}, want: "accion:Descripción en Gi0/9 [jefe] 1b ?bloques | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"no se sabe cuál es el servidor": {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.61"), SNMP: true}}}, want: "accion:Descripción en Gi0/9 [jefe] 1b ?bloques | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"dos personas en un puerto":      {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC"), de(Action{ID: "2", Action: "vlan", Port: "Gi0/9", Before: "1", After: "10", Start: a(20), End: a(20)}, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" switchport access vlan 10")))}}, want: "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | accion:VLAN en Gi0/9 [ana] 1b ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"la misma persona, dos veces":    {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC"), de(Action{ID: "2", Action: "vlan", Port: "Gi0/9", Before: "1", After: "10", Start: a(20), End: a(20)}, "jefe")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" switchport access vlan 10")))}}, want: "renglones:Cambió Gi0/9, por jefe [jefe] 1b AB | accion:VLAN en Gi0/9 [jefe] 1b ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"apagado por consola después":    {f: Sources{Pi: pi, Actions: []Action{port("1", "off", 10, "jefe"), port("2", "on", 20, "jefe")}, Configs: []Config{console(30, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Prender en Gi0/9 [jefe] 1b ?bloques | accion:Apagar en Gi0/9 [jefe] 1b ?bloques"},
		"una acción que ya no manda":     {f: Sources{Pi: pi, Actions: []Action{port("1", "off", 10, "jefe"), port("2", "on", 20, "jefe")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "renglones:Cambió Gi0/9; hay un candidato, sin probar 1b AB ?quien | accion:Prender en Gi0/9 [jefe] 1b ?bloques | accion:Apagar en Gi0/9 [jefe] 1b ?bloques"},
		"la acción y una sesión":         {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{console(20, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"una que falló pudo escribir":    {f: Sources{Pi: pi, Actions: []Action{failed(desc("1", 10, ""))}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.61"), SNMP: true}}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "renglones:Cambió Gi0/9; hay un candidato, sin probar 1b AB ?quien | accion:Descripción en Gi0/9, que no acabó bien [jefe] ?bloques"},
		"falta leer mensajes viejos":     {f: Sources{Pi: pi, ReadSince: a(30), Configs: []Config{console(40, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques"},
	} {
		if v := view(Join(c.f)); v != c.want {
			t.Errorf("%s:\n  %s\n  %s", name, v, c.want)
		}
	}
}
