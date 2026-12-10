// Package discover sees the house network without a switch or a controller: ARP (what the kernel already knows plus a sweep of the
// default route's subnet), names over mDNS and who answers SSDP. It only looks: it never writes to a device. The discovery container uses it.
package discover

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	bitsLimit = 22 // at most 1024 addresses: a /16 is narrowed to the ones around our own IP
)

// Interface is a network interface: its name and its address with its mask.
type Interface struct {
	Name    string
	Network netip.Prefix // our own IP with its mask (192.0.2.10/24)
}

// Device is a device seen: IP, MAC and, if known, the name it gave itself.
type Device struct {
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name,omitempty"`
}

// Ignored reports container and VPN interfaces, which are not the house network.
func Ignored(name string) bool {
	for _, p := range []string{"docker", "podman", "br-", "veth", "cni", "virbr", "wg", "tun", "tap", "tailscale", "zt"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return name == "lo"
}

// Subnet is the subnet to sweep: that of the default route's interface with the lowest metric (/proc/net/route), narrowed to 1024
// addresses around our own; and the real subnet, to know its network and broadcast addresses.
func Subnet(routes io.Reader, ifaces []Interface) (sweep, real netip.Prefix, err error) {
	s := bufio.NewScanner(routes)
	name, metric := "", uint64(1<<63)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || Ignored(f[0]) {
			continue
		}
		if m, err := strconv.ParseUint(f[6], 10, 64); err == nil && m < metric {
			name, metric = f[0], m
		}
	}
	if name == "" {
		return sweep, real, errors.New("no default route through a house interface")
	}
	for _, i := range ifaces {
		if i.Name != name || !i.Network.Addr().Is4() {
			continue
		}
		real = i.Network.Masked()
		return netip.PrefixFrom(i.Network.Addr(), max(i.Network.Bits(), bitsLimit)).Masked(), real, nil
	}
	return sweep, real, errors.New(name + " has no IPv4 address")
}

// Gateway of the lowest-metric default route through a house interface (/proc/net/route, hexadecimal, byte-reversed).
func Gateway(routes io.Reader) (netip.Addr, bool) {
	s := bufio.NewScanner(routes)
	var r netip.Addr
	metric := uint64(1 << 63)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || Ignored(f[0]) {
			continue
		}
		m, err1 := strconv.ParseUint(f[6], 10, 64)
		g, err2 := strconv.ParseUint(f[2], 16, 32)
		if err1 != nil || err2 != nil || m >= metric {
			continue
		}
		metric, r = m, netip.AddrFrom4([4]byte{byte(g), byte(g >> 8), byte(g >> 16), byte(g >> 24)})
	}
	return r, r.IsValid() && !r.IsUnspecified()
}

// Addresses to sweep: without our own, nor the real subnet's network and broadcast addresses (a /22 cut out of a /16 has neither
// at its ends).
func Addresses(sweep, real netip.Prefix, own netip.Addr) []netip.Addr {
	network := real.Masked().Addr()
	a := network.As4()
	n := binary.BigEndian.Uint32(a[:]) | (1<<(32-real.Bits()) - 1)
	broadcast := netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, n)))
	var r []netip.Addr
	for x := sweep.Masked().Addr(); sweep.Contains(x); x = x.Next() {
		if x != own && x != network && x != broadcast {
			r = append(r, x)
		}
	}
	return r
}

// ReadARP reads /proc/net/arp: only complete entries (flags 0x2), with a MAC, on house interfaces.
func ReadARP(r io.Reader) []Device {
	var l []Device
	s := bufio.NewScanner(r)
	s.Scan() // header
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 6 || Ignored(f[5]) {
			continue
		}
		if fl, err := strconv.ParseUint(strings.TrimPrefix(f[2], "0x"), 16, 8); err != nil || fl&2 == 0 {
			continue
		}
		mac := strings.ToLower(f[3])
		if _, err := netip.ParseAddr(f[0]); err != nil || len(mac) != 17 || mac == "00:00:00:00:00:00" {
			continue
		}
		l = append(l, Device{IP: f[0], MAC: mac})
	}
	return l
}

// maxRecords read from one mDNS packet; the rest is ignored.
const maxRecords = 64

// MDNSNames reads an mDNS answer: IP → name. The instance name wins (what the device says about itself, «Equipo 1»); otherwise the host without .local.
// Only the sender's own address gets a name (origin): a device can't name another one. A record that can't be read drops the whole
// packet (it used to loop forever). Returns how many records were read.
func MDNSNames(m []byte, origin netip.Addr, r map[string]string) (readItems int) {
	var p dnsmessage.Parser
	if _, err := p.Start(m); err != nil || p.SkipAllQuestions() != nil {
		return 0
	}
	host, instance := map[string]string{}, map[string]string{} // host → IP; host → instance
	for ; readItems < maxRecords; readItems++ {
		h, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil || readLogging(&p, h, host, instance, false) != nil {
			return readItems
		}
	}
	if readItems < maxRecords && p.SkipAllAuthorities() == nil {
		for ; readItems < maxRecords; readItems++ { // the additional section carries the same
			h, err := p.AdditionalHeader()
			if errors.Is(err, dnsmessage.ErrSectionDone) {
				break
			}
			if err != nil || readLogging(&p, h, host, instance, true) != nil {
				return readItems
			}
		}
	}
	for h, ip := range host {
		if ip != origin.String() {
			continue
		}
		n := strings.TrimSuffix(h, ".local.")
		if i, there := instance[h]; there {
			n = i
		}
		if r[ip] == "" || instance[h] != "" {
			r[ip] = n
		}
	}
	return readItems
}

// readLogging: an error means the parser can't move on; the caller drops the packet.
func readLogging(p *dnsmessage.Parser, h dnsmessage.ResourceHeader, host, instance map[string]string, additional bool) error {
	switch h.Type {
	case dnsmessage.TypeA:
		x, err := p.AResource()
		if err != nil {
			return err
		}
		host[strings.ToLower(h.Name.String())] = netip.AddrFrom4(x.A).String()
	case dnsmessage.TypeSRV:
		x, err := p.SRVResource()
		if err != nil {
			return err
		}
		n := h.Name.String()
		if i := strings.Index(n, "._"); i > 0 {
			instance[strings.ToLower(x.Target.String())] = clean(n[:i])
		}
	default:
		if additional {
			return p.SkipAdditional()
		}
		return p.SkipAnswer()
	}
	return nil
}

// clean: an instance name without escapes or control characters, at most 60.
func clean(s string) string {
	s = strings.ReplaceAll(s, `\032`, " ")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return -1
		}
		return r
	}, s)
	return string([]rune(s)[:min(60, len([]rune(s)))])
}

// Question is an mDNS query for the services that usually name a device.
func Question() []byte {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	_ = b.StartQuestions()
	for _, s := range []string{"_device-info._tcp.local.", "_workstation._tcp.local.", "_airplay._tcp.local.", "_googlecast._tcp.local.", "_ipp._tcp.local.", "_hap._tcp.local.", "_http._tcp.local."} {
		_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(s), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET | 0x8000}) // QU: answer to the asker's port
	}
	m, _ := b.Finish()
	return m
}

// Respond answers an mDNS question for our name (tonatiuh.local) with our own IP. Only if they ask for that name and type A.
func Respond(asks []byte, name string, ip netip.Addr) ([]byte, bool) {
	var p dnsmessage.Parser
	h, err := p.Start(asks)
	if err != nil || h.Response || !ip.Is4() {
		return nil, false
	}
	n := dnsmessage.MustNewName(strings.TrimSuffix(name, ".") + ".")
	for {
		q, err := p.Question()
		if err != nil {
			return nil, false
		}
		if (q.Type == dnsmessage.TypeA || q.Type == dnsmessage.TypeALL) && strings.EqualFold(q.Name.String(), n.String()) {
			break
		}
	}
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true, Authoritative: true})
	_ = b.StartAnswers()
	_ = b.AResource(dnsmessage.ResourceHeader{Name: n, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET | 0x8000, TTL: 120}, dnsmessage.AResource{A: ip.As4()})
	m, err := b.Finish()
	return m, err == nil
}

// Responder answers mDNS questions for our name, without working for every packet on the LAN: it parses first, caches its
// address a minute and answers at most once a second (RFC 6762 §6).
type Responder struct {
	Name string
	IP   func() (netip.Addr, error) // our address in the house network
	Now  func() time.Time

	last, ipIn time.Time
	ip         netip.Addr
}

// Answer a packet: the answer, if it is a question for us and it's time.
func (c *Responder) Answer(asks []byte) ([]byte, bool) {
	if !questionBy(asks, c.Name) {
		return nil, false
	}
	now := c.Now()
	if now.Sub(c.last) < time.Second {
		return nil, false
	}
	if !c.ip.IsValid() || now.Sub(c.ipIn) > time.Minute {
		ip, err := c.IP()
		if err != nil {
			return nil, false
		}
		c.ip, c.ipIn = ip, now
	}
	r, ok := Respond(asks, c.Name, c.ip)
	if ok {
		c.last = now
	}
	return r, ok
}

// questionBy: a question (not an answer) asking for the A record of name.
func questionBy(asks []byte, name string) bool {
	var p dnsmessage.Parser
	h, err := p.Start(asks)
	if err != nil || h.Response {
		return false
	}
	n := strings.TrimSuffix(name, ".") + "."
	for range maxRecords {
		q, err := p.Question()
		if err != nil {
			return false
		}
		if (q.Type == dnsmessage.TypeA || q.Type == dnsmessage.TypeALL) && strings.EqualFold(q.Name.String(), n) {
			return true
		}
	}
	return false
}

// MSearch for SSDP: everything that speaks UPnP should announce itself.
var MSearch = []byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: ssdp:all\r\n\r\n")

// FromSSDP: the IP of whoever answered, from its LOCATION. Only answers (HTTP/1.1 200).
func FromSSDP(m []byte) (string, bool) {
	t := string(m)
	if !strings.HasPrefix(t, "HTTP/1.1 200") {
		return "", false
	}
	for l := range strings.Lines(t) {
		k, v, ok := strings.Cut(l, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "LOCATION") {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(strings.TrimPrefix(v, "http://"), "https://")
		h, _, _ := strings.Cut(v, "/")
		if a, err := netip.ParseAddrPort(h); err == nil {
			return a.Addr().String(), true
		}
		if a, err := netip.ParseAddr(h); err == nil {
			return a.String(), true
		}
	}
	return "", false
}
