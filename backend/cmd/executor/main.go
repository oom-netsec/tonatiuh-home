// ejecutor: lo único con credenciales de escritura. Escucha solo en un socket Unix y solo al núcleo.
//
//	ejecutor -config /etc/tonatiuh/ejecutor.json     atiende
//	ejecutor -nuevo-pin /ruta/pin.env                pide el PIN dos veces y guarda su hash (600)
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
	Key       string         `json:"llave"`    // archivo con la llave compartida con el núcleo
	Secrets   string         `json:"secretos"` // SW_RW_USUARIO, SW_RW_AUTH, SW_RW_PRIV
	PIN       string         `json:"pin"`
	Protected string         `json:"protegidos"`
	Journal   string         `json:"diario"`
	Switch    netip.Addr     `json:"switch"`
	Port      uint16         `json:"puerto,omitempty"` // 0 = 161; otro solo para ensayar con un equipo simulado
	TFTP      netip.AddrPort `json:"tftp"`
	OwnIP     *netip.Addr    `json:"ipPropia,omitempty"`
	LAN       []netip.Prefix `json:"lan"`
	VPN       []netip.Prefix `json:"vpn"`
	Bambu     *struct {
		Server string `json:"servidor"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN
	EWC *struct {
		Address string `json:"direccion"` // IP_EWC:22; lo demás, junto a los secretos (ewc_*)
	} `json:"ewc"` // falta = no se bloquea a nadie
	Switches []otherSwitch `json:"switches"` // los demás a los que se escribe; SW_<CLAVE>_RW_USUARIO, _AUTH, _PRIV
}

type otherSwitch struct {
	Key       string     `json:"clave"`
	Switch    netip.Addr `json:"switch"`
	Port      uint16     `json:"puerto,omitempty"`
	Protected string     `json:"protegidos"`
}

// armarOtros: los demás switches a los que se escribe. Uno mal puesto o sin sus secretos queda solo de lectura (se dice en el log) y no
// detiene al ejecutor; uno sin su lista de protegidos se arma, pero no se le escribe nada hasta que la tenga.
func buildOthers(c config, s map[string]logging.Secret, g *executor.Guard, turn *executor.Turn, archives *sync.Mutex, log *slog.Logger) ([]executor.Other, func()) {
	var r []executor.Other
	var closeFn []func()
	views, ips := map[string]bool{}, map[netip.Addr]bool{c.Switch: true}
	for i, x := range c.Switches {
		bad := func(por string) { log.Error("switch sin escritura", "clave", x.Key, "motivo", por) }
		switch {
		case i >= 8:
			bad("a lo más 8")
			continue
		case !reading.OtherSwitchKey(x.Key) || views[x.Key]:
			bad("clave repetida o que no vale")
			continue
		case !x.Switch.Is4() || x.Protected == "":
			bad("faltan switch o protegidos")
			continue
		case ips[x.Switch]:
			bad("su IP es la de otro switch")
			continue
		}
		views[x.Key], ips[x.Switch] = true, true
		p := "SW_" + strings.ToUpper(strings.ReplaceAll(x.Key, "-", "_")) + "_RW_"
		sw, err := snmp.New(snmp.Config{Host: x.Switch.String(), Port: x.Port, User: s[p+"USUARIO"].Value(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
		if err != nil {
			bad(err.Error())
			continue
		}
		closeFn = append(closeFn, sw.Close)
		a, err := executor.New(executor.Config{Key: x.Key, Turn: turn, Protected: x.Protected, Journal: filepath.Join(filepath.Dir(c.Journal), "acciones-"+x.Key+".jsonl"),
			LAN: c.LAN, VPN: c.VPN}, sw, g, log, time.Now)
		if err != nil {
			bad(err.Error())
			continue
		}
		cp := &executor.Copier{Actions: a, E: sw, Switch: x.Switch, Listen: c.TFTP, Published: os.Getenv("TFTP_PUBLICADO") == "si", Turn: archives}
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
	log := logging.New(os.Stderr, slog.LevelInfo, "ejecutor")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/ejecutor.json", "configuración")
	newer := flag.String("nuevo-pin", "", "crear el archivo del PIN en esta ruta y salir")
	flag.Parse()
	err := func() error {
		if *newer != "" {
			return createPIN(*newer)
		}
		return run(*rpath, log)
	}()
	if err != nil {
		log.Error("el ejecutor terminó", "error", err)
		os.Exit(1)
	}
}

func run(rpath string, log *slog.Logger) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	// 0.1: de fábrica no hay aparatos; el ejecutor arranca sano y cada escritura sin su bloque dice no_configurado
	if c.Socket == "" || c.Journal == "" {
		return errors.New("configuración incompleta: socket y diario son obligatorios")
	}
	if c.PIN == "" {
		c.PIN = filepath.Join(filepath.Dir(c.Journal), "pin.env") // lo escribe el primer arranque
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
		log.Warn("sin PIN: las acciones están desactivadas hasta el primer arranque")
	}
	turn, archives := &executor.Turn{}, &sync.Mutex{} // una acción o un plan a la vez, y una copia a la vez, en todos los switches
	var a *executor.Actions
	var cp *executor.Copier
	network := executor.Network(c.LAN, c.VPN)
	// el switch, solo completo (IPv4, lan, protegidos legibles y credenciales SNMP); a medias se dice y se sigue sin él
	noSwitch := func(por string) { log.Warn("sin switch: las acciones de puerto dicen no_configurado", "motivo", por) }
	switch {
	case !c.Switch.IsValid():
		noSwitch("no está en la configuración")
	case !c.Switch.Is4() || c.Protected == "" || len(c.LAN) == 0:
		noSwitch("con switch hacen falta lan y protegidos")
	default:
		sw, err := snmp.New(snmp.Config{Host: c.Switch.String(), Port: c.Port, User: s["SW_RW_USUARIO"].Value(), Auth: s["SW_RW_AUTH"], Priv: s["SW_RW_PRIV"]})
		if err != nil {
			noSwitch(err.Error())
			break
		}
		defer sw.Close()
		if a, err = executor.New(executor.Config{Protected: c.Protected, Journal: c.Journal, LAN: c.LAN, VPN: c.VPN, Turn: turn}, sw, g, log, time.Now); err != nil {
			noSwitch(err.Error()) // sin su lista de protegidos no se toca nada
			a = nil
			break
		}
		cp = &executor.Copier{Actions: a, E: sw, Switch: c.Switch, Listen: c.TFTP, Published: os.Getenv("TFTP_PUBLICADO") == "si"} // lo pone la misma capa que publica el puerto
		if c.OwnIP != nil {
			cp.Own = *c.OwnIP
		}
		network = a.Network
	}
	light := &executor.Light{Log: log}
	if c.Bambu != nil {
		if b, err := bambu.NewAccount(c.Bambu.Server, filepath.Join(filepath.Dir(c.Journal), "bambu-cliente"), s); err != nil {
			log.Warn("sin la luz de la impresora 3D: dice no_configurado", "motivo", err) // a medias no detiene al ejecutor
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
	log.Info("escuchando", "socket", c.Socket, "version", bootstrap.Version)
	var others []executor.Other
	if cp != nil {
		cp.Turn = archives
		var closeFn func()
		others, closeFn = buildOthers(c, s, g, turn, archives, log) // los demás switches, solo si hay principal
		defer closeFn()
	}
	err = bootstrap.Serve(ctx, l, signing.Require(key, time.Now, executor.Server(g, a, cp, light, bl, others...)), 90*time.Second)
	if a != nil {
		a.Wait() // una acción en curso termina antes de salir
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
	p1, err := read("PIN nuevo (solo dígitos, 6 o más): ")
	if err != nil {
		return err
	}
	if len(p1) < 6 || len(p1) > 32 {
		return errors.New("el PIN debe ser de 6 a 32 dígitos")
	}
	for _, r := range p1 {
		if r < '0' || r > '9' {
			return errors.New("el PIN lleva solo números")
		}
	}
	p2, err := read("Repítelo: ")
	if err != nil {
		return err
	}
	if p1 != p2 {
		return errors.New("no coinciden; no se guardó nada")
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
