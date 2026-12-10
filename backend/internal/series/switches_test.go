package series

import (
	"slices"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// What belongs to another switch is saved with its key («<key> <port>») and its metrics are sw-<key>.…; the main one's, as always.
func TestMetricsOfOtherSwitch(t *testing.T) {
	for keyName, unit := range map[string]string{"sw-sotano.cpu": "%", "sw-sotano.temperature": "°C", "sw-sotano.poe_w": "W", "sw-sotano.Gi0/9.poe_used_w": "W",
		"sw-sotano.Gi0/9.in": "bit/s", "sw-sotano.Te1/1/1.discards": "packets/h", "sw.Gi0/9.poe_used_w": "W", "sw.Gi0/9.in": "bit/s"} {
		if u, ok := Unit(keyName); !ok || u != unit {
			t.Error(keyName, u, ok)
		}
	}
	for _, keyName := range []string{"sw-ewc.cpu", "sw-switch.cpu", "sw-Sotano.cpu", "sw-sotano.Gi0/9.otra", "sw-sotano.Gi 0/9.in"} {
		if _, ok := Unit(keyName); ok {
			t.Error("doesn't exist:", keyName)
		}
	}
	if p, direction, ok := RatePort("sw-sotano.Gi0/9.in"); !ok || p != "sotano Gi0/9" || direction != "in" {
		t.Error(p, direction, ok)
	}
	s, _, _ := newOne(t)
	no := func(string) bool { return false }
	s.Switch(t0, []reading.Port{{Port: "Gi0/9", State: "up"}}, "", no)
	s.Switch(t0, []reading.Port{{Port: reading.InternalPort("sotano", "Gi0/9"), State: "up"}}, "", no)
	c := s.Keys()
	for _, k := range []string{"sw.Gi0/9.in", "sw-sotano.Gi0/9.in", "sw-sotano.Gi0/9.discards"} {
		if !slices.Contains(c, k) {
			t.Error(k, c)
		}
	}
	if err := s.Metrics(t0, map[string]float64{"sw-sotano.cpu": 7, "sw-sotano.Gi0/9.poe_used_w": 3}); err != nil {
		t.Error(err)
	}
}

// Two switches, an AP on a trunk and the link between them: a port with a CDP/LLDP neighbor doesn't locate MACs, as always. What is behind
// the link shows up on the other switch's edge port; the AP's clients, only over the Wi-Fi (there's no Wi-Fi reading here: they don't show up).
func TestTwoSwitchesAApInTrunkAndLink(t *testing.T) {
	no := func(string) bool { return false }
	s, _, _ := newOne(t)
	s.Name(func(c string) string { return map[string]string{"sotano": "Sótano"}[c] })
	pc, client := "00:00:5e:00:53:01", "00:00:5e:00:53:02"
	s.Switch(t0, []reading.Port{
		{Port: "Gi0/24", State: "up", Trunk: true, Neighbor: &reading.PortNeighbor{Name: "sotano"}, MACs: []reading.MACPort{{MAC: pc}, {MAC: client}}},
		{Port: "Gi0/5", State: "up", Trunk: true, Neighbor: &reading.PortNeighbor{Name: "AP Norte"}, MACs: []reading.MACPort{{MAC: client}}},
	}, "", no)
	s.Switch(t0, []reading.Port{
		{Port: reading.InternalPort("sotano", "Gi0/1"), State: "up", Trunk: true, Neighbor: &reading.PortNeighbor{Name: "switch"}, MACs: []reading.MACPort{{MAC: client}}},
		{Port: reading.InternalPort("sotano", "Gi0/9"), State: "up", MACs: []reading.MACPort{{MAC: pc}}},
	}, "", no)
	v := s.SeenAll()
	if v[pc].Where != "Sótano Gi0/9" {
		t.Error(v[pc])
	}
	if _, there := v[client]; there {
		t.Error("the AP's client isn't located by cable:", v[client])
	}
}
