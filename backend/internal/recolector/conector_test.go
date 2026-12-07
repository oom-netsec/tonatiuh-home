package recolector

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

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/wsd"
)

// Lo que hace el motor por cada conector.

func TestEntregaDeMasSeDescartaYLoDice(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "x", Conector: "c", LecturaKb: 1, Cada: time.Minute, Tope: time.Second, Leer: leer(strings.Repeat("a", 2000), nil)},
		{Fuente: "y", Conector: "d", LecturaKb: 4, Cada: time.Minute, Tope: time.Second, Leer: leer(strings.Repeat("a", 2000), nil)}}, func(m *Motor, n *nucleo) {
		time.Sleep(30 * time.Second)
		synctest.Wait()
		l := n.de("x")
		if len(l) != 1 || l[0].Datos != nil || l[0].Error != "lectura de 2 KB, tope 1" {
			t.Errorf("%+v", l)
		}
		if l := n.de("y"); len(l) != 1 || l[0].Error != "" || len(l[0].Datos) != 2002 {
			t.Errorf("%+v", l)
		}
		if k, ok := m.MayorKb("c"); !ok || k != 2 { // se mide aunque se descarte: es con lo que se fija el tope
			t.Error(k, ok)
		}
		if _, ok := m.MayorKb("otro"); ok {
			t.Error("sin entregas no hay mayor")
		}
	})
}

func TestPanicoSeReintentaConEsperaCreciente(t *testing.T) {
	var cuando []time.Duration
	var inicio time.Time
	var mu sync.Mutex
	sana := false
	probar(t, false, []Modulo{{Fuente: "p", Cada: time.Minute, Tope: time.Second, Leer: func(context.Context, lectura.Ordenes) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if inicio.IsZero() {
			inicio = time.Now()
		}
		cuando = append(cuando, time.Since(inicio).Round(time.Second))
		if sana {
			return 1, nil
		}
		panic("raro")
	}}}, func(m *Motor, n *nucleo) {
		time.Sleep(3*time.Hour + 30*time.Second)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		quiero := []time.Duration{0, 2 * time.Minute, 6 * time.Minute, 14 * time.Minute, 30 * time.Minute, time.Hour, 90 * time.Minute, 2 * time.Hour, 150 * time.Minute, 3 * time.Hour}
		if len(cuando) != len(quiero) {
			t.Fatal(cuando)
		}
		for i := range quiero {
			if cuando[i] != quiero[i] {
				t.Fatal(cuando)
			}
		}
		l := n.de("p")
		if !strings.HasPrefix(l[0].Error, "error interno del módulo: raro") || !strings.HasSuffix(l[0].Error, "; otra vez en 2m0s") || !strings.HasSuffix(l[4].Error, "; otra vez en 30m0s") {
			t.Error(l[0].Error, l[4].Error)
		}
		sana = true // al leer bien vuelve a su ritmo
		mu.Unlock()
		time.Sleep(33 * time.Minute)
		mu.Lock()
		synctest.Wait()
		if k := len(n.de("p")); k != 14 { // 3h30 (sana), 3h31, 3h32 y 3h33
			t.Error(k, cuando)
		}
	})
}

func TestColgadaLoRepiteCadaVezQueTocaria(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "c", Cada: time.Minute, Tope: 10 * time.Second, Leer: func(context.Context, lectura.Ordenes) (any, error) {
		time.Sleep(4 * time.Minute) // más que la prueba, menos que lo que probar deja acabar
		return 1, nil
	}}}, func(m *Motor, n *nucleo) {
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

func TestMinimoJuntaLasEntregasSeguidas(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "m", Cada: time.Minute, Minimo: 2 * time.Second, Correr: func(ctx context.Context, _ func() lectura.Ordenes, entregar func(any, error)) error {
		entregar(1, nil)
		entregar(2, nil)
		entregar(3, nil)
		time.Sleep(5 * time.Second)
		entregar(4, nil)
		<-ctx.Done()
		return nil
	}}}, func(m *Motor, n *nucleo) {
		time.Sleep(time.Minute)
		synctest.Wait()
		var d []string
		for _, l := range n.de("m") {
			d = append(d, string(l.Datos))
		}
		if strings.Join(d, ",") != "1,3,4" {
			t.Error(d)
		}
	})
}

func TestPanicoEnContinuoTambienEsperaMasCadaVez(t *testing.T) {
	var n atomic.Int64
	probar(t, false, []Modulo{{Fuente: "x", Cada: time.Minute, Correr: func(context.Context, func() lectura.Ordenes, func(any, error)) error {
		n.Add(1)
		panic("raro")
	}}}, func(m *Motor, nu *nucleo) {
		time.Sleep(time.Hour)
		synctest.Wait()
		n := int(n.Load())
		l := nu.de("x")
		if n > 14 || len(l) != n || !strings.HasSuffix(l[0].Error, "; otra vez en 1s") || !strings.HasSuffix(l[n-1].Error, "; otra vez en 30m0s") {
			t.Error(n, l[0].Error, l[len(l)-1].Error)
		}
	})
}

func TestElServidorDiceComoVaCadaConector(t *testing.T) {
	dos := 2
	h := Servidor(casa.Almacen{Carpeta: t.TempDir()}, nil, nil, estados(func() []EstadoConector {
		return []EstadoConector{{ID: "cisco-ios", Estado: "corre", Falta: []string{}, MayorKb: &dos}, {ID: "bambu", Estado: "incompleto", Falta: []string{"BAMBU_TOKEN"}, Error: "falta BAMBU_TOKEN"}}
	}), "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/conectores", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `[{"id":"cisco-ios","estado":"corre","falta":[],"mayorKb":2,"bloque":null,"armado":null},{"id":"bambu","estado":"incompleto","falta":["BAMBU_TOKEN"],"error":"falta BAMBU_TOKEN","mayorKb":null,"bloque":null,"armado":null}]` {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Revisión de d0c936c: ritmo<<pánicos se desbordaba hacia el pánico 28 y la espera salía negativa (bucle caliente).
func TestUnDiaDePanicosNoGira(t *testing.T) {
	var n atomic.Int64
	probar(t, false, []Modulo{{Fuente: "p", Cada: time.Minute, Tope: time.Second, Leer: func(context.Context, lectura.Ordenes) (any, error) {
		if n.Add(1) > 200 { // ya giraba: se deja de entrar en pánico para que la prueba termine
			return 1, nil
		}
		panic("raro")
	}}}, func(m *Motor, nu *nucleo) {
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
func TestPanicoEnElSegundoDeGracia(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "g", Cada: time.Minute, Tope: 10 * time.Second, Leer: func(ctx context.Context, _ lectura.Ordenes) (any, error) {
		<-ctx.Done()
		panic("tarde")
	}}}, func(m *Motor, n *nucleo) {
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		l := n.de("g")
		if len(l) != 2 || l[0].Error != "error interno del módulo: tarde; otra vez en 2m0s" || l[1].Error != "error interno del módulo: tarde; otra vez en 4m0s" {
			for _, x := range l {
				t.Log(x.Cuando, x.Error)
			}
			t.Error(len(l))
		}
	})
}

// Descubrir cámaras: sin carpeta, no está; pedir deja «pedir» y espera a que quien pregunta en la LAN escriba; a lo más una vez
// por minuto.
func TestDescubrirCamaras(t *testing.T) {
	sin := Servidor(casa.Almacen{Carpeta: t.TempDir()}, nil, nil, estados(nil), "")
	w := httptest.NewRecorder()
	sin.ServeHTTP(w, httptest.NewRequest("POST", "/camaras/descubrir", nil))
	if w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
	d := t.TempDir()
	h := Servidor(casa.Almacen{Carpeta: t.TempDir()}, nil, nil, estados(nil), d)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/camaras/descubiertas", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"camaras":[]`) {
		t.Fatal(w.Code, w.Body)
	}
	go func() { // la unidad del servidor: ve «pedir», lo borra y escribe
		for range 100 {
			if _, err := os.Stat(filepath.Join(d, wsd.Pedir)); err == nil {
				os.Remove(filepath.Join(d, wsd.Pedir))
				wsd.Escribir(d, wsd.Resultado{Preguntado: time.Now().UTC(), Camaras: []wsd.Camara{{IP: "192.0.2.40", Puerto: 80, Nombre: "Patio", Visto: time.Now().UTC()}}})
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/camaras/descubrir", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ip":"192.0.2.40"`) {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/camaras/descubrir", nil))
	if w.Code != 429 {
		t.Fatal("dos veces en un minuto:", w.Code)
	}
}

// estados: un Conectores que solo dice cómo va cada uno.
type estados func() []EstadoConector

func (e estados) Estados() []EstadoConector {
	if e == nil {
		return nil
	}
	return e()
}
func (estados) Puestos() map[string]bool                 { return nil }
func (estados) CambiarSecretos(map[string]*string) error { return nil }
func (estados) Heredados() map[string]map[string]any     { return nil }
func (estados) Probar(context.Context, string, map[string]any, map[string]*string) Prueba {
	return Prueba{}
}
