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

// Copier asks the switch for its configuration through ccCopy towards a single-use TFTP receiver. It changes nothing on the switch.
type Copier struct {
	E         device
	Switch    netip.Addr
	Listen    netip.AddrPort // 0.0.0.0:69
	Own       netip.Addr     // the IP the switch reaches it at; invalid = find it out
	Published bool           // this receiver answers the house's port 69 even if it is another port inside (compose.tftp.yml)
	Actions   *Actions       // optional: remembers what was read to decide with it
	Turn      *sync.Mutex    // shared between switches: one copy at a time, they all use the same receiver; nil, its own
	one       sync.Mutex
}

// Copy returns the running or the startup configuration.
func (c *Copier) Copy(ctx context.Context, which string) ([]byte, error) {
	origin := map[string]int{orders.Running: runningArchive, orders.Start: startArchive}[which]
	if origin == 0 {
		return nil, fault.Invalid("which", "Choose either the running or the startup configuration").T("error.switch.which_copy")
	}
	if err := c.Ready(); err != nil {
		return nil, err
	}
	one := cmp.Or(c.Turn, &c.one)
	if !one.TryLock() {
		return nil, fault.Conflict("busy", "Another copy is in progress").T("error.switch.copy_busy")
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
		return nil, fault.Device("Couldn't copy the configuration: %v", err).T("error.switch.copy", "reason", err.Error())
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
		return nil, fmt.Errorf("could not open the receiver: %w", err)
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
	s, err := net.Dial("udp4", netip.AddrPortFrom(c.Switch, 161).String()) // sends nothing: tells which IP is used to reach the switch
	if err != nil {
		return netip.Addr{}, err
	}
	defer s.Close()
	return s.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}

// Ready says whether the switch can send something to this receiver: it can only send to port 69, and another one may be there.
func (c *Copier) Ready() error {
	if c.Published || c.Listen.Port() == 69 {
		return nil
	}
	return fault.NotAvailable("no_tftp", "The running configuration can't be read yet: the previous app is using the backup port. You can compare stored backups.").T("error.switch.no_tftp")
}
