package executor

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
)

const (
	tablet  = "00:00:5e:00:53:09"
	inPoint = "0000.5e00.5309"
	pi      = "00:00:5e:00:53:01"
	ownPin  = "482913"
)

type wifiBench struct {
	t   *testing.T
	e   *fakeewc.Controller
	c   ConfigWifi
	g   *Guard
	mu  sync.Mutex
	t0  time.Time
	b   *Blocks
	reg bytes.Buffer
}

func (w *wifiBench) now() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.t0 }
func (w *wifiBench) passes(d time.Duration) {
	w.mu.Lock()
	w.t0 = w.t0.Add(d)
	w.mu.Unlock()
}

func (w *wifiBench) starts() {
	w.t.Helper()
	b, err := NewBlocks(w.c, w.g, func(or string) string { return map[string]string{"192.0.2.50": "lan"}[or] }, slog.New(slog.NewTextHandler(&w.reg, nil)), w.now)
	if err != nil {
		w.t.Fatal(err)
	}
	w.b = b
	w.t.Cleanup(b.Wait)
}

func (w *wifiBench) file(n, v string) string {
	w.t.Helper()
	r := filepath.Join(w.t.TempDir(), n)
	if err := os.WriteFile(r, []byte(v), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return r
}

func withWifi(t *testing.T) *wifiBench {
	t.Helper()
	e, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	w := &wifiBench{t: t, e: e, t0: time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)}
	h, err := hashWith(ownPin, []byte("0123456789abcdef"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	w.g = NewGuard(w.file("pin.env", "PIN_HASH="+h+"\n"), w.now)
	d := t.TempDir()
	e.Secrets(t, d, `[{"mac":"00:00:5E:00:53:01","nombre":"Pi","porque":"Servidor"}]`)
	w.c = ConfigWifi{Config: controller.Config{Address: e.Dir, Folder: d}, Journal: filepath.Join(t.TempDir(), "bloqueos.jsonl")}
	w.starts()
	return w
}

func (w *wifiBench) asks(action, mac string, f ...func(*orders.Block)) (orders.WifiChange, error) {
	or := orders.Block{ID: ids.New(), Action: action, MAC: mac, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true}
	for _, x := range f {
		x(&or)
	}
	c, err := w.b.Change(context.Background(), or)
	w.b.Wait()
	if err == nil {
		c, err = w.b.State(c.ID)
	}
	return c, err
}

func (w *wifiBench) failure(err error, keyName string) {
	w.t.Helper()
	f := fault.De(err)
	if f == nil || f.Text == nil || f.Text.Key != keyName {
		w.t.Errorf("quería %s: %v", keyName, err)
	}
}

func TestBlockAndUnblock(t *testing.T) {
	w := withWifi(t)
	c, err := w.asks("bloquear", tablet)
	if err != nil || c.Phase != orders.Done || c.Remained != "bloqueado" || c.Session != "se_pidio" || c.Detail != "Bloqueado: está en la lista del controlador" || c.End == nil || c.Step != "" {
		t.Fatalf("%v %+v", err, c)
	}
	if f := w.e.List()[inPoint]; f.Description != orders.Brand(c.ID) {
		t.Error(f)
	}
	v := w.b.View(context.Background(), true)
	if v.State != "listo" || v.Excluded == nil || len(*v.Excluded) != 1 || (*v.Excluded)[0].Brand != orders.Brand(c.ID) || *v.Remain != 4 || v.InProgress != nil || (*v.Untouchables)[0].MAC != pi {
		t.Fatalf("%+v", v)
	}
	_, err = w.asks("bloquear", tablet)
	w.failure(err, "error.bloqueo.ya")
	if c, err = w.asks("desbloquear", tablet); err != nil || c.Phase != orders.Done || c.Remained != "libre" || c.Session != "no_aplica" {
		t.Fatalf("%v %+v", err, c)
	}
	if v := w.b.View(context.Background(), true); *v.Remain != 4 || len(*v.Excluded) != 0 {
		t.Error("desbloquear no cuenta", *v.Remain, *v.Excluded)
	}
	if strings.Contains(fmt.Sprint(w.e.Orders()), "write") {
		t.Error("guardó")
	}
}

// Sin configurar no se abre nada ni se gasta un PIN.
func TestOff(t *testing.T) {
	w := withWifi(t)
	whole := w.c
	for n, f := range map[string]func(){
		"direccion":  func() { w.c.Address = "" },
		"usuario":    func() { w.c.Folder = move(t, whole.Folder, "ewc_usuario") },
		"llave":      func() { w.c.Folder = move(t, whole.Folder, "ewc_ed25519") },
		"huella":     func() { w.c.Folder = move(t, whole.Folder, "ewc_host") },
		"intocables": func() { w.c.Folder = move(t, whole.Folder, "ewc_intocables.json") },
	} {
		w.c = whole
		f()
		w.starts()
		_, err := w.asks("bloquear", tablet, func(or *orders.Block) { or.PIN = "malo" })
		w.failure(err, "error.bloqueo.no_configurado")
		if v := w.b.View(context.Background(), true); v.State != "no_configurado" || !slices.Equal(v.Missing, []string{n}) || v.Excluded != nil || v.Read != nil {
			t.Errorf("%s: %+v", n, v)
		}
	}
	w.c = ConfigWifi{}
	w.starts()
	if v := w.b.View(context.Background(), true); len(v.Missing) != 5 {
		t.Error(v.Missing)
	}
	w.e.With(func(e *fakeewc.Controller) {
		if e.Connected != 0 {
			t.Error("abrió conexión")
		}
	})
	if w.g.failures != 0 {
		t.Error("gastó un PIN")
	}
}

func TestDenies(t *testing.T) {
	w := withWifi(t)
	w.e.Set("0000.5e00.530a", fakeewc.Row{Reason: "Wrong PSK", Subtracts: "58"})
	w.e.Set("0000.5e00.530b", fakeewc.Row{Reason: "Rara", Subtracts: "?"})
	for _, x := range []struct {
		action, mac, keyName string
		f                    func(*orders.Block)
	}{
		{"bloquear", pi, "error.bloqueo.intocable", nil},
		{"bloquear", "ff:ff:ff:ff:ff:ff", "error.bloqueo.mac", nil},
		{"bloquear", "01:00:5e:00:00:01", "error.bloqueo.mac", nil},
		{"bloquear", "00:00:00:00:00:00", "error.bloqueo.mac", nil},
		{"bloquear", "00:00:5E:00:53:09", "error.bloqueo.mac", nil},
		{"bloquear", "zz", "error.bloqueo.mac", nil},
		{"borrar", tablet, "error.accion.desconocida", nil},
		{"desbloquear", tablet, "error.bloqueo.no_esta", nil},
		{"desbloquear", "00:00:5e:00:53:0a", "error.bloqueo.del_controlador", nil},
		{"desbloquear", "00:00:5e:00:53:0b", "error.bloqueo.no_reconoce", nil},
		{"bloquear", tablet, "error.accion.origen", func(or *orders.Block) { or.Origin = "8.8.8.8" }},
		{"bloquear", tablet, "error.bloqueo.confirmar", func(or *orders.Block) { or.Confirmed = false }},
		{"bloquear", tablet, "error.pin.incorrecto", func(or *orders.Block) { or.PIN = "000000" }},
		{"bloquear", tablet, "error.accion.falta_id", func(or *orders.Block) { or.ID = "x" }},
	} {
		c, err := w.asks(x.action, x.mac, func(or *orders.Block) {
			if x.f != nil {
				x.f(or)
			}
		})
		w.failure(err, x.keyName)
		if c.ID != "" {
			t.Error(x, c)
		}
	}
	if l := w.e.Orders(); len(l) != 0 {
		t.Error("mandó", l)
	}
	// la que excluyó el controlador por un rato sí se puede bloquear de verdad
	if c, err := w.asks("bloquear", "00:00:5e:00:53:0a"); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

func TestBadUntouchables(t *testing.T) {
	w := withWifi(t)
	for n, v := range map[string]string{"vacía": `[]`, "nula": `null`, "nada": ``, "otro campo": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi","porque":"","quitar":true}]`, "mac mala": `[{"mac":"02","nombre":"Pi"}]`, "sin nombre": `[{"mac":"00:00:5e:00:53:01","nombre":" "}]`,
		"de más": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi"}] x`, "cortada": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi"}`} {
		if err := os.WriteFile(w.c.Untouchables(), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := w.asks("bloquear", tablet)
		w.failure(err, "error.bloqueo.intocables")
		if x := w.b.View(context.Background(), true); x.Untouchables != nil || x.NotReason == "" || x.State != "listo" {
			t.Errorf("%s: %+v", n, x)
		}
	}
	if l := w.e.Orders(); len(l) != 0 {
		t.Error(l)
	}
}

func TestLimitByHour(t *testing.T) {
	w := withWifi(t)
	for i := range byHour {
		if c, err := w.asks("bloquear", fmt.Sprintf("00:00:5e:00:53:%02x", 0x60+i)); err != nil || c.Phase != orders.Done {
			t.Fatal(i, err, c)
		}
	}
	w.starts() // reiniciar no los olvida
	_, err := w.asks("bloquear", tablet)
	w.failure(err, "error.bloqueo.tope")
	if f := fault.De(err); f.HTTP != 429 || f.Code != "tope" {
		t.Error(f)
	}
	if v := w.b.View(context.Background(), true); *v.Remain != 0 || v.Free == nil || !v.Free.Equal(w.now().Add(time.Hour)) {
		t.Errorf("%+v", v)
	}
	w.passes(-30 * time.Minute) // la hora regresó: siguen contando
	_, err = w.asks("bloquear", tablet)
	w.failure(err, "error.bloqueo.tope")
	if c, err := w.asks("desbloquear", "00:00:5e:00:53:60"); err != nil || c.Phase != orders.Done {
		t.Error("desbloquear no tiene tope", err, c)
	}
	w.passes(90*time.Minute + time.Second)
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

func TestCutsToHalf(t *testing.T) {
	for _, x := range []struct {
		n, cuts          string
		already          bool
		phase, remained  string
		keyName, session string
	}{
		{"antes de aplicar", "wireless exclusionlist", false, orders.Failed, "libre", "error.controlador.no_contesta", "no_aplica"},
		{"ya aplicado", "wireless exclusionlist", true, orders.Done, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al salir", "end", true, orders.Done, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al sacar", "wireless client", false, orders.Done, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al entrar", "configure terminal", true, orders.Failed, "libre", "error.controlador.no_contesta", "no_aplica"},
	} {
		t.Run(x.n, func(t *testing.T) {
			w := withWifi(t)
			w.e.With(func(e *fakeewc.Controller) { e.Cuts, e.AlreadyCuts = x.cuts, x.already })
			c, err := w.asks("bloquear", tablet)
			if err != nil || c.Phase != x.phase || c.Remained != x.remained || c.Texts["detalle"].Key != x.keyName || c.Session != x.session {
				t.Errorf("%v %+v", err, c)
			}
			n := 0
			for _, or := range w.e.Orders() {
				if strings.HasPrefix(or, "wireless exclusionlist") {
					n++
				}
			}
			if n > 1 {
				t.Error("repitió", w.e.Orders())
			}
		})
	}
}

// No se pudo leer de vuelta: no se sabe, y no se dice otra cosa.
func TestWithoutReadOfRound(t *testing.T) {
	w := withWifi(t)
	open := w.b.open
	n := 0
	w.b.open = func(ctx context.Context, c controller.Config) (*controller.Session, error) {
		if n++; n > 2 { // la lista de antes, el cambio, y ya no
			return nil, controller.ErrNotAnswers
		}
		return open(ctx, c)
	}
	w.e.With(func(e *fakeewc.Controller) { e.Cuts, e.AlreadyCuts = "wireless exclusionlist", true })
	c, err := w.asks("bloquear", tablet)
	if err != nil || c.Phase != orders.Review || c.Remained != "no_se_sabe" || c.Texts["detalle"].Key != "bloqueo.detalle.no_se_sabe" {
		t.Fatalf("%v %+v", err, c)
	}
	v := w.b.View(context.Background(), true)
	if v.State != "no_contesta" || v.Excluded == nil || v.Read == nil {
		t.Errorf("se queda lo último leído: %+v", v)
	}
}

func TestDeafAndRejection(t *testing.T) {
	w := withWifi(t)
	w.e.Set("0000.5e00.530b", fakeewc.Row{Description: "Vecino", Reason: "Manually excluded", Subtracts: "N/A"})
	w.e.With(func(e *fakeewc.Controller) { e.Deaf = true })
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "libre" || c.Texts["detalle"].Key != "bloqueo.detalle.no_quedo" {
		t.Errorf("%v %+v", err, c)
	}
	if c, err := w.asks("desbloquear", "00:00:5e:00:53:0b"); err != nil || c.Phase != orders.Failed || c.Remained != "bloqueado" || c.Texts["detalle"].Key != "bloqueo.detalle.sigue" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.With(func(e *fakeewc.Controller) {
		e.Deaf = false
		e.Denies["wireless exclusionlist"] = "% Authorization failed."
	})
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "libre" || c.Texts["detalle"].Key != "error.controlador.rechaza" || c.Session != "no_aplica" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.With(func(e *fakeewc.Controller) { clear(e.Denies); e.Denies["wireless client"] = "% Invalid input" })
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done || c.Remained != "bloqueado" || c.Session != "no_se_pudo" {
		t.Errorf("%v %+v", err, c)
	}
}

// Otro equipo en su dirección: no se autentica, y lo que se sabía se queda con su hora.
func TestChangeOfFingerprint(t *testing.T) {
	w := withWifi(t)
	w.e.Set(inPoint, fakeewc.Row{Description: "x", Reason: "Manually excluded", Subtracts: "N/A"})
	w.b.View(context.Background(), true)
	other, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	w.b.c.Address = other.Dir
	w.passes(2 * time.Minute)
	v := w.b.View(context.Background(), true)
	if v.State != "huella" || len(*v.Excluded) != 1 || !v.Read.Equal(w.now().Add(-2*time.Minute)) {
		t.Fatalf("%+v", v)
	}
	_, err = w.asks("desbloquear", tablet)
	w.failure(err, "error.controlador.huella")
	other.With(func(e *fakeewc.Controller) {
		if e.Entered != 0 || len(e.Said) != 0 {
			t.Error("se autenticó o mandó algo")
		}
	})
}

// A lo más una lectura por minuto, aunque falle y aunque miren muchos.
func TestNotInsists(t *testing.T) {
	w := withWifi(t)
	w.e.With(func(e *fakeewc.Controller) { e.Out = "algo raro\n" })
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			if v := w.b.View(context.Background(), true); v.State != "ilegible" || v.Excluded != nil {
				t.Errorf("%+v", v)
			}
		})
	}
	g.Wait()
	w.e.With(func(e *fakeewc.Controller) {
		if e.Connected != 1 {
			t.Error(e.Connected)
		}
	})
	w.passes(time.Minute)
	w.b.View(context.Background(), true)
	w.e.With(func(e *fakeewc.Controller) {
		if e.Connected != 2 {
			t.Error(e.Connected)
		}
	})
}

// El ejecutor se apagó a la mitad: al volver no escribe ni lee nada, y queda por revisar.
func TestRestartToHalf(t *testing.T) {
	w := withWifi(t)
	id := ids.New()
	j := `{"id":"` + id + `","accion":"bloquear","mac":"` + tablet + `","fase":"en_curso","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}`
	if err := os.WriteFile(w.c.Journal, []byte("\x00\x00basura\n"+j+"\n{\"id\":"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.starts()
	c, err := w.b.State(id)
	if err != nil || c.Phase != orders.Review || c.Remained != "no_se_sabe" {
		t.Fatalf("%v %+v", err, c)
	}
	w.starts()
	if c, err := w.b.State(id); err != nil || c.Phase != orders.Review || !c.End.Equal(w.now()) {
		t.Errorf("%v %+v", err, c)
	}
	w.e.With(func(e *fakeewc.Controller) {
		if e.Connected != 0 {
			t.Error("abrió conexión al arrancar")
		}
	})
	// el controlador se reinició: lo que no se guardó ya no está, y se ve
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done {
		t.Fatal(err, c)
	}
	w.e.Restart()
	w.passes(time.Minute)
	if v := w.b.View(context.Background(), true); len(*v.Excluded) != 0 {
		t.Error(*v.Excluded)
	}
}

// Se hizo intocable mientras se conectaba.
func TestUntouchableOfLastHour(t *testing.T) {
	w := withWifi(t)
	w.b.View(context.Background(), true)
	open := w.b.open
	w.b.open = func(ctx context.Context, c controller.Config) (*controller.Session, error) {
		if err := os.WriteFile(w.c.Untouchables(), []byte(`[{"mac":"`+tablet+`","nombre":"Nancy","porque":"suya"}]`), 0o600); err != nil {
			t.Error(err)
		}
		return open(ctx, c)
	}
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Failed || c.Texts["detalle"].Key != "error.bloqueo.intocable" || len(w.e.Orders()) != 0 {
		t.Errorf("%v %+v", err, c)
	}
}

// Estar excluida por un rato no es estar bloqueada.
func TestExcludedNotBlockedIs(t *testing.T) {
	w := withWifi(t)
	w.e.Set(inPoint, fakeewc.Row{Reason: "Wrong PSK", Subtracts: "58"})
	w.e.With(func(e *fakeewc.Controller) { e.Deaf = true })
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Failed || c.Remained != "libre" {
		t.Errorf("%v %+v", err, c)
	}
}

func TestOneToTime(t *testing.T) {
	w := withWifi(t)
	w.b.View(context.Background(), true)
	if !w.b.turn.TryLock() {
		t.Fatal()
	}
	_, err := w.asks("bloquear", tablet)
	w.failure(err, "error.bloqueo.ocupado")
	w.b.turn.Unlock()
	w.c.Journal = t.TempDir() // no se puede escribir ahí
	w.b.c.Journal = w.c.Journal
	_, err = w.asks("bloquear", tablet)
	w.failure(err, "error.ejecutor.sin_anotar")
	if l := w.e.Orders(); len(l) != 0 {
		t.Error(l)
	}
}

// mover: una copia de la carpeta sin ese archivo.
func move(t *testing.T, d, no string) string {
	t.Helper()
	n := t.TempDir()
	l, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x.Name() != no {
			b, err := os.ReadFile(filepath.Join(d, x.Name()))
			if err != nil || os.WriteFile(filepath.Join(n, x.Name()), b, 0o600) != nil {
				t.Fatal(err)
			}
		}
	}
	return n
}

// Mutación bloqueos.go: el tope se vuelve a mirar ya con el turno. Aquí los bloqueos de otro caen entre validar y tomar el turno
// (mientras se verifica el PIN).
func TestLimitOtherTimeWithTurn(t *testing.T) {
	w := withWifi(t)
	w.b.guard.now = func() time.Time {
		w.b.mu.Lock()
		for i := range byHour {
			id := ids.New()
			w.b.done[id] = &orders.WifiChange{ID: id, Action: orders.BlockClient, MAC: fmt.Sprintf("00:00:5e:00:53:%02x", i), Phase: orders.Done, Start: w.now()}
		}
		w.b.mu.Unlock()
		return w.now()
	}
	_, err := w.asks("bloquear", tablet)
	w.failure(err, "error.bloqueo.tope")
}
