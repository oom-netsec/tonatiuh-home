// Package mqtt es un cliente MQTT 3.1.1 mínimo: conectar, suscribirse y publicar con QoS 0. Nada más hace falta aquí.
package mqtt

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"tonatiuh/backend/internal/logging"
)

const (
	heartbeat  = 30 * time.Second
	maxPackage = 1 << 20
)

// ErrRechazado: el servidor no aceptó la identidad. Reintentar no ayuda.
var ErrRejected = errors.New("MQTT: identidad rechazada")

// Opciones de conexión. TLS nulo = sin cifrar (solo dentro de la casa).
type Options struct {
	Dir, ClientID, User string
	Password            logging.Secret
	TLS                 *tls.Config
}

// Conexion abierta.
type Connection struct {
	c     net.Conn
	r     *bufio.Reader
	mu    sync.Mutex // escribir
	id    uint16
	ready func() bool
}

func text(b []byte, s string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

// Conectar y autenticarse. Al terminar ctx se cierra la conexión.
func Connect(ctx context.Context, or Options) (*Connection, error) {
	if len(or.ClientID) > 255 || len(or.User) > 1024 || len(or.Password.Value()) > 60_000 {
		return nil, errors.New("MQTT: opciones inválidas")
	}
	bound, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var d interface {
		DialContext(context.Context, string, string) (net.Conn, error)
	} = &net.Dialer{}
	if or.TLS != nil {
		d = &tls.Dialer{Config: or.TLS}
	}
	n, err := d.DialContext(bound, "tcp", or.Dir)
	if err != nil {
		return nil, fmt.Errorf("MQTT: %w", err)
	}
	c := newFor(n)
	c.ready = context.AfterFunc(ctx, func() { _ = n.Close() })
	if err := c.greet(or); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Connection) greet(or Options) error {
	flags := byte(2) // sesión limpia
	if or.User != "" {
		flags |= 0xC0
	}
	p := append(text(nil, "MQTT"), 4, flags)
	p = binary.BigEndian.AppendUint16(p, uint16(heartbeat*2/time.Second))
	p = text(p, or.ClientID)
	if or.User != "" {
		p = text(text(p, or.User), or.Password.Value())
	}
	if err := c.send(0x10, p); err != nil {
		return err
	}
	typ, d, err := c.pkg(15 * time.Second)
	if err != nil {
		return err
	}
	if typ>>4 != 2 || len(d) != 2 {
		return errors.New("MQTT: saludo inesperado")
	}
	switch d[1] {
	case 0:
		return nil
	case 2, 4, 5:
		return ErrRejected
	}
	return fmt.Errorf("MQTT: el servidor contestó %d", d[1])
}

// Cerrar la conexión.
func (c *Connection) Close() { c.ready(); _ = c.c.Close() }

func (c *Connection) send(typ byte, d []byte) error {
	b := []byte{typ}
	for n := len(d); ; {
		x := byte(n & 0x7f)
		if n >>= 7; n > 0 {
			b = append(b, x|0x80)
			continue
		}
		b = append(b, x)
		break
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.c.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	if _, err := c.c.Write(append(b, d...)); err != nil {
		return fmt.Errorf("MQTT: %w", err)
	}
	return nil
}

func (c *Connection) pkg(waitTime time.Duration) (byte, []byte, error) {
	if err := c.c.SetReadDeadline(time.Now().Add(waitTime)); err != nil {
		return 0, nil, err
	}
	typ, err := c.r.ReadByte()
	if err != nil {
		return 0, nil, fmt.Errorf("MQTT: %w", err)
	}
	n := 0
	for i := 0; ; i++ {
		x, err := c.r.ReadByte()
		if err != nil {
			return 0, nil, fmt.Errorf("MQTT: %w", err)
		}
		n |= int(x&0x7f) << (7 * i)
		if x&0x80 == 0 {
			break
		}
		if i == 3 {
			return 0, nil, errors.New("MQTT: paquete ilegible")
		}
	}
	if n > maxPackage {
		return 0, nil, errors.New("MQTT: paquete demasiado grande")
	}
	d := make([]byte, n)
	if _, err := io.ReadFull(c.r, d); err != nil {
		return 0, nil, fmt.Errorf("MQTT: %w", err)
	}
	return typ, d, nil
}

// Suscribir a un tema con QoS 0.
func (c *Connection) Subscribe(topic string) error {
	c.id++
	return c.send(0x82, append(text(binary.BigEndian.AppendUint16(nil, c.id), topic), 0))
}

// Publicar con QoS 0.
func (c *Connection) Publish(topic string, data []byte) error {
	return c.send(0x30, append(text(nil, topic), data...))
}

// Leer entrega cada mensaje hasta que se corta la conexión.
func (c *Connection) Read(f func(topic string, data []byte)) error {
	return c.ReadWithBrand(func(topic string, d []byte, _ bool) { f(topic, d) })
}

// LeerConMarca: como Leer, y dice si el broker lo tenía retenido (uno viejo que alguien dejó, no uno de ahora).
func (c *Connection) ReadWithBrand(f func(topic string, data []byte, retained bool)) error {
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	end := make(chan struct{})
	defer close(end)
	go func() {
		for {
			select {
			case <-end:
				return
			case <-t.C:
				if c.send(0xC0, nil) != nil {
					return
				}
			}
		}
	}()
	for {
		typ, d, err := c.pkg(heartbeat * 5 / 2)
		if err != nil {
			return err
		}
		switch typ >> 4 {
		case 3:
			if len(d) < 2 || typ&0x06 != 0 { // solo QoS 0
				return errors.New("MQTT: mensaje ilegible")
			}
			n := int(binary.BigEndian.Uint16(d))
			if len(d) < 2+n {
				return errors.New("MQTT: mensaje ilegible")
			}
			f(string(d[2:2+n]), d[2+n:], typ&0x01 != 0)
		case 9:
			if len(d) < 3 || d[2] == 0x80 {
				return fmt.Errorf("%w: suscripción negada", ErrRejected)
			}
		case 13:
		default:
			return fmt.Errorf("MQTT: paquete inesperado (%d)", typ>>4)
		}
	}
}

func newFor(n net.Conn) *Connection {
	return &Connection{c: n, r: bufio.NewReader(n), ready: func() bool { return true }}
}
