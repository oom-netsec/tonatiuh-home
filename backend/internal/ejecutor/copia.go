package ejecutor

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/netip"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp"
)

const topeCopia = 70 * time.Second

// Copiador pide al switch su configuración por ccCopy hacia un receptor TFTP de un uso. No cambia nada en el switch.
type Copiador struct {
	E         equipo
	Switch    netip.Addr
	Escucha   netip.AddrPort // 0.0.0.0:69
	Propia    netip.Addr     // con qué IP lo alcanza el switch; inválida = se averigua
	Publicado bool           // al 69 de la casa contesta este receptor aunque dentro sea otro puerto (compose.tftp.yml)
	Acciones  *Acciones      // opcional: recuerda lo leído para decidir con ello
	Turno     *sync.Mutex    // compartido entre switches: una copia a la vez, todas usan el mismo receptor; nulo, el suyo
	una       sync.Mutex
}

// Copiar devuelve la configuración que corre o la de arranque.
func (c *Copiador) Copiar(ctx context.Context, cual string) ([]byte, error) {
	origen := map[string]int{ordenes.Corriendo: copiaCorriendo, ordenes.Arranque: copiaArranque}[cual]
	if origen == 0 {
		return nil, fallo.Invalido("cual", "Solo «corriendo» o «arranque»").T("error.switch.copia_cual")
	}
	if err := c.Listo(); err != nil {
		return nil, err
	}
	una := cmp.Or(c.Turno, &c.una)
	if !una.TryLock() {
		return nil, fallo.Conflicto("ocupado", "Hay otra copia en curso").T("error.switch.copia_ocupada")
	}
	defer una.Unlock()
	ctx, fin := context.WithTimeout(ctx, topeCopia)
	defer fin()
	vez := 0
	if c.Acciones != nil {
		vez = c.Acciones.vez()
	}
	d, err := c.copiar(ctx, origen)
	if err != nil {
		return nil, fallo.Equipo("No se pudo copiar la configuración: %v", err).T("error.switch.copia", "motivo", err.Error())
	}
	if c.Acciones != nil && cual == ordenes.Corriendo {
		c.Acciones.Leida(d, vez)
	}
	return d, nil
}

func (c *Copiador) copiar(ctx context.Context, origen int) ([]byte, error) {
	propia, err := c.miIP()
	if err != nil {
		return nil, err
	}
	azar := make([]byte, 12)
	_, _ = rand.Read(azar)
	nombre := hex.EncodeToString(azar)
	n, err := rand.Int(rand.Reader, big.NewInt(9000))
	if err != nil {
		return nil, err
	}
	fila := int(n.Int64()) + 1000
	r, err := abrirReceptor(c.Escucha, c.Switch, nombre)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir el receptor: %w", err)
	}
	defer r.cerrar()
	defer borrarCopia(context.WithoutCancel(ctx), c.E, fila)
	if err := c.E.Escribir(ctx, snmp.Cambio{OID: columnaCopia(fila, 2), Valor: 1}, snmp.Cambio{OID: columnaCopia(fila, 3), Valor: origen},
		snmp.Cambio{OID: columnaCopia(fila, 4), Valor: 1}, snmp.Cambio{OID: columnaCopia(fila, 5), Valor: snmp.IP(propia.String())},
		snmp.Cambio{OID: columnaCopia(fila, 6), Valor: nombre}, snmp.Cambio{OID: columnaCopia(fila, 14), Valor: 4}); err != nil {
		return nil, err
	}
	d, err := r.esperar(ctx)
	if r.ignorados > 0 { // TFTP can't prove who sent a packet: what didn't fit is at least counted
		slog.Warn("tftp: packets ignored during a configuration copy (another address, port or file name)", "ignored", r.ignorados, "switch", c.Switch)
	}
	return d, err
}

func (c *Copiador) miIP() (netip.Addr, error) {
	if c.Propia.IsValid() {
		return c.Propia, nil
	}
	s, err := net.Dial("udp4", netip.AddrPortFrom(c.Switch, 161).String()) // no manda nada: dice con qué IP se sale hacia el switch
	if err != nil {
		return netip.Addr{}, err
	}
	defer s.Close()
	return s.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}

// Listo dice si el switch puede mandarle algo a este receptor: él solo sabe mandar al 69, y ahí puede estar el de otro.
func (c *Copiador) Listo() error {
	if c.Publicado || c.Escucha.Port() == 69 {
		return nil
	}
	return fallo.NoDisponible("sin_tftp", "Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados.").T("error.switch.sin_tftp")
}
