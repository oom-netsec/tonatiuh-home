package inventario

import (
	"context"
	"encoding/json"
	"fmt"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
)

// Rotulo de un cuarto en la versión acostada.
type Rotulo struct {
	Piso, Cuarto string
	Lugar        []float64
}

// PonerRotulos rellena, y solo rellena, dónde va el nombre acostado de los cuartos que no lo tienen. Si alguno no casa con un cuarto, y uno solo, no se
// escribe nada: se dice cuáles. Repetirlo no cambia nada.
func (v *Inventario) PonerRotulos(ctx context.Context, a Actor, l []Rotulo) (puestos int, mal []string, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var nueva *Foto
	err = v.b.Tx(ctx, func(tx base.Consultor) error {
		f, err := leerFoto(ctx, tx)
		if err != nil {
			return err
		}
		tocados := map[int]bool{}
		for _, r := range l {
			var en *Cuarto
			piso, n := 0, 0
			for i := range f.Pisos {
				for j := range f.Pisos[i].Cuartos {
					if c := &f.Pisos[i].Cuartos[j]; f.Pisos[i].ID == r.Piso && c.Nombre == r.Cuarto {
						en, piso = c, i
						n++
					}
				}
			}
			switch {
			case len(r.Lugar) != 2 || !finito(r.Lugar...):
				mal = append(mal, fmt.Sprintf("%s/%s: no es un lugar", r.Piso, r.Cuarto))
			case n == 0:
				mal = append(mal, fmt.Sprintf("%s/%s: no hay un cuarto así", r.Piso, r.Cuarto))
			case n > 1:
				mal = append(mal, fmt.Sprintf("%s/%s: hay %d con ese nombre", r.Piso, r.Cuarto, n))
			case len(en.Acostado) == 0:
				en.Acostado = r.Lugar
				tocados[piso] = true
				puestos++
			}
		}
		if len(mal) > 0 || puestos == 0 {
			puestos = 0
			return nil
		}
		for i := range tocados {
			j, err := json.Marshal(f.Pisos[i].Cuartos)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE pisos SET cuartos = ? WHERE id = ?", string(j), f.Pisos[i].ID); err != nil {
				return err
			}
		}
		if nueva, err = leerFoto(ctx, tx); err != nil {
			return err
		}
		return v.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: a.Quien, Desde: a.Desde, Que: "maqueta: rótulos acostados", OK: true, Detalle: fmt.Sprintf("%d puestos", puestos)})
	})
	if err == nil && nueva != nil {
		v.foto.Store(nueva)
	}
	return puestos, mal, err
}
