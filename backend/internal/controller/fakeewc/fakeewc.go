// Package fakeewc is a fake Wi-Fi controller over SSH, for the tests. The services do not use it.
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

// Row of its list.
type Row struct{ Description, Reason, Subtracts string }

// Controller is the fake controller. Its fields are changed with Con.
type Controller struct {
	Dir         string
	Fingerprint string
	mu          sync.Mutex
	list        map[string]Row
	Key         ssh.PublicKey     // the only one it lets in
	User        string            // the only one it lets in; empty, anyone
	Said        []string          // everything sent to it
	Entered     int               // times someone authenticated
	Connected   int               // times someone opened the connection
	Denies      map[string]string // command prefix → what it answers with %
	Cuts        string            // command prefix it hangs up on, already done if AlreadyCuts
	AlreadyCuts bool
	Silences    string // command prefix it never answers
	Answers     int    // how many of those it does answer before going silent
	Deaf        bool   // accepts the commands and does nothing
	Out         string // if not empty, what it answers when the list is read; \x01 is a pause
	Warning     string // prepends this text to every prompt (a console message)
	OtherEco    bool   // echoes something else instead of the command
	Mute        bool   // accepts the connection and says nothing, not even the SSH greeting
	Open        int    // connections open now
	l           net.Listener
	host        ssh.Signer
}

// New, listening on 127.0.0.1.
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

// Close it.
func (c *Controller) Close() { _ = c.l.Close() }

// Con runs f under the lock.
func (c *Controller) Con(f func(*Controller)) { c.mu.Lock(); defer c.mu.Unlock(); f(c) }

// Set puts it on its list (0000.5e00.53ee).
func (c *Controller) Set(mac string, f Row) { c.Con(func(c *Controller) { c.list[mac] = f }) }

// Restart: what was not saved is lost.
func (c *Controller) Restart() { c.Con(func(c *Controller) { clear(c.list) }) }

// List as it is now.
func (c *Controller) List() map[string]Row {
	r := map[string]Row{}
	c.Con(func(c *Controller) {
		for k, v := range c.list {
			r[k] = v
		}
	})
	return r
}

// Orders that change something, in order.
func (c *Controller) Orders() (r []string) {
	c.Con(func(c *Controller) {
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
	c.Con(func(c *Controller) { c.Connected++; c.Open++; mute = c.Mute })
	defer c.Con(func(c *Controller) { c.Open-- })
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
		di(a + "EWC-fake" + mode + "#")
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
		o := string(b)
		b = nil
		eco := o
		c.Con(func(c *Controller) {
			if c.OtherEco {
				eco = "something else"
			}
		})
		di(eco + "\n")
		exits, cuts, silences := "", false, false
		c.Con(func(c *Controller) {
			c.Said = append(c.Said, o)
			cuts = c.Cuts != "" && strings.HasPrefix(o, c.Cuts)
			if silences = c.Silences != "" && strings.HasPrefix(o, c.Silences); silences && c.Answers > 0 {
				c.Answers, silences = c.Answers-1, false
			}
			if cuts && !c.AlreadyCuts {
				return
			}
			for p, r := range c.Denies {
				if strings.HasPrefix(o, p) {
					exits = r + "\n"
					return
				}
			}
			exits, mode = c.do(o, mode)
		})
		if cuts || mode == "outside" {
			return
		}
		if silences {
			continue
		}
		for i, chunk := range strings.Split(exits, "\x01") { // \x01: a pause mid-answer
			if i > 0 {
				time.Sleep(80 * time.Millisecond)
			}
			di(chunk)
		}
		warning()
	}
}

func (c *Controller) do(o, mode string) (string, string) {
	switch {
	case mode == "" && o == "terminal length 0":
	case mode == "" && o == "configure terminal":
		return "Enter configuration commands, one per line.  End with CNTL/Z.\n", "(config)"
	case mode == "(config)" && o == "end":
		return "", ""
	case mode == "" && o == "exit":
		return "", "outside"
	case mode == "" && o == "show wireless exclusionlist":
		if c.Out != "" {
			return c.Out, mode
		}
		s := "Excluded Clients\n\n" + fmt.Sprintf("%-17s%-32s%-28s%s\n", "MAC Address", "Description", "Exclusion Reason", "Time Remaining") + strings.Repeat("-", 92) + "\n"
		for m, f := range c.list {
			s += fmt.Sprintf("%-17s%-32s%-28s%s\n", m, f.Description, f.Reason, f.Subtracts)
		}
		return s, mode
	case mode == "" && drops.MatchString(o):
	case mode == "(config)" && blocks.MatchString(o):
		if m := blocks.FindStringSubmatch(o); !c.Deaf {
			c.list[m[1]] = Row{m[2], "Manually excluded", "N/A"}
		}
	case mode == "(config)" && removes.MatchString(o):
		if m := removes.FindStringSubmatch(o); !c.Deaf {
			delete(c.list, m[1])
		}
	default:
		return "% Invalid input detected at '^' marker.\n", mode
	}
	return "", mode
}

// Testing is the little of *testing.T that is used.
type Testing interface {
	Helper()
	Fatal(...any)
}

// Write a 600 file in that folder.
func Write(t Testing, d, n, v string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Secrets leaves in d what operar.sh ewc leaves (release/pi/ewc.py): the key (which this controller accepts), the user, this controller's fingerprint and the untouchables.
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
	c.Con(func(c *Controller) { c.Key, c.User = k, "tonatiuh-wifi" })
	Write(t, d, "ewc_ed25519", string(pem.EncodeToMemory(b)))
	Write(t, d, "ewc_user", "tonatiuh-wifi\n")
	Write(t, d, "ewc_host", c.Fingerprint+"\n")
	Write(t, d, "ewc_untouchables.json", untouchables)
}
