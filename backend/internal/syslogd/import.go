package syslogd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"tonatiuh/backend/internal/legacy"
)

const previousMaxDay = 1 << 30 // descomprimido; el peor día con los límites de rsyslog son 0.8 GB

var (
	shapeMonth = regexp.MustCompile(`^\d{4}-\d{2}$`)
	shapeDay   = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.jsonl(\.zst)?$`)
)

// temporalPrevio empieza el nombre de lo que se está importando; si se corta, Ordenar lo quita.
const previousTemporary = ".previo-"

var errNotFits = errors.New("no cabe en el tope")

// diaPrevio de un equipo, en uno o dos archivos: sin comprimir y comprimido.
type previousDay struct{ device, date, rpath string }

// Importar trae una vez lo que guardaba rsyslog (mismas carpetas y formato), con los límites de siempre: 6 meses, 2 GB, severidad 6 y 8 KB. El cupo
// por ráfaga es solo al recibir: lo que ya se guardó entra completo. saltados dice cuánto no entró y por qué. Solo días cerrados, y de cada uno solo lo anterior a lo primero que ya hay aquí: se puede repetir sin duplicar.
// Con el recolector detenido: él también comprime esos días.
func Import(ctx context.Context, de, a string, now time.Time) (n int, skipped []string, err error) {
	return imp(ctx, de, a, now, bytesLimit)
}

func imp(ctx context.Context, de, a string, now time.Time, limit int64) (n int, skipped []string, err error) {
	root, err := legacy.Open(de)
	if err != nil {
		return 0, nil, err
	}
	defer root.Close()
	l, skipped, err := previousDays(root, now)
	if err != nil {
		return 0, skipped, err
	}
	used, err := weight(a)
	if err != nil {
		return 0, skipped, err
	}
	var outside, messages int // lo que no cupo
	var first, last string
	for _, d := range l { // del más nuevo al más viejo: si no cabe todo, se queda lo reciente
		fits := limit - used
		if outside > 0 {
			fits = 0
		}
		x, err := importDay(ctx, root, a, d, fits)
		if ctx.Err() != nil {
			return n, skipped, ctx.Err()
		}
		if f := x.missing.String(); f != "" {
			skipped = append(skipped, d.rpath+": no entraron: "+f)
		}
		switch {
		case errors.Is(err, errNotFits):
			outside, messages = outside+1, messages+x.n
			if outside == 1 {
				last = d.date
			}
			first = d.date
		case err != nil:
			skipped = append(skipped, d.rpath+": "+err.Error())
		default:
			n, used = n+x.n, used+x.bytes
		}
	}
	if outside > 0 {
		skipped = append(skipped, fmt.Sprintf("%d días no entraron (%d mensajes, del %s al %s): se llegó al tope de %d MB", outside, messages, first, last, limit>>20))
	}
	return n, skipped, nil
}

func weight(folder string) (n int64, err error) {
	err = filepath.WalkDir(folder, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		i, err := d.Info()
		if err == nil {
			n += i.Size()
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return n, err
}

// diasPrevios cerrados y de los últimos 6 meses, cada uno una vez aunque esté comprimido y sin comprimir.
func previousDays(root *os.Root, now time.Time) (l []previousDay, skipped []string, err error) {
	today, cut := now.Format("2006-01-02"), now.AddDate(0, 0, -days).Format("2006-01-02")
	devices, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, nil, err
	}
	for _, e := range devices {
		if !deviceShape.MatchString(e.Name()) {
			continue
		}
		if !e.IsDir() {
			skipped = append(skipped, e.Name()+": no es una carpeta")
			continue
		}
		months, err := fs.ReadDir(root.FS(), e.Name())
		if err != nil {
			return nil, skipped, err
		}
		for _, m := range months {
			if !shapeMonth.MatchString(m.Name()) || !m.IsDir() {
				continue
			}
			files, err := fs.ReadDir(root.FS(), e.Name()+"/"+m.Name())
			if err != nil {
				return nil, skipped, err
			}
			for _, f := range files {
				x := shapeDay.FindStringSubmatch(f.Name())
				if x == nil || x[1][:7] != m.Name() || x[1] >= today || x[1] < cut {
					continue
				}
				if k := len(l) - 1; k >= 0 && l[k].device == e.Name() && l[k].date == x[1] {
					continue // «.jsonl» va antes que «.jsonl.zst»
				}
				l = append(l, previousDay{e.Name(), x[1], e.Name() + "/" + m.Name() + "/" + x[1] + ".jsonl"})
			}
		}
	}
	slices.SortStableFunc(l, func(x, and previousDay) int { return strings.Compare(and.date, x.date) })
	return l, skipped, nil
}

// faltas: cuánto no entró, por motivo.
type missing map[string]int

func (f missing) String() string {
	var r []string
	for _, k := range slices.Sorted(maps.Keys(f)) {
		r = append(r, fmt.Sprintf("%s: %d", k, f[k]))
	}
	return strings.Join(r, ", ")
}

type imported struct {
	n       int
	bytes   int64 // lo que creció el destino
	missing missing
}

// importarDia escribe lo nuevo comprimido, seguido de lo que ese día ya tenía comprimido aquí. El destino aparece entero o no cambia.
func importDay(ctx context.Context, root *os.Root, a string, d previousDay, fits int64) (x imported, err error) {
	x.missing = missing{}
	first, err := firstOf(ctx, a, d)
	if err != nil {
		return x, err
	}
	r, err := openPrevious(root, d.rpath)
	if err != nil {
		return x, err
	}
	defer r.closeFn()
	destination := filepath.Join(a, d.device, d.date[:7], d.date+".jsonl.zst")
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return x, err
	}
	t, err := os.CreateTemp(filepath.Dir(destination), previousTemporary)
	if err != nil {
		return x, err
	}
	defer func() {
		_ = t.Close()           // si todo fue bien ya está cerrado
		_ = os.Remove(t.Name()) // y ya no está
	}()
	z, err := zstd.NewWriter(t, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1<<20))
	if err != nil {
		return x, err
	}
	var bad error
	limit := &io.LimitedReader{R: r, N: previousMaxDay}
	long, err := lines(ctx, limit, func(l []byte) {
		if bad != nil || len(l) == 0 {
			return
		}
		m, missing := validate(l, d)
		if missing != "" {
			x.missing[missing]++
			return
		}
		if !first.IsZero() && !m.When().Before(first) { // desde aquí ya se recibía
			return
		}
		j, err := json.Marshal(m)
		if err == nil {
			_, err = z.Write(append(j, '\n'))
		}
		if bad = err; err == nil {
			x.n++
		}
	})
	if long > 0 {
		x.missing[lengthVery] += long
	}
	if limit.N == 0 {
		x.missing[fmt.Sprintf("lo que pasa de %d MB", previousMaxDay>>20)] = 1
	}
	if r.cut {
		x.missing["el final de un comprimido a medias"] = 1
	}
	if err = errors.Join(err, bad, z.Close()); err != nil || x.n == 0 {
		return x, err
	}
	var before int64
	if f, e := os.Open(destination); e == nil {
		before, err = f.WriteTo(t)
		err = errors.Join(err, f.Close())
	} else if !errors.Is(e, fs.ErrNotExist) {
		err = e
	}
	i, e := t.Stat()
	if err = errors.Join(err, e, t.Chmod(0o640), t.Sync(), t.Close()); err != nil {
		return x, err
	}
	if x.bytes = i.Size() - before; x.bytes > fits {
		return x, errNotFits
	}
	return x, os.Rename(t.Name(), destination)
}

// lecturaPrevia junta los archivos de un día. Un comprimido cortado no esconde al otro; se dice.
type previousReading struct {
	io.Reader
	cut    bool
	closes []func()
}

func (p *previousReading) closeFn() {
	for _, f := range p.closes {
		f()
	}
}

type cutUntil struct {
	io.Reader
	p *previousReading
}

func (h cutUntil) Read(b []byte) (int, error) {
	n, err := h.Reader.Read(b)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		h.p.cut, err = true, io.EOF
	}
	return n, err
}

func (p *previousReading) compressed(root *os.Root, rpath string) (io.Reader, error) {
	f, _, err := legacy.File(root, rpath)
	if err != nil {
		return nil, err
	}
	p.closes = append(p.closes, func() { _ = f.Close() })
	z, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMemory))
	if err != nil {
		return nil, err
	}
	p.closes = append(p.closes, z.Close)
	return cutUntil{z, p}, nil
}

// abrirPrevio el día: lo comprimido y luego lo que siguió, como abrir(). Si los dos empiezan igual, el comprimido es copia (quizá a medias) del otro,
// que zstd aún no había borrado: se lee solo ese.
func openPrevious(root *os.Root, rpath string) (p *previousReading, err error) {
	p = &previousReading{}
	defer func() {
		if err != nil {
			p.closeFn()
		}
	}()
	there := func(r string) bool { _, err := root.Lstat(r); return !errors.Is(err, fs.ErrNotExist) }
	var parts []io.Reader
	floorPlan := there(rpath)
	if there(rpath + ".zst") {
		archive := false
		if floorPlan {
			if archive, err = sameStart(root, rpath); err != nil {
				return p, err
			}
		}
		if !archive {
			z, err := p.compressed(root, rpath+".zst")
			if err != nil {
				return p, err
			}
			parts = append(parts, z, strings.NewReader("\n")) // por si quedó un renglón sin terminar
		}
	}
	if floorPlan {
		f, _, err := legacy.File(root, rpath)
		if err != nil {
			return p, err
		}
		p.closes = append(p.closes, func() { _ = f.Close() })
		parts = append(parts, f)
	}
	p.Reader = io.MultiReader(parts...)
	return p, nil
}

func sameStart(root *os.Root, rpath string) (bool, error) {
	f, _, err := legacy.File(root, rpath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var p previousReading
	defer p.closeFn()
	z, err := p.compressed(root, rpath+".zst")
	if err != nil {
		return false, err
	}
	a, err := bufio.NewReaderSize(f, maxLine).ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return false, err
	}
	b, err := bufio.NewReaderSize(z, maxLine).ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return false, err
	}
	return len(b) == 0 || bytes.HasPrefix(a, b), nil
}

// primeroDe es el primer mensaje que ese día ya tiene aquí; cero si no hay.
func firstOf(ctx context.Context, a string, d previousDay) (p time.Time, err error) {
	f, err := open(a, d.device, d.date)
	if err != nil || f == nil {
		return p, err
	}
	_, err = lines(ctx, f, func(l []byte) {
		var m Message
		if json.Unmarshal(l, &m) == nil {
			if t := m.When(); !t.IsZero() && (p.IsZero() || t.Before(p)) {
				p = t
			}
		}
	})
	return p, errors.Join(err, f.Close())
}

const lengthVery = "muy largos"

// validar un renglón ajeno: se vuelve a escribir solo con los campos conocidos. falta dice por qué no sirve.
func validate(l []byte, d previousDay) (m Message, missing string) {
	if json.Unmarshal(l, &m) != nil || m.When().IsZero() || m.Severity < 0 || m.Severity >= len(levels) {
		return m, "ilegibles o fuera de forma"
	}
	if !strings.HasPrefix(m.Received, d.date) {
		return m, "de otro día"
	}
	if m.Severity > maxSev {
		return m, fmt.Sprintf("de severidad %d", m.Severity)
	}
	if len(m.Raw) > maxMessage || len(m.Text) > maxMessage {
		return m, lengthVery
	}
	if _, err := netip.ParseAddr(m.IP); err != nil || len(m.Cisco) > 100 || len(m.Facility) > 20 {
		return m, "ilegibles o fuera de forma"
	}
	m.Device, m.Level = d.device, levels[m.Severity]
	return m, ""
}
