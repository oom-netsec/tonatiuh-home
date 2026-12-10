package collector

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/wsd"
)

// What the engine does for each connector.

func TestDeliversOfMoreDiscardsAndSays(t *testing.T) {
	test(t, false, []Module{{Source: "x", Connector: "c", ReadingKb: 1, Every: time.Minute, Limit: time.Second, Read: read(strings.Repeat("a", 2000), nil)},
		{Source: "y", Connector: "d", ReadingKb: 4, Every: time.Minute, Limit: time.Second, Read: read(strings.Repeat("a", 2000), nil)}}, func(m *Engine, n *core) {
		time.Sleep(30 * time.Second)
		synctest.Wait()
		l := n.de("x")
		if len(l) != 1 || l[0].Data != nil || l[0].Error != "reading of 2 KB, limit 1" {
			t.Errorf("%+v", l)
		}
		if l := n.de("y"); len(l) != 1 || l[0].Error != "" || len(l[0].Data) != 2002 {
			t.Errorf("%+v", l)
		}
		if k, ok := m.LargestKb("c"); !ok || k != 2 { // measured even if dropped: it is what the limit is set with
			t.Error(k, ok)
		}
		if _, ok := m.LargestKb("other"); ok {
			t.Error("without deliveries there is no largest")
		}
	})
}

func TestPanicRetriesWithGrowingWait(t *testing.T) {
	var when []time.Duration
	var start time.Time
	var mu sync.Mutex
	healthy := false
	test(t, false, []Module{{Source: "p", Every: time.Minute, Limit: time.Second, Read: func(context.Context, reading.Orders) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if start.IsZero() {
			start = time.Now()
		}
		when = append(when, time.Since(start).Round(time.Second))
		if healthy {
			return 1, nil
		}
		panic("odd")
	}}}, func(m *Engine, n *core) {
		time.Sleep(3*time.Hour + 30*time.Second)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		want := []time.Duration{0, 2 * time.Minute, 6 * time.Minute, 14 * time.Minute, 30 * time.Minute, time.Hour, 90 * time.Minute, 2 * time.Hour, 150 * time.Minute, 3 * time.Hour}
		if len(when) != len(want) {
			t.Fatal(when)
		}
		for i := range want {
			if when[i] != want[i] {
				t.Fatal(when)
			}
		}
		l := n.de("p")
		if !strings.HasPrefix(l[0].Error, "internal module error: odd") || !strings.HasSuffix(l[0].Error, "; again in 2m0s") || !strings.HasSuffix(l[4].Error, "; again in 30m0s") {
			t.Error(l[0].Error, l[4].Error)
		}
		healthy = true // reading well brings it back to its pace
		mu.Unlock()
		time.Sleep(33 * time.Minute)
		mu.Lock()
		synctest.Wait()
		if k := len(n.de("p")); k != 14 { // 3h30 (healthy), 3h31, 3h32 and 3h33
			t.Error(k, when)
		}
	})
}

func TestHungRepeatsEveryTimeThatWould_touch(t *testing.T) {
	test(t, false, []Module{{Source: "c", Every: time.Minute, Limit: 10 * time.Second, Read: func(context.Context, reading.Orders) (any, error) {
		time.Sleep(4 * time.Minute) // longer than the test, shorter than what testing lets finish
		return 1, nil
	}}}, func(m *Engine, n *core) {
		time.Sleep(3*time.Minute + 30*time.Second)
		synctest.Wait()
		l := n.de("c")
		if len(l) != 4 || l[0].Error != "did not finish in 10s" || l[3].Error != "still hung after 3m11s; no other is launched until it returns" {
			for _, x := range l {
				t.Log(x.Error)
			}
			t.Fatal(len(l))
		}
	})
}

func TestMinJoinsConsecutiveDeliveries(t *testing.T) {
	test(t, false, []Module{{Source: "m", Every: time.Minute, Min: 2 * time.Second, Run: func(ctx context.Context, _ func() reading.Orders, deliver func(any, error)) error {
		deliver(1, nil)
		deliver(2, nil)
		deliver(3, nil)
		time.Sleep(5 * time.Second)
		deliver(4, nil)
		<-ctx.Done()
		return nil
	}}}, func(m *Engine, n *core) {
		time.Sleep(time.Minute)
		synctest.Wait()
		var d []string
		for _, l := range n.de("m") {
			d = append(d, string(l.Data))
		}
		if strings.Join(d, ",") != "1,3,4" {
			t.Error(d)
		}
	})
}

func TestPanicContinuousInAlsoWaitMoreEveryTime(t *testing.T) {
	var n atomic.Int64
	test(t, false, []Module{{Source: "x", Every: time.Minute, Run: func(context.Context, func() reading.Orders, func(any, error)) error {
		n.Add(1)
		panic("odd")
	}}}, func(m *Engine, nu *core) {
		time.Sleep(time.Hour)
		synctest.Wait()
		n := int(n.Load())
		l := nu.de("x")
		if n > 14 || len(l) != n || !strings.HasSuffix(l[0].Error, "; again in 1s") || !strings.HasSuffix(l[n-1].Error, "; again in 30m0s") {
			t.Error(n, l[0].Error, l[len(l)-1].Error)
		}
	})
}

func TestServerSaysHowGoesEveryConnector(t *testing.T) {
	two := 2
	h := Server(home.Store{Folder: t.TempDir()}, nil, nil, states(func() []ConnectorState {
		return []ConnectorState{{ID: "cisco-ios", State: "running", Missing: []string{}, LargestKb: &two}, {ID: "bambu", State: "incomplete", Missing: []string{"BAMBU_TOKEN"}, Error: "missing BAMBU_TOKEN"}}
	}), "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/connectors", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `[{"id":"cisco-ios","state":"running","missing":[],"largestKb":2,"block":null,"armed":null},{"id":"bambu","state":"incomplete","missing":["BAMBU_TOKEN"],"error":"missing BAMBU_TOKEN","largestKb":null,"block":null,"armed":null}]` {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Review of d0c936c: pace<<panics overflowed around panic 28 and the wait came out negative (hot loop).
func TestADayOfPanicsNotRotates(t *testing.T) {
	var n atomic.Int64
	test(t, false, []Module{{Source: "p", Every: time.Minute, Limit: time.Second, Read: func(context.Context, reading.Orders) (any, error) {
		if n.Add(1) > 200 { // it was already spinning: stop panicking so the test ends
			return 1, nil
		}
		panic("odd")
	}}}, func(m *Engine, nu *core) {
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		// 0, 2, 6, 14 and 30 min, and then every 30 min: 52 in a day
		if k := n.Load(); k != 52 {
			t.Error(k)
		}
		l := nu.de("p")
		if !strings.HasSuffix(l[len(l)-1].Error, "; again in 30m0s") {
			t.Error(l[len(l)-1].Error)
		}
	})
}

// A panic in the grace second (after the limit) also waits longer each time.
func TestPanicInSecondOfGrace(t *testing.T) {
	test(t, false, []Module{{Source: "g", Every: time.Minute, Limit: 10 * time.Second, Read: func(ctx context.Context, _ reading.Orders) (any, error) {
		<-ctx.Done()
		panic("late")
	}}}, func(m *Engine, n *core) {
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		l := n.de("g")
		if len(l) != 2 || l[0].Error != "internal module error: late; again in 2m0s" || l[1].Error != "internal module error: late; again in 4m0s" {
			for _, x := range l {
				t.Log(x.When, x.Error)
			}
			t.Error(len(l))
		}
	})
}

// Discover cameras: without a folder, it is not there; asking leaves «request» and waits for whoever asks on the LAN to write; at most once
// a minute.
func TestDiscoverCameras(t *testing.T) {
	sin := Server(home.Store{Folder: t.TempDir()}, nil, nil, states(nil), "")
	w := httptest.NewRecorder()
	sin.ServeHTTP(w, httptest.NewRequest("POST", "/cameras/discover", nil))
	if w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
	d := t.TempDir()
	h := Server(home.Store{Folder: t.TempDir()}, nil, nil, states(nil), d)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/cameras/discovered", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"cameras":[]`) {
		t.Fatal(w.Code, w.Body)
	}
	go func() { // the server's unit: sees «request», deletes it and writes
		for range 100 {
			if _, err := os.Stat(filepath.Join(d, wsd.Request)); err == nil {
				os.Remove(filepath.Join(d, wsd.Request))
				wsd.Write(d, wsd.Result{Asked: time.Now().UTC(), Cameras: []wsd.Camera{{IP: "192.0.2.40", Port: 80, Name: "Patio", Seen: time.Now().UTC()}}})
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/cameras/discover", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ip":"192.0.2.40"`) {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/cameras/discover", nil))
	if w.Code != 429 {
		t.Fatal("twice in a minute:", w.Code)
	}
}

// states: a Connectors that only says how each one is doing.
type states func() []ConnectorState

func (e states) States() []ConnectorState {
	if e == nil {
		return nil
	}
	return e()
}
func (states) Set() map[string]bool                   { return nil }
func (states) ChangeSecrets(map[string]*string) error { return nil }
func (states) Legacy() map[string]map[string]any      { return nil }
func (states) RunTest(context.Context, string, map[string]any, map[string]*string) Test {
	return Test{}
}
