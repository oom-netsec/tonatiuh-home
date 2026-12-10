package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/orders"
)

const brand = "Tonatiuh-0197a000"

func bench(t *testing.T) (*fakeewc.Controller, Config) {
	t.Helper()
	e, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	d := t.TempDir()
	e.Secrets(t, d, "[]")
	return e, Config{Address: e.Dir, Folder: d}
}

func open(t *testing.T, c Config) *Session {
	t.Helper()
	s, err := Open(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestOutboundAndRound(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	if l, err := s.Read(t.Context()); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if err := s.BlockClient(t.Context(), "00:00:5e:00:53:09", brand); err != nil {
		t.Fatal(err)
	}
	e.Set("0000.5e00.530a", fakeewc.Row{Reason: "Wrong PSK", Subtracts: "58"})
	e.Set("0000.5e00.530b", fakeewc.Row{Description: "Neighbor", Reason: "Manually excluded", Subtracts: "N/A"})
	e.Set("0000.5e00.530c", fakeewc.Row{Reason: "Quién sabe", Subtracts: "quizá"})
	l, err := s.Read(t.Context())
	m := map[string]orders.Excluded{}
	for _, x := range l {
		m[x.MAC] = x
	}
	want := map[string]orders.Excluded{
		"00:00:5e:00:53:09": {MAC: "00:00:5e:00:53:09", Type: orders.HandToWifi, Brand: brand},
		"00:00:5e:00:53:0a": {MAC: "00:00:5e:00:53:0a", Type: orders.ControllerWifi},
		"00:00:5e:00:53:0b": {MAC: "00:00:5e:00:53:0b", Type: orders.HandToWifi, Brand: "Neighbor"},
		"00:00:5e:00:53:0c": {MAC: "00:00:5e:00:53:0c", Type: orders.NotKnowsWifi},
	}
	if err != nil || !reflect.DeepEqual(m, want) {
		t.Fatalf("%v\n%+v", err, m)
	}
	if err := errors.Join(s.Eject(t.Context(), "00:00:5e:00:53:09"), s.Unblock(t.Context(), "00:00:5e:00:53:09")); err != nil {
		t.Fatal(err)
	}
	if _, continues := e.List()["0000.5e00.5309"]; continues {
		t.Error("still on the list")
	}
	allowed := map[string]bool{"terminal length 0": true, "configure terminal": true, "end": true, "show wireless exclusionlist": true, "wireless exclusionlist 0000.5e00.5309 description " + brand: true,
		"no wireless exclusionlist 0000.5e00.5309": true, "wireless client mac-address 0000.5e00.5309 deauthenticate": true}
	e.Con(func(e *fakeewc.Controller) {
		for _, d := range e.Said {
			if !allowed[d] {
				t.Errorf("sent %q", d)
			}
		}
	})
}

// The fingerprint is checked before authenticating: another device is not even shown the key.
func TestFingerprint(t *testing.T) {
	e, c := bench(t)
	fakeewc.Write(t, c.Folder, FingerprintFile, "SHA256:"+strings.Repeat("A", 43)+"\n")
	if _, err := Open(t.Context(), c); !errors.Is(err, ErrFingerprint) {
		t.Fatal(err)
	}
	e.Con(func(e *fakeewc.Controller) {
		if e.Entered != 0 || len(e.Said) != 0 {
			t.Error("signed in or sent something", e.Entered, e.Said)
		}
	})
}

func TestKeyAndConnection(t *testing.T) {
	e, c := bench(t)
	e.Con(func(e *fakeewc.Controller) { e.Key = nil })
	if _, err := Open(t.Context(), c); !errors.Is(err, ErrKey) {
		t.Error(err)
	}
	e.Close()
	if _, err := Open(t.Context(), c); !errors.Is(err, ErrNotAnswers) {
		t.Error(err)
	}
	if err := os.Chmod(filepath.Join(c.Folder, KeyFile), 0o640); err != nil {
		t.Fatal(err)
	}
	if f := c.Missing(); !reflect.DeepEqual(f, []string{"key"}) {
		t.Error("a key others can read is not valid", f)
	}
	if f := (Config{Folder: t.TempDir()}).Missing(); !reflect.DeepEqual(f, []string{"address", "user", "key", "fingerprint"}) {
		t.Error(f)
	}
	for _, d := range []string{"8.8.8.8:22", "equipo:22", "192.168.1.2", "192.168.1.2:0", "192.168.1.2:2222", "127.0.0.1:0"} {
		if f := (Config{Address: d, Folder: c.Folder}).Missing(); f[0] != "address" {
			t.Error(d, f)
		}
	}
}

func TestRejections(t *testing.T) {
	for _, order := range []string{"configure terminal", "wireless exclusionlist", "no wireless exclusionlist", "show wireless", "end"} {
		t.Run(order, func(t *testing.T) {
			e, c := bench(t)
			s := open(t, c)
			e.Con(func(e *fakeewc.Controller) {
				e.Denies[order] = "% Invalid input detected at '^' marker."
			})
			_, errL := s.Read(t.Context())
			errB := s.BlockClient(t.Context(), "00:00:5e:00:53:09", brand)
			err := errB
			if order == "show wireless" {
				err = errL
			} else if order == "no wireless exclusionlist" {
				err = s.Unblock(t.Context(), "00:00:5e:00:53:09")
			}
			if !errors.Is(err, ErrRejects) {
				t.Error(err)
			}
			if order == "configure terminal" && (len(e.Orders()) != 0 || s.Wrote) {
				t.Error("sent without entering configure", e.Orders())
			}
		})
	}
}

func TestMacyBrand(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	for _, m := range []string{"", "ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "00:00:00:00:00:00", "02:00:5e:00:00", "00:00:5e:00:53:09\nreload", "0000.5e00.5309", "00:00:5E:00:53:09", "00:00:5e:00:53:09:01:02"} {
		if s.BlockClient(t.Context(), m, brand) == nil || s.Unblock(t.Context(), m) == nil || s.Eject(t.Context(), m) == nil {
			t.Errorf("%q passed", m)
		}
	}
	for _, x := range []string{"", "Tonatiuh-0197a00", "Tonatiuh-0197a000 x", "Tonatiuh-0197a000\nreload", "ñandú", "Tonatiuh-0197A000"} {
		if s.BlockClient(t.Context(), "00:00:5e:00:53:09", x) == nil {
			t.Errorf("brand %q passed", x)
		}
	}
	if len(e.Orders()) != 0 || s.Wrote {
		t.Error(e.Orders())
	}
}

func TestUnreadable(t *testing.T) {
	for n, exits := range map[string]string{
		"empty":          "\n",
		"no header":      "0000.5e00.5309  x  y  N/A\n",
		"another header": "Client   Reason\n0000.5e00.5309 x\n",
		"odd line":       "MAC Address   Description   Exclusion Reason   Time Remaining\nsomething that is not a row\n",
		"repeated":       "MAC Address   Description   Exclusion Reason   Time Remaining\n0000.5e00.5309 a b N/A\n0000.5E00.5309 a b N/A\n",
		"split MAC":      "MAC Address   Description   Exclusion Reason   Time Remaining\n0000.5e00.53\n",
	} {
		if l, err := list(exits); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%s: %v %v", n, l, err)
		}
	}
	if _, err := list("No excluded clients.\n0000.5e00.5309 a b N/A\n"); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	if l, err := list("No excluded clients.\n"); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
}

// Something that looks like a prompt, from another device and mid-list, is not the end.
func TestForeignWarning(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	enc := "MAC Address   Description   Exclusion Reason   Time Remaining\n"
	e.Con(func(e *fakeewc.Controller) { e.Out = enc + "OTRO#\x01\n0000.5e00.5309 a b N/A\n" })
	if l, err := s.Read(t.Context()); !errors.Is(err, ErrUnreadable) {
		t.Error(l, err)
	}
	// and split in two, it is read whole
	e.Con(func(e *fakeewc.Controller) {
		e.Out = enc + "0000.5e00.5309 a b N/\x01A\n0000.5e00.530a a b N/A\n"
	})
	if l, err := s.Read(t.Context()); err != nil || len(l) != 2 {
		t.Error(l, err)
	}
}

// It said yes and did not enter configure: nothing is sent.
func TestNotEnteredToConfigure(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	e.Con(func(e *fakeewc.Controller) { e.Denies["configure terminal"] = "Enter configuration commands" })
	if err := s.BlockClient(t.Context(), "00:00:5e:00:53:09", brand); !errors.Is(err, ErrRejects) || len(e.Orders()) != 0 || s.Wrote {
		t.Error(err, e.Orders())
	}
}

func TestCuts(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	e.Con(func(e *fakeewc.Controller) { e.Cuts, e.AlreadyCuts = "wireless exclusionlist", true })
	if err := s.BlockClient(t.Context(), "00:00:5e:00:53:09", brand); !errors.Is(err, ErrNotAnswers) || !s.Wrote {
		t.Error(err, s.Wrote)
	}
	e.Con(func(e *fakeewc.Controller) { e.Cuts, e.Silences = "", "show wireless" })
	s2 := open(t, c)
	ctx, end := context.WithCancel(t.Context())
	end()
	if _, err := s2.Read(ctx); !errors.Is(err, ErrNotAnswers) {
		t.Error(err)
	}
}

// The commands here are the contract's, not one more.
func TestContract(t *testing.T) {
	d, err := os.ReadFile("../../../contract/blocks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var x struct {
		Variables map[string]string
		Orders    map[string]struct{ Mode, Order string }
		Session   []string
	}
	if err := yaml.Unmarshal(d, &x); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for k, o := range x.Orders {
		m[k] = o.Mode + " " + o.Order
	}
	if !reflect.DeepEqual(m, map[string]string{"read": "exec " + readOrder, "block": "configure " + blockOrder, "unblock": "configure " + unblockOrder, "eject": "exec " + ejectOrder}) {
		t.Error(m)
	}
	if !reflect.DeepEqual(x.Session, sessionOrders) || x.Variables["mac"] != macShape.String() || x.Variables["brand"] != brandShape.String() {
		t.Error(x.Session, x.Variables)
	}
}

// What arrives in pieces is joined before looking for the prompt; and too much is not accepted.
func TestUntilJoinsAndCaps(t *testing.T) {
	s := &Session{reads: make(chan []byte, 16), name: "EWC"}
	s.reads <- []byte("uno\r\nEWC#")
	s.reads <- []byte(" dos\r\nEWC#")
	d, a, err := s.until(t.Context(), true)
	if err != nil || d != "uno\nEWC# dos\n" || a != "EWC#" {
		t.Errorf("%q %q %v", d, a, err)
	}
	go func() {
		for range 70 {
			s.reads <- []byte(strings.Repeat("x", 4096))
		}
		s.reads <- []byte("\r\nEWC#")
	}()
	if _, _, err := s.until(t.Context(), true); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
}

// A peer that accepts the connection and never greets leaves nothing hanging.
func TestNotGreets(t *testing.T) {
	e, c := bench(t)
	e.Con(func(e *fakeewc.Controller) { e.Mute = true })
	ctx, end := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer end()
	ini := time.Now()
	if _, err := Open(ctx, c); !errors.Is(err, ErrNotAnswers) || time.Since(ini) > 3*time.Second {
		t.Error(err, time.Since(ini))
	}
}

// If it does not echo the command, what it understood is unknown.
func TestOtherEco(t *testing.T) {
	e, c := bench(t)
	s := open(t, c)
	e.Con(func(e *fakeewc.Controller) { e.OtherEco = true })
	if _, err := s.Read(t.Context()); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
}
