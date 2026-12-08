package syslogred

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/lectura"
)

// Receptor UDP. Solo guarda lo que llega de los emisores del inventario; lo demás se descarta sin escribir nada.
type Receptor struct {
	Escucha string // :514
	Carpeta string
	Ahora   func() time.Time

	guardados, descartados atomic.Int64
	ajenos                 atomic.Int64 // from addresses that aren't inventory emitters (audit 0.3: counted, not stored)
	configTopado           atomic.Int64 // la última vez (unix) que se descartó un CONFIG_I por su tope
	archivos               map[string]*archivo
	cupos                  map[string]cupo
	cuposConfig            map[string]cupo // CONFIG_I por emisor y por minuto
}

type archivo struct {
	f             *os.File
	w             *bufio.Writer
	bytes, config int64 // escrito hoy: todo (con lo que ya había al abrir) y solo CONFIG_I
}

var formaEquipo = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,40}$`)

// Correr hasta que termina ctx; cada minuto informa cuánto guardó.
func (r *Receptor) Correr(ctx context.Context, ordenes func() lectura.Ordenes, entregar func(any, error)) error {
	var lc net.ListenConfig
	c, err := lc.ListenPacket(ctx, "udp4", r.Escucha)
	if err != nil {
		return err
	}
	return r.atender(ctx, c, ordenes, entregar)
}

func (r *Receptor) atender(ctx context.Context, c net.PacketConn, ordenes func() lectura.Ordenes, entregar func(any, error)) (err error) {
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	r.archivos = map[string]*archivo{}
	defer func() {
		err = errors.Join(err, r.cerrarTodo())
		_ = c.Close()
	}()
	buf := make([]byte, 64<<10)
	var vaciado, informe time.Time
	for {
		if err := c.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}
		k, de, err := c.ReadFrom(buf)
		t := r.Ahora()
		var ne net.Error
		switch {
		case err == nil:
			if err := r.llega(buf[:k], de, t, ordenes().Emisores); err != nil {
				return err
			}
		case errors.As(err, &ne) && ne.Timeout():
		case ctx.Err() != nil:
			return nil
		default:
			return err
		}
		if t.Sub(vaciado) >= vaciarCada { // también cierra los del día anterior
			vaciado = t
			if err := r.cerrarTodo(); err != nil {
				return err
			}
		}
		if t.Sub(informe) >= time.Minute {
			informe = t
			entregar(r.datos(), nil)
		}
	}
}

type cupo struct {
	desde time.Time
	n     int
}

func (c cupo) sumar(t time.Time) cupo {
	if t.Sub(c.desde) >= ventana || t.Before(c.desde) {
		c = cupo{desde: t}
	}
	c.n++
	return c
}

// llega un datagrama: primero se sabe de quién es y luego se cuenta su cupo. El ruido de otros no calla a un emisor, ni un emisor a otro.
// Un CONFIG_I no cuenta en el cupo ni en el tope del día de lo demás (B4): una ráfaga con la IP del switch no lo tira. Tiene su propio
// tope por emisor y por minuto: una ráfaga de CONFIG_I falsos solo ciega ese minuto y no llena el disco; se dice cuándo, para Salud.
func (r *Receptor) llega(d []byte, de net.Addr, t time.Time, emisores []lectura.Emisor) error {
	u, es := de.(*net.UDPAddr)
	if !es {
		return nil
	}
	ip, equipo := u.IP.String(), ""
	for _, e := range emisores {
		if e.IP == ip && formaEquipo.MatchString(e.Nombre) {
			equipo = e.Nombre
		}
	}
	if equipo == "" {
		r.ajenos.Add(1)
		return nil
	}
	if r.cupos == nil {
		r.cupos = map[string]cupo{}
	}
	m, sirve := Interpretar(d, ip, equipo, t)
	if !sirve {
		r.descartados.Add(1)
		return nil
	}
	config := m.Cisco == "SYS-5-CONFIG_I" && len(d) <= maxConfig // uno de verdad mide menos de 300 bytes; uno largo va al cupo normal
	if config {
		if r.cuposConfig == nil {
			r.cuposConfig = map[string]cupo{}
		}
		c := r.cuposConfig[equipo]
		if t.Sub(c.desde) >= time.Minute || t.Before(c.desde) {
			c = cupo{desde: t}
		}
		c.n++
		if r.cuposConfig[equipo] = c; c.n > porMinutoConfig {
			r.descartados.Add(1)
			r.configTopado.Store(t.Unix())
			return nil
		}
	} else {
		c := r.cupos[equipo].sumar(t) // solo emisores del inventario: no crece sin fin
		if r.cupos[equipo] = c; c.n > porVentana {
			r.descartados.Add(1)
			return nil
		}
	}
	ruta := filepath.Join(r.Carpeta, equipo, t.Format("2006-01"), t.Format("2006-01-02")+".jsonl")
	a := r.archivos[ruta]
	if a == nil {
		for k, x := range r.archivos { // el de otro día de este emisor ya no se escribe
			if strings.HasPrefix(k, filepath.Join(r.Carpeta, equipo)+string(filepath.Separator)) {
				if err := errors.Join(x.w.Flush(), x.f.Close()); err != nil {
					return fmt.Errorf("syslog: %w", err)
				}
				delete(r.archivos, k)
			}
		}
		if err := os.MkdirAll(filepath.Dir(ruta), 0o750); err != nil {
			return err
		}
		f, err := os.OpenFile(ruta, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return err
		}
		i, err := f.Stat()
		if err != nil {
			return errors.Join(err, f.Close())
		}
		a = &archivo{f: f, w: bufio.NewWriterSize(f, 64<<10), bytes: i.Size()}
		r.archivos[ruta] = a
	}
	j, err := json.Marshal(m)
	if err != nil {
		return err
	}
	n := int64(len(j)) + 1
	if !config && a.bytes-a.config+n > topeDia {
		r.descartados.Add(1)
		return nil
	}
	if _, err := a.w.Write(append(j, '\n')); err != nil {
		return fmt.Errorf("syslog: %w", err)
	}
	a.bytes += n
	if config {
		a.config += n
	}
	r.guardados.Add(1)
	return nil
}

func (r *Receptor) cerrarTodo() (err error) {
	for k, a := range r.archivos {
		err = errors.Join(err, a.w.Flush(), a.f.Close())
		delete(r.archivos, k)
	}
	return err
}

// datos: what the receiver counts since it started.
func (r *Receptor) datos() lectura.DatosSyslog {
	return lectura.DatosSyslog{Guardados: r.guardados.Load(), Descartados: r.descartados.Load(), Ajenos: r.ajenos.Load(), ConfigTopado: r.configTopado.Load()}
}
