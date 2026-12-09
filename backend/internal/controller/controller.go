// Package controlador le habla por SSH al controlador Wi-Fi: cuatro órdenes (contrato/bloqueos.yaml), con llave y con la huella del equipo fija. Nunca guarda.
package controller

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

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
)

// Por qué no se pudo.
var (
	ErrNotAnswers  = errors.New("el controlador no contesta")
	ErrFingerprint = errors.New("la huella del controlador no es la guardada")
	ErrKey         = errors.New("el controlador no aceptó la llave")
	ErrRejects     = errors.New("el controlador rechazó la orden")
	ErrUnreadable  = errors.New("el controlador contestó algo que no se reconoce")
)

const (
	connectLimit = 10 * time.Second
	maxOut       = 256 << 10
)

// TopeOrden es lo que se espera la respuesta de una orden. Variable solo para las pruebas.
var OrderLimit = 12 * time.Second

// Las órdenes. Nada más sale de aquí, y lo único que cambia en ellas es una MAC y una marca.
const (
	readOrder    = "show wireless exclusionlist"
	blockOrder   = "wireless exclusionlist {mac} description {marca}"
	unblockOrder = "no wireless exclusionlist {mac}"
	ejectOrder   = "wireless client mac-address {mac} deauthenticate"
)

// Sesión: para entrar a «configure» y salir.
var sessionOrders = []string{"terminal length 0", "configure terminal", "end", "exit"}

var (
	macShape   = regexp.MustCompile(`^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$`)
	brandShape = regexp.MustCompile(`^Tonatiuh-[0-9a-f]{8}$`)
	hostShape  = regexp.MustCompile(`^([A-Za-z0-9][\w.-]{0,62})(\([\w-]{1,40}\))?([>#]) ?$`)
	userShape  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,31}$`)
	hueShape   = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
)

// Config para entrar. Lo demás está en Carpeta, como lo deja operar.sh ewc: ewc_ed25519 (600), ewc_usuario y ewc_host, un renglón cada uno.
type Config struct {
	Address string // IP_EWC:22
	Folder  string
}

// Archivos de Carpeta.
const (
	KeyFile          = "ewc_ed25519"
	UserFile         = "ewc_usuario"
	FingerprintFile  = "ewc_host"
	UntouchablesFile = "ewc_intocables.json"
)

// Intocables es el archivo de la lista.
func (c Config) Untouchables() string { return filepath.Join(c.Folder, UntouchablesFile) }

// renglon de un archivo chico: uno solo, con su salto al final o sin él.
func (c Config) line(n string, shape *regexp.Regexp) (string, error) {
	f, err := os.Open(filepath.Join(c.Folder, n))
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if t := strings.TrimSuffix(string(b), "\n"); err == nil && shape.MatchString(t) {
		return t, nil
	}
	return "", fmt.Errorf("%s no sirve", n)
}

type assigned struct {
	user, fingerprint string
	key               ssh.Signer
}

// leer lo puesto; faltan, lo que no está o no sirve. Se relee en cada conexión: cambiarlo no pide reiniciar.
func (c Config) read() (p assigned, lacking []string) {
	a, err := netip.ParseAddrPort(c.Address)
	if err != nil || !a.Addr().Is4() || !(a.Addr().IsPrivate() && a.Port() == 22 || a.Addr().IsLoopback() && a.Port() != 0) { // en la propia máquina, solo un simulador
		lacking = append(lacking, "direccion")
	}
	if p.user, err = c.line(UserFile, userShape); err != nil {
		lacking = append(lacking, "usuario")
	}
	if p.key, err = readKey(filepath.Join(c.Folder, KeyFile)); err != nil {
		lacking = append(lacking, "llave")
	}
	if p.fingerprint, err = c.line(FingerprintFile, hueShape); err != nil {
		lacking = append(lacking, "huella")
	}
	return p, lacking
}

// Faltan dice qué no está puesto o no sirve, sin abrir ninguna conexión.
func (c Config) Missing() []string {
	_, l := c.read()
	return l
}

func readKey(rpath string) (ssh.Signer, error) {
	i, err := os.Stat(rpath)
	if err != nil {
		return nil, err
	}
	if !i.Mode().IsRegular() || i.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("la llave debe ser un archivo con permisos 600")
	}
	d, err := os.ReadFile(rpath)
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
func Point(mac string) string {
	h, err := net.ParseMAC(mac)
	if err != nil || !reading.ValidMAC(mac) || len(h) != 6 || h[0]&1 != 0 || bytes.Equal(h, make([]byte, 6)) {
		return ""
	}
	return fmt.Sprintf("%02x%02x.%02x%02x.%02x%02x", h[0], h[1], h[2], h[3], h[4], h[5])
}

// Sesion abierta. No la usan dos a la vez.
type Session struct {
	cli    *ssh.Client
	ses    *ssh.Session
	enters io.WriteCloser
	reads  chan []byte
	end    chan struct{}
	one    sync.Once
	name   string // el del equipo, del primer aviso
	Wrote  bool   // ya se mandó una orden que cambia algo
}

// Abrir conecta, comprueba la huella antes de autenticarse y deja la sesión lista.
func Open(ctx context.Context, c Config) (*Session, error) {
	p, lacking := c.read()
	if len(lacking) > 0 {
		return nil, fmt.Errorf("%w: falta %s", ErrKey, strings.Join(lacking, ", "))
	}
	var d net.Dialer
	ctx1, end1 := context.WithTimeout(ctx, connectLimit)
	defer end1()
	with, err := d.DialContext(ctx1, "tcp", c.Address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotAnswers, err)
	}
	cuts := context.AfterFunc(ctx1, func() { _ = with.Close() }) // ni un saludo a medias se queda colgado
	other := false
	x, channels, requests, err := ssh.NewClientConn(with, c.Address, &ssh.ClientConfig{User: p.user, Auth: []ssh.AuthMethod{ssh.PublicKeys(p.key)}, ClientVersion: "SSH-2.0-Tonatiuh",
		HostKeyAlgorithms: []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			if ssh.FingerprintSHA256(k) != p.fingerprint {
				other = true
				return ErrFingerprint
			}
			return nil
		}})
	if err != nil {
		_ = with.Close()
		switch {
		case other:
			return nil, ErrFingerprint
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, ErrKey
		}
		return nil, fmt.Errorf("%w: %w", ErrNotAnswers, err)
	}
	if !cuts() {
		_ = x.Close()
		return nil, ErrNotAnswers
	}
	s := &Session{cli: ssh.NewClient(x, channels, requests), reads: make(chan []byte, 16), end: make(chan struct{})}
	if err := s.start(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Session) start(ctx context.Context) (err error) {
	expires := time.AfterFunc(connectLimit, func() { _ = s.cli.Close() })
	defer expires.Stop()
	if s.ses, err = s.cli.NewSession(); err != nil {
		return fmt.Errorf("%w: %w", ErrNotAnswers, err)
	}
	if s.enters, err = s.ses.StdinPipe(); err != nil {
		return err
	}
	exits, err := s.ses.StdoutPipe()
	if err != nil {
		return err
	}
	if err := s.ses.RequestPty("vt100", 0, 511, ssh.TerminalModes{}); err != nil {
		return fmt.Errorf("%w: %w", ErrRejects, err)
	}
	if err := s.ses.Shell(); err != nil {
		return fmt.Errorf("%w: %w", ErrRejects, err)
	}
	go func() {
		defer close(s.reads)
		for {
			b := make([]byte, 4096)
			n, err := exits.Read(b)
			if n > 0 {
				select {
				case s.reads <- b[:n]:
				case <-s.end:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	_, warning, err := s.until(ctx, false)
	if err != nil {
		return err
	}
	m := hostShape.FindStringSubmatch(warning)
	if m == nil || m[2] != "" {
		return ErrUnreadable
	}
	s.name = m[1]
	_, err = s.send(ctx, "terminal length 0", "")
	return err
}

// Cerrar la sesión.
func (s *Session) Close() {
	s.one.Do(func() {
		close(s.end)
		_ = s.cli.Close()
	})
}

// hasta el aviso del equipo: lo dicho antes y el aviso. conNombre: solo vale el suyo.
func (s *Session) until(ctx context.Context, withName bool) (said, warning string, err error) {
	t := time.NewTimer(OrderLimit)
	defer t.Stop()
	var b []byte
	for {
		select {
		case <-ctx.Done():
			return "", "", fmt.Errorf("%w: %w", ErrNotAnswers, ctx.Err())
		case <-t.C:
			return "", "", fmt.Errorf("%w: no llegó su aviso", ErrNotAnswers)
		case x, ok := <-s.reads:
			if !ok {
				return "", "", fmt.Errorf("%w: se cortó", ErrNotAnswers)
			}
			if b = append(b, x...); len(b) > maxOut {
				return "", "", fmt.Errorf("%w: demasiado largo", ErrUnreadable)
			}
		}
		if len(s.reads) > 0 { // falta por leer: el aviso es lo último que dice
			continue
		}
		l := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r", ""), "\x00", "")
		i := strings.LastIndexByte(l, '\n') + 1
		if m := hostShape.FindStringSubmatch(l[i:]); m != nil && (!withName || m[1] == s.name) {
			return l[:i], l[i:], nil
		}
	}
}

// mandar una orden y esperar su aviso, en el modo que se espera ("" o "(config)"). Devuelve lo dicho, sin el eco.
func (s *Session) send(ctx context.Context, order, mode string) (string, error) {
	if strings.ContainsFunc(order, func(r rune) bool { return r < 32 || r > 126 }) {
		return "", fmt.Errorf("orden inválida")
	}
	if _, err := io.WriteString(s.enters, order+"\n"); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotAnswers, err)
	}
	d, warning, err := s.until(ctx, true)
	if err != nil {
		return "", err
	}
	eco, rest, _ := strings.Cut(d, "\n")
	if strings.TrimSpace(eco) != order {
		return "", fmt.Errorf("%w: no repitió la orden", ErrUnreadable)
	}
	for l := range strings.Lines(rest) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "%") || strings.HasPrefix(l, "Command authorization failed") {
			return "", fmt.Errorf("%w: %s", ErrRejects, l)
		}
	}
	if m := hostShape.FindStringSubmatch(warning); m == nil || m[2] != mode {
		return "", fmt.Errorf("%w: quedó en otro modo", ErrRejects)
	}
	return rest, nil
}

// configurar manda una sola orden de configuración y sale, la acepte o no.
func (s *Session) configure(ctx context.Context, order string) error {
	if _, err := s.send(ctx, "configure terminal", "(config)"); err != nil {
		return err // lo que sigue solo se manda si de verdad entró
	}
	s.Wrote = true
	_, err := s.send(ctx, order, "(config)")
	_, exits := s.send(ctx, "end", "")
	return errors.Join(err, exits)
}

func set(order, mac, brand string) (string, error) {
	p := Point(mac)
	if !macShape.MatchString(p) || strings.Contains(order, "{marca}") && !brandShape.MatchString(brand) {
		return "", errors.New("MAC o marca inválida: no se manda nada")
	}
	return strings.NewReplacer("{mac}", p, "{marca}", brand).Replace(order), nil
}

// Bloquear una MAC, con su marca.
func (s *Session) BlockClient(ctx context.Context, mac, brand string) error {
	or, err := set(blockOrder, mac, brand)
	if err != nil {
		return err
	}
	return s.configure(ctx, or)
}

// Desbloquear una MAC.
func (s *Session) Unblock(ctx context.Context, mac string) error {
	or, err := set(unblockOrder, mac, "")
	if err != nil {
		return err
	}
	return s.configure(ctx, or)
}

// Sacar pide que se desconecte de donde está. Que salga no se comprueba.
func (s *Session) Eject(ctx context.Context, mac string) error {
	or, err := set(ejectOrder, mac, "")
	if err != nil {
		return err
	}
	_, err = s.send(ctx, or, "")
	return err
}

// Leer la lista.
func (s *Session) Read(ctx context.Context) ([]orders.Excluded, error) {
	d, err := s.send(ctx, readOrder, "")
	if err != nil {
		return nil, err
	}
	return list(d)
}

var (
	macRow    = regexp.MustCompile(`^([0-9a-fA-F]{4}\.[0-9a-fA-F]{4}\.[0-9a-fA-F]{4})(\s.*)?$`)
	header    = regexp.MustCompile(`^MAC Address\s+Description\s+Exclusion Reason\s+Time Remaining$`)
	none      = regexp.MustCompile(`(?i)^(there are )?no excluded clients\.?$`)
	inBrand   = regexp.MustCompile(`(^|\s)(Tonatiuh-[0-9a-f]{8})(\s|$)`)
	subtracts = regexp.MustCompile(`(^|\s)(\d+|\d+:\d+(:\d+)?)( ?s(ec(onds)?)?)?$`)
)

// lista entiende lo que dice «show wireless exclusionlist». shortcut: su formato no se ha visto en el equipo del dueño; sin su encabezado, o con un renglón
// que no se entiende, todo es «ilegible» y no se afirma nada. Ajustarlo con la salida real.
func list(d string) ([]orders.Excluded, error) {
	r, there, views := []orders.Excluded{}, false, map[string]bool{}
	col := -1
	for l := range strings.Lines(d) {
		raw := strings.TrimRight(l, " \t\r\n")
		t := strings.TrimSpace(raw)
		m := macRow.FindStringSubmatch(t)
		switch {
		case t == "" || strings.Trim(t, "-") == "" || t == "Excluded Clients":
		case header.MatchString(t):
			there, col = true, strings.Index(raw, "Time Remaining")
		case none.MatchString(t):
			there = true
		case m != nil && col >= 0:
			p := strings.ToLower(strings.ReplaceAll(m[1], ".", ""))
			mac := fmt.Sprintf("%s:%s:%s:%s:%s:%s", p[0:2], p[2:4], p[4:6], p[6:8], p[8:10], p[10:12])
			if views[mac] {
				return nil, fmt.Errorf("%w: repetida", ErrUnreadable)
			}
			views[mac] = true
			x := orders.Excluded{MAC: mac, Type: orders.NotKnowsWifi}
			last := ""
			if len(raw) > col {
				last = strings.TrimSpace(raw[col:])
			}
			if k := inBrand.FindStringSubmatch(m[2]); k != nil {
				x.Brand, x.Type = k[2], orders.HandToWifi
			} else if last == "N/A" || last == "-" {
				x.Type = orders.HandToWifi
				x.Brand, _, _ = strings.Cut(strings.TrimSpace(m[2]), "  ")
			} else if subtracts.MatchString(last) {
				x.Type = orders.ControllerWifi
			}
			r = append(r, x)
		default:
			return nil, fmt.Errorf("%w: renglón desconocido", ErrUnreadable)
		}
	}
	if !there {
		return nil, ErrUnreadable
	}
	return r, nil
}
