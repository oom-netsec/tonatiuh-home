package inventory

import (
	"context"
	"encoding/json"
	"fmt"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
)

// Rotulo de un cuarto en la versión acostada.
type Label struct {
	Floor, Room string
	Location    []float64
}

// PonerRotulos rellena, y solo rellena, dónde va el nombre acostado de los cuartos que no lo tienen. Si alguno no casa con un cuarto, y uno solo, no se
// escribe nada: se dice cuáles. Repetirlo no cambia nada.
func (v *Inventory) SetLabels(ctx context.Context, a Actor, l []Label) (assigned int, bad []string, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var newOne *Snapshot
	err = v.b.Tx(ctx, func(tx db.Querier) error {
		f, err := readSnapshot(ctx, tx)
		if err != nil {
			return err
		}
		touched := map[int]bool{}
		for _, r := range l {
			var in *Room
			floor, n := 0, 0
			for i := range f.Floors {
				for j := range f.Floors[i].Rooms {
					if c := &f.Floors[i].Rooms[j]; f.Floors[i].ID == r.Floor && c.Name == r.Room {
						in, floor = c, i
						n++
					}
				}
			}
			switch {
			case len(r.Location) != 2 || !finite(r.Location...):
				bad = append(bad, fmt.Sprintf("%s/%s: no es un lugar", r.Floor, r.Room))
			case n == 0:
				bad = append(bad, fmt.Sprintf("%s/%s: no hay un cuarto así", r.Floor, r.Room))
			case n > 1:
				bad = append(bad, fmt.Sprintf("%s/%s: hay %d con ese nombre", r.Floor, r.Room, n))
			case len(in.Lying) == 0:
				in.Lying = r.Location
				touched[floor] = true
				assigned++
			}
		}
		if len(bad) > 0 || assigned == 0 {
			assigned = 0
			return nil
		}
		for i := range touched {
			j, err := json.Marshal(f.Floors[i].Rooms)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE pisos SET cuartos = ? WHERE id = ?", string(j), f.Floors[i].ID); err != nil {
				return err
			}
		}
		if newOne, err = readSnapshot(ctx, tx); err != nil {
			return err
		}
		return v.bit.Record(ctx, tx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "maqueta: rótulos acostados", OK: true, Detail: fmt.Sprintf("%d puestos", assigned)})
	})
	if err == nil && newOne != nil {
		v.snapshot.Store(newOne)
	}
	return assigned, bad, err
}
