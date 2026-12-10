package series

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"tonatiuh/backend/internal/compat"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/reading"
)

// ErrNotEmpty: the history already has data; the import is a one-time thing, before readings start coming in.
var ErrNotEmpty = errors.New("the history isn't empty: the import is a one-time thing")

// Import brings in the previous app's history (its database, opened read-only). All or nothing. Returns rows per table.
// With the same fingerprint already imported it does nothing, so it can be repeated after a power cut.
func (s *Series) Import(ctx context.Context, old *sql.DB, fingerprint string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	err := s.b.Tx(ctx, func(tx db.Querier) error {
		if ya, err := imported(ctx, tx, fingerprint); ya || err != nil {
			return err
		}
		for _, t := range []string{"events", "metrics", "hourly_metrics", "samples", "port_samples", "seen"} {
			var there bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+t+")").Scan(&there); err != nil {
				return err
			}
			if there {
				return ErrNotEmpty
			}
		}
		i := imp{ctx, tx, old, n}
		for _, f := range []func() error{i.loose, i.metrics, i.wifi, i.cable} {
			if err := f(); err != nil {
				return err
			}
		}
		return mark(ctx, tx, fingerprint, "catalyst", s.now().Unix())
	})
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	other, err := Open(ctx, s.b, s.now, s.log)
	if err != nil {
		return nil, err
	}
	s.present, s.ports, s.seen, s.portMac = other.present, other.ports, other.seen, other.portMac
	return n, nil
}

type imp struct {
	ctx context.Context
	tx  db.Querier
	old *sql.DB
	n   map[string]int
}

func (i imp) exec(table, q string, a ...any) error {
	i.n[table]++
	_, err := i.tx.ExecContext(i.ctx, q, a...)
	return err
}

func (i imp) every(q string, f func(*sql.Rows) error) error {
	rows, err := i.old.QueryContext(i.ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (i imp) loose() error {
	for _, x := range []struct {
		table, reads, sets string
		columns            int
		values             []int // columns holding the old app's Spanish closed-vocabulary values, rewritten as 0.4 does with 0.3's
	}{
		{table: "events", reads: `SELECT ts, tipo, mac, de_ap, a_ap FROM eventos WHERE ts IS NOT NULL AND tipo IS NOT NULL AND mac IS NOT NULL UNION ALL SELECT ts, tipo, objeto, de, a FROM eventos_switch WHERE ts IS NOT NULL AND tipo IS NOT NULL AND objeto IS NOT NULL ORDER BY 1`, sets: "INSERT INTO events VALUES (?,?,?,?,?)", columns: 5, values: []int{1, 3, 4}},
		{table: "seen", reads: "SELECT mac, COALESCE(primera, ultima), COALESCE(ultima, primera), COALESCE(ip, ''), 'AP ' || COALESCE(ap, '?') FROM vistos WHERE mac IS NOT NULL AND COALESCE(primera, ultima) IS NOT NULL", sets: "INSERT INTO seen VALUES (?,?,?,?,?)", columns: 5},
		{table: "present", reads: "SELECT mac, COALESCE(ap, '?') FROM presentes WHERE mac IS NOT NULL", sets: "INSERT INTO present VALUES (?,?)", columns: 2},
		{table: "mac_port", reads: "SELECT mac, COALESCE(puerto, '?'), COALESCE(primera, ultima), COALESCE(ultima, primera) FROM mac_puerto WHERE mac IS NOT NULL AND COALESCE(primera, ultima) IS NOT NULL", sets: "INSERT INTO mac_port VALUES (?,?,?,?)", columns: 4},
		{table: "port_state", reads: "SELECT puerto, estado, COALESCE(mbps, 0), poe FROM puertos_estado WHERE puerto IS NOT NULL AND estado IS NOT NULL", sets: "INSERT INTO port_state VALUES (?,?,?,?)", columns: 4, values: []int{1, 3}},
		{table: "port_samples", reads: "SELECT puerto, ts, 60, in_bps, out_bps, COALESCE(errores, 0), COALESCE(descartes, 0) FROM puertos_muestras WHERE ts IS NOT NULL AND puerto IS NOT NULL AND in_bps IS NOT NULL AND out_bps IS NOT NULL",
			sets: "INSERT OR IGNORE INTO port_samples VALUES (?,?,?,?,?,?,?)", columns: 7},
	} {
		if err := i.every(x.reads, func(f *sql.Rows) error {
			v, p := make([]any, x.columns), make([]any, x.columns)
			for k := range v {
				p[k] = &v[k]
			}
			if err := f.Scan(p...); err != nil {
				return err
			}
			for _, k := range x.values {
				if s, ok := v[k].(string); ok {
					v[k] = compat.Value(s)
				}
			}
			return i.exec(x.table, x.sets, v...)
		}); err != nil {
			return fmt.Errorf("%s: %w", x.table, err)
		}
	}
	return nil
}

// metrics: the ones still in use (keys renamed as 0.4 does with 0.3's); the rest (e.g. the old PoE peaks) stay in the file.
func (i imp) metrics() error {
	var a *metricSegment
	closeFn := func() error {
		if a == nil {
			return nil
		}
		return i.exec("metrics", metricKeeps, a.keyName, a.since, a.until, a.value)
	}
	if err := i.every("SELECT clave, ts, valor FROM metricas WHERE valor IS NOT NULL AND clave IS NOT NULL AND ts IS NOT NULL ORDER BY clave, ts", func(f *sql.Rows) error {
		var k string
		var ts int64
		var v float64
		if err := f.Scan(&k, &ts, &v); err != nil {
			return err
		}
		k = compat.Metric(k)
		c, there := classOf(k)
		if !there || a != nil && a.keyName == k && ts <= a.until {
			return nil
		}
		if a != nil && a.keyName == k && ts-a.until <= c.gapS && c.equal(a.value, v) {
			a.until = ts
			return nil
		}
		if err := closeFn(); err != nil {
			return err
		}
		a = &metricSegment{keyName: k, since: ts, until: ts, value: v}
		return nil
	}); err != nil {
		return fmt.Errorf("metrics: %w", err)
	}
	if err := closeFn(); err != nil {
		return err
	}
	return i.every("SELECT clave, ts, COALESCE(min, prom), prom, COALESCE(max, prom) FROM metricas_hora WHERE prom IS NOT NULL AND clave IS NOT NULL AND ts IS NOT NULL", func(f *sql.Rows) error {
		var k string
		var ts int64
		var mn, p, mx float64
		if err := f.Scan(&k, &ts, &mn, &p, &mx); err != nil {
			return err
		}
		k = compat.Metric(k)
		if _, there := classOf(k); !there {
			return nil
		}
		return i.exec("hourly_metrics", "INSERT OR IGNORE INTO hourly_metrics VALUES (?,?,?,?,?,3600)", k, ts, mn, p, mx)
	})
}

func (i imp) wifi() error {
	var t *WiFiSegment
	closeFn := func() error {
		if t == nil {
			return nil
		}
		return i.exec("samples", wifiKeeps, t.MAC, t.Since, t.Until, t.AP, t.SSID, t.Band, t.Channel, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
	if err := i.every(`SELECT mac, ts, COALESCE(ap, '?'), COALESCE(ssid, ''), COALESCE(banda, ''), COALESCE(canal, 0), COALESCE(rssi, -100), COALESCE(snr, 0), COALESCE(mbps, 0), COALESCE(ip, '')
		FROM muestras WHERE mac IS NOT NULL AND ts IS NOT NULL ORDER BY mac, ts`, func(f *sql.Rows) error {
		var c reading.Client
		var ts int64
		if err := f.Scan(&c.MAC, &ts, &c.AP, &c.SSID, &c.Band, &c.Channel, &c.RSSI, &c.SNR, &c.Mbps, &c.IP); err != nil {
			return err
		}
		if t != nil && t.MAC == c.MAC && ts <= t.Until {
			return nil
		}
		if t != nil && t.MAC == c.MAC && ts-t.Until <= normalGap && t.continues(c) {
			t.Until = ts
			return nil
		}
		if err := closeFn(); err != nil {
			return err
		}
		t = &WiFiSegment{Since: ts, Until: ts, Client: c}
		return nil
	}); err != nil {
		return fmt.Errorf("samples: %w", err)
	}
	return closeFn()
}

func (i imp) cable() error {
	var t *cableSegment
	closeFn := func() error {
		if t == nil {
			return nil
		}
		return i.exec("cable_samples", cableKeeps, t.mac, t.since, t.until, t.port)
	}
	if err := i.every("SELECT mac, ts, COALESCE(puerto, '') FROM muestras_cable WHERE mac IS NOT NULL AND ts IS NOT NULL ORDER BY mac, ts", func(f *sql.Rows) error {
		x := &cableSegment{}
		if err := f.Scan(&x.mac, &x.since, &x.port); err != nil {
			return err
		}
		x.until = x.since
		if t != nil && t.mac == x.mac && x.since <= t.until {
			return nil
		}
		if t != nil && t.mac == x.mac && t.port == x.port && x.since-t.until <= normalGap {
			t.until = x.since
			return nil
		}
		if err := closeFn(); err != nil {
			return err
		}
		t = x
		return nil
	}); err != nil {
		return fmt.Errorf("cable_samples: %w", err)
	}
	return closeFn()
}
