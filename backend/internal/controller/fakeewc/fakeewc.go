// Package ewcfalso es un controlador Wi-Fi de mentira por SSH, para las pruebas. Los servicios no lo usan.
package fakeewc

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Fila de su lista.
type Row struct{ Description, Reason, Subtracts string }

// Controlador de mentira. Los campos se cambian con Con.
type Controller struct {
	Dir         string
	Fingerprint string
	mu          sync.Mutex
	list        map[string]Row
	Key         ssh.PublicKey     // la única que deja entrar
	User        string            // el único que deja entrar; vacío, cualquiera
	Said        []string          // todo lo que le mandaron
	Entered     int               // veces que alguien se autenticó
	Connected   int               // veces que alguien abrió la conexión
	Denies      map[string]string // prefijo de orden → lo que contesta con %
	Cuts        string            // prefijo de orden en la que cuelga, ya hecha si CortaYa
	AlreadyCuts bool
	Silences    string // prefijo de orden a la que nunca contesta
	Answers     int    // a cuántas de esas sí contesta antes de callarse
	Deaf        bool   // acepta las órdenes y no hace nada
	Out         string // si no está vacía, lo que contesta al leer la lista; \x01 es una pausa
	Warning     string // pega este texto antes de cada aviso (un mensaje de consola)
	OtherEco    bool   // repite otra cosa en vez de la orden
	Mute        bool   // acepta la conexión y no dice nada, ni el saludo de SSH
	Open        int    // conexiones abiertas ahora
	l           net.Listener
	host        ssh.Signer
}

// Nuevo, escuchando en 127.0.0.1.
func New() (*Controller, error) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	h, err := ssh.NewSignerFromKey(k)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	c := &Controller{Dir: l.Addr().String(), Fingerprint: ssh.FingerprintSHA256(h.PublicKey()), list: map[string]Row{}, Denies: map[string]string{}, l: l, host: h}
	go func() {
		for {
			x, err := l.Accept()
			if err != nil {
				return
			}
			go c.serve(x)
		}
	}()
	return c, nil
}

// Cerrar.
func (c *Controller) Close() { _ = c.l.Close() }

// Con el candado.
func (c *Controller) With(f func(*Controller)) { c.mu.Lock(); defer c.mu.Unlock(); f(c) }

// Poner en su lista (0000.5e00.53ee).
func (c *Controller) Set(mac string, f Row) { c.With(func(c *Controller) { c.list[mac] = f }) }

// Reiniciar: lo que no se guardó se pierde.
func (c *Controller) Restart() { c.With(func(c *Controller) { clear(c.list) }) }

// Lista de ahora.
func (c *Controller) List() map[string]Row {
	r := map[string]Row{}
	c.With(func(c *Controller) {
		for k, v := range c.list {
			r[k] = v
		}
	})
	return r
}

// Ordenes que cambian algo, en orden.
func (c *Controller) Orders() (r []string) {
	c.With(func(c *Controller) {
		for _, d := range c.Said {
			if strings.Contains(d, "exclusionlist ") || strings.Contains(d, "deauthenticate") {
				r = append(r, d)
			}
		}
	})
	return r
}

func (c *Controller) serve(x net.Conn) {
	defer x.Close()
	mute := false
	c.With(func(c *Controller) { c.Connected++; c.Open++; mute = c.Mute })
	defer c.With(func(c *Controller) { c.Open-- })
	if mute {
		_, _ = io.Copy(io.Discard, x)
		return
	}
	conf := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.Key == nil || string(k.Marshal()) != string(c.Key.Marshal()) || c.User != "" && m.User() != c.User {
			return nil, fmt.Errorf("no")
		}
		c.Entered++
		return nil, nil
	}}
	conf.AddHostKey(c.host)
	_ = x.SetDeadline(time.Now().Add(time.Minute))
	s, channels, requests, err := ssh.NewServerConn(x, conf)
	if err != nil {
		return
	}
	defer s.Close()
	go ssh.DiscardRequests(requests)
	for n := range channels {
		ch, asks, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			for p := range asks {
				_ = p.Reply(p.Type == "pty-req" || p.Type == "shell", nil)
				if p.Type == "shell" {
					go func() { c.terminal(ch); _ = s.Close() }()
				}
			}
		}()
	}
}

var (
	blocks  = regexp.MustCompile(`^wireless exclusionlist ([0-9a-f.]{14}) description (\S+)$`)
	removes = regexp.MustCompile(`^no wireless exclusionlist ([0-9a-f.]{14})$`)
	drops   = regexp.MustCompile(`^wireless client mac-address [0-9a-f.]{14} deauthenticate$`)
)

func (c *Controller) terminal(t io.ReadWriter) {
	mode := ""
	di := func(s string) { _, _ = io.WriteString(t, strings.ReplaceAll(s, "\n", "\r\n")) }
	warning := func() {
		c.mu.Lock()
		a := c.Warning
		c.mu.Unlock()
		di(a + "EWC-falso" + mode + "#")
	}
	di("\nBienvenido\n")
	warning()
	var b []byte
	one := make([]byte, 1)
	for {
		if _, err := t.Read(one); err != nil {
			return
		}
		if one[0] != '\n' {
			b = append(b, one[0])
			continue
		}
		or := string(b)
		b = nil
		eco := or
		c.With(func(c *Controller) {
			if c.OtherEco {
				eco = "otra cosa"
			}
		})
		di(eco + "\n")
		exits, cuts, silences := "", false, false
		c.With(func(c *Controller) {
			c.Said = append(c.Said, or)
			cuts = c.Cuts != "" && strings.HasPrefix(or, c.Cuts)
			if silences = c.Silences != "" && strings.HasPrefix(or, c.Silences); silences && c.Answers > 0 {
				c.Answers, silences = c.Answers-1, false
			}
			if cuts && !c.AlreadyCuts {
				return
			}
			for p, r := range c.Denies {
				if strings.HasPrefix(or, p) {
					exits = r + "\n"
					return
				}
			}
			exits, mode = c.do(or, mode)
		})
		if cuts || mode == "fuera" {
			return
		}
		if silences {
			continue
		}
		for i, chunk := range strings.Split(exits, "\x01") { // \x01: una pausa a media respuesta
			if i > 0 {
				time.Sleep(80 * time.Millisecond)
			}
			di(chunk)
		}
		warning()
	}
}

func (c *Controller) do(or, mode string) (string, string) {
	switch {
	case mode == "" && or == "terminal length 0":
	case mode == "" && or == "configure terminal":
		return "Enter configuration commands, one per line.  End with CNTL/Z.\n", "(config)"
	case mode == "(config)" && or == "end":
		return "", ""
	case mode == "" && or == "exit":
		return "", "fuera"
	case mode == "" && or == "show wireless exclusionlist":
		if c.Out != "" {
			return c.Out, mode
		}
		s := "Excluded Clients\n\n" + fmt.Sprintf("%-17s%-32s%-28s%s\n", "MAC Address", "Description", "Exclusion Reason", "Time Remaining") + strings.Repeat("-", 92) + "\n"
		for m, f := range c.list {
			s += fmt.Sprintf("%-17s%-32s%-28s%s\n", m, f.Description, f.Reason, f.Subtracts)
		}
		return s, mode
	case mode == "" && drops.MatchString(or):
	case mode == "(config)" && blocks.MatchString(or):
		if m := blocks.FindStringSubmatch(or); !c.Deaf {
			c.list[m[1]] = Row{m[2], "Manually excluded", "N/A"}
		}
	case mode == "(config)" && removes.MatchString(or):
		if m := removes.FindStringSubmatch(or); !c.Deaf {
			delete(c.list, m[1])
		}
	default:
		return "% Invalid input detected at '^' marker.\n", mode
	}
	return "", mode
}

// Probando es lo poco que se usa de *testing.T.
type Testing interface {
	Helper()
	Fatal(...any)
}

// Escribir un archivo 600 en esa carpeta.
func Write(t Testing, d, n, v string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Secretos deja en d lo que deja operar.sh ewc (release/pi/ewc.py): la llave (que este controlador acepta), el usuario, la huella de este controlador y los intocables.
func (c *Controller) Secrets(t Testing, d, untouchables string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ssh.MarshalPrivateKey(priv, "tonatiuh-ewc")
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	c.With(func(c *Controller) { c.Key, c.User = k, "tonatiuh-wifi" })
	Write(t, d, "ewc_ed25519", string(pem.EncodeToMemory(b)))
	Write(t, d, "ewc_usuario", "tonatiuh-wifi\n")
	Write(t, d, "ewc_host", c.Fingerprint+"\n")
	Write(t, d, "ewc_intocables.json", untouchables)
}
