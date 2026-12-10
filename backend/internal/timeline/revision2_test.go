package timeline

import (
	"testing"
)

func failed(a Action) Action { a.Failed = true; return a }

// 6. Never a person if there is more than one candidate or the line doesn't prove it.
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
		"SNMP from another address":              {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.99"), SNMP: true}}}, want: "action:{description} on Gi0/9 [jefe] 1b ?blocks | session:Someone touched the configuration ?who ?blocks"},
		"the server's address isn't known":       {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.61"), SNMP: true}}}, want: "action:{description} on Gi0/9 [jefe] 1b ?blocks | session:Someone touched the configuration ?who ?blocks"},
		"two people on one port":                 {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC"), de(Action{ID: "2", Action: "vlan", Port: "Gi0/9", Before: "1", After: "10", Start: a(20), End: a(20)}, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" switchport access vlan 10")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | action:{vlan} on Gi0/9 [ana] 1b ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"the same person, twice":                 {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC"), de(Action{ID: "2", Action: "vlan", Port: "Gi0/9", Before: "1", After: "10", Start: a(20), End: a(20)}, "jefe")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" switchport access vlan 10")))}}, want: "lines:Gi0/9 changed, by jefe [jefe] 1b AB | action:{vlan} on Gi0/9 [jefe] 1b ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"turned off from the console afterwards": {f: Sources{Pi: pi, Actions: []Action{port("1", "off", 10, "jefe"), port("2", "on", 20, "jefe")}, Configs: []Config{console(30, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | session:Someone touched the configuration ?who ?blocks | action:{on} on Gi0/9 [jefe] 1b ?blocks | action:{off} on Gi0/9 [jefe] 1b ?blocks"},
		"an action no longer in effect":          {f: Sources{Pi: pi, Actions: []Action{port("1", "off", 10, "jefe"), port("2", "on", 20, "jefe")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; there is one candidate, unproven 1b AB ?who | action:{on} on Gi0/9 [jefe] 1b ?blocks | action:{off} on Gi0/9 [jefe] 1b ?blocks"},
		"the action and a session":               {f: Sources{Pi: pi, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{console(20, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | session:Someone touched the configuration ?who ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"a failed one may have written":          {f: Sources{Pi: pi, Actions: []Action{failed(desc("1", 10, ""))}, Configs: []Config{{Device: "switch", When: a(10), Who: s("snmp"), Since: s("192.0.2.61"), SNMP: true}}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "lines:Gi0/9 changed; there is one candidate, unproven 1b AB ?who | action:{description} on Gi0/9, which did not end well [jefe] ?blocks"},
		"older messages still to be read":        {f: Sources{Pi: pi, ReadSince: a(30), Configs: []Config{console(40, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; it is not known who did it 1b AB ?who | session:Someone touched the configuration ?who ?blocks"},
	} {
		if v, want := view(Join(c.f)), actionNames.Replace(c.want); v != want {
			t.Errorf("%s:\n  %s\n  %s", name, v, want)
		}
	}
}
