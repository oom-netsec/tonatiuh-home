package auditlog

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
)

var ctx = context.Background()

func newOne(t *testing.T) (*AuditLog, string) {
	t.Helper()
	d := t.TempDir()
	b, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return New(b, filepath.Join(d, "anchor.json"), time.Now), filepath.Join(d, "o.db")
}

func fill(t *testing.T, l *AuditLog, n int) {
	t.Helper()
	for i := range n {
		if err := l.Append(ctx, AuditEntry{Who: "admin", Since: "192.0.2.9", What: "test", Object: Text(fmt.Sprint(i)), OK: true}); err != nil {
			t.Fatal(err)
		}
	}
}

// tamper simulates someone with access to the file: it drops the locks and runs q.
func tamper(t *testing.T, rpath, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", rpath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("DROP TRIGGER audit_entries_no_update; DROP TRIGGER audit_entries_no_delete; " + q); err != nil {
		t.Fatal(err)
	}
}

func TestIntactPaginatedAnd(t *testing.T) {
	l, _ := newOne(t)
	fill(t, l, 5)
	v, err := l.Verify(ctx)
	if err != nil || !v.Intact || v.Lines != 5 || v.FirstFailure != nil {
		t.Fatalf("%+v %v", v, err)
	}
	p, err := l.Page(ctx, 0, 2)
	if err != nil || len(p) != 2 || p[0].N != 5 {
		t.Fatalf("%v %v", p, err)
	}
	if p, _ = l.Page(ctx, p[1].N, 10); len(p) != 3 || p[0].N != 3 {
		t.Fatalf("%v", p)
	}
	var b bytes.Buffer
	if err := l.Export(ctx, &b); err != nil || strings.Count(b.String(), "\n") != 5 {
		t.Fatal(b.String(), err)
	}
}

func TestReveals(t *testing.T) {
	for name, c := range map[string]struct {
		q       string
		failure int64
	}{
		"edit":                 {q: "UPDATE audit_entries SET detail = 'something else' WHERE n = 3", failure: 3},
		"delete in the middle": {q: "DELETE FROM audit_entries WHERE n = 2", failure: 2},
		"delete the end":       {q: "DELETE FROM audit_entries WHERE n >= 4", failure: 4},
		"delete everything":    {q: "DELETE FROM audit_entries", failure: 1},
		"change the hash":      {q: "UPDATE audit_entries SET hash = 'x' WHERE n = 4", failure: 4},
		"renumber without one": {q: "DELETE FROM audit_entries WHERE n = 1; UPDATE audit_entries SET n = n - 1", failure: 1},
	} {
		t.Run(name, func(t *testing.T) {
			l, rpath := newOne(t)
			fill(t, l, 5)
			if v, _ := l.Verify(ctx); !v.Intact {
				t.Fatal("it should be intact")
			}
			tamper(t, rpath, c.q)
			v, err := l.Verify(ctx)
			if err != nil || v.Intact || v.FirstFailure == nil || *v.FirstFailure != c.failure {
				t.Fatalf("%+v %v", v, err)
			}
		})
	}
}

func TestBaseNotLeavesEdit(t *testing.T) {
	l, _ := newOne(t)
	fill(t, l, 1)
	for _, q := range []string{"UPDATE audit_entries SET ok = 0", "DELETE FROM audit_entries"} {
		if err := l.b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, q); return err }); err == nil {
			t.Fatalf("allowed: %s", q)
		}
	}
}

func TestCutAfterOfAnchor(t *testing.T) {
	l, rpath := newOne(t)
	fill(t, l, 5)
	if v, _ := l.Verify(ctx); !v.Intact {
		t.Fatal()
	}
	fill(t, l, 5) // without verifying in between
	tamper(t, rpath, "DELETE FROM audit_entries WHERE n > 7")
	if v, err := l.Verify(ctx); err != nil || v.Intact || *v.FirstFailure != 8 {
		t.Fatalf("%+v %v", v, err)
	}
	fill(t, l, 5) // writing on does not cover the cut
	if v, _ := l.Verify(ctx); v.Intact {
		t.Fatal("the cut was covered")
	}
}

func TestWithoutAnchorNotIsIntact(t *testing.T) {
	l, _ := newOne(t)
	fill(t, l, 3)
	if err := os.Remove(l.anchorPath); err != nil {
		t.Fatal(err)
	}
	if v, err := l.Verify(ctx); err != nil || v.Intact {
		t.Fatalf("%+v %v", v, err)
	}
	fill(t, l, 2)
	if v, _ := l.Verify(ctx); v.Intact {
		t.Fatal("writing does not restore the anchor by itself")
	}
}

func TestInsertedLinesWithoutAnchor(t *testing.T) {
	l, rpath := newOne(t)
	fill(t, l, 3)
	a := AuditEntry{N: 4, When: "2026-01-01T00:00:00Z", Who: "x", Since: "x", What: "x"}
	var previous string
	l.b.Reads().QueryRowContext(ctx, "SELECT hash FROM audit_entries WHERE n = 3").Scan(&previous)
	tamper(t, rpath, fmt.Sprintf("INSERT INTO audit_entries VALUES (4,'%s','x','x','x',NULL,NULL,NULL,0,'','%s')", a.When, chain(previous, a)))
	if v, err := l.Verify(ctx); err != nil || v.Intact || *v.FirstFailure != 4 {
		t.Fatalf("well chained but nobody anchored it: %+v %v", v, err)
	}
}

func TestCutsOfLightToAnchor(t *testing.T) {
	l, _ := newOne(t)
	fill(t, l, 3)
	intact := func(q string) {
		t.Helper()
		if v, err := l.Verify(ctx); err != nil || !v.Intact {
			t.Fatalf("%s: %+v %v", q, v, err)
		}
	}
	bad := errors.New("rolled back")
	if err := l.b.Tx(ctx, func(tx db.Querier) error { // anchored as pending and not committed
		if err := l.Record(ctx, tx, AuditEntry{What: "x"}); err != nil {
			return err
		}
		return bad
	}); !errors.Is(err, bad) {
		t.Fatal(err)
	}
	intact("transaction rolled back")
	fill(t, l, 1)
	intact("and then another")
	a, _, _ := l.readAnchor() // committed and the power went out before writing the anchor
	var before Tip
	l.b.Reads().QueryRowContext(ctx, "SELECT n, hash FROM audit_entries WHERE n = ?", a.N-1).Scan(&before.N, &before.Hash)
	l.saveAnchor(anchorPath{Tip: before, Pending: &a.Tip})
	intact("anchor not committed")
	fill(t, l, 2)
	intact("and it went on")
	if err := l.b.Tx(ctx, func(tx db.Querier) error { // two entries in one change
		return errors.Join(l.Record(ctx, tx, AuditEntry{What: "a"}), l.Record(ctx, tx, AuditEntry{What: "b"}), l.Record(ctx, tx, AuditEntry{What: "c"}))
	}); err != nil {
		t.Fatal(err)
	}
	intact("several in one")
	l.b.Tx(ctx, func(tx db.Querier) error {
		return errors.Join(l.Record(ctx, tx, AuditEntry{What: "a"}), l.Record(ctx, tx, AuditEntry{What: "b"}), bad)
	})
	intact("several in one, rolled back")
	fill(t, l, 1)
	intact("and it went on again")
}

func TestReanchorAfterRestore(t *testing.T) {
	l, rpath := newOne(t)
	fill(t, l, 3)
	old, _, _ := l.readAnchor() // the backup takes the anchor before the database
	fill(t, l, 2)
	l.saveAnchor(old)
	if v, _ := l.Verify(ctx); v.Intact {
		t.Fatal("there are unanchored lines")
	}
	if err := l.Reanchor(ctx, "test restore"); err != nil {
		t.Fatal(err)
	}
	v, err := l.Verify(ctx)
	p, _ := l.Page(ctx, 0, 1)
	if err != nil || !v.Intact || v.Lines != 6 || p[0].What != "reanchor audit log" {
		t.Fatal(v, p, err)
	}
	tamper(t, rpath, "DELETE FROM audit_entries WHERE n > 4")
	if err := l.Reanchor(ctx, "cover up"); err == nil {
		t.Fatal("reanchoring cannot cover a cut")
	}
}

func TestVerifyInOtherMachine(t *testing.T) {
	l, rpath := newOne(t)
	d := t.TempDir()
	exports := func() string {
		f, _ := os.Create(filepath.Join(d, "x.ndjson"))
		defer f.Close()
		l.Export(ctx, f)
		return f.Name()
	}
	recall := filepath.Join(d, "seen.json")
	for range 3 {
		fill(t, l, 4)
		if v, err := VerifyFile(exports(), recall); err != nil || !v.Intact {
			t.Fatal(v, err)
		}
	}
	tamper(t, rpath, "DELETE FROM audit_entries WHERE n > 10")
	os.Remove(l.anchorPath) // whoever controls the server can also delete the anchor: the other machine notices
	if v, err := VerifyFile(exports(), recall); err != nil || v.Intact || *v.FirstFailure != 11 {
		t.Fatal(v, err)
	}
	tamper2(t, rpath, "DELETE FROM audit_entries")
	if v, _ := VerifyFile(exports(), recall); v.Intact {
		t.Fatal("empty audit log")
	}
}

func tamper2(t *testing.T, rpath, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", rpath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// B1: the post-commit hook must not move the anchor backwards when another entry already moved it.
func TestAuditEntriesToTimeNotReturnAnchor(t *testing.T) {
	l, _ := newOne(t)
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			for range 25 {
				if err := l.Append(ctx, AuditEntry{Who: "admin", Since: "192.0.2.9", What: "test", OK: true}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	g.Wait()
	if v, err := l.Verify(ctx); err != nil || !v.Intact || v.Lines != 200 {
		t.Fatalf("%+v %v", v, err)
	}
}

// Entries written by 0.3 keep their Spanish «what» (the chain covers it); readers see the 0.4 value, the chain still verifies,
// and a search by the English value finds the old entries too.
func TestEntriesFrom03ReadInEnglish(t *testing.T) {
	l, _ := newOne(t)
	since := time.Now().Add(-time.Minute)
	for _, what := range []string{"auditoría: silenciar", "audit: silence"} {
		if err := l.Append(ctx, AuditEntry{Who: "ana", Since: "192.0.2.9", What: what, Object: Text("S11"), OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := l.Page(ctx, 0, 10)
	if err != nil || len(p) != 2 || p[0].What != "audit: silence" || p[1].What != "audit: silence" {
		t.Fatalf("%+v %v", p, err)
	}
	f, err := l.From(ctx, "audit: silence", "S11", since)
	if err != nil || len(f) != 2 || f[0].What != "audit: silence" {
		t.Fatalf("%+v %v", f, err)
	}
	if v, err := l.Verify(ctx); err != nil || !v.Intact {
		t.Fatal(v, err)
	}
}
