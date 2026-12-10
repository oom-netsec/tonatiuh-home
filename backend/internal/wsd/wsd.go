// Package wsd asks the LAN which ONVIF cameras there are (WS-Discovery): one NetworkVideoTransmitter Probe, it waits a few seconds and
// notes what answers from the house network. It only proposes: it adds nothing and writes to no camera. It runs on the server's
// network (the discovery container), where multicast goes out and answers reach a fixed port; the collector reads the file.
package wsd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// File written in the folder, and the one that asks for a probe.
const (
	File    = "wsd.json"
	Request = "request"
	maxCam  = 64
)

// Multicast address of WS-Discovery.
var Multicast = netip.MustParseAddrPort("239.255.255.250:3702")

// Camera that answered.
type Camera struct {
	IP       string    `json:"ip"`
	Port     int       `json:"port"`
	Name     string    `json:"name"`
	Hardware string    `json:"hardware"`
	Seen     time.Time `json:"seen"`
}

// Result of a probe. Asked: when the Probe went out (even if nobody answers).
type Result struct {
	Asked   time.Time `json:"asked"`
	Cameras []Camera  `json:"cameras"`
}

// Options of a probe.
type Options struct {
	LAN         []netip.Prefix   // only what answers from here counts
	Port        int              // where the Probe leaves from and answers arrive (fixed, for the firewall); 0 = any
	Destination []netip.AddrPort // nil = the multicast address; in tests, fake cameras
	Wait        time.Duration    // 0 = 3 s
}

// Ask once. An error is a network error (could not bind or send): then there is no result.
func Ask(ctx context.Context, o Options) (Result, error) {
	if len(o.LAN) == 0 {
		return Result{}, errors.New("the house network is missing")
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: o.Port})
	if err != nil {
		return Result{}, err
	}
	defer c.Close()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	probe := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl"><s:Header><a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action><a:MessageID>urn:uuid:` +
		hex.EncodeToString(id) + `</a:MessageID><a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To></s:Header><s:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></s:Body></s:Envelope>`
	destinations := o.Destination
	if destinations == nil {
		destinations = []netip.AddrPort{Multicast}
	}
	for _, d := range destinations {
		if _, err := c.WriteToUDPAddrPort([]byte(probe), d); err != nil {
			return Result{}, err
		}
	}
	r := Result{Asked: time.Now().UTC(), Cameras: []Camera{}}
	waitTime := o.Wait
	if waitTime == 0 {
		waitTime = 3 * time.Second
	}
	end := time.Now().Add(waitTime)
	if t, ok := ctx.Deadline(); ok && t.Before(end) {
		end = t
	}
	_ = c.SetReadDeadline(end)
	b := make([]byte, 64<<10)
	views := map[netip.Addr]bool{}
	for len(r.Cameras) < maxCam {
		n, de, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			break // the wait is over
		}
		ip := de.Addr().Unmap()
		if views[ip] || !inLAN(ip, o.LAN) {
			continue
		}
		if m, ok := understand(b[:n], ip); ok {
			views[ip] = true
			m.Seen = time.Now().UTC()
			r.Cameras = append(r.Cameras, m)
		}
	}
	return r, nil
}

func inLAN(ip netip.Addr, lan []netip.Prefix) bool {
	for _, p := range lan {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// understand a ProbeMatch. The IP is where it answered from; the port, that of its XAddr if it is that IP (otherwise 80).
func understand(d []byte, ip netip.Addr) (Camera, bool) {
	var m struct {
		Scopes string `xml:"Body>ProbeMatches>ProbeMatch>Scopes"`
		XAddrs string `xml:"Body>ProbeMatches>ProbeMatch>XAddrs"`
	}
	if xml.Unmarshal(d, &m) != nil || strings.TrimSpace(m.XAddrs) == "" {
		return Camera{}, false
	}
	c := Camera{IP: ip.String(), Port: 80}
	for _, x := range strings.Fields(m.XAddrs) {
		if u, err := url.Parse(x); err == nil && u.Hostname() == ip.String() && u.Scheme == "http" {
			if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 && p < 65536 {
				c.Port = p
			}
			break
		}
	}
	for _, s := range strings.Fields(m.Scopes) {
		for k, destination := range map[string]*string{"onvif://www.onvif.org/name/": &c.Name, "onvif://www.onvif.org/hardware/": &c.Hardware} {
			if v, ok := strings.CutPrefix(s, k); ok {
				if x, err := url.PathUnescape(v); err == nil {
					*destination = clean(x)
				}
			}
		}
	}
	return c, true
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 64 { // by runes: a character is never split
		s = string(r[:64])
	}
	return s
}

// Write the result to the folder, whole or nothing (temp file and rename). 0640: discovery writes it and the collector, another
// user in the same group, reads it (CreateTemp leaves it at 0600).
func Write(folder string, r Result) error {
	d, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(folder, ".wsd-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(0o640), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(folder, File))
}

// Read the last result. Without a file, os.ErrNotExist.
func Read(folder string) (Result, error) {
	var r Result
	d, err := os.ReadFile(filepath.Join(folder, File))
	if err != nil {
		return r, err
	}
	if len(d) > 1<<20 || json.Unmarshal(d, &r) != nil {
		return Result{}, errors.New("wsd.json unreadable")
	}
	return r, nil
}
