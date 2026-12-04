package recolector

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
)

type nucleo struct {
	mu     sync.Mutex
	lotes  []lectura.Lote
	orden  lectura.Ordenes
	fallar error
}

func (n *nucleo) recibir(_ context.Context, l lectura.Lote) (lectura.Ordenes, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fallar != nil {
		return lectura.Ordenes{}, n.fallar
	}
	n.lotes = append(n.lotes, l)
	return n.orden, nil
}

func (n *nucleo) de(fuente string) (r []lectura.Lote) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, l := range n.lotes {
		if l.Fuente == fuente {
			r = append(r, l)
		}
	}
	return r
}

func probar(t *testing.T, sombra bool, mods []Modulo, f func(*Motor, *nucleo)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		n := &nucleo{}
		m := Nuevo(slog.New(slog.DiscardHandler), sombra, time.Now, n.recibir)
		ctx, fin := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Go(func() { m.Correr(ctx, mods) })
		f(m, n)
		fin()
		wg.Wait()
		time.Sleep(10 * time.Minute) // deja acabar al módulo terco
	})
}

func leer(d any, err error) func(context.Context, lectura.Ordenes) (any, error) {
	return func(context.Context, lectura.Ordenes) (any, error) { return d, err }
}

func TestAislados(t *testing.T) {
	probar(t, false, []Modulo{
		{Fuente: "bueno", Cada: time.Minute, Tope: 10 * time.Second, Leer: leer(1, nil)},
		{Fuente: "falla", Cada: time.Minute, Tope: 10 * time.Second, Leer: leer(nil, errors.New("no contesta"))},
		{Fuente: "nada", Cada: time.Minute, Tope: 10 * time.Second, Leer: leer(nil, nil)},
		{Fuente: "panico", Cada: time.Minute, Tope: 10 * time.Second, Leer: func(context.Context, lectura.Ordenes) (any, error) { var m map[string]int; m["x"] = 1; return 1, nil }},
		{Fuente: "lento", Cada: time.Minute, Tope: 10 * time.Second, Leer: func(ctx context.Context, _ lectura.Ordenes) (any, error) { <-ctx.Done(); return nil, ctx.Err() }},
		{Fuente: "terco", Cada: time.Minute, Tope: 10 * time.Second, Leer: func(context.Context, lectura.Ordenes) (any, error) { time.Sleep(150 * time.Second); return 1, nil }},
	}, func(m *Motor, n *nucleo) {
		time.Sleep(4*time.Minute + 30*time.Second)
		synctest.Wait()
		if len(n.de("bueno")) != 5 || len(n.de("nada")) != 0 || m.Panicos.Load() != 2 { // el pánico espera el doble cada vez: 0 y 2 min
			t.Error(len(n.de("bueno")), m.Panicos.Load())
		}
		if l := n.de("panico"); len(l) != 2 || l[0].Datos != nil || !strings.HasSuffix(l[1].Error, "otra vez en 4m0s") {
			t.Errorf("panico: %+v", l)
		}
		for _, f := range []string{"falla", "lento"} {
			l := n.de(f)
			if len(l) != 5 || l[0].Error == "" || l[0].Datos != nil {
				t.Errorf("%s: %+v", f, l)
			}
		}
		// nunca se apilan lecturas, y mientras sigue colgada se repite: 11 s, 1:11, 2:11; regresa a los 2:30 y se cuelga otra vez: 2:41, 3:41
		if l := n.de("terco"); len(l) != 5 || !strings.Contains(l[0].Error, "no terminó") || !strings.Contains(l[1].Error, "sigue colgada") || !strings.Contains(l[3].Error, "no terminó") {
			t.Errorf("terco: %d", len(l))
		}
	})
}

func TestEnVivoYSombra(t *testing.T) {
	mods := []Modulo{{Fuente: "sw", Cada: time.Minute, EnVivo: 10 * time.Second, Tope: 5 * time.Second, Leer: leer(1, nil)}}
	probar(t, false, mods, func(_ *Motor, n *nucleo) {
		n.mu.Lock()
		n.orden.EnVivo = true
		n.mu.Unlock()
		time.Sleep(59 * time.Second)
		synctest.Wait()
		if k := len(n.de("sw")); k != 6 {
			t.Error("en vivo:", k)
		}
	})
	probar(t, true, mods, func(_ *Motor, n *nucleo) {
		time.Sleep(239 * time.Second)
		synctest.Wait()
		if l := n.de("sw"); len(l) != 2 || l[0].CadaS != 120 {
			t.Error("sombra:", len(l))
		}
	})
}

func TestColaAcotadaSiNoHayNucleo(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "x", Cada: time.Second, Tope: time.Second, Leer: leer(strings.Repeat("a", 1000), nil)}}, func(m *Motor, n *nucleo) {
		n.mu.Lock()
		n.fallar = errors.New("sin núcleo")
		n.mu.Unlock()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		m.mu.Lock()
		k, b := len(m.cola), m.bytes
		m.mu.Unlock()
		if k > maxLotes || b > maxBytes || m.Descartados.Load() < 300 {
			t.Error(k, b, m.Descartados.Load())
		}
		n.mu.Lock()
		n.fallar = nil
		n.mu.Unlock()
		time.Sleep(40 * time.Second)
		synctest.Wait()
		l := n.de("x")
		if len(l) < maxLotes || !l[len(l)-1].Cuando.After(l[0].Cuando) {
			t.Error("no entregó lo guardado", len(l))
		}
	})
}

func TestLoteRechazadoNoTapaLaCola(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "x", Cada: time.Minute, Tope: time.Second, Leer: leer(1, nil)}}, func(m *Motor, n *nucleo) {
		n.mu.Lock()
		n.fallar = fallo.Invalido("fuente", "no")
		n.mu.Unlock()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.cola) != 0 {
			t.Error("se quedó atorado")
		}
	})
}

func TestContinuoSeReinicia(t *testing.T) {
	n := 0
	probar(t, false, []Modulo{{Fuente: "mqtt", Cada: time.Minute, Correr: func(ctx context.Context, _ func() lectura.Ordenes, entregar func(any, error)) error {
		if n++; n == 1 {
			panic("raro")
		}
		if n == 2 {
			return errors.New("se cortó")
		}
		entregar(1, nil)
		<-ctx.Done()
		return ctx.Err()
	}}}, func(m *Motor, nu *nucleo) {
		time.Sleep(10 * time.Second)
		synctest.Wait()
		l := nu.de("mqtt")
		if len(l) != 3 || l[0].Error == "" || l[1].Error != "se cortó" || l[2].Error != "" {
			t.Errorf("%+v", l)
		}
	})
}

func TestEsperaMaxEntreReconexiones(t *testing.T) {
	cuenta := func(max time.Duration) (n int) {
		probar(t, false, []Modulo{{Fuente: "x", Cada: time.Minute, EsperaMax: max, Correr: func(context.Context, func() lectura.Ordenes, func(any, error)) error {
			n++
			return errors.New("se cortó")
		}}},
			func(*Motor, *nucleo) { time.Sleep(time.Hour); synctest.Wait() })
		return n
	}
	if a, b := cuenta(0), cuenta(5*time.Minute); a < 100 || b > 25 {
		t.Fatal(a, b)
	}
}
