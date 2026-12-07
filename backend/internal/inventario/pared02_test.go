package inventario

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
)

func listaPisos(f *Foto) string {
	var l []string
	for _, p := range f.Pisos {
		l = append(l, p.ID+":"+p.Titulo)
	}
	return strings.Join(l, " ")
}

// 0.2, Pared desde cero: un piso vacío con nombre, orden y medidas; se edita, se reordena y se quita (sus equipos se quedan sin lugar).
func TestPisosDesdeCero(t *testing.T) {
	v, bit, _ := abrir(t)
	e := crear(t, v, "Cámara", 1) // en pb
	p, err := v.CrearPiso(ctx, yo, PisoNuevo{Titulo: "Planta alta", AnchoCm: 800, FondoCm: 1000})
	if err != nil || p.ID == "" || p.ID == "pb" || *p.AnchoCm != 800 || *p.FondoCm != 1000 || len(p.Cuartos) != 0 {
		t.Fatal(p, err)
	}
	if listaPisos(v.Foto()) != "pb:Planta baja "+p.ID+":Planta alta" {
		t.Fatal("al final si no se dice el orden:", listaPisos(v.Foto()))
	}
	cero := 0
	if _, err := v.EditarPiso(ctx, yo, p.ID, PisoNuevo{Titulo: "Arriba", Orden: &cero, AnchoCm: 900, FondoCm: 1000}); err != nil {
		t.Fatal(err)
	}
	if listaPisos(v.Foto()) != p.ID+":Arriba pb:Planta baja" {
		t.Fatal("los demás se recorren:", listaPisos(v.Foto()))
	}
	if _, err := v.EditarPiso(ctx, yo, "no-hay", PisoNuevo{Titulo: "x", AnchoCm: 100, FondoCm: 100}); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Fatal(err)
	}
	if err := v.QuitarPiso(ctx, yo, "pb"); err != nil {
		t.Fatal(err)
	}
	if listaPisos(v.Foto()) != p.ID+":Arriba" || v.Foto().Equipo(e.ID).Lugar != nil {
		t.Fatal("se quitó, y su equipo se quedó sin lugar", listaPisos(v.Foto()), v.Foto().Equipo(e.ID).Lugar)
	}
	for range 7 {
		if _, err := v.CrearPiso(ctx, yo, PisoNuevo{Titulo: "otro", AnchoCm: 100, FondoCm: 100}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.CrearPiso(ctx, yo, PisoNuevo{Titulo: "noveno", AnchoCm: 100, FondoCm: 100}); fallo.De(err) == nil || fallo.De(err).HTTP != 409 {
		t.Fatal("a lo más 8", err)
	}
	var rastro strings.Builder
	bit.Exportar(ctx, &rastro)
	if !strings.Contains(rastro.String(), "inventario: piso") {
		t.Fatal("queda en la bitácora", rastro.String())
	}
}

// Importar los pisos: reemplaza la geometría, conserva el fondo de los que siguen y deja sin lugar a los equipos de los que se van.
func TestImportarPisos(t *testing.T) {
	v, _, _ := abrir(t)
	e := crear(t, v, "Cámara", 1)
	if err := v.PonerFondo(ctx, yo, "pb", &Fondo{Tipo: "image/png", Bytes: 10, Cambiado: time.Unix(1_800_000_000, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
	nuevos := []Piso{{ID: "pb", Titulo: "Planta baja", AlturaCm: 260, Cuartos: []Cuarto{{Nombre: "Estancia", Ancho: 300, Fondo: 250}}}, {ID: "p1", Titulo: "Planta alta", AlturaCm: 260}}
	if err := v.ImportarPisos(ctx, yo, nuevos); err != nil {
		t.Fatal(err)
	}
	f := v.Foto()
	if len(f.Pisos) != 2 || f.Pisos[0].Fondo == nil || f.Pisos[0].Fondo.Bytes != 10 || len(f.Pisos[0].Cuartos) != 1 || f.Equipo(e.ID).Lugar == nil {
		t.Fatal("pb sigue con su fondo y su equipo", f.Pisos)
	}
	if err := v.ImportarPisos(ctx, yo, []Piso{{ID: "p1", Titulo: "Planta alta", AlturaCm: 260}}); err != nil {
		t.Fatal(err)
	}
	if f := v.Foto(); len(f.Pisos) != 1 || f.Equipo(e.ID).Lugar != nil {
		t.Fatal("pb se fue: su equipo se queda sin lugar", f.Pisos)
	}
	for _, malo := range [][]Piso{{{ID: "P B", Titulo: "x"}}, {{ID: "a", Titulo: ""}}, {{ID: "a", Titulo: "x"}, {ID: "a", Titulo: "y"}}} {
		if err := v.ImportarPisos(ctx, yo, malo); fallo.De(err) == nil || fallo.De(err).HTTP != 400 {
			t.Error(malo, err)
		}
	}
	if err := v.QuitarFondo(ctx, yo, "p1"); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Fatal("sin fondo que quitar", err)
	}
}
