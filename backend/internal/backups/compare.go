package backups

import (
	"context"
	"slices"
	"strings"

	"tonatiuh/backend/internal/templates"
)

// Row of a comparison: the two WHOLE configurations side by side.
type Row struct {
	T      string // same | change | remove | add
	A, B   *string
	NA, NB *int
}

// Comparison of two texts.
type Comparison struct {
	A, B                   string
	Changes, Removes, Adds int
	Rows                   []Row
}

const maxPair = 40_000 // larger blocks are paired by position

func ignorable(l string) bool { return strings.TrimSpace(l) == "" || noise.MatchString(l) }

func keyName(l string) string {
	if ignorable(l) {
		return ""
	}
	return l
}

// chunk: a line already split: comparing two doesn't split them again.
type chunk struct {
	ignores bool
	indent  int
	order   string // first word
	words   int
	unique  map[string]bool
}

func split(ls []string) []chunk {
	r := make([]chunk, len(ls))
	for i, l := range ls {
		if r[i].ignores = ignorable(l); r[i].ignores {
			continue
		}
		p := strings.Fields(l)
		r[i] = chunk{indent: len(l) - len(strings.TrimLeft(l, " \t")), order: p[0], words: len(p), unique: map[string]bool{}}
		for _, x := range p {
			r[i].unique[x] = true
		}
	}
	return r
}

// similar 0–1: words in common; 0 if they are not the same command (first word and indentation): that is removing and adding, not changing.
func similar(x, y chunk) float64 {
	if x.ignores || y.ignores {
		if x.ignores && y.ignores {
			return .5
		}
		return 0
	}
	if x.order != y.order || x.indent != y.indent {
		return 0
	}
	n := 0
	for p := range x.unique {
		if y.unique[p] {
			n++
		}
	}
	return float64(n) / float64(max(x.words, y.words))
}

// job bounds what a comparison costs: anyone with a session can ask for one. When it runs out, what is left comes out as a block replacement.
type job struct {
	ctx     context.Context
	remains int
}

const (
	maxJob    = 20_000_000 // steps; a real configuration (800 lines) doesn't reach 1 million
	cellSteps = 8          // what comparing two lines weighs against one step of looking for matches
)

// spends n steps; false if there is nothing left or the request was cut off.
func (t *job) spends(n int) bool {
	t.remains -= n
	return t.remains > 0 && t.ctx.Err() == nil
}

type pair struct{ i, j int } // -1 = no pair

func byPosition(n, m int) []pair {
	r := make([]pair, 0, max(n, m))
	for k := range max(n, m) {
		p := pair{-1, -1}
		if k < n {
			p.i = k
		}
		if k < m {
			p.j = k
		}
		r = append(r, p)
	}
	return r
}

// pairUp in order, joining each line with the one most like it.
func pairUp(t *job, xs, ys []chunk) []pair {
	n, m := len(xs), len(ys)
	if n*m > maxPair || !t.spends(cellSteps*n*m) {
		return byPosition(n, m)
	}
	best, s := make([][]float64, n+1), make([][]float64, n)
	for i := range best {
		best[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		s[i] = make([]float64, m)
		for j := m - 1; j >= 0; j-- {
			s[i][j] = similar(xs[i], ys[j])
			best[i][j] = max(best[i+1][j], best[i][j+1])
			if s[i][j] > 0 {
				best[i][j] = max(best[i][j], s[i][j]+best[i+1][j+1])
			}
		}
	}
	var r []pair
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && s[i][j] > 0 && best[i][j] == s[i][j]+best[i+1][j+1]:
			r = append(r, pair{i, j})
			i, j = i+1, j+1
		case i < n && (j == m || best[i][j] == best[i+1][j]):
			r = append(r, pair{i, -1})
			i++
		default:
			r = append(r, pair{-1, j})
			j++
		}
	}
	return r
}

type blk struct{ i, j, n int }

// matches: longest equal blocks, recursive (Ratcliff/Obershelp), like the previous app.
func matches(t *job, a, b []string) []blk {
	where := map[string][]int{}
	for j, x := range b {
		where[x] = append(where[x], j)
	}
	var r []blk
	// long[j+1]: how many lines in a row match up to b[j]
	long, new := make([]int, len(b)+1), make([]int, len(b)+1)
	var rec func(i0, i1, j0, j1 int)
	rec = func(i0, i1, j0, j1 int) {
		if i0 >= i1 || j0 >= j1 {
			return
		}
		best := blk{i0, j0, 0}
		en := func(i int) []int { // the places of a[i] inside [j0, j1)
			l := where[a[i]]
			d, _ := slices.BinarySearch(l, j0)
			h, _ := slices.BinarySearch(l, j1)
			return l[d:h]
		}
		var before []int // what has to be cleaned from long
		continues := true
		for i := i0; i < i1 && continues; i++ {
			l := en(i)
			for _, j := range l {
				k := long[j] + 1
				new[j+1] = k
				if k > best.n {
					best = blk{i - k + 1, j - k + 1, k}
				}
			}
			for _, j := range before {
				long[j+1] = 0
			}
			long, new, before = new, long, l
			continues = t.spends(len(l) + 1)
		}
		for _, j := range before {
			long[j+1] = 0
		}
		if best.n == 0 {
			return
		}
		if !continues {
			return // no budget left: this whole stretch is a replacement
		}
		rec(i0, best.i, j0, best.j)
		r = append(r, best)
		rec(best.i+best.n, i1, best.j+best.n, j1)
	}
	rec(0, len(a), 0, len(b))
	return append(r, blk{len(a), len(b), 0})
}

// compare side by side. With too much to compare, what is left comes out as a block replacement (change/remove/add by position), without losing lines.
func compare(ctx context.Context, a, b []string, na, nb string) (Comparison, error) {
	t := &job{ctx, maxJob}
	ka, kb := make([]string, len(a)), make([]string, len(b))
	for i, x := range a {
		ka[i] = keyName(x)
	}
	for i, x := range b {
		kb[i] = keyName(x)
	}
	c := Comparison{A: na, B: nb, Rows: []Row{}}
	set := func(p pair, i0, j0 int) {
		f := Row{}
		if p.i >= 0 {
			n := p.i + i0 + 1
			f.A, f.NA = &a[p.i+i0], &n
		}
		if p.j >= 0 {
			n := p.j + j0 + 1
			f.B, f.NB = &b[p.j+j0], &n
		}
		nothing := func(x *string) bool { return x == nil || ignorable(*x) }
		switch {
		case f.A != nil && f.B != nil && *f.A == *f.B, nothing(f.A) && nothing(f.B):
			f.T = "same"
		case f.A == nil:
			f.T = "add"
			c.Adds++
		case f.B == nil:
			f.T = "remove"
			c.Removes++
		default:
			f.T = "change"
			c.Changes++
		}
		c.Rows = append(c.Rows, f)
	}
	la, lb := split(a), split(b)
	i, j := 0, 0
	for _, q := range matches(t, ka, kb) {
		ps := byPosition(q.i-i, q.j-j)
		if q.i > i && q.j > j {
			ps = pairUp(t, la[i:q.i], lb[j:q.j])
		}
		for _, p := range ps {
			set(p, i, j)
		}
		for _, p := range byPosition(q.n, q.n) {
			set(p, q.i, q.j)
		}
		i, j = q.i+q.n, q.j+q.n
	}
	return c, ctx.Err()
}

// portLines of the switch's config («Gi0/5»).
func portLines(text, port string) ([]string, bool) {
	return templates.Block(lines(text), port)
}

func lines(t string) []string {
	if t == "" {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n"), "\n"), "\n")
}
