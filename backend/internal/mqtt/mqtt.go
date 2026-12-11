// Package mqtt is a minimal MQTT 3.1.1 client: connect, subscribe and publish with QoS 0. Nothing more is needed here.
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

// ErrRejected: the server did not accept the identity. Retrying does not help.
var ErrRejected = errors.New("MQTT: identity rejected")

// Options of a connection. Nil TLS = unencrypted (only inside the house).
type Options struct {
	Dir, ClientID, User string
	Password            logging.Secret
	TLS                 *tls.Config
}

// Connection is an open connection.
type Connection struct {
	c     net.Conn
	r     *bufio.Reader
	mu    sync.Mutex // write
	id    uint16
	ready func() bool
	early [][]byte // messages that came while waiting for a SUBACK: Read delivers them first (each the whole PUBLISH: type, then body)
}

func text(b []byte, s string) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

// Connect and authenticate. When ctx ends the connection is closed.
func Connect(ctx context.Context, o Options) (*Connection, error) {
	if len(o.ClientID) > 255 || len(o.User) > 1024 || len(o.Password.Value()) > 60_000 {
		return nil, errors.New("MQTT: invalid options")
	}
	bound, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var d interface {
		DialContext(context.Context, string, string) (net.Conn, error)
	} = &net.Dialer{}
	if o.TLS != nil {
		d = &tls.Dialer{Config: o.TLS}
	}
	n, err := d.DialContext(bound, "tcp", o.Dir)
	if err != nil {
		return nil, fmt.Errorf("MQTT: %w", err)
	}
	c := newFor(n)
	c.ready = context.AfterFunc(ctx, func() { _ = n.Close() })
	if err := c.greet(o); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Connection) greet(o Options) error {
	flags := byte(2) // clean session
	if o.User != "" {
		flags |= 0xC0
	}
	p := append(text(nil, "MQTT"), 4, flags)
	p = binary.BigEndian.AppendUint16(p, uint16(heartbeat*2/time.Second))
	p = text(p, o.ClientID)
	if o.User != "" {
		p = text(text(p, o.User), o.Password.Value())
	}
	if err := c.send(0x10, p); err != nil {
		return err
	}
	typ, d, err := c.pkg(15 * time.Second)
	if err != nil {
		return err
	}
	if typ>>4 != 2 || len(d) != 2 {
		return errors.New("MQTT: unexpected greeting")
	}
	switch d[1] {
	case 0:
		return nil
	case 2, 4, 5:
		return ErrRejected
	}
	return fmt.Errorf("MQTT: the server answered %d", d[1])
}

// Close the connection.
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
			return 0, nil, errors.New("MQTT: unreadable packet")
		}
	}
	if n > maxPackage {
		return 0, nil, errors.New("MQTT: packet too large")
	}
	d := make([]byte, n)
	if _, err := io.ReadFull(c.r, d); err != nil {
		return 0, nil, fmt.Errorf("MQTT: %w", err)
	}
	return typ, d, nil
}

// Subscribe to a topic with QoS 0 and wait for its SUBACK: a topic the broker's ACL refuses (0x80) is an error now, not a
// subscription that silently never delivers (audit 0.4, M3). Call it before Read.
func (c *Connection) Subscribe(topic string) error {
	c.id++
	if err := c.send(0x82, append(text(binary.BigEndian.AppendUint16(nil, c.id), topic), 0)); err != nil {
		return err
	}
	for {
		typ, d, err := c.pkg(subackWait)
		if err != nil {
			return err
		}
		switch typ >> 4 {
		case 9:
			if len(d) < 3 || binary.BigEndian.Uint16(d) != c.id {
				return errors.New("MQTT: unexpected SUBACK")
			}
			if d[2] == 0x80 {
				return fmt.Errorf("%w: subscription to %s denied", ErrRejected, topic)
			}
			return nil
		case 3: // a retained message of an earlier subscription
			if len(c.early) >= 256 {
				return errors.New("MQTT: too many messages before the SUBACK")
			}
			c.early = append(c.early, append([]byte{typ}, d...))
		case 13:
		default:
			return fmt.Errorf("MQTT: unexpected packet (%d)", typ>>4)
		}
	}
}

const subackWait = 10 * time.Second

// Publish with QoS 0.
func (c *Connection) Publish(topic string, data []byte) error {
	return c.send(0x30, append(text(nil, topic), data...))
}

// Read delivers each message until the connection drops.
func (c *Connection) Read(f func(topic string, data []byte)) error {
	return c.ReadWithBrand(func(topic string, d []byte, _ bool) { f(topic, d) })
}

// ReadWithBrand: like Read, and says whether the broker had it retained (an old one someone left, not a current one).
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
		var typ byte
		var d []byte
		var err error
		if len(c.early) > 0 {
			typ, d, c.early = c.early[0][0], c.early[0][1:], c.early[1:]
		} else if typ, d, err = c.pkg(heartbeat * 5 / 2); err != nil {
			return err
		}
		switch typ >> 4 {
		case 3:
			if len(d) < 2 || typ&0x06 != 0 { // QoS 0 only
				return errors.New("MQTT: unreadable message")
			}
			n := int(binary.BigEndian.Uint16(d))
			if len(d) < 2+n {
				return errors.New("MQTT: unreadable message")
			}
			f(string(d[2:2+n]), d[2+n:], typ&0x01 != 0)
		case 9:
			if len(d) < 3 || d[2] == 0x80 {
				return fmt.Errorf("%w: subscription denied", ErrRejected)
			}
		case 13:
		default:
			return fmt.Errorf("MQTT: unexpected packet (%d)", typ>>4)
		}
	}
}

func newFor(n net.Conn) *Connection {
	return &Connection{c: n, r: bufio.NewReader(n), ready: func() bool { return true }}
}
