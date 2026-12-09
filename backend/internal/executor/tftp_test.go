package executor

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

var local = netip.MustParseAddr("127.0.0.1")

// mandar hace de switch: WRQ y bloques; repite cada bloque para probar duplicados.
func send(t *testing.T, port int, name string, data []byte, duplicates bool) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Error(err)
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	a := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	c.WriteToUDP(append([]byte{0, opWRQ}, name+"\x00octet\x00"...), a)
	buf := make([]byte, 600)
	for n := uint16(0); ; n++ {
		for { // espera el acuse n
			k, de, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if buf[1] == opERROR {
				return
			}
			if k == 4 && buf[1] == opACK && binary.BigEndian.Uint16(buf[2:]) == n {
				a = de
				break
			}
		}
		if int(n)*blk > len(data) {
			return
		}
		part := data[int(n)*blk : min(len(data), int(n+1)*blk)]
		p := append(binary.BigEndian.AppendUint16([]byte{0, opDATA}, n+1), part...)
		c.WriteToUDP(p, a)
		if duplicates {
			c.WriteToUDP(p, a)
		}
		if len(part) < blk {
			c.ReadFromUDP(buf)
			return
		}
	}
}

func receive(t *testing.T, data []byte, name, origin string, d time.Duration) ([]byte, error) {
	t.Helper()
	r, err := openReceiver(netip.AddrPortFrom(local, 0), netip.MustParseAddr(origin), "secreto")
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeFn()
	c, end := context.WithTimeout(ctx, d)
	defer end()
	go send(t, r.with.LocalAddr().(*net.UDPAddr).Port, name, data, true)
	return r.wait(c)
}

func TestTftp(t *testing.T) {
	for _, n := range []int{0, 1, 511, 512, 513, 5000} {
		x := bytes.Repeat([]byte{'a'}, n)
		d, err := receive(t, x, "secreto", "127.0.0.1", 5*time.Second)
		if err != nil || !bytes.Equal(d, x) {
			t.Fatal(n, len(d), err)
		}
	}
	if _, err := receive(t, []byte("x"), "otro", "127.0.0.1", 300*time.Millisecond); err == nil {
		t.Fatal("aceptó otro nombre")
	}
	if _, err := receive(t, []byte("x"), "secreto", "192.0.2.1", 300*time.Millisecond); err == nil {
		t.Fatal("aceptó otra IP")
	}
	if _, err := receive(t, make([]byte, maxConfig+1), "secreto", "127.0.0.1", 20*time.Second); err == nil || !strings.Contains(err.Error(), "grande") {
		t.Fatal(err)
	}
}

func TestCopyByServer(t *testing.T) {
	b := newBench(t)
	s, err := net.ListenPacket("udp4", "127.0.0.1:0") // un puerto libre para el receptor
	if err != nil {
		t.Fatal(err)
	}
	port := s.LocalAddr().(*net.UDPAddr).Port
	s.Close()
	row := map[string]any{}
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if p := strings.SplitN(strings.TrimPrefix(e.OID, archiveOid+"."), ".", 2); len(p) == 2 {
			row[p[0]] = e.Value
			if p[0] == "14" && e.Value == 4 {
				if row["5"] != fakeagent.IP("127.0.0.1") || row["2"] != 1 {
					t.Errorf("%v", row)
				}
				go send(t, port, row["6"].(string), []byte("hostname EJ "+map[any]string{3: "arranque", 4: "corriendo"}[row["3"]]+"\nend\n"), false)
			}
		}
		return false, nil
	})
	c := &Copier{Actions: b.a, E: b.client, Switch: local, Listen: netip.AddrPortFrom(local, uint16(port)), Own: local, Published: true}
	rpath := filepath.Join(t.TempDir(), "e.sock")
	l, err := signing.Listen(rpath)
	if err != nil {
		t.Fatal(err)
	}
	key := signing.Key("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: signing.Require(key, time.Now, Server(b.a.guard, b.a, c, &Light{}, nil))}
	go srv.Serve(l)
	defer srv.Close()
	cl := signing.NewClient(rpath, key)
	for _, which := range []string{orders.Running, orders.Start} {
		var d []byte
		if err := cl.Request(ctx, "POST", "/config/"+which, nil, &d); err != nil || !strings.Contains(string(d), which) {
			t.Fatal(string(d), err)
		}
		if w := b.ag.Writes(); w[len(w)-1].Value != 6 {
			t.Fatal("la fila de la copia no se destruyó")
		}
	}
	if r := strings.Join(b.a.readItem.lines, " "); !strings.Contains(r, "corriendo") || strings.Contains(r, "arranque") {
		t.Error("para decidir vale lo que corre:", r)
	}
	if err := cl.Request(ctx, "POST", "/config/otra", nil, nil); code(err) != 400 {
		t.Fatal(err)
	}
	if err := cl.Request(ctx, "POST", "/pin", orders.PIN{PIN: pin}, nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Request(ctx, "POST", "/pin", orders.PIN{PIN: "1"}, nil); code(err) != 401 {
		t.Fatal(err)
	}
	p := "Gi0/5"
	or := orders.Action{ID: ids.New(), Action: "apagar", Port: &p, PIN: pin, Origin: lan}
	var e orders.State
	if err := cl.Request(ctx, "POST", "/acciones", or, &e); err != nil || e.Phase != orders.InProgress {
		t.Fatal(e, err)
	}
	b.a.Wait()
	if err := cl.Request(ctx, "GET", "/acciones/"+or.ID, nil, &e); err != nil || e.Phase != orders.Done {
		t.Fatal(e, err)
	}
	var d []orders.Available
	if err := cl.Request(ctx, "GET", "/disponibles", nil, &d); err != nil || len(d) == 0 {
		t.Fatal(err)
	}
	var pr map[string]orders.Protected
	if err := cl.Request(ctx, "GET", "/protegidos", nil, &pr); err != nil || len(pr["Gi0/7"].Blocks) != 6 {
		t.Fatal(pr, err)
	}
}

// Sin un TFTP propio al que llegue el switch, pedirle la copia la mandaría al receptor de otro: no se le escribe nada.
func TestWithoutOwnTftpNotAsksNothing(t *testing.T) {
	b := newBench(t)
	c := &Copier{E: b.client, Switch: local, Listen: netip.MustParseAddrPort("127.0.0.1:6969"), Own: local}
	n := len(b.ag.Writes())
	for _, which := range []string{orders.Running, orders.Start} {
		if _, err := c.Copy(ctx, which); fault.De(err) == nil || fault.De(err).Code != "sin_tftp" || fault.De(err).Message != "Todavía no se puede leer lo que corre ahora: la app anterior usa el puerto de copias. Puedes comparar respaldos guardados." || fault.De(err).HTTP != 503 {
			t.Fatal(err)
		}
	}
	if len(b.ag.Writes()) != n {
		t.Fatal("se le escribió al switch")
	}
	w := httptest.NewRecorder()
	Server(b.a.guard, b.a, c, &Light{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "sin_tftp") {
		t.Fatal(w.Code, w.Body)
	}
	c.Published = true
	w = httptest.NewRecorder()
	Server(b.a.guard, b.a, c, &Light{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code >= 300 {
		t.Fatal(w.Code, w.Body)
	}
	c.Published, c.Listen = false, netip.MustParseAddrPort("0.0.0.0:69") // escucha él mismo en el 69
	if err := c.Ready(); err != nil {
		t.Fatal(err)
	}
}

// Mutación tftp.go: durante la transferencia solo vale el DATA del mismo que mandó el WRQ. Lo recibido alimenta lo que corre en el
// switch, con lo que se deciden los planes.
func TestTftpOnlyOfThatStarted(t *testing.T) {
	r, err := openReceiver(netip.AddrPortFrom(local, 0), local, "secreto")
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeFn()
	c, end := context.WithTimeout(ctx, 5*time.Second)
	defer end()
	go func() {
		sw, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Error(err)
			return
		}
		defer sw.Close()
		other, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) // misma IP, otro puerto
		if err != nil {
			t.Error(err)
			return
		}
		defer other.Close()
		sw.SetDeadline(time.Now().Add(5 * time.Second))
		sw.WriteToUDP(append([]byte{0, opWRQ}, "secreto\x00octet\x00"...), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: r.with.LocalAddr().(*net.UDPAddr).Port})
		buf := make([]byte, 600)
		_, a, err := sw.ReadFromUDP(buf) // ACK 0, desde el puerto de la transferencia
		if err != nil {
			t.Error(err)
			return
		}
		other.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "metido"...), a)
		time.Sleep(200 * time.Millisecond)
		sw.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "bueno"...), a)
		sw.ReadFromUDP(buf)
	}()
	d, err := r.wait(c)
	if err != nil || string(d) != "bueno" || r.ignored != 1 { // audit 0.3: what is ignored is counted
		t.Fatalf("%q %v %d", d, err, r.ignored)
	}
}
