package informes

import "testing"

// Menor (1.16): un disparador que no ha acabado (el puerto sigue abajo) no se traga los incidentes de horas después.
func TestSinFinNoAbsorbeLoDeDespues(t *testing.T) {
	fin := int64(5000)
	d := []disparador{{ini: 1000, tipo: "puerto", objeto: "Gi0/5"}, {ini: 1300, tipo: "puerto", objeto: "Gi0/6", fin: &fin}, {ini: 20000, tipo: "internet"}}
	g := agrupar(d)
	if len(g) != 2 || len(g[0].d) != 2 || g[1].d[0].tipo != "internet" {
		t.Fatalf("%+v", g)
	}
}
