package respaldos

import (
	"context"
	"slices"
	"testing"

	"tonatiuh/backend/internal/lectura"
)

// Los demás switches con escritura se respaldan como el principal (1.12): con su clave, por el ejecutor, y su configuración se lee igual.
func TestOtroSwitchSeRespalda(t *testing.T) {
	x := nuevo(t)
	var pedidos []string
	x.r.Otros = func() []string { return []string{"sotano"} }
	x.r.DeOtro = func(clave, cual string) Fuente {
		return func(context.Context) ([]byte, error) {
			pedidos = append(pedidos, clave+" "+cual)
			return []byte(cfg), nil
		}
	}
	x.r.NombreOtro = func(c string) string { return "Sótano" }
	l, err := x.r.Lista(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l, func(e DeEquipo) bool { return e.ID == "sotano" })
	if i < 0 || l[i].Nombre != "Sótano" || !l[i].Automatico || !l[i].Arranque || l[i].Textos["nombre"].Clave != "respaldo.equipo.otro_switch" {
		t.Fatalf("%+v", l)
	}
	r, _, err := x.r.Tomar(ctx, "sotano", "boton", "jefe", "192.0.2.9")
	if err != nil || r.Tipo != "texto" || !slices.Contains(pedidos, "sotano corriendo") {
		t.Fatal(r, err, pedidos)
	}
	c, err := x.r.Config(ctx, "sotano", false, "")
	if err != nil || len(c.Renglones) == 0 {
		t.Fatal(err)
	}
	if _, _, err := x.r.Tomar(ctx, "bodega", "boton", "jefe", "192.0.2.9"); codigo(err) != 404 {
		t.Error("uno que no está no se respalda:", err)
	}
}

// Una clave de switch no puede chocar con un equipo de respaldos (revisión de 1.12).
func TestClavesReservadas(t *testing.T) {
	for _, e := range Equipos {
		if lectura.ClaveOtroSwitch(e.ID) {
			t.Error(e.ID)
		}
	}
}
