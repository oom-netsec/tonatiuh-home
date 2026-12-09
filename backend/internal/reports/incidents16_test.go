package reports

import "testing"

// Menor: un disparador que no ha acabado (el puerto sigue abajo) no se traga los incidentes de horas después.
func TestWithoutEndNotAbsorbsOfAfter(t *testing.T) {
	end := int64(5000)
	d := []trigger{{ini: 1000, typ: "puerto", object: "Gi0/5"}, {ini: 1300, typ: "puerto", object: "Gi0/6", end: &end}, {ini: 20000, typ: "internet"}}
	g := groupBy(d)
	if len(g) != 2 || len(g[0].d) != 2 || g[1].d[0].typ != "internet" {
		t.Fatalf("%+v", g)
	}
}
