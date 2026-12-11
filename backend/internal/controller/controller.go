// Package controller talks to the Wi-Fi controller over SSH: four commands (contract/blocks.yaml), with a key and a pinned host fingerprint. It never saves.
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

// Why it could not be done.
var (
	ErrNotAnswers  = errors.New("the Wi-Fi controller is not answering")
	ErrFingerprint = errors.New("the controller's SSH fingerprint is not the saved one")
	ErrKey         = errors.New("the controller did not accept Tonatiuh's key")
	ErrRejects     = errors.New("the controller rejected the command")
	ErrUnreadable  = errors.New("the controller answered something Tonatiuh does not recognize")
)

const (
	connectLimit = 10 * time.Second
	maxOut       = 256 << 10
)

// OrderLimit is how long the answer to a command is awaited. A variable only for the tests.
var OrderLimit = 12 * time.Second

// The commands. Nothing else is sent, and the only things that vary in them are a MAC and a brand.
const (
	readOrder    = "show wireless exclusionlist"
	blockOrder   = "wireless exclusionlist {mac} description {brand}"
	unblockOrder = "no wireless exclusionlist {mac}"
	ejectOrder   = "wireless client mac-address {mac} deauthenticate"
)

// Session commands: to enter «configure» and leave.
var sessionOrders = []string{"terminal length 0", "configure terminal", "end", "exit"}

var (
	macShape   = regexp.MustCompile(`^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$`)
	brandShape = regexp.MustCompile(`^Tonatiuh-[0-9a-f]{8}$`)
	hostShape  = regexp.MustCompile(`^([A-Za-z0-9][\w.-]{0,62})(\([\w-]{1,40}\))?([>#]) ?$`)
	userShape  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]{0,31}$`)
	hueShape   = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
)

// Config to sign in. The rest is in Folder, as operar.sh ewc leaves it: ewc_ed25519 (600), ewc_user and ewc_host, one line each.
type Config struct {
	Address string // IP_EWC:22
	Folder  string
}

// Files in Folder.
const (
	KeyFile          = "ewc_ed25519"
	UserFile         = "ewc_user"
	FingerprintFile  = "ewc_host"
	UntouchablesFile = "ewc_untouchables.json"
)

// Untouchables is the file of the list.
func (c Config) Untouchables() string { return filepath.Join(c.Folder, UntouchablesFile) }

// line of a small file: a single one, with or without its trailing newline.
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
	return "", fmt.Errorf("%s is not valid", n)
}

type assigned struct {
	user, fingerprint string
	key               ssh.Signer
}

// read what is set; lacking, what is missing or invalid. Re-read on every connection: changing it needs no restart.
func (c Config) read() (p assigned, lacking []string) {
	a, err := netip.ParseAddrPort(c.Address)
	if err != nil || !a.Addr().Is4() || !(a.Addr().IsPrivate() && a.Port() == 22 || a.Addr().IsLoopback() && a.Port() != 0) { // on this machine, only a simulator
		lacking = append(lacking, "address")
	}
	if p.user, err = c.line(UserFile, userShape); err != nil {
		lacking = append(lacking, "user")
	}
	if p.key, err = readKey(filepath.Join(c.Folder, KeyFile)); err != nil {
		lacking = append(lacking, "key")
	}
	if p.fingerprint, err = c.line(FingerprintFile, hueShape); err != nil {
		lacking = append(lacking, "fingerprint")
	}
	return p, lacking
}

// Missing says what is not set or is invalid, without opening any connection.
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
		return nil, errors.New("the key must be a file with permissions 600")
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	s, err := ssh.ParsePrivateKey(d)
	if err != nil {
		return nil, errors.New("the key cannot be parsed") // the library's error could repeat part of it
	}
	if s.PublicKey().Type() != ssh.KeyAlgoED25519 {
		return nil, errors.New("the key must be ed25519")
	}
	return s, nil
}

// Point writes the MAC the way the controller wants it; empty if it is not a single device's.
func Point(mac string) string {
	h, err := net.ParseMAC(mac)
	if err != nil || !reading.ValidMAC(mac) || len(h) != 6 || h[0]&1 != 0 || bytes.Equal(h, make([]byte, 6)) {
		return ""
	}
	return fmt.Sprintf("%02x%02x.%02x%02x.%02x%02x", h[0], h[1], h[2], h[3], h[4], h[5])
}

// Session is an open session. Never used by two at once.
type Session struct {
	cli    *ssh.Client
	ses    *ssh.Session
	enters io.WriteCloser
	reads  chan []byte
	end    chan struct{}
	one    sync.Once
	name   string // the device's, from the first prompt
	Wrote  bool   // a command that changes something was already sent
}

// Open connects, checks the fingerprint before authenticating and leaves the session ready.
func Open(ctx context.Context, c Config) (*Session, error) {
	p, lacking := c.read()
	if len(lacking) > 0 {
		return nil, fmt.Errorf("%w: missing %s", ErrKey, strings.Join(lacking, ", "))
	}
	var d net.Dialer
	ctx1, end1 := context.WithTimeout(ctx, connectLimit)
	defer end1()
	con, err := d.DialContext(ctx1, "tcp", c.Address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotAnswers, err)
	}
	cuts := context.AfterFunc(ctx1, func() { _ = con.Close() }) // not even a half-done handshake is left hanging
	other := false
	x, channels, requests, err := ssh.NewClientConn(con, c.Address, &ssh.ClientConfig{User: p.user, Auth: []ssh.AuthMethod{ssh.PublicKeys(p.key)}, ClientVersion: "SSH-2.0-Tonatiuh",
		HostKeyAlgorithms: []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			if ssh.FingerprintSHA256(k) != p.fingerprint {
				other = true
				return ErrFingerprint
			}
			return nil
		}})
	if err != nil {
		_ = con.Close()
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

// Close the session.
func (s *Session) Close() {
	s.one.Do(func() {
		close(s.end)
		_ = s.cli.Close()
	})
}

// until reads up to the device's prompt: what was said before it, and the prompt. withName: only its own prompt counts.
func (s *Session) until(ctx context.Context, withName bool) (said, warning string, err error) {
	t := time.NewTimer(OrderLimit)
	defer t.Stop()
	var b []byte
	for {
		select {
		case <-ctx.Done():
			return "", "", fmt.Errorf("%w: %w", ErrNotAnswers, ctx.Err())
		case <-t.C:
			return "", "", fmt.Errorf("%w: its prompt never came", ErrNotAnswers)
		case x, ok := <-s.reads:
			if !ok {
				return "", "", fmt.Errorf("%w: the connection dropped", ErrNotAnswers)
			}
			if b = append(b, x...); len(b) > maxOut {
				return "", "", fmt.Errorf("%w: demasiado largo", ErrUnreadable)
			}
		}
		if len(s.reads) > 0 { // more to read: the prompt is the last thing it says
			continue
		}
		l := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r", ""), "\x00", "")
		i := strings.LastIndexByte(l, '\n') + 1
		if m := hostShape.FindStringSubmatch(l[i:]); m != nil && (!withName || m[1] == s.name) {
			return l[:i], l[i:], nil
		}
	}
}

// send a command and wait for its prompt, in the expected mode ("" or "(config)"). Returns what was said, without the echo.
func (s *Session) send(ctx context.Context, order, mode string) (string, error) {
	if strings.ContainsFunc(order, func(r rune) bool { return r < 32 || r > 126 }) {
		return "", fmt.Errorf("invalid command")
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
		return "", fmt.Errorf("%w: it did not echo the command", ErrUnreadable)
	}
	for l := range strings.Lines(rest) {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "%") || strings.HasPrefix(l, "Command authorization failed") {
			return "", fmt.Errorf("%w: %s", ErrRejects, l)
		}
	}
	if m := hostShape.FindStringSubmatch(warning); m == nil || m[2] != mode {
		return "", fmt.Errorf("%w: it ended in another mode", ErrRejects)
	}
	return rest, nil
}

// configure sends a single configuration command and leaves, whether it is accepted or not.
func (s *Session) configure(ctx context.Context, order string) error {
	if _, err := s.send(ctx, "configure terminal", "(config)"); err != nil {
		return err // what follows is sent only if it really entered
	}
	s.Wrote = true
	_, err := s.send(ctx, order, "(config)")
	_, exits := s.send(ctx, "end", "")
	return errors.Join(err, exits)
}

func set(order, mac, brand string) (string, error) {
	p := Point(mac)
	if !macShape.MatchString(p) || strings.Contains(order, "{brand}") && !brandShape.MatchString(brand) {
		return "", errors.New("invalid MAC or brand: nothing is sent")
	}
	return strings.NewReplacer("{mac}", p, "{brand}", brand).Replace(order), nil
}

// BlockClient blocks a MAC, with its brand.
func (s *Session) BlockClient(ctx context.Context, mac, brand string) error {
	o, err := set(blockOrder, mac, brand)
	if err != nil {
		return err
	}
	return s.configure(ctx, o)
}

// Unblock a MAC.
func (s *Session) Unblock(ctx context.Context, mac string) error {
	o, err := set(unblockOrder, mac, "")
	if err != nil {
		return err
	}
	return s.configure(ctx, o)
}

// Eject asks for it to be disconnected from where it is. Whether it leaves is not checked.
func (s *Session) Eject(ctx context.Context, mac string) error {
	o, err := set(ejectOrder, mac, "")
	if err != nil {
		return err
	}
	_, err = s.send(ctx, o, "")
	return err
}

// Read the list.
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

// list parses the output of «show wireless exclusionlist». shortcut: its format has not been seen on the owner's device; without its header, or with a
// line it does not understand, everything is «unreadable» and nothing is claimed. Adjust it with the real output.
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
				return nil, fmt.Errorf("%w: repeated", ErrUnreadable)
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
			return nil, fmt.Errorf("%w: unknown line", ErrUnreadable)
		}
	}
	if !there {
		return nil, ErrUnreadable
	}
	return r, nil
}
