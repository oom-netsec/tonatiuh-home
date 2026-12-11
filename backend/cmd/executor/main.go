// executor: the only thing with write credentials. It listens only on a Unix socket and only to the core.
//
//	executor -config /etc/tonatiuh/executor.json     serves
//	executor -new-pin /path/pin.env                  asks for the PIN twice and saves its hash (600)
package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/executor"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp"
)

type config struct {
	Socket    string         `json:"socket"`
	Key       string         `json:"key"`     // file with the key shared with the core
	Secrets   string         `json:"secrets"` // SW_RW_USER, SW_RW_AUTH, SW_RW_PRIV
	PIN       string         `json:"pin"`
	Protected string         `json:"protected"`
	Journal   string         `json:"journal"`
	Switch    netip.Addr     `json:"switch"`
	Port      uint16         `json:"port,omitempty"` // 0 = 161; another only to rehearse with a simulated device
	TFTP      netip.AddrPort `json:"tftp"`
	OwnIP     *netip.Addr    `json:"ownIp,omitempty"`
	LAN       []netip.Prefix `json:"lan"`
	VPN       []netip.Prefix `json:"vpn"`
	Bambu     *struct {
		Server string `json:"server"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIAL, BAMBU_TOKEN
	EWC *struct {
		Address string `json:"address"` // IP_EWC:22; the rest, next to the secrets (ewc_*)
	} `json:"ewc"` // missing = nobody is blocked
	Switches []otherSwitch `json:"switches"` // the others written to; SW_<KEY>_RW_USER, _AUTH, _PRIV
}

type otherSwitch struct {
	Key       string     `json:"key"`
	Switch    netip.Addr `json:"switch"`
	Port      uint16     `json:"port,omitempty"`
	Protected string     `json:"protected"`
}

// buildOthers: the other switches written to. One set up wrong or without its secrets stays read-only (the log says so) and does not
// stop the executor; one without its protected list is built, but nothing is written to it until it has one.
func buildOthers(c config, s map[string]logging.Secret, g *executor.Guard, turn *executor.Turn, archives *sync.Mutex, log *slog.Logger) ([]executor.Other, func()) {
	var r []executor.Other
	var closeFn []func()
	views, ips := map[string]bool{}, map[netip.Addr]bool{c.Switch: true}
	for i, x := range c.Switches {
		bad := func(por string) { log.Error("switch without writing", "key", x.Key, "reason", por) }
		switch {
		case i >= 8:
			bad("at most 8")
			continue
		case !reading.OtherSwitchKey(x.Key) || views[x.Key]:
			bad("repeated or invalid key")
			continue
		case !x.Switch.Is4() || x.Protected == "":
			bad("switch or protected is missing")
			continue
		case ips[x.Switch]:
			bad("its IP is another switch's")
			continue
		}
		views[x.Key], ips[x.Switch] = true, true
		p := "SW_" + strings.ToUpper(strings.ReplaceAll(x.Key, "-", "_")) + "_RW_"
		sw, err := snmp.New(snmp.Config{Host: x.Switch.String(), Port: x.Port, User: s[p+"USER"].Value(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
		if err != nil {
			bad(err.Error())
			continue
		}
		closeFn = append(closeFn, sw.Close)
		a, err := executor.New(executor.Config{Key: x.Key, Turn: turn, Protected: x.Protected, Journal: filepath.Join(filepath.Dir(c.Journal), "actions-"+x.Key+".jsonl"),
			LAN: c.LAN, VPN: c.VPN}, sw, g, log, time.Now)
		if err != nil {
			bad(err.Error())
			continue
		}
		cp := &executor.Copier{Actions: a, E: sw, Switch: x.Switch, Listen: c.TFTP, Published: tftpPublished(os.Getenv), Turn: archives}
		if c.OwnIP != nil {
			cp.Own = *c.OwnIP
		}
		r = append(r, executor.Other{Key: x.Key, A: a, C: cp})
	}
	return r, func() {
		for _, f := range closeFn {
			f()
		}
	}
}

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "executor")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/executor.json", "configuration")
	newer := flag.String("new-pin", "", "create the PIN file at this path and exit")
	flag.Parse()
	err := func() error {
		if *newer != "" {
			return createPIN(*newer)
		}
		return run(*rpath, log)
	}()
	if err != nil {
		log.Error("the executor ended", "error", err)
		os.Exit(1)
	}
}

func run(rpath string, log *slog.Logger) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	// 0.1: out of the box there are no devices; the executor starts healthy and every write without its block says not_configured
	if c.Socket == "" || c.Journal == "" {
		return errors.New("incomplete configuration: socket and journal are required")
	}
	if c.PIN == "" {
		c.PIN = filepath.Join(filepath.Dir(c.Journal), "pin.env") // written by the first start
	}
	key, err := signing.ReadKey(c.Key)
	if err != nil {
		return err
	}
	s := map[string]logging.Secret{}
	if c.Secrets != "" {
		if s, err = bootstrap.Secrets(c.Secrets); err != nil {
			return err
		}
	}
	g := executor.NewGuard(c.PIN, time.Now)
	if !g.Active() {
		log.Warn("no PIN: actions are disabled until the first start")
	}
	turn, archives := &executor.Turn{}, &sync.Mutex{} // one action or plan at a time, and one copy at a time, across all switches
	var a *executor.Actions
	var cp *executor.Copier
	network := executor.Network(c.LAN, c.VPN)
	// the switch, only when complete (IPv4, lan, readable protected list and SNMP credentials); half set up, it is said and the executor goes on without it
	noSwitch := func(por string) { log.Warn("no switch: port actions say not_configured", "reason", por) }
	switch {
	case !c.Switch.IsValid():
		noSwitch("not in the configuration")
	case !c.Switch.Is4() || c.Protected == "" || len(c.LAN) == 0:
		noSwitch("a switch needs lan and protected")
	default:
		sw, err := snmp.New(snmp.Config{Host: c.Switch.String(), Port: c.Port, User: s["SW_RW_USER"].Value(), Auth: s["SW_RW_AUTH"], Priv: s["SW_RW_PRIV"]})
		if err != nil {
			noSwitch(err.Error())
			break
		}
		defer sw.Close()
		if a, err = executor.New(executor.Config{Protected: c.Protected, Journal: c.Journal, LAN: c.LAN, VPN: c.VPN, Turn: turn}, sw, g, log, time.Now); err != nil {
			noSwitch(err.Error()) // without its protected list nothing is touched
			a = nil
			break
		}
		cp = &executor.Copier{Actions: a, E: sw, Switch: c.Switch, Listen: c.TFTP, Published: tftpPublished(os.Getenv)} // set by the same layer that publishes the port
		if c.OwnIP != nil {
			cp.Own = *c.OwnIP
		}
		network = a.Network
	}
	light := &executor.Light{Log: log}
	if c.Bambu != nil {
		if b, err := bambu.NewAccount(c.Bambu.Server, filepath.Join(filepath.Dir(c.Journal), "bambu-client"), s); err != nil {
			log.Warn("no 3D printer light: it says not_configured", "reason", err) // half set up, it does not stop the executor
		} else {
			light.Account = &b
		}
	}
	wifi := executor.ConfigWifi{Journal: executor.BlocksPath(c.Journal)}
	if c.EWC != nil {
		wifi.Config = controller.Config{Address: c.EWC.Address, Folder: filepath.Dir(c.Secrets)}
	}
	bl, err := executor.NewBlocks(wifi, g, network, log, time.Now)
	if err != nil {
		return err
	}
	l, err := signing.Listen(c.Socket)
	if err != nil {
		return err
	}
	ctx, end := bootstrap.Context()
	defer end()
	log.Info("listening", "socket", c.Socket, "version", bootstrap.Version)
	var others []executor.Other
	if cp != nil {
		cp.Turn = archives
		var closeFn func()
		others, closeFn = buildOthers(c, s, g, turn, archives, log) // the other switches, only if there is a main one
		defer closeFn()
	}
	err = bootstrap.Serve(ctx, l, signing.Require(key, time.Now, executor.Server(g, a, cp, light, bl, others...)), 90*time.Second)
	if a != nil {
		a.Wait() // an action in progress finishes before exiting
	}
	for _, x := range others {
		x.A.Wait()
	}
	bl.Wait()
	return err
}

func createPIN(destination string) error {
	read := func(what string) (string, error) {
		fmt.Fprint(os.Stderr, what)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	p1, err := read("New PIN (digits only, 6 or more): ")
	if err != nil {
		return err
	}
	if len(p1) < 6 || len(p1) > 32 {
		return errors.New("the PIN must be 6 to 32 digits")
	}
	for _, r := range p1 {
		if r < '0' || r > '9' {
			return errors.New("the PIN takes digits only")
		}
	}
	p2, err := read("Repeat it: ")
	if err != nil {
		return err
	}
	if p1 != p2 {
		return errors.New("they do not match; nothing was saved")
	}
	h, err := executor.HashPIN(p1)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "PIN_HASH=%s\n", h)
	return errors.Join(err, f.Close())
}

// tftpPublished: the layer that publishes the TFTP port says so (TFTP_PUBLISHED=yes; 0.3's TFTP_PUBLICADO=si still counts until
// 1.0, so a user's own compose override keeps working). The English name wins when both are set.
func tftpPublished(env func(string) string) bool {
	if v := env("TFTP_PUBLISHED"); v != "" {
		return v == "yes"
	}
	return env("TFTP_PUBLICADO") == "si"
}
