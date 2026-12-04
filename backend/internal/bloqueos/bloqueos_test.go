package bloqueos

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/ordenes"
)

type falso struct {
	mu   sync.Mutex
	w    ordenes.Wifi
	c    *ordenes.CambioWifi // nulo: no lo conoce
	pide error
	ver  error
	tapa chan struct{} // no contesta hasta que se cierre
}

func (f *falso) Pedir(_ context.Context, metodo, ruta string, datos, destino any) error {
	f.mu.Lock()
	tapa := f.tapa
	f.mu.Unlock()
	if tapa != nil {
		<-tapa
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if ruta == "/wifi" && metodo == "GET" && f.ver != nil {
		return f.ver
	}
	var r any = f.w
	switch {
	case metodo == "POST":
		if f.pide != nil {
			return f.pide
		}
		o := datos.(ordenes.Bloqueo)
		r = ordenes.CambioWifi{ID: o.ID, Accion: o.Accion, MAC: o.MAC, Fase: ordenes.EnCurso, Inicio: time.Now().UTC()}
	case strings.HasPrefix(ruta, "/wifi/cambios/"):
		if f.c == nil {
			return fallo.NoExiste("no")
		}
		c := *f.c
		c.ID = strings.TrimPrefix(ruta, "/wifi/cambios/")
		r = c
	}
	j, _ := json.Marshal(r)
	return json.Unmarshal(j, destino)
}

type banco struct {
	s     *Servicio
	f     *falso
	bit   *bitacora.Bitacora
	mu    sync.Mutex
	va    []Cambio
	lista int
	linea int
}

func nuevo(t *testing.T) *banco {
	t.Helper()
	d := t.TempDir()
	op, err := base.Abrir(t.Context(), filepath.Join(d, "operacion.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	bit := bitacora.Nueva(op, filepath.Join(d, "ancla"), time.Now)
	ctx, fin := context.WithCancel(context.Background())
	b := &banco{f: &falso{}, bit: bit}
	log := slog.New(slog.DiscardHandler)
	ac := acciones.Nuevas(ctx, b.f, op, bit, time.Now, log, func(ordenes.Estado) {})
	b.s = Nuevo(ctx, op, bit, ac, time.Now, log)
	b.s.Avisar = func(c Cambio) { b.mu.Lock(); b.va = append(b.va, c); b.mu.Unlock() }
	b.s.Lista = func() { b.mu.Lock(); b.lista++; b.mu.Unlock() }
	b.s.Linea = func() { b.mu.Lock(); b.linea++; b.mu.Unlock() }
	t.Cleanup(func() { fin(); b.s.Esperar(); ac.Esperar(); op.Cerrar() })
	return b
}

func (b *banco) con(f func(*falso)) { b.f.mu.Lock(); f(b.f); b.f.mu.Unlock() }

func (b *banco) cambia(t *testing.T) Cambio {
	t.Helper()
	n := "Tableta"
	c, err := b.s.Cambiar(t.Context(), ordenes.Bloqueo{Accion: "bloquear", MAC: "00:00:5e:00:53:09"}, &n, "porque sí", "admin")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSigueYCierra(t *testing.T) {
	b := nuevo(t)
	b.con(func(f *falso) {
		f.c = &ordenes.CambioWifi{Accion: "bloquear", MAC: "00:00:5e:00:53:09", Fase: ordenes.EnCurso, Paso: "leyendo"}
	})
	c := b.cambia(t)
	time.Sleep(2 * sondeo)
	if x, err := b.s.Uno(t.Context(), c.ID); err != nil || x.Paso != "leyendo" {
		t.Errorf("%v %+v", err, x)
	}
	fin := time.Now().UTC()
	b.con(func(f *falso) {
		f.c = &ordenes.CambioWifi{Accion: "bloquear", MAC: "00:00:5e:00:53:09", Fase: ordenes.Hecha, Quedo: "bloqueado", Detalle: "Bloqueado", Crudo: "lo crudo 192.0.2.2", Fin: &fin}
	})
	b.s.Esperar()
	x, err := b.s.Uno(t.Context(), c.ID)
	if err != nil || x.Fase != ordenes.Hecha || x.Crudo != "" || x.Motivo != "porque sí" || *x.Nombre != "Tableta" {
		t.Errorf("%v %+v", err, x)
	}
	if len(b.va) != 3 || b.va[2].Crudo != "" || b.linea != 1 {
		t.Errorf("%d %+v", b.linea, b.va)
	}
	l, err := b.bit.De(t.Context(), "wifi: bloquear", "00:00:5e:00:53:09", time.Time{})
	if err != nil || len(l) != 2 || !strings.Contains(l[0].Detalle+l[1].Detalle, "lo crudo") {
		t.Errorf("%v %+v", err, l)
	}
	for _, f := range []string{ordenes.Hecha, ordenes.Revisar, ordenes.Fallo} {
		x.Fase = f
		if err := b.s.b.Tx(t.Context(), func(tx base.Consultor) error { return b.s.poner(t.Context(), tx, x) }); err != nil {
			t.Fatal(err)
		}
		e, err := b.s.Entre(t.Context(), fin.Add(-time.Minute), fin.Add(time.Minute))
		if err != nil || (len(e) == 1) != (f != ordenes.Fallo) || f == ordenes.Revisar && e[0].T.Clave != "linea.bloqueo.revisar" {
			t.Error(f, e, err)
		}
	}
}

// El ejecutor no lo conoce: primero se insiste; después, no se sabe.
func TestNoLoConoce(t *testing.T) {
	b := nuevo(t)
	b.s.espera = 3 * sondeo
	c := b.cambia(t)
	time.Sleep(sondeo * 3 / 2)
	if x, _ := b.s.Uno(t.Context(), c.ID); x.Fase != ordenes.EnCurso {
		t.Error("se rindió antes de tiempo", x)
	}
	b.s.Esperar()
	if x, err := b.s.Uno(t.Context(), c.ID); err != nil || x.Fase != ordenes.Revisar || x.Quedo != "no_se_sabe" || x.Fin == nil {
		t.Errorf("%v %+v", err, x)
	}
}

func TestRechazoYNoSeSabe(t *testing.T) {
	b := nuevo(t)
	b.con(func(f *falso) { f.pide = fallo.Conflicto("ya", "no") })
	if _, err := b.s.Cambiar(t.Context(), ordenes.Bloqueo{Accion: "bloquear", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin"); err == nil {
		t.Fatal()
	}
	if l, err := b.s.Todos(t.Context()); err != nil || len(l) != 0 {
		t.Error("lo negado no queda", l, err)
	}
	b.con(func(f *falso) { f.pide = firma.ErrSinRespuesta })
	b.s.espera = sondeo
	_, err := b.s.Cambiar(t.Context(), ordenes.Bloqueo{Accion: "bloquear", MAC: "00:00:5e:00:53:09"}, nil, "x", "admin")
	if f := fallo.De(err); f == nil || f.Texto.Clave != "error.ejecutor.no_se_sabe" || f.Detalle["cambio"] == nil {
		t.Error(err)
	}
	b.s.Esperar()
	if l, err := b.s.Todos(t.Context()); err != nil || len(l) != 1 || l[0].Fase != ordenes.Revisar {
		t.Error(l, err)
	}
}

func TestListaYHuella(t *testing.T) {
	b := nuevo(t)
	a, z := ordenes.Excluido{MAC: "00:00:5e:00:53:0a"}, ordenes.Excluido{MAC: "00:00:5e:00:53:0b"}
	mira := func(estado string, l *[]ordenes.Excluido, leer bool) {
		t.Helper()
		b.con(func(f *falso) { f.w = ordenes.Wifi{Estado: estado, Excluidos: l} })
		if _, err := b.s.Ver(t.Context(), leer); err != nil {
			t.Fatal(err)
		}
	}
	mira("listo", &[]ordenes.Excluido{a, z}, true)
	mira("listo", &[]ordenes.Excluido{z, a}, true) // el orden no es un cambio
	mira("no_contesta", nil, true)                 // ni dejar de saber
	mira("listo", &[]ordenes.Excluido{a, z}, true)
	if b.lista != 0 {
		t.Error(b.lista)
	}
	mira("listo", &[]ordenes.Excluido{a}, true)
	if b.lista != 1 {
		t.Error(b.lista)
	}
	cuantas := func() int {
		var w strings.Builder
		if err := b.bit.Exportar(t.Context(), &w); err != nil {
			t.Fatal(err)
		}
		return strings.Count(w.String(), "wifi: huella del controlador")
	}
	mira("huella", nil, false)
	for range 3 {
		mira("huella", nil, true)
	}
	mira("no_contesta", nil, true)
	mira("huella", nil, true)
	if n := cuantas(); n != 1 {
		t.Error("un renglón por cambio", n)
	}
	mira("listo", &[]ordenes.Excluido{a}, true)
	mira("huella", nil, true)
	if n := cuantas(); n != 2 {
		t.Error(n)
	}
}

// Quien mira no se queda esperando a un aparato.
func TestNoEspera(t *testing.T) {
	b := nuevo(t)
	tapa := make(chan struct{})
	b.con(func(f *falso) { f.tapa = tapa; f.w = ordenes.Wifi{Estado: "listo", Excluidos: &[]ordenes.Excluido{}} })
	ini := time.Now()
	_, err := b.s.Reciente(t.Context())
	if f := fallo.De(err); f == nil || f.HTTP != 503 || time.Since(ini) > 2*time.Second {
		t.Error(err, time.Since(ini))
	}
	close(tapa)
	b.s.Esperar()
	if b.lista != 1 {
		t.Error("al llegar no avisó", b.lista)
	}
	b.con(func(f *falso) { f.tapa = nil })
	if w, err := b.s.Reciente(t.Context()); err != nil || w.Estado != "listo" || b.lista != 1 {
		t.Error(w, err, b.lista)
	}
	tapa = make(chan struct{})
	b.con(func(f *falso) { f.tapa = tapa })
	if w, err := b.s.Reciente(t.Context()); err != nil || w.Estado != "listo" {
		t.Error("lo sabido hace poco vale", w, err)
	}
	b.s.ahora = func() time.Time { return time.Now().Add(time.Hour) }
	if w, err := b.s.Reciente(t.Context()); err == nil {
		t.Error("lo viejo no se da por nuevo", w)
	}
	close(tapa)
	b.s.Esperar()
	b.con(func(f *falso) { f.tapa = nil; f.ver = fallo.Equipo("x") })
	if _, err := b.s.Reciente(t.Context()); fallo.De(err) == nil || fallo.De(err).HTTP != 503 {
		t.Error(err)
	}
}

func TestSoloLosUltimos(t *testing.T) {
	b := nuevo(t)
	b.con(func(f *falso) { f.pide = errors.New("x") })
	if err := b.s.b.Tx(t.Context(), func(tx base.Consultor) error {
		for i := range maximo + 20 {
			c := Cambio{CambioWifi: ordenes.CambioWifi{ID: time.Unix(int64(i), 0).Format("20060102150405"), Fase: ordenes.Hecha}}
			if err := b.s.poner(t.Context(), tx, c); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(t.Context(), "INSERT INTO ajustes VALUES ('otra cosa', 'x')"); err != nil {
			return err
		}
		return b.s.podar(t.Context(), tx)
	}); err != nil {
		t.Fatal(err)
	}
	l, err := b.s.Todos(t.Context())
	if err != nil || len(l) != maximo || l[0].ID != time.Unix(maximo+19, 0).Format("20060102150405") {
		t.Error(len(l), err)
	}
}
