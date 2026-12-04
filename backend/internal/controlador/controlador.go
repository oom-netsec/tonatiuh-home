// Package controlador le habla por SSH al controlador Wi-Fi: cuatro órdenes (contrato/bloqueos.yaml), con llave y con la huella del equipo fija. Nunca guarda.
package controlador

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
)

// Por qué no se pudo.
var (
	ErrNoContesta = errors.New("el controlador no contesta")
	ErrHuella     = errors.New("la huella del controlador no es la guardada")
	ErrLlave      = errors.New("el controlador no aceptó la llave")
	ErrRechaza    = errors.New("el controlador rechazó la orden")
	ErrIlegible   = errors.New("el controlador contestó algo que no se reconoce")
)

const (
	topeConectar = 10 * time.Second
	maxSalida    = 256 << 10
)

// TopeOrden es lo que se espera la respuesta de una orden. Variable solo para las pruebas.
var TopeOrden = 12 * time.Second

// Las órdenes. Nada más sale de aquí, y lo único que cambia en ellas es una MAC y una marca.
const (
	ordenLeer        = "show wireless exclusionlist"
	ordenBloquear    = "wireless exclusionlist {mac} description {marca}"
	ordenDesbloquear = "no wireless exclusionlist {mac}"
	ordenSacar       = "wireless client mac-address {mac} deauthenticate"
)

// Sesión: para entrar a «configure» y salir.
var ordenesSesion = []string{"terminal length 0", "configure terminal", "end", "exit"}

var (
	formaMAC   = regexp.MustCompile(`^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$`)
	formaMarca = regexp.MustCompile(`^Tonatiuh-[0-9a-f]{8}$`)
	formaHost  = regexp.MustCompile(`^([A-Za-z0-9][\w.-]{0,62})(\([\w-]{1,40}\))?([>#]) ?$`)
	formaUser  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,31}$`)
	formaHue   = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
)

// Config para entrar. Lo demás está en Carpeta, como lo deja operar.sh ewc: ewc_ed25519 (600), ewc_usuario y ewc_host, un renglón cada uno.
type Config struct {
	Direccion string // IP_EWC:22
	Carpeta   string
}

// Archivos de Carpeta.
const (
	ArchivoLlave      = "ewc_ed25519"
	ArchivoUsuario    = "ewc_usuario"
	ArchivoHuella     = "ewc_host"
	ArchivoIntocables = "ewc_intocables.json"
)

// Intocables es el archivo de la lista.
func (c Config) Intocables() string { return filepath.Join(c.Carpeta, ArchivoIntocables) }

// renglon de un archivo chico: uno solo, con su salto al final o sin él.
func (c Config) renglon(n string, forma *regexp.Regexp) (string, error) {
	f, err := os.Open(filepath.Join(c.Carpeta, n))
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if t := strings.TrimSuffix(string(b), "\n"); err == nil && forma.MatchString(t) {
		return t, nil
	}
	return "", fmt.Errorf("%s no sirve", n)
}

type puesto struct {
	usuario, huella string
	llave           ssh.Signer
}

// leer lo puesto; faltan, lo que no está o no sirve. Se relee en cada conexión: cambiarlo no pide reiniciar.
func (c Config) leer() (p puesto, faltan []string) {
	a, err := netip.ParseAddrPort(c.Direccion)
	if err != nil || !a.Addr().Is4() || !(a.Addr().IsPrivate() && a.Port() == 22 || a.Addr().IsLoopback() && a.Port() != 0) { // en la propia máquina, solo un simulador
		faltan = append(faltan, "direccion")
	}
	if p.usuario, err = c.renglon(ArchivoUsuario, formaUser); err != nil {
		faltan = append(faltan, "usuario")
	}
	if p.llave, err = leerLlave(filepath.Join(c.Carpeta, ArchivoLlave)); err != nil {
		faltan = append(faltan, "llave")
	}
	if p.huella, err = c.renglon(ArchivoHuella, formaHue); err != nil {
		faltan = append(faltan, "huella")
	}
	return p, faltan
}

// Faltan dice qué no está puesto o no sirve, sin abrir ninguna conexión.
func (c Config) Faltan() []string {
	_, l := c.leer()
	return l
}

func leerLlave(ruta string) (ssh.Signer, error) {
	i, err := os.Stat(ruta)
	if err != nil {
		return nil, err
	}
	if !i.Mode().IsRegular() || i.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("la llave debe ser un archivo con permisos 600")
	}
	d, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	s, err := ssh.ParsePrivateKey(d)
	if err != nil {
		return nil, errors.New("la llave no se entiende") // el error de la biblioteca podría repetir parte
	}
	if s.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, errors.New("la llave debe ser ed25519")
	}
	return s, nil
}

// Punto escribe la MAC como la quiere el controlador; vacía si no es de un solo aparato.
func Punto(mac string) string {
	h, err := net.ParseMAC(mac)
	if err != nil || !lectura.MACValida(mac) || len(h) != 6 || h[0]&1 != 0 || bytes.Equal(h, make([]byte, 6)) {
		return ""
	}
	return fmt.Sprintf("%02x%02x.%02x%02x.%02x%02x", h[0], h[1], h[2], h[3], h[4], h[5])
}

// Sesion abierta. No la usan dos a la vez.
type Sesion struct {
	cli     *ssh.Client
	ses     *ssh.Session
	entra   io.WriteCloser
	lee     chan []byte
	fin     chan struct{}
	una     sync.Once
	nombre  string // el del equipo, del primer aviso
	Escribi bool   // ya se mandó una orden que cambia algo
}

// Abrir conecta, comprueba la huella antes de autenticarse y deja la sesión lista.
func Abrir(ctx context.Context, c Config) (*Sesion, error) {
	p, faltan := c.leer()
	if len(faltan) > 0 {
		return nil, fmt.Errorf("%w: falta %s", ErrLlave, strings.Join(faltan, ", "))
	}
	var d net.Dialer
	ctx1, fin1 := context.WithTimeout(ctx, topeConectar)
	defer fin1()
	con, err := d.DialContext(ctx1, "tcp", c.Direccion)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoContesta, err)
	}
	corta := context.AfterFunc(ctx1, func() { _ = con.Close() }) // ni un saludo a medias se queda colgado
	otra := false
	x, canales, pedidos, err := ssh.NewClientConn(con, c.Direccion, &ssh.ClientConfig{User: p.usuario, Auth: []ssh.AuthMethod{ssh.PublicKeys(p.llave)}, ClientVersion: "SSH-2.0-Tonatiuh",
		HostKeyAlgorithms: []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			if ssh.FingerprintSHA256(k) != p.huella {
				otra = true
				return ErrHuella
			}
			return nil
		}})
	if err != nil {
		_ = con.Close()
		switch {
		case otra:
			return nil, ErrHuella
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, ErrLlave
		}
		return nil, fmt.Errorf("%w: %w", ErrNoContesta, err)
	}
	if !corta() {
		_ = x.Close()
		return nil, ErrNoContesta
	}
	s := &Sesion{cli: ssh.NewClient(x, canales, pedidos), lee: make(chan []byte, 16), fin: make(chan struct{})}
	if err := s.empezar(ctx); err != nil {
		s.Cerrar()
		return nil, err
	}
	return s, nil
}

func (s *Sesion) empezar(ctx context.Context) (err error) {
	vence := time.AfterFunc(topeConectar, func() { _ = s.cli.Close() })
	defer vence.Stop()
	if s.ses, err = s.cli.NewSession(); err != nil {
		return fmt.Errorf("%w: %w", ErrNoContesta, err)
	}
	if s.entra, err = s.ses.StdinPipe(); err != nil {
		return err
	}
	sale, err := s.ses.StdoutPipe()
	if err != nil {
		return err
	}
	if err := s.ses.RequestPty("vt100", 0, 511, ssh.TerminalModes{}); err != nil {
		return fmt.Errorf("%w: %w", ErrRechaza, err)
	}
	if err := s.ses.Shell(); err != nil {
		return fmt.Errorf("%w: %w", ErrRechaza, err)
	}
	go func() {
		defer close(s.lee)
		for {
			b := make([]byte, 4096)
			n, err := sale.Read(b)
			if n > 0 {
				select {
				case s.lee <- b[:n]:
				case <-s.fin:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	_, aviso, err := s.hasta(ctx, false)
	if err != nil {
		return err
	}
	m := formaHost.FindStringSubmatch(aviso)
	if m == nil || m[2] != "" {
		return ErrIlegible
	}
	s.nombre = m[1]
	_, err = s.mandar(ctx, "terminal length 0", "")
	return err
}

// Cerrar la sesión.
func (s *Sesion) Cerrar() {
	s.una.Do(func() {
		close(s.fin)
		_ = s.cli.Close()
	})
}

// hasta el aviso del equipo: lo dicho antes y el aviso. conNombre: solo vale el suyo.
func (s *Sesion) hasta(ctx context.Context, conNombre bool) (dicho, aviso string, err error) {
	t := time.NewTimer(TopeOrden)
	defer t.Stop()
	var b []byte
	for {
		select {
		case <-ctx.Done():
			return "", "", fmt.Errorf("%w: %w", ErrNoContesta, ctx.Err())
		case <-t.C:
			return "", "", fmt.Errorf("%w: no llegó su aviso", ErrNoContesta)
		case x, ok := <-s.lee:
			if !ok {
				return "", "", fmt.Errorf("%w: se cortó", ErrNoContesta)
			}
			if b = append(b, x...); len(b) > maxSalida {
				return "", "", fmt.Errorf("%w: demasiado largo", ErrIlegible)
			}
		}
		if len(s.lee) > 0 { // falta por leer: el aviso es lo último que dice
			continue
		}
		l := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r", ""), "\x00", "")
		i := strings.LastIndexByte(l, '\n') + 1
		if m := formaHost.FindStringSubmatch(l[i:]); m != nil && (!conNombre || m[1] == s.nombre) {
			return l[:i], l[i:], nil
		}
	}
}

// mandar una orden y esperar su aviso, en el modo que se espera ("" o "(config)"). Devuelve lo dicho, sin el eco.
func (s *Sesion) mandar(ctx context.Context, orden, modo string) (string, error) {
	if strings.ContainsFunc(orden, func(r rune) bool { return r < 32 || r > 126 }) {
		return "", fmt.Errorf("orden inválida")
	}
	if _, err := io.WriteString(s.entra, orden+"\n"); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoContesta, err)
	}
	d, aviso, err := s.hasta(ctx, true)
	if err != nil {
		return "", err
	}
	eco, resto, _ := strings.Cut(d, "\n")
	if strings.TrimSpace(eco) != orden {
		return "", fmt.Errorf("%w: no repitió la orden", ErrIlegible)
	}
	for l := range strings.Lines(resto) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "%") || strings.HasPrefix(l, "Command authorization failed") {
			return "", fmt.Errorf("%w: %s", ErrRechaza, l)
		}
	}
	if m := formaHost.FindStringSubmatch(aviso); m == nil || m[2] != modo {
		return "", fmt.Errorf("%w: quedó en otro modo", ErrRechaza)
	}
	return resto, nil
}

// configurar manda una sola orden de configuración y sale, la acepte o no.
func (s *Sesion) configurar(ctx context.Context, orden string) error {
	if _, err := s.mandar(ctx, "configure terminal", "(config)"); err != nil {
		return err // lo que sigue solo se manda si de verdad entró
	}
	s.Escribi = true
	_, err := s.mandar(ctx, orden, "(config)")
	_, sale := s.mandar(ctx, "end", "")
	return errors.Join(err, sale)
}

func poner(orden, mac, marca string) (string, error) {
	p := Punto(mac)
	if !formaMAC.MatchString(p) || strings.Contains(orden, "{marca}") && !formaMarca.MatchString(marca) {
		return "", errors.New("MAC o marca inválida: no se manda nada")
	}
	return strings.NewReplacer("{mac}", p, "{marca}", marca).Replace(orden), nil
}

// Bloquear una MAC, con su marca.
func (s *Sesion) Bloquear(ctx context.Context, mac, marca string) error {
	o, err := poner(ordenBloquear, mac, marca)
	if err != nil {
		return err
	}
	return s.configurar(ctx, o)
}

// Desbloquear una MAC.
func (s *Sesion) Desbloquear(ctx context.Context, mac string) error {
	o, err := poner(ordenDesbloquear, mac, "")
	if err != nil {
		return err
	}
	return s.configurar(ctx, o)
}

// Sacar pide que se desconecte de donde está. Que salga no se comprueba.
func (s *Sesion) Sacar(ctx context.Context, mac string) error {
	o, err := poner(ordenSacar, mac, "")
	if err != nil {
		return err
	}
	_, err = s.mandar(ctx, o, "")
	return err
}

// Leer la lista.
func (s *Sesion) Leer(ctx context.Context) ([]ordenes.Excluido, error) {
	d, err := s.mandar(ctx, ordenLeer, "")
	if err != nil {
		return nil, err
	}
	return lista(d)
}

var (
	filaMAC    = regexp.MustCompile(`^([0-9a-fA-F]{4}\.[0-9a-fA-F]{4}\.[0-9a-fA-F]{4})(\s.*)?$`)
	encabezado = regexp.MustCompile(`^MAC Address\s+Description\s+Exclusion Reason\s+Time Remaining$`)
	ninguna    = regexp.MustCompile(`(?i)^(there are )?no excluded clients\.?$`)
	enMarca    = regexp.MustCompile(`(^|\s)(Tonatiuh-[0-9a-f]{8})(\s|$)`)
	resta      = regexp.MustCompile(`(^|\s)(\d+|\d+:\d+(:\d+)?)( ?s(ec(onds)?)?)?$`)
)

// lista entiende lo que dice «show wireless exclusionlist». shortcut: su formato no se ha visto en el equipo del dueño; sin su encabezado, o con un renglón
// que no se entiende, todo es «ilegible» y no se afirma nada. Ajustarlo con la salida real.
func lista(d string) ([]ordenes.Excluido, error) {
	r, hay, vistas := []ordenes.Excluido{}, false, map[string]bool{}
	col := -1
	for l := range strings.Lines(d) {
		cruda := strings.TrimRight(l, " \t\r\n")
		t := strings.TrimSpace(cruda)
		m := filaMAC.FindStringSubmatch(t)
		switch {
		case t == "" || strings.Trim(t, "-") == "" || t == "Excluded Clients":
		case encabezado.MatchString(t):
			hay, col = true, strings.Index(cruda, "Time Remaining")
		case ninguna.MatchString(t):
			hay = true
		case m != nil && col >= 0:
			p := strings.ToLower(strings.ReplaceAll(m[1], ".", ""))
			mac := fmt.Sprintf("%s:%s:%s:%s:%s:%s", p[0:2], p[2:4], p[4:6], p[6:8], p[8:10], p[10:12])
			if vistas[mac] {
				return nil, fmt.Errorf("%w: repetida", ErrIlegible)
			}
			vistas[mac] = true
			x := ordenes.Excluido{MAC: mac, Tipo: ordenes.WifiNoSeSabe}
			ultima := ""
			if len(cruda) > col {
				ultima = strings.TrimSpace(cruda[col:])
			}
			if k := enMarca.FindStringSubmatch(m[2]); k != nil {
				x.Marca, x.Tipo = k[2], ordenes.WifiAMano
			} else if ultima == "N/A" || ultima == "-" {
				x.Tipo = ordenes.WifiAMano
				x.Marca, _, _ = strings.Cut(strings.TrimSpace(m[2]), "  ")
			} else if resta.MatchString(ultima) {
				x.Tipo = ordenes.WifiDelControlador
			}
			r = append(r, x)
		default:
			return nil, fmt.Errorf("%w: renglón desconocido", ErrIlegible)
		}
	}
	if !hay {
		return nil, ErrIlegible
	}
	return r, nil
}
