// Package red vigila equipos, internet, velocidad y el consumo del módem.
package net

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"tonatiuh/backend/internal/reading"
)

const (
	packets = 3
	ecoWait = time.Second
	atOnce  = 8
)

// Eco manda un ping y dice cuánto tardó. Usa el socket de ping sin privilegios del kernel (net.ipv4.ping_group_range).
func Eco(ctx context.Context, ip string, sec int) (time.Duration, error) {
	destination := net.ParseIP(ip).To4()
	if destination == nil {
		return 0, fmt.Errorf("IP inválida: %s", ip)
	}
	c, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return 0, err
	}
	defer c.Close()
	bound := time.Now().Add(ecoWait)
	if d, there := ctx.Deadline(); there && d.Before(bound) {
		bound = d
	}
	if err := c.SetDeadline(bound); err != nil {
		return 0, err
	}
	m := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: sec, Data: []byte("tonatiuh")}}
	b, err := m.Marshal(nil)
	if err != nil {
		return 0, err
	}
	t := time.Now()
	if _, err := c.WriteTo(b, &net.UDPAddr{IP: destination}); err != nil {
		return 0, err
	}
	buf := make([]byte, 512)
	for {
		n, de, err := c.ReadFrom(buf)
		if err != nil {
			return 0, err
		}
		r, err := icmp.ParseMessage(1, buf[:n])
		if err != nil || r.Type != ipv4.ICMPTypeEchoReply {
			continue
		}
		if u, is := de.(*net.UDPAddr); is && u.IP.Equal(destination) {
			if e, is := r.Body.(*icmp.Echo); is && e.Seq == sec {
				return time.Since(t), nil
			}
		}
	}
}

// Tocar abre y cierra una conexión TCP.
func Touch(ctx context.Context, ip string, port int) (time.Duration, error) {
	t := time.Now()
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, fmt.Sprint(port)))
	if err != nil {
		return time.Since(t), err
	}
	return time.Since(t), c.Close()
}

// Sondas vigila los equipos que manda el núcleo (por su IP de ahora: la identidad es la MAC).
type Probes struct {
	Eco   func(context.Context, string, int) (time.Duration, error)
	Touch func(context.Context, string, int) (time.Duration, error)
}

// Leer todos los objetivos, unos pocos a la vez.
func (s Probes) Read(ctx context.Context, or reading.Orders) (any, error) {
	if len(or.Targets) == 0 { // una lectura vacía: «nada que medir», no «no se sabe»
		return []reading.Probe{}, nil
	}
	r := make([]reading.Probe, len(or.Targets))
	done := make([]bool, len(or.Targets)) // measured before the limit
	var own error                         // un error nuestro (sin permiso de ping, sin red) no es que todo se cayó
	var mu sync.Mutex
	var wg sync.WaitGroup
	turn := make(chan struct{}, atOnce)
	for i, x := range or.Targets {
		wg.Go(func() {
			select {
			case turn <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-turn }()
			var err error
			if r[i], err = s.one(ctx, x); err != nil {
				mu.Lock()
				own = err
				mu.Unlock()
			}
			done[i] = ctx.Err() == nil // cut by the limit: not measured, not «down»
		})
	}
	wg.Wait()
	if own != nil {
		return nil, own
	}
	if ctx.Err() == nil {
		return r, nil
	}
	// Past the limit: what was measured goes, with an error that says how many weren't (audit 0.3; it used to lose everything).
	var part []reading.Probe
	for i := range r {
		if done[i] {
			part = append(part, r[i])
		}
	}
	err := fmt.Errorf("%d de %d objetivos sin medir a tiempo", len(r)-len(part), len(r))
	if len(part) == 0 {
		return nil, err // not «nothing to measure»
	}
	return part, err
}

func (s Probes) one(ctx context.Context, x reading.Target) (reading.Probe, error) {
	r := reading.Probe{Device: x.Device, LossPct: 100}
	if x.Type == "tcp" {
		d, err := s.Touch(ctx, x.IP, x.Port)
		if err == nil {
			r.OK, r.LossPct, r.LatencyMs = true, 0, ms(d)
		}
		return r, noNetwork(err)
	}
	var sum time.Duration
	n := 0
	for i := range packets {
		d, err := s.Eco(ctx, x.IP, i+1)
		if err == nil {
			sum += d
			n++
		} else if e := noNetwork(err); e != nil {
			return r, e
		}
	}
	r.LossPct = float64(100 * (packets - n) / packets)
	if n > 0 {
		r.OK, r.LatencyMs = true, ms(sum/time.Duration(n))
	}
	return r, nil
}

func ms(d time.Duration) *float64 {
	x := float64(d.Round(100*time.Microsecond).Microseconds()) / 1000
	return &x
}

func noNetwork(err error) error {
	for _, e := range []error{syscall.EPERM, syscall.EACCES, syscall.ENETUNREACH, syscall.ENETDOWN, syscall.EMFILE, syscall.ENFILE} {
		if errors.Is(err, e) {
			return fmt.Errorf("no se pudo vigilar: %w", err)
		}
	}
	return nil
}

// Internet y módem: una conexión TCP que se cierra enseguida (no manda datos).
type Internet struct {
	Modem string
	Touch func(context.Context, string, int) (time.Duration, error)

	lost []int // de los intentos de las últimas lecturas
}

// lecturasPerdida: con 3 intentos por lectura, una sola solo puede decir 0, 33, 67 o 100.
const lossReadings = 10

// lecturasRecientes dicen si la pérdida sigue (el estado); el porcentaje tarda más en olvidar un corte.
const recentReadings = 3

// contesta: «conexión rechazada» también es contestar.
func (i *Internet) answers(ctx context.Context, ip string, port int) (time.Duration, bool) {
	d, err := i.Touch(ctx, ip, port)
	return d, err == nil || errors.Is(err, syscall.ECONNREFUSED)
}

// Leer.
func (i *Internet) Read(ctx context.Context, _ reading.Orders) (any, error) {
	var d reading.InternetData
	var sum time.Duration
	n := 0
	for range packets {
		if t, ok := i.answers(ctx, "1.1.1.1", 443); ok {
			sum += t
			n++
		}
	}
	lost := packets - n
	if n == 0 { // que no sea solo 1.1.1.1
		if t, ok := i.answers(ctx, "8.8.8.8", 443); ok {
			sum, n, lost = t, 1, 0
		}
	}
	d.Online = n > 0
	if n > 0 {
		d.LatencyMs = ms(sum / time.Duration(n))
	}
	_, d.Modem = i.answers(ctx, i.Modem, 80)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	i.lost = append(i.lost, lost)
	i.lost = i.lost[max(0, len(i.lost)-lossReadings):]
	d.LossPct = loss(i.lost)
	d.RecentLossPct = loss(i.lost[max(0, len(i.lost)-recentReadings):])
	return d, nil
}

func loss(lost []int) *float64 {
	total := 0
	for _, x := range lost {
		total += x
	}
	p := math.Round(float64(1000*total)/float64(packets*len(lost))) / 10
	return &p
}
