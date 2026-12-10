package syslogd

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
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
	maxLine   = 256 << 10 // an 8 KB message, escaped and repeated, stays under 100 KB
	maxMemory = 8 << 20
)

// devices that have a folder.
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

// open a device's day, compressed or not; nil if there is none.
func open(folder, device, date string) (io.ReadCloser, error) {
	rpath := filepath.Join(folder, device, date[:7], date+".jsonl")
	f, err := os.Open(rpath)
	if errors.Is(err, fs.ErrNotExist) {
		f, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := os.Open(rpath + ".zst") // both can exist: a day that went on after being compressed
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

// lines of a day. A line longer than possible is skipped and counted; it does not hide the rest.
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
			return long, nil // a half-written file: what was read counts
		}
		if err != nil {
			return long, err
		}
	}
}

// Between returns the messages between two instants whose line holds any of the patterns, in order.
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
				if !slices.ContainsFunc(p, func(x []byte) bool { return bytes.Contains(l, x) }) { // almost everything is noise: dropped without parsing
					return
				}
				if m, err := decode(l); err == nil {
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

// Request is a request for Recent.
type Request struct {
	Sender string
	MaxSev int
	Before time.Time // cursor
	Skips  int       // how many with that same instant were already delivered
	Limit  int
	Days   int // how many are searched in this round
}

// Recent returns the messages from newest to oldest. If the page was not filled, continues says where to go on from (zero = there is no more).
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
	for i := range p.Days { // day by day backwards: usually the first is enough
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
				if m, err := decode(l); err == nil && m.Severity <= p.MaxSev && !m.When().After(p.Before) {
					del = append(del, m)
					if len(del) >= 4*(p.Limit+p.Skips)+1000 { // bounded memory: keeps the newest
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
	if len(r) < p.Limit+p.Skips { // not filled by these days: go on with the previous one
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
