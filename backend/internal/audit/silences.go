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

// Silencio de un hallazgo: no lo borra, deja de contar.
type Silence struct {
	Reason      string    `json:"reason"`
	Who         string    `json:"who"`
	When        time.Time `json:"when"`
	Fingerprint string    `json:"fingerprint"` // de los renglones que se silenciaron
}

// Silencios guardados en ajustes: sin tabla nueva, volver a la versión anterior no exige reponer datos.
type Silences struct {
	b   *db.Base
	bit *auditlog.AuditLog
	now func() time.Time
}

// NuevosSilencios en la base de operación.
func NewSilences(b *db.Base, bit *auditlog.AuditLog, now func() time.Time) *Silences {
	return &Silences{b, bit, now}
}

func keyName(device, id string) string { return "silence " + device + " " + id }

// De un equipo, por hallazgo.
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

// Poner uno, con su motivo. Quien llama ya vio que el hallazgo existe.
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

// Quitar uno.
func (s *Silences) Remove(ctx context.Context, device, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		r, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName(device, id))
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fault.NotFound("Ese hallazgo no existe").T("error.audit.not_found")
		}
		return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "audit: unsilence", Object: auditlog.Text(device + " " + id), OK: true})
	})
}

// Silenciado: un silencio con su equipo y su hallazgo (exportar e importar).
type Silenced struct {
	Device, Finding string
	Silence
}

// Todos, de todos los equipos, en orden. Sin c, lo guardado.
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

// PonerEn y QuitarEn: dentro de una transacción de quien llama, sin asiento (lo anota quien importa).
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
