package events

import (
	"fmt"
	"strings"
	"testing"
)

func newer() (*Center, *[]bool) {
	v := &[]bool{}
	return New(func(b bool) { *v = append(*v, b) }), v
}

func id(c *Center, e Event) string {
	return strings.TrimPrefix(strings.SplitN(string(c.Text(e, false, false)), "\n", 2)[0], "id: ")
}

func TestResume(t *testing.T) {
	c, live := newer()
	a, _ := c.Open("yo", "yo", "", true, true)
	for i := range 5 {
		c.Publish("state", map[string]int{"i": i})
	}
	var e Event
	for range 3 {
		e = <-a.C
	}
	last := id(c, e)
	if !strings.Contains(string(c.Text(e, false, false)), "event: state\ndata: {\"i\":2}\n\n") {
		t.Fatal(string(c.Text(e, false, false)))
	}
	c.Close(a)
	c.Close(a)
	c.Publish("heartbeat", 1)
	b, _ := c.Open("yo", "yo", last, true, true)
	if b.All || len(b.c) != 2 {
		t.Fatal(b.All, len(b.c))
	}
	if x := <-b.C; string(x.json) != `{"i":3}` {
		t.Fatal(string(x.json))
	}
	for i, bad := range []string{"x", "otro-3", c.start + "-999", c.start + "-x", "-"} {
		if f, _ := c.Open(string(rune('a'+i)), string(rune('a'+i)), bad, true, true); !f.All {
			t.Error(bad)
		}
	}
	for i := range saved {
		c.Publish("state", i)
	}
	if f, _ := c.Open("yo", "yo", last, true, true); !f.All {
		t.Fatal("it was no longer there: everything must be requested")
	}
	if (*live)[0] != true || (*live)[1] != false {
		t.Fatal(*live)
	}
}

func TestSlowCuts(t *testing.T) {
	c, _ := newer()
	f, _ := c.Open("yo", "yo", "", true, true)
	other, _ := c.Open("yo", "yo", "", true, true)
	for i := range inQueue + 1 {
		c.Publish("state", i)
		<-other.C
	}
	n := 0
	for range f.C {
		n++
	}
	if !f.Slow || n != inQueue || c.OpenSet() != 1 {
		t.Fatal(f.Slow, n, c.OpenSet())
	}
}

func TestLimits(t *testing.T) {
	c, _ := newer()
	var one *Stream
	for i := range bySession + 1 {
		f, ok := c.Open("yo", "yo", "", true, true)
		if ok != (i < bySession) {
			t.Fatal(i, ok)
		}
		if ok {
			one = f
		}
	}
	c.Close(one)
	if _, ok := c.Open("yo", "yo", "", true, true); !ok {
		t.Fatal("one was freed")
	}
	for i := bySession; i < maximum+1; i++ {
		if _, ok := c.Open(string(rune('a'+i)), string(rune('a'+i)), "", true, true); ok != (i < maximum) {
			t.Fatal(i, ok)
		}
	}
}

func TestForWho(t *testing.T) {
	c := New(func(bool) {})
	f, _ := c.Open("s", "s", "", true, true)
	c.PublishOnly("inventory", 1, "account", "key")
	c.PublishWithoutWall("scheduledChange", 2)
	c.PublishOnly("inventory", 3) // to nobody
	c.Publish("x", 4)
	a, b, d := <-f.C, <-f.C, <-f.C
	for i, x := range []struct {
		e    Event
		who  string
		wall bool
		si   bool
	}{{e: a, who: "account", wall: false, si: true}, {e: a, who: "key", wall: true, si: true}, {e: a, who: "otra", wall: false, si: false}, {e: a, who: "", wall: false, si: false}, {e: b, who: "account", wall: false, si: true}, {e: b, who: "key", wall: true, si: false}, {e: d, who: "otra", wall: true, si: true}} {
		if x.e.Para(x.who, x.wall) != x.si {
			t.Error(i)
		}
	}
}

// B10: a wall key with many sessions doesn't fill the streams: a cap per account or key, and there are always some left for the admin.
func TestAKeyNotLeavesWithoutLiveToAdmin(t *testing.T) {
	c, _ := newer()
	n := 0
	for s := range 20 {
		for range bySession {
			if _, ok := c.Open(fmt.Sprint("session", s), "llave-pared", "", false, false); ok {
				n++
			}
		}
	}
	if n > 12 {
		t.Fatal("one key opened", n)
	}
	for s := range 60 { // non-admin accounts until no more fit
		c.Open(fmt.Sprint("viewer", s), fmt.Sprint("account", s), "", true, false)
	}
	if _, ok := c.Open("admin1", "cuenta-admin", "", true, true); !ok {
		t.Fatal("the admin was left without live")
	}
}
