// Package descubre ve la red de la casa sin switch ni controlador: ARP (lo que el kernel ya sabe más un barrido de la subred de la ruta por
// defecto), nombres por mDNS y quién contesta SSDP. Solo mira: nunca escribe en un aparato. Lo usa el contenedor descubridor.
package descubre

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
	topeBits = 22 // a lo más 1024 direcciones: una /16 se acota a las de alrededor de la propia IP
)

// Interfaz de red: su nombre y su dirección con su máscara.
type Interfaz struct {
	Nombre string
	Red    netip.Prefix // la IP propia con su máscara (192.0.2.10/24)
}

// Equipo visto: IP, MAC y, si se sabe, el nombre que se dio a sí mismo.
type Equipo struct {
	IP     string `json:"ip"`
	MAC    string `json:"mac"`
	Nombre string `json:"nombre,omitempty"`
}

// Ignorada: las interfaces de los contenedores y de las VPN, que no son la red de la casa.
func Ignorada(nombre string) bool {
	for _, p := range []string{"docker", "podman", "br-", "veth", "cni", "virbr", "wg", "tun", "tap", "tailscale", "zt"} {
		if strings.HasPrefix(nombre, p) {
			return true
		}
	}
	return nombre == "lo"
}

// Subred que se barre: la de la interfaz de la ruta por defecto de menor métrica (/proc/net/route), acotada a 1024 direcciones
// alrededor de la propia; y la subred real, para saber cuáles son su red y su difusión.
func Subred(rutas io.Reader, ifaces []Interfaz) (barrer, real netip.Prefix, err error) {
	s := bufio.NewScanner(rutas)
	nombre, metrica := "", uint64(1<<63)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || Ignorada(f[0]) {
			continue
		}
		if m, err := strconv.ParseUint(f[6], 10, 64); err == nil && m < metrica {
			nombre, metrica = f[0], m
		}
	}
	if nombre == "" {
		return barrer, real, errors.New("no hay ruta por defecto por una interfaz de la casa")
	}
	for _, i := range ifaces {
		if i.Nombre != nombre || !i.Red.Addr().Is4() {
			continue
		}
		real = i.Red.Masked()
		return netip.PrefixFrom(i.Red.Addr(), max(i.Red.Bits(), topeBits)).Masked(), real, nil
	}
	return barrer, real, errors.New(nombre + " no tiene dirección IPv4")
}

// Puerta de enlace de la ruta por defecto de menor métrica por una interfaz de la casa (/proc/net/route, en hexadecimal al revés).
func Puerta(rutas io.Reader) (netip.Addr, bool) {
	s := bufio.NewScanner(rutas)
	var r netip.Addr
	metrica := uint64(1 << 63)
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" || Ignorada(f[0]) {
			continue
		}
		m, err1 := strconv.ParseUint(f[6], 10, 64)
		g, err2 := strconv.ParseUint(f[2], 16, 32)
		if err1 != nil || err2 != nil || m >= metrica {
			continue
		}
		metrica, r = m, netip.AddrFrom4([4]byte{byte(g), byte(g >> 8), byte(g >> 16), byte(g >> 24)})
	}
	return r, r.IsValid() && !r.IsUnspecified()
}

// Direcciones que se tocan de barrer: sin la propia ni la de red y la de difusión de la subred real (una /22 recortada de una /16 no
// tiene ni una ni otra en sus extremos).
func Direcciones(barrer, real netip.Prefix, propia netip.Addr) []netip.Addr {
	red := real.Masked().Addr()
	a := red.As4()
	n := binary.BigEndian.Uint32(a[:]) | (1<<(32-real.Bits()) - 1)
	difusion := netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, n)))
	var r []netip.Addr
	for x := barrer.Masked().Addr(); barrer.Contains(x); x = x.Next() {
		if x != propia && x != red && x != difusion {
			r = append(r, x)
		}
	}
	return r
}

// LeerARP de /proc/net/arp: solo las completas (flags 0x2), con MAC, y de interfaces de la casa.
func LeerARP(r io.Reader) []Equipo {
	var l []Equipo
	s := bufio.NewScanner(r)
	s.Scan() // encabezado
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 6 || Ignorada(f[5]) {
			continue
		}
		if fl, err := strconv.ParseUint(strings.TrimPrefix(f[2], "0x"), 16, 8); err != nil || fl&2 == 0 {
			continue
		}
		mac := strings.ToLower(f[3])
		if _, err := netip.ParseAddr(f[0]); err != nil || len(mac) != 17 || mac == "00:00:00:00:00:00" {
			continue
		}
		l = append(l, Equipo{IP: f[0], MAC: mac})
	}
	return l
}

// maxRegistros read from one mDNS packet; the rest is ignored.
const maxRegistros = 64

// NombresMDNS de una respuesta mDNS: IP → nombre. Gana el de la instancia (lo que el aparato dice de sí, «Equipo 1»); si no, el host sin .local.
// Only the sender's own address gets a name (origen): a device can't name another one. A record that can't be read drops the whole
// packet (it used to loop forever). Returns how many records were read.
func NombresMDNS(m []byte, origen netip.Addr, r map[string]string) (leidos int) {
	var p dnsmessage.Parser
	if _, err := p.Start(m); err != nil || p.SkipAllQuestions() != nil {
		return 0
	}
	host, instancia := map[string]string{}, map[string]string{} // host → IP; host → instancia
	for ; leidos < maxRegistros; leidos++ {
		h, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			break
		}
		if err != nil || leerRegistro(&p, h, host, instancia, false) != nil {
			return leidos
		}
	}
	if leidos < maxRegistros && p.SkipAllAuthorities() == nil {
		for ; leidos < maxRegistros; leidos++ { // las adicionales traen lo mismo
			h, err := p.AdditionalHeader()
			if errors.Is(err, dnsmessage.ErrSectionDone) {
				break
			}
			if err != nil || leerRegistro(&p, h, host, instancia, true) != nil {
				return leidos
			}
		}
	}
	for h, ip := range host {
		if ip != origen.String() {
			continue
		}
		n := strings.TrimSuffix(h, ".local.")
		if i, hay := instancia[h]; hay {
			n = i
		}
		if r[ip] == "" || instancia[h] != "" {
			r[ip] = n
		}
	}
	return leidos
}

// leerRegistro: an error means the parser can't move on; the caller drops the packet.
func leerRegistro(p *dnsmessage.Parser, h dnsmessage.ResourceHeader, host, instancia map[string]string, adicional bool) error {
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
			instancia[strings.ToLower(x.Target.String())] = limpio(n[:i])
		}
	default:
		if adicional {
			return p.SkipAdditional()
		}
		return p.SkipAnswer()
	}
	return nil
}

// limpio: un nombre de instancia sin escapes ni caracteres de control, a lo más 60.
func limpio(s string) string {
	s = strings.ReplaceAll(s, `\032`, " ")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return -1
		}
		return r
	}, s)
	return string([]rune(s)[:min(60, len([]rune(s)))])
}

// Pregunta mDNS por los servicios que suelen nombrar a un aparato.
func Pregunta() []byte {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	_ = b.StartQuestions()
	for _, s := range []string{"_device-info._tcp.local.", "_workstation._tcp.local.", "_airplay._tcp.local.", "_googlecast._tcp.local.", "_ipp._tcp.local.", "_hap._tcp.local.", "_http._tcp.local."} {
		_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(s), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET | 0x8000}) // QU: que contesten al puerto de quien pregunta
	}
	m, _ := b.Finish()
	return m
}

// Responder a una pregunta mDNS por nombre (tonatiuh.local) con la IP propia. Solo si preguntan por ese nombre y tipo A.
func Responder(pide []byte, nombre string, ip netip.Addr) ([]byte, bool) {
	var p dnsmessage.Parser
	h, err := p.Start(pide)
	if err != nil || h.Response || !ip.Is4() {
		return nil, false
	}
	n := dnsmessage.MustNewName(strings.TrimSuffix(nombre, ".") + ".")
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

// Contestador answers mDNS questions for our name, without working for every packet on the LAN: it parses first, caches its
// address a minute and answers at most once a second (RFC 6762 §6).
type Contestador struct {
	Nombre string
	IP     func() (netip.Addr, error) // our address in the house network
	Ahora  func() time.Time

	ultima, ipEn time.Time
	ip           netip.Addr
}

// Contestar a packet: the answer, if it is a question for us and it's time.
func (c *Contestador) Contestar(pide []byte) ([]byte, bool) {
	if !preguntaPor(pide, c.Nombre) {
		return nil, false
	}
	ahora := c.Ahora()
	if ahora.Sub(c.ultima) < time.Second {
		return nil, false
	}
	if !c.ip.IsValid() || ahora.Sub(c.ipEn) > time.Minute {
		ip, err := c.IP()
		if err != nil {
			return nil, false
		}
		c.ip, c.ipEn = ip, ahora
	}
	r, ok := Responder(pide, c.Nombre, c.ip)
	if ok {
		c.ultima = ahora
	}
	return r, ok
}

// preguntaPor: a question (not an answer) asking for the A record of nombre.
func preguntaPor(pide []byte, nombre string) bool {
	var p dnsmessage.Parser
	h, err := p.Start(pide)
	if err != nil || h.Response {
		return false
	}
	n := strings.TrimSuffix(nombre, ".") + "."
	for range maxRegistros {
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

// MSearch de SSDP: que se anuncie todo lo que hable UPnP.
var MSearch = []byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: ssdp:all\r\n\r\n")

// DeSSDP: la IP de quien contestó, por su LOCATION. Solo respuestas (HTTP/1.1 200).
func DeSSDP(m []byte) (string, bool) {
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
