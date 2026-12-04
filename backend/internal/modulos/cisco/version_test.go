package cisco

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const descr = "Cisco IOS Software, C0000 Software (C0000-UNIVERSALK9-M), Version 15.2(7)E10, RELEASE SOFTWARE (fc2)\r\nTechnical Support: http://ejemplo.invalid\r\nCompiled x"

func TestDeDescr(t *testing.T) {
	for d, q := range map[string][2]string{
		descr: {"Cisco IOS Software", "15.2(7)E10"},
		"Cisco IOS Software [Ejemplo], C9800-AP Software (C9800-AP-K9_IOSXE-UNIVERSALK9-M), Version 17.15.6, RELEASE SOFTWARE": {"Cisco IOS Software [Ejemplo]", "17.15.6"},
		"Linux equipo 6.1": {"Linux equipo 6.1", ""},
		"":                 {"", ""},
		"\x01\x02":         {"", ""},
		"X, Version " + strings.Repeat("9", 80) + ", y": {"", ""},
		"Algo\nVersion 1.2,":                            {"Algo", ""},
	} {
		if so, v := deDescr(d); so != q[0] || v != q[1] {
			t.Errorf("%q: %q %q", d, so, v)
		}
	}
}

func TestVersionDelSwitch(t *testing.T) {
	a, c := agente(t)
	ahora := time.Unix(1_800_000_000, 0)
	s := NuevoSwitch(c, func() time.Time { return ahora })
	s.Host = "192.0.2.2"
	lee := func() []lectura.Version {
		t.Helper()
		x, err := s.Leer(ctx, lectura.Ordenes{})
		if err != nil {
			t.Fatal(err)
		}
		return x.(lectura.DatosSwitch).Versiones
	}
	if l := lee(); len(l) != 0 {
		t.Fatal("sin permiso en la vista no se sabe, y la lectura sigue", l)
	}
	a.Poner(oidSysDescr+".0", descr)
	a.Poner(oidClase+".1", 3)
	a.Poner(oidClase+".2", 9)
	a.Poner(oidSerie+".1", "EJ0000001")
	a.Poner(oidSerie+".2", "otra")
	a.Poner(oidModelo+".1", "EJ-1")
	ahora = ahora.Add(10 * time.Minute)
	if l := lee(); len(l) != 0 {
		t.Fatal("insistió antes de una hora")
	}
	ahora = ahora.Add(time.Hour)
	q := []lectura.Version{{IP: "192.0.2.2", SO: "Cisco IOS Software", Version: "15.2(7)E10", Serie: "EJ0000001", Modelo: "EJ-1", Fuente: "snmp", Leido: ahora.UTC()}}
	if l := lee(); !reflect.DeepEqual(l, q) {
		t.Fatalf("%+v", l)
	}
	a.Poner(oidSysDescr+".0", strings.Replace(descr, "E10", "E11", 1))
	ahora = ahora.Add(5 * time.Hour)
	if l := lee(); !reflect.DeepEqual(l, q) {
		t.Fatal("cada 6 h, y mientras la de antes con su hora", l)
	}
	ahora = ahora.Add(2 * time.Hour)
	if l := lee(); l[0].Version != "15.2(7)E11" {
		t.Fatal(l)
	}
	a.Poner(oidClase+".2", 3) // una pila: no se sabe cuál es «la» serie
	ahora = ahora.Add(7 * time.Hour)
	if l := lee(); l[0].Serie != "" || l[0].Modelo != "" || l[0].Version == "" {
		t.Fatal(l)
	}
	ahora = ahora.Add(-400 * 24 * time.Hour) // la hora regresó: no se queda sin leer un año
	if l := lee(); !l[0].Leido.Equal(ahora) {
		t.Fatal(l)
	}
}

func TestVersionDelEWC(t *testing.T) {
	ap := `{"x:capwap-data":[
		{"wtp-mac":"00:00:5e:00:53:04","ip-addr":"192.0.2.4","device-detail":{"wtp-version":{"sw-version":"17.15.6.23"},"static-info":{"board-data":{"wtp-serial-num":"EJ0000004"},"ap-models":{"model":"EJ-AP"}}}},
		{"wtp-mac":"00:00:5e:00:53:05","ip-addr":"192.0.2.5","device-detail":{"wtp-version":{"sw-ver":{"version":17,"release":15,"maint":6,"build":23}}}},
		{"wtp-mac":"00:00:5e:00:53:06","ip-addr":"192.0.2.6"},
		{"wtp-mac":"00:00:5e:00:53:07","ip-addr":"no es","device-detail":{"wtp-version":{"sw-version":"1"}}}]}`
	for n, x := range map[string]struct {
		rutas map[string]string
		q     []string
	}{
		"todo": {map[string]string{"device-system-data": `{"x:device-system-data":{"software-version":"Cisco IOS Software [Ejemplo], C9800-AP Software, Version 17.15.6, RELEASE"}}`, "capwap-data": ap},
			[]string{"127.0.0.1 17.15.6  ", "192.0.2.4 17.15.6.23 EJ0000004 EJ-AP", "192.0.2.5 17.15.6.23  "}},
		"nada":     {map[string]string{}, nil},
		"ilegible": {map[string]string{"device-system-data": `[1]`, "capwap-data": `{"x":{"y":1}}`}, nil},
		"solo AP":  {map[string]string{"capwap-data": ap}, []string{"192.0.2.4 17.15.6.23 EJ0000004 EJ-AP", "192.0.2.5 17.15.6.23  "}},
	} {
		e, _ := ewcFalso(t, x.rutas)
		var l []string
		for _, v := range e.ver.mirar(context.Background(), time.Now(), e.versiones) {
			l = append(l, strings.Join([]string{v.IP, v.Version, v.Serie, v.Modelo}, " "))
		}
		if !reflect.DeepEqual(l, x.q) {
			t.Errorf("%s: %q", n, l)
		}
	}
}

// Si un día no se puede leer sysDescr, la versión no sale de otro lado: escrita distinto, sería un cambio que no pasó.
func TestVersionSoloDeSysDescr(t *testing.T) {
	a, c := agente(t)
	ahora := time.Unix(1_800_000_000, 0)
	s := NuevoSwitch(c, func() time.Time { return ahora })
	a.Poner(oidClase+".1", 3)
	a.Poner(".1.3.6.1.2.1.47.1.1.1.1.10.1", "15.2(7)E10a")
	a.Poner(oidSerie+".1", "EJ0000001")
	x, err := s.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	if l := x.(lectura.DatosSwitch).Versiones; len(l) != 1 || l[0].Version != "" || l[0].Serie != "EJ0000001" {
		t.Fatalf("%+v", l)
	}
}
