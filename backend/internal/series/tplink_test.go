package series

import (
	"testing"

	"tonatiuh/backend/internal/lectura"
)

func delTplink(_, ap string) bool { return ap == lectura.APTplink }
func delEWC(_, ap string) bool    { return ap != lectura.APTplink }

func tiposDe(ev []Evento, mac string) (r []string) {
	for _, e := range ev {
		if e.Objeto == mac {
			r = append(r, e.Tipo)
		}
	}
	return r
}

// Revisión de 1.19: cada fuente cierra solo lo suyo. La vuelta del TP-Link no da por idos a los del controlador (tampoco al arrancar
// con su lote primero) ni los estira; la del controlador no toca a los del TP-Link. Quien falta en una vuelta buena de su fuente, se fue.
func TestCadaFuenteCierraSoloLoSuyo(t *testing.T) {
	s, abrir, _ := nueva(t)
	norte := lectura.Cliente{MAC: "00:00:5e:00:53:01", AP: "Norte", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30}
	tp := lectura.Cliente{MAC: "00:00:5e:00:53:62", AP: lectura.APTplink, Banda: "5 GHz", RSSI: lectura.SinSenal, Mbps: 72}
	s.WiFi(t0, []lectura.Cliente{norte})
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	s = abrir() // el núcleo arranca y llega primero el lote del TP-Link, 12 min después
	if ev := s.WiFiDe(t0+720, []lectura.Cliente{tp}, delTplink); len(tiposDe(ev, norte.MAC)) != 0 || len(tiposDe(ev, tp.MAC)) == 0 {
		t.Fatalf("la vuelta del TP-Link tocó al del controlador: %+v", ev)
	}
	if ev := s.WiFiDe(t0+780, []lectura.Cliente{norte}, delEWC); len(tiposDe(ev, tp.MAC)) != 0 {
		t.Fatalf("la del controlador tocó al del TP-Link: %+v", ev)
	}
	if ev := s.WiFiDe(t0+720+900, []lectura.Cliente{}, delTplink); len(tiposDe(ev, tp.MAC)) != 1 || tiposDe(ev, tp.MAC)[0] != "desconecta" || len(tiposDe(ev, norte.MAC)) != 0 {
		t.Fatalf("quien falta en una vuelta buena del TP-Link: %+v", ev)
	}
	if ev := s.WiFiDe(t0+720+960, []lectura.Cliente{}, delEWC); len(tiposDe(ev, norte.MAC)) != 1 {
		t.Fatalf("quien falta en una vuelta del controlador: %+v", ev)
	}
}

// Los tramos del TP-Link van a su ritmo: lecturas cada 15 min son un solo tramo.
func TestTramoDelTplinkASuRitmo(t *testing.T) {
	s, _, _ := nueva(t)
	tp := lectura.Cliente{MAC: "00:00:5e:00:53:62", AP: lectura.APTplink, Banda: "5 GHz", RSSI: lectura.SinSenal, Mbps: 72}
	for i := range int64(4) {
		s.WiFiDe(t0+i*900, []lectura.Cliente{tp}, delTplink)
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	tr, err := s.DeCliente(ctx, tp.MAC, t0, t0+3600)
	if err != nil || len(tr) != 1 || tr[0].Desde != t0 || tr[0].Hasta != t0+2700 {
		t.Fatal(err, tr)
	}
}

// 1.20: Visto de una MAC, sin copiar todo el mapa; igual que en Vistos.
func TestVistoDeUna(t *testing.T) {
	s, _, _ := nueva(t)
	tp := lectura.Cliente{MAC: "00:00:5e:00:53:62", AP: lectura.APTplink, Banda: "5 GHz", RSSI: lectura.SinSenal}
	s.WiFiDe(t0, []lectura.Cliente{tp}, delTplink)
	s.Switch(t0+60, []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: "00:00:5e:00:53:63"}}}}, "", func(string) bool { return false })
	for _, m := range []string{tp.MAC, "00:00:5e:00:53:63"} {
		v, hay := s.Visto(m)
		if w := s.Vistos()[m]; !hay || v != w {
			t.Fatal(m, v, w)
		}
	}
	if v, hay := s.Visto(tp.MAC); v.Donde != lectura.ViaTplink || !hay {
		t.Fatal(v)
	}
	if _, hay := s.Visto("00:00:5e:00:53:99"); hay {
		t.Fatal("una que no se ha visto")
	}
}
