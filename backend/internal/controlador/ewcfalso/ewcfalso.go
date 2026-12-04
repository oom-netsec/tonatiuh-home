// Package ewcfalso es un controlador Wi-Fi de mentira por SSH, para las pruebas. Los servicios no lo usan.
package ewcfalso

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
type Fila struct{ Descripcion, Razon, Resta string }

// Controlador de mentira. Los campos se cambian con Con.
type Controlador struct {
	Dir      string
	Huella   string
	mu       sync.Mutex
	lista    map[string]Fila
	Llave    ssh.PublicKey     // la única que deja entrar
	Usuario  string            // el único que deja entrar; vacío, cualquiera
	Dichas   []string          // todo lo que le mandaron
	Entro    int               // veces que alguien se autenticó
	Conecto  int               // veces que alguien abrió la conexión
	Niega    map[string]string // prefijo de orden → lo que contesta con %
	Corta    string            // prefijo de orden en la que cuelga, ya hecha si CortaYa
	CortaYa  bool
	Calla    string // prefijo de orden a la que nunca contesta
	Contesta int    // a cuántas de esas sí contesta antes de callarse
	Sordo    bool   // acepta las órdenes y no hace nada
	Salida   string // si no está vacía, lo que contesta al leer la lista; \x01 es una pausa
	Aviso    string // pega este texto antes de cada aviso (un mensaje de consola)
	OtroEco  bool   // repite otra cosa en vez de la orden
	Mudo     bool   // acepta la conexión y no dice nada, ni el saludo de SSH
	Abiertas int    // conexiones abiertas ahora
	l        net.Listener
	host     ssh.Signer
}

// Nuevo, escuchando en 127.0.0.1.
func Nuevo() (*Controlador, error) {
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
	c := &Controlador{Dir: l.Addr().String(), Huella: ssh.FingerprintSHA256(h.PublicKey()), lista: map[string]Fila{}, Niega: map[string]string{}, l: l, host: h}
	go func() {
		for {
			x, err := l.Accept()
			if err != nil {
				return
			}
			go c.atender(x)
		}
	}()
	return c, nil
}

// Cerrar.
func (c *Controlador) Cerrar() { _ = c.l.Close() }

// Con el candado.
func (c *Controlador) Con(f func(*Controlador)) { c.mu.Lock(); defer c.mu.Unlock(); f(c) }

// Poner en su lista (0000.5e00.53ee).
func (c *Controlador) Poner(mac string, f Fila) { c.Con(func(c *Controlador) { c.lista[mac] = f }) }

// Reiniciar: lo que no se guardó se pierde.
func (c *Controlador) Reiniciar() { c.Con(func(c *Controlador) { clear(c.lista) }) }

// Lista de ahora.
func (c *Controlador) Lista() map[string]Fila {
	r := map[string]Fila{}
	c.Con(func(c *Controlador) {
		for k, v := range c.lista {
			r[k] = v
		}
	})
	return r
}

// Ordenes que cambian algo, en orden.
func (c *Controlador) Ordenes() (r []string) {
	c.Con(func(c *Controlador) {
		for _, d := range c.Dichas {
			if strings.Contains(d, "exclusionlist ") || strings.Contains(d, "deauthenticate") {
				r = append(r, d)
			}
		}
	})
	return r
}

func (c *Controlador) atender(x net.Conn) {
	defer x.Close()
	mudo := false
	c.Con(func(c *Controlador) { c.Conecto++; c.Abiertas++; mudo = c.Mudo })
	defer c.Con(func(c *Controlador) { c.Abiertas-- })
	if mudo {
		_, _ = io.Copy(io.Discard, x)
		return
	}
	conf := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.Llave == nil || string(k.Marshal()) != string(c.Llave.Marshal()) || c.Usuario != "" && m.User() != c.Usuario {
			return nil, fmt.Errorf("no")
		}
		c.Entro++
		return nil, nil
	}}
	conf.AddHostKey(c.host)
	_ = x.SetDeadline(time.Now().Add(time.Minute))
	s, canales, pedidos, err := ssh.NewServerConn(x, conf)
	if err != nil {
		return
	}
	defer s.Close()
	go ssh.DiscardRequests(pedidos)
	for n := range canales {
		ch, pide, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			for p := range pide {
				_ = p.Reply(p.Type == "pty-req" || p.Type == "shell", nil)
				if p.Type == "shell" {
					go func() { c.terminal(ch); _ = s.Close() }()
				}
			}
		}()
	}
}

var (
	bloquea = regexp.MustCompile(`^wireless exclusionlist ([0-9a-f.]{14}) description (\S+)$`)
	quita   = regexp.MustCompile(`^no wireless exclusionlist ([0-9a-f.]{14})$`)
	saca    = regexp.MustCompile(`^wireless client mac-address [0-9a-f.]{14} deauthenticate$`)
)

func (c *Controlador) terminal(t io.ReadWriter) {
	modo := ""
	di := func(s string) { _, _ = io.WriteString(t, strings.ReplaceAll(s, "\n", "\r\n")) }
	aviso := func() {
		c.mu.Lock()
		a := c.Aviso
		c.mu.Unlock()
		di(a + "EWC-falso" + modo + "#")
	}
	di("\nBienvenido\n")
	aviso()
	var b []byte
	una := make([]byte, 1)
	for {
		if _, err := t.Read(una); err != nil {
			return
		}
		if una[0] != '\n' {
			b = append(b, una[0])
			continue
		}
		o := string(b)
		b = nil
		eco := o
		c.Con(func(c *Controlador) {
			if c.OtroEco {
				eco = "otra cosa"
			}
		})
		di(eco + "\n")
		sale, corta, calla := "", false, false
		c.Con(func(c *Controlador) {
			c.Dichas = append(c.Dichas, o)
			corta = c.Corta != "" && strings.HasPrefix(o, c.Corta)
			if calla = c.Calla != "" && strings.HasPrefix(o, c.Calla); calla && c.Contesta > 0 {
				c.Contesta, calla = c.Contesta-1, false
			}
			if corta && !c.CortaYa {
				return
			}
			for p, r := range c.Niega {
				if strings.HasPrefix(o, p) {
					sale = r + "\n"
					return
				}
			}
			sale, modo = c.hacer(o, modo)
		})
		if corta || modo == "fuera" {
			return
		}
		if calla {
			continue
		}
		for i, trozo := range strings.Split(sale, "\x01") { // \x01: una pausa a media respuesta
			if i > 0 {
				time.Sleep(80 * time.Millisecond)
			}
			di(trozo)
		}
		aviso()
	}
}

func (c *Controlador) hacer(o, modo string) (string, string) {
	switch {
	case modo == "" && o == "terminal length 0":
	case modo == "" && o == "configure terminal":
		return "Enter configuration commands, one per line.  End with CNTL/Z.\n", "(config)"
	case modo == "(config)" && o == "end":
		return "", ""
	case modo == "" && o == "exit":
		return "", "fuera"
	case modo == "" && o == "show wireless exclusionlist":
		if c.Salida != "" {
			return c.Salida, modo
		}
		s := "Excluded Clients\n\n" + fmt.Sprintf("%-17s%-32s%-28s%s\n", "MAC Address", "Description", "Exclusion Reason", "Time Remaining") + strings.Repeat("-", 92) + "\n"
		for m, f := range c.lista {
			s += fmt.Sprintf("%-17s%-32s%-28s%s\n", m, f.Descripcion, f.Razon, f.Resta)
		}
		return s, modo
	case modo == "" && saca.MatchString(o):
	case modo == "(config)" && bloquea.MatchString(o):
		if m := bloquea.FindStringSubmatch(o); !c.Sordo {
			c.lista[m[1]] = Fila{m[2], "Manually excluded", "N/A"}
		}
	case modo == "(config)" && quita.MatchString(o):
		if m := quita.FindStringSubmatch(o); !c.Sordo {
			delete(c.lista, m[1])
		}
	default:
		return "% Invalid input detected at '^' marker.\n", modo
	}
	return "", modo
}

// Probando es lo poco que se usa de *testing.T.
type Probando interface {
	Helper()
	Fatal(...any)
}

// Escribir un archivo 600 en esa carpeta.
func Escribir(t Probando, d, n, v string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Secretos deja en d lo que deja operar.sh ewc (release/pi/ewc.py): la llave (que este controlador acepta), el usuario, la huella de este controlador y los intocables.
func (c *Controlador) Secretos(t Probando, d, intocables string) {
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
	c.Con(func(c *Controlador) { c.Llave, c.Usuario = k, "tonatiuh-wifi" })
	Escribir(t, d, "ewc_ed25519", string(pem.EncodeToMemory(b)))
	Escribir(t, d, "ewc_usuario", "tonatiuh-wifi\n")
	Escribir(t, d, "ewc_host", c.Huella+"\n")
	Escribir(t, d, "ewc_intocables.json", intocables)
}
