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

	"tonatiuh/backend/internal/registro"
)

const (
	latido     = 30 * time.Second
	maxPaquete = 1 << 20
)

// ErrRechazado: el servidor no aceptó la identidad. Reintentar no ayuda.
var ErrRechazado = errors.New("MQTT: identidad rechazada")

// Opciones de conexión. TLS nulo = sin cifrar (solo dentro de la casa).
type Opciones struct {
	Dir, ClienteID, Usuario string
	Contrasena              registro.Secreto
	TLS                     *tls.Config
}

// Conexion abierta.
type Conexion struct {
	c     net.Conn
	r     *bufio.Reader
	mu    sync.Mutex // escribir
	id    uint16
	listo func() bool
}

func texto(b []byte, s string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

// Conectar y autenticarse. Al terminar ctx se cierra la conexión.
func Conectar(ctx context.Context, o Opciones) (*Conexion, error) {
	if len(o.ClienteID) > 255 || len(o.Usuario) > 1024 || len(o.Contrasena.Valor()) > 60_000 {
		return nil, errors.New("MQTT: opciones inválidas")
	}
	limite, cancelar := context.WithTimeout(ctx, 15*time.Second)
	defer cancelar()
	var d interface {
		DialContext(context.Context, string, string) (net.Conn, error)
	} = &net.Dialer{}
	if o.TLS != nil {
		d = &tls.Dialer{Config: o.TLS}
	}
	n, err := d.DialContext(limite, "tcp", o.Dir)
	if err != nil {
		return nil, fmt.Errorf("MQTT: %w", err)
	}
	c := nuevaPara(n)
	c.listo = context.AfterFunc(ctx, func() { _ = n.Close() })
	if err := c.saludar(o); err != nil {
		c.Cerrar()
		return nil, err
	}
	return c, nil
}

func (c *Conexion) saludar(o Opciones) error {
	banderas := byte(2) // sesión limpia
	if o.Usuario != "" {
		banderas |= 0xC0
	}
	p := append(texto(nil, "MQTT"), 4, banderas)
	p = binary.BigEndian.AppendUint16(p, uint16(latido*2/time.Second))
	p = texto(p, o.ClienteID)
	if o.Usuario != "" {
		p = texto(texto(p, o.Usuario), o.Contrasena.Valor())
	}
	if err := c.mandar(0x10, p); err != nil {
		return err
	}
	tipo, d, err := c.paquete(15 * time.Second)
	if err != nil {
		return err
	}
	if tipo>>4 != 2 || len(d) != 2 {
		return errors.New("MQTT: saludo inesperado")
	}
	switch d[1] {
	case 0:
		return nil
	case 2, 4, 5:
		return ErrRechazado
	}
	return fmt.Errorf("MQTT: el servidor contestó %d", d[1])
}

// Cerrar la conexión.
func (c *Conexion) Cerrar() { c.listo(); _ = c.c.Close() }

func (c *Conexion) mandar(tipo byte, d []byte) error {
	b := []byte{tipo}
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

func (c *Conexion) paquete(espera time.Duration) (byte, []byte, error) {
	if err := c.c.SetReadDeadline(time.Now().Add(espera)); err != nil {
		return 0, nil, err
	}
	tipo, err := c.r.ReadByte()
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
	if n > maxPaquete {
		return 0, nil, errors.New("MQTT: paquete demasiado grande")
	}
	d := make([]byte, n)
	if _, err := io.ReadFull(c.r, d); err != nil {
		return 0, nil, fmt.Errorf("MQTT: %w", err)
	}
	return tipo, d, nil
}

// Suscribir a un tema con QoS 0.
func (c *Conexion) Suscribir(tema string) error {
	c.id++
	return c.mandar(0x82, append(texto(binary.BigEndian.AppendUint16(nil, c.id), tema), 0))
}

// Publicar con QoS 0.
func (c *Conexion) Publicar(tema string, datos []byte) error {
	return c.mandar(0x30, append(texto(nil, tema), datos...))
}

// Leer entrega cada mensaje hasta que se corta la conexión.
func (c *Conexion) Leer(f func(tema string, datos []byte)) error {
	return c.LeerConMarca(func(tema string, d []byte, _ bool) { f(tema, d) })
}

// LeerConMarca: como Leer, y dice si el broker lo tenía retenido (uno viejo que alguien dejó, no uno de ahora).
func (c *Conexion) LeerConMarca(f func(tema string, datos []byte, retenido bool)) error {
	t := time.NewTicker(latido)
	defer t.Stop()
	fin := make(chan struct{})
	defer close(fin)
	go func() {
		for {
			select {
			case <-fin:
				return
			case <-t.C:
				if c.mandar(0xC0, nil) != nil {
					return
				}
			}
		}
	}()
	for {
		tipo, d, err := c.paquete(latido * 5 / 2)
		if err != nil {
			return err
		}
		switch tipo >> 4 {
		case 3:
			if len(d) < 2 || tipo&0x06 != 0 { // solo QoS 0
				return errors.New("MQTT: mensaje ilegible")
			}
			n := int(binary.BigEndian.Uint16(d))
			if len(d) < 2+n {
				return errors.New("MQTT: mensaje ilegible")
			}
			f(string(d[2:2+n]), d[2+n:], tipo&0x01 != 0)
		case 9:
			if len(d) < 3 || d[2] == 0x80 {
				return fmt.Errorf("%w: suscripción negada", ErrRechazado)
			}
		case 13:
		default:
			return fmt.Errorf("MQTT: paquete inesperado (%d)", tipo>>4)
		}
	}
}

func nuevaPara(n net.Conn) *Conexion {
	return &Conexion{c: n, r: bufio.NewReader(n), listo: func() bool { return true }}
}
