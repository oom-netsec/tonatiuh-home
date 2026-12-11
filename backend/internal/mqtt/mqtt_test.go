package mqtt

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/mqtt/fakebroker"
)

func listen(t *testing.T, b *fakebroker.Broker) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go b.Serve(l)
	return l.Addr().String()
}

func TestSubscribesAndReads(t *testing.T) {
	length := strings.Repeat("x", 70_000)
	b := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		fakebroker.Publish(c, "a/b", `{"x":1}`)
		fakebroker.Publish(c, "a/c", length)
	}}
	ctx, end := context.WithCancel(context.Background())
	defer end()
	c, err := Connect(ctx, Options{Dir: listen(t, b), ClientID: "yo", User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Subscribe("a/#"); err != nil {
		t.Fatal(err)
	}
	n := 0
	err = c.Read(func(topic string, d []byte) {
		n++
		if n == 1 && (topic != "a/b" || string(d) != `{"x":1}`) || n == 2 && string(d) != length {
			t.Errorf("%s %d", topic, len(d))
		}
		if n == 2 {
			end() // close through the context
		}
	})
	if err == nil || n != 2 {
		t.Fatal(n, err)
	}
	b.View(func() {
		if b.User != "u" || b.Password != "p" || b.Topics[0] != "a/#" {
			t.Errorf("%+v", b.Topics)
		}
	})
}

func TestRejections(t *testing.T) {
	for _, code := range []byte{4, 5} {
		_, err := Connect(context.Background(), Options{Dir: listen(t, &fakebroker.Broker{Code: code}), User: "u", Password: "muy-secreta"})
		if !errors.Is(err, ErrRejected) || strings.Contains(err.Error(), "secreta") {
			t.Fatal(err)
		}
	}
	c, err := Connect(context.Background(), Options{Dir: listen(t, &fakebroker.Broker{DenyTopics: true})})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Subscribe("x"); !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "x") { // audit 0.4 (M3): said at once, naming the topic
		t.Fatal(err)
	}
}

func FuzzPackage(f *testing.F) {
	f.Add([]byte{0x30, 5, 0, 1, 'a', 'b', 'c'})
	f.Add([]byte{0x30, 0xff, 0xff, 0xff, 0xff, 0x7f})
	f.Add([]byte{0x90, 0})
	f.Fuzz(func(t *testing.T, d []byte) {
		a, b := net.Pipe()
		go func() { a.SetDeadline(time.Now().Add(time.Second)); a.Write(d); a.Close() }()
		go io.Copy(io.Discard, a)
		c := newFor(b)
		_ = c.Read(func(string, []byte) {})
		c.Close()
	})
}
