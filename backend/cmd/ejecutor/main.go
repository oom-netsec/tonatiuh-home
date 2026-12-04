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

	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/controlador"
	"tonatiuh/backend/internal/ejecutor"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/registro"
	"tonatiuh/backend/internal/snmp"
)

type config struct {
	Socket     string         `json:"socket"`
	Llave      string         `json:"llave"`    // archivo con la llave compartida con el núcleo
	Secretos   string         `json:"secretos"` // SW_RW_USUARIO, SW_RW_AUTH, SW_RW_PRIV
	PIN        string         `json:"pin"`
	Protegidos string         `json:"protegidos"`
	Diario     string         `json:"diario"`
	Switch     netip.Addr     `json:"switch"`
	Puerto     uint16         `json:"puerto,omitempty"` // 0 = 161; otro solo para ensayar con un equipo simulado
	TFTP       netip.AddrPort `json:"tftp"`
	IPPropia   *netip.Addr    `json:"ipPropia,omitempty"`
	LAN        []netip.Prefix `json:"lan"`
	VPN        []netip.Prefix `json:"vpn"`
	Bambu      *struct {
		Servidor string `json:"servidor"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIE, BAMBU_TOKEN
	EWC *struct {
		Direccion string `json:"direccion"` // IP_EWC:22; lo demás, junto a los secretos (ewc_*)
	} `json:"ewc"` // falta = no se bloquea a nadie
	Switches []otroSwitch `json:"switches"` // los demás a los que se escribe (1.12); SW_<CLAVE>_RW_USUARIO, _AUTH, _PRIV
}

type otroSwitch struct {
	Clave      string     `json:"clave"`
	Switch     netip.Addr `json:"switch"`
	Puerto     uint16     `json:"puerto,omitempty"`
	Protegidos string     `json:"protegidos"`
}

// armarOtros: los demás switches a los que se escribe. Uno mal puesto o sin sus secretos queda solo de lectura (se dice en el log) y no
// detiene al ejecutor; uno sin su lista de protegidos se arma, pero no se le escribe nada hasta que la tenga.
func armarOtros(c config, s map[string]registro.Secreto, g *ejecutor.Guardia, turno *ejecutor.Turno, copias *sync.Mutex, log *slog.Logger) ([]ejecutor.Otro, func()) {
	var r []ejecutor.Otro
	var cerrar []func()
	vistas, ips := map[string]bool{}, map[netip.Addr]bool{c.Switch: true}
	for i, x := range c.Switches {
		mal := func(por string) { log.Error("switch sin escritura", "clave", x.Clave, "motivo", por) }
		switch {
		case i >= 8:
			mal("a lo más 8")
			continue
		case !lectura.ClaveOtroSwitch(x.Clave) || vistas[x.Clave]:
			mal("clave repetida o que no vale")
			continue
		case !x.Switch.Is4() || x.Protegidos == "":
			mal("faltan switch o protegidos")
			continue
		case ips[x.Switch]:
			mal("su IP es la de otro switch")
			continue
		}
		vistas[x.Clave], ips[x.Switch] = true, true
		p := "SW_" + strings.ToUpper(strings.ReplaceAll(x.Clave, "-", "_")) + "_RW_"
		sw, err := snmp.Nuevo(snmp.Config{Host: x.Switch.String(), Puerto: x.Puerto, Usuario: s[p+"USUARIO"].Valor(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
		if err != nil {
			mal(err.Error())
			continue
		}
		cerrar = append(cerrar, sw.Cerrar)
		a, err := ejecutor.Nuevas(ejecutor.Config{Clave: x.Clave, Turno: turno, Protegidos: x.Protegidos, Diario: filepath.Join(filepath.Dir(c.Diario), "acciones-"+x.Clave+".jsonl"),
			LAN: c.LAN, VPN: c.VPN}, sw, g, log, time.Now)
		if err != nil {
			mal(err.Error())
			continue
		}
		cp := &ejecutor.Copiador{Acciones: a, E: sw, Switch: x.Switch, Escucha: c.TFTP, Publicado: os.Getenv("TFTP_PUBLICADO") == "si", Turno: copias}
		if c.IPPropia != nil {
			cp.Propia = *c.IPPropia
		}
		r = append(r, ejecutor.Otro{Clave: x.Clave, A: a, C: cp})
	}
	return r, func() {
		for _, f := range cerrar {
			f()
		}
	}
}

func main() {
	log := registro.Nuevo(os.Stderr, slog.LevelInfo, "ejecutor")
	slog.SetDefault(log)
	ruta := flag.String("config", "/etc/tonatiuh/ejecutor.json", "configuración")
	nuevo := flag.String("nuevo-pin", "", "crear el archivo del PIN en esta ruta y salir")
	flag.Parse()
	err := func() error {
		if *nuevo != "" {
			return crearPIN(*nuevo)
		}
		return correr(*ruta, log)
	}()
	if err != nil {
		log.Error("el ejecutor terminó", "error", err)
		os.Exit(1)
	}
}

func correr(ruta string, log *slog.Logger) error {
	var c config
	if err := arranque.LeerConfig(ruta, &c); err != nil {
		return err
	}
	// 0.1: de fábrica no hay aparatos; el ejecutor arranca sano y cada escritura sin su bloque dice no_configurado
	if c.Socket == "" || c.Diario == "" {
		return errors.New("configuración incompleta: socket y diario son obligatorios")
	}
	if c.PIN == "" {
		c.PIN = filepath.Join(filepath.Dir(c.Diario), "pin.env") // lo escribe el primer arranque
	}
	llave, err := firma.LeerLlave(c.Llave)
	if err != nil {
		return err
	}
	s := map[string]registro.Secreto{}
	if c.Secretos != "" {
		if s, err = arranque.Secretos(c.Secretos); err != nil {
			return err
		}
	}
	g := ejecutor.NuevaGuardia(c.PIN, time.Now)
	if !g.Activa() {
		log.Warn("sin PIN: las acciones están desactivadas hasta el primer arranque")
	}
	turno, copias := &ejecutor.Turno{}, &sync.Mutex{} // una acción o un plan a la vez, y una copia a la vez, en todos los switches
	var a *ejecutor.Acciones
	var cp *ejecutor.Copiador
	red := ejecutor.Red(c.LAN, c.VPN)
	// el switch, solo completo (IPv4, lan, protegidos legibles y credenciales SNMP); a medias se dice y se sigue sin él
	sinSwitch := func(por string) { log.Warn("sin switch: las acciones de puerto dicen no_configurado", "motivo", por) }
	switch {
	case !c.Switch.IsValid():
		sinSwitch("no está en la configuración")
	case !c.Switch.Is4() || c.Protegidos == "" || len(c.LAN) == 0:
		sinSwitch("con switch hacen falta lan y protegidos")
	default:
		sw, err := snmp.Nuevo(snmp.Config{Host: c.Switch.String(), Puerto: c.Puerto, Usuario: s["SW_RW_USUARIO"].Valor(), Auth: s["SW_RW_AUTH"], Priv: s["SW_RW_PRIV"]})
		if err != nil {
			sinSwitch(err.Error())
			break
		}
		defer sw.Cerrar()
		if a, err = ejecutor.Nuevas(ejecutor.Config{Protegidos: c.Protegidos, Diario: c.Diario, LAN: c.LAN, VPN: c.VPN, Turno: turno}, sw, g, log, time.Now); err != nil {
			sinSwitch(err.Error()) // sin su lista de protegidos no se toca nada
			a = nil
			break
		}
		cp = &ejecutor.Copiador{Acciones: a, E: sw, Switch: c.Switch, Escucha: c.TFTP, Publicado: os.Getenv("TFTP_PUBLICADO") == "si"} // lo pone la misma capa que publica el puerto
		if c.IPPropia != nil {
			cp.Propia = *c.IPPropia
		}
		red = a.Red
	}
	luz := &ejecutor.Luz{Log: log}
	if c.Bambu != nil {
		if b, err := bambu.NuevaCuenta(c.Bambu.Servidor, filepath.Join(filepath.Dir(c.Diario), "bambu-cliente"), s); err != nil {
			log.Warn("sin la luz de la impresora 3D: dice no_configurado", "motivo", err) // a medias no detiene al ejecutor
		} else {
			luz.Cuenta = &b
		}
	}
	wifi := ejecutor.ConfigWifi{Diario: ejecutor.RutaBloqueos(c.Diario)}
	if c.EWC != nil {
		wifi.Config = controlador.Config{Direccion: c.EWC.Direccion, Carpeta: filepath.Dir(c.Secretos)}
	}
	bl, err := ejecutor.NuevosBloqueos(wifi, g, red, log, time.Now)
	if err != nil {
		return err
	}
	l, err := firma.Escuchar(c.Socket)
	if err != nil {
		return err
	}
	ctx, fin := arranque.Contexto()
	defer fin()
	log.Info("escuchando", "socket", c.Socket, "version", arranque.Version)
	var otros []ejecutor.Otro
	if cp != nil {
		cp.Turno = copias
		var cerrar func()
		otros, cerrar = armarOtros(c, s, g, turno, copias, log) // los demás switches, solo si hay principal
		defer cerrar()
	}
	err = arranque.Servir(ctx, l, firma.Exigir(llave, time.Now, ejecutor.Servidor(g, a, cp, luz, bl, otros...)), 90*time.Second)
	if a != nil {
		a.Esperar() // una acción en curso termina antes de salir
	}
	for _, x := range otros {
		x.A.Esperar()
	}
	bl.Esperar()
	return err
}

func crearPIN(destino string) error {
	leer := func(que string) (string, error) {
		fmt.Fprint(os.Stderr, que)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	p1, err := leer("PIN nuevo (solo dígitos, 6 o más): ")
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
	p2, err := leer("Repítelo: ")
	if err != nil {
		return err
	}
	if p1 != p2 {
		return errors.New("no coinciden; no se guardó nada")
	}
	h, err := ejecutor.HashearPIN(p1)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(destino, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "PIN_HASH=%s\n", h)
	return errors.Join(err, f.Close())
}
