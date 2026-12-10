package executor

import (
	"context"

	"os"
	"strings"
	"testing"
	"time"
	"tonatiuh/backend/internal/controller"

	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
)

// A huge rejection full of garbage does not fill the journal or prevent startup.
func TestHugeRejection(t *testing.T) {
	w := withWifi(t)
	garbage := "% " + strings.Repeat("\x02\x7f\u2028\x1bx", 190<<10/8) // \x01 is a pause in the simulator
	w.e.Con(func(e *fakeewc.Controller) { e.Denies["wireless exclusionlist"] = garbage })
	c, err := w.asks("block", tablet)
	if err != nil || c.Phase != orders.Failed || len(c.Raw) > 4<<10 {
		t.Fatalf("%v %s %d", err, c.Phase, len(c.Raw))
	}
	if !strings.HasPrefix(c.Raw, controller.ErrRejects.Error()+": % ") {
		t.Fatalf("%.200q", c.Raw)
	}
	if strings.ContainsAny(c.Raw, "\x02\x7f\x1b\u2028") {
		t.Error("control characters in the raw part")
	}
	d, err := os.ReadFile(w.c.Journal)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(d)) {
		if len(l) > 8<<10 {
			t.Fatal("line of", len(l))
		}
	}
	w.starts()
	if x, err := w.b.State(c.ID); err != nil || x.Phase != orders.Failed {
		t.Fatal(err, x)
	}
}

// A very long line (from another version, or damaged) is skipped: the rest is valid and the executor starts.
func TestJournalWithLineLength(t *testing.T) {
	w := withWifi(t)
	id := ids.New()
	good := `{"id":"` + id + `","action":"block","mac":"` + tablet + `","phase":"done","start":"2026-12-01T17:59:00Z","end":null,"detail":""}`
	length := `{"id":"` + ids.New() + `","crudo":"` + strings.Repeat(`\u0001`, 2<<20) + `"}`
	other := ids.New() // long, even if its end looks like a good one
	length += "\n" + `{"id":"` + other + `","action":"block","mac":"` + tablet + `","phase":"done","start":"2026-12-01T17:59:00Z","end":null,"detail":""}` + strings.Repeat(" ", 70<<10)
	if err := os.WriteFile(w.c.Journal, []byte(length+"\n"+good+"\n"+strings.Repeat("x", 3<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	w.starts()
	if x, err := w.b.State(id); err != nil || x.Phase != orders.Done {
		t.Fatal(err, x)
	}
	if _, err := w.b.State(other); err == nil {
		t.Error("took the end of a long one")
	}
}

// A bad read, then wrong or right PINs: none opens another session before the minute is up.
func TestASessionByMinute(t *testing.T) {
	w := withWifi(t)
	w.e.Con(func(e *fakeewc.Controller) { e.Out = "something odd\n" })
	w.b.View(t.Context(), true)
	for _, p := range []string{"000000", "111111", ownPin, ownPin} {
		_, err := w.asks("block", tablet, func(o *orders.Block) { o.PIN = p })
		w.failure(err, "error.controller.unreadable")
	}
	w.e.Con(func(e *fakeewc.Controller) {
		if e.Connected != 1 {
			t.Error("sessions:", e.Connected)
		}
		e.Out = ""
	})
	w.passes(time.Minute)
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

// It goes silent on the read-back: that session is closed before another is opened.
func TestClosesBeforeOfReconnect(t *testing.T) {
	before := controller.OrderLimit
	controller.OrderLimit = 300 * time.Millisecond
	t.Cleanup(func() { controller.OrderLimit = before })
	w := withWifi(t)
	w.b.View(t.Context(), true)
	n := 0
	open := w.b.open
	w.b.open = func(ctx context.Context, c controller.Config) (*controller.Session, error) {
		switch n++; n {
		case 1: // the list before answers; the one after does not
			w.e.Con(func(e *fakeewc.Controller) { e.Silences, e.Answers = "show wireless", 1 })
		case 2:
			open := 1
			for range 100 {
				if w.e.Con(func(e *fakeewc.Controller) { open = e.Open }); open == 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if open != 0 {
				t.Error("the previous one is still open:", open)
			}
			w.e.Con(func(e *fakeewc.Controller) { e.Silences = "" })
		}
		return open(ctx, c)
	}
	if c, err := w.asks("block", tablet); err != nil || c.Phase != orders.Done || n != 2 {
		t.Errorf("%v %+v %d", err, c, n)
	}
}

// Between validating and connecting, someone blocked it by hand: nothing is written.
func TestChangeToHalf(t *testing.T) {
	w := withWifi(t)
	w.b.View(t.Context(), true) // current list: validation does not read again
	w.e.Set(inPoint, fakeewc.Row{Description: "other", Reason: "Manually excluded", Subtracts: "N/A"})
	c, err := w.asks("block", tablet)
	if err != nil || c.Phase != orders.Failed || c.Texts["detail"].Key != "error.block.already" || len(w.e.Orders()) != 0 {
		t.Errorf("%v %+v %v", err, c, w.e.Orders())
	}
}

func TestSameIdTwoTimes(t *testing.T) {
	w := withWifi(t)
	o := orders.Block{ID: ids.New(), Action: "block", MAC: tablet, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true}
	if _, err := w.b.Change(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	w.b.Wait()
	o.Action = "unblock"
	_, err := w.b.Change(t.Context(), o)
	w.failure(err, "error.action.missing_id")
}

// The requester is gone: nothing is started.
func TestWasWhoRequested(t *testing.T) {
	w := withWifi(t)
	ctx, end := context.WithCancel(t.Context())
	end()
	_, err := w.b.Change(ctx, orders.Block{ID: ids.New(), Action: "block", MAC: tablet, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true})
	w.failure(err, "error.executor.not_answering")
	w.b.Wait()
	if len(w.e.Orders()) != 0 || w.b.View(t.Context(), false).InProgress != nil {
		t.Error(w.e.Orders())
	}
}
