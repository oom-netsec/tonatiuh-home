package syslogred

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	maxRenglon = 256 << 10 // un mensaje de 8 KB, escapado y repetido, no llega a 100 KB
	maxMemoria = 8 << 20
)

// equipos con carpeta.
func equipos(carpeta string) ([]string, error) {
	d, err := os.ReadDir(carpeta)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var r []string
	for _, e := range d {
		if e.IsDir() && formaEquipo.MatchString(e.Name()) {
			r = append(r, e.Name())
		}
	}
	return r, err
}

// abrir el día de un equipo, comprimido o no; nulo si no hay.
func abrir(carpeta, equipo, fecha string) (io.ReadCloser, error) {
	ruta := filepath.Join(carpeta, equipo, fecha[:7], fecha+".jsonl")
	f, err := os.Open(ruta)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := os.Open(ruta + ".zst") // pueden convivir: un día que siguió después de comprimirse
	if errors.Is(err, fs.ErrNotExist) {
		if f == nil {
			return nil, nil
		}
		return f, nil
	}
	if err != nil {
		return nil, errors.Join(err, cerrarSi(f))
	}
	z, err := zstd.NewReader(c, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMemoria))
	if err != nil {
		return nil, errors.Join(err, c.Close(), cerrarSi(f))
	}
	if f == nil {
		return dia{z, z, c, nil}, nil
	}
	return dia{io.MultiReader(z, f), z, c, f}, nil
}

func cerrarSi(f *os.File) error {
	if f == nil {
		return nil
	}
	return f.Close()
}

type dia struct {
	io.Reader
	z    *zstd.Decoder
	c, f *os.File
}

func (d dia) Close() error { d.z.Close(); return errors.Join(d.c.Close(), cerrarSi(d.f)) }

// lineas de un día. Un renglón más largo de lo posible se salta y se cuenta; no esconde a los demás.
func lineas(ctx context.Context, r io.Reader, f func([]byte)) (largas int, err error) {
	b := bufio.NewReaderSize(r, maxRenglon)
	for n := 0; ; n++ {
		if n%1000 == 0 && ctx.Err() != nil {
			return largas, ctx.Err()
		}
		l, err := b.ReadSlice('\n')
		largo := false
		for errors.Is(err, bufio.ErrBufferFull) {
			largo = true
			l, err = b.ReadSlice('\n')
		}
		if largo {
			largas++
		} else if len(l) > 0 {
			f(bytes.TrimRight(l, "\n"))
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return largas, nil // un archivo a medias: vale lo leído
		}
		if err != nil {
			return largas, err
		}
	}
}

// Entre devuelve los mensajes entre dos instantes cuya línea trae alguno de los patrones, en orden.
func Entre(ctx context.Context, carpeta string, desde, hasta time.Time, patrones ...string) ([]Mensaje, error) {
	eq, err := equipos(carpeta)
	if err != nil {
		return nil, err
	}
	p := make([][]byte, len(patrones))
	for i, x := range patrones {
		p[i] = []byte(x)
	}
	var r []Mensaje
	for _, e := range eq {
		for d := desde; d.Format("2006-01-02") <= hasta.Format("2006-01-02"); d = d.AddDate(0, 0, 1) {
			f, err := abrir(carpeta, e, d.Format("2006-01-02"))
			if err != nil {
				return nil, err
			}
			if f == nil {
				continue
			}
			_, err = lineas(ctx, f, func(l []byte) {
				if !slices.ContainsFunc(p, func(x []byte) bool { return bytes.Contains(l, x) }) { // casi todo es ruido: se descarta sin interpretar
					return
				}
				var m Mensaje
				if json.Unmarshal(l, &m) == nil {
					if t := m.Cuando(); !t.Before(desde) && !t.After(hasta) {
						r = append(r, m)
					}
				}
			})
			if err = errors.Join(err, f.Close()); err != nil {
				return nil, err
			}
		}
	}
	slices.SortStableFunc(r, func(a, b Mensaje) int { return a.Cuando().Compare(b.Cuando()) })
	return r, nil
}

// Pedido de Recientes.
type Pedido struct {
	Emisor    string
	SevMaxima int
	Antes     time.Time // cursor
	Salta     int       // cuántos con ese mismo instante ya se entregaron
	Limite    int
	Dias      int // cuántos se buscan en esta vuelta
}

// Recientes devuelve los mensajes del más nuevo al más viejo. Si no se llenó, sigue dice desde cuándo continuar (cero = ya no hay más).
func Recientes(ctx context.Context, carpeta string, ahora time.Time, p Pedido) (r []Mensaje, sigue time.Time, err error) {
	eq, err := equipos(carpeta)
	if err != nil {
		return nil, sigue, err
	}
	if p.Antes.IsZero() {
		p.Antes = ahora.Add(time.Hour)
	}
	r = []Mensaje{}
	desde := p.Antes.In(ahora.Location())
	if desde.After(ahora) {
		desde = ahora
	}
	fondo := ahora.AddDate(0, 0, -dias)
	for i := range p.Dias { // día por día hacia atrás: normalmente basta con el primero
		d := desde.AddDate(0, 0, -i)
		if d.Before(fondo) {
			break
		}
		var del []Mensaje
		for _, e := range eq {
			if p.Emisor != "" && e != p.Emisor {
				continue
			}
			f, err := abrir(carpeta, e, d.Format("2006-01-02"))
			if err != nil {
				return nil, sigue, err
			}
			if f == nil {
				continue
			}
			_, err = lineas(ctx, f, func(l []byte) {
				var m Mensaje
				if json.Unmarshal(l, &m) == nil && m.Severidad <= p.SevMaxima && !m.Cuando().After(p.Antes) {
					del = append(del, m)
					if len(del) >= 4*(p.Limite+p.Salta)+1000 { // memoria acotada: se queda con lo más nuevo
						del = ultimos(del, p.Limite+p.Salta)
					}
				}
			})
			if err = errors.Join(err, f.Close()); err != nil {
				return nil, sigue, err
			}
		}
		r = append(r, ultimos(del, p.Limite+p.Salta-len(r))...)
		if len(r) >= p.Limite+p.Salta {
			break
		}
	}
	if len(r) < p.Limite+p.Salta { // no se llenó con estos días: se sigue en el anterior
		a, m, d := desde.AddDate(0, 0, -p.Dias).Date()
		if f := time.Date(a, m, d, 23, 59, 59, 999_999_999, ahora.Location()); f.After(fondo) {
			sigue = f
		}
	}
	for p.Salta > 0 && len(r) > 0 && r[0].Cuando().Equal(p.Antes) {
		r, p.Salta = r[1:], p.Salta-1
	}
	return r[:min(len(r), p.Limite)], sigue, nil
}

func ultimos(m []Mensaje, n int) []Mensaje {
	slices.SortStableFunc(m, func(a, b Mensaje) int {
		return cmp.Or(b.Cuando().Compare(a.Cuando()), strings.Compare(a.Equipo, b.Equipo))
	})
	return m[:max(0, min(len(m), n))]
}
