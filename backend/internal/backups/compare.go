package backups

import (
	"context"
	"slices"
	"strings"

	"tonatiuh/backend/internal/templates"
)

// Fila de una comparación: las dos configuraciones ENTERAS lado a lado.
type Row struct {
	T      string // igual | cambia | quita | agrega
	A, B   *string
	NA, NB *int
}

// Comparacion de dos textos.
type Comparison struct {
	A, B                   string
	Changes, Removes, Adds int
	Rows                   []Row
}

const maxPair = 40_000 // bloques más grandes se emparejan por posición

func ignorable(l string) bool { return strings.TrimSpace(l) == "" || noise.MatchString(l) }

func keyName(l string) string {
	if ignorable(l) {
		return ""
	}
	return l
}

// trozo: renglón ya partido: comparar dos no vuelve a partirlas.
type chunk struct {
	ignores bool
	indent  int
	order   string // primera palabra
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

// parecido 0–1: palabras en común; 0 si no son la misma orden (primera palabra y sangría): eso es quitar y agregar, no cambiar.
func similar(x, and chunk) float64 {
	if x.ignores || and.ignores {
		if x.ignores && and.ignores {
			return .5
		}
		return 0
	}
	if x.order != and.order || x.indent != and.indent {
		return 0
	}
	n := 0
	for p := range x.unique {
		if and.unique[p] {
			n++
		}
	}
	return float64(n) / float64(max(x.words, and.words))
}

// trabajo acota lo que cuesta una comparación: la puede pedir cualquiera con sesión. Al acabarse, lo que falta sale como reemplazo en bloque.
type job struct {
	ctx     context.Context
	remains int
}

const (
	maxJob    = 20_000_000 // pasos; una configuración de verdad (800 renglones) no llega a 1 millón
	cellSteps = 8          // lo que pesa comparar dos renglones contra un paso de buscar coincidencias
)

// gasta n pasos; falso si ya no hay con qué o se cortó la petición.
func (t *job) spends(n int) bool {
	t.remains -= n
	return t.remains > 0 && t.ctx.Err() == nil
}

type pair struct{ i, j int } // -1 = sin pareja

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

// emparejar en orden, juntando cada línea con la que más se le parece.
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

// coincidencias: bloques iguales más largos, recursivo (Ratcliff/Obershelp), como la app anterior.
func matches(t *job, a, b []string) []blk {
	where := map[string][]int{}
	for j, x := range b {
		where[x] = append(where[x], j)
	}
	var r []blk
	// largos[j+1]: cuántos renglones seguidos coinciden hasta b[j]
	long, new := make([]int, len(b)+1), make([]int, len(b)+1)
	var rec func(i0, i1, j0, j1 int)
	rec = func(i0, i1, j0, j1 int) {
		if i0 >= i1 || j0 >= j1 {
			return
		}
		best := blk{i0, j0, 0}
		in := func(i int) []int { // los lugares de a[i] dentro de [j0, j1)
			l := where[a[i]]
			d, _ := slices.BinarySearch(l, j0)
			h, _ := slices.BinarySearch(l, j1)
			return l[d:h]
		}
		var before []int // lo que hay que limpiar de largos
		continues := true
		for i := i0; i < i1 && continues; i++ {
			l := in(i)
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
			return // sin trabajo: este tramo entero es un reemplazo
		}
		rec(i0, best.i, j0, best.j)
		r = append(r, best)
		rec(best.i+best.n, i1, best.j+best.n, j1)
	}
	rec(0, len(a), 0, len(b))
	return append(r, blk{len(a), len(b), 0})
}

// comparar lado a lado. Con demasiado que comparar, lo que falta sale como reemplazo en bloque (cambia/quita/agrega por posición), sin perder renglones.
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
			f.T = "igual"
		case f.A == nil:
			f.T = "agrega"
			c.Adds++
		case f.B == nil:
			f.T = "quita"
			c.Removes++
		default:
			f.T = "cambia"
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

// lineasDePuerto de la config del switch («Gi0/5»).
func portLines(text, port string) ([]string, bool) {
	return templates.Block(lines(text), port)
}

func lines(t string) []string {
	if t == "" {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n"), "\n"), "\n")
}
