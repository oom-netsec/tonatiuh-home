package series

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"

	"tonatiuh/backend/internal/db"
)

// Home Assistant entities that are brought in (14 days of its recorder). Their ids are Home Assistant's, so they stay as they are.
const (
	downHa     = "binary_sensor.internet_caido"
	downloadHa = "sensor.internet_bajada"
	uploadHa   = "sensor.internet_subida"
	haNear     = 600 // s: a speed already there (the previous app got it from HA) isn't repeated
)

// ImportHA brings internet outages and speeds from home-assistant_v2.db. All or nothing; with the same fingerprint it does nothing.
func (s *Series) ImportHA(ctx context.Context, old *sql.DB, fingerprint string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	err := s.b.Tx(ctx, func(tx db.Querier) error {
		if ya, err := imported(ctx, tx, fingerprint); ya || err != nil {
			return err
		}
		i := imp{ctx, tx, old, n}
		if err := i.haOutages(); err != nil {
			return err
		}
		for e, k := range map[string]string{downloadHa: "net.download", uploadHa: "net.upload"} {
			if err := i.haSpeed(e, k); err != nil {
				return err
			}
		}
		return mark(ctx, tx, fingerprint, "home-assistant", s.now().Unix())
	})
	if err != nil {
		return nil, fmt.Errorf("HA history: %w", err)
	}
	return n, nil
}

func imported(ctx context.Context, tx db.Querier, fingerprint string) (ya bool, err error) {
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM imports WHERE fingerprint = ?)", fingerprint).Scan(&ya)
	return ya, err
}

func mark(ctx context.Context, tx db.Querier, fingerprint, what string, ts int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO imports VALUES (?,?,?)", fingerprint, what, ts)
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

// haOutages: from «on» to whatever follows. If HA stopped knowing (a restart), the outage ends there. One still open at the end isn't invented.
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
			if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM internet_outages WHERE start <= ? AND end >= ?)", e.ts, ini).Scan(&clashes); err != nil {
				return err
			}
			if !clashes {
				if err := i.exec("internet_outages", "INSERT INTO internet_outages VALUES (?,?)", ini, e.ts); err != nil {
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
		var ya bool
		if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM metrics WHERE key = ? AND since BETWEEN ? AND ?)", keyName, e.ts-haNear, e.ts+haNear).Scan(&ya); err != nil {
			return err
		}
		if ya {
			continue
		}
		if err := i.exec("metrics", "INSERT INTO metrics VALUES (?,?,?,?)", keyName, e.ts, e.ts, v); err != nil {
			return err
		}
		hours[e.ts/3600*3600] = append(hours[e.ts/3600*3600], v)
	}
	for h, vs := range hours { // the summary already went past those hours
		mn, mx, sum := math.Inf(1), math.Inf(-1), 0.0
		for _, v := range vs {
			mn, mx, sum = min(mn, v), max(mx, v), sum+v
		}
		if _, err := i.tx.ExecContext(i.ctx, "INSERT OR IGNORE INTO hourly_metrics VALUES (?,?,?,?,?,?)", keyName, h, mn, sum/float64(len(vs)), mx, 60*len(vs)); err != nil {
			return err
		}
	}
	return nil
}
