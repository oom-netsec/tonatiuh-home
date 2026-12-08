package servidor

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
)

func (b *banco) recibir(fuente string, d any) lectura.Ordenes {
	b.t.Helper()
	j, _ := json.Marshal(d)
	o, err := b.v.Recibir(context.Background(), lectura.Lote{Fuente: fuente, Cuando: b.ahora(), CadaS: 30, Datos: j})
	if err != nil {
		b.t.Fatal(fuente, err)
	}
	return o
}

func (b *banco) fuenteSondas() (f struct {
	Estado string
	Nota   *string
	Textos map[string]struct{ Clave string }
}) {
	b.t.Helper()
	var l []json.RawMessage
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/fuentes", rol: "admin"}, &l)
	for _, x := range l {
		var y struct{ Id string }
		json.Unmarshal(x, &y)
		if y.Id == lectura.Sondas {
			json.Unmarshal(x, &f)
		}
	}
	return f
}

// 0.2: con el inventario vacío, sondas mide la puerta de enlace que reporta el descubridor; sin ella, ok con «nada que medir». Nunca
// «no se sabe». Con equipos en el inventario, como siempre.
func TestSondasSinInventario(t *testing.T) {
	b := nuevoBanco(t)
	if o := b.recibir(lectura.Sondas, []lectura.Sonda{}); len(o.Objetivos) != 0 {
		t.Fatal(o.Objetivos)
	}
	if f := b.fuenteSondas(); f.Estado != "ok" || f.Nota == nil || f.Textos["nota"].Clave != "fuente.sondas.nada" {
		t.Fatalf("%+v", f)
	}
	o := b.recibir(lectura.Observados, lectura.DatosObservados{Equipos: []lectura.Observado{}, Red: "192.0.2.0/24", Puerta: "192.0.2.1"})
	if len(o.Objetivos) != 1 || o.Objetivos[0] != (lectura.Objetivo{Equipo: lectura.SondaPuerta, IP: "192.0.2.1", Tipo: "ping"}) {
		t.Fatal(o.Objetivos)
	}
	b.recibir(lectura.Sondas, []lectura.Sonda{{Equipo: lectura.SondaPuerta, OK: true}})
	if f := b.fuenteSondas(); f.Estado != "ok" || f.Nota == nil || f.Textos["nota"].Clave != "fuente.sondas.puerta" {
		t.Fatalf("%+v", f)
	}
	b.llenar() // con equipos que vigilar, la puerta no se mide y no hay nota
	o = b.recibir(lectura.Observados, lectura.DatosObservados{Equipos: []lectura.Observado{}, Puerta: "192.0.2.1"})
	for _, x := range o.Objetivos {
		if x.Equipo == lectura.SondaPuerta {
			t.Fatal(o.Objetivos)
		}
	}
	if len(o.Objetivos) == 0 {
		t.Fatal("los del inventario")
	}
	b.recibir(lectura.Sondas, []lectura.Sonda{{Equipo: o.Objetivos[0].Equipo, OK: true}})
	if f := b.fuenteSondas(); f.Estado != "ok" || f.Nota != nil {
		t.Fatalf("%+v", f)
	}
}

// Una puerta de enlace que no contesta se ve: su pérdida y su latencia son métricas como las de cualquier objetivo, y la portada la
// cuenta como un equipo caído (con la misma marca de cambio «resumen»). La fuente sigue ok mientras la lectura funcione.
func TestPuertaCaidaSeVe(t *testing.T) {
	b := nuevoBanco(t)
	b.recibir(lectura.Observados, lectura.DatosObservados{Equipos: []lectura.Observado{}, Puerta: "192.0.2.1"})
	resumen := func() (r struct {
		Estado    string
		Problemas int
	}) {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa", rol: "admin"}, &r)
		return r
	}
	b.recibir(lectura.Sondas, []lectura.Sonda{{Equipo: lectura.SondaPuerta, OK: true, LatenciaMs: new(2.5)}})
	if r := resumen(); r.Estado != "ok" || r.Problemas != 0 {
		t.Fatalf("%+v", r)
	}
	b.mu.Lock()
	b.cambios = nil
	b.mu.Unlock()
	b.pasa(time.Minute)
	b.recibir(lectura.Sondas, []lectura.Sonda{{Equipo: lectura.SondaPuerta, OK: false, PerdidaPct: 100}})
	if r := resumen(); r.Estado != "caido" || r.Problemas != 1 {
		t.Fatalf("%+v", r)
	}
	b.mu.Lock()
	avisado := slices.Contains(b.cambios, "resumen")
	b.mu.Unlock()
	if !avisado {
		t.Fatal("sin aviso:", b.cambios)
	}
	if f := b.fuenteSondas(); f.Estado != "ok" {
		t.Fatalf("la fuente funciona: %+v", f)
	}
	var s struct{ Puntos []struct{ V *float64 } }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/net.puerta.perdida", rol: "admin"}, &s)
	if len(s.Puntos) == 0 || s.Puntos[len(s.Puntos)-1].V == nil || *s.Puntos[len(s.Puntos)-1].V != 100 {
		t.Fatalf("%+v", s)
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/net.puerta.latencia", rol: "admin"}, &s)
	if len(s.Puntos) == 0 {
		t.Fatal("latencia")
	}
	b.pasa(time.Minute)
	b.recibir(lectura.Sondas, []lectura.Sonda{{Equipo: lectura.SondaPuerta, OK: true}})
	if r := resumen(); r.Estado != "ok" || r.Problemas != 0 {
		t.Fatalf("volvió: %+v", r)
	}
}

// Audit 0.3: what syslog didn't store (from devices that aren't emitters, debug or over the limit) is said on its source.
func TestSyslogDiceLoQueNoGuardo(t *testing.T) {
	b := nuevoBanco(t)
	b.recibir(lectura.Syslog, lectura.DatosSyslog{Guardados: 5, Descartados: 2, Ajenos: 7})
	var l []struct {
		Id     string
		Nota   *string
		Textos map[string]struct {
			Clave string
			Datos map[string]any
		}
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/fuentes", rol: "lector"}, &l)
	for _, f := range l {
		if f.Id == lectura.Syslog && (f.Nota == nil || f.Textos["nota"].Clave != "fuente.syslog.descartados" || f.Textos["nota"].Datos["ajenos"] != float64(7)) {
			t.Fatalf("%+v", f)
		}
	}
	b.recibir(lectura.Syslog, lectura.DatosSyslog{Guardados: 6})
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/fuentes", rol: "lector"}, &l)
	for _, f := range l {
		if f.Id == lectura.Syslog && f.Nota != nil {
			t.Fatal("nothing dropped, no note:", *f.Nota)
		}
	}
}
