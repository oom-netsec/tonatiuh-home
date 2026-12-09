package syslogd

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
	maxLine   = 256 << 10 // un mensaje de 8 KB, escapado y repetido, no llega a 100 KB
	maxMemory = 8 << 20
)

// equipos con carpeta.
func devices(folder string) ([]string, error) {
	d, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var r []string
	for _, e := range d {
		if e.IsDir() && deviceShape.MatchString(e.Name()) {
			r = append(r, e.Name())
		}
	}
	return r, err
}

// abrir el día de un equipo, comprimido o no; nulo si no hay.
func open(folder, device, date string) (io.ReadCloser, error) {
	rpath := filepath.Join(folder, device, date[:7], date+".jsonl")
	f, err := os.Open(rpath)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := os.Open(rpath + ".zst") // pueden convivir: un día que siguió después de comprimirse
	if errors.Is(err, fs.ErrNotExist) {
		if f == nil {
			return nil, nil
		}
		return f, nil
	}
	if err != nil {
		return nil, errors.Join(err, closeYes(f))
	}
	z, err := zstd.NewReader(c, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMemory))
	if err != nil {
		return nil, errors.Join(err, c.Close(), closeYes(f))
	}
	if f == nil {
		return day{z, z, c, nil}, nil
	}
	return day{io.MultiReader(z, f), z, c, f}, nil
}

func closeYes(f *os.File) error {
	if f == nil {
		return nil
	}
	return f.Close()
}

type day struct {
	io.Reader
	z    *zstd.Decoder
	c, f *os.File
}

func (d day) Close() error { d.z.Close(); return errors.Join(d.c.Close(), closeYes(d.f)) }

// lineas de un día. Un renglón más largo de lo posible se salta y se cuenta; no esconde a los demás.
func lines(ctx context.Context, r io.Reader, f func([]byte)) (long int, err error) {
	b := bufio.NewReaderSize(r, maxLine)
	for n := 0; ; n++ {
		if n%1000 == 0 && ctx.Err() != nil {
			return long, ctx.Err()
		}
		l, err := b.ReadSlice('\n')
		length := false
		for errors.Is(err, bufio.ErrBufferFull) {
			length = true
			l, err = b.ReadSlice('\n')
		}
		if length {
			long++
		} else if len(l) > 0 {
			f(bytes.TrimRight(l, "\n"))
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return long, nil // un archivo a medias: vale lo leído
		}
		if err != nil {
			return long, err
		}
	}
}

// Entre devuelve los mensajes entre dos instantes cuya línea trae alguno de los patrones, en orden.
func Between(ctx context.Context, folder string, since, until time.Time, patterns ...string) ([]Message, error) {
	eq, err := devices(folder)
	if err != nil {
		return nil, err
	}
	p := make([][]byte, len(patterns))
	for i, x := range patterns {
		p[i] = []byte(x)
	}
	var r []Message
	for _, e := range eq {
		for d := since; d.Format("2006-01-02") <= until.Format("2006-01-02"); d = d.AddDate(0, 0, 1) {
			f, err := open(folder, e, d.Format("2006-01-02"))
			if err != nil {
				return nil, err
			}
			if f == nil {
				continue
			}
			_, err = lines(ctx, f, func(l []byte) {
				if !slices.ContainsFunc(p, func(x []byte) bool { return bytes.Contains(l, x) }) { // casi todo es ruido: se descarta sin interpretar
					return
				}
				var m Message
				if json.Unmarshal(l, &m) == nil {
					if t := m.When(); !t.Before(since) && !t.After(until) {
						r = append(r, m)
					}
				}
			})
			if err = errors.Join(err, f.Close()); err != nil {
				return nil, err
			}
		}
	}
	slices.SortStableFunc(r, func(a, b Message) int { return a.When().Compare(b.When()) })
	return r, nil
}

// Pedido de Recientes.
type Request struct {
	Sender string
	MaxSev int
	Before time.Time // cursor
	Skips  int       // cuántos con ese mismo instante ya se entregaron
	Limit  int
	Days   int // cuántos se buscan en esta vuelta
}

// Recientes devuelve los mensajes del más nuevo al más viejo. Si no se llenó, sigue dice desde cuándo continuar (cero = ya no hay más).
func Recent(ctx context.Context, folder string, now time.Time, p Request) (r []Message, continues time.Time, err error) {
	eq, err := devices(folder)
	if err != nil {
		return nil, continues, err
	}
	if p.Before.IsZero() {
		p.Before = now.Add(time.Hour)
	}
	r = []Message{}
	since := p.Before.In(now.Location())
	if since.After(now) {
		since = now
	}
	background := now.AddDate(0, 0, -days)
	for i := range p.Days { // día por día hacia atrás: normalmente basta con el primero
		d := since.AddDate(0, 0, -i)
		if d.Before(background) {
			break
		}
		var del []Message
		for _, e := range eq {
			if p.Sender != "" && e != p.Sender {
				continue
			}
			f, err := open(folder, e, d.Format("2006-01-02"))
			if err != nil {
				return nil, continues, err
			}
			if f == nil {
				continue
			}
			_, err = lines(ctx, f, func(l []byte) {
				var m Message
				if json.Unmarshal(l, &m) == nil && m.Severity <= p.MaxSev && !m.When().After(p.Before) {
					del = append(del, m)
					if len(del) >= 4*(p.Limit+p.Skips)+1000 { // memoria acotada: se queda con lo más nuevo
						del = last(del, p.Limit+p.Skips)
					}
				}
			})
			if err = errors.Join(err, f.Close()); err != nil {
				return nil, continues, err
			}
		}
		r = append(r, last(del, p.Limit+p.Skips-len(r))...)
		if len(r) >= p.Limit+p.Skips {
			break
		}
	}
	if len(r) < p.Limit+p.Skips { // no se llenó con estos días: se sigue en el anterior
		a, m, d := since.AddDate(0, 0, -p.Days).Date()
		if f := time.Date(a, m, d, 23, 59, 59, 999_999_999, now.Location()); f.After(background) {
			continues = f
		}
	}
	for p.Skips > 0 && len(r) > 0 && r[0].When().Equal(p.Before) {
		r, p.Skips = r[1:], p.Skips-1
	}
	return r[:min(len(r), p.Limit)], continues, nil
}

func last(m []Message, n int) []Message {
	slices.SortStableFunc(m, func(a, b Message) int {
		return cmp.Or(b.When().Compare(a.When()), strings.Compare(a.Device, b.Device))
	})
	return m[:max(0, min(len(m), n))]
}
