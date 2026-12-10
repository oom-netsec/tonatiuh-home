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

// Tip is the chain's tip: a line and its hash.
type Tip struct {
	N    int64  `json:"n"`
	Hash string `json:"hash"`
}

// anchorPath lives in a file apart from the database. Before a line is committed it is written as pending; afterwards, as committed:
// if the power goes out in between, the tip is one of the two. Anything else is a cut or an inserted line.
type anchorPath struct {
	Tip
	Pending *Tip `json:"pending,omitempty"`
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
		return a, false, fmt.Errorf("audit log anchor: %w", err)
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
	f, err := os.CreateTemp(filepath.Dir(rpath), ".anchor-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), rpath)
}

// anchor anchors the line about to be committed. If the database's tip is not the anchored one, someone touched it: the anchor stays
// where it was, as evidence, and the verifier fails; recording goes on.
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
	if l.same(tx, previous) { // second entry of the same change: what is committed is still the previous one
		firm = a.Tip
	}
	if err := l.saveAnchor(anchorPath{Tip: firm, Pending: &newOne}); err != nil {
		return err // no anchor, no entry; no entry, no change
	}
	if c, es := tx.(interface{ OnConfirm(func()) }); es {
		c.OnConfirm(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if b, there, err := l.readAnchor(); err == nil && there && b.Pending != nil && *b.Pending == newOne {
				_ = l.saveAnchor(anchorPath{Tip: newOne}) // if it fails, the pending one still holds
			}
		})
	}
	return nil
}

// same reports whether this same transaction wrote the previous line (two entries in one change).
func (l *AuditLog) same(tx db.Querier, p Tip) bool {
	m, es := tx.(interface{ Datum(string) any })
	return es && m.Datum("peak") == p
}

func (l *AuditLog) remember(tx db.Querier, p Tip) {
	if m, es := tx.(interface{ SetDatum(string, any) }); es {
		m.SetDatum("peak", p)
	}
}

// Reanchor is for the operator, after restoring a backup: it accepts today's tip if the chain is whole and the existing anchor
// is part of it (the backup carries an older anchor). It leaves a trace.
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
			return errors.New("the chain is not whole, or does not contain what was already anchored: not reanchoring")
		}
		return l.saveAnchor(anchorPath{Tip: c.tip})
	})
	if err != nil {
		return err
	}
	return l.Append(ctx, AuditEntry{Who: "console", Since: "127.0.0.1", What: "reanchor audit log", OK: true, Detail: reason})
}

// str walks lines and notes the first failure.
type str struct {
	tip, known Tip
	seen       bool // it went past the known one, with the same hash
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

// VerifyExported checks, on another machine and without the database, what «export» gives: that the chain is whole and contains the last
// thing that machine had already seen. It returns the tip to store there: so nobody on the server can cut or redo what was already seen.
func VerifyExported(r io.Reader, known Tip) (Verification, Tip, error) {
	c := str{known: known, seen: known.N == 0}
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 16<<20)
	for s.Scan() {
		var a AuditEntry
		if err := json.Unmarshal(s.Bytes(), &a); err != nil {
			return Verification{}, Tip{}, fmt.Errorf("line %d unreadable", c.lines+1)
		}
		_ = c.step(a)
	}
	if err := s.Err(); err != nil {
		return Verification{}, Tip{}, err
	}
	if !c.seen {
		c.bad(c.tip.N + 1) // what had already been seen was cut
	}
	return Verification{Intact: c.failure == nil, Lines: c.lines, FirstFailure: c.failure}, c.tip, nil
}

// VerifyFile does the same with files: the export, and where this machine remembers the last tip it saw.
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
