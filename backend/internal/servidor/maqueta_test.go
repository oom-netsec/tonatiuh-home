package servidor

import (
	"testing"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventario"
)

func TestMaqueta(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	for _, rol := range []string{"admin", "lector", "pared"} {
		var m api.Maqueta
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/casa/maqueta", rol: rol}, &m)
		if len(m.Pisos) != 1 || len(m.Pisos[0].Cuartos) != 2 || m.Terreno[0] != 455 || m.Terreno[1] != 1600 || len(m.Pisos[0].Cuartos[0].Poligono) != 5 || len(m.Pisos[0].Cuartos[1].Poligono) != 4 {
			t.Fatalf("%+v", m)
		}
		if p := m.Pisos[0]; p.Escalera == nil || p.Entrada == nil || p.Cuartos[1].Nota == nil || p.Cuartos[0].Abierto {
			t.Errorf("%+v", p)
		}
	}
	w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/casa/maqueta"})
	if w.Code != 401 || w.Header().Get("Cache-Control") != "no-store" {
		t.Error(w.Code, w.Header())
	}
}

func TestTipoDeCuarto(t *testing.T) {
	for _, c := range []struct {
		n, estilo, nota, tipo string
		abierto               bool
	}{{"Escalera", "", "", "escalera", false}, {"Pasillo de arriba", "", "", "pasillo", false}, {"Terraza", "pergola", "", "terraza", true}, {"Garage", "", "", "cochera", true}, {"Patio", "", "Sin techo", "cuarto", true}, {"Sala", "punteado", "", "cuarto", true}, {"Cocina", "", "antes jardín", "cuarto", false}} {
		if tipo, abierto := tipoCuarto(inventario.Cuarto{Nombre: c.n, Estilo: c.estilo, Nota: c.nota}); tipo != c.tipo || abierto != c.abierto {
			t.Error(c, tipo, abierto)
		}
	}
}
