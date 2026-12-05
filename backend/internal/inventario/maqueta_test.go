package inventario

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/migraciones"
)

func TestPonerRotulos(t *testing.T) {
	bd, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bd.Cerrar() })
	inv, err := Abrir(ctx, bd, bitacora.Nueva(bd, "", time.Now), time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	c := func(n string, a ...float64) Cuarto {
		return Cuarto{Nombre: n, Ancho: 1, Fondo: 1, Color: "#fff", Acostado: a}
	}
	if err := inv.Importar(ctx, yo, Importacion{Red: Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.71", Hasta: 80}, Diagrama: Diagrama{ID: Principal, Titulo: "x", Nodos: []Nodo{}, Grupos: []Grupo{}},
		Pisos: []Piso{{ID: "pb", Titulo: "PB", Cuartos: []Cuarto{c("Sala"), c("Baño"), c("Baño"), c("Cocina", 1, 2)}}, {ID: "p1", Titulo: "P1", Cuartos: []Cuarto{c("Sala")}}}}); err != nil {
		t.Fatal(err)
	}
	antes := inv.Foto()
	if n, mal, err := inv.PonerRotulos(ctx, yo, []Rotulo{{"pb", "Sala", []float64{5, 6}}, {"pb", "Oficina", []float64{1, 1}}, {"pb", "Baño", []float64{1, 1}}, {"p1", "Sala", []float64{1}}}); err != nil || n != 0 || len(mal) != 3 || !strings.Contains(strings.Join(mal, "|"), "hay 2") {
		t.Fatal(n, mal, err)
	}
	if !reflect.DeepEqual(antes.Pisos, inv.Foto().Pisos) {
		t.Fatal("escribió aunque no casaban")
	}
	for i, puestos := range []int{1, 0} { // repetirlo no cambia nada
		n, mal, err := inv.PonerRotulos(ctx, yo, []Rotulo{{"pb", "Sala", []float64{5, 6}}, {"pb", "Cocina", []float64{9, 9}}})
		if err != nil || n != puestos || len(mal) != 0 {
			t.Fatal(i, n, mal, err)
		}
	}
	p := inv.Foto().Pisos
	if !reflect.DeepEqual(p[0].Cuartos[0].Acostado, []float64{5, 6}) || !reflect.DeepEqual(p[0].Cuartos[3].Acostado, []float64{1, 2}) || p[1].Cuartos[0].Acostado != nil {
		t.Fatalf("%+v", p)
	}
	p[0].Cuartos[0].Acostado = nil
	if !reflect.DeepEqual(antes.Pisos[0].Cuartos[0], p[0].Cuartos[0]) {
		t.Error("cambió algo más", p[0].Cuartos[0])
	}
}
