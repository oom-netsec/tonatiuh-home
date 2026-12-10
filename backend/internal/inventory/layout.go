package inventory

import (
	"context"
	"encoding/json"
	"fmt"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
)

// Label of a room in the landscape version.
type Label struct {
	Floor, Room string
	Location    []float64
}

// SetLabels fills in, and only fills in, where the landscape name goes for rooms that don't have it. If any of them doesn't match one room, and
// only one, nothing is written: it says which ones. Repeating it changes nothing.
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
			var en *Room
			floor, n := 0, 0
			for i := range f.Floors {
				for j := range f.Floors[i].Rooms {
					if c := &f.Floors[i].Rooms[j]; f.Floors[i].ID == r.Floor && c.Name == r.Room {
						en, floor = c, i
						n++
					}
				}
			}
			switch {
			case len(r.Location) != 2 || !finite(r.Location...):
				bad = append(bad, fmt.Sprintf("%s/%s: not a location", r.Floor, r.Room))
			case n == 0:
				bad = append(bad, fmt.Sprintf("%s/%s: no such room", r.Floor, r.Room))
			case n > 1:
				bad = append(bad, fmt.Sprintf("%s/%s: %d share that name", r.Floor, r.Room, n))
			case len(en.Lying) == 0:
				en.Lying = r.Location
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
			if _, err := tx.ExecContext(ctx, "UPDATE floors SET rooms = ? WHERE id = ?", string(j), f.Floors[i].ID); err != nil {
				return err
			}
		}
		if newOne, err = readSnapshot(ctx, tx); err != nil {
			return err
		}
		return v.bit.Record(ctx, tx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "layout: landscape labels", OK: true, Detail: fmt.Sprintf("%d set", assigned)})
	})
	if err == nil && newOne != nil {
		v.snapshot.Store(newOne)
	}
	return assigned, bad, err
}
