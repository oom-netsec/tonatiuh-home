package wsd

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

var ctx = context.Background()

// camaraFalsa contesta a un Probe NetworkVideoTransmitter con su ProbeMatch, desde su IP y hacia el puerto del que llegó.
func fakeCamera(t *testing.T, xaddr, reach string) string {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		b := make([]byte, 4096)
		for {
			n, de, err := c.ReadFromUDP(b)
			if err != nil {
				return
			}
			if !strings.Contains(string(b[:n]), "NetworkVideoTransmitter") {
				continue
			}
			c.WriteToUDP([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"><s:Body><d:ProbeMatches><d:ProbeMatch><d:Types>dn:NetworkVideoTransmitter</d:Types><d:Scopes>`+reach+`</d:Scopes><d:XAddrs>`+xaddr+`</d:XAddrs></d:ProbeMatch></d:ProbeMatches></s:Body></s:Envelope>`), de)
		}
	}()
	return c.LocalAddr().String()
}

func TestAskAndWrite(t *testing.T) {
	a := fakeCamera(t, "http://127.0.0.1:8080/onvif/device_service http://[fe80::1]/onvif", "onvif://www.onvif.org/name/Camara%20patio onvif://www.onvif.org/hardware/IPC-EJ onvif://www.onvif.org/type/video_encoder")
	b := fakeCamera(t, "http://192.0.2.99/onvif/device_service", "onvif://www.onvif.org/name/Otra") // anuncia otra IP: vale la de donde contestó, con el puerto de siempre
	_ = b
	destination := netip.MustParseAddrPort(a)
	r, err := Ask(ctx, Options{LAN: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, Destination: []netip.AddrPort{destination, netip.MustParseAddrPort(b)}, Wait: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cameras) != 1 || r.Cameras[0].IP != "127.0.0.1" || r.Asked.IsZero() { // las dos contestan desde 127.0.0.1: es la misma
		t.Fatalf("%+v", r)
	}
	x := r.Cameras[0]
	if x.Name == "" || x.Port == 0 {
		t.Fatalf("%+v", x)
	}
	// fuera de la LAN no cuenta
	r, err = Ask(ctx, Options{LAN: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, Destination: []netip.AddrPort{destination}, Wait: 200 * time.Millisecond})
	if err != nil || len(r.Cameras) != 0 || r.Asked.IsZero() {
		t.Fatalf("%+v %v", r, err)
	}
	d := t.TempDir()
	if err := Write(d, r); err != nil {
		t.Fatal(err)
	}
	l, err := Read(d)
	if err != nil || !l.Asked.Equal(r.Asked) || len(l.Cameras) != 0 {
		t.Fatal(l, err)
	}
	if m, _ := filepath.Glob(filepath.Join(d, ".*")); len(m) != 0 {
		t.Error("quedó un temporal", m)
	}
	if _, err := Read(t.TempDir()); !os.IsNotExist(err) {
		t.Error("sin archivo, no existe:", err)
	}
}

func TestUnderstand(t *testing.T) {
	m, ok := understand([]byte(`<s:Envelope><s:Body><d:ProbeMatches><d:ProbeMatch><d:Scopes> onvif://www.onvif.org/name/Camara%20patio
	onvif://www.onvif.org/hardware/IPC-EJ </d:Scopes><d:XAddrs>http://192.0.2.40:8000/onvif/device_service</d:XAddrs></d:ProbeMatch></d:ProbeMatches></s:Body></s:Envelope>`), netip.MustParseAddr("192.0.2.40"))
	if !ok || m.Name != "Camara patio" || m.Hardware != "IPC-EJ" || m.Port != 8000 {
		t.Fatalf("%+v", m)
	}
	m, ok = understand([]byte(`<s:Envelope><s:Body><d:ProbeMatches><d:ProbeMatch><d:XAddrs>http://192.0.2.99/x</d:XAddrs></d:ProbeMatch></d:ProbeMatches></s:Body></s:Envelope>`), netip.MustParseAddr("192.0.2.40"))
	if !ok || m.Port != 80 { // anuncia otra dirección: vale de donde contestó, con el puerto de siempre
		t.Fatalf("%+v", m)
	}
	if _, ok := understand([]byte(`no es xml`), netip.MustParseAddr("192.0.2.40")); ok {
		t.Error("unreadable")
	}
}

func TestCleanByRunes(t *testing.T) {
	if s := clean(strings.Repeat("ñ", 100)); !utf8.ValidString(s) || utf8.RuneCountInString(s) != 64 {
		t.Error(len(s))
	}
}

// v0.1.0 en la Pi: el descubridor (otro usuario) escribe y el recolector lo lee por grupo. CreateTemp lo dejaba en 0600 y «descubrir»
// salía vacío en cualquier instalación. Una prueba sin root no puede cambiar de uid: se comprueba el modo, y que no lo cambie el umask.
func TestWrittenReadsGroup(t *testing.T) {
	d := t.TempDir()
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	if err := Write(d, Result{Cameras: []Camera{}}); err != nil {
		t.Fatal(err)
	}
	i, err := os.Stat(filepath.Join(d, File))
	if err != nil || i.Mode().Perm() != 0o640 {
		t.Fatal(i.Mode(), err)
	}
}
