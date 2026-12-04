package vivo

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const usuarioPC = "agente-0197a000000070008000000000000006"

// El agente de un equipo (1.14): solo cuenta lo de un usuario que sigue dado de alta, y es del equipo que dice la lista, no el lote.
func TestAgenteDeUnEquipo(t *testing.T) {
	x := nuevo(t)
	var vers []lectura.Version
	x.v.avisos.Version = func(l []lectura.Version) { vers = append(vers, l...) }
	lista := []lectura.AgenteOrden{{Usuario: usuarioPC, Equipo: id(6)}}
	x.v.Agentes = func() []lectura.AgenteOrden { return lista }
	if o := x.v.ordenes(); len(o.Agentes) != 1 || o.Agentes[0] != lista[0] {
		t.Fatal("las órdenes llevan la lista:", o.Agentes)
	}
	e := x.v.inv().Equipo(id(6))
	x.manda(lectura.Agentes, []lectura.DatosAgente{
		{Usuario: usuarioPC, Equipo: id(1), Leido: x.ahora, CPU: f64(5), SO: "Windows 11 Pro 10.0.26100", Servicios: []lectura.ServicioAgente{{Nombre: "sshd", Activo: true}}},
		{Usuario: "agente-0197a0000000700080000000000000ff", Equipo: id(6), Leido: x.ahora, CPU: f64(99)}, // de nadie
	})
	d, hay := x.v.Foto().Agente(e)
	if !hay || d.CPU == nil || *d.CPU != 5 || d.Equipo != id(6) {
		t.Fatal(d, hay)
	}
	if _, hay := x.v.Foto().Agente(x.v.inv().Equipo(id(1))); hay {
		t.Error("el equipo es el de la lista")
	}
	x.es(6, "ok")
	if len(vers) != 1 || vers[0].Fuente != lectura.PorAgente || vers[0].Equipo != id(6) || vers[0].SO != "Windows 11 Pro 10.0.26100" {
		t.Error("su sistema, por fuente agente:", vers)
	}

	// Un servicio vigilado que no corre: aviso. Uno que no se vigila no importa.
	vig := *e
	vig.Ficha.Servicios = []string{"sshd"}
	f, fu := x.v.Foto(), map[string]Fuente{lectura.Agentes: {Estado: "ok"}}
	if n := estadoDe(&vig, f, fu, x.ahora); n != "ok" {
		t.Error(n)
	}
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: x.ahora.Add(time.Minute), Servicios: []lectura.ServicioAgente{{Nombre: "sshd"}, {Nombre: "otro", Activo: true}}}})
	f = x.v.Foto()
	if n := estadoDe(&vig, f, fu, x.ahora); n != "aviso" {
		t.Error("sshd no corre:", n)
	}
	if n := estadoDe(e, f, fu, x.ahora); n != "ok" {
		t.Error("sin vigilar servicios:", n)
	}

	// Revocado: lo suyo deja de tomarse en el acto y lo que dijo se olvida.
	lista = nil
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: x.ahora, CPU: f64(7)}})
	if _, hay := x.v.Foto().Agente(e); hay {
		t.Error("revocado")
	}
}

// Se calla más de 10 min mientras se escucha: apagado (caído, o aviso si se apaga a propósito).
func TestAgenteCallado(t *testing.T) {
	x := nuevo(t)
	x.v.Agentes = func() []lectura.AgenteOrden { return []lectura.AgenteOrden{{Usuario: usuarioPC, Equipo: id(6)}} }
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: x.ahora, CPU: f64(1)}})
	x.es(6, "ok")
	ultimo := x.ahora
	for range 11 {
		x.ahora = x.ahora.Add(time.Minute)
		x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: ultimo, CPU: f64(1)}})
	}
	x.es(6, "caido")
	e := *x.v.inv().Equipo(id(6))
	e.Vigilancia.SeApagaAProposito = true
	if n := estadoDe(&e, x.v.Foto(), map[string]Fuente{lectura.Agentes: {Estado: "ok"}}, x.ahora); n != "aviso" {
		t.Error(n)
	}
}

// Revisión de 1.14: al reiniciarse el recolector o el broker llega un lote sin nada nuevo (Leido cero o viejo); no pisa lo último.
func TestAgenteReinicioNoLoTumba(t *testing.T) {
	x := nuevo(t)
	x.v.Agentes = func() []lectura.AgenteOrden { return []lectura.AgenteOrden{{Usuario: usuarioPC, Equipo: id(6)}} }
	for range 12 {
		x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: x.ahora, CPU: f64(1)}})
		x.ahora = x.ahora.Add(time.Minute)
	}
	x.es(6, "ok")
	ultimo := x.ahora.Add(-time.Minute)
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6)}}) // recién arrancado: aún no lo oye
	x.es(6, "ok")
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Equipo: id(6), Leido: ultimo.Add(-5 * time.Minute), Descartados: 4}})
	x.es(6, "ok")
	d, hay := x.v.Foto().Agente(x.v.inv().Equipo(id(6)))
	if !hay || !d.Leido.Equal(ultimo) || d.CPU == nil || d.Descartados != 4 {
		t.Fatalf("se queda lo último, con la cuenta nueva: %+v", d)
	}
}

// Revisión de 1.16: lo que llega con la credencial pendiente, o antes de su acuse, no cuenta; y lo que ya estaba en la foto de antes
// del acuse no se queda.
func TestAgenteSoloDespuesDelAcuse(t *testing.T) {
	x := nuevo(t)
	orden := lectura.AgenteOrden{Usuario: usuarioPC, Equipo: id(6), Pendiente: true}
	x.v.Agentes = func() []lectura.AgenteOrden { return []lectura.AgenteOrden{orden} }
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Leido: x.ahora, CPU: f64(5), Descartados: 1}})
	if d := x.v.Foto().Agentes[id(6)]; !d.Leido.IsZero() || d.CPU != nil || d.Descartados != 1 {
		t.Fatalf("pendiente: %+v", d)
	}
	viejo := x.ahora
	orden = lectura.AgenteOrden{Usuario: usuarioPC, Equipo: id(6)} // sin Desde: cuenta
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Leido: viejo, CPU: f64(5)}})
	if d := x.v.Foto().Agentes[id(6)]; d.CPU == nil {
		t.Fatalf("sin pendiente sí: %+v", d)
	}
	x.ahora = x.ahora.Add(time.Minute)
	orden = lectura.AgenteOrden{Usuario: usuarioPC, Equipo: id(6), Desde: x.ahora} // otra credencial, acusada ahora
	x.manda(lectura.Agentes, []lectura.DatosAgente{{Usuario: usuarioPC, Leido: viejo, CPU: f64(5)}})
	if d := x.v.Foto().Agentes[id(6)]; d.CPU != nil || !d.Leido.IsZero() {
		t.Fatalf("lo de antes del acuse se quedó: %+v", d)
	}
}
