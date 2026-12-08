package ejecutor

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"
)

// Receptor TFTP de UN archivo: se abre unos segundos para que el switch mande su configuración y se cierra.
// Solo acepta escribir, solo desde la IP esperada y solo con el nombre al azar que se le dio al switch.
// TFTP no cifra: la configuración viaja en claro por la red de la casa esos segundos.
const (
	maxConfig = 1 << 20
	bloque    = 512

	opWRQ, opDATA, opACK, opERROR = 2, 3, 4, 5
)

type receptor struct {
	con       *net.UDPConn
	origen    netip.Addr
	nombre    string
	ignorados int // packets from another address, port or name: counted, never answered (audit 0.3)
}

func abrirReceptor(escucha netip.AddrPort, origen netip.Addr, nombre string) (*receptor, error) {
	c, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(escucha))
	if err != nil {
		return nil, err
	}
	return &receptor{con: c, origen: origen.Unmap(), nombre: nombre}, nil
}

func (r *receptor) cerrar() { _ = r.con.Close() }

func leerHasta(ctx context.Context, c *net.UDPConn, buf []byte, espera time.Duration) (int, netip.AddrPort, error) {
	limite := time.Now().Add(espera)
	if d, hay := ctx.Deadline(); hay && d.Before(limite) {
		limite = d
	}
	if err := c.SetReadDeadline(limite); err != nil {
		return 0, netip.AddrPort{}, err
	}
	n, de, err := c.ReadFromUDPAddrPort(buf)
	return n, netip.AddrPortFrom(de.Addr().Unmap(), de.Port()), err
}

// esperar devuelve el archivo. Lo que no cuadra se ignora sin contestar.
func (r *receptor) esperar(ctx context.Context) ([]byte, error) {
	buf := make([]byte, bloque+4)
	for {
		if ctx.Err() != nil {
			return nil, errors.New("el equipo no mandó la configuración a tiempo")
		}
		n, de, err := leerHasta(ctx, r.con, buf, time.Second)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return nil, err
		}
		if n < 4 || de.Addr() != r.origen || binary.BigEndian.Uint16(buf) != opWRQ {
			r.ignorados++
			continue
		}
		if nombre, _, hay := strings.Cut(string(buf[2:n]), "\x00"); hay && nombre == r.nombre {
			return r.transferir(ctx, de)
		}
		r.ignorados++
	}
}

func (r *receptor) transferir(ctx context.Context, quien netip.AddrPort) ([]byte, error) {
	local := r.con.LocalAddr().(*net.UDPAddr)
	t, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local.IP})
	if err != nil {
		return nil, err
	}
	defer t.Close()
	manda := func(b []byte) { _, _ = t.WriteToUDPAddrPort(b, quien) }
	acuse := func(n uint16) []byte { return binary.BigEndian.AppendUint16([]byte{0, opACK}, n) }
	ultimo, esperado := acuse(0), uint16(1)
	manda(ultimo)
	var datos []byte
	buf := make([]byte, bloque+4)
	for {
		if ctx.Err() != nil {
			return nil, errors.New("el equipo no terminó de mandar la configuración")
		}
		n, de, err := leerHasta(ctx, t, buf, 2*time.Second)
		if err != nil {
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				return nil, err
			}
			manda(ultimo) // se perdió algo: repetir el último acuse
			continue
		}
		if de != quien || n < 4 {
			r.ignorados++
			continue
		}
		switch binary.BigEndian.Uint16(buf) {
		case opERROR:
			return nil, errors.New("el equipo canceló el envío")
		case opDATA:
		default:
			continue
		}
		if binary.BigEndian.Uint16(buf[2:]) != esperado {
			manda(ultimo) // repetido: su acuse se perdió
			continue
		}
		if len(datos)+n-4 > maxConfig {
			manda(append([]byte{0, opERROR, 0, 3}, "muy grande\x00"...))
			return nil, errors.New("el archivo es demasiado grande")
		}
		datos = append(datos, buf[4:n]...)
		ultimo = acuse(esperado)
		manda(ultimo)
		if n-4 < bloque {
			return datos, nil
		}
		esperado++
	}
}
