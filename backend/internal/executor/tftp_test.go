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

// send plays the switch: WRQ and blocks; it repeats every block to test duplicates.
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
		for { // wait for ack n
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
	r, err := openReceiver(netip.AddrPortFrom(local, 0), netip.MustParseAddr(origin), "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeFn()
	c, end := context.WithTimeout(ctx, d)
	defer end()
	go send(t, r.con.LocalAddr().(*net.UDPAddr).Port, name, data, true)
	return r.wait(c)
}

func TestTftp(t *testing.T) {
	for _, n := range []int{0, 1, 511, 512, 513, 5000} {
		x := bytes.Repeat([]byte{'a'}, n)
		d, err := receive(t, x, "secret", "127.0.0.1", 5*time.Second)
		if err != nil || !bytes.Equal(d, x) {
			t.Fatal(n, len(d), err)
		}
	}
	if _, err := receive(t, []byte("x"), "other", "127.0.0.1", 300*time.Millisecond); err == nil {
		t.Fatal("accepted another name")
	}
	if _, err := receive(t, []byte("x"), "secret", "192.0.2.1", 300*time.Millisecond); err == nil {
		t.Fatal("accepted another IP")
	}
	if _, err := receive(t, make([]byte, maxConfig+1), "secret", "127.0.0.1", 20*time.Second); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatal(err)
	}
}

func TestCopyByServer(t *testing.T) {
	b := newBench(t)
	s, err := net.ListenPacket("udp4", "127.0.0.1:0") // a free port for the receiver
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
				go send(t, port, row["6"].(string), []byte("hostname EJ "+map[any]string{3: "startup", 4: "running"}[row["3"]]+"\nend\n"), false)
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
			t.Fatal("the copy row was not destroyed")
		}
	}
	if r := strings.Join(b.a.readItem.lines, " "); !strings.Contains(r, "running") || strings.Contains(r, "startup") {
		t.Error("what runs is what counts for deciding:", r)
	}
	if err := cl.Request(ctx, "POST", "/config/other", nil, nil); code(err) != 400 {
		t.Fatal(err)
	}
	if err := cl.Request(ctx, "POST", "/pin", orders.PIN{PIN: pin}, nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Request(ctx, "POST", "/pin", orders.PIN{PIN: "1"}, nil); code(err) != 401 {
		t.Fatal(err)
	}
	p := "Gi0/5"
	o := orders.Action{ID: ids.New(), Action: "off", Port: &p, PIN: pin, Origin: lan}
	var e orders.State
	if err := cl.Request(ctx, "POST", "/actions", o, &e); err != nil || e.Phase != orders.InProgress {
		t.Fatal(e, err)
	}
	b.a.Wait()
	if err := cl.Request(ctx, "GET", "/actions/"+o.ID, nil, &e); err != nil || e.Phase != orders.Done {
		t.Fatal(e, err)
	}
	var d []orders.Available
	if err := cl.Request(ctx, "GET", "/available", nil, &d); err != nil || len(d) == 0 {
		t.Fatal(err)
	}
	var pr map[string]orders.Protected
	if err := cl.Request(ctx, "GET", "/protected", nil, &pr); err != nil || len(pr["Gi0/7"].Blocks) != 6 {
		t.Fatal(pr, err)
	}
}

// Without its own TFTP the switch can reach, asking for the copy would send it to someone else's receiver: nothing is written to it.
func TestWithoutOwnTftpNotAsksNothing(t *testing.T) {
	b := newBench(t)
	c := &Copier{E: b.client, Switch: local, Listen: netip.MustParseAddrPort("127.0.0.1:6969"), Own: local}
	n := len(b.ag.Writes())
	for _, which := range []string{orders.Running, orders.Start} {
		if _, err := c.Copy(ctx, which); fault.From(err) == nil || fault.From(err).Code != "no_tftp" || fault.From(err).Message != "The running configuration can't be read yet: the previous app is using the backup port. You can compare stored backups." || fault.From(err).HTTP != 503 {
			t.Fatal(err)
		}
	}
	if len(b.ag.Writes()) != n {
		t.Fatal("the switch was written to")
	}
	w := httptest.NewRecorder()
	Server(b.a.guard, b.a, c, &Light{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "no_tftp") {
		t.Fatal(w.Code, w.Body)
	}
	c.Published = true
	w = httptest.NewRecorder()
	Server(b.a.guard, b.a, c, &Light{}, nil).ServeHTTP(w, httptest.NewRequest("GET", "/config", nil))
	if w.Code >= 300 {
		t.Fatal(w.Code, w.Body)
	}
	c.Published, c.Listen = false, netip.MustParseAddrPort("0.0.0.0:69") // it listens on 69 itself
	if err := c.Ready(); err != nil {
		t.Fatal(err)
	}
}

// Mutation of tftp.go: during the transfer only DATA from whoever sent the WRQ counts. What is received feeds what runs on the
// switch, which plans are decided with.
func TestTftpOnlyOfThatStarted(t *testing.T) {
	r, err := openReceiver(netip.AddrPortFrom(local, 0), local, "secret")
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
		other, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) // same IP, another port
		if err != nil {
			t.Error(err)
			return
		}
		defer other.Close()
		sw.SetDeadline(time.Now().Add(5 * time.Second))
		sw.WriteToUDP(append([]byte{0, opWRQ}, "secret\x00octet\x00"...), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: r.con.LocalAddr().(*net.UDPAddr).Port})
		buf := make([]byte, 600)
		_, a, err := sw.ReadFromUDP(buf) // ACK 0, from the transfer port
		if err != nil {
			t.Error(err)
			return
		}
		other.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "injected"...), a)
		time.Sleep(200 * time.Millisecond)
		sw.WriteToUDP(append([]byte{0, opDATA, 0, 1}, "good"...), a)
		sw.ReadFromUDP(buf)
	}()
	d, err := r.wait(c)
	if err != nil || string(d) != "good" || r.ignored != 1 { // audit 0.3: what is ignored is counted
		t.Fatalf("%q %v %d", d, err, r.ignored)
	}
}
