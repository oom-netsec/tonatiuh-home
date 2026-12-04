package servidor

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
)

// 0.1: «En tu red» enseña lo visto, esté o no en el inventario; «Aprobar todos» pasa lo pendiente con su nombre sugerido.
func TestEnTuRedYAprobarTodos(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	nuevo, viejo := "00:00:5e:00:53:80", "00:00:5e:00:53:81"
	b.lote(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{viejo: "192.0.2.81"}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: viejo}}}}}, 0)
	b.pasa(time.Hour)
	b.lote(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{nuevo: "192.0.2.80"}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: nuevo}, {MAC: mac(1)}}}}}, 0)
	var ob []struct {
		Ip, Mac        *string
		Fabricante     *string
		NombreSugerido *string
		VistoUltimo    time.Time
		Conectado      bool
		EnInventario   bool
	}
	for _, rol := range []string{"admin", "lector", "pared"} {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/observados", rol: rol}, &ob)
	}
	por := map[string]int{}
	for i, x := range ob {
		por[*x.Mac] = i
	}
	for _, m := range []string{nuevo, viejo, mac(1)} {
		if _, hay := por[m]; !hay {
			t.Fatal("falta", m, ob)
		}
	}
	if x := ob[por[nuevo]]; !x.Conectado || x.EnInventario || *x.Ip != "192.0.2.80" {
		t.Errorf("nuevo: %+v", x)
	}
	if x := ob[por[viejo]]; x.Conectado {
		t.Errorf("hace una hora que no se ve: %+v", x)
	}
	if x := ob[por[mac(1)]]; !x.EnInventario {
		t.Errorf("ya es del inventario: %+v", x)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/equipos/por-aprobar/todos", rol: "lector"}); w.Code != 403 {
		t.Fatal("solo admin", w.Code)
	}
	var pa []struct{ Mac string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/por-aprobar", rol: "lector"}, &pa)
	var r struct{ Aprobados int }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos/por-aprobar/todos", rol: "admin"}, &r)
	if r.Aprobados != len(pa) || len(pa) < 2 {
		t.Fatal(r, pa)
	}
	if b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/por-aprobar", rol: "lector"}, &pa); len(pa) != 0 {
		t.Fatal("quedó pendiente", pa)
	}
	if e := b.s.Inventario.Foto().DeMAC(nuevo); e == nil || e.Nombre == "" {
		t.Fatal("sin nombre", e)
	}
	if b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos/por-aprobar/todos", rol: "admin"}, &r); r.Aprobados != 0 {
		t.Fatal("sin pendientes son 0", r)
	}
	_ = ids
}
