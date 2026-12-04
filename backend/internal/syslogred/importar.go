package syslogred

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

	"tonatiuh/backend/internal/previo"
)

const maxDiaPrevio = 1 << 30 // descomprimido; el peor día con los límites de rsyslog son 0.8 GB

var (
	formaMes = regexp.MustCompile(`^\d{4}-\d{2}$`)
	formaDia = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.jsonl(\.zst)?$`)
)

// temporalPrevio empieza el nombre de lo que se está importando; si se corta, Ordenar lo quita.
const temporalPrevio = ".previo-"

var errNoCabe = errors.New("no cabe en el tope")

// diaPrevio de un equipo, en uno o dos archivos: sin comprimir y comprimido.
type diaPrevio struct{ equipo, fecha, ruta string }

// Importar trae una vez lo que guardaba rsyslog (mismas carpetas y formato), con los límites de siempre: 6 meses, 2 GB, severidad 6 y 8 KB. El cupo
// por ráfaga es solo al recibir: lo que ya se guardó entra completo. saltados dice cuánto no entró y por qué. Solo días cerrados, y de cada uno solo lo anterior a lo primero que ya hay aquí: se puede repetir sin duplicar.
// Con el recolector detenido: él también comprime esos días.
func Importar(ctx context.Context, de, a string, ahora time.Time) (n int, saltados []string, err error) {
	return importar(ctx, de, a, ahora, topeBytes)
}

func importar(ctx context.Context, de, a string, ahora time.Time, tope int64) (n int, saltados []string, err error) {
	raiz, err := previo.Abrir(de)
	if err != nil {
		return 0, nil, err
	}
	defer raiz.Close()
	l, saltados, err := diasPrevios(raiz, ahora)
	if err != nil {
		return 0, saltados, err
	}
	usado, err := peso(a)
	if err != nil {
		return 0, saltados, err
	}
	var fuera, mensajes int // lo que no cupo
	var primero, ultimo string
	for _, d := range l { // del más nuevo al más viejo: si no cabe todo, se queda lo reciente
		cabe := tope - usado
		if fuera > 0 {
			cabe = 0
		}
		x, err := importarDia(ctx, raiz, a, d, cabe)
		if ctx.Err() != nil {
			return n, saltados, ctx.Err()
		}
		if f := x.faltas.String(); f != "" {
			saltados = append(saltados, d.ruta+": no entraron: "+f)
		}
		switch {
		case errors.Is(err, errNoCabe):
			fuera, mensajes = fuera+1, mensajes+x.n
			if fuera == 1 {
				ultimo = d.fecha
			}
			primero = d.fecha
		case err != nil:
			saltados = append(saltados, d.ruta+": "+err.Error())
		default:
			n, usado = n+x.n, usado+x.bytes
		}
	}
	if fuera > 0 {
		saltados = append(saltados, fmt.Sprintf("%d días no entraron (%d mensajes, del %s al %s): se llegó al tope de %d MB", fuera, mensajes, primero, ultimo, tope>>20))
	}
	return n, saltados, nil
}

func peso(carpeta string) (n int64, err error) {
	err = filepath.WalkDir(carpeta, func(_ string, d fs.DirEntry, err error) error {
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
func diasPrevios(raiz *os.Root, ahora time.Time) (l []diaPrevio, saltados []string, err error) {
	hoy, corte := ahora.Format("2006-01-02"), ahora.AddDate(0, 0, -dias).Format("2006-01-02")
	equipos, err := fs.ReadDir(raiz.FS(), ".")
	if err != nil {
		return nil, nil, err
	}
	for _, e := range equipos {
		if !formaEquipo.MatchString(e.Name()) {
			continue
		}
		if !e.IsDir() {
			saltados = append(saltados, e.Name()+": no es una carpeta")
			continue
		}
		meses, err := fs.ReadDir(raiz.FS(), e.Name())
		if err != nil {
			return nil, saltados, err
		}
		for _, m := range meses {
			if !formaMes.MatchString(m.Name()) || !m.IsDir() {
				continue
			}
			archivos, err := fs.ReadDir(raiz.FS(), e.Name()+"/"+m.Name())
			if err != nil {
				return nil, saltados, err
			}
			for _, f := range archivos {
				x := formaDia.FindStringSubmatch(f.Name())
				if x == nil || x[1][:7] != m.Name() || x[1] >= hoy || x[1] < corte {
					continue
				}
				if k := len(l) - 1; k >= 0 && l[k].equipo == e.Name() && l[k].fecha == x[1] {
					continue // «.jsonl» va antes que «.jsonl.zst»
				}
				l = append(l, diaPrevio{e.Name(), x[1], e.Name() + "/" + m.Name() + "/" + x[1] + ".jsonl"})
			}
		}
	}
	slices.SortStableFunc(l, func(x, y diaPrevio) int { return strings.Compare(y.fecha, x.fecha) })
	return l, saltados, nil
}

// faltas: cuánto no entró, por motivo.
type faltas map[string]int

func (f faltas) String() string {
	var r []string
	for _, k := range slices.Sorted(maps.Keys(f)) {
		r = append(r, fmt.Sprintf("%s: %d", k, f[k]))
	}
	return strings.Join(r, ", ")
}

type importado struct {
	n      int
	bytes  int64 // lo que creció el destino
	faltas faltas
}

// importarDia escribe lo nuevo comprimido, seguido de lo que ese día ya tenía comprimido aquí. El destino aparece entero o no cambia.
func importarDia(ctx context.Context, raiz *os.Root, a string, d diaPrevio, cabe int64) (x importado, err error) {
	x.faltas = faltas{}
	primero, err := primeroDe(ctx, a, d)
	if err != nil {
		return x, err
	}
	r, err := abrirPrevio(raiz, d.ruta)
	if err != nil {
		return x, err
	}
	defer r.cerrar()
	destino := filepath.Join(a, d.equipo, d.fecha[:7], d.fecha+".jsonl.zst")
	if err := os.MkdirAll(filepath.Dir(destino), 0o750); err != nil {
		return x, err
	}
	t, err := os.CreateTemp(filepath.Dir(destino), temporalPrevio)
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
	var mal error
	tope := &io.LimitedReader{R: r, N: maxDiaPrevio}
	largas, err := lineas(ctx, tope, func(l []byte) {
		if mal != nil || len(l) == 0 {
			return
		}
		m, falta := validar(l, d)
		if falta != "" {
			x.faltas[falta]++
			return
		}
		if !primero.IsZero() && !m.Cuando().Before(primero) { // desde aquí ya se recibía
			return
		}
		j, err := json.Marshal(m)
		if err == nil {
			_, err = z.Write(append(j, '\n'))
		}
		if mal = err; err == nil {
			x.n++
		}
	})
	if largas > 0 {
		x.faltas[muyLargo] += largas
	}
	if tope.N == 0 {
		x.faltas[fmt.Sprintf("lo que pasa de %d MB", maxDiaPrevio>>20)] = 1
	}
	if r.cortado {
		x.faltas["el final de un comprimido a medias"] = 1
	}
	if err = errors.Join(err, mal, z.Close()); err != nil || x.n == 0 {
		return x, err
	}
	var antes int64
	if f, e := os.Open(destino); e == nil {
		antes, err = f.WriteTo(t)
		err = errors.Join(err, f.Close())
	} else if !errors.Is(e, fs.ErrNotExist) {
		err = e
	}
	i, e := t.Stat()
	if err = errors.Join(err, e, t.Chmod(0o640), t.Sync(), t.Close()); err != nil {
		return x, err
	}
	if x.bytes = i.Size() - antes; x.bytes > cabe {
		return x, errNoCabe
	}
	return x, os.Rename(t.Name(), destino)
}

// lecturaPrevia junta los archivos de un día. Un comprimido cortado no esconde al otro; se dice.
type lecturaPrevia struct {
	io.Reader
	cortado bool
	cierres []func()
}

func (p *lecturaPrevia) cerrar() {
	for _, f := range p.cierres {
		f()
	}
}

type hastaElCorte struct {
	io.Reader
	p *lecturaPrevia
}

func (h hastaElCorte) Read(b []byte) (int, error) {
	n, err := h.Reader.Read(b)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		h.p.cortado, err = true, io.EOF
	}
	return n, err
}

func (p *lecturaPrevia) comprimido(raiz *os.Root, ruta string) (io.Reader, error) {
	f, _, err := previo.Archivo(raiz, ruta)
	if err != nil {
		return nil, err
	}
	p.cierres = append(p.cierres, func() { _ = f.Close() })
	z, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxMemoria))
	if err != nil {
		return nil, err
	}
	p.cierres = append(p.cierres, z.Close)
	return hastaElCorte{z, p}, nil
}

// abrirPrevio el día: lo comprimido y luego lo que siguió, como abrir(). Si los dos empiezan igual, el comprimido es copia (quizá a medias) del otro,
// que zstd aún no había borrado: se lee solo ese.
func abrirPrevio(raiz *os.Root, ruta string) (p *lecturaPrevia, err error) {
	p = &lecturaPrevia{}
	defer func() {
		if err != nil {
			p.cerrar()
		}
	}()
	hay := func(r string) bool { _, err := raiz.Lstat(r); return !errors.Is(err, fs.ErrNotExist) }
	var partes []io.Reader
	plano := hay(ruta)
	if hay(ruta + ".zst") {
		copia := false
		if plano {
			if copia, err = empiezanIgual(raiz, ruta); err != nil {
				return p, err
			}
		}
		if !copia {
			z, err := p.comprimido(raiz, ruta+".zst")
			if err != nil {
				return p, err
			}
			partes = append(partes, z, strings.NewReader("\n")) // por si quedó un renglón sin terminar
		}
	}
	if plano {
		f, _, err := previo.Archivo(raiz, ruta)
		if err != nil {
			return p, err
		}
		p.cierres = append(p.cierres, func() { _ = f.Close() })
		partes = append(partes, f)
	}
	p.Reader = io.MultiReader(partes...)
	return p, nil
}

func empiezanIgual(raiz *os.Root, ruta string) (bool, error) {
	f, _, err := previo.Archivo(raiz, ruta)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var p lecturaPrevia
	defer p.cerrar()
	z, err := p.comprimido(raiz, ruta+".zst")
	if err != nil {
		return false, err
	}
	a, err := bufio.NewReaderSize(f, maxRenglon).ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return false, err
	}
	b, err := bufio.NewReaderSize(z, maxRenglon).ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return false, err
	}
	return len(b) == 0 || bytes.HasPrefix(a, b), nil
}

// primeroDe es el primer mensaje que ese día ya tiene aquí; cero si no hay.
func primeroDe(ctx context.Context, a string, d diaPrevio) (p time.Time, err error) {
	f, err := abrir(a, d.equipo, d.fecha)
	if err != nil || f == nil {
		return p, err
	}
	_, err = lineas(ctx, f, func(l []byte) {
		var m Mensaje
		if json.Unmarshal(l, &m) == nil {
			if t := m.Cuando(); !t.IsZero() && (p.IsZero() || t.Before(p)) {
				p = t
			}
		}
	})
	return p, errors.Join(err, f.Close())
}

const muyLargo = "muy largos"

// validar un renglón ajeno: se vuelve a escribir solo con los campos conocidos. falta dice por qué no sirve.
func validar(l []byte, d diaPrevio) (m Mensaje, falta string) {
	if json.Unmarshal(l, &m) != nil || m.Cuando().IsZero() || m.Severidad < 0 || m.Severidad >= len(niveles) {
		return m, "ilegibles o fuera de forma"
	}
	if !strings.HasPrefix(m.Recibido, d.fecha) {
		return m, "de otro día"
	}
	if m.Severidad > sevMaxima {
		return m, fmt.Sprintf("de severidad %d", m.Severidad)
	}
	if len(m.Crudo) > maxMensaje || len(m.Texto) > maxMensaje {
		return m, muyLargo
	}
	if _, err := netip.ParseAddr(m.IP); err != nil || len(m.Cisco) > 100 || len(m.Facilidad) > 20 {
		return m, "ilegibles o fuera de forma"
	}
	m.Equipo, m.Nivel = d.equipo, niveles[m.Severidad]
	return m, ""
}
