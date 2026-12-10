package server

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/reading"
)

// Salud avisa (conector_cerca_tope) si la entrega más grande de un conector pasa de la mitad de su lecturaKb (512): 51 % sí,
// 49 % no.
func TestConnectorNearOfLimit(t *testing.T) {
	b := newBench(t)
	k51, k49 := 262, 250 // de 512
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ewc", State: "running", Missing: []string{}, LargestKb: &k51}, {ID: "cisco-ios", State: "running", Missing: []string{}, LargestKb: &k49}}
	var l []struct {
		Rule, Object string
		Texts        map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/operations/salud", role: "viewer"}, &l)
	var de []string
	for _, h := range l {
		if h.Rule == "connector_near_limit" {
			de = append(de, h.Object)
			if h.Texts["what"].Key != "finding.connector_near_limit.what" {
				t.Fatal(h)
			}
		}
	}
	if strings.Join(de, ",") != "cisco-ewc" {
		t.Fatal(de)
	}
}

// Los errores de fuente que son públicos por diseño viajan con su clave también para el lector: Bambu
// con la identidad rechazada dice «Vuelve a vincular la impresora» (error.bambu.rechazada), no «El equipo no contesta». Un error de
// red sigue tapado con el genérico.
func TestPublicErrorOfSourceWithItsKey(t *testing.T) {
	b := newBench(t)
	source := func(role string) api.Source {
		var l []api.Source
		b.good(req{method: "GET", rpath: "/api/v1/settings/fuentes", role: role}, &l)
		for _, f := range l {
			if f.Id == reading.Bambu {
				return f
			}
		}
		t.Fatal("sin la fuente bambu", l)
		return api.Source{}
	}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now(), EveryS: 60, Error: bambu.ErrRejected.Error()}); err != nil {
		t.Fatal(err)
	}
	f := source("viewer")
	if f.Error == nil || *f.Error != bambu.ErrRejected.Error() || f.Texts == nil || (*f.Texts)["error"].Key != "error.bambu.rejected" {
		t.Fatalf("rechazada para el lector: %+v", f)
	}
	b.passes(time.Minute)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now(), EveryS: 60, Error: "dial tcp 192.0.2.5:8883: connection refused"}); err != nil {
		t.Fatal(err)
	}
	if f = source("viewer"); f.Error == nil || *f.Error != "El equipo no contesta" || f.Texts != nil {
		t.Fatalf("error de red para el lector: %+v", f)
	}
	if f = source("admin"); f.Error == nil || !strings.Contains(*f.Error, "192.0.2.5") {
		t.Fatalf("el admin ve el crudo: %+v", f)
	}
}
