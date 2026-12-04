package lectura

import "testing"

func TestFuenteYClaveDeCadaSwitch(t *testing.T) {
	for _, c := range []struct{ clave, fuente string }{{"switch", "switch"}, {"sotano", "sw-sotano"}, {"sw-2", "sw-sw-2"}} {
		if f := FuenteSwitch(c.clave); f != c.fuente {
			t.Error(c.clave, f)
		}
		if k, ok := ClaveSwitch(c.fuente); !ok || k != c.clave {
			t.Error(c.fuente, k, ok)
		}
	}
	for _, f := range []string{"ewc", "sw-", "sw-Sotano", "sw-switch", "sw-ewc", "sw-a b", "switch2"} {
		if _, ok := ClaveSwitch(f); ok {
			t.Error("no es de un switch:", f)
		}
	}
	for _, c := range []string{"sotano", "s", "sw-2", "a23456789012345678901234"} {
		if !ClaveOtroSwitch(c) {
			t.Error("válida:", c)
		}
	}
	for _, c := range []string{"switch", "ewc", "", "2a", "Sotano", "a_b", "a234567890123456789012345", "a b"} {
		if ClaveOtroSwitch(c) {
			t.Error("no válida:", c)
		}
	}
}

func TestPuertoInternoDeCadaSwitch(t *testing.T) {
	for _, c := range []struct{ clave, puerto, interno string }{{"switch", "Gi0/9", "Gi0/9"}, {"sotano", "Gi0/9", "sotano Gi0/9"}, {"sw-2", "1:2", "sw-2 1:2"}} {
		if i := PuertoInterno(c.clave, c.puerto); i != c.interno {
			t.Error(c, i)
		}
		if k, p := SepararPuerto(c.interno); k != c.clave || p != c.puerto {
			t.Error(c, k, p)
		}
	}
}

func TestDeOtroSwitchSoloSiEsUnPuerto(t *testing.T) {
	if c, p, ok := DeOtroSwitch("sotano Gi0/9"); !ok || c != "sotano" || p != "Gi0/9" {
		t.Error(c, p, ok)
	}
	for _, x := range []string{"Gi0/9", "AP Norte · 2.4 GHz", "AP Norte", "00:00:5e:00:53:01", "switch Gi0/9", "sotano Gi0/9 x", "sotano "} {
		if _, _, ok := DeOtroSwitch(x); ok {
			t.Error(x)
		}
	}
}
