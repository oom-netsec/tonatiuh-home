// Package auditlog records who did what. Each line carries the previous one's hash: a change, a gap or a cut shows.
package auditlog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"tonatiuh/backend/internal/compat"

	"tonatiuh/backend/internal/db"
)

// AdminOnly separates, in an entry's detail, what a device said (with its addresses): only the admin sees what follows it.
// It stays Spanish: it is stored inside hash-chained entries, and readers cut existing details on it.
const AdminOnly = " · lo que dijo: "

// WithRaw returns the detail, plus what the device said after AdminOnly (when it says something else).
func WithRaw(detail, raw string) string {
	if raw == "" || raw == detail {
		return detail
	}
	return detail + AdminOnly + raw
}

// AuditEntry is a line. N, When and Hash are set by the audit log.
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

const columns = "n, at, who, since, what, object, before, after, ok, detail, hash"

// AuditLog writes and verifies the chain. The anchor is a separate file with the last committed line.
type AuditLog struct {
	b          *db.Base
	anchorPath string
	now        func() time.Time
	mu         sync.Mutex // reading and rewriting the anchor go together: the post-commit hook runs outside the transaction
}

// New uses the operations database; anchorPath is the anchor file's path («» = no anchor).
func New(b *db.Base, anchorPath string, now func() time.Time) *AuditLog {
	return &AuditLog{b: b, anchorPath: anchorPath, now: now}
}

// Text turns a string into a pointer; empty is nil.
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
		panic(err) // an AuditEntry has only strings, integers and booleans
	}
	s := sha256.Sum256(append([]byte(previous+"\n"), j...))
	return hex.EncodeToString(s[:])
}

// Record appends a line in the given transaction, so it is stored together with the change it describes.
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

// Append appends a line in its own transaction.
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

// Page returns up to bound lines, newest first, before beforeOf (0 = from the end).
func (l *AuditLog) Page(ctx context.Context, beforeOf int64, bound int) ([]AuditEntry, error) {
	where, args := "ORDER BY n DESC LIMIT ?", []any{bound}
	if beforeOf > 0 {
		where, args = "WHERE n < ? ORDER BY n DESC LIMIT ?", []any{beforeOf, bound}
	}
	r := []AuditEntry{}
	err := walk(ctx, l.b.Reads(), where, args, func(a AuditEntry) error { r = append(r, english(a)); return nil })
	return r, err
}

// english: an entry as readers see it. Entries written by 0.3 keep their Spanish «what» on disk (the chain covers it); readers get
// its 0.4 value. Verify and Export read the stored values, never this.
func english(a AuditEntry) AuditEntry {
	a.What = compat.AuditWhat(a.What)
	return a
}

// From returns an object's lines with that «what», since a moment and in order.
func (l *AuditLog) From(ctx context.Context, what, object string, since time.Time) ([]AuditEntry, error) {
	r := []AuditEntry{}
	whats := append([]any{what}, compat.AuditWhatBefore(what)...) // and what 0.3 wrote for it
	in := strings.TrimSuffix(strings.Repeat("?,", len(whats)), ",")
	err := walk(ctx, l.b.Reads(), "WHERE what IN ("+in+") AND object = ? AND at >= ? ORDER BY n", append(whats, object, since.UTC().Format("2006-01-02T15:04:05")),
		func(a AuditEntry) error { r = append(r, english(a)); return nil })
	return r, err
}

// Export writes the whole audit log, one JSON per line.
func (l *AuditLog) Export(ctx context.Context, w io.Writer) error {
	e := json.NewEncoder(w)
	return walk(ctx, l.b.Reads(), "ORDER BY n", nil, func(a AuditEntry) error { return e.Encode(a) })
}

// Verification is the result of walking the chain.
type Verification struct {
	Intact       bool
	Lines        int64
	FirstFailure *int64
	Verified     time.Time
}

// Verify walks the chain and compares it with the anchor: every committed line is anchored, so any extra or missing line shows.
// It runs inside a write so nobody appends halfway.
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
			c.bad(1) // there are lines and nobody anchored them: the anchor was deleted
		case c.tip.N < a.N:
			c.bad(c.tip.N + 1) // the end was cut
		default:
			c.bad(a.N + 1) // lines nobody anchored
		}
		v.Intact, v.Lines, v.FirstFailure = c.failure == nil, c.lines, c.failure
		return nil
	})
	return v, err
}
