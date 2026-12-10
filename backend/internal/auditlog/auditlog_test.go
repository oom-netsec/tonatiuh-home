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

// alterar simula a alguien con acceso al archivo: quita los candados y ejecuta q.
func tamper(t *testing.T, rpath, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", rpath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("DROP TRIGGER asientos_no_cambia; DROP TRIGGER asientos_no_borra; " + q); err != nil {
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
		"editar":            {q: "UPDATE audit_entries SET detail = 'otra cosa' WHERE n = 3", failure: 3},
		"borrar en medio":   {q: "DELETE FROM audit_entries WHERE n = 2", failure: 2},
		"borrar el final":   {q: "DELETE FROM audit_entries WHERE n >= 4", failure: 4},
		"borrar todo":       {q: "DELETE FROM audit_entries", failure: 1},
		"cambiar el hash":   {q: "UPDATE audit_entries SET hash = 'x' WHERE n = 4", failure: 4},
		"renumerar sin uno": {q: "DELETE FROM audit_entries WHERE n = 1; UPDATE audit_entries SET n = n - 1", failure: 1},
	} {
		t.Run(name, func(t *testing.T) {
			l, rpath := newOne(t)
			fill(t, l, 5)
			if v, _ := l.Verify(ctx); !v.Intact {
				t.Fatal("debía estar íntegra")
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
			t.Fatalf("dejó: %s", q)
		}
	}
}

func TestCutAfterOfAnchor(t *testing.T) {
	l, rpath := newOne(t)
	fill(t, l, 5)
	if v, _ := l.Verify(ctx); !v.Intact {
		t.Fatal()
	}
	fill(t, l, 5) // sin verificar en medio
	tamper(t, rpath, "DELETE FROM audit_entries WHERE n > 7")
	if v, err := l.Verify(ctx); err != nil || v.Intact || *v.FirstFailure != 8 {
		t.Fatalf("%+v %v", v, err)
	}
	fill(t, l, 5) // seguir escribiendo no tapa el corte
	if v, _ := l.Verify(ctx); v.Intact {
		t.Fatal("se tapó el corte")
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
		t.Fatal("escribir no repone el ancla sola")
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
		t.Fatalf("bien encadenado pero nadie lo ancló: %+v %v", v, err)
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
	bad := errors.New("se deshizo")
	if err := l.b.Tx(ctx, func(tx db.Querier) error { // ancló como pendiente y no se confirmó
		if err := l.Record(ctx, tx, AuditEntry{What: "x"}); err != nil {
			return err
		}
		return bad
	}); !errors.Is(err, bad) {
		t.Fatal(err)
	}
	intact("transacción deshecha")
	fill(t, l, 1)
	intact("y después otra")
	a, _, _ := l.readAnchor() // confirmó y se fue la luz antes de escribir el ancla
	var before Tip
	l.b.Reads().QueryRowContext(ctx, "SELECT n, hash FROM audit_entries WHERE n = ?", a.N-1).Scan(&before.N, &before.Hash)
	l.saveAnchor(anchorPath{Tip: before, Pending: &a.Tip})
	intact("sin confirmar el ancla")
	fill(t, l, 2)
	intact("y siguió")
	if err := l.b.Tx(ctx, func(tx db.Querier) error { // dos asientos en un cambio
		return errors.Join(l.Record(ctx, tx, AuditEntry{What: "a"}), l.Record(ctx, tx, AuditEntry{What: "b"}), l.Record(ctx, tx, AuditEntry{What: "c"}))
	}); err != nil {
		t.Fatal(err)
	}
	intact("varios en uno")
	l.b.Tx(ctx, func(tx db.Querier) error {
		return errors.Join(l.Record(ctx, tx, AuditEntry{What: "a"}), l.Record(ctx, tx, AuditEntry{What: "b"}), bad)
	})
	intact("varios en uno, deshechos")
	fill(t, l, 1)
	intact("y siguió otra vez")
}

func TestReanchorAfterRestore(t *testing.T) {
	l, rpath := newOne(t)
	fill(t, l, 3)
	old, _, _ := l.readAnchor() // la copia toma el ancla antes que la base
	fill(t, l, 2)
	l.saveAnchor(old)
	if v, _ := l.Verify(ctx); v.Intact {
		t.Fatal("hay renglones sin anclar")
	}
	if err := l.Reanchor(ctx, "restauración de prueba"); err != nil {
		t.Fatal(err)
	}
	v, err := l.Verify(ctx)
	p, _ := l.Page(ctx, 0, 1)
	if err != nil || !v.Intact || v.Lines != 6 || p[0].What != "reanchor audit log" {
		t.Fatal(v, p, err)
	}
	tamper(t, rpath, "DELETE FROM audit_entries WHERE n > 4")
	if err := l.Reanchor(ctx, "tapar"); err == nil {
		t.Fatal("reanclar no sirve para tapar un corte")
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
	os.Remove(l.anchorPath) // quien manda en el servidor también puede borrar el ancla: la otra máquina lo nota
	if v, err := VerifyFile(exports(), recall); err != nil || v.Intact || *v.FirstFailure != 11 {
		t.Fatal(v, err)
	}
	tamper2(t, rpath, "DELETE FROM audit_entries")
	if v, _ := VerifyFile(exports(), recall); v.Intact {
		t.Fatal("bitácora vacía")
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

// B1: el gancho tras confirmar no debe pisar el ancla hacia atrás cuando otro asiento ya la movió.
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
