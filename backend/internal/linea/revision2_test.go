package linea

import (
	"testing"
)

func fallida(a Accion) Accion { a.Fallo = true; return a }

// 6. Nunca a una persona si hay más de un candidato o el renglón no lo prueba.
func TestSinAtribucionFalsa(t *testing.T) {
	de := func(a Accion, quien string) Accion { a.Quien = quien; return a }
	puerto := func(id, acc string, min float64, quien string) Accion {
		antes, despues := "arriba", "apagado"
		if acc == "prender" {
			antes, despues = despues, antes
		}
		return Accion{ID: id, Accion: acc, Puerto: "Gi0/9", Antes: antes, Despues: despues, Quien: quien, Desde: "192.0.2.9", Inicio: a(min), Fin: a(min + .05)}
	}
	pi := []string{"192.0.2.61"}
	for nombre, c := range map[string]struct {
		f      Fuentes
		quiero string
	}{
		"SNMP desde otra dirección":      {Fuentes{Pi: pi, Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{{Equipo: "switch", Cuando: a(10), Quien: s("snmp"), Desde: s("192.0.2.99"), SNMP: true}}}, "accion:Descripción en Gi0/9 [jefe] 1b ?bloques | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"no se sabe cuál es el servidor": {Fuentes{Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{{Equipo: "switch", Cuando: a(10), Quien: s("snmp"), Desde: s("192.0.2.61"), SNMP: true}}}, "accion:Descripción en Gi0/9 [jefe] 1b ?bloques | sesion:Alguien tocó la configuración ?quien ?bloques"},
		"dos personas en un puerto":      {Fuentes{Pi: pi, Acciones: []Accion{desc("1", 10, "PC"), de(Accion{ID: "2", Accion: "vlan", Puerto: "Gi0/9", Antes: "1", Despues: "10", Inicio: a(20), Fin: a(20)}, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC"), agrega(" switchport access vlan 10")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | accion:VLAN en Gi0/9 [ana] 1b ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"la misma persona, dos veces":    {Fuentes{Pi: pi, Acciones: []Accion{desc("1", 10, "PC"), de(Accion{ID: "2", Accion: "vlan", Puerto: "Gi0/9", Antes: "1", Despues: "10", Inicio: a(20), Fin: a(20)}, "jefe")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC"), agrega(" switchport access vlan 10")))}}, "renglones:Cambió Gi0/9, por jefe [jefe] 1b AB | accion:VLAN en Gi0/9 [jefe] 1b ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"apagado por consola después":    {Fuentes{Pi: pi, Acciones: []Accion{puerto("1", "apagar", 10, "jefe"), puerto("2", "prender", 20, "jefe")}, Configs: []Config{consola(30, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Prender en Gi0/9 [jefe] 1b ?bloques | accion:Apagar en Gi0/9 [jefe] 1b ?bloques"},
		"una acción que ya no manda":     {Fuentes{Pi: pi, Acciones: []Accion{puerto("1", "apagar", 10, "jefe"), puerto("2", "prender", 20, "jefe")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; hay un candidato, sin probar 1b AB ?quien | accion:Prender en Gi0/9 [jefe] 1b ?bloques | accion:Apagar en Gi0/9 [jefe] 1b ?bloques"},
		"la acción y una sesión":         {Fuentes{Pi: pi, Acciones: []Accion{desc("1", 10, "PC")}, Configs: []Config{consola(20, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC")))}}, "renglones:Cambió Gi0/9; pudo ser uno de 2 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques | accion:Descripción en Gi0/9 [jefe] 1b ?bloques"},
		"una que falló pudo escribir":    {Fuentes{Pi: pi, Acciones: []Accion{fallida(desc("1", 10, ""))}, Configs: []Config{{Equipo: "switch", Cuando: a(10), Quien: s("snmp"), Desde: s("192.0.2.61"), SNMP: true}}, Respaldos: []Respaldo{respaldo(60, gi(9, cambia(" description libre", " description PC")))}}, "renglones:Cambió Gi0/9; hay un candidato, sin probar 1b AB ?quien | accion:Descripción en Gi0/9, que no acabó bien [jefe] ?bloques"},
		"falta leer mensajes viejos":     {Fuentes{Pi: pi, LeidoDesde: a(30), Configs: []Config{consola(40, "ana")}, Respaldos: []Respaldo{respaldo(60, gi(9, agrega(" shutdown")))}}, "renglones:Cambió Gi0/9; no se sabe quién 1b AB ?quien | sesion:Alguien tocó la configuración ?quien ?bloques"},
	} {
		if v := ver(Unir(c.f)); v != c.quiero {
			t.Errorf("%s:\n  %s\n  %s", nombre, v, c.quiero)
		}
	}
}
