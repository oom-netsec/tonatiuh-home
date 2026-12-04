package series

import (
	"slices"
	"testing"

	"tonatiuh/backend/internal/lectura"
)

// Contrato 1.12: lo de otro switch se guarda con su clave («<clave> <puerto>») y sus métricas son sw-<clave>.…; lo del principal, igual que siempre.
func TestMetricasDeOtroSwitch(t *testing.T) {
	for clave, unidad := range map[string]string{"sw-sotano.cpu": "%", "sw-sotano.temperatura": "°C", "sw-sotano.poe_w": "W", "sw-sotano.Gi0/9.poe_uso_w": "W",
		"sw-sotano.Gi0/9.entrada": "bit/s", "sw-sotano.Te1/1/1.descartes": "paquetes/h", "sw.Gi0/9.poe_uso_w": "W", "sw.Gi0/9.entrada": "bit/s"} {
		if u, ok := Unidad(clave); !ok || u != unidad {
			t.Error(clave, u, ok)
		}
	}
	for _, clave := range []string{"sw-ewc.cpu", "sw-switch.cpu", "sw-Sotano.cpu", "sw-sotano.Gi0/9.otra", "sw-sotano.Gi 0/9.entrada"} {
		if _, ok := Unidad(clave); ok {
			t.Error("no existe:", clave)
		}
	}
	if p, sentido, ok := PuertoDeTasa("sw-sotano.Gi0/9.entrada"); !ok || p != "sotano Gi0/9" || sentido != "entrada" {
		t.Error(p, sentido, ok)
	}
	s, _, _ := nueva(t)
	no := func(string) bool { return false }
	s.Switch(t0, []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba"}}, "", no)
	s.Switch(t0, []lectura.Puerto{{Puerto: lectura.PuertoInterno("sotano", "Gi0/9"), Estado: "arriba"}}, "", no)
	c := s.Claves()
	for _, k := range []string{"sw.Gi0/9.entrada", "sw-sotano.Gi0/9.entrada", "sw-sotano.Gi0/9.descartes"} {
		if !slices.Contains(c, k) {
			t.Error(k, c)
		}
	}
	if err := s.Metricas(t0, map[string]float64{"sw-sotano.cpu": 7, "sw-sotano.Gi0/9.poe_uso_w": 3}); err != nil {
		t.Error(err)
	}
}

// Dos switches, un AP en troncal y el enlace entre ellos: un puerto con vecino CDP/LLDP no ubica MACs, como siempre. Lo de detrás del
// enlace sale en el puerto de orilla del otro switch; los clientes del AP, solo por el Wi-Fi (aquí no hay lectura del Wi-Fi: no salen).
func TestDosSwitchesUnAPEnTroncalYElEnlace(t *testing.T) {
	no := func(string) bool { return false }
	s, _, _ := nueva(t)
	s.Nombrar(func(c string) string { return map[string]string{"sotano": "Sótano"}[c] })
	pc, cliente := "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	s.Switch(t0, []lectura.Puerto{
		{Puerto: "Gi0/24", Estado: "arriba", Troncal: true, Vecino: &lectura.VecinoCDP{Nombre: "sotano"}, MACs: []lectura.MACPuerto{{MAC: pc}, {MAC: cliente}}},
		{Puerto: "Gi0/5", Estado: "arriba", Troncal: true, Vecino: &lectura.VecinoCDP{Nombre: "AP Norte"}, MACs: []lectura.MACPuerto{{MAC: cliente}}},
	}, "", no)
	s.Switch(t0, []lectura.Puerto{
		{Puerto: lectura.PuertoInterno("sotano", "Gi0/1"), Estado: "arriba", Troncal: true, Vecino: &lectura.VecinoCDP{Nombre: "switch"}, MACs: []lectura.MACPuerto{{MAC: cliente}}},
		{Puerto: lectura.PuertoInterno("sotano", "Gi0/9"), Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: pc}}},
	}, "", no)
	v := s.Vistos()
	if v[pc].Donde != "Sótano Gi0/9" {
		t.Error(v[pc])
	}
	if _, hay := v[cliente]; hay {
		t.Error("el cliente del AP no se ubica por cable:", v[cliente])
	}
}
