// Package bitacora guarda quién hizo qué. Cada renglón lleva el hash del anterior: un cambio, un hueco o un recorte se notan.
package auditlog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"tonatiuh/backend/internal/db"
)

// Asiento es un renglón. N, Cuando y Hash los pone la bitácora.
// SoloAdmin separates, in an entry's detail, what a device said (with its addresses): only the admin sees what follows it.
const AdminOnly = " · lo que dijo: "

// ConCrudo: the detail, plus what the device said after SoloAdmin (when it says something else).
func WithRaw(detail, raw string) string {
	if raw == "" || raw == detail {
		return detail
	}
	return detail + AdminOnly + raw
}

type AuditEntry struct {
	N      int64   `json:"n"`
	When   string  `json:"when"`
	Who    string  `json:"who"`
	Since  string  `json:"since"`
	What   string  `json:"what"`
	Object *string `json:"object"`
	Before *string `json:"before"`
	After  *string `json:"after"`
	OK     bool    `json:"ok"`
	Detail string  `json:"detail"`
	Hash   string  `json:"hash"`
}

const columns = "n, cuando, quien, desde, que, objeto, antes, despues, ok, detalle, hash"

// Bitacora escribe y verifica la cadena. El ancla es un archivo aparte con el último renglón confirmado.
type AuditLog struct {
	b          *db.Base
	anchorPath string
	now        func() time.Time
	mu         sync.Mutex // leer y reescribir el ancla va junto: el gancho tras confirmar corre fuera de la transacción
}

// Nueva usa la base de operación; ancla es la ruta del archivo de anclaje («» = sin ancla).
func New(b *db.Base, anchorPath string, now func() time.Time) *AuditLog {
	return &AuditLog{b: b, anchorPath: anchorPath, now: now}
}

// Texto convierte un texto en apuntador; vacío es nulo.
func Text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func chain(previous string, a AuditEntry) string {
	a.Hash = ""
	j, err := json.Marshal(a)
	if err != nil {
		panic(err) // un Asiento solo tiene textos, enteros y booleanos
	}
	s := sha256.Sum256(append([]byte(previous+"\n"), j...))
	return hex.EncodeToString(s[:])
}

// Anotar agrega un renglón en la transacción dada, para que quede junto con el cambio que describe.
func (l *AuditLog) Record(ctx context.Context, tx db.Querier, a AuditEntry) error {
	var previous string
	err := tx.QueryRowContext(ctx, "SELECT n, hash FROM audit_entries ORDER BY n DESC LIMIT 1").Scan(&a.N, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	before := Tip{a.N, previous}
	a.N++
	a.When = l.now().UTC().Format(time.RFC3339Nano)
	a.Hash = chain(previous, a)
	if err := l.anchor(tx, before, Tip{a.N, a.Hash}); err != nil {
		return err
	}
	l.remember(tx, Tip{a.N, a.Hash})
	_, err = tx.ExecContext(ctx, "INSERT INTO audit_entries ("+columns+") VALUES (?,?,?,?,?,?,?,?,?,?,?)",
		a.N, a.When, a.Who, a.Since, a.What, a.Object, a.Before, a.After, a.OK, a.Detail, a.Hash)
	return err
}

// Asentar agrega un renglón en su propia transacción.
func (l *AuditLog) Append(ctx context.Context, a AuditEntry) error {
	return l.b.Tx(ctx, func(tx db.Querier) error { return l.Record(ctx, tx, a) })
}

func walk(ctx context.Context, c db.Querier, where string, args []any, f func(AuditEntry) error) error {
	rows, err := c.QueryContext(ctx, "SELECT "+columns+" FROM audit_entries "+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(&a.N, &a.When, &a.Who, &a.Since, &a.What, &a.Object, &a.Before, &a.After, &a.OK, &a.Detail, &a.Hash); err != nil {
			return err
		}
		if err := f(a); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Pagina devuelve hasta limite renglones, del más nuevo al más viejo, anteriores a antesDe (0 = desde el final).
func (l *AuditLog) Page(ctx context.Context, beforeOf int64, bound int) ([]AuditEntry, error) {
	where, args := "ORDER BY n DESC LIMIT ?", []any{bound}
	if beforeOf > 0 {
		where, args = "WHERE n < ? ORDER BY n DESC LIMIT ?", []any{beforeOf, bound}
	}
	r := []AuditEntry{}
	err := walk(ctx, l.b.Reads(), where, args, func(a AuditEntry) error { r = append(r, a); return nil })
	return r, err
}

// De un objeto, los que dicen «que», desde un momento y en orden.
func (l *AuditLog) From(ctx context.Context, what, object string, since time.Time) ([]AuditEntry, error) {
	r := []AuditEntry{}
	err := walk(ctx, l.b.Reads(), "WHERE what = ? AND object = ? AND at >= ? ORDER BY n", []any{what, object, since.UTC().Format("2006-01-02T15:04:05")}, func(a AuditEntry) error { r = append(r, a); return nil })
	return r, err
}

// Exportar escribe la bitácora entera, un JSON por línea.
func (l *AuditLog) Export(ctx context.Context, w io.Writer) error {
	e := json.NewEncoder(w)
	return walk(ctx, l.b.Reads(), "ORDER BY n", nil, func(a AuditEntry) error { return e.Encode(a) })
}

// Verificacion es el resultado de recorrer la cadena.
type Verification struct {
	Intact       bool
	Lines        int64
	FirstFailure *int64
	Verified     time.Time
}

// Verificar recorre la cadena y la compara con el ancla: cada renglón confirmado está anclado, así que sobra o falta cualquiera se nota.
// Corre dentro de una escritura para que nadie agregue a la mitad.
func (l *AuditLog) Verify(ctx context.Context) (Verification, error) {
	v := Verification{Verified: l.now().UTC()}
	err := l.b.Tx(ctx, func(tx db.Querier) error {
		a, there, err := anchorPath{}, false, error(nil)
		if l.anchorPath != "" {
			if a, there, err = l.readAnchor(); err != nil {
				return err
			}
		}
		c := str{known: a.Tip}
		if err := walk(ctx, tx, "ORDER BY n", nil, c.step); err != nil {
			return err
		}
		switch {
		case l.anchorPath == "" || a.accepts(c.tip):
		case !there:
			c.bad(1) // hay renglones y nadie los ancló: borraron el ancla
		case c.tip.N < a.N:
			c.bad(c.tip.N + 1) // recortaron el final
		default:
			c.bad(a.N + 1) // renglones que nadie ancló
		}
		v.Intact, v.Lines, v.FirstFailure = c.failure == nil, c.lines, c.failure
		return nil
	})
	return v, err
}
