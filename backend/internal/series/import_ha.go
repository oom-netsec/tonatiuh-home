package series

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"

	"tonatiuh/backend/internal/db"
)

// Entidades de Home Assistant que se traen (14 días de su recorder).
const (
	downHa     = "binary_sensor.internet_caido"
	downloadHa = "sensor.internet_bajada"
	uploadHa   = "sensor.internet_subida"
	haNear     = 600 // s: una velocidad que ya está (la app anterior la recibía de HA) no se repite
)

// ImportarHA trae caídas de internet y velocidades de home-assistant_v2.db. Todo o nada; con la misma huella no hace nada.
func (s *Series) ImportHA(ctx context.Context, old *sql.DB, fingerprint string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	err := s.b.Tx(ctx, func(tx db.Querier) error {
		if already, err := imported(ctx, tx, fingerprint); already || err != nil {
			return err
		}
		i := imp{ctx, tx, old, n}
		if err := i.haOutages(); err != nil {
			return err
		}
		for e, k := range map[string]string{downloadHa: "net.bajada", uploadHa: "net.subida"} {
			if err := i.haSpeed(e, k); err != nil {
				return err
			}
		}
		return mark(ctx, tx, fingerprint, "home-assistant", s.now().Unix())
	})
	if err != nil {
		return nil, fmt.Errorf("historial de HA: %w", err)
	}
	return n, nil
}

func imported(ctx context.Context, tx db.Querier, fingerprint string) (already bool, err error) {
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM importaciones WHERE huella = ?)", fingerprint).Scan(&already)
	return already, err
}

func mark(ctx context.Context, tx db.Querier, fingerprint, what string, ts int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO importaciones VALUES (?,?,?)", fingerprint, what, ts)
	return err
}

type haState struct {
	ts    int64
	value string
}

func (i imp) haStates(entity string) (r []haState, err error) {
	rows, err := i.old.QueryContext(i.ctx, `SELECT CAST(s.last_updated_ts AS INTEGER), COALESCE(s.state, '') FROM states s JOIN states_meta m ON m.metadata_id = s.metadata_id
		WHERE m.entity_id = ? AND s.last_updated_ts IS NOT NULL ORDER BY s.last_updated_ts`, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e haState
		if err := rows.Scan(&e.ts, &e.value); err != nil {
			return nil, err
		}
		r = append(r, e)
	}
	return r, rows.Err()
}

// caidasHA: de «on» a lo que siga. Si HA dejó de saber (reinicio), la caída acaba ahí. Una que sigue abierta al final no se inventa.
func (i imp) haOutages() error {
	l, err := i.haStates(downHa)
	if err != nil {
		return err
	}
	var ini int64
	for _, e := range l {
		switch {
		case e.value == "on" && ini == 0:
			ini = e.ts
		case e.value != "on" && ini > 0:
			var clashes bool
			if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM caidas_internet WHERE inicio <= ? AND fin >= ?)", e.ts, ini).Scan(&clashes); err != nil {
				return err
			}
			if !clashes {
				if err := i.exec("caidas_internet", "INSERT INTO caidas_internet VALUES (?,?)", ini, e.ts); err != nil {
					return err
				}
			}
			ini = 0
		}
	}
	return nil
}

func (i imp) haSpeed(entity, keyName string) error {
	l, err := i.haStates(entity)
	if err != nil {
		return err
	}
	hours := map[int64][]float64{}
	for _, e := range l {
		v, err := strconv.ParseFloat(e.value, 64)
		if err != nil || math.IsNaN(v) || v < 0 || v > 100_000 { // unknown, unavailable
			continue
		}
		var already bool
		if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM metricas WHERE clave = ? AND desde BETWEEN ? AND ?)", keyName, e.ts-haNear, e.ts+haNear).Scan(&already); err != nil {
			return err
		}
		if already {
			continue
		}
		if err := i.exec("metricas", "INSERT INTO metricas VALUES (?,?,?,?)", keyName, e.ts, e.ts, v); err != nil {
			return err
		}
		hours[e.ts/3600*3600] = append(hours[e.ts/3600*3600], v)
	}
	for h, vs := range hours { // el resumen ya pasó por esas horas
		mn, mx, sum := math.Inf(1), math.Inf(-1), 0.0
		for _, v := range vs {
			mn, mx, sum = min(mn, v), max(mx, v), sum+v
		}
		if _, err := i.tx.ExecContext(i.ctx, "INSERT OR IGNORE INTO metricas_hora VALUES (?,?,?,?,?,?)", keyName, h, mn, sum/float64(len(vs)), mx, 60*len(vs)); err != nil {
			return err
		}
	}
	return nil
}
