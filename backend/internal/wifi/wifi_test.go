package wifi

import (
	"fmt"
	"reflect"
	"testing"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/paridad"
)

func TestVecinosIgualQueLaAppAnterior(t *testing.T) {
	canal := func(n int) *int { return &n }
	var v []lectura.Vecino
	for i := range 40 {
		c := []int{1, 6, 11, 3, 8, 36, 44}[i%7]
		b := "2.4 GHz"
		if c > 14 {
			b = "5 GHz"
		}
		v = append(v, lectura.Vecino{MAC: fmt.Sprintf("02:00:5e:00:%02x:%02x", i%5, i), SSID: "ajena", RSSI: -40 - i, AP: []string{"Norte", "Sur"}[i%2], Banda: b, Canal: c})
	}
	aps := []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{{Banda: "2.4 GHz", Canal: canal(6), Encendido: true}, {Banda: "5 GHz", Canal: canal(36), Encendido: true}}},
		{Nombre: "Sur", Radios: []lectura.Radio{{Banda: "2.4 GHz", Canal: canal(6), Encendido: true}}}, {Nombre: "Este", Radios: []lectura.Radio{{Banda: "2.4 GHz", Canal: canal(13), Encendido: true}}},
		{Nombre: "Apagado", Radios: []lectura.Radio{{Banda: "2.4 GHz", Canal: canal(1)}}}}
	nombres := map[string]string{"00:00:5e:00:53:fe": "Router"}
	var w struct {
		Vecinos []struct{ Mac, Propio string }
		Canales []struct {
			Banda        string
			Canal, Redes int
			Fuerte       int `json:"mas_fuerte"`
		}
		Sugerencias []struct {
			Ap       string
			Canal    int
			Sugerido *int
			Carga    map[int]int
		}
	}
	paridad.Python(t, "from catalyst import vecinos\nprint(json.dumps(vecinos.resumen(entra['v'], entra['aps'], entra['n'])))", map[string]any{"v": v, "aps": aps, "n": nombres}, &w)
	a, c, s := Vecinos(v, aps, nombres)
	if len(a) != len(w.Vecinos) || len(c) != len(w.Canales) || len(s) != len(w.Sugerencias) {
		t.Fatal(len(a), len(c), len(s))
	}
	for i, x := range a {
		p := ""
		if x.Propio != nil {
			p = *x.Propio
		}
		if x.MAC != w.Vecinos[i].Mac || p != w.Vecinos[i].Propio {
			t.Error(x, w.Vecinos[i])
		}
	}
	for i, x := range c {
		if y := w.Canales[i]; x != (Canal{y.Banda, y.Canal, y.Redes, y.Fuerte}) {
			t.Error(x, y)
		}
	}
	for _, x := range s {
		for _, y := range w.Sugerencias {
			if x.AP == y.Ap && (x.Canal != y.Canal || !reflect.DeepEqual(x.Sugerido, y.Sugerido) || !reflect.DeepEqual(x.Carga, y.Carga)) {
				t.Errorf("%+v %+v", x, y)
			}
		}
	}
}
