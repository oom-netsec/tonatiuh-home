package vivo

import (
	"testing"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

// 1.17 y su revisión: el puerto del switch donde cuelga el TP-Link no va fijo: es el puerto de orilla (sin vecino CDP) donde se ve la
// MAC de un equipo vigente del inventario con la IP de tplink.url (por su IP fija o por la ARP); si no se deduce, el de tplink.puerto.
// Sin lectura del TP-Link, ninguno (nada de Gi0/3). Si se mueve, lo sigue; Desde dice desde cuándo vale lo deducido.
func TestPuertoDelTplink(t *testing.T) {
	x := nuevo(t)
	hp := mac(7) // la HP del inventario, con la IP fija 192.0.2.7
	sw := lectura.DatosSwitch{Puertos: []lectura.Puerto{
		{Puerto: "Gi0/1", Estado: "arriba", Vecino: &lectura.VecinoCDP{Nombre: "otro-switch"}, MACs: []lectura.MACPuerto{{MAC: hp}}}, // un enlace: no cuenta
		{Puerto: "Gi0/5", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: hp}, {MAC: mac(41)}}}}}
	x.manda(lectura.Switch, sw)
	if p := x.v.PuertoTplink(); p != "" {
		t.Fatal("sin lectura del TP-Link:", p)
	}
	x.manda(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.7", Clientes: []lectura.ClienteTplink{}})
	f := x.v.Foto()
	if p := x.v.PuertoTplink(); p != "Gi0/5" || f.TplinkMAC != hp || !f.TplinkDesde.Equal(x.ahora) {
		t.Fatal("por el inventario:", p, f.TplinkMAC, f.TplinkDesde)
	}
	desde := x.ahora
	x.ahora = x.ahora.Add(60e9)
	x.manda(lectura.Switch, sw)
	if f := x.v.Foto(); !f.TplinkDesde.Equal(desde) {
		t.Fatal("sin moverse cambió el desde:", f.TplinkDesde)
	}
	x.ahora = x.ahora.Add(60e9)
	x.manda(lectura.Switch, lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: hp}}}}})
	if f := x.v.Foto(); x.v.PuertoTplink() != "Gi0/9" || !f.TplinkDesde.Equal(x.ahora) {
		t.Fatal("movido:", x.v.PuertoTplink(), f.TplinkDesde)
	}
	extraño := mac(60) // en la ARP con la IP del TP-Link, pero no es del inventario: no cuenta
	x.manda(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.60", Clientes: []lectura.ClienteTplink{}})
	x.manda(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{extraño: "192.0.2.60"}, Puertos: []lectura.Puerto{{Puerto: "Gi0/7", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: extraño}}}}})
	if p := x.v.PuertoTplink(); p != "" {
		t.Fatal("con una MAC que no es del inventario:", p)
	}
	dhcp := mac(11) // del inventario, por DHCP: la ARP dice que tiene la IP
	x.manda(lectura.Switch, lectura.DatosSwitch{ARP: map[string]string{dhcp: "192.0.2.60"}, Puertos: []lectura.Puerto{{Puerto: "Gi0/8", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: dhcp}}}}})
	if p := x.v.PuertoTplink(); p != "Gi0/8" {
		t.Fatal("por la ARP de uno del inventario:", p)
	}
	x.manda(lectura.Tplink, lectura.DatosTplink{IP: "192.0.2.99", Puerto: "Gi0/11", Clientes: []lectura.ClienteTplink{}})
	if p := x.v.PuertoTplink(); p != "Gi0/11" {
		t.Fatal("el configurado:", p)
	}
}

// Un equipo retirado del inventario con la IP del TP-Link no cuenta.
func TestPuertoDelTplinkSinRetirados(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventario.Foto{Equipos: []*inventario.Equipo{{ID: "r", Etapa: inventario.Retirado, Interfaces: []inventario.Interfaz{{MAC: &m, IPEsperada: &ip}}}}}
	sw := &lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/4", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: m}}}}}
	if p, _ := deducirTplink(sw, &lectura.DatosTplink{IP: ip}, inv); p != "" {
		t.Fatal(p)
	}
	inv.Equipos[0].Etapa = inventario.EnUso
	if p, mm := deducirTplink(sw, &lectura.DatosTplink{IP: ip}, inv); p != "Gi0/4" || mm != m {
		t.Fatal(p, mm)
	}
}

// Revisión de 1.17: con el puerto de tplink.puerto (no se ve su MAC en el switch), el propio TP-Link sigue sin salir «vía TP-Link» si su
// MAC se conoce por el inventario.
func TestPuertoConfiguradoConLaMACDelInventario(t *testing.T) {
	m, ip := mac(50), "192.0.2.50"
	inv := &inventario.Foto{Equipos: []*inventario.Equipo{{ID: "tp", Etapa: inventario.EnUso, Interfaces: []inventario.Interfaz{{MAC: &m, IPEsperada: &ip}}}}}
	if p, mm := deducirTplink(&lectura.DatosSwitch{}, &lectura.DatosTplink{IP: ip, Puerto: "Gi0/11"}, inv); p != "Gi0/11" || mm != m {
		t.Fatal(p, mm)
	}
}
