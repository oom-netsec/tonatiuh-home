package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
)

type core struct {
	mu      sync.Mutex
	batches []reading.Batch
	order   reading.Orders
	fail    error
}

func (n *core) receive(_ context.Context, l reading.Batch) (reading.Orders, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail != nil {
		return reading.Orders{}, n.fail
	}
	n.batches = append(n.batches, l)
	return n.order, nil
}

func (n *core) de(source string) (r []reading.Batch) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, l := range n.batches {
		if l.Source == source {
			r = append(r, l)
		}
	}
	return r
}

func test(t *testing.T, shadow bool, mods []Module, f func(*Engine, *core)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		n := &core{}
		m := New(slog.New(slog.DiscardHandler), shadow, time.Now, n.receive)
		ctx, end := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Go(func() { m.Run(ctx, mods) })
		f(m, n)
		end()
		wg.Wait()
		time.Sleep(10 * time.Minute) // lets the stubborn module finish
	})
}

func read(d any, err error) func(context.Context, reading.Orders) (any, error) {
	return func(context.Context, reading.Orders) (any, error) { return d, err }
}

func TestIsolated(t *testing.T) {
	test(t, false, []Module{
		{Source: "good", Every: time.Minute, Limit: 10 * time.Second, Read: read(1, nil)},
		{Source: "failure", Every: time.Minute, Limit: 10 * time.Second, Read: read(nil, errors.New("not answering"))},
		{Source: "nothing", Every: time.Minute, Limit: 10 * time.Second, Read: read(nil, nil)},
		{Source: "panic", Every: time.Minute, Limit: 10 * time.Second, Read: func(context.Context, reading.Orders) (any, error) { var m map[string]int; m["x"] = 1; return 1, nil }},
		{Source: "slow", Every: time.Minute, Limit: 10 * time.Second, Read: func(ctx context.Context, _ reading.Orders) (any, error) { <-ctx.Done(); return nil, ctx.Err() }},
		{Source: "stubborn", Every: time.Minute, Limit: 10 * time.Second, Read: func(context.Context, reading.Orders) (any, error) { time.Sleep(150 * time.Second); return 1, nil }},
	}, func(m *Engine, n *core) {
		time.Sleep(4*time.Minute + 30*time.Second)
		synctest.Wait()
		if len(n.de("good")) != 5 || len(n.de("nothing")) != 0 || m.Panics.Load() != 2 { // the panic waits twice as long each time: 0 and 2 min
			t.Error(len(n.de("good")), m.Panics.Load())
		}
		if l := n.de("panic"); len(l) != 2 || l[0].Data != nil || !strings.HasSuffix(l[1].Error, "again in 4m0s") {
			t.Errorf("panic: %+v", l)
		}
		for _, f := range []string{"failure", "slow"} {
			l := n.de(f)
			if len(l) != 5 || l[0].Error == "" || l[0].Data != nil {
				t.Errorf("%s: %+v", f, l)
			}
		}
		// readings never pile up, and while it stays hung it repeats: 11 s, 1:11, 2:11; it returns at 2:30 and hangs again: 2:41, 3:41
		if l := n.de("stubborn"); len(l) != 5 || !strings.Contains(l[0].Error, "did not finish") || !strings.Contains(l[1].Error, "still hung") || !strings.Contains(l[3].Error, "did not finish") {
			t.Errorf("stubborn: %d", len(l))
		}
	})
}

func TestInLiveAndShadow(t *testing.T) {
	mods := []Module{{Source: "sw", Every: time.Minute, Live: 10 * time.Second, Limit: 5 * time.Second, Read: read(1, nil)}}
	test(t, false, mods, func(_ *Engine, n *core) {
		n.mu.Lock()
		n.order.Live = true
		n.mu.Unlock()
		time.Sleep(59 * time.Second)
		synctest.Wait()
		if k := len(n.de("sw")); k != 6 {
			t.Error("live:", k)
		}
	})
	test(t, true, mods, func(_ *Engine, n *core) {
		time.Sleep(239 * time.Second)
		synctest.Wait()
		if l := n.de("sw"); len(l) != 2 || l[0].EveryS != 120 {
			t.Error("shadow:", len(l))
		}
	})
}

func TestBoundedQueueIfNotThereCore(t *testing.T) {
	test(t, false, []Module{{Source: "x", Every: time.Second, Limit: time.Second, Read: read(strings.Repeat("a", 1000), nil)}}, func(m *Engine, n *core) {
		n.mu.Lock()
		n.fail = errors.New("no core")
		n.mu.Unlock()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		m.mu.Lock()
		k, b := len(m.queue), m.bytes
		m.mu.Unlock()
		if k > maxBatches || b > maxBytes || m.Dropped.Load() < 300 {
			t.Error(k, b, m.Dropped.Load())
		}
		n.mu.Lock()
		n.fail = nil
		n.mu.Unlock()
		time.Sleep(40 * time.Second)
		synctest.Wait()
		l := n.de("x")
		if len(l) < maxBatches || !l[len(l)-1].When.After(l[0].When) {
			t.Error("did not deliver what was kept", len(l))
		}
	})
}

func TestRejectedBatchNotCapsQueue(t *testing.T) {
	test(t, false, []Module{{Source: "x", Every: time.Minute, Limit: time.Second, Read: read(1, nil)}}, func(m *Engine, n *core) {
		n.mu.Lock()
		n.fail = fault.Invalid("source", "no")
		n.mu.Unlock()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.queue) != 0 {
			t.Error("it got stuck")
		}
	})
}

// Audit 0.4 (C2): a hostile device's 5 MB message is cut before it is queued, the queue counts errors too, and a batch too big for
// the core is dropped instead of stalling everything behind it.
func TestHostileErrorCannotStallTheQueue(t *testing.T) {
	big := strings.Repeat("x", 5<<20)
	test(t, false, []Module{{Source: "x", Every: time.Second, Limit: time.Second, Read: read(nil, errors.New(big))},
		{Source: "y", Every: time.Second, Limit: time.Second, Read: read(strings.Repeat("a", 4<<20), nil)}}, func(m *Engine, n *core) {
		n.mu.Lock()
		n.fail = errors.New("no core")
		n.mu.Unlock()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		w := 0
		for _, l := range m.queue {
			if len(l.Error) > 2000 || l.Source == "y" {
				t.Fatalf("%s: %d bytes of error, %d of data", l.Source, len(l.Error), len(l.Data))
			}
			w += len(l.Data) + len(l.Error) // counted here by hand: the queue must count errors too (VC6: not weight() against itself)
		}
		if w != m.bytes || len(m.queue) == 0 || m.Dropped.Load() == 0 {
			t.Error(w, m.bytes, len(m.queue), m.Dropped.Load())
		}
	})
}

// Audit 0.4 (C5): refused credentials are not retried every minute: each try waits twice as long, up to refusedWait, and says when.
func TestRefusedCredentialsBackOff(t *testing.T) {
	var tries atomic.Int32
	refused := func(context.Context, reading.Orders) (any, error) {
		tries.Add(1)
		return nil, fmt.Errorf("the router didn't accept the user or password: %w", reading.ErrRefused)
	}
	test(t, false, []Module{{Source: "x", Every: time.Minute, Limit: 10 * time.Second, Read: refused}}, func(m *Engine, n *core) {
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if k := tries.Load(); k < 5 || k > 14 { // 1+1+2+4+…+256 min, then every 6 h: about a dozen a day, not 1440
			t.Error(k, "tries in a day")
		}
		l := n.de("x")
		if len(l) == 0 || !strings.Contains(l[len(l)-1].Error, "tried again in 6h0m0s") {
			t.Error(l[len(l)-1].Error)
		}
	})
}

func TestContinuousRestarts(t *testing.T) {
	n := 0
	test(t, false, []Module{{Source: "mqtt", Every: time.Minute, Run: func(ctx context.Context, _ func() reading.Orders, deliver func(any, error)) error {
		if n++; n == 1 {
			panic("odd")
		}
		if n == 2 {
			return errors.New("cut off")
		}
		deliver(1, nil)
		<-ctx.Done()
		return ctx.Err()
	}}}, func(m *Engine, nu *core) {
		time.Sleep(10 * time.Second)
		synctest.Wait()
		l := nu.de("mqtt")
		if len(l) != 3 || l[0].Error == "" || l[1].Error != "cut off" || l[2].Error != "" {
			t.Errorf("%+v", l)
		}
	})
}

func TestWaitMaxBetweenReconnections(t *testing.T) {
	account := func(max time.Duration) (n int) {
		test(t, false, []Module{{Source: "x", Every: time.Minute, MaxWait: max, Run: func(context.Context, func() reading.Orders, func(any, error)) error {
			n++
			return errors.New("cut off")
		}}},
			func(*Engine, *core) { time.Sleep(time.Hour); synctest.Wait() })
		return n
	}
	if a, b := account(0), account(5*time.Minute); a < 100 || b > 25 {
		t.Fatal(a, b)
	}
}
