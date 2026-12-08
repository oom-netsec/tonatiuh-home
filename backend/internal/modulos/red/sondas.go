// Package red vigila equipos, internet, velocidad y el consumo del módem.
package red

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

	"tonatiuh/backend/internal/lectura"
)

const (
	paquetes  = 3
	esperaEco = time.Second
	aLaVez    = 8
)

// Eco manda un ping y dice cuánto tardó. Usa el socket de ping sin privilegios del kernel (net.ipv4.ping_group_range).
func Eco(ctx context.Context, ip string, sec int) (time.Duration, error) {
	destino := net.ParseIP(ip).To4()
	if destino == nil {
		return 0, fmt.Errorf("IP inválida: %s", ip)
	}
	c, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return 0, err
	}
	defer c.Close()
	limite := time.Now().Add(esperaEco)
	if d, hay := ctx.Deadline(); hay && d.Before(limite) {
		limite = d
	}
	if err := c.SetDeadline(limite); err != nil {
		return 0, err
	}
	m := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: sec, Data: []byte("tonatiuh")}}
	b, err := m.Marshal(nil)
	if err != nil {
		return 0, err
	}
	t := time.Now()
	if _, err := c.WriteTo(b, &net.UDPAddr{IP: destino}); err != nil {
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
		if u, es := de.(*net.UDPAddr); es && u.IP.Equal(destino) {
			if e, es := r.Body.(*icmp.Echo); es && e.Seq == sec {
				return time.Since(t), nil
			}
		}
	}
}

// Tocar abre y cierra una conexión TCP.
func Tocar(ctx context.Context, ip string, puerto int) (time.Duration, error) {
	t := time.Now()
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, fmt.Sprint(puerto)))
	if err != nil {
		return time.Since(t), err
	}
	return time.Since(t), c.Close()
}

// Sondas vigila los equipos que manda el núcleo (por su IP de ahora: la identidad es la MAC).
type Sondas struct {
	Eco   func(context.Context, string, int) (time.Duration, error)
	Tocar func(context.Context, string, int) (time.Duration, error)
}

// Leer todos los objetivos, unos pocos a la vez.
func (s Sondas) Leer(ctx context.Context, o lectura.Ordenes) (any, error) {
	if len(o.Objetivos) == 0 { // una lectura vacía: «nada que medir», no «no se sabe»
		return []lectura.Sonda{}, nil
	}
	r := make([]lectura.Sonda, len(o.Objetivos))
	hecha := make([]bool, len(o.Objetivos)) // measured before the limit
	var propio error                        // un error nuestro (sin permiso de ping, sin red) no es que todo se cayó
	var mu sync.Mutex
	var wg sync.WaitGroup
	turno := make(chan struct{}, aLaVez)
	for i, x := range o.Objetivos {
		wg.Go(func() {
			select {
			case turno <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-turno }()
			var err error
			if r[i], err = s.una(ctx, x); err != nil {
				mu.Lock()
				propio = err
				mu.Unlock()
			}
			hecha[i] = ctx.Err() == nil // cut by the limit: not measured, not «down»
		})
	}
	wg.Wait()
	if propio != nil {
		return nil, propio
	}
	if ctx.Err() == nil {
		return r, nil
	}
	// Past the limit: what was measured goes, with an error that says how many weren't (audit 0.3; it used to lose everything).
	var parte []lectura.Sonda
	for i := range r {
		if hecha[i] {
			parte = append(parte, r[i])
		}
	}
	err := fmt.Errorf("%d de %d objetivos sin medir a tiempo", len(r)-len(parte), len(r))
	if len(parte) == 0 {
		return nil, err // not «nothing to measure»
	}
	return parte, err
}

func (s Sondas) una(ctx context.Context, x lectura.Objetivo) (lectura.Sonda, error) {
	r := lectura.Sonda{Equipo: x.Equipo, PerdidaPct: 100}
	if x.Tipo == "tcp" {
		d, err := s.Tocar(ctx, x.IP, x.Puerto)
		if err == nil {
			r.OK, r.PerdidaPct, r.LatenciaMs = true, 0, ms(d)
		}
		return r, sinRed(err)
	}
	var suma time.Duration
	n := 0
	for i := range paquetes {
		d, err := s.Eco(ctx, x.IP, i+1)
		if err == nil {
			suma += d
			n++
		} else if e := sinRed(err); e != nil {
			return r, e
		}
	}
	r.PerdidaPct = float64(100 * (paquetes - n) / paquetes)
	if n > 0 {
		r.OK, r.LatenciaMs = true, ms(suma/time.Duration(n))
	}
	return r, nil
}

func ms(d time.Duration) *float64 {
	x := float64(d.Round(100*time.Microsecond).Microseconds()) / 1000
	return &x
}

func sinRed(err error) error {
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
	Tocar func(context.Context, string, int) (time.Duration, error)

	perdidos []int // de los intentos de las últimas lecturas
}

// lecturasPerdida: con 3 intentos por lectura, una sola solo puede decir 0, 33, 67 o 100.
const lecturasPerdida = 10

// lecturasRecientes dicen si la pérdida sigue (el estado); el porcentaje tarda más en olvidar un corte.
const lecturasRecientes = 3

// contesta: «conexión rechazada» también es contestar.
func (i *Internet) contesta(ctx context.Context, ip string, puerto int) (time.Duration, bool) {
	d, err := i.Tocar(ctx, ip, puerto)
	return d, err == nil || errors.Is(err, syscall.ECONNREFUSED)
}

// Leer.
func (i *Internet) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	var d lectura.DatosInternet
	var suma time.Duration
	n := 0
	for range paquetes {
		if t, ok := i.contesta(ctx, "1.1.1.1", 443); ok {
			suma += t
			n++
		}
	}
	perdidos := paquetes - n
	if n == 0 { // que no sea solo 1.1.1.1
		if t, ok := i.contesta(ctx, "8.8.8.8", 443); ok {
			suma, n, perdidos = t, 1, 0
		}
	}
	d.EnLinea = n > 0
	if n > 0 {
		d.LatenciaMs = ms(suma / time.Duration(n))
	}
	_, d.Modem = i.contesta(ctx, i.Modem, 80)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	i.perdidos = append(i.perdidos, perdidos)
	i.perdidos = i.perdidos[max(0, len(i.perdidos)-lecturasPerdida):]
	d.PerdidaPct = perdida(i.perdidos)
	d.PerdidaRecientePct = perdida(i.perdidos[max(0, len(i.perdidos)-lecturasRecientes):])
	return d, nil
}

func perdida(perdidos []int) *float64 {
	total := 0
	for _, x := range perdidos {
		total += x
	}
	p := math.Round(float64(1000*total)/float64(paquetes*len(perdidos))) / 10
	return &p
}
