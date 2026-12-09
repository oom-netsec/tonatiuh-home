package series

import (
	"testing"

	"tonatiuh/backend/internal/reading"
)

// 0.1: lo que ve el descubridor entra a los vistos «en la red»; lo que ya se veía por Wi-Fi o por el switch conserva dónde.
func TestDiscovered(t *testing.T) {
	s, open, _ := newOne(t)
	s.WiFi(t0, []reading.Client{{MAC: "00:00:5e:00:53:01", AP: "Norte", IP: "192.0.2.1"}})
	ev := s.Discovered(t0+60, []reading.Observed{{MAC: "00:00:5e:00:53:01", IP: "192.0.2.1"}, {MAC: "00:00:5e:00:53:02", IP: "192.0.2.2", Name: "Equipo 1"}})
	if len(ev) != 1 || ev[0].Object != "00:00:5e:00:53:02" {
		t.Fatal("solo el nuevo es noticia:", ev)
	}
	v := s.SeenAll()
	if x := v["00:00:5e:00:53:01"]; x.Where != "AP Norte" || x.Last != t0+60 {
		t.Fatal("conserva dónde; se estira la última vez:", x)
	}
	if x := v["00:00:5e:00:53:02"]; x.Where != InNetwork || x.IP != "192.0.2.2" || x.First != t0+60 {
		t.Fatal(x)
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if x := open().SeenAll()["00:00:5e:00:53:02"]; x.Where != InNetwork {
		t.Fatal("se guarda", x)
	}
	if ev := s.Discovered(t0+120, []reading.Observed{{MAC: "zz", IP: "192.0.2.3"}}); len(ev) != 0 || len(s.SeenAll()) != 2 {
		t.Fatal("una MAC inválida no entra")
	}
}
