package base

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

const uno = "CREATE TABLE a (x INTEGER NOT NULL); INSERT INTO a VALUES (1);"

func TestMigraHaciaAdelanteConCopia(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "x.db")
	b, err := Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Cerrar()
	if c, _ := filepath.Glob(ruta + ".antes-*"); len(c) != 0 {
		t.Fatalf("una base nueva no necesita copia: %v", c)
	}
	dos := fsys(map[string]string{"0001_a.sql": uno, "0002_b.sql": "UPDATE a SET x = 2;"})
	b, err = Abrir(ctx, ruta, dos, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	var x int
	if err := b.Lee().QueryRowContext(ctx, "SELECT x FROM a").Scan(&x); err != nil || x != 2 {
		t.Fatalf("x=%d %v", x, err)
	}
	b.Cerrar()
	copias, _ := filepath.Glob(ruta + ".antes-*")
	if len(copias) != 1 {
		t.Fatalf("copias: %v", copias)
	}
	if i, _ := os.Stat(copias[0]); i.Mode().Perm() != 0o600 {
		t.Fatalf("la copia quedó con permisos %v", i.Mode())
	}
	d, _ := sql.Open("sqlite", copias[0])
	defer d.Close()
	if err := d.QueryRow("SELECT x FROM a").Scan(&x); err != nil || x != 1 {
		t.Fatalf("la copia no es la de antes: %d %v", x, err)
	}
	if _, err := Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno}), time.Now); err == nil {
		t.Fatal("un programa viejo abrió una base más nueva")
	}
	if _, err := Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno + " ", "0002_b.sql": "UPDATE a SET x = 2;"}), time.Now); err == nil {
		t.Fatal("aceptó una migración cambiada")
	}
}

func TestMigracionFallidaNoDejaNadaAMedias(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "x.db")
	b, err := Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Cerrar()
	if _, err := Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno, "0002_b.sql": "UPDATE a SET x = 9; CREATE TABLE mala ("}), time.Now); err == nil {
		t.Fatal("no falló")
	}
	b, err = Abrir(ctx, ruta, fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	var x int
	if b.Lee().QueryRowContext(ctx, "SELECT x FROM a").Scan(&x); x != 1 {
		t.Fatalf("quedó a medias: %d", x)
	}
}

func TestLecturaNoEscribeYTxDeshace(t *testing.T) {
	b, err := Abrir(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	if _, err := b.Lee().ExecContext(ctx, "INSERT INTO a VALUES (5)"); err == nil {
		t.Fatal("la conexión de lectura escribió")
	}
	mal := errors.New("mal")
	if err := b.Tx(ctx, func(tx Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO a VALUES (5)"); err != nil {
			return err
		}
		return mal
	}); !errors.Is(err, mal) {
		t.Fatal(err)
	}
	var n int
	if b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM a").Scan(&n); n != 1 {
		t.Fatalf("n=%d", n)
	}
}

func TestMigracionesFueraDeOrden(t *testing.T) {
	if _, err := Abrir(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0002_b.sql": uno}), time.Now); err == nil {
		t.Fatal("aceptó un hueco")
	}
}

// B2: con WAL y synchronous(NORMAL) un corte de luz puede perder la última transacción después de que el ancla de la bitácora
// (con fsync) ya avanzó: falsa alarma de «recortaron el final». Cada commit tiene que quedar en disco.
func TestCadaCommitQuedaEnDisco(t *testing.T) {
	b, err := Abrir(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	err = b.Tx(ctx, func(tx Consultor) error {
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
	r, err := Abrir(ctx, filepath.Join(t.TempDir(), "s.db"), fsys(map[string]string{"0001_a.sql": uno}), time.Now, Rapida) // series: sin bitácora
	if err != nil {
		t.Fatal(err)
	}
	defer r.Cerrar()
	var n int
	if err := r.Tx(ctx, func(tx Consultor) error { return tx.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&n) }); err != nil || n != 1 {
		t.Fatal("Rapida es NORMAL:", n, err)
	}
}

// Audit 0.3 D4: a panic inside Tx used to keep the only write connection taken: the next Tx waited forever.
func TestPanicoEnTxSueltaLaConexion(t *testing.T) {
	b, err := Abrir(ctx, filepath.Join(t.TempDir(), "x.db"), fsys(map[string]string{"0001_a.sql": uno}), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	func() {
		defer func() { _ = recover() }()
		_ = b.Tx(ctx, func(Consultor) error { panic("boom") })
	}()
	c, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	if err := b.Tx(c, func(Consultor) error { return nil }); err != nil {
		t.Fatal("the write connection stayed taken:", err)
	}
}
