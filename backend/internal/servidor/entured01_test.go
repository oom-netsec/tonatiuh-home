package servidor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	ouilista "tonatiuh/backend/internal/oui"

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
	for _, rol := range []string{"admin", "lector"} {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/observados", rol: rol}, &ob)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/red/observados", rol: "pared"}); w.Code != 403 {
		t.Fatal("la pared no ve las IP y MAC de la red", w.Code)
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

// 0.1: lo que vio el descubridor entra a «En tu red» y a por aprobar; el nombre que dijo el aparato gana; si no, el fabricante (OUI).
func TestFabricanteOUI(t *testing.T) {
	b := nuevoBanco(t)
	oui := filepath.Join(b.datos, "oui.txt")
	os.WriteFile(oui, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	b.s.OUI = ouilista.Nueva(oui)
	b.lote(lectura.Observados, lectura.DatosObservados{Equipos: []lectura.Observado{{IP: "192.0.2.40", MAC: "00:00:5e:00:53:a0", Nombre: "Laptop 1"}, {IP: "192.0.2.41", MAC: "00:00:5e:00:53:a1"}}}, 0)
	var ob []struct {
		Mac            string
		Fabricante     *string
		NombreSugerido *string
		Conectado      bool
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/observados", rol: "lector"}, &ob)
	n := map[string]string{}
	for _, x := range ob {
		if x.Fabricante == nil || *x.Fabricante != "Fabricante Ejemplo" || !x.Conectado {
			t.Errorf("%+v", x)
		}
		n[x.Mac] = *x.NombreSugerido
	}
	if n["00:00:5e:00:53:a0"] != "Laptop 1" || n["00:00:5e:00:53:a1"] != "Fabricante Ejemplo" {
		t.Fatal(n)
	}
	var pa []struct{ Mac, Donde string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/por-aprobar", rol: "lector"}, &pa)
	if len(pa) != 2 || pa[0].Donde != "en la red" {
		t.Fatal(pa)
	}
}
