package ejecutor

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

	"tonatiuh/backend/internal/controlador"
	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
)

const (
	tableta   = "00:00:5e:00:53:09"
	enPunto   = "0000.5e00.5309"
	laPi      = "00:00:5e:00:53:01"
	pinPropio = "482913"
)

type bancoWifi struct {
	t   *testing.T
	e   *ewcfalso.Controlador
	c   ConfigWifi
	g   *Guardia
	mu  sync.Mutex
	t0  time.Time
	b   *Bloqueos
	reg bytes.Buffer
}

func (w *bancoWifi) ahora() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.t0 }
func (w *bancoWifi) pasa(d time.Duration) {
	w.mu.Lock()
	w.t0 = w.t0.Add(d)
	w.mu.Unlock()
}

func (w *bancoWifi) arranca() {
	w.t.Helper()
	b, err := NuevosBloqueos(w.c, w.g, func(o string) string { return map[string]string{"192.0.2.50": "lan"}[o] }, slog.New(slog.NewTextHandler(&w.reg, nil)), w.ahora)
	if err != nil {
		w.t.Fatal(err)
	}
	w.b = b
	w.t.Cleanup(b.Esperar)
}

func (w *bancoWifi) archivo(n, v string) string {
	w.t.Helper()
	r := filepath.Join(w.t.TempDir(), n)
	if err := os.WriteFile(r, []byte(v), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return r
}

func conWifi(t *testing.T) *bancoWifi {
	t.Helper()
	e, err := ewcfalso.Nuevo()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Cerrar)
	w := &bancoWifi{t: t, e: e, t0: time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)}
	h, err := hashearCon(pinPropio, []byte("0123456789abcdef"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	w.g = NuevaGuardia(w.archivo("pin.env", "PIN_HASH="+h+"\n"), w.ahora)
	d := t.TempDir()
	e.Secretos(t, d, `[{"mac":"00:00:5E:00:53:01","nombre":"Pi","porque":"Servidor"}]`)
	w.c = ConfigWifi{Config: controlador.Config{Direccion: e.Dir, Carpeta: d}, Diario: filepath.Join(t.TempDir(), "bloqueos.jsonl")}
	w.arranca()
	return w
}

func (w *bancoWifi) pide(accion, mac string, f ...func(*ordenes.Bloqueo)) (ordenes.CambioWifi, error) {
	o := ordenes.Bloqueo{ID: ids.Nuevo(), Accion: accion, MAC: mac, PIN: pinPropio, Origen: "192.0.2.50", Confirmado: true}
	for _, x := range f {
		x(&o)
	}
	c, err := w.b.Cambiar(context.Background(), o)
	w.b.Esperar()
	if err == nil {
		c, err = w.b.Estado(c.ID)
	}
	return c, err
}

func (w *bancoWifi) falla(err error, clave string) {
	w.t.Helper()
	f := fallo.De(err)
	if f == nil || f.Texto == nil || f.Texto.Clave != clave {
		w.t.Errorf("quería %s: %v", clave, err)
	}
}

func TestBloquearYDesbloquear(t *testing.T) {
	w := conWifi(t)
	c, err := w.pide("bloquear", tableta)
	if err != nil || c.Fase != ordenes.Hecha || c.Quedo != "bloqueado" || c.Sesion != "se_pidio" || c.Detalle != "Bloqueado: está en la lista del controlador" || c.Fin == nil || c.Paso != "" {
		t.Fatalf("%v %+v", err, c)
	}
	if f := w.e.Lista()[enPunto]; f.Descripcion != ordenes.Marca(c.ID) {
		t.Error(f)
	}
	v := w.b.Ver(context.Background(), true)
	if v.Estado != "listo" || v.Excluidos == nil || len(*v.Excluidos) != 1 || (*v.Excluidos)[0].Marca != ordenes.Marca(c.ID) || *v.Quedan != 4 || v.EnCurso != nil || (*v.Intocables)[0].MAC != laPi {
		t.Fatalf("%+v", v)
	}
	_, err = w.pide("bloquear", tableta)
	w.falla(err, "error.bloqueo.ya")
	if c, err = w.pide("desbloquear", tableta); err != nil || c.Fase != ordenes.Hecha || c.Quedo != "libre" || c.Sesion != "no_aplica" {
		t.Fatalf("%v %+v", err, c)
	}
	if v := w.b.Ver(context.Background(), true); *v.Quedan != 4 || len(*v.Excluidos) != 0 {
		t.Error("desbloquear no cuenta", *v.Quedan, *v.Excluidos)
	}
	if strings.Contains(fmt.Sprint(w.e.Ordenes()), "write") {
		t.Error("guardó")
	}
}

// Sin configurar no se abre nada ni se gasta un PIN.
func TestApagado(t *testing.T) {
	w := conWifi(t)
	entera := w.c
	for n, f := range map[string]func(){
		"direccion":  func() { w.c.Direccion = "" },
		"usuario":    func() { w.c.Carpeta = mover(t, entera.Carpeta, "ewc_usuario") },
		"llave":      func() { w.c.Carpeta = mover(t, entera.Carpeta, "ewc_ed25519") },
		"huella":     func() { w.c.Carpeta = mover(t, entera.Carpeta, "ewc_host") },
		"intocables": func() { w.c.Carpeta = mover(t, entera.Carpeta, "ewc_intocables.json") },
	} {
		w.c = entera
		f()
		w.arranca()
		_, err := w.pide("bloquear", tableta, func(o *ordenes.Bloqueo) { o.PIN = "malo" })
		w.falla(err, "error.bloqueo.no_configurado")
		if v := w.b.Ver(context.Background(), true); v.Estado != "no_configurado" || !slices.Equal(v.Faltan, []string{n}) || v.Excluidos != nil || v.Leido != nil {
			t.Errorf("%s: %+v", n, v)
		}
	}
	w.c = ConfigWifi{}
	w.arranca()
	if v := w.b.Ver(context.Background(), true); len(v.Faltan) != 5 {
		t.Error(v.Faltan)
	}
	w.e.Con(func(e *ewcfalso.Controlador) {
		if e.Conecto != 0 {
			t.Error("abrió conexión")
		}
	})
	if w.g.fallos != 0 {
		t.Error("gastó un PIN")
	}
}

func TestNiega(t *testing.T) {
	w := conWifi(t)
	w.e.Poner("0000.5e00.530a", ewcfalso.Fila{Razon: "Wrong PSK", Resta: "58"})
	w.e.Poner("0000.5e00.530b", ewcfalso.Fila{Razon: "Rara", Resta: "?"})
	for _, x := range []struct {
		accion, mac, clave string
		f                  func(*ordenes.Bloqueo)
	}{
		{"bloquear", laPi, "error.bloqueo.intocable", nil},
		{"bloquear", "ff:ff:ff:ff:ff:ff", "error.bloqueo.mac", nil},
		{"bloquear", "01:00:5e:00:00:01", "error.bloqueo.mac", nil},
		{"bloquear", "00:00:00:00:00:00", "error.bloqueo.mac", nil},
		{"bloquear", "00:00:5E:00:53:09", "error.bloqueo.mac", nil},
		{"bloquear", "zz", "error.bloqueo.mac", nil},
		{"borrar", tableta, "error.accion.desconocida", nil},
		{"desbloquear", tableta, "error.bloqueo.no_esta", nil},
		{"desbloquear", "00:00:5e:00:53:0a", "error.bloqueo.del_controlador", nil},
		{"desbloquear", "00:00:5e:00:53:0b", "error.bloqueo.no_reconoce", nil},
		{"bloquear", tableta, "error.accion.origen", func(o *ordenes.Bloqueo) { o.Origen = "8.8.8.8" }},
		{"bloquear", tableta, "error.bloqueo.confirmar", func(o *ordenes.Bloqueo) { o.Confirmado = false }},
		{"bloquear", tableta, "error.pin.incorrecto", func(o *ordenes.Bloqueo) { o.PIN = "000000" }},
		{"bloquear", tableta, "error.accion.falta_id", func(o *ordenes.Bloqueo) { o.ID = "x" }},
	} {
		c, err := w.pide(x.accion, x.mac, func(o *ordenes.Bloqueo) {
			if x.f != nil {
				x.f(o)
			}
		})
		w.falla(err, x.clave)
		if c.ID != "" {
			t.Error(x, c)
		}
	}
	if l := w.e.Ordenes(); len(l) != 0 {
		t.Error("mandó", l)
	}
	// la que excluyó el controlador por un rato sí se puede bloquear de verdad
	if c, err := w.pide("bloquear", "00:00:5e:00:53:0a"); err != nil || c.Fase != ordenes.Hecha {
		t.Error(err, c)
	}
}

func TestIntocablesMalas(t *testing.T) {
	w := conWifi(t)
	for n, v := range map[string]string{"vacía": `[]`, "nula": `null`, "nada": ``, "otro campo": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi","porque":"","quitar":true}]`, "mac mala": `[{"mac":"02","nombre":"Pi"}]`, "sin nombre": `[{"mac":"00:00:5e:00:53:01","nombre":" "}]`,
		"de más": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi"}] x`, "cortada": `[{"mac":"00:00:5e:00:53:01","nombre":"Pi"}`} {
		if err := os.WriteFile(w.c.Intocables(), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := w.pide("bloquear", tableta)
		w.falla(err, "error.bloqueo.intocables")
		if x := w.b.Ver(context.Background(), true); x.Intocables != nil || x.MotivoNo == "" || x.Estado != "listo" {
			t.Errorf("%s: %+v", n, x)
		}
	}
	if l := w.e.Ordenes(); len(l) != 0 {
		t.Error(l)
	}
}

func TestTopePorHora(t *testing.T) {
	w := conWifi(t)
	for i := range porHora {
		if c, err := w.pide("bloquear", fmt.Sprintf("00:00:5e:00:53:%02x", 0x60+i)); err != nil || c.Fase != ordenes.Hecha {
			t.Fatal(i, err, c)
		}
	}
	w.arranca() // reiniciar no los olvida
	_, err := w.pide("bloquear", tableta)
	w.falla(err, "error.bloqueo.tope")
	if f := fallo.De(err); f.HTTP != 429 || f.Codigo != "tope" {
		t.Error(f)
	}
	if v := w.b.Ver(context.Background(), true); *v.Quedan != 0 || v.Libre == nil || !v.Libre.Equal(w.ahora().Add(time.Hour)) {
		t.Errorf("%+v", v)
	}
	w.pasa(-30 * time.Minute) // la hora regresó: siguen contando
	_, err = w.pide("bloquear", tableta)
	w.falla(err, "error.bloqueo.tope")
	if c, err := w.pide("desbloquear", "00:00:5e:00:53:60"); err != nil || c.Fase != ordenes.Hecha {
		t.Error("desbloquear no tiene tope", err, c)
	}
	w.pasa(90*time.Minute + time.Second)
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha {
		t.Error(err, c)
	}
}

func TestSeCortaALaMitad(t *testing.T) {
	for _, x := range []struct {
		n, corta      string
		ya            bool
		fase, quedo   string
		clave, sesion string
	}{
		{"antes de aplicar", "wireless exclusionlist", false, ordenes.Fallo, "libre", "error.controlador.no_contesta", "no_aplica"},
		{"ya aplicado", "wireless exclusionlist", true, ordenes.Hecha, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al salir", "end", true, ordenes.Hecha, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al sacar", "wireless client", false, ordenes.Hecha, "bloqueado", "bloqueo.detalle.sin_sacar", "no_se_pudo"},
		{"al entrar", "configure terminal", true, ordenes.Fallo, "libre", "error.controlador.no_contesta", "no_aplica"},
	} {
		t.Run(x.n, func(t *testing.T) {
			w := conWifi(t)
			w.e.Con(func(e *ewcfalso.Controlador) { e.Corta, e.CortaYa = x.corta, x.ya })
			c, err := w.pide("bloquear", tableta)
			if err != nil || c.Fase != x.fase || c.Quedo != x.quedo || c.Textos["detalle"].Clave != x.clave || c.Sesion != x.sesion {
				t.Errorf("%v %+v", err, c)
			}
			n := 0
			for _, o := range w.e.Ordenes() {
				if strings.HasPrefix(o, "wireless exclusionlist") {
					n++
				}
			}
			if n > 1 {
				t.Error("repitió", w.e.Ordenes())
			}
		})
	}
}

// No se pudo leer de vuelta: no se sabe, y no se dice otra cosa.
func TestSinLeerDeVuelta(t *testing.T) {
	w := conWifi(t)
	abrir := w.b.abrir
	n := 0
	w.b.abrir = func(ctx context.Context, c controlador.Config) (*controlador.Sesion, error) {
		if n++; n > 2 { // la lista de antes, el cambio, y ya no
			return nil, controlador.ErrNoContesta
		}
		return abrir(ctx, c)
	}
	w.e.Con(func(e *ewcfalso.Controlador) { e.Corta, e.CortaYa = "wireless exclusionlist", true })
	c, err := w.pide("bloquear", tableta)
	if err != nil || c.Fase != ordenes.Revisar || c.Quedo != "no_se_sabe" || c.Textos["detalle"].Clave != "bloqueo.detalle.no_se_sabe" {
		t.Fatalf("%v %+v", err, c)
	}
	v := w.b.Ver(context.Background(), true)
	if v.Estado != "no_contesta" || v.Excluidos == nil || v.Leido == nil {
		t.Errorf("se queda lo último leído: %+v", v)
	}
}

func TestSordoYRechazo(t *testing.T) {
	w := conWifi(t)
	w.e.Poner("0000.5e00.530b", ewcfalso.Fila{Descripcion: "Vecino", Razon: "Manually excluded", Resta: "N/A"})
	w.e.Con(func(e *ewcfalso.Controlador) { e.Sordo = true })
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Fallo || c.Quedo != "libre" || c.Textos["detalle"].Clave != "bloqueo.detalle.no_quedo" {
		t.Errorf("%v %+v", err, c)
	}
	if c, err := w.pide("desbloquear", "00:00:5e:00:53:0b"); err != nil || c.Fase != ordenes.Fallo || c.Quedo != "bloqueado" || c.Textos["detalle"].Clave != "bloqueo.detalle.sigue" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *ewcfalso.Controlador) {
		e.Sordo = false
		e.Niega["wireless exclusionlist"] = "% Authorization failed."
	})
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Fallo || c.Quedo != "libre" || c.Textos["detalle"].Clave != "error.controlador.rechaza" || c.Sesion != "no_aplica" {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *ewcfalso.Controlador) { clear(e.Niega); e.Niega["wireless client"] = "% Invalid input" })
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha || c.Quedo != "bloqueado" || c.Sesion != "no_se_pudo" {
		t.Errorf("%v %+v", err, c)
	}
}

// Otro equipo en su dirección: no se autentica, y lo que se sabía se queda con su hora.
func TestCambioDeHuella(t *testing.T) {
	w := conWifi(t)
	w.e.Poner(enPunto, ewcfalso.Fila{Descripcion: "x", Razon: "Manually excluded", Resta: "N/A"})
	w.b.Ver(context.Background(), true)
	otro, err := ewcfalso.Nuevo()
	if err != nil {
		t.Fatal(err)
	}
	defer otro.Cerrar()
	w.b.c.Direccion = otro.Dir
	w.pasa(2 * time.Minute)
	v := w.b.Ver(context.Background(), true)
	if v.Estado != "huella" || len(*v.Excluidos) != 1 || !v.Leido.Equal(w.ahora().Add(-2*time.Minute)) {
		t.Fatalf("%+v", v)
	}
	_, err = w.pide("desbloquear", tableta)
	w.falla(err, "error.controlador.huella")
	otro.Con(func(e *ewcfalso.Controlador) {
		if e.Entro != 0 || len(e.Dichas) != 0 {
			t.Error("se autenticó o mandó algo")
		}
	})
}

// A lo más una lectura por minuto, aunque falle y aunque miren muchos.
func TestNoInsiste(t *testing.T) {
	w := conWifi(t)
	w.e.Con(func(e *ewcfalso.Controlador) { e.Salida = "algo raro\n" })
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			if v := w.b.Ver(context.Background(), true); v.Estado != "ilegible" || v.Excluidos != nil {
				t.Errorf("%+v", v)
			}
		})
	}
	g.Wait()
	w.e.Con(func(e *ewcfalso.Controlador) {
		if e.Conecto != 1 {
			t.Error(e.Conecto)
		}
	})
	w.pasa(time.Minute)
	w.b.Ver(context.Background(), true)
	w.e.Con(func(e *ewcfalso.Controlador) {
		if e.Conecto != 2 {
			t.Error(e.Conecto)
		}
	})
}

// El ejecutor se apagó a la mitad: al volver no escribe ni lee nada, y queda por revisar.
func TestReinicioALaMitad(t *testing.T) {
	w := conWifi(t)
	id := ids.Nuevo()
	j := `{"id":"` + id + `","accion":"bloquear","mac":"` + tableta + `","fase":"en_curso","inicio":"2026-12-01T17:59:00Z","fin":null,"detalle":""}`
	if err := os.WriteFile(w.c.Diario, []byte("\x00\x00basura\n"+j+"\n{\"id\":"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.arranca()
	c, err := w.b.Estado(id)
	if err != nil || c.Fase != ordenes.Revisar || c.Quedo != "no_se_sabe" {
		t.Fatalf("%v %+v", err, c)
	}
	w.arranca()
	if c, err := w.b.Estado(id); err != nil || c.Fase != ordenes.Revisar || !c.Fin.Equal(w.ahora()) {
		t.Errorf("%v %+v", err, c)
	}
	w.e.Con(func(e *ewcfalso.Controlador) {
		if e.Conecto != 0 {
			t.Error("abrió conexión al arrancar")
		}
	})
	// el controlador se reinició: lo que no se guardó ya no está, y se ve
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Hecha {
		t.Fatal(err, c)
	}
	w.e.Reiniciar()
	w.pasa(time.Minute)
	if v := w.b.Ver(context.Background(), true); len(*v.Excluidos) != 0 {
		t.Error(*v.Excluidos)
	}
}

// Se hizo intocable mientras se conectaba.
func TestIntocableDeUltimaHora(t *testing.T) {
	w := conWifi(t)
	w.b.Ver(context.Background(), true)
	abrir := w.b.abrir
	w.b.abrir = func(ctx context.Context, c controlador.Config) (*controlador.Sesion, error) {
		if err := os.WriteFile(w.c.Intocables(), []byte(`[{"mac":"`+tableta+`","nombre":"Nancy","porque":"suya"}]`), 0o600); err != nil {
			t.Error(err)
		}
		return abrir(ctx, c)
	}
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Fallo || c.Textos["detalle"].Clave != "error.bloqueo.intocable" || len(w.e.Ordenes()) != 0 {
		t.Errorf("%v %+v", err, c)
	}
}

// Estar excluida por un rato no es estar bloqueada.
func TestExcluidaNoEsBloqueada(t *testing.T) {
	w := conWifi(t)
	w.e.Poner(enPunto, ewcfalso.Fila{Razon: "Wrong PSK", Resta: "58"})
	w.e.Con(func(e *ewcfalso.Controlador) { e.Sordo = true })
	if c, err := w.pide("bloquear", tableta); err != nil || c.Fase != ordenes.Fallo || c.Quedo != "libre" {
		t.Errorf("%v %+v", err, c)
	}
}

func TestUnoALaVez(t *testing.T) {
	w := conWifi(t)
	w.b.Ver(context.Background(), true)
	if !w.b.turno.TryLock() {
		t.Fatal()
	}
	_, err := w.pide("bloquear", tableta)
	w.falla(err, "error.bloqueo.ocupado")
	w.b.turno.Unlock()
	w.c.Diario = t.TempDir() // no se puede escribir ahí
	w.b.c.Diario = w.c.Diario
	_, err = w.pide("bloquear", tableta)
	w.falla(err, "error.ejecutor.sin_anotar")
	if l := w.e.Ordenes(); len(l) != 0 {
		t.Error(l)
	}
}

// mover: una copia de la carpeta sin ese archivo.
func mover(t *testing.T, d, sin string) string {
	t.Helper()
	n := t.TempDir()
	l, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x.Name() != sin {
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
func TestTopeOtraVezConElTurno(t *testing.T) {
	w := conWifi(t)
	w.b.guardia.ahora = func() time.Time {
		w.b.mu.Lock()
		for i := range porHora {
			id := ids.Nuevo()
			w.b.hechos[id] = &ordenes.CambioWifi{ID: id, Accion: ordenes.Bloquear, MAC: fmt.Sprintf("00:00:5e:00:53:%02x", i), Fase: ordenes.Hecha, Inicio: w.ahora()}
		}
		w.b.mu.Unlock()
		return w.ahora()
	}
	_, err := w.pide("bloquear", tableta)
	w.falla(err, "error.bloqueo.tope")
}
