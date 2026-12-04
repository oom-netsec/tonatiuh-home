package servidor

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/recolector"
)

// 1.21: Salud avisa (conector_cerca_tope) si la entrega más grande de un conector pasa de la mitad de su lecturaKb (512): 51 % sí,
// 49 % no.
func TestConectorCercaDelTope(t *testing.T) {
	b := nuevoBanco(t)
	k51, k49 := 262, 250 // de 512
	b.re.conectores = []recolector.EstadoConector{{ID: "cisco-ewc", Estado: "corre", Falta: []string{}, MayorKb: &k51}, {ID: "cisco-ios", Estado: "corre", Falta: []string{}, MayorKb: &k49}}
	var l []struct {
		Regla, Objeto string
		Textos        map[string]struct{ Clave string }
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/salud", rol: "lector"}, &l)
	var de []string
	for _, h := range l {
		if h.Regla == "conector_cerca_tope" {
			de = append(de, h.Objeto)
			if h.Textos["que"].Clave != "hallazgo.conector_cerca_tope.que" {
				t.Fatal(h)
			}
		}
	}
	if strings.Join(de, ",") != "cisco-ewc" {
		t.Fatal(de)
	}
}

// 1.21 (suite real de Frontend): los errores de fuente que son públicos por diseño viajan con su clave también para el lector: Bambu
// con la identidad rechazada dice «Vuelve a vincular la impresora» (error.bambu.rechazada), no «El equipo no contesta». Un error de
// red sigue tapado con el genérico.
func TestErrorPublicoDeFuenteConSuClave(t *testing.T) {
	b := nuevoBanco(t)
	fuente := func(rol string) api.Fuente {
		var l []api.Fuente
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/fuentes", rol: rol}, &l)
		for _, f := range l {
			if f.Id == lectura.Bambu {
				return f
			}
		}
		t.Fatal("sin la fuente bambu", l)
		return api.Fuente{}
	}
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Bambu, Cuando: b.ahora(), CadaS: 60, Error: bambu.ErrRechazada.Error()}); err != nil {
		t.Fatal(err)
	}
	f := fuente("lector")
	if f.Error == nil || *f.Error != bambu.ErrRechazada.Error() || f.Textos == nil || (*f.Textos)["error"].Clave != "error.bambu.rechazada" {
		t.Fatalf("rechazada para el lector: %+v", f)
	}
	b.pasa(time.Minute)
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Bambu, Cuando: b.ahora(), CadaS: 60, Error: "dial tcp 192.0.2.5:8883: connection refused"}); err != nil {
		t.Fatal(err)
	}
	if f = fuente("lector"); f.Error == nil || *f.Error != "El equipo no contesta" || f.Textos != nil {
		t.Fatalf("error de red para el lector: %+v", f)
	}
	if f = fuente("admin"); f.Error == nil || !strings.Contains(*f.Error, "192.0.2.5") {
		t.Fatalf("el admin ve el crudo: %+v", f)
	}
}
