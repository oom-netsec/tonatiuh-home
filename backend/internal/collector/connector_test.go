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

// Lo que hace el motor por cada conector.

func TestDeliversOfMoreDiscardsAndSays(t *testing.T) {
	test(t, false, []Module{{Source: "x", Connector: "c", ReadingKb: 1, Every: time.Minute, Limit: time.Second, Read: read(strings.Repeat("a", 2000), nil)},
		{Source: "y", Connector: "d", ReadingKb: 4, Every: time.Minute, Limit: time.Second, Read: read(strings.Repeat("a", 2000), nil)}}, func(m *Engine, n *core) {
		time.Sleep(30 * time.Second)
		synctest.Wait()
		l := n.de("x")
		if len(l) != 1 || l[0].Data != nil || l[0].Error != "lectura de 2 KB, tope 1" {
			t.Errorf("%+v", l)
		}
		if l := n.de("y"); len(l) != 1 || l[0].Error != "" || len(l[0].Data) != 2002 {
			t.Errorf("%+v", l)
		}
		if k, ok := m.LargestKb("c"); !ok || k != 2 { // se mide aunque se descarte: es con lo que se fija el tope
			t.Error(k, ok)
		}
		if _, ok := m.LargestKb("other"); ok {
			t.Error("sin entregas no hay mayor")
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
		panic("raro")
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
		if !strings.HasPrefix(l[0].Error, "error interno del módulo: raro") || !strings.HasSuffix(l[0].Error, "; otra vez en 2m0s") || !strings.HasSuffix(l[4].Error, "; otra vez en 30m0s") {
			t.Error(l[0].Error, l[4].Error)
		}
		healthy = true // al leer bien vuelve a su ritmo
		mu.Unlock()
		time.Sleep(33 * time.Minute)
		mu.Lock()
		synctest.Wait()
		if k := len(n.de("p")); k != 14 { // 3h30 (sana), 3h31, 3h32 y 3h33
			t.Error(k, when)
		}
	})
}

func TestHungRepeatsEveryTimeThatWould_touch(t *testing.T) {
	test(t, false, []Module{{Source: "c", Every: time.Minute, Limit: 10 * time.Second, Read: func(context.Context, reading.Orders) (any, error) {
		time.Sleep(4 * time.Minute) // más que la prueba, menos que lo que probar deja acabar
		return 1, nil
	}}}, func(m *Engine, n *core) {
		time.Sleep(3*time.Minute + 30*time.Second)
		synctest.Wait()
		l := n.de("c")
		if len(l) != 4 || l[0].Error != "no terminó en 10s" || l[3].Error != "sigue colgada desde hace 3m11s; no se lanza otra hasta que regrese" {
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
		panic("raro")
	}}}, func(m *Engine, nu *core) {
		time.Sleep(time.Hour)
		synctest.Wait()
		n := int(n.Load())
		l := nu.de("x")
		if n > 14 || len(l) != n || !strings.HasSuffix(l[0].Error, "; otra vez en 1s") || !strings.HasSuffix(l[n-1].Error, "; otra vez en 30m0s") {
			t.Error(n, l[0].Error, l[len(l)-1].Error)
		}
	})
}

func TestServerSaysHowGoesEveryConnector(t *testing.T) {
	two := 2
	h := Server(home.Store{Folder: t.TempDir()}, nil, nil, states(func() []ConnectorState {
		return []ConnectorState{{ID: "cisco-ios", State: "running", Missing: []string{}, LargestKb: &two}, {ID: "bambu", State: "incomplete", Missing: []string{"BAMBU_TOKEN"}, Error: "falta BAMBU_TOKEN"}}
	}), "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/connectors", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `[{"id":"cisco-ios","state":"running","missing":[],"largestKb":2,"block":null,"armed":null},{"id":"bambu","state":"incomplete","missing":["BAMBU_TOKEN"],"error":"falta BAMBU_TOKEN","largestKb":null,"block":null,"armed":null}]` {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Revisión de d0c936c: ritmo<<pánicos se desbordaba hacia el pánico 28 y la espera salía negativa (bucle caliente).
func TestADayOfPanicsNotRotates(t *testing.T) {
	var n atomic.Int64
	test(t, false, []Module{{Source: "p", Every: time.Minute, Limit: time.Second, Read: func(context.Context, reading.Orders) (any, error) {
		if n.Add(1) > 200 { // ya giraba: se deja de entrar en pánico para que la prueba termine
			return 1, nil
		}
		panic("raro")
	}}}, func(m *Engine, nu *core) {
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		// 0, 2, 6, 14 y 30 min, y luego cada 30 min: 52 en un día
		if k := n.Load(); k != 52 {
			t.Error(k)
		}
		l := nu.de("p")
		if !strings.HasSuffix(l[len(l)-1].Error, "; otra vez en 30m0s") {
			t.Error(l[len(l)-1].Error)
		}
	})
}

// Un pánico en el segundo de gracia (después del tope) también espera más cada vez.
func TestPanicInSecondOfGrace(t *testing.T) {
	test(t, false, []Module{{Source: "g", Every: time.Minute, Limit: 10 * time.Second, Read: func(ctx context.Context, _ reading.Orders) (any, error) {
		<-ctx.Done()
		panic("tarde")
	}}}, func(m *Engine, n *core) {
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		l := n.de("g")
		if len(l) != 2 || l[0].Error != "error interno del módulo: tarde; otra vez en 2m0s" || l[1].Error != "error interno del módulo: tarde; otra vez en 4m0s" {
			for _, x := range l {
				t.Log(x.When, x.Error)
			}
			t.Error(len(l))
		}
	})
}

// Descubrir cámaras: sin carpeta, no está; pedir deja «pedir» y espera a que quien pregunta en la LAN escriba; a lo más una vez
// por minuto.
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
	go func() { // la unidad del servidor: ve «pedir», lo borra y escribe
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
		t.Fatal("dos veces en un minuto:", w.Code)
	}
}

// estados: un Conectores que solo dice cómo va cada uno.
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
