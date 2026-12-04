package ejecutor

import (
	"context"

	"os"
	"strings"
	"testing"
	"time"
	"tonatiuh/backend/internal/controlador"

	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
)

// Un rechazo enorme y con basura no llena el diario ni impide arrancar.
func TestRechazoEnorme(t *testing.T) {
	w := conWifi(t)
	basura := "% " + strings.Repeat("\x02\x7f\u2028\x1bx", 190<<10/8) // \x01 es una pausa del simulador
	w.e.Con(func(e *ewcfalso.Controlador) { e.Niega["wireless exclusionlist"] = basura })
	c, err := w.pide("bloquear", tableta)
	if err != nil || c.Fase != ordenes.Fallo || len(c.Crudo) > 4<<10 {
		t.Fatalf("%v %s %d", err, c.Fase, len(c.Crudo))
	}
	if !strings.HasPrefix(c.Crudo, "el controlador rechazó la orden: % ") {
		t.Fatalf("%.200q", c.Crudo)
	}
	if strings.ContainsAny(c.Crudo, "\x02\x7f\x1b\u2028") {
		t.Error("controles en el crudo")
	}
	d, err := os.ReadFile(w.c.Diario)
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(d)) {
		if len(l) > 8<<10 {
			t.Fatal("renglón de", len(l))
		}
	}
	w.arranca()
	if x, err := w.b.Estado(c.ID); err != nil || x.Fase != ordenes.Fallo {
		t.Fatal(err, x)
	}
}

// Un renglón larguísimo (de otra versión, o dañado) se salta: lo demás vale y el ejecutor arranca.
func TestDiarioConRenglonLargo(t *testing.T) {
	w := conWifi(t)
	id := ids.Nuevo()
	bueno := `{"id":"` + id + `","accion":"bloquear","mac":"` + tableta + `","fase":"hecha","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}`
	largo := `{"id":"` + ids.Nuevo() + `","crudo":"` + strings.Repeat(`\u0001`, 2<<20) + `"}`
	otro := ids.Nuevo() // largo, aunque al final parezca uno bueno
	largo += "\n" + `{"id":"` + otro + `","accion":"bloquear","mac":"` + tableta + `","fase":"hecha","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}` + strings.Repeat(" ", 70<<10)
	if err := os.WriteFile(w.c.Diario, []byte(largo+"\n"+bueno+"\n"+strings.Repeat("x", 3<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	w.arranca()
	if x, err := w.b.Estado(id); err != nil || x.Fase != ordenes.Hecha {
		t.Fatal(err, x)
	}
	if _, err := w.b.Estado(otro); err == nil {
		t.Error("tomó el final de uno largo")
	}
}

// Una lectura mala, y luego PIN malos o buenos: ninguno abre otra sesión antes del minuto.
func TestUnaSesionPorMinuto(t *testing.T) {
	w := conWifi(t)
	w.e.Con(func(e *ewcfalso.Controlador) { e.Salida = "algo raro\n" })
	w.b.Ver(t.Context(), true)
	for _, p := range []string{"000000", "111111", pinPropio, pinPropio} {
		_, err := w.pide("bloquear", tableta, func(o *ordenes.Bloqueo) { o.PIN = p })
		w.falla(err, "error.controlador.ilegible")
	}
	w.e.Con(func(e *ewcfalso.Controlador) {
		if e.Conecto != 1 {
			t.Error("sesiones:", e.Conecto)
		}
		e.Salida = ""
	})
	w.pasa(time.Minute)
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha {
		t.Error(err, c)
	}
}

// Se calla al leer de vuelta: se cierra esa sesión antes de abrir otra.
func TestCierraAntesDeReconectar(t *testing.T) {
	antes := controlador.TopeOrden
	controlador.TopeOrden = 300 * time.Millisecond
	t.Cleanup(func() { controlador.TopeOrden = antes })
	w := conWifi(t)
	w.b.Ver(t.Context(), true)
	n := 0
	abrir := w.b.abrir
	w.b.abrir = func(ctx context.Context, c controlador.Config) (*controlador.Sesion, error) {
		switch n++; n {
		case 1: // la lista de antes contesta; la de después, no
			w.e.Con(func(e *ewcfalso.Controlador) { e.Calla, e.Contesta = "show wireless", 1 })
		case 2:
			abiertas := 1
			for range 100 {
				if w.e.Con(func(e *ewcfalso.Controlador) { abiertas = e.Abiertas }); abiertas == 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if abiertas != 0 {
				t.Error("la anterior sigue abierta:", abiertas)
			}
			w.e.Con(func(e *ewcfalso.Controlador) { e.Calla = "" })
		}
		return abrir(ctx, c)
	}
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha || n != 2 {
		t.Errorf("%v %+v %d", err, c, n)
	}
}

// Entre que se validó y se conectó, alguien la bloqueó a mano: no se escribe nada.
func TestCambioALaMitad(t *testing.T) {
	w := conWifi(t)
	w.b.Ver(t.Context(), true) // lista vigente: la validación no vuelve a leer
	w.e.Poner(enPunto, ewcfalso.Fila{Descripcion: "otro", Razon: "Manually excluded", Resta: "N/A"})
	c, err := w.pide("bloquear", tableta)
	if err != nil || c.Fase != ordenes.Fallo || c.Textos["detalle"].Clave != "error.bloqueo.ya" || len(w.e.Ordenes()) != 0 {
		t.Errorf("%v %+v %v", err, c, w.e.Ordenes())
	}
}

func TestMismoIDDosVeces(t *testing.T) {
	w := conWifi(t)
	o := ordenes.Bloqueo{ID: ids.Nuevo(), Accion: "bloquear", MAC: tableta, PIN: pinPropio, Origen: "192.0.2.50", Confirmado: true}
	if _, err := w.b.Cambiar(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	w.b.Esperar()
	o.Accion = "desbloquear"
	_, err := w.b.Cambiar(t.Context(), o)
	w.falla(err, "error.accion.falta_id")
}

// Quien pidió ya se fue: no se empieza nada.
func TestSeFueQuienPidio(t *testing.T) {
	w := conWifi(t)
	ctx, fin := context.WithCancel(t.Context())
	fin()
	_, err := w.b.Cambiar(ctx, ordenes.Bloqueo{ID: ids.Nuevo(), Accion: "bloquear", MAC: tableta, PIN: pinPropio, Origen: "192.0.2.50", Confirmado: true})
	w.falla(err, "error.ejecutor.no_contesta")
	w.b.Esperar()
	if len(w.e.Ordenes()) != 0 || w.b.Ver(t.Context(), false).EnCurso != nil {
		t.Error(w.e.Ordenes())
	}
}
