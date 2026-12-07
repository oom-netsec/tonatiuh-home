package servidor

import (
	"context"
	"encoding/json"
	"testing"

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
