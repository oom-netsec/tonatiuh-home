package auditlog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"tonatiuh/backend/internal/db"
)

// Punta de la cadena: un renglón y su hash.
type Tip struct {
	N    int64  `json:"n"`
	Hash string `json:"hash"`
}

// ancla vive en un archivo aparte de la base. Antes de confirmar un renglón se escribe como pendiente; después, como confirmado:
// si se va la luz en medio, la punta es una de las dos. Cualquier otra cosa es un corte o un renglón metido.
type anchorPath struct {
	Tip
	Pending *Tip `json:"pendiente,omitempty"`
}

func (a anchorPath) accepts(p Tip) bool {
	return a.Tip == p || a.Pending != nil && *a.Pending == p
}

func (l *AuditLog) readAnchor() (a anchorPath, there bool, err error) {
	d, err := os.ReadFile(l.anchorPath)
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err == nil {
		err = json.Unmarshal(d, &a)
	}
	if err != nil {
		return a, false, fmt.Errorf("ancla de la bitácora: %w", err)
	}
	return a, true, nil
}

func (l *AuditLog) saveAnchor(a anchorPath) error {
	d, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return write(l.anchorPath, d)
}

func write(rpath string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(rpath), ".ancla-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), rpath)
}

// anclar el renglón que se está por confirmar. Si la punta de la base no es la anclada, alguien la tocó: el ancla se queda donde
// estaba, como evidencia, y el verificador falla; se sigue anotando.
func (l *AuditLog) anchor(tx db.Querier, previous, newOne Tip) error {
	if l.anchorPath == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, there, err := l.readAnchor()
	if err != nil {
		return err
	}
	if !there && previous.N > 0 || there && !a.accepts(previous) {
		return nil
	}
	firm := previous
	if l.same(tx, previous) { // segundo asiento del mismo cambio: lo confirmado sigue siendo lo de antes
		firm = a.Tip
	}
	if err := l.saveAnchor(anchorPath{Tip: firm, Pending: &newOne}); err != nil {
		return err // sin ancla no hay asiento, y sin asiento no hay cambio
	}
	if c, is := tx.(interface{ OnConfirm(func()) }); is {
		c.OnConfirm(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if b, there, err := l.readAnchor(); err == nil && there && b.Pending != nil && *b.Pending == newOne {
				_ = l.saveAnchor(anchorPath{Tip: newOne}) // si falla, la pendiente sigue valiendo
			}
		})
	}
	return nil
}

// misma: el renglón previo lo escribió esta misma transacción (dos asientos en un cambio).
func (l *AuditLog) same(tx db.Querier, p Tip) bool {
	m, is := tx.(interface{ Datum(string) any })
	return is && m.Datum("punta") == p
}

func (l *AuditLog) remember(tx db.Querier, p Tip) {
	if m, is := tx.(interface{ SetDatum(string, any) }); is {
		m.SetDatum("punta", p)
	}
}

// Reanclar es para el operador, después de restaurar una copia: acepta la punta de hoy si la cadena está entera y el ancla que hay
// es parte de ella (la copia trae un ancla más vieja). Deja rastro.
func (l *AuditLog) Reanchor(ctx context.Context, reason string) error {
	err := l.b.Tx(ctx, func(tx db.Querier) error {
		l.mu.Lock()
		defer l.mu.Unlock()
		a, there, err := l.readAnchor()
		if err != nil {
			return err
		}
		c := str{known: a.Tip}
		if err := walk(ctx, tx, "ORDER BY n", nil, c.step); err != nil {
			return err
		}
		if c.failure != nil || there && !c.seen {
			return errors.New("la cadena no está entera, o no contiene lo que ya estaba anclado: no se reancla")
		}
		return l.saveAnchor(anchorPath{Tip: c.tip})
	})
	if err != nil {
		return err
	}
	return l.Append(ctx, AuditEntry{Who: "la consola", Since: "127.0.0.1", What: "reanclar bitácora", OK: true, Detail: reason})
}

// cadena recorre renglones y anota la primera falla.
type str struct {
	tip, known Tip
	seen       bool // pasó por la conocida, con su mismo hash
	lines      int64
	failure    *int64
}

func (c *str) bad(n int64) {
	if c.failure == nil {
		c.failure = &n
	}
}

func (c *str) step(a AuditEntry) error {
	c.lines++
	if c.known.N == 0 {
		c.seen = true
	}
	if a.N != c.tip.N+1 {
		c.bad(c.tip.N + 1)
	}
	if a.Hash != chain(c.tip.Hash, a) {
		c.bad(a.N)
	}
	c.tip = Tip{a.N, a.Hash}
	if a.N == c.known.N {
		if c.seen = a.Hash == c.known.Hash; !c.seen {
			c.bad(a.N)
		}
	}
	return nil
}

// VerificarExportada revisa, en otra máquina y sin la base, lo que da «exportar»: que la cadena esté entera y que contenga lo último
// que esa máquina ya había visto. Devuelve la punta para guardarla allá: así nadie en el servidor puede cortar ni rehacer lo ya visto.
func VerifyExported(r io.Reader, known Tip) (Verification, Tip, error) {
	c := str{known: known, seen: known.N == 0}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 16<<20)
	for s.Scan() {
		var a AuditEntry
		if err := json.Unmarshal(s.Bytes(), &a); err != nil {
			return Verification{}, Tip{}, fmt.Errorf("renglón %d ilegible", c.lines+1)
		}
		_ = c.step(a)
	}
	if err := s.Err(); err != nil {
		return Verification{}, Tip{}, err
	}
	if !c.seen {
		c.bad(c.tip.N + 1) // recortaron lo que ya se había visto
	}
	return Verification{Intact: c.failure == nil, Lines: c.lines, FirstFailure: c.failure}, c.tip, nil
}

// VerificarArchivo hace lo mismo con archivos: la exportación, y dónde recuerda esta máquina la última punta vista.
func VerifyFile(exported, recall string) (Verification, error) {
	var p Tip
	d, err := os.ReadFile(recall)
	if err == nil {
		err = json.Unmarshal(d, &p)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Verification{}, err
	}
	f, err := os.Open(exported)
	if err != nil {
		return Verification{}, err
	}
	defer f.Close()
	v, tip, err := VerifyExported(f, p)
	if err != nil || !v.Intact {
		return v, err
	}
	if d, err = json.Marshal(tip); err != nil {
		return v, err
	}
	return v, write(recall, d)
}
