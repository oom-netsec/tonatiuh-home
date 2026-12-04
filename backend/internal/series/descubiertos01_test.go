package series

import (
	"testing"

	"tonatiuh/backend/internal/lectura"
)

// 0.1: lo que ve el descubridor entra a los vistos «en la red»; lo que ya se veía por Wi-Fi o por el switch conserva dónde.
func TestDescubiertos(t *testing.T) {
	s, abrir, _ := nueva(t)
	s.WiFi(t0, []lectura.Cliente{{MAC: "00:00:5e:00:53:01", AP: "Norte", IP: "192.0.2.1"}})
	ev := s.Descubiertos(t0+60, []lectura.Observado{{MAC: "00:00:5e:00:53:01", IP: "192.0.2.1"}, {MAC: "00:00:5e:00:53:02", IP: "192.0.2.2", Nombre: "Laptop 1"}})
	if len(ev) != 1 || ev[0].Objeto != "00:00:5e:00:53:02" {
		t.Fatal("solo el nuevo es noticia:", ev)
	}
	v := s.Vistos()
	if x := v["00:00:5e:00:53:01"]; x.Donde != "AP Norte" || x.Ultima != t0+60 {
		t.Fatal("conserva dónde; se estira la última vez:", x)
	}
	if x := v["00:00:5e:00:53:02"]; x.Donde != EnLaRed || x.IP != "192.0.2.2" || x.Primera != t0+60 {
		t.Fatal(x)
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if x := abrir().Vistos()["00:00:5e:00:53:02"]; x.Donde != EnLaRed {
		t.Fatal("se guarda", x)
	}
	if ev := s.Descubiertos(t0+120, []lectura.Observado{{MAC: "zz", IP: "192.0.2.3"}}); len(ev) != 0 || len(s.Vistos()) != 2 {
		t.Fatal("una MAC inválida no entra")
	}
}
