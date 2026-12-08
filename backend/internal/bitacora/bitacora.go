// Package bitacora guarda quién hizo qué. Cada renglón lleva el hash del anterior: un cambio, un hueco o un recorte se notan.
package bitacora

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

	"tonatiuh/backend/internal/base"
)

// Asiento es un renglón. N, Cuando y Hash los pone la bitácora.
// SoloAdmin separates, in an entry's detail, what a device said (with its addresses): only the admin sees what follows it.
const SoloAdmin = " · lo que dijo: "

// ConCrudo: the detail, plus what the device said after SoloAdmin (when it says something else).
func ConCrudo(detalle, crudo string) string {
	if crudo == "" || crudo == detalle {
		return detalle
	}
	return detalle + SoloAdmin + crudo
}

type Asiento struct {
	N       int64   `json:"n"`
	Cuando  string  `json:"cuando"`
	Quien   string  `json:"quien"`
	Desde   string  `json:"desde"`
	Que     string  `json:"que"`
	Objeto  *string `json:"objeto"`
	Antes   *string `json:"antes"`
	Despues *string `json:"despues"`
	OK      bool    `json:"ok"`
	Detalle string  `json:"detalle"`
	Hash    string  `json:"hash"`
}

const columnas = "n, cuando, quien, desde, que, objeto, antes, despues, ok, detalle, hash"

// Bitacora escribe y verifica la cadena. El ancla es un archivo aparte con el último renglón confirmado.
type Bitacora struct {
	b     *base.Base
	ancla string
	ahora func() time.Time
	mu    sync.Mutex // leer y reescribir el ancla va junto: el gancho tras confirmar corre fuera de la transacción
}

// Nueva usa la base de operación; ancla es la ruta del archivo de anclaje («» = sin ancla).
func Nueva(b *base.Base, ancla string, ahora func() time.Time) *Bitacora {
	return &Bitacora{b: b, ancla: ancla, ahora: ahora}
}

// Texto convierte un texto en apuntador; vacío es nulo.
func Texto(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func encadenar(previo string, a Asiento) string {
	a.Hash = ""
	j, err := json.Marshal(a)
	if err != nil {
		panic(err) // un Asiento solo tiene textos, enteros y booleanos
	}
	s := sha256.Sum256(append([]byte(previo+"\n"), j...))
	return hex.EncodeToString(s[:])
}

// Anotar agrega un renglón en la transacción dada, para que quede junto con el cambio que describe.
func (l *Bitacora) Anotar(ctx context.Context, tx base.Consultor, a Asiento) error {
	var previo string
	err := tx.QueryRowContext(ctx, "SELECT n, hash FROM asientos ORDER BY n DESC LIMIT 1").Scan(&a.N, &previo)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	antes := Punta{a.N, previo}
	a.N++
	a.Cuando = l.ahora().UTC().Format(time.RFC3339Nano)
	a.Hash = encadenar(previo, a)
	if err := l.anclar(tx, antes, Punta{a.N, a.Hash}); err != nil {
		return err
	}
	l.recordar(tx, Punta{a.N, a.Hash})
	_, err = tx.ExecContext(ctx, "INSERT INTO asientos ("+columnas+") VALUES (?,?,?,?,?,?,?,?,?,?,?)",
		a.N, a.Cuando, a.Quien, a.Desde, a.Que, a.Objeto, a.Antes, a.Despues, a.OK, a.Detalle, a.Hash)
	return err
}

// Asentar agrega un renglón en su propia transacción.
func (l *Bitacora) Asentar(ctx context.Context, a Asiento) error {
	return l.b.Tx(ctx, func(tx base.Consultor) error { return l.Anotar(ctx, tx, a) })
}

func recorrer(ctx context.Context, c base.Consultor, donde string, args []any, f func(Asiento) error) error {
	filas, err := c.QueryContext(ctx, "SELECT "+columnas+" FROM asientos "+donde, args...)
	if err != nil {
		return err
	}
	defer filas.Close()
	for filas.Next() {
		var a Asiento
		if err := filas.Scan(&a.N, &a.Cuando, &a.Quien, &a.Desde, &a.Que, &a.Objeto, &a.Antes, &a.Despues, &a.OK, &a.Detalle, &a.Hash); err != nil {
			return err
		}
		if err := f(a); err != nil {
			return err
		}
	}
	return filas.Err()
}

// Pagina devuelve hasta limite renglones, del más nuevo al más viejo, anteriores a antesDe (0 = desde el final).
func (l *Bitacora) Pagina(ctx context.Context, antesDe int64, limite int) ([]Asiento, error) {
	donde, args := "ORDER BY n DESC LIMIT ?", []any{limite}
	if antesDe > 0 {
		donde, args = "WHERE n < ? ORDER BY n DESC LIMIT ?", []any{antesDe, limite}
	}
	r := []Asiento{}
	err := recorrer(ctx, l.b.Lee(), donde, args, func(a Asiento) error { r = append(r, a); return nil })
	return r, err
}

// De un objeto, los que dicen «que», desde un momento y en orden.
func (l *Bitacora) De(ctx context.Context, que, objeto string, desde time.Time) ([]Asiento, error) {
	r := []Asiento{}
	err := recorrer(ctx, l.b.Lee(), "WHERE que = ? AND objeto = ? AND cuando >= ? ORDER BY n", []any{que, objeto, desde.UTC().Format("2006-01-02T15:04:05")}, func(a Asiento) error { r = append(r, a); return nil })
	return r, err
}

// Exportar escribe la bitácora entera, un JSON por línea.
func (l *Bitacora) Exportar(ctx context.Context, w io.Writer) error {
	e := json.NewEncoder(w)
	return recorrer(ctx, l.b.Lee(), "ORDER BY n", nil, func(a Asiento) error { return e.Encode(a) })
}

// Verificacion es el resultado de recorrer la cadena.
type Verificacion struct {
	Integra      bool
	Renglones    int64
	PrimeraFalla *int64
	Verificada   time.Time
}

// Verificar recorre la cadena y la compara con el ancla: cada renglón confirmado está anclado, así que sobra o falta cualquiera se nota.
// Corre dentro de una escritura para que nadie agregue a la mitad.
func (l *Bitacora) Verificar(ctx context.Context) (Verificacion, error) {
	v := Verificacion{Verificada: l.ahora().UTC()}
	err := l.b.Tx(ctx, func(tx base.Consultor) error {
		a, hay, err := ancla{}, false, error(nil)
		if l.ancla != "" {
			if a, hay, err = l.leerAncla(); err != nil {
				return err
			}
		}
		c := cadena{conocida: a.Punta}
		if err := recorrer(ctx, tx, "ORDER BY n", nil, c.paso); err != nil {
			return err
		}
		switch {
		case l.ancla == "" || a.acepta(c.punta):
		case !hay:
			c.mal(1) // hay renglones y nadie los ancló: borraron el ancla
		case c.punta.N < a.N:
			c.mal(c.punta.N + 1) // recortaron el final
		default:
			c.mal(a.N + 1) // renglones que nadie ancló
		}
		v.Integra, v.Renglones, v.PrimeraFalla = c.falla == nil, c.renglones, c.falla
		return nil
	})
	return v, err
}
