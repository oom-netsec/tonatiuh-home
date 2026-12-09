package executor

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

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp"
)

const archiveLimit = 70 * time.Second

// Copiador pide al switch su configuración por ccCopy hacia un receptor TFTP de un uso. No cambia nada en el switch.
type Copier struct {
	E         device
	Switch    netip.Addr
	Listen    netip.AddrPort // 0.0.0.0:69
	Own       netip.Addr     // con qué IP lo alcanza el switch; inválida = se averigua
	Published bool           // al 69 de la casa contesta este receptor aunque dentro sea otro puerto (compose.tftp.yml)
	Actions   *Actions       // opcional: recuerda lo leído para decidir con ello
	Turn      *sync.Mutex    // compartido entre switches: una copia a la vez, todas usan el mismo receptor; nulo, el suyo
	one       sync.Mutex
}

// Copiar devuelve la configuración que corre o la de arranque.
func (c *Copier) Copy(ctx context.Context, which string) ([]byte, error) {
	origin := map[string]int{orders.Running: runningArchive, orders.Start: startArchive}[which]
	if origin == 0 {
		return nil, fault.Invalid("cual", "Solo «corriendo» o «arranque»").T("error.switch.copia_cual")
	}
	if err := c.Ready(); err != nil {
		return nil, err
	}
	one := cmp.Or(c.Turn, &c.one)
	if !one.TryLock() {
		return nil, fault.Conflict("ocupado", "Hay otra copia en curso").T("error.switch.copia_ocupada")
	}
	defer one.Unlock()
	ctx, end := context.WithTimeout(ctx, archiveLimit)
	defer end()
	time := 0
	if c.Actions != nil {
		time = c.Actions.time()
	}
	d, err := c.copy(ctx, origin)
	if err != nil {
		return nil, fault.Device("No se pudo copiar la configuración: %v", err).T("error.switch.copia", "motivo", err.Error())
	}
	if c.Actions != nil && which == orders.Running {
		c.Actions.Read(d, time)
	}
	return d, nil
}

func (c *Copier) copy(ctx context.Context, origin int) ([]byte, error) {
	own, err := c.ipMy()
	if err != nil {
		return nil, err
	}
	random := make([]byte, 12)
	_, _ = rand.Read(random)
	name := hex.EncodeToString(random)
	n, err := rand.Int(rand.Reader, big.NewInt(9000))
	if err != nil {
		return nil, err
	}
	row := int(n.Int64()) + 1000
	r, err := openReceiver(c.Listen, c.Switch, name)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir el receptor: %w", err)
	}
	defer r.closeFn()
	defer deleteArchive(context.WithoutCancel(ctx), c.E, row)
	if err := c.E.Write(ctx, snmp.Change{OID: archiveColumn(row, 2), Value: 1}, snmp.Change{OID: archiveColumn(row, 3), Value: origin},
		snmp.Change{OID: archiveColumn(row, 4), Value: 1}, snmp.Change{OID: archiveColumn(row, 5), Value: snmp.IP(own.String())},
		snmp.Change{OID: archiveColumn(row, 6), Value: name}, snmp.Change{OID: archiveColumn(row, 14), Value: 4}); err != nil {
		return nil, err
	}
	d, err := r.wait(ctx)
	if r.ignored > 0 { // TFTP can't prove who sent a packet: what didn't fit is at least counted
		slog.Warn("tftp: packets ignored during a configuration copy (another address, port or file name)", "ignored", r.ignored, "switch", c.Switch)
	}
	return d, err
}

func (c *Copier) ipMy() (netip.Addr, error) {
	if c.Own.IsValid() {
		return c.Own, nil
	}
	s, err := net.Dial("udp4", netip.AddrPortFrom(c.Switch, 161).String()) // no manda nada: dice con qué IP se sale hacia el switch
	if err != nil {
		return netip.Addr{}, err
	}
	defer s.Close()
	return s.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}

// Listo dice si el switch puede mandarle algo a este receptor: él solo sabe mandar al 69, y ahí puede estar el de otro.
func (c *Copier) Ready() error {
	if c.Published || c.Listen.Port() == 69 {
		return nil
	}
	return fault.NotAvailable("sin_tftp", "Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados.").T("error.switch.sin_tftp")
}
