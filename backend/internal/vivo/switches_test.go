package vivo

import (
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

// Contrato 1.12: otro switch se guarda aparte, con su fuente y sus métricas; lo del principal no cambia.
func TestOtroSwitchSeGuardaAparte(t *testing.T) {
	x := nuevo(t)
	var de []string
	x.v.avisos.TraficoDe = func(clave string, _ time.Time, _ []lectura.Puerto) { de = append(de, clave) }
	cpu, bps := 7.0, int64(10)
	x.manda("sw-sotano", lectura.DatosSwitch{CPU: &cpu, Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", EntradaBps: &bps, SalidaBps: &bps}}})
	f := x.v.Foto()
	if f.Switch != nil || f.Otros["sotano"].Datos == nil || f.Otros["sotano"].Datos.Puertos[0].Puerto != "Gi0/9" || !f.Otros["sotano"].Leido.Equal(x.ahora) {
		t.Fatalf("%+v", f.Otros)
	}
	if d, leido := f.DeSwitch("sotano"); d == nil || leido.IsZero() {
		t.Error("DeSwitch")
	}
	if d, _ := f.DeSwitch("otro"); d != nil {
		t.Error("no existe")
	}
	if !slices.Equal(de, []string{"sotano"}) || slices.Contains(x.av, "trafico") {
		t.Error(de, x.av)
	}
	if c := x.s.Claves(); !slices.Contains(c, "sw-sotano.cpu") || !slices.Contains(c, "sw-sotano.Gi0/9.entrada") || slices.Contains(c, "sw.cpu") {
		t.Error(c)
	}
	if !slices.ContainsFunc(x.v.Fuentes(), func(f Fuente) bool { return f.ID == "sw-sotano" }) {
		t.Error(x.v.Fuentes())
	}
	if _, err := x.lote("sw-ewc", lectura.DatosSwitch{}, ""); err == nil {
		t.Error("sw-ewc no es fuente")
	}
}

// Qué switch es un equipo del inventario: con uno solo de tipo switch, el principal (como siempre); con varios, por su IP fija contra la
// dirección de cada lectura. El syslog va a la carpeta de su clave y su salud sale de su lectura.
func TestClaveDeUnEquipoSwitch(t *testing.T) {
	ip := func(x string) *string { return &x }
	sw := func(n, i string) *inventario.Equipo {
		return &inventario.Equipo{Nombre: n, Tipo: "switch", Interfaces: []inventario.Interfaz{{ModoIP: "fija", IPEsperada: ip(i)}}}
	}
	hosts := map[string]string{"192.0.2.4": "switch", "192.0.2.50": "sotano"}
	for _, c := range []struct {
		e      *inventario.Equipo
		varios bool
		clave  string
	}{
		{sw("Switch", "192.0.2.99"), false, "switch"}, // uno solo: el principal, aunque su IP no case
		{sw("Switch", "192.0.2.4"), true, "switch"},
		{sw("Sótano", "192.0.2.50"), true, "sotano"},
		{sw("Bodega", "192.0.2.77"), true, ""}, // no se lee: de ninguno
	} {
		if k := claveDeEquipo(c.e, c.varios, hosts); k != c.clave {
			t.Error(c.e.Nombre, k)
		}
	}
	if n := emisorDe(sw("Sótano", "192.0.2.50"), true, hosts); n != "sotano" {
		t.Error(n)
	}
	if n := emisorDe(sw("Bodega", "192.0.2.77"), true, hosts); n != "bodega" {
		t.Error(n)
	}
	if n := emisorDe(sw("Switch", "192.0.2.99"), false, hosts); n != "switch" {
		t.Error(n)
	}
}

// Una cámara ONVIF: sus órdenes llevan lo de su flujo, y su versión pasa a quien la quiere (1.13).
func TestVersionDeUnaCamara(t *testing.T) {
	x := nuevo(t)
	var vistas []lectura.Version
	x.v.avisos.Version = func(l []lectura.Version) { vistas = append(vistas, l...) }
	x.manda(lectura.Camaras, []lectura.DatosCamara{{Flujo: "f", OK: true, Version: &lectura.Version{IP: "192.0.2.5", Modelo: "IPC-1", Fuente: lectura.PorONVIF, Leido: x.ahora}}})
	if len(vistas) != 1 || vistas[0].Modelo != "IPC-1" {
		t.Fatal(vistas)
	}
}
