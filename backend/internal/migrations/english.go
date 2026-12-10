package migrations

import (
	"context"
	"fmt"
	"io/fs"

	"tonatiuh/backend/internal/compat"
	"tonatiuh/backend/internal/db"
)

// withSteps is a migration set with Go steps: db runs each one right after its SQL file, in the same transaction.
type withSteps struct {
	fs.FS
	steps map[int]func(context.Context, db.Querier) error
}

func (w withSteps) Steps() map[int]func(context.Context, db.Querier) error { return w.steps }

// operationsEnglish is the Go half of operations 0007: what SQL can't do (JSON kept in columns, settings keys, the remaining stored
// values). The audit log is not touched.
func operationsEnglish(ctx context.Context, tx db.Querier) error {
	for _, c := range []struct {
		table, key, column string
		f                  func(string) (string, error)
	}{
		{"users", "id", "preferences", compat.JSON},
		{"wall_keys", "id", "preferences", compat.JSON},
		{"devices", "id", "type", value},
		{"devices", "id", "icon", value},
		{"devices", "id", "location", compat.JSON},
		{"devices", "id", "monitoring", compat.JSON},
		{"devices", "id", "network_role", compat.JSON},
		{"devices", "id", "streams", compat.JSON},
		{"floors", "id", "wall_segments", compat.JSON},
		{"floors", "id", "rooms", compat.JSON},
		{"floors", "id", "drawing", compat.JSON},
		{"floors", "id", "background", compat.JSON},
		{"diagrams", "id", "nodes", compat.JSON},
		{"diagrams", "id", "groups", compat.JSON},
		{"revisions", "n", "before", compat.JSON},
		{"revisions", "n", "after", compat.JSON},
		{"actions", "n", "action", value},
		{"actions", "n", "before", value},
		{"actions", "n", "after", value},
		{"settings", "key", "value", jsonOrText},
	} {
		if err := rewrite(ctx, tx, c.table, c.key, c.column, c.f); err != nil {
			return err
		}
	}
	return rewrite(ctx, tx, "settings", "key", "key", func(k string) (string, error) { return compat.SettingKey(k), nil })
}

// seriesEnglish is the Go half of series 0004: event types and states, port states and metric keys.
func seriesEnglish(ctx context.Context, tx db.Querier) error {
	for _, c := range []struct {
		table, key, column string
		f                  func(string) (string, error)
	}{
		{"events", "rowid", "type", value},
		{"events", "rowid", "from_value", value},
		{"events", "rowid", "to_value", value},
		{"states", "device", "state", value},
		{"port_state", "port", "state", value},
		{"port_state", "port", "poe", value},
		{"imports", "fingerprint", "what", value},
		{"seen", "mac", "location", seenLocation},
	} {
		if err := rewrite(ctx, tx, c.table, c.key, c.column, c.f); err != nil {
			return err
		}
	}
	for _, table := range []string{"metrics", "hourly_metrics"} { // the key is part of the primary key: one UPDATE per distinct key
		if err := renameKeys(ctx, tx, table); err != nil {
			return err
		}
	}
	return nil
}

func renameKeys(ctx context.Context, tx db.Querier, table string) error {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT key FROM "+table)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, k := range keys {
		if n := compat.Metric(k); n != k {
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET key = ? WHERE key = ?", n, k); err != nil {
				return fmt.Errorf("%s %s: %w", table, k, err)
			}
		}
	}
	return nil
}

// seenLocation: where a device was seen, as 0.3 stored it; «AP <name>» and «switch <port>» stay (the prefixes are English already).
func seenLocation(s string) (string, error) {
	switch s {
	case "vía TP-Link":
		return "via the TP-Link", nil
	case "en la red":
		return "on the network", nil
	}
	return s, nil
}

func value(s string) (string, error)  { return compat.Value(s), nil }
func metric(s string) (string, error) { return compat.Metric(s), nil }

// jsonOrText: a settings value is JSON, except the few that are plain text.
func jsonOrText(s string) (string, error) {
	if r, err := compat.JSON(s); err == nil {
		return r, nil
	}
	return s, nil
}

// rewrite applies f to one column of every row, keyed by key. NULLs stay NULL.
func rewrite(ctx context.Context, tx db.Querier, table, key, column string, f func(string) (string, error)) error {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IS NOT NULL", key, column, table, column))
	if err != nil {
		return err
	}
	type change struct{ key, value any }
	var changes []change
	for rows.Next() {
		var k any
		var v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return err
		}
		n, err := f(v)
		if err != nil {
			rows.Close()
			return fmt.Errorf("%s.%s (%v): %w", table, column, k, err)
		}
		if n != v {
			changes = append(changes, change{k, n})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range changes {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET %s = ? WHERE %s = ?", table, column, key), c.value, c.key); err != nil {
			return fmt.Errorf("%s.%s: %w", table, column, err)
		}
	}
	return nil
}
