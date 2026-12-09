// Package brokerfalso es un servidor MQTT simulado para las pruebas. Guarda todo lo que el cliente mandó.
package fakebroker

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sync"
)

// Broker simulado.
type Broker struct {
	Code        byte // respuesta al CONNECT: 0 acepta, 5 rechaza
	DenyTopics  bool
	OnSubscribe func(b *Broker, c net.Conn, topic string) // p. ej. para publicar
	OnPublish   func(c net.Conn, topic, data string)

	mu                       sync.Mutex
	Connections              int
	User, Password, ClientID string
	Topics                   []string
	Published                map[string][]string
}

// Servir atiende hasta que se cierra l.
func (b *Broker) Serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go b.serve(c)
	}
}

// Ver el estado sin carreras.
func (b *Broker) View(f func()) { b.mu.Lock(); defer b.mu.Unlock(); f() }

func (b *Broker) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		typ, err := r.ReadByte()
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
		switch typ >> 4 {
		case 1:
			b.connect(d)
			c.Write([]byte{0x20, 2, 0, b.Code})
			if b.Code != 0 {
				return
			}
		case 3:
			k := int(binary.BigEndian.Uint16(d))
			b.mu.Lock()
			if b.Published == nil {
				b.Published = map[string][]string{}
			}
			b.Published[string(d[2:2+k])] = append(b.Published[string(d[2:2+k])], string(d[2+k:]))
			b.mu.Unlock()
			if b.OnPublish != nil {
				b.OnPublish(c, string(d[2:2+k]), string(d[2+k:]))
			}
		case 8:
			k := int(binary.BigEndian.Uint16(d[2:]))
			topic := string(d[4 : 4+k])
			b.mu.Lock()
			b.Topics = append(b.Topics, topic)
			b.mu.Unlock()
			res := byte(0)
			if b.DenyTopics {
				res = 0x80
			}
			c.Write([]byte{0x90, 3, d[0], d[1], res})
			if b.OnSubscribe != nil && !b.DenyTopics {
				b.OnSubscribe(b, c, topic)
			}
		case 12:
			c.Write([]byte{0xD0, 0})
		}
	}
}

func (b *Broker) connect(d []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Connections++
	field := func(i int) (string, int) {
		n := int(binary.BigEndian.Uint16(d[i:]))
		return string(d[i+2 : i+2+n]), i + 2 + n
	}
	i := 10
	b.ClientID, i = field(i)
	if d[7]&0x80 != 0 {
		b.User, i = field(i)
		b.Password, _ = field(i)
	}
}

// Publicar a un cliente.
func Publish(c net.Conn, topic, data string) { publish(c, 0x30, topic, data) }

// PublicarRetenido: como lo manda el broker al suscribirse, si alguien lo dejó retenido.
func PublishRetained(c net.Conn, topic, data string) { publish(c, 0x31, topic, data) }

func publish(c net.Conn, typ byte, topic, data string) {
	p := binary.BigEndian.AppendUint16(nil, uint16(len(topic)))
	p = append(append(p, topic...), data...)
	cab := []byte{typ}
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
