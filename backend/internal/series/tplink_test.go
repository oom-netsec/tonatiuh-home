package series

import (
	"testing"

	"tonatiuh/backend/internal/reading"
)

func fromTplink(_, ap string) bool { return ap == reading.APTplink }
func fromEWC(_, ap string) bool    { return ap != reading.APTplink }

func typesOf(ev []Event, mac string) (r []string) {
	for _, e := range ev {
		if e.Object == mac {
			r = append(r, e.Type)
		}
	}
	return r
}

// Cada fuente cierra solo lo suyo. La vuelta del TP-Link no da por idos a los del controlador (tampoco al arrancar
// con su lote primero) ni los estira; la del controlador no toca a los del TP-Link. Quien falta en una vuelta buena de su fuente, se fue.
func TestEverySourceClosesOnlyIts(t *testing.T) {
	s, open, _ := newOne(t)
	north := reading.Client{MAC: "00:00:5e:00:53:01", AP: "Norte", Band: "5 GHz", Channel: 36, RSSI: -50, SNR: 30}
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal, Mbps: 72}
	s.WiFi(t0, []reading.Client{north})
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	s = open() // el núcleo arranca y llega primero el lote del TP-Link, 12 min después
	if ev := s.WiFiOf(t0+720, []reading.Client{tp}, fromTplink); len(typesOf(ev, north.MAC)) != 0 || len(typesOf(ev, tp.MAC)) == 0 {
		t.Fatalf("la vuelta del TP-Link tocó al del controlador: %+v", ev)
	}
	if ev := s.WiFiOf(t0+780, []reading.Client{north}, fromEWC); len(typesOf(ev, tp.MAC)) != 0 {
		t.Fatalf("la del controlador tocó al del TP-Link: %+v", ev)
	}
	if ev := s.WiFiOf(t0+720+900, []reading.Client{}, fromTplink); len(typesOf(ev, tp.MAC)) != 1 || typesOf(ev, tp.MAC)[0] != "desconecta" || len(typesOf(ev, north.MAC)) != 0 {
		t.Fatalf("quien falta en una vuelta buena del TP-Link: %+v", ev)
	}
	if ev := s.WiFiOf(t0+720+960, []reading.Client{}, fromEWC); len(typesOf(ev, north.MAC)) != 1 {
		t.Fatalf("quien falta en una vuelta del controlador: %+v", ev)
	}
}

// Los tramos del TP-Link van a su ritmo: lecturas cada 15 min son un solo tramo.
func TestSegmentOfTplinkToItsRate(t *testing.T) {
	s, _, _ := newOne(t)
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal, Mbps: 72}
	for i := range int64(4) {
		s.WiFiOf(t0+i*900, []reading.Client{tp}, fromTplink)
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	tr, err := s.FromClient(ctx, tp.MAC, t0, t0+3600)
	if err != nil || len(tr) != 1 || tr[0].Since != t0 || tr[0].Until != t0+2700 {
		t.Fatal(err, tr)
	}
}

// Visto de una MAC, sin copiar todo el mapa; igual que en Vistos.
func TestSeenOfA(t *testing.T) {
	s, _, _ := newOne(t)
	tp := reading.Client{MAC: "00:00:5e:00:53:62", AP: reading.APTplink, Band: "5 GHz", RSSI: reading.NoSignal}
	s.WiFiOf(t0, []reading.Client{tp}, fromTplink)
	s.Switch(t0+60, []reading.Port{{Port: "Gi0/9", State: "arriba", MACs: []reading.MACPort{{MAC: "00:00:5e:00:53:63"}}}}, "", func(string) bool { return false })
	for _, m := range []string{tp.MAC, "00:00:5e:00:53:63"} {
		v, there := s.Seen(m)
		if w := s.SeenAll()[m]; !there || v != w {
			t.Fatal(m, v, w)
		}
	}
	if v, there := s.Seen(tp.MAC); v.Where != reading.ViaTplink || !there {
		t.Fatal(v)
	}
	if _, there := s.Seen("00:00:5e:00:53:99"); there {
		t.Fatal("una que no se ha visto")
	}
}
