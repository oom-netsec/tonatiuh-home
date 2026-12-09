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

// Un rechazo enorme y con basura no llena el diario ni impide arrancar.
func TestHugeRejection(t *testing.T) {
	w := withWifi(t)
	garbage := "% " + strings.Repeat("\x02\x7f\u2028\x1bx", 190<<10/8) // \x01 es una pausa del simulador
	w.e.With(func(e *fakeewc.Controller) { e.Denies["wireless exclusionlist"] = garbage })
	c, err := w.asks("bloquear", tablet)
	if err != nil || c.Phase != orders.Failed || len(c.Raw) > 4<<10 {
		t.Fatalf("%v %s %d", err, c.Phase, len(c.Raw))
	}
	if !strings.HasPrefix(c.Raw, "el controlador rechazó la orden: % ") {
		t.Fatalf("%.200q", c.Raw)
	}
	if strings.ContainsAny(c.Raw, "\x02\x7f\x1b\u2028") {
		t.Error("controles en el crudo")
	}
	d, err := os.ReadFile(w.c.Journal)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(d)) {
		if len(l) > 8<<10 {
			t.Fatal("renglón de", len(l))
		}
	}
	w.starts()
	if x, err := w.b.State(c.ID); err != nil || x.Phase != orders.Failed {
		t.Fatal(err, x)
	}
}

// Un renglón larguísimo (de otra versión, o dañado) se salta: lo demás vale y el ejecutor arranca.
func TestJournalWithLineLength(t *testing.T) {
	w := withWifi(t)
	id := ids.New()
	good := `{"id":"` + id + `","accion":"bloquear","mac":"` + tablet + `","fase":"hecha","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}`
	length := `{"id":"` + ids.New() + `","crudo":"` + strings.Repeat(`\u0001`, 2<<20) + `"}`
	other := ids.New() // largo, aunque al final parezca uno bueno
	length += "\n" + `{"id":"` + other + `","accion":"bloquear","mac":"` + tablet + `","fase":"hecha","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}` + strings.Repeat(" ", 70<<10)
	if err := os.WriteFile(w.c.Journal, []byte(length+"\n"+good+"\n"+strings.Repeat("x", 3<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	w.starts()
	if x, err := w.b.State(id); err != nil || x.Phase != orders.Done {
		t.Fatal(err, x)
	}
	if _, err := w.b.State(other); err == nil {
		t.Error("tomó el final de uno largo")
	}
}

// Una lectura mala, y luego PIN malos o buenos: ninguno abre otra sesión antes del minuto.
func TestASessionByMinute(t *testing.T) {
	w := withWifi(t)
	w.e.With(func(e *fakeewc.Controller) { e.Out = "algo raro\n" })
	w.b.View(t.Context(), true)
	for _, p := range []string{"000000", "111111", ownPin, ownPin} {
		_, err := w.asks("bloquear", tablet, func(or *orders.Block) { or.PIN = p })
		w.failure(err, "error.controlador.ilegible")
	}
	w.e.With(func(e *fakeewc.Controller) {
		if e.Connected != 1 {
			t.Error("sesiones:", e.Connected)
		}
		e.Out = ""
	})
	w.passes(time.Minute)
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done {
		t.Error(err, c)
	}
}

// Se calla al leer de vuelta: se cierra esa sesión antes de abrir otra.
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
		case 1: // la lista de antes contesta; la de después, no
			w.e.With(func(e *fakeewc.Controller) { e.Silences, e.Answers = "show wireless", 1 })
		case 2:
			open := 1
			for range 100 {
				if w.e.With(func(e *fakeewc.Controller) { open = e.Open }); open == 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if open != 0 {
				t.Error("la anterior sigue abierta:", open)
			}
			w.e.With(func(e *fakeewc.Controller) { e.Silences = "" })
		}
		return open(ctx, c)
	}
	if c, err := w.asks("bloquear", tablet); err != nil || c.Phase != orders.Done || n != 2 {
		t.Errorf("%v %+v %d", err, c, n)
	}
}

// Entre que se validó y se conectó, alguien la bloqueó a mano: no se escribe nada.
func TestChangeToHalf(t *testing.T) {
	w := withWifi(t)
	w.b.View(t.Context(), true) // lista vigente: la validación no vuelve a leer
	w.e.Set(inPoint, fakeewc.Row{Description: "otro", Reason: "Manually excluded", Subtracts: "N/A"})
	c, err := w.asks("bloquear", tablet)
	if err != nil || c.Phase != orders.Failed || c.Texts["detalle"].Key != "error.bloqueo.ya" || len(w.e.Orders()) != 0 {
		t.Errorf("%v %+v %v", err, c, w.e.Orders())
	}
}

func TestSameIdTwoTimes(t *testing.T) {
	w := withWifi(t)
	or := orders.Block{ID: ids.New(), Action: "bloquear", MAC: tablet, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true}
	if _, err := w.b.Change(t.Context(), or); err != nil {
		t.Fatal(err)
	}
	w.b.Wait()
	or.Action = "desbloquear"
	_, err := w.b.Change(t.Context(), or)
	w.failure(err, "error.accion.falta_id")
}

// Quien pidió ya se fue: no se empieza nada.
func TestWasWhoRequested(t *testing.T) {
	w := withWifi(t)
	ctx, end := context.WithCancel(t.Context())
	end()
	_, err := w.b.Change(ctx, orders.Block{ID: ids.New(), Action: "bloquear", MAC: tablet, PIN: ownPin, Origin: "192.0.2.50", Confirmed: true})
	w.failure(err, "error.ejecutor.no_contesta")
	w.b.Wait()
	if len(w.e.Orders()) != 0 || w.b.View(t.Context(), false).InProgress != nil {
		t.Error(w.e.Orders())
	}
}
