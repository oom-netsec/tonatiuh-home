package descubre

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// la tabla de rutas del kernel: la ruta por defecto va por eth0; docker0 tiene la suya.
const rutas = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
	"docker0\t0000FEAC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
	"eth0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"

func TestBarridoTope(t *testing.T) {
	ifaces := []Interfaz{{Nombre: "docker0", Red: netip.MustParsePrefix("172.17.0.1/16")}, {Nombre: "eth0", Red: netip.MustParsePrefix("198.51.100.77/16")}}
	p, real, err := Subred(strings.NewReader(rutas), ifaces)
	if err != nil {
		t.Fatal(err)
	}
	if p != netip.MustParsePrefix("198.51.100.0/22") || real != netip.MustParsePrefix("198.51.0.0/16") {
		t.Fatal("una /16 se acota a las 1024 de alrededor de la propia IP:", p, real)
	}
	l := Direcciones(p, real, netip.MustParseAddr("198.51.100.77"))
	if len(l) != 1023 || slices.Contains(l, netip.MustParseAddr("198.51.100.77")) {
		t.Fatal("sin la propia", len(l))
	}
	if !slices.Contains(l, netip.MustParseAddr("198.51.100.0")) || !slices.Contains(l, netip.MustParseAddr("198.51.103.255")) {
		t.Fatal("los extremos de la /22 no son la red ni la difusión de la /16: se barren")
	}
	p, real, _ = Subred(strings.NewReader(rutas), []Interfaz{{Nombre: "eth0", Red: netip.MustParsePrefix("192.0.2.10/24")}})
	if l := Direcciones(p, real, netip.MustParseAddr("192.0.2.10")); p != netip.MustParsePrefix("192.0.2.0/24") || len(l) != 253 || slices.Contains(l, netip.MustParseAddr("192.0.2.0")) || slices.Contains(l, netip.MustParseAddr("192.0.2.255")) {
		t.Fatal("en una /24, sin la de red ni la de difusión", p, len(l))
	}
}

// #11: con varias rutas por defecto, la de menor métrica; las VPN no son la red de la casa.
func TestRutaDeMenorMetricaSinVPN(t *testing.T) {
	r := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"wg0\t00000000\t00000000\t0001\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth0\t00000000\t0100A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"wlan0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"
	ifaces := []Interfaz{{Nombre: "wg0", Red: netip.MustParsePrefix("203.0.113.2/32")}, {Nombre: "eth0", Red: netip.MustParsePrefix("192.0.2.10/24")}, {Nombre: "wlan0", Red: netip.MustParsePrefix("198.51.100.10/24")}}
	if p, _, err := Subred(strings.NewReader(r), ifaces); err != nil || p != netip.MustParsePrefix("198.51.100.0/24") {
		t.Fatal(p, err)
	}
	for _, n := range []string{"wg0", "tun0", "tailscale0", "zt5u4yvqfl"} {
		if !Ignorada(n) {
			t.Error(n)
		}
	}
}

func TestNoBarreRedesDeContenedores(t *testing.T) {
	for _, n := range []string{"docker0", "podman0", "podman1", "br-0a1b2c", "veth12ab", "cni0", "cni-podman0"} {
		if !Ignorada(n) {
			t.Error(n)
		}
	}
	for _, n := range []string{"eth0", "enp3s0", "wlan0", "br0", "end0"} {
		if Ignorada(n) {
			t.Error("esta sí es de la casa:", n)
		}
	}
	solo := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\ndocker0\t00000000\t010011AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"
	if _, _, err := Subred(strings.NewReader(solo), []Interfaz{{Nombre: "docker0", Red: netip.MustParsePrefix("172.17.0.1/16")}}); err == nil {
		t.Fatal("si la ruta por defecto es de un contenedor, no se barre nada")
	}
	arp := "IP address       HW type     Flags       HW address            Mask     Device\n" +
		"192.0.2.1        0x1         0x2         00:00:5e:00:53:01     *        eth0\n" +
		"192.0.2.9        0x1         0x0         00:00:00:00:00:00     *        eth0\n" +
		"172.17.0.1       0x1         0x2         00:00:5e:00:53:02     *        docker0\n" +
		"192.0.2.30       0x1         0x2         00:00:5E:00:53:1E     *        eth0\n"
	l := LeerARP(strings.NewReader(arp))
	if len(l) != 2 || l[0] != (Equipo{IP: "192.0.2.1", MAC: "00:00:5e:00:53:01"}) || l[1].MAC != "00:00:5e:00:53:1e" {
		t.Fatal("solo las completas, de la casa, en minúsculas:", l)
	}
}

func TestNombresMDNS(t *testing.T) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true, Authoritative: true})
	b.EnableCompression()
	b.StartAnswers()
	n := func(s string) dnsmessage.Name { return dnsmessage.MustNewName(s) }
	h := func(s string, tipo dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: n(s), Type: tipo, Class: dnsmessage.ClassINET, TTL: 120}
	}
	b.PTRResource(h("_device-info._tcp.local.", dnsmessage.TypePTR), dnsmessage.PTRResource{PTR: n("Equipo 1._device-info._tcp.local.")})
	b.SRVResource(h("Equipo 1._device-info._tcp.local.", dnsmessage.TypeSRV), dnsmessage.SRVResource{Target: n("equipo-1.local."), Port: 0})
	b.AResource(h("equipo-1.local.", dnsmessage.TypeA), dnsmessage.AResource{A: [4]byte{192, 0, 2, 40}})
	b.AResource(h("impresora.local.", dnsmessage.TypeA), dnsmessage.AResource{A: [4]byte{192, 0, 2, 41}})
	m, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	r := map[string]string{}
	NombresMDNS(m, netip.MustParseAddr("192.0.2.40"), r)
	if r["192.0.2.40"] != "Equipo 1" || r["192.0.2.41"] != "" {
		t.Fatal("the instance name wins over the host's; only the sender's own IP gets a name (audit 0.3 E4):", r)
	}
	NombresMDNS(m, netip.MustParseAddr("192.0.2.41"), r)
	if r["192.0.2.41"] != "impresora" || r["192.0.2.40"] != "Equipo 1" {
		t.Fatal("without an instance, the host without .local:", r)
	}
	NombresMDNS([]byte("basura"), netip.MustParseAddr("192.0.2.40"), r) // does not panic
}

// Audit 0.3 E1: a truncated record used to leave the parser looping forever. Now the whole packet is dropped, and a packet with
// too many records is cut off.
func TestMDNSCortadoNoSeCuelga(t *testing.T) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true})
	b.StartAnswers()
	h := dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("equipo-1.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 120}
	b.AResource(h, dnsmessage.AResource{A: [4]byte{192, 0, 2, 40}})
	b.AResource(h, dnsmessage.AResource{A: [4]byte{192, 0, 2, 40}})
	m, _ := b.Finish()
	listo := make(chan map[string]string, 1)
	go func() {
		r := map[string]string{}
		NombresMDNS(m[:len(m)-2], netip.MustParseAddr("192.0.2.40"), r) // the last A record, 2 bytes short
		listo <- r
	}()
	select {
	case r := <-listo:
		if len(r) != 0 {
			t.Fatal("a broken packet names nobody:", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the parser hangs on a truncated record")
	}

	muchos := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true})
	muchos.StartAnswers()
	for i := range maxRegistros + 10 {
		muchos.AResource(dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(fmt.Sprintf("h%d.local.", i)), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
			dnsmessage.AResource{A: [4]byte{192, 0, 2, 40}})
	}
	m, _ = muchos.Finish()
	r := map[string]string{}
	if n := NombresMDNS(m, netip.MustParseAddr("192.0.2.40"), r); r["192.0.2.40"] == "" || n != maxRegistros {
		t.Fatal("at most maxRegistros records per packet:", n, r)
	}
}

func TestRespondeTonatiuhLocal(t *testing.T) {
	q := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	q.StartQuestions()
	q.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("tonatiuh.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	pide, _ := q.Finish()
	r, ok := Responder(pide, "tonatiuh.local", netip.MustParseAddr("192.0.2.61"))
	if !ok {
		t.Fatal("no contestó")
	}
	var p dnsmessage.Parser
	if _, err := p.Start(r); err != nil {
		t.Fatal(err)
	}
	p.SkipAllQuestions()
	a, err := p.Answer()
	if err != nil || a.Body.(*dnsmessage.AResource).A != [4]byte{192, 0, 2, 61} {
		t.Fatal(a, err)
	}
	q = dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	q.StartQuestions()
	q.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("otro.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	pide, _ = q.Finish()
	if _, ok := Responder(pide, "tonatiuh.local", netip.MustParseAddr("192.0.2.61")); ok {
		t.Fatal("solo su nombre")
	}
}

func TestSSDP(t *testing.T) {
	if ip, ok := DeSSDP([]byte("HTTP/1.1 200 OK\r\nLOCATION: http://192.0.2.50:1400/xml/device_description.xml\r\nST: ssdp:all\r\n\r\n")); !ok || ip != "192.0.2.50" {
		t.Fatal(ip, ok)
	}
	if _, ok := DeSSDP([]byte("NOTIFY * HTTP/1.1\r\n\r\n")); ok {
		t.Fatal()
	}
}

// 0.2: la puerta de enlace de la ruta por defecto de menor métrica, por una interfaz de la casa; sin ella, nada.
func TestPuertaDeEnlace(t *testing.T) {
	r := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"docker0\t00000000\t010011AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"wlan0\t00000000\t016433C6\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"eth0\t00000000\t010200C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"
	if p, ok := Puerta(strings.NewReader(r)); !ok || p != netip.MustParseAddr("192.0.2.1") {
		t.Fatal(p, ok)
	}
	if _, ok := Puerta(strings.NewReader("eth0\t0002000C\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n")); ok {
		t.Fatal("sin ruta por defecto")
	}
	if _, ok := Puerta(strings.NewReader("eth0\t00000000\t00000000\t0001\t0\t0\t0\t00000000\t0\t0\t0\n")); ok {
		t.Fatal("una ruta por defecto sin puerta (punto a punto)")
	}
}

// Audit 0.3: anunciar did work for every mDNS packet on the LAN (it reread the routes and interfaces each time) and answered without
// a limit. Now: only questions for our name are looked at, the address is cached a minute, and at most one answer per second
// (RFC 6762 §6).
func TestContestadorConRitmo(t *testing.T) {
	q := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	q.StartQuestions()
	q.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("tonatiuh.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	pide, _ := q.Finish()
	o := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	o.StartQuestions()
	o.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("otro.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET})
	otro, _ := o.Finish()
	ahora, buscadas := time.Unix(1_800_000_000, 0), 0
	c := &Contestador{Nombre: "tonatiuh.local", Ahora: func() time.Time { return ahora },
		IP: func() (netip.Addr, error) { buscadas++; return netip.MustParseAddr("192.0.2.61"), nil }}
	for range 1000 {
		if _, ok := c.Contestar(otro); ok {
			t.Fatal("answered a question for another name")
		}
	}
	if buscadas != 0 {
		t.Fatal("looked up the address for packets that aren't for us:", buscadas)
	}
	n := 0
	for range 100 {
		if _, ok := c.Contestar(pide); ok {
			n++
		}
	}
	if n != 1 || buscadas != 1 {
		t.Fatal("one answer per second, one lookup:", n, buscadas)
	}
	ahora = ahora.Add(1100 * time.Millisecond)
	if _, ok := c.Contestar(pide); !ok || buscadas != 1 {
		t.Fatal("a second later it answers again, with the cached address:", buscadas)
	}
	ahora = ahora.Add(2 * time.Minute)
	if r, ok := c.Contestar(pide); !ok || buscadas != 2 || len(r) == 0 {
		t.Fatal("the address is looked up again after a minute:", buscadas)
	}
}
