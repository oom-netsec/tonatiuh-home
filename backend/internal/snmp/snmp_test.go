package snmp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/snmp/fakeagent"
)

var ctx = context.Background()

func client(t *testing.T, a *fakeagent.Agent, priv string) *Client {
	t.Helper()
	c, err := New(Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: "x", Wait: 300 * time.Millisecond})
	if err == nil {
		t.Fatal("accepted a short key")
	}
	c, err = New(Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: "clave-priv-prueba", Wait: 300 * time.Millisecond, MaxRows: 300})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestReadWalkWrite(t *testing.T) {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(12345678901), ".1.3.6.1.9.1.1": "\x02\x00\x5e\x00\x00\x01", ".1.3.6.1.9.2.1": "outside"}
	for i := range 60 {
		v[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.7.%d", 10101+i)] = 1
	}
	a := fakeagent.New(t, v)
	c := client(t, a, "")
	x, err := c.Read(ctx, ".1.3.6.1.2.1.1.3.0")
	if err != nil || !x.IsNum || x.Num != 12345678901 {
		t.Fatalf("%+v %v", x, err)
	}
	m, err := c.Table(ctx, ".1.3.6.1.2.1.2.2.1.7")
	if err != nil || len(m) != 60 || m["10101"].Num != 1 {
		t.Fatalf("%d %v", len(m), err)
	}
	if m, err = c.Table(ctx, ".1.3.6.1.9.1"); err != nil || len(m) != 1 || m["1"].Text != "\x02\x00\x5e\x00\x00\x01" {
		t.Fatalf("%v %v", m, err)
	}
	if m, err = c.Table(ctx, ".1.3.6.1.99"); err != nil || len(m) != 0 {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := c.Read(ctx, ".1.3.6.1.99.1"); err == nil {
		t.Fatal("read what is not there")
	}
	if err := c.Write(ctx, Change{".1.3.6.1.2.1.2.2.1.7.10101", 2}, Change{".1.3.6.1.9.3", "hola"}, Change{".1.3.6.1.9.4", IP("192.0.2.1")}); err != nil {
		t.Fatal(err)
	}
	if a.Value(".1.3.6.1.2.1.2.2.1.7.10101") != 2 || a.Value(".1.3.6.1.9.3") != "hola" || a.Value(".1.3.6.1.9.4") != fakeagent.IP("192.0.2.1") {
		t.Fatalf("%v", a.Writes())
	}
	a.React(func(map[string]any, fakeagent.Write) (bool, error) { return false, errors.New("no") })
	if err := c.Write(ctx, Change{".1.3.6.1.9.3", "x"}); err == nil || !strings.Contains(err.Error(), "rejected") || a.Value(".1.3.6.1.9.3") != "hola" {
		t.Fatal(err)
	}
}

func TestLimitOfRowsAndBadKey(t *testing.T) {
	v := map[string]any{}
	for i := range 400 {
		v[fmt.Sprintf(".1.3.6.1.5.%d", i+1)] = i
	}
	a := fakeagent.New(t, v)
	if _, err := client(t, a, "").Table(ctx, ".1.3.6.1.5"); err == nil {
		t.Fatal("a huge table must not fill memory")
	}
	bad, err := New(Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: "otra-clave-mala", Priv: fakeagent.Priv, Wait: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer bad.Close()
	if _, err := bad.Read(ctx, ".1.3.6.1.5.1"); err == nil || strings.Contains(err.Error(), "otra-clave") {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client(t, a, "").Read(c, ".1.3.6.1.5.1"); err == nil {
		t.Fatal("ignored the cancellation")
	}
}

// Minor: a SET without an answer is not resent. On save and on the backup, the second would land on the row already made and say
// «rejected» although it did save; «unknown» is better.
func TestASetNotRepeats(t *testing.T) {
	a := fakeagent.New(t, map[string]any{".1.3.6.1.2.1.1.5.0": "x"})
	a.React(func(map[string]any, fakeagent.Write) (bool, error) { return true, nil }) // receives it and does not answer
	c := client(t, a, fakeagent.Priv)
	if err := c.Write(ctx, Change{OID: ".1.3.6.1.2.1.1.5.0", Value: "y"}); err == nil {
		t.Fatal("no answer is not success")
	}
	if n := len(a.Writes()); n != 1 {
		t.Fatal("the SET arrived", n, "times")
	}
}

// v2c with a community: reads the same; the client never writes with it, and a wrong community is a timeout, not an empty table.
func TestV2c(t *testing.T) {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(4200)}
	for i := range 40 {
		v[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.8.%d", 1+i)] = 1
	}
	a := fakeagent.New(t, v)
	a.SetCommunity("made-up-community")
	if _, err := New(Config{Host: "127.0.0.1", Community: "short"}); err == nil {
		t.Fatal("accepted a short community")
	}
	c, err := New(Config{Host: "127.0.0.1", Port: a.Port, Community: "made-up-community", Wait: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if x, err := c.Read(ctx, ".1.3.6.1.2.1.1.3.0"); err != nil || x.Num != 4200 {
		t.Fatalf("%+v %v", x, err)
	}
	if tb, err := c.Table(ctx, ".1.3.6.1.2.1.2.2.1.8"); err != nil || len(tb) != 40 {
		t.Fatal(len(tb), err)
	}
	if err := c.Write(ctx, Change{OID: ".1.3.6.1.2.1.2.2.1.7.1", Value: 2}); err == nil || len(a.Writes()) != 0 {
		t.Fatal("v2c is read only", err)
	}
	bad, _ := New(Config{Host: "127.0.0.1", Port: a.Port, Community: "another-community", Wait: 200 * time.Millisecond})
	t.Cleanup(bad.Close)
	if _, err := bad.Table(ctx, ".1.3.6.1.2.1.2.2.1.8"); err == nil {
		t.Fatal("wrong community: error")
	}
}

// v3 with DES privacy, only when asked for (some switches have no AES); AES against a DES agent reads nothing.
func TestV3DES(t *testing.T) {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(7)}
	a := fakeagent.NewWith(t, v, fakeagent.Options{DES: true})
	des, err := New(Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: fakeagent.Priv, DES: true, Wait: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(des.Close)
	if x, err := des.Read(ctx, ".1.3.6.1.2.1.1.3.0"); err != nil || x.Num != 7 {
		t.Fatal(x, err)
	}
	aes, _ := New(Config{Host: "127.0.0.1", Port: a.Port, User: fakeagent.User, Auth: fakeagent.Auth, Priv: fakeagent.Priv, Wait: 200 * time.Millisecond})
	t.Cleanup(aes.Close)
	if _, err := aes.Read(ctx, ".1.3.6.1.2.1.1.3.0"); err == nil {
		t.Fatal("AES is not DES")
	}
}

// Audit 0.4 (C23): a v2c client never writes: it refuses before sending anything.
func TestV2cNeverWrites(t *testing.T) {
	a := fakeagent.New(t, map[string]any{".1.3.6.1.9.3": "before"})
	a.SetCommunity("made-up-community")
	c, err := New(Config{Host: "127.0.0.1", Port: a.Port, Community: "made-up-community", Wait: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Write(ctx, Change{".1.3.6.1.9.3", "x"}); err == nil || !strings.Contains(err.Error(), "only for reading") || len(a.Writes()) != 0 {
		t.Fatal(err, a.Writes())
	}
}
