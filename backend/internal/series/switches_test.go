package series

import (
	"slices"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// Lo de otro switch se guarda con su clave («<clave> <puerto>») y sus métricas son sw-<clave>.…; lo del principal, igual que siempre.
func TestMetricsOfOtherSwitch(t *testing.T) {
	for keyName, unit := range map[string]string{"sw-sotano.cpu": "%", "sw-sotano.temperatura": "°C", "sw-sotano.poe_w": "W", "sw-sotano.Gi0/9.poe_uso_w": "W",
		"sw-sotano.Gi0/9.entrada": "bit/s", "sw-sotano.Te1/1/1.descartes": "paquetes/h", "sw.Gi0/9.poe_uso_w": "W", "sw.Gi0/9.entrada": "bit/s"} {
		if u, ok := Unit(keyName); !ok || u != unit {
			t.Error(keyName, u, ok)
		}
	}
	for _, keyName := range []string{"sw-ewc.cpu", "sw-switch.cpu", "sw-Sotano.cpu", "sw-sotano.Gi0/9.otra", "sw-sotano.Gi 0/9.entrada"} {
		if _, ok := Unit(keyName); ok {
			t.Error("no existe:", keyName)
		}
	}
	if p, direction, ok := RatePort("sw-sotano.Gi0/9.entrada"); !ok || p != "sotano Gi0/9" || direction != "entrada" {
		t.Error(p, direction, ok)
	}
	s, _, _ := newOne(t)
	not := func(string) bool { return false }
	s.Switch(t0, []reading.Port{{Port: "Gi0/9", State: "arriba"}}, "", not)
	s.Switch(t0, []reading.Port{{Port: reading.InternalPort("sotano", "Gi0/9"), State: "arriba"}}, "", not)
	c := s.Keys()
	for _, k := range []string{"sw.Gi0/9.entrada", "sw-sotano.Gi0/9.entrada", "sw-sotano.Gi0/9.descartes"} {
		if !slices.Contains(c, k) {
			t.Error(k, c)
		}
	}
	if err := s.Metrics(t0, map[string]float64{"sw-sotano.cpu": 7, "sw-sotano.Gi0/9.poe_uso_w": 3}); err != nil {
		t.Error(err)
	}
}

// Dos switches, un AP en troncal y el enlace entre ellos: un puerto con vecino CDP/LLDP no ubica MACs, como siempre. Lo de detrás del
// enlace sale en el puerto de orilla del otro switch; los clientes del AP, solo por el Wi-Fi (aquí no hay lectura del Wi-Fi: no salen).
func TestTwoSwitchesAApInTrunkAndLink(t *testing.T) {
	not := func(string) bool { return false }
	s, _, _ := newOne(t)
	s.Name(func(c string) string { return map[string]string{"sotano": "Sótano"}[c] })
	pc, client := "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	s.Switch(t0, []reading.Port{
		{Port: "Gi0/24", State: "arriba", Trunk: true, Neighbor: &reading.CDPNeighbor{Name: "sotano"}, MACs: []reading.MACPort{{MAC: pc}, {MAC: client}}},
		{Port: "Gi0/5", State: "arriba", Trunk: true, Neighbor: &reading.CDPNeighbor{Name: "AP Norte"}, MACs: []reading.MACPort{{MAC: client}}},
	}, "", not)
	s.Switch(t0, []reading.Port{
		{Port: reading.InternalPort("sotano", "Gi0/1"), State: "arriba", Trunk: true, Neighbor: &reading.CDPNeighbor{Name: "switch"}, MACs: []reading.MACPort{{MAC: client}}},
		{Port: reading.InternalPort("sotano", "Gi0/9"), State: "arriba", MACs: []reading.MACPort{{MAC: pc}}},
	}, "", not)
	v := s.SeenAll()
	if v[pc].Where != "Sótano Gi0/9" {
		t.Error(v[pc])
	}
	if _, there := v[client]; there {
		t.Error("el cliente del AP no se ubica por cable:", v[client])
	}
}
