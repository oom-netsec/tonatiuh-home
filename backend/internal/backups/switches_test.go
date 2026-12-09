package backups

import (
	"context"
	"slices"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// Los demás switches con escritura se respaldan como el principal: con su clave, por el ejecutor, y su configuración se lee igual.
func TestOtherSwitchBacks_up(t *testing.T) {
	x := newer(t)
	var requests []string
	x.r.Others = func() []string { return []string{"sotano"} }
	x.r.FromOther = func(keyName, which string) Source {
		return func(context.Context) ([]byte, error) {
			requests = append(requests, keyName+" "+which)
			return []byte(cfg), nil
		}
	}
	x.r.OtherName = func(c string) string { return "Sótano" }
	l, err := x.r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l, func(e FromDevice) bool { return e.ID == "sotano" })
	if i < 0 || l[i].Name != "Sótano" || !l[i].Automatic || !l[i].Start || l[i].Texts["nombre"].Key != "respaldo.equipo.otro_switch" {
		t.Fatalf("%+v", l)
	}
	r, _, err := x.r.Take(ctx, "sotano", "boton", "jefe", "192.0.2.9")
	if err != nil || r.Type != "texto" || !slices.Contains(requests, "sotano corriendo") {
		t.Fatal(r, err, requests)
	}
	c, err := x.r.Config(ctx, "sotano", false, "")
	if err != nil || len(c.Lines) == 0 {
		t.Fatal(err)
	}
	if _, _, err := x.r.Take(ctx, "bodega", "boton", "jefe", "192.0.2.9"); code(err) != 404 {
		t.Error("uno que no está no se respalda:", err)
	}
}

// Una clave de switch no puede chocar con un equipo de respaldos.
func TestReservedKeys(t *testing.T) {
	for _, e := range Devices {
		if reading.OtherSwitchKey(e.ID) {
			t.Error(e.ID)
		}
	}
}
