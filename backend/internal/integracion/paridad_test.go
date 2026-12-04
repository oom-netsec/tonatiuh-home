package integracion

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Paridad del paso 2 (conectores): con las mismas entradas, /ajustes/fuentes, el inventario y las acciones salen idénticos antes y
// después. Lo que depende del reloj o del azar (momentos, ids, mediciones) se enmascara; todo lo demás se compara byte por byte.
// PARIDAD_ESCRIBIR=1 rehace testdata/paridad con el código de hoy: solo antes de un cambio que no debe cambiar nada.

var (
	momento = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$`)
	uuid    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// varian: campos que dependen de cuándo se pidió (estado de las sondas, mediciones, edades).
var varian = map[string]bool{"ultimaBuena": true}

func enmascarar(x any) any {
	switch v := x.(type) {
	case map[string]any:
		for k, y := range v {
			if varian[k] {
				v[k] = "…"
			} else {
				v[k] = enmascarar(y)
			}
		}
	case []any:
		for i, y := range v {
			v[i] = enmascarar(y)
		}
	case string:
		if momento.MatchString(v) {
			return "<momento>"
		}
		if uuid.MatchString(v) {
			return "<id>"
		}
	}
	return x
}

func (c *casa) paridad() {
	c.t.Helper()
	for _, r := range []struct{ ruta, archivo string }{{"/ajustes/fuentes", "fuentes.json"}, {"/equipos", "equipos.json"}, {"/acciones", "acciones.json"}} {
		k, d := c.pedir("GET", r.ruta, "admin", nil, nil)
		if k != 200 {
			c.t.Fatalf("%s: %d %s", r.ruta, k, d)
		}
		var x any
		if err := json.Unmarshal(d, &x); err != nil {
			c.t.Fatal(r.ruta, err)
		}
		if l, ok := x.([]any); ok && r.archivo == "fuentes.json" { // el orden de las fuentes es el de llegada
			slices.SortFunc(l, func(a, b any) int {
				return strings.Compare(a.(map[string]any)["id"].(string), b.(map[string]any)["id"].(string))
			})
		}
		hoy, _ := json.MarshalIndent(enmascarar(x), "", " ")
		hoy = append(hoy, '\n')
		dorado := filepath.Join("testdata", "paridad", r.archivo)
		if os.Getenv("PARIDAD_ESCRIBIR") == "1" {
			os.MkdirAll(filepath.Dir(dorado), 0o755)
			if err := os.WriteFile(dorado, hoy, 0o644); err != nil {
				c.t.Fatal(err)
			}
			continue
		}
		antes, err := os.ReadFile(dorado)
		if err != nil {
			c.t.Fatal(err)
		}
		if !bytes.Equal(antes, hoy) {
			c.t.Errorf("%s cambió:\n--- antes\n%s\n--- ahora\n%s", r.ruta, antes, hoy)
		}
	}
}

// conectores: de punta a punta, lo que dice el recolector de verdad llega a la API (con mayorKb, con lo que se fijan los topes).
func (c *casa) conectores() {
	c.t.Helper()
	c.hasta("ver los conectores", 20*time.Second, func() bool {
		k, d := c.pedir("GET", "/ajustes/conectores", "lector", nil, nil)
		var l []struct {
			Id, Estado string
			MayorKb    *int
		}
		if k != 200 || json.Unmarshal(d, &l) != nil {
			return false
		}
		e := map[string]string{}
		for _, x := range l {
			e[x.Id] = x.Estado
			if x.Id == "cisco-ios" && (x.MayorKb == nil || *x.MayorKb < 1) {
				return false
			}
		}
		return e["cisco-ios"] == "ok" && e["cisco-ewc"] == "ok" && e["github"] == "ok" && e["velocidad"] == "apagado" && e["bambu"] == "apagado"
	})
}
