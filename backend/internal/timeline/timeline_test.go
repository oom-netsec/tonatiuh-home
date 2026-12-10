package timeline

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

func init() { catalog.Watch() }

// actionNames fills in what orders.Name calls each action, so these tests don't depend on its wording.
var actionNames = strings.NewReplacer("{description}", orders.Name("description"), "{vlan}", orders.Name("vlan"), "{on}", orders.Name("on"), "{off}", orders.Name("off"))

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func a(min float64) time.Time { return t0.Add(time.Duration(min * float64(time.Minute))) }

func s(x string) *string { return &x }

func changes(x, y string) Row { return Row{T: "change", A: s(x), B: s(y)} }

func adds(y string) Row { return Row{T: "add", B: s(y)} }

func gi(n int, f ...Row) Block {
	return Block{fmt.Sprintf("interface GigabitEthernet0/%d", n), f}
}

func desc(id string, min float64, remained string) Action {
	return Action{ID: id, Action: "description", Port: "Gi0/9", Before: "free", After: remained, Who: "jefe", Since: "192.0.2.9", Start: a(min), End: a(min + .05)}
}

func console(min float64, who string) Config {
	c := Config{Device: "switch", When: a(min), Since: s("192.0.2.60")}
	if who != "" {
		c.Who = s(who)
	}
	return c
}

// between two backups, the first one at minute 0.
func backup(min float64, b ...Block) Backup {
	return Backup{Device: "switch", ID: "B", Before: "A", Taken: a(min), Same: a(0), Blocks: b}
}

func view(l []Change) string {
	var r []string
	for _, c := range l {
		x := c.Type + ":" + c.What
		if c.Who != nil {
			x += " [" + *c.Who + "]"
		}
		if n := len(c.Blocks); n > 0 {
			x += fmt.Sprintf(" %db", n)
		}
		if c.B != "" {
			x += " " + c.A + c.B
		}
		for _, n := range c.Unknown {
			x += " ?" + n.Field
		}
		if c.Same {
			x += " same"
		}
		if len(c.Linked) > 0 {
			x += fmt.Sprintf(" +%d", len(c.Linked))
		}
		r = append(r, x)
		if m := catalog.Same(texts.Texts{"what": c.T}, map[string]string{"what": c.What}); m != nil {
			panic(fmt.Sprint(m))
		}
		for _, n := range c.Unknown {
			if m := catalog.Same(texts.Texts{"m": n.T}, map[string]string{"m": n.Reason}); m != nil {
				panic(fmt.Sprint(m))
			}
		}
	}
	return strings.Join(r, " | ")
}

func TestJoin(t *testing.T) {
	plan := func(id, acc, before, after string, min float64) Action {
		return Action{ID: id, Action: acc, Port: "Gi0/9", Before: before, After: after, Who: "jefe", Since: "192.0.2.9", Plan: "X", Template: "pc", Start: a(min), End: a(min)}
	}
	for name, c := range map[string]struct {
		f    Sources
		want string
	}{
		"an action and its backup": {f: Sources{Pi: []string{"192.0.2.61"}, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(10.1), Who: s("snmp"), Since: s("192.0.2.61"), SNMP: true}},
			Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "action:{description} on Gi0/9 [jefe] 1b AB"},
		"an action with no backup afterwards":     {f: Sources{Actions: []Action{desc("1", 10, "PC")}}, want: "action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"SNMP that isn't from an action":          {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{{Device: "switch", When: a(11), Who: s("snmp"), SNMP: true}}}, want: "session:Someone touched the configuration ?who ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"the only session":                        {f: Sources{Configs: []Config{console(10, "ana"), console(13, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")), Block{"", []Row{adds("ntp server 192.0.2.1")}})}}, want: "lines:ntp server 192.0.2.1 changed; there is one candidate, unproven 1b AB ?who | lines:Gi0/9 changed; there is one candidate, unproven 1b AB ?who | session:Someone touched the configuration ?who ?blocks"},
		"two sessions: one of them":               {f: Sources{Configs: []Config{console(10, "ana"), console(30, "")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | session:Someone touched the configuration ?who ?blocks | session:Someone touched the configuration ?who ?blocks"},
		"nobody":                                  {f: Sources{Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; it is not known who did it 1b AB ?who"},
		"the first one says nothing":              {f: Sources{Backups: []Backup{{Device: "switch", ID: "A", Taken: a(0)}}}, want: ""},
		"the action doesn't explain everything":   {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{console(20, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" spanning-tree portfast edge")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | session:Someone touched the configuration ?who ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"a value other than the action's":         {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description TV")))}}, want: "lines:Gi0/9 changed; it is not known who did it 1b AB ?who | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"touched and stayed the same":             {f: Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(-90)}, {"switch", a(30)}}}, want: "session:It was touched and stayed the same, or was reverted ?who same"},
		"not claimed without seeing it before":    {f: Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(30)}}}, want: "session:Someone touched the configuration ?who ?blocks"},
		"seen when they may already have been in": {f: Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(0)}, {"switch", a(30)}}}, want: "session:Someone touched the configuration ?who ?blocks"},
		"left conf t afterwards":                  {f: Sources{Pi: []string{"192.0.2.61"}, Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{console(70, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "session:Someone touched the configuration ?who ?blocks | lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"seen before doesn't count":               {f: Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(5)}}}, want: "session:Someone touched the configuration ?who ?blocks"},
		"the session didn't do what changed":      {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Configs: []Config{console(20, "ana")}, Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC")))}}, want: "lines:Gi0/9 changed; it may have been one of 2 1b AB ?who | session:Someone touched the configuration ?who ?blocks | action:{description} on Gi0/9 [jefe] 1b ?blocks"},
		"session before the last seen":            {f: Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(30)}}, Backups: []Backup{{Device: "switch", ID: "B", Before: "A", Taken: a(60), Same: a(30), Blocks: []Block{gi(9, adds(" shutdown"))}}}}, want: "lines:Gi0/9 changed; it is not known who did it 1b AB ?who | session:Someone touched the configuration ?who ?blocks"},
		"a plan is one change": {f: Sources{Actions: []Action{plan("1", "description", "free", "PC", 10), plan("2", "vlan", "1", "10", 10), {ID: "3", Action: "save", Who: "jefe", Start: a(20), End: a(20)}, {ID: "4", Action: "cable_test", Port: "Gi0/9", Start: a(21), End: a(21)}},
			Backups: []Backup{backup(60, gi(9, changes(" description libre", " description PC"), adds(" switchport access vlan 10")))}}, want: "saved:The configuration was saved [jefe] | plan:For a PC on Gi0/9 [jefe] 1b AB"},
		"with its effects": {f: Sources{Actions: []Action{desc("1", 10, "PC")}, Effects: []Effect{{1, "Gi0/9", "up", "down", a(10.5)}, {2, "Gi0/8", "up", "down", a(10.5)}, {3, "Gi0/9", "down", "up", a(40)}}}, want: "effect:Gi0/9: down → up | effect:Gi0/8: up → down | effect:Gi0/9: up → down | action:{description} on Gi0/9 [jefe] 1b ?blocks +1"},
		"another device":   {f: Sources{Configs: []Config{{Device: "ewc", When: a(10), Who: s("ana"), Since: s("192.0.2.60")}}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}}, want: "lines:Gi0/9 changed; it is not known who did it 1b AB ?who | session:Someone touched the configuration ?who ?blocks"},
	} {
		if v, want := view(Join(c.f)), actionNames.Replace(c.want); v != want {
			t.Errorf("%s:\n  %s\n  %s", name, v, want)
		}
	}
}

func TestUniqueIdsAndCuts(t *testing.T) {
	var fs []Row
	for i := range 60 {
		fs = append(fs, adds(fmt.Sprintf(" ip address 192.0.2.%d", i)))
	}
	l := Join(Sources{Backups: []Backup{backup(60, Block{"", fs[:1]}, gi(9, fs...), Block{"", fs[:1]})}})
	ids := map[string]bool{}
	for _, c := range l {
		ids[c.ID] = true
		if c.Port == "Gi0/9" && (!c.Cuts || len(c.Blocks[0].Rows) != maxRows) {
			t.Error(c.Cuts, len(c.Blocks[0].Rows))
		}
	}
	if len(ids) != 3 {
		t.Error(ids)
	}
}

func TestSplit(t *testing.T) {
	i := func(x string) Row { return Row{T: "same", A: &x, B: &x} }
	l := Split([]Row{i("hostname SW"), adds("ntp server 1"), i("!"), i("interface GigabitEthernet0/9"), changes(" description a", " description b"), i("!"), {T: "remove", A: s("interface Vlan2")}, {T: "remove", A: s(" ip address x")}, i("line vty 0 4"), adds(" transport input ssh")}, false)
	var r []string
	for _, b := range l {
		r = append(r, fmt.Sprintf("%s=%d", b.Name, len(b.Rows)))
	}
	if v := strings.Join(r, " "); v != "=1 interface GigabitEthernet0/9=1 interface Vlan2=2 line vty 0 4=1" {
		t.Error(v)
	}
	if l = Split([]Row{i(` "Cisco-IOS-XE-native:native": {`), i(`  "hostname": "x",`), changes(`   "to": 1`, `   "to": 2`)}, true); len(l) != 1 || l[0].Name != "hostname" {
		t.Error(l)
	}
}

// B4: the syslog carries no authentication. What only it says stays «unchecked» until something read confirms it (a
// backup with its lines, or the configuration seen before and after).
func TestOnlySyslogWithoutCheck(t *testing.T) {
	sin := func(l []Change) (r []string) {
		for _, c := range l {
			if c.NoCheck {
				r = append(r, c.Type)
			}
		}
		return r
	}
	if r := sin(Join(Sources{Configs: []Config{console(10, "intruso")}})); fmt.Sprint(r) != "[session]" {
		t.Fatal("only the syslog:", r)
	}
	if r := sin(Join(Sources{Configs: []Config{console(10, "ana")}, SeenAll: []Seen{{"switch", a(-90)}, {"switch", a(30)}}})); len(r) != 0 {
		t.Fatal("seen before and after:", r)
	}
	if r := sin(Join(Sources{Configs: []Config{console(10, "ana")}, Backups: []Backup{backup(60, gi(9, adds(" shutdown")))}})); fmt.Sprint(r) != "[session]" {
		t.Fatal("the backup confirms its lines, not that the session was whoever the syslog says:", r)
	}
	if r := sin(Join(Sources{Actions: []Action{desc("1", 10, "PC")}})); len(r) != 0 {
		t.Fatal("an action of the server:", r)
	}
}
