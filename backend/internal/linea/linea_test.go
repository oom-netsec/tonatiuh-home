package linea

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
)

func init() { catalogo.Vigilar() }

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func a(min float64) time.Time { return t0.Add(time.Duration(min * float64(time.Minute))) }

func s(x string) *string { return &x }

func cambia(x, y string) Fila { return Fila{T: "cambia", A: s(x), B: s(y)} }

func agrega(y string) Fila { return Fila{T: "agrega", B: s(y)} }

func gi(n int, f ...Fila) Bloque {
	return Bloque{fmt.Sprintf("interface GigabitEthernet0/%d", n), f}
}

func desc(id string, min float64, quedo string) Accion {
	return Accion{ID: id, Accion: "descripcion", Puerto: "Gi0/9", Antes: "libre", Despues: quedo, Quien: "jefe", Desde: "192.0.2.9", Inicio: a(min), Fin: a(min + .05)}
}

func consola(min float64, quien string) Config {
	c := Config{Equipo: "switch", Cuando: a(min), Desde: s("192.0.2.60")}
	if quien != "" {
		c.Quien = s(quien)
	}
	return c
}

// entre dos respaldos, el primero en el minuto 0.
func respaldo(min float64, b ...Bloque) Respaldo {
	return Respaldo{Equipo: "switch", ID: "B", Antes: "A", Tomado: a(min), Igual: a(0), Bloques: b}
}

func ver(l []Cambio) string {
	var r []string
	for _, c := range l {
		x := c.Tipo + ":" + c.Que
		if c.Quien != nil {
			x += " [" + *c.Quien + "]"
		}
		if n := len(c.Bloques); n > 0 {
			x += fmt.Sprintf(" %db", n)
		}
		if c.B != "" {
			x += " " + c.A + c.B
		}
		for _, n := range c.NoSe {
			x += " ?" + n.Campo
		}
		if c.Igual {
			x += " igual"
		}
		if len(c.Enlazados) > 0 {
			x += fmt.Sprintf(" +%d", len(c.Enlazados))
		}
		r = append(r, x)
		if m := catalogo.Mismos(textos.Textos{"que": c.T}, map[string]string{"que": c.Que}); m != nil {
			panic(fmt.Sprint(m))
		}
		for _, n := range c.NoSe {
			if m := catalogo.Mismos(textos.Textos{"m": n.T}, map[string]string{"m": n.Motivo}); m != nil {
				panic(fmt.Sprint(m))
			}
		}
	}
	return strings.Join(r, " | ")
}

func TestUnir(t *testing.T) {
	plan := func(id, acc, antes, despues string, min float64) Accion {
		return Accion{ID: id, Accion: acc, Puerto: "Gi0/9", Antes: antes, Despues: despues, Quien: "jefe", Desde: "192.0.2.9", Plan: "X", Plantilla: "pc", Inicio: a(min), Fin: a(min)}
	}
	for nombre, c := range map[string]struct {
		f      Fuentes
		quiero string
	}{
		"una acción y su respaldo": {Fuentes{Pi: []string{"192.0.2.61"}, Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{{Equipo: "switch", Cuando: a(10.1), Quien: s("snmp"), Desde: s("192.0.2.61"), SNMP: true}},
			Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC")))}}, "accion:Descripción en Gi0/9 [jefe] 1b AB"},
		"una acción sin respaldo después": {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}}, "accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"SNMP que no es de una acción":    {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{{Equipo: "switch", Cuando: a(11), Quien: s("snmp"), SNMP: true}}}, "sesion:Alguien tocó la configuración ?quien ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"la única sesión":                 {Fuentes{Configs: []Config{consola(10, "ana"), consola(13, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")), Bloque{"", []Fila{agrega("ntp server 192.0.2.1")}})}}, "renglones:Cambió ntp server 192.0.2.1; hay un candidato, sin probar 1b AB ?quien | renglones:Cambió Gi0/9; hay un candidato, sin probar 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"dos sesiones: una de ellas":      {Fuentes{Configs: []Config{consola(10, "ana"), consola(30, "")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"nadie":                           {Fuentes{Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien"},
		"el primero no dice nada":         {Fuentes{Respaldos: []Respaldo{{Equipo: "switch", ID: "A", Tomado: a(0)}}}, ""},
		"la acción no explica todo":       {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{consola(20, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC"), agrega(" spanning-tree portfast edge")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"otro valor que el de la acción":  {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description TV")))}}, "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"se tocó y quedó igual":           {Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(-90)}, {"switch", a(30)}}}, "sesion:Se tocó y quedó igual, o se regresó ?quien igual"},
		"sin verla antes no se afirma":    {Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(30)}}}, "sesion:Alguien tocó la configuración ?quien ?bloques"},
		"vista cuando ya pudo entrar":     {Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(0)}, {"switch", a(30)}}}, "sesion:Alguien tocó la configuración ?quien ?bloques"},
		"salió de conf t después":         {Fuentes{Pi: []string{"192.0.2.61"}, Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{consola(70, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC")))}}, "sesion:Alguien tocó la configuración ?quien ?bloques | renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"visto antes no cuenta":           {Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(5)}}}, "sesion:Alguien tocó la configuración ?quien ?bloques"},
		"la sesión no hizo lo que cambió": {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{consola(20, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"sesión antes de lo último visto": {Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(30)}}, Respaldos: []Respaldo{{Equipo: "switch", ID: "B", Antes: "A", Tomado: a(60), Igual: a(30), Bloques: []Bloque{gi(9, agrega(" shutdown"))}}}}, "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"un plan es uno": {Fuentes{Acciones: []Accion{plan("1", "descripcion", "libre", "PC", 10), plan("2", "vlan", "1", "10", 10), {ID: "3", Accion: "guardar", Quien: "jefe", Inicio: a(20), Fin: a(20)}, {ID: "4", Accion: "probar_cable", Puerto: "Gi0/9", Inicio: a(21), Fin: a(21)}},
			Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC"), agrega(" switchport access vlan 10")))}}, "guardado:Se guardó la configuración [jefe] | plan:Para PC en Gi0/9 [jefe] 1b AB"},
		"con sus efectos": {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Efectos: []Efecto{{1, "Gi0/9", "arriba", "abajo", a(10.5)}, {2, "Gi0/8", "arriba", "abajo", a(10.5)}, {3, "Gi0/9", "abajo", "arriba", a(40)}}}, "efecto:Gi0/9: abajo → arriba | efecto:Gi0/8: arriba → abajo | efecto:Gi0/9: arriba → abajo | accion:Descripción en Gi0/9 [jefe] 1b ?bloques +1"},
		"otro equipo":     {Fuentes{Configs: []Config{{Equipo: "ewc", Cuando: a(10), Quien: s("ana"), Desde: s("192.0.2.60")}}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques"},
	} {
		if v := ver(Unir(c.f)); v != c.quiero {
			t.Errorf("%s:\n  %s\n  %s", nombre, v, c.quiero)
		}
	}
}

func TestIDsUnicosYCorta(t *testing.T) {
	var fs []Fila
	for i := range 60 {
		fs = append(fs, agrega(fmt.Sprintf(" ip address 192.0.2.%d", i)))
	}
	l := Unir(Fuentes{Respaldos: []Respaldo{respaldo(60, Bloque{"", fs[:1]}, gi(9, fs...), Bloque{"", fs[:1]})}})
	ids := map[string]bool{}
	for _, c := range l {
		ids[c.ID] = true
		if c.Puerto == "Gi0/9" && (!c.Corta || len(c.Bloques[0].Filas) != maxFilas) {
			t.Error(c.Corta, len(c.Bloques[0].Filas))
		}
	}
	if len(ids) != 3 {
		t.Error(ids)
	}
}

func TestPartir(t *testing.T) {
	i := func(x string) Fila { return Fila{T: "igual", A: &x, B: &x} }
	l := Partir([]Fila{i("hostname SW"), agrega("ntp server 1"), i("!"), i("interface GigabitEthernet0/9"), cambia(" description a", " description b"), i("!"), {T: "quita", A: s("interface Vlan2")}, {T: "quita", A: s(" ip address x")}, i("line vty 0 4"), agrega(" transport input ssh")}, false)
	var r []string
	for _, b := range l {
		r = append(r, fmt.Sprintf("%s=%d", b.Nombre, len(b.Filas)))
	}
	if v := strings.Join(r, " "); v != "=1 interface GigabitEthernet0/9=1 interface Vlan2=2 line vty 0 4=1" {
		t.Error(v)
	}
	if l = Partir([]Fila{i(` "Cisco-IOS-XE-native:native": {`), i(`  "hostname": "x",`), cambia(`   "a": 1`, `   "a": 2`)}, true); len(l) != 1 || l[0].Nombre != "hostname" {
		t.Error(l)
	}
}

// B4 (1.16): el syslog no trae autenticación. Lo que solo dice él queda «sin comprobar» hasta que algo leído lo confirme (un
// respaldo con sus renglones, o la configuración vista antes y después).
func TestSoloSyslogSinComprobar(t *testing.T) {
	sin := func(l []Cambio) (r []string) {
		for _, c := range l {
			if c.SinComprobar {
				r = append(r, c.Tipo)
			}
		}
		return r
	}
	if r := sin(Unir(Fuentes{Configs: []Config{consola(10, "intruso")}})); fmt.Sprint(r) != "[sesion]" {
		t.Fatal("solo el syslog:", r)
	}
	if r := sin(Unir(Fuentes{Configs: []Config{consola(10, "ana")}, Vistos: []Visto{{"switch", a(-90)}, {"switch", a(30)}}})); len(r) != 0 {
		t.Fatal("vista antes y después:", r)
	}
	if r := sin(Unir(Fuentes{Configs: []Config{consola(10, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}})); fmt.Sprint(r) != "[sesion]" {
		t.Fatal("el respaldo confirma sus renglones, no que la sesión fuera de quien dice el syslog:", r)
	}
	if r := sin(Unir(Fuentes{Acciones: []Accion{desc("1", 10, "PC")}})); len(r) != 0 {
		t.Fatal("una acción de la Pi:", r)
	}
}
