package syslogd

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

	"tonatiuh/backend/internal/reading"
)

// Receptor UDP. Solo guarda lo que llega de los emisores del inventario; lo demás se descarta sin escribir nada.
type Receiver struct {
	Listen string // :514
	Folder string
	Now    func() time.Time

	saved, dropped atomic.Int64
	foreign        atomic.Int64 // from addresses that aren't inventory emitters (audit 0.3: counted, not stored)
	configCapped   atomic.Int64 // la última vez (unix) que se descartó un CONFIG_I por su tope
	files          map[string]*file
	slots          map[string]slot
	configSlots    map[string]slot // CONFIG_I por emisor y por minuto
}

type file struct {
	f             *os.File
	w             *bufio.Writer
	bytes, config int64 // escrito hoy: todo (con lo que ya había al abrir) y solo CONFIG_I
}

var deviceShape = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,40}$`)

// Correr hasta que termina ctx; cada minuto informa cuánto guardó.
func (r *Receiver) Run(ctx context.Context, orders func() reading.Orders, deliver func(any, error)) error {
	var lc net.ListenConfig
	c, err := lc.ListenPacket(ctx, "udp4", r.Listen)
	if err != nil {
		return err
	}
	return r.serve(ctx, c, orders, deliver)
}

func (r *Receiver) serve(ctx context.Context, c net.PacketConn, orders func() reading.Orders, deliver func(any, error)) (err error) {
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	r.files = map[string]*file{}
	defer func() {
		err = errors.Join(err, r.closeAll())
		_ = c.Close()
	}()
	buf := make([]byte, 64<<10)
	var emptied, statusReport time.Time
	for {
		if err := c.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}
		k, de, err := c.ReadFrom(buf)
		t := r.Now()
		var ne net.Error
		switch {
		case err == nil:
			if err := r.arrives(buf[:k], de, t, orders().Senders); err != nil {
				return err
			}
		case errors.As(err, &ne) && ne.Timeout():
		case ctx.Err() != nil:
			return nil
		default:
			return err
		}
		if t.Sub(emptied) >= emptyEvery { // también cierra los del día anterior
			emptied = t
			if err := r.closeAll(); err != nil {
				return err
			}
		}
		if t.Sub(statusReport) >= time.Minute {
			statusReport = t
			deliver(r.data(), nil)
		}
	}
}

type slot struct {
	since time.Time
	n     int
}

func (c slot) add(t time.Time) slot {
	if t.Sub(c.since) >= window || t.Before(c.since) {
		c = slot{since: t}
	}
	c.n++
	return c
}

// llega un datagrama: primero se sabe de quién es y luego se cuenta su cupo. El ruido de otros no calla a un emisor, ni un emisor a otro.
// Un CONFIG_I no cuenta en el cupo ni en el tope del día de lo demás (B4): una ráfaga con la IP del switch no lo tira. Tiene su propio
// tope por emisor y por minuto: una ráfaga de CONFIG_I falsos solo ciega ese minuto y no llena el disco; se dice cuándo, para Salud.
func (r *Receiver) arrives(d []byte, de net.Addr, t time.Time, senders []reading.Sender) error {
	u, es := de.(*net.UDPAddr)
	if !es {
		return nil
	}
	ip, device := u.IP.String(), ""
	for _, e := range senders {
		if e.IP == ip && deviceShape.MatchString(e.Name) {
			device = e.Name
		}
	}
	if device == "" {
		r.foreign.Add(1)
		return nil
	}
	if r.slots == nil {
		r.slots = map[string]slot{}
	}
	m, serves := Parse(d, ip, device, t)
	if !serves {
		r.dropped.Add(1)
		return nil
	}
	config := m.Cisco == "SYS-5-CONFIG_I" && len(d) <= maxConfig // uno de verdad mide menos de 300 bytes; uno largo va al cupo normal
	if config {
		if r.configSlots == nil {
			r.configSlots = map[string]slot{}
		}
		c := r.configSlots[device]
		if t.Sub(c.since) >= time.Minute || t.Before(c.since) {
			c = slot{since: t}
		}
		c.n++
		if r.configSlots[device] = c; c.n > byConfigMinute {
			r.dropped.Add(1)
			r.configCapped.Store(t.Unix())
			return nil
		}
	} else {
		c := r.slots[device].add(t) // solo emisores del inventario: no crece sin fin
		if r.slots[device] = c; c.n > byWindow {
			r.dropped.Add(1)
			return nil
		}
	}
	rpath := filepath.Join(r.Folder, device, t.Format("2006-01"), t.Format("2006-01-02")+".jsonl")
	a := r.files[rpath]
	if a == nil {
		for k, x := range r.files { // el de otro día de este emisor ya no se escribe
			if strings.HasPrefix(k, filepath.Join(r.Folder, device)+string(filepath.Separator)) {
				if err := errors.Join(x.w.Flush(), x.f.Close()); err != nil {
					return fmt.Errorf("syslog: %w", err)
				}
				delete(r.files, k)
			}
		}
		if err := os.MkdirAll(filepath.Dir(rpath), 0o750); err != nil {
			return err
		}
		f, err := os.OpenFile(rpath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return err
		}
		i, err := f.Stat()
		if err != nil {
			return errors.Join(err, f.Close())
		}
		a = &file{f: f, w: bufio.NewWriterSize(f, 64<<10), bytes: i.Size()}
		r.files[rpath] = a
	}
	j, err := json.Marshal(m)
	if err != nil {
		return err
	}
	n := int64(len(j)) + 1
	if !config && a.bytes-a.config+n > limitDay {
		r.dropped.Add(1)
		return nil
	}
	if _, err := a.w.Write(append(j, '\n')); err != nil {
		return fmt.Errorf("syslog: %w", err)
	}
	a.bytes += n
	if config {
		a.config += n
	}
	r.saved.Add(1)
	return nil
}

func (r *Receiver) closeAll() (err error) {
	for k, a := range r.files {
		err = errors.Join(err, a.w.Flush(), a.f.Close())
		delete(r.files, k)
	}
	return err
}

// datos: what the receiver counts since it started.
func (r *Receiver) data() reading.SyslogData {
	return reading.SyslogData{Saved: r.saved.Load(), Dropped: r.dropped.Load(), Foreign: r.foreign.Load(), ConfigCapped: r.configCapped.Load()}
}
