package executor

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"
)

// TFTP receiver for ONE file: it opens for a few seconds so the switch can send its configuration, then closes.
// It only accepts writes, only from the expected IP and only with the random name given to the switch.
// TFTP does not encrypt: the configuration travels in the clear over the home network for those seconds.
const (
	maxConfig = 1 << 20
	blk       = 512

	opWRQ, opDATA, opACK, opERROR = 2, 3, 4, 5
)

type receiver struct {
	con     *net.UDPConn
	origin  netip.Addr
	name    string
	ignored int // packets from another address, port or name: counted, never answered (audit 0.3)
}

func openReceiver(listen netip.AddrPort, origin netip.Addr, name string) (*receiver, error) {
	c, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(listen))
	if err != nil {
		return nil, err
	}
	return &receiver{con: c, origin: origin.Unmap(), name: name}, nil
}

func (r *receiver) closeFn() { _ = r.con.Close() }

func readUntil(ctx context.Context, c *net.UDPConn, buf []byte, waitTime time.Duration) (int, netip.AddrPort, error) {
	bound := time.Now().Add(waitTime)
	if d, there := ctx.Deadline(); there && d.Before(bound) {
		bound = d
	}
	if err := c.SetReadDeadline(bound); err != nil {
		return 0, netip.AddrPort{}, err
	}
	n, de, err := c.ReadFromUDPAddrPort(buf)
	return n, netip.AddrPortFrom(de.Addr().Unmap(), de.Port()), err
}

// wait returns the file. Anything that does not fit is ignored without an answer.
func (r *receiver) wait(ctx context.Context) ([]byte, error) {
	buf := make([]byte, blk+4)
	for {
		if ctx.Err() != nil {
			return nil, errors.New("the device did not send the configuration in time")
		}
		n, de, err := readUntil(ctx, r.con, buf, time.Second)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return nil, err
		}
		if n < 4 || de.Addr() != r.origin || binary.BigEndian.Uint16(buf) != opWRQ {
			r.ignored++
			continue
		}
		if name, _, there := strings.Cut(string(buf[2:n]), "\x00"); there && name == r.name {
			return r.transfer(ctx, de)
		}
		r.ignored++
	}
}

func (r *receiver) transfer(ctx context.Context, who netip.AddrPort) ([]byte, error) {
	local := r.con.LocalAddr().(*net.UDPAddr)
	t, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local.IP})
	if err != nil {
		return nil, err
	}
	defer t.Close()
	sends := func(b []byte) { _, _ = t.WriteToUDPAddrPort(b, who) }
	ack := func(n uint16) []byte { return binary.BigEndian.AppendUint16([]byte{0, opACK}, n) }
	last, expected := ack(0), uint16(1)
	sends(last)
	var data []byte
	buf := make([]byte, blk+4)
	for {
		if ctx.Err() != nil {
			return nil, errors.New("the device did not finish sending the configuration")
		}
		n, de, err := readUntil(ctx, t, buf, 2*time.Second)
		if err != nil {
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				return nil, err
			}
			sends(last) // something was lost: repeat the last ack
			continue
		}
		if de != who || n < 4 {
			r.ignored++
			continue
		}
		switch binary.BigEndian.Uint16(buf) {
		case opERROR:
			return nil, errors.New("the device cancelled the transfer")
		case opDATA:
		default:
			continue
		}
		if binary.BigEndian.Uint16(buf[2:]) != expected {
			sends(last) // repeated: its ack was lost
			continue
		}
		if len(data)+n-4 > maxConfig {
			sends(append([]byte{0, opERROR, 0, 3}, "too large\x00"...))
			return nil, errors.New("the file is too large")
		}
		data = append(data, buf[4:n]...)
		last = ack(expected)
		sends(last)
		if n-4 < blk {
			return data, nil
		}
		expected++
	}
}
