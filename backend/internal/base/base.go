// Package base abre las bases SQLite (WAL) y aplica sus migraciones: numeradas, solo hacia adelante y con copia previa.
package base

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

	_ "modernc.org/sqlite" // SQLite en Go puro (sin cgo)
)

const copiasPrevias = 3

// Base es una base abierta: una sola conexión escribe, unas pocas leen.
type Base struct {
	escribe, lee *sql.DB
	Ruta         string
}

// Consultor es lo común entre la base y una transacción.
type Consultor interface {
	ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row
}

// Opcion al abrir.
type Opcion int

// Rapida: synchronous(NORMAL) con WAL; un corte de luz puede perder la última transacción. Solo para una base sin bitácora (series):
// la de operación va en FULL para que ningún commit quede detrás del ancla (B2).
const Rapida Opcion = 1

func dsn(ruta string, soloLectura, rapida bool) string {
	sinc := "synchronous(FULL)"
	if rapida {
		sinc = "synchronous(NORMAL)"
	}
	q := url.Values{"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", sinc, "foreign_keys(1)", "cache_size(-1024)"}}
	if soloLectura {
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Set("_txlock", "immediate")
	}
	return "file:" + ruta + "?" + q.Encode()
}

// Abrir abre (o crea, 600) la base y la deja en la última migración de migr.
func Abrir(ctx context.Context, ruta string, migr fs.FS, ahora func() time.Time, o ...Opcion) (*Base, error) {
	rapida := slices.Contains(o, Rapida)
	if f, err := os.OpenFile(ruta, os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return nil, err
	} else if err := f.Close(); err != nil {
		return nil, err
	}
	e, err := sql.Open("sqlite", dsn(ruta, false, rapida))
	if err != nil {
		return nil, err
	}
	e.SetMaxOpenConns(1)
	b := &Base{escribe: e, Ruta: ruta}
	if err := b.migrar(ctx, migr, ahora); err != nil {
		_ = e.Close()
		return nil, fmt.Errorf("base %s: %w", filepath.Base(ruta), err)
	}
	l, err := sql.Open("sqlite", dsn(ruta, true, rapida))
	if err != nil {
		_ = e.Close()
		return nil, err
	}
	l.SetMaxOpenConns(3)
	l.SetConnMaxIdleTime(time.Minute)
	b.lee = l
	return b, nil
}

// Cerrar cierra las conexiones.
func (b *Base) Cerrar() error { return errors.Join(b.lee.Close(), b.escribe.Close()) }

// Lee es la conexión de solo lectura.
func (b *Base) Lee() Consultor { return b.lee }

// Tx corre f en una transacción de escritura: todo o nada.
func (b *Base) Tx(ctx context.Context, f func(Consultor) error) error {
	tx, err := b.escribe.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	c := &conGanchos{Tx: tx}
	defer tx.Rollback() // a panic in f must not keep the only write connection (audit 0.3 D4); after Commit it does nothing
	if err := f(c); err != nil {
		return errors.Join(err, ignorarCerrada(tx.Rollback()))
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, g := range c.despues {
		g()
	}
	return nil
}

// conGanchos es la transacción más lo que se hace solo si se confirma, y datos que viven lo que ella.
type conGanchos struct {
	*sql.Tx
	despues []func()
	datos   map[string]any
}

// AlConfirmar corre f después de confirmar; si se deshace, no corre.
func (c *conGanchos) AlConfirmar(f func()) { c.despues = append(c.despues, f) }

// Dato guardado en esta transacción.
func (c *conGanchos) Dato(k string) any { return c.datos[k] }

// PonerDato lo guarda.
func (c *conGanchos) PonerDato(k string, v any) {
	if c.datos == nil {
		c.datos = map[string]any{}
	}
	c.datos[k] = v
}

func ignorarCerrada(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// Copiar deja en destino (que no debe existir) una copia consistente.
func (b *Base) Copiar(ctx context.Context, destino string) error {
	c, err := sql.Open("sqlite", dsn(b.Ruta, false, false)) // conexión aparte: copiar no detiene a quien escribe
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "VACUUM INTO ?", destino)
	if err = errors.Join(err, c.Close()); err != nil {
		return err
	}
	return os.Chmod(destino, 0o600)
}

type migracion struct {
	n                 int
	nombre, sql, suma string
}

func leerMigraciones(migr fs.FS) ([]migracion, error) {
	archivos, err := fs.Glob(migr, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(archivos)
	var ms []migracion
	for i, a := range archivos {
		n, err := strconv.Atoi(strings.SplitN(a, "_", 2)[0])
		if err != nil || n != i+1 {
			return nil, fmt.Errorf("migración fuera de orden: %s", a)
		}
		t, err := fs.ReadFile(migr, a)
		if err != nil {
			return nil, err
		}
		s := sha256.Sum256(t)
		ms = append(ms, migracion{n, a, string(t), hex.EncodeToString(s[:])})
	}
	return ms, nil
}

func (b *Base) migrar(ctx context.Context, migr fs.FS, ahora func() time.Time) error {
	ms, err := leerMigraciones(migr)
	if err != nil {
		return err
	}
	if _, err := b.escribe.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migraciones (n INTEGER PRIMARY KEY, nombre TEXT NOT NULL, suma TEXT NOT NULL, cuando TEXT NOT NULL)`); err != nil {
		return err
	}
	hechas, err := b.hechas(ctx)
	if err != nil {
		return err
	}
	if len(hechas) > len(ms) {
		return fmt.Errorf("la base está en la migración %d y este programa solo conoce hasta la %d: no se toca", len(hechas), len(ms))
	}
	for i, h := range hechas {
		if h != ms[i].suma {
			return fmt.Errorf("la migración %s cambió después de aplicarse", ms[i].nombre)
		}
	}
	pendientes := ms[len(hechas):]
	if len(pendientes) == 0 {
		return nil
	}
	if len(hechas) > 0 {
		if err := b.copiaPrevia(ctx, len(hechas), ahora()); err != nil {
			return fmt.Errorf("copia previa a migrar: %w", err)
		}
	}
	for _, m := range pendientes {
		if err := b.Tx(ctx, func(tx Consultor) error {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO migraciones VALUES (?,?,?,?)", m.n, m.nombre, m.suma, ahora().UTC().Format(time.RFC3339))
			return err
		}); err != nil {
			return fmt.Errorf("migración %s: %w", m.nombre, err)
		}
	}
	return nil
}

func (b *Base) hechas(ctx context.Context) ([]string, error) {
	filas, err := b.escribe.QueryContext(ctx, "SELECT n, suma FROM migraciones ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var r []string
	for filas.Next() {
		var n int
		var s string
		if err := filas.Scan(&n, &s); err != nil {
			return nil, err
		}
		if n != len(r)+1 {
			return nil, fmt.Errorf("falta la migración %d en la base", len(r)+1)
		}
		r = append(r, s)
	}
	return r, filas.Err()
}

func (b *Base) copiaPrevia(ctx context.Context, n int, t time.Time) error {
	destino := fmt.Sprintf("%s.antes-%04d-%s", b.Ruta, n+1, t.UTC().Format("20060102T150405.000"))
	if err := b.Copiar(ctx, destino); err != nil {
		return err
	}
	viejas, err := filepath.Glob(b.Ruta + ".antes-*")
	if err != nil {
		return err
	}
	sort.Slice(viejas, func(i, j int) bool { return fecha(viejas[i]) < fecha(viejas[j]) })
	for len(viejas) > copiasPrevias {
		if err := os.Remove(viejas[0]); err != nil {
			return err
		}
		viejas = viejas[1:]
	}
	return nil
}

func fecha(copia string) string { return copia[strings.LastIndex(copia, "-")+1:] }
