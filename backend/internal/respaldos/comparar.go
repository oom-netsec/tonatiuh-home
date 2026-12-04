package respaldos

import (
	"context"
	"slices"
	"strings"

	"tonatiuh/backend/internal/plantillas"
)

// Fila de una comparación: las dos configuraciones ENTERAS lado a lado.
type Fila struct {
	T      string // igual | cambia | quita | agrega
	A, B   *string
	NA, NB *int
}

// Comparacion de dos textos.
type Comparacion struct {
	A, B                  string
	Cambia, Quita, Agrega int
	Filas                 []Fila
}

const maxEmparejar = 40_000 // bloques más grandes se emparejan por posición

func ignorable(l string) bool { return strings.TrimSpace(l) == "" || ruido.MatchString(l) }

func clave(l string) string {
	if ignorable(l) {
		return ""
	}
	return l
}

// trozo: renglón ya partido: comparar dos no vuelve a partirlas.
type trozo struct {
	ignora   bool
	sangria  int
	orden    string // primera palabra
	palabras int
	unicas   map[string]bool
}

func partir(ls []string) []trozo {
	r := make([]trozo, len(ls))
	for i, l := range ls {
		if r[i].ignora = ignorable(l); r[i].ignora {
			continue
		}
		p := strings.Fields(l)
		r[i] = trozo{sangria: len(l) - len(strings.TrimLeft(l, " \t")), orden: p[0], palabras: len(p), unicas: map[string]bool{}}
		for _, x := range p {
			r[i].unicas[x] = true
		}
	}
	return r
}

// parecido 0–1: palabras en común; 0 si no son la misma orden (primera palabra y sangría): eso es quitar y agregar, no cambiar.
func parecido(x, y trozo) float64 {
	if x.ignora || y.ignora {
		if x.ignora && y.ignora {
			return .5
		}
		return 0
	}
	if x.orden != y.orden || x.sangria != y.sangria {
		return 0
	}
	n := 0
	for p := range x.unicas {
		if y.unicas[p] {
			n++
		}
	}
	return float64(n) / float64(max(x.palabras, y.palabras))
}

// trabajo acota lo que cuesta una comparación: la puede pedir cualquiera con sesión. Al acabarse, lo que falta sale como reemplazo en bloque.
type trabajo struct {
	ctx   context.Context
	queda int
}

const (
	maxTrabajo = 20_000_000 // pasos; una configuración de verdad (800 renglones) no llega a 1 millón
	pasosCelda = 8          // lo que pesa comparar dos renglones contra un paso de buscar coincidencias
)

// gasta n pasos; falso si ya no hay con qué o se cortó la petición.
func (t *trabajo) gasta(n int) bool {
	t.queda -= n
	return t.queda > 0 && t.ctx.Err() == nil
}

type par struct{ i, j int } // -1 = sin pareja

func porPosicion(n, m int) []par {
	r := make([]par, 0, max(n, m))
	for k := range max(n, m) {
		p := par{-1, -1}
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
func emparejar(t *trabajo, xs, ys []trozo) []par {
	n, m := len(xs), len(ys)
	if n*m > maxEmparejar || !t.gasta(pasosCelda*n*m) {
		return porPosicion(n, m)
	}
	mejor, s := make([][]float64, n+1), make([][]float64, n)
	for i := range mejor {
		mejor[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		s[i] = make([]float64, m)
		for j := m - 1; j >= 0; j-- {
			s[i][j] = parecido(xs[i], ys[j])
			mejor[i][j] = max(mejor[i+1][j], mejor[i][j+1])
			if s[i][j] > 0 {
				mejor[i][j] = max(mejor[i][j], s[i][j]+mejor[i+1][j+1])
			}
		}
	}
	var r []par
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && s[i][j] > 0 && mejor[i][j] == s[i][j]+mejor[i+1][j+1]:
			r = append(r, par{i, j})
			i, j = i+1, j+1
		case i < n && (j == m || mejor[i][j] == mejor[i+1][j]):
			r = append(r, par{i, -1})
			i++
		default:
			r = append(r, par{-1, j})
			j++
		}
	}
	return r
}

type bloque struct{ i, j, n int }

// coincidencias: bloques iguales más largos, recursivo (Ratcliff/Obershelp), como la app anterior.
func coincidencias(t *trabajo, a, b []string) []bloque {
	donde := map[string][]int{}
	for j, x := range b {
		donde[x] = append(donde[x], j)
	}
	var r []bloque
	// largos[j+1]: cuántos renglones seguidos coinciden hasta b[j]
	largos, nuevos := make([]int, len(b)+1), make([]int, len(b)+1)
	var rec func(i0, i1, j0, j1 int)
	rec = func(i0, i1, j0, j1 int) {
		if i0 >= i1 || j0 >= j1 {
			return
		}
		mejor := bloque{i0, j0, 0}
		en := func(i int) []int { // los lugares de a[i] dentro de [j0, j1)
			l := donde[a[i]]
			d, _ := slices.BinarySearch(l, j0)
			h, _ := slices.BinarySearch(l, j1)
			return l[d:h]
		}
		var antes []int // lo que hay que limpiar de largos
		sigue := true
		for i := i0; i < i1 && sigue; i++ {
			l := en(i)
			for _, j := range l {
				k := largos[j] + 1
				nuevos[j+1] = k
				if k > mejor.n {
					mejor = bloque{i - k + 1, j - k + 1, k}
				}
			}
			for _, j := range antes {
				largos[j+1] = 0
			}
			largos, nuevos, antes = nuevos, largos, l
			sigue = t.gasta(len(l) + 1)
		}
		for _, j := range antes {
			largos[j+1] = 0
		}
		if mejor.n == 0 {
			return
		}
		if !sigue {
			return // sin trabajo: este tramo entero es un reemplazo
		}
		rec(i0, mejor.i, j0, mejor.j)
		r = append(r, mejor)
		rec(mejor.i+mejor.n, i1, mejor.j+mejor.n, j1)
	}
	rec(0, len(a), 0, len(b))
	return append(r, bloque{len(a), len(b), 0})
}

// comparar lado a lado. Con demasiado que comparar, lo que falta sale como reemplazo en bloque (cambia/quita/agrega por posición), sin perder renglones.
func comparar(ctx context.Context, a, b []string, na, nb string) (Comparacion, error) {
	t := &trabajo{ctx, maxTrabajo}
	ka, kb := make([]string, len(a)), make([]string, len(b))
	for i, x := range a {
		ka[i] = clave(x)
	}
	for i, x := range b {
		kb[i] = clave(x)
	}
	c := Comparacion{A: na, B: nb, Filas: []Fila{}}
	pon := func(p par, i0, j0 int) {
		f := Fila{}
		if p.i >= 0 {
			n := p.i + i0 + 1
			f.A, f.NA = &a[p.i+i0], &n
		}
		if p.j >= 0 {
			n := p.j + j0 + 1
			f.B, f.NB = &b[p.j+j0], &n
		}
		nada := func(x *string) bool { return x == nil || ignorable(*x) }
		switch {
		case f.A != nil && f.B != nil && *f.A == *f.B, nada(f.A) && nada(f.B):
			f.T = "igual"
		case f.A == nil:
			f.T = "agrega"
			c.Agrega++
		case f.B == nil:
			f.T = "quita"
			c.Quita++
		default:
			f.T = "cambia"
			c.Cambia++
		}
		c.Filas = append(c.Filas, f)
	}
	la, lb := partir(a), partir(b)
	i, j := 0, 0
	for _, q := range coincidencias(t, ka, kb) {
		ps := porPosicion(q.i-i, q.j-j)
		if q.i > i && q.j > j {
			ps = emparejar(t, la[i:q.i], lb[j:q.j])
		}
		for _, p := range ps {
			pon(p, i, j)
		}
		for _, p := range porPosicion(q.n, q.n) {
			pon(p, q.i, q.j)
		}
		i, j = q.i+q.n, q.j+q.n
	}
	return c, ctx.Err()
}

// lineasDePuerto de la config del switch («Gi0/5»).
func lineasDePuerto(texto, puerto string) ([]string, bool) {
	return plantillas.Bloque(renglones(texto), puerto)
}

func renglones(t string) []string {
	if t == "" {
		return []string{}
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n"), "\n"), "\n")
}
