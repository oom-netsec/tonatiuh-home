// Package db opens the SQLite databases (WAL) and applies their migrations: numbered, forward only and with a copy first.
package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // SQLite in pure Go (no cgo)
)

const previousArchives = 3

// Base is an open database: a single connection writes, a few read.
type Base struct {
	writes, reads *sql.DB
	Path          string
}

// Querier is what the database and a transaction have in common.
type Querier interface {
	ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row
}

// Option when opening.
type Option int

// Fast: synchronous(NORMAL) with WAL; a power cut may lose the last transaction. Only for a database without an audit log (series):
// the operations one goes in FULL so that no commit stays behind the anchor (B2).
const Fast Option = 1

func dsn(rpath string, readingOnly, fast bool) string {
	sync := "synchronous(FULL)"
	if fast {
		sync = "synchronous(NORMAL)"
	}
	q := url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", sync, "foreign_keys(1)", "cache_size(-1024)"}}
	if readingOnly {
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Set("_txlock", "immediate")
	}
	return "file:" + rpath + "?" + q.Encode()
}

// Open opens (or creates, 600) the database and leaves it at the last migration of migr.
func Open(ctx context.Context, rpath string, migr fs.FS, now func() time.Time, o ...Option) (*Base, error) {
	fast := slices.Contains(o, Fast)
	if f, err := os.OpenFile(rpath, os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return nil, err
	} else if err := f.Close(); err != nil {
		return nil, err
	}
	e, err := sql.Open("sqlite", dsn(rpath, false, fast))
	if err != nil {
		return nil, err
	}
	e.SetMaxOpenConns(1)
	b := &Base{writes: e, Path: rpath}
	if err := b.migrate(ctx, migr, now); err != nil {
		_ = e.Close()
		return nil, fmt.Errorf("database %s: %w", filepath.Base(rpath), err)
	}
	l, err := sql.Open("sqlite", dsn(rpath, true, fast))
	if err != nil {
		_ = e.Close()
		return nil, err
	}
	l.SetMaxOpenConns(3)
	l.SetConnMaxIdleTime(time.Minute)
	b.reads = l
	return b, nil
}

// Close closes the connections.
func (b *Base) Close() error { return errors.Join(b.reads.Close(), b.writes.Close()) }

// Reads is the read-only connection.
func (b *Base) Reads() Querier { return b.reads }

// Tx runs f in a write transaction: all or nothing.
func (b *Base) Tx(ctx context.Context, f func(Querier) error) error {
	tx, err := b.writes.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	c := &withHooks{Tx: tx}
	defer tx.Rollback() // a panic in f must not keep the only write connection (audit 0.3 D4); after Commit it does nothing
	if err := f(c); err != nil {
		return errors.Join(err, ignoreClosed(tx.Rollback()))
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, g := range c.after {
		g()
	}
	return nil
}

// withHooks is the transaction plus what is done only if it commits, and data that live as long as it.
type withHooks struct {
	*sql.Tx
	after []func()
	data  map[string]any
}

// OnConfirm runs f after the commit; if it is rolled back, it does not run.
func (c *withHooks) OnConfirm(f func()) { c.after = append(c.after, f) }

// Datum: one kept in this transaction.
func (c *withHooks) Datum(k string) any { return c.data[k] }

// SetDatum keeps it.
func (c *withHooks) SetDatum(k string, v any) {
	if c.data == nil {
		c.data = map[string]any{}
	}
	c.data[k] = v
}

func ignoreClosed(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// Copy leaves a consistent copy at destination (which must not exist).
func (b *Base) Copy(ctx context.Context, destination string) error {
	c, err := sql.Open("sqlite", dsn(b.Path, false, false)) // a separate connection: copying does not stop the writer
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "VACUUM INTO ?", destination)
	if err = errors.Join(err, c.Close()); err != nil {
		return err
	}
	return os.Chmod(destination, 0o600)
}

type migration struct {
	n              int
	name, sql, sum string
}

func readMigrations(migr fs.FS) ([]migration, error) {
	files, err := fs.Glob(migr, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var ms []migration
	for i, a := range files {
		n, err := strconv.Atoi(strings.SplitN(a, "_", 2)[0])
		if err != nil || n != i+1 {
			return nil, fmt.Errorf("migration out of order: %s", a)
		}
		t, err := fs.ReadFile(migr, a)
		if err != nil {
			return nil, err
		}
		s := sha256.Sum256(t)
		ms = append(ms, migration{n, a, string(t), hex.EncodeToString(s[:])})
	}
	return ms, nil
}

func (b *Base) migrate(ctx context.Context, migr fs.FS, now func() time.Time) error {
	ms, err := readMigrations(migr)
	if err != nil {
		return err
	}
	if err := b.migrationsTable(ctx); err != nil {
		return err
	}
	var steps map[int]func(context.Context, Querier) error
	if s, ok := migr.(interface {
		Steps() map[int]func(context.Context, Querier) error
	}); ok {
		steps = s.Steps()
	}
	done, err := b.done(ctx)
	if err != nil {
		return err
	}
	if len(done) > len(ms) {
		return fmt.Errorf("the database is at migration %d and this program only knows up to %d: it is left untouched", len(done), len(ms))
	}
	for i, h := range done {
		if h != ms[i].sum {
			return fmt.Errorf("migration %s changed after it was applied", ms[i].name)
		}
	}
	pending := ms[len(done):]
	if len(pending) == 0 {
		return nil
	}
	if len(done) > 0 {
		if err := b.previousArchive(ctx, len(done), now()); err != nil {
			return fmt.Errorf("copy before migrating: %w", err)
		}
	}
	for _, m := range pending {
		if err := b.Tx(ctx, func(tx Querier) error {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return err
			}
			if step := steps[m.n]; step != nil { // the Go part of a migration, in the same transaction
				if err := step(ctx, tx); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO migrations VALUES (?,?,?,?)", m.n, m.name, m.sum, now().UTC().Format(time.RFC3339))
			return err
		}); err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
	}
	return nil
}

// migrationsTable creates the table of applied migrations, or gives 0.3's (migraciones) its English name and columns.
func (b *Base) migrationsTable(ctx context.Context) error {
	var spanish int
	if err := b.writes.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'migraciones'").Scan(&spanish); err != nil {
		return err
	}
	if spanish == 1 {
		return b.Tx(ctx, func(tx Querier) error {
			for _, q := range []string{"ALTER TABLE migraciones RENAME TO migrations", "ALTER TABLE migrations RENAME COLUMN nombre TO name",
				"ALTER TABLE migrations RENAME COLUMN suma TO sum", "ALTER TABLE migrations RENAME COLUMN cuando TO at"} {
				if _, err := tx.ExecContext(ctx, q); err != nil {
					return err
				}
			}
			return nil
		})
	}
	_, err := b.writes.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migrations (n INTEGER PRIMARY KEY, name TEXT NOT NULL, sum TEXT NOT NULL, at TEXT NOT NULL)`)
	return err
}

func (b *Base) done(ctx context.Context) ([]string, error) {
	rows, err := b.writes.QueryContext(ctx, "SELECT n, sum FROM migrations ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var r []string
	for rows.Next() {
		var n int
		var s string
		if err := rows.Scan(&n, &s); err != nil {
			return nil, err
		}
		if n != len(r)+1 {
			return nil, fmt.Errorf("migration %d is missing from the database", len(r)+1)
		}
		r = append(r, s)
	}
	return r, rows.Err()
}

func (b *Base) previousArchive(ctx context.Context, n int, t time.Time) error {
	destination := fmt.Sprintf("%s.before-%04d-%s", b.Path, n+1, t.UTC().Format("20060102T150405.000"))
	if err := b.Copy(ctx, destination); err != nil {
		return err
	}
	old, err := filepath.Glob(b.Path + ".before-*")
	if err != nil {
		return err
	}
	spanish, err := filepath.Glob(b.Path + ".antes-*") // copies 0.3 left; they count, and age out, with the new ones
	if err != nil {
		return err
	}
	old = append(old, spanish...)
	sort.Slice(old, func(i, j int) bool { return date(old[i]) < date(old[j]) })
	for len(old) > previousArchives {
		if err := os.Remove(old[0]); err != nil {
			return err
		}
		old = old[1:]
	}
	return nil
}

func date(archive string) string { return archive[strings.LastIndex(archive, "-")+1:] }
