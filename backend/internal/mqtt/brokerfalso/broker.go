// Package brokerfalso es un servidor MQTT simulado para las pruebas. Guarda todo lo que el cliente mandó.
package brokerfalso

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sync"
)

// Broker simulado.
type Broker struct {
	Codigo      byte // respuesta al CONNECT: 0 acepta, 5 rechaza
	NegarTemas  bool
	AlSuscribir func(b *Broker, c net.Conn, tema string) // p. ej. para publicar
	AlPublicar  func(c net.Conn, tema, datos string)

	mu                             sync.Mutex
	Conexiones                     int
	Usuario, Contrasena, ClienteID string
	Temas                          []string
	Publicado                      map[string][]string
}

// Servir atiende hasta que se cierra l.
func (b *Broker) Servir(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go b.atender(c)
	}
}

// Ver el estado sin carreras.
func (b *Broker) Ver(f func()) { b.mu.Lock(); defer b.mu.Unlock(); f() }

func (b *Broker) atender(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		tipo, err := r.ReadByte()
		if err != nil {
			return
		}
		n, i := 0, 0
		for {
			x, err := r.ReadByte()
			if err != nil {
				return
			}
			n |= int(x&0x7f) << (7 * i)
			if i++; x&0x80 == 0 {
				break
			}
		}
		d := make([]byte, n)
		if _, err := io.ReadFull(r, d); err != nil {
			return
		}
		switch tipo >> 4 {
		case 1:
			b.conectar(d)
			c.Write([]byte{0x20, 2, 0, b.Codigo})
			if b.Codigo != 0 {
				return
			}
		case 3:
			k := int(binary.BigEndian.Uint16(d))
			b.mu.Lock()
			if b.Publicado == nil {
				b.Publicado = map[string][]string{}
			}
			b.Publicado[string(d[2:2+k])] = append(b.Publicado[string(d[2:2+k])], string(d[2+k:]))
			b.mu.Unlock()
			if b.AlPublicar != nil {
				b.AlPublicar(c, string(d[2:2+k]), string(d[2+k:]))
			}
		case 8:
			k := int(binary.BigEndian.Uint16(d[2:]))
			tema := string(d[4 : 4+k])
			b.mu.Lock()
			b.Temas = append(b.Temas, tema)
			b.mu.Unlock()
			res := byte(0)
			if b.NegarTemas {
				res = 0x80
			}
			c.Write([]byte{0x90, 3, d[0], d[1], res})
			if b.AlSuscribir != nil && !b.NegarTemas {
				b.AlSuscribir(b, c, tema)
			}
		case 12:
			c.Write([]byte{0xD0, 0})
		}
	}
}

func (b *Broker) conectar(d []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Conexiones++
	campo := func(i int) (string, int) {
		n := int(binary.BigEndian.Uint16(d[i:]))
		return string(d[i+2 : i+2+n]), i + 2 + n
	}
	i := 10
	b.ClienteID, i = campo(i)
	if d[7]&0x80 != 0 {
		b.Usuario, i = campo(i)
		b.Contrasena, _ = campo(i)
	}
}

// Publicar a un cliente.
func Publicar(c net.Conn, tema, datos string) { publicar(c, 0x30, tema, datos) }

// PublicarRetenido: como lo manda el broker al suscribirse, si alguien lo dejó retenido.
func PublicarRetenido(c net.Conn, tema, datos string) { publicar(c, 0x31, tema, datos) }

func publicar(c net.Conn, tipo byte, tema, datos string) {
	p := binary.BigEndian.AppendUint16(nil, uint16(len(tema)))
	p = append(append(p, tema...), datos...)
	cab := []byte{tipo}
	for n := len(p); ; {
		x := byte(n & 0x7f)
		if n >>= 7; n > 0 {
			cab = append(cab, x|0x80)
			continue
		}
		cab = append(cab, x)
		break
	}
	c.Write(append(cab, p...))
}
