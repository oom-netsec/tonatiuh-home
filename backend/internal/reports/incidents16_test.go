package reports

import "testing"

// Minor: a trigger that has not ended (the port is still down) does not swallow incidents from hours later.
func TestWithoutEndNotAbsorbsOfAfter(t *testing.T) {
	end := int64(5000)
	d := []trigger{{ini: 1000, typ: "port", object: "Gi0/5"}, {ini: 1300, typ: "port", object: "Gi0/6", end: &end}, {ini: 20000, typ: "internet"}}
	g := groupBy(d)
	if len(g) != 2 || len(g[0].d) != 2 || g[1].d[0].typ != "internet" {
		t.Fatalf("%+v", g)
	}
}
