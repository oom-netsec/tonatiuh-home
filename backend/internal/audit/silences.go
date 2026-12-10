package audit

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
)

// Silence silences a finding: it does not delete it, it stops counting.
type Silence struct {
	Reason      string    `json:"reason"`
	Who         string    `json:"who"`
	When        time.Time `json:"when"`
	Fingerprint string    `json:"fingerprint"` // of the lines that were silenced
}

// Silences are stored in settings: with no new table, going back to the previous version needs no data restore.
type Silences struct {
	b   *db.Base
	bit *auditlog.AuditLog
	now func() time.Time
}

// NewSilences returns the silences in the operations database.
func NewSilences(b *db.Base, bit *auditlog.AuditLog, now func() time.Time) *Silences {
	return &Silences{b, bit, now}
}

func keyName(device, id string) string { return "silence " + device + " " + id }

// From returns a device's silences, by finding.
func (s *Silences) From(ctx context.Context, device string) (map[string]Silence, error) {
	pre := keyName(device, "")
	f, err := s.b.Reads().QueryContext(ctx, "SELECT key, value FROM settings WHERE substr(key, 1, ?) = ?", len(pre), pre)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := map[string]Silence{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		var x Silence
		if err := json.Unmarshal([]byte(v), &x); err != nil {
			return nil, err
		}
		r[strings.TrimPrefix(k, pre)] = x
	}
	return r, f.Err()
}

// Set sets one, with its reason. The caller already checked that the finding exists.
func (s *Silences) Set(ctx context.Context, device, id, fingerprint, reason, who, since string) error {
	j, err := json.Marshal(Silence{reason, who, s.now().UTC(), fingerprint})
	if err != nil {
		return err
	}
	return s.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName(device, id), string(j)); err != nil {
			return err
		}
		return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "audit: silence", Object: auditlog.Text(device + " " + id), OK: true, Detail: reason})
	})
}

// Remove removes one.
func (s *Silences) Remove(ctx context.Context, device, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		r, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName(device, id))
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fault.NotFound("That finding does not exist").T("error.audit.not_found")
		}
		return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "audit: unsilence", Object: auditlog.Text(device + " " + id), OK: true})
	})
}

// Silenced is a silence with its device and its finding (export and import).
type Silenced struct {
	Device, Finding string
	Silence
}

// All returns every silence of every device, in order. Without c, what is stored.
func (s *Silences) All(ctx context.Context, c db.Querier) ([]Silenced, error) {
	pre := "silence "
	if c == nil {
		c = s.b.Reads()
	}
	f, err := c.QueryContext(ctx, "SELECT key, value FROM settings WHERE substr(key, 1, ?) = ? ORDER BY key", len(pre), pre)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := []Silenced{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		x := Silenced{}
		x.Device, x.Finding, _ = strings.Cut(strings.TrimPrefix(k, pre), " ")
		if err := json.Unmarshal([]byte(v), &x.Silence); err != nil {
			return nil, err
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// SetIn and RemoveIn: inside the caller's transaction, without an audit entry (the importer records it).
func (s *Silences) SetIn(ctx context.Context, tx db.Querier, x Silenced) error {
	j, err := json.Marshal(x.Silence)
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName(x.Device, x.Finding), string(j))
	}
	return err
}

func (s *Silences) RemoveIn(ctx context.Context, tx db.Querier, device, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName(device, id))
	return err
}
