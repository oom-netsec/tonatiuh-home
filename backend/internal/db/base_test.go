package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

var ctx = context.Background()

func fsys(m map[string]string) fstest.MapFS {
	f := fstest.MapFS{}
	for k, v := range m {
		f[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return f
}

const one = "CREATE TABLE a (x INTEGER NOT NULL); INSERT INTO a VALUES (1);"

func TestMigratesTowardAheadWithArchive(t *testing.T) {
	rpath := filepath.Join(t.TempDir(), "x.db")
	b, err := Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	if c, _ := filepath.Glob(rpath + ".antes-*"); len(c) != 0 {
		t.Fatalf("una base nueva no necesita copia: %v", c)
	}
	two := fsys(map[string]string{"0001_a.sql": one, "0002_b.sql": "UPDATE a SET x = 2;"})
	b, err = Open(ctx, rpath, two, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	var x int
	if err := b.Reads().QueryRowContext(ctx, "SELECT x FROM a").Scan(&x); err != nil || x != 2 {
		t.Fatalf("x=%d %v", x, err)
	}
	b.Close()
	archives, _ := filepath.Glob(rpath + ".antes-*")
	if len(archives) != 1 {
		t.Fatalf("copias: %v", archives)
	}
	if i, _ := os.Stat(archives[0]); i.Mode().Perm() != 0o600 {
		t.Fatalf("la copia quedó con permisos %v", i.Mode())
	}
	d, _ := sql.Open("sqlite", archives[0])
	defer d.Close()
	if err := d.QueryRow("SELECT x FROM a").Scan(&x); err != nil || x != 1 {
		t.Fatalf("la copia no es la de antes: %d %v", x, err)
	}
	if _, err := Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one}), time.Now); err == nil {
		t.Fatal("un programa viejo abrió una base más nueva")
	}
	if _, err := Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one + " ", "0002_b.sql": "UPDATE a SET x = 2;"}), time.Now); err == nil {
		t.Fatal("aceptó una migración cambiada")
	}
}

func TestFailedMigrationNotLeavesNothingToAverages(t *testing.T) {
	rpath := filepath.Join(t.TempDir(), "x.db")
	b, err := Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	if _, err := Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one, "0002_b.sql": "UPDATE a SET x = 9; CREATE TABLE mala ("}), time.Now); err == nil {
		t.Fatal("no falló")
	}
	b, err = Open(ctx, rpath, fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var x int
	if b.Reads().QueryRowContext(ctx, "SELECT x FROM a").Scan(&x); x != 1 {
		t.Fatalf("quedó a medias: %d", x)
	}
}

func TestReadingNotWritesAndTxUndoes(t *testing.T) {
	b, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.Reads().ExecContext(ctx, "INSERT INTO a VALUES (5)"); err == nil {
		t.Fatal("la conexión de lectura escribió")
	}
	bad := errors.New("mal")
	if err := b.Tx(ctx, func(tx Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO a VALUES (5)"); err != nil {
			return err
		}
		return bad
	}); !errors.Is(err, bad) {
		t.Fatal(err)
	}
	var n int
	if b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM a").Scan(&n); n != 1 {
		t.Fatalf("n=%d", n)
	}
}

func TestMigrationsOutsideOfOrder(t *testing.T) {
	if _, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0002_b.sql": one}), time.Now); err == nil {
		t.Fatal("aceptó un hueco")
	}
}

// B2: con WAL y synchronous(NORMAL) un corte de luz puede perder la última transacción después de que el ancla de la bitácora
// (con fsync) ya avanzó: falsa alarma de «recortaron el final». Cada commit tiene que quedar en disco.
func TestEveryCommitRemainsInDisk(t *testing.T) {
	b, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	err = b.Tx(ctx, func(tx Querier) error {
		var n int
		if err := tx.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&n); err != nil {
			return err
		}
		if n != 2 { // FULL
			t.Errorf("synchronous = %d", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(ctx, filepath.Join(t.TempDir(), "s.db"), fsys(map[string]string{"0001_a.sql": one}), time.Now, Fast) // series: sin bitácora
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var n int
	if err := r.Tx(ctx, func(tx Querier) error { return tx.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&n) }); err != nil || n != 1 {
		t.Fatal("Rapida es NORMAL:", n, err)
	}
}

// Audit 0.3 D4: a panic inside Tx used to keep the only write connection taken: the next Tx waited forever.
func TestPanicInLooseTxConnection(t *testing.T) {
	b, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": one}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	func() {
		defer func() { _ = recover() }()
		_ = b.Tx(ctx, func(Querier) error { panic("boom") })
	}()
	c, end := context.WithTimeout(ctx, 5*time.Second)
	defer end()
	if err := b.Tx(c, func(Querier) error { return nil }); err != nil {
		t.Fatal("the write connection stayed taken:", err)
	}
}
