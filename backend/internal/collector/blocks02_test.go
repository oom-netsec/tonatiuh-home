package collector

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

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/home"
)

// 0.2: los secretos de los bloques se guardan cifrados en el almacén; null quita (también uno del archivo de secretos de antes).
func TestSavedEncryptedSecrets(t *testing.T) {
	d := t.TempDir()
	g := Saved{Folder: d}
	if err := g.Change(map[string]*string{"TPLINK_CONTRASENA": new("muy-secreta"), "SW_AUTH": nil}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{SavedFile, KeyFile} {
		i, err := os.Stat(filepath.Join(d, n))
		if err != nil || i.Mode().Perm() != 0o600 {
			t.Fatal(n, i, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(d, SavedFile)); bytes.Contains(b, []byte("muy-secreta")) || bytes.Contains(b, []byte("TPLINK")) {
		t.Fatal("en claro:", string(b))
	}
	file := map[string]logging.Secret{"SW_AUTH": "de-antes", "SW_PRIV": "p"}
	s, err := g.Merge(file)
	if err != nil || s["TPLINK_CONTRASENA"] != "muy-secreta" || s["SW_PRIV"] != "p" {
		t.Fatal(s, err)
	}
	if _, there := s["SW_AUTH"]; there {
		t.Fatal("null quita el del archivo de antes")
	}
	if err := g.Change(map[string]*string{"SW_AUTH": new("nueva")}); err != nil {
		t.Fatal(err)
	}
	if s, _ := (Saved{Folder: d}).Merge(file); s["SW_AUTH"] != "nueva" || s["TPLINK_CONTRASENA"] != "muy-secreta" {
		t.Fatal("lo que no viene se queda", s)
	}
	os.WriteFile(filepath.Join(d, KeyFile), bytes.Repeat([]byte{1}, 32), 0o600)
	if _, err := (Saved{Folder: d}).Merge(file); err == nil {
		t.Fatal("con otra llave no se lee")
	}
}

type fake struct {
	mu      sync.Mutex
	changes []map[string]*string
	block   chan struct{}
	entered chan struct{}
}

func (f *fake) States() []ConnectorState { return nil }
func (f *fake) Set() map[string]bool     { return map[string]bool{"TPLINK_CONTRASENA": true} }
func (f *fake) Legacy() map[string]map[string]any {
	return map[string]map[string]any{"ipp": {"impresora.ip": "192.0.2.6"}}
}
func (f *fake) ChangeSecrets(c map[string]*string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, c)
	return nil
}
func (f *fake) RunTest(ctx context.Context, id string, _ map[string]any, _ map[string]*string) Test {
	if id == "tplink" {
		close(f.entered)
		<-f.block
	}
	return Test{OK: true, Read: []Read{{Source: id}}}
}

func TestRoutesOfBlocks(t *testing.T) {
	f := &fake{block: make(chan struct{}), entered: make(chan struct{})}
	h := Server(home.Store{Folder: t.TempDir()}, nil, nil, f, "")
	ask := func(method, rpath, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, rpath, strings.NewReader(body)))
		return w
	}
	if w := ask("GET", "/conectores/secretos", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"TPLINK_CONTRASENA":true}` {
		t.Fatal(w.Code, w.Body)
	}
	if w := ask("PUT", "/conectores/secretos", `{"A":"x","B":null}`); w.Code != 204 || len(f.changes) != 1 || *f.changes[0]["A"] != "x" || f.changes[0]["B"] != nil {
		t.Fatal(w.Code, w.Body, f.changes)
	}
	if w := ask("GET", "/conectores/heredados", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"impresora.ip":"192.0.2.6"`) {
		t.Fatal(w.Code, w.Body)
	}
	ready := make(chan *httptest.ResponseRecorder)
	go func() { ready <- ask("POST", "/conectores/tplink/probar", `{"campos":{}}`) }()
	<-f.entered
	if w := ask("POST", "/conectores/ipp/probar", `{"campos":{}}`); w.Code != 429 {
		t.Fatal("dos pruebas a la vez:", w.Code)
	}
	close(f.block)
	w := <-ready
	var p Test
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || !p.OK || p.Read[0].Source != "tplink" {
		t.Fatal(w.Code, w.Body)
	}
}

// Rearmar un conector cambia solo sus módulos: los de antes dejan de leer y los demás conectores siguen igual.
func TestBuildOnlyAConnector(t *testing.T) {
	test(t, false, []Module{{Source: "viejo", Connector: "c", Every: time.Minute, Limit: time.Second, Read: read(1, nil)},
		{Source: "otro", Connector: "d", Every: time.Minute, Limit: time.Second, Read: read(1, nil)}}, func(m *Engine, n *core) {
		time.Sleep(90 * time.Second)
		synctest.Wait()
		m.Build("c", []Module{{Source: "nuevo", Connector: "c", Every: time.Minute, Limit: time.Second, Read: read(1, nil)}})
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if v, nu, or := len(n.de("viejo")), len(n.de("nuevo")), len(n.de("otro")); v != 2 || nu != 4 || or != 5 {
			t.Error(v, nu, or)
		}
		m.Build("c", nil) // apagado
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if nu := len(n.de("nuevo")); nu != 4 {
			t.Error(nu)
		}
	})
}

// Auditoría 0.2: cada escritura lleva su nonce al azar (con uno fijo, GCM se rompe al repetir la llave).
func TestEncryptedEveryWithItsNonce(t *testing.T) {
	d := t.TempDir()
	g := Saved{Folder: d}
	read := func() []byte {
		g.Change(map[string]*string{"A": new("x")})
		b, _ := os.ReadFile(filepath.Join(d, SavedFile))
		return b
	}
	one, two := read(), read()
	if len(one) < 12 || bytes.Equal(one[:12], two[:12]) || bytes.Equal(one, two) {
		t.Fatal("el mismo nonce dos veces")
	}
}
