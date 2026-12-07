package recolector

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/registro"
)

// 0.2: los secretos de los bloques se guardan cifrados en el almacén; null quita (también uno del archivo de secretos de antes).
func TestSecretosGuardadosCifrados(t *testing.T) {
	d := t.TempDir()
	g := Guardados{Carpeta: d}
	if err := g.Cambiar(map[string]*string{"TPLINK_CONTRASENA": new("muy-secreta"), "SW_AUTH": nil}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{ArchivoGuardados, ArchivoLlave} {
		i, err := os.Stat(filepath.Join(d, n))
		if err != nil || i.Mode().Perm() != 0o600 {
			t.Fatal(n, i, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(d, ArchivoGuardados)); bytes.Contains(b, []byte("muy-secreta")) || bytes.Contains(b, []byte("TPLINK")) {
		t.Fatal("en claro:", string(b))
	}
	archivo := map[string]registro.Secreto{"SW_AUTH": "de-antes", "SW_PRIV": "p"}
	s, err := g.Juntar(archivo)
	if err != nil || s["TPLINK_CONTRASENA"] != "muy-secreta" || s["SW_PRIV"] != "p" {
		t.Fatal(s, err)
	}
	if _, hay := s["SW_AUTH"]; hay {
		t.Fatal("null quita el del archivo de antes")
	}
	if err := g.Cambiar(map[string]*string{"SW_AUTH": new("nueva")}); err != nil {
		t.Fatal(err)
	}
	if s, _ := (Guardados{Carpeta: d}).Juntar(archivo); s["SW_AUTH"] != "nueva" || s["TPLINK_CONTRASENA"] != "muy-secreta" {
		t.Fatal("lo que no viene se queda", s)
	}
	os.WriteFile(filepath.Join(d, ArchivoLlave), bytes.Repeat([]byte{1}, 32), 0o600)
	if _, err := (Guardados{Carpeta: d}).Juntar(archivo); err == nil {
		t.Fatal("con otra llave no se lee")
	}
}

type falsos struct {
	mu       sync.Mutex
	cambios  []map[string]*string
	bloquear chan struct{}
	entro    chan struct{}
}

func (f *falsos) Estados() []EstadoConector { return nil }
func (f *falsos) Puestos() map[string]bool  { return map[string]bool{"TPLINK_CONTRASENA": true} }
func (f *falsos) Heredados() map[string]map[string]any {
	return map[string]map[string]any{"ipp": {"impresora.ip": "192.0.2.6"}}
}
func (f *falsos) CambiarSecretos(c map[string]*string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cambios = append(f.cambios, c)
	return nil
}
func (f *falsos) Probar(ctx context.Context, id string, _ map[string]any, _ map[string]*string) Prueba {
	if id == "tplink" {
		close(f.entro)
		<-f.bloquear
	}
	return Prueba{OK: true, Leido: []Leido{{Fuente: id}}}
}

func TestRutasDeLosBloques(t *testing.T) {
	f := &falsos{bloquear: make(chan struct{}), entro: make(chan struct{})}
	h := Servidor(casa.Almacen{Carpeta: t.TempDir()}, nil, nil, f, "")
	pedir := func(metodo, ruta, cuerpo string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo)))
		return w
	}
	if w := pedir("GET", "/conectores/secretos", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"TPLINK_CONTRASENA":true}` {
		t.Fatal(w.Code, w.Body)
	}
	if w := pedir("PUT", "/conectores/secretos", `{"A":"x","B":null}`); w.Code != 204 || len(f.cambios) != 1 || *f.cambios[0]["A"] != "x" || f.cambios[0]["B"] != nil {
		t.Fatal(w.Code, w.Body, f.cambios)
	}
	if w := pedir("GET", "/conectores/heredados", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"impresora.ip":"192.0.2.6"`) {
		t.Fatal(w.Code, w.Body)
	}
	listo := make(chan *httptest.ResponseRecorder)
	go func() { listo <- pedir("POST", "/conectores/tplink/probar", `{"campos":{}}`) }()
	<-f.entro
	if w := pedir("POST", "/conectores/ipp/probar", `{"campos":{}}`); w.Code != 429 {
		t.Fatal("dos pruebas a la vez:", w.Code)
	}
	close(f.bloquear)
	w := <-listo
	var p Prueba
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || !p.OK || p.Leido[0].Fuente != "tplink" {
		t.Fatal(w.Code, w.Body)
	}
}

// Rearmar un conector cambia solo sus módulos: los de antes dejan de leer y los demás conectores siguen igual.
func TestArmarSoloUnConector(t *testing.T) {
	probar(t, false, []Modulo{{Fuente: "viejo", Conector: "c", Cada: time.Minute, Tope: time.Second, Leer: leer(1, nil)},
		{Fuente: "otro", Conector: "d", Cada: time.Minute, Tope: time.Second, Leer: leer(1, nil)}}, func(m *Motor, n *nucleo) {
		time.Sleep(90 * time.Second)
		synctest.Wait()
		m.Armar("c", []Modulo{{Fuente: "nuevo", Conector: "c", Cada: time.Minute, Tope: time.Second, Leer: leer(1, nil)}})
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if v, nu, o := len(n.de("viejo")), len(n.de("nuevo")), len(n.de("otro")); v != 2 || nu != 4 || o != 5 {
			t.Error(v, nu, o)
		}
		m.Armar("c", nil) // apagado
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if nu := len(n.de("nuevo")); nu != 4 {
			t.Error(nu)
		}
	})
}

// Auditoría 0.2: cada escritura lleva su nonce al azar (con uno fijo, GCM se rompe al repetir la llave).
func TestCadaCifradoConSuNonce(t *testing.T) {
	d := t.TempDir()
	g := Guardados{Carpeta: d}
	leer := func() []byte {
		g.Cambiar(map[string]*string{"A": new("x")})
		b, _ := os.ReadFile(filepath.Join(d, ArchivoGuardados))
		return b
	}
	uno, dos := leer(), leer()
	if len(uno) < 12 || bytes.Equal(uno[:12], dos[:12]) || bytes.Equal(uno, dos) {
		t.Fatal("el mismo nonce dos veces")
	}
}
