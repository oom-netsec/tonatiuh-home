package versiones

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/textos/catalogo"
)

func init() { catalogo.Vigilar() }

const ap, sw = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-000000000002"

type banco struct {
	t      *testing.T
	op     *base.Base
	s      *Servicio
	ahora  time.Time
	avisos []string
}

func nuevo(t *testing.T) *banco {
	t.Helper()
	b := &banco{t: t, ahora: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	var err error
	if b.op, err = base.Abrir(t.Context(), filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.op.Cerrar() })
	b.reinicia()
	return b
}

func (b *banco) reinicia() {
	b.t.Helper()
	s, err := Nuevo(b.t.Context(), b.op, func() time.Time { return b.ahora }, slog.New(slog.DiscardHandler))
	if err != nil {
		b.t.Fatal(err)
	}
	s.Casar = func(v lectura.Version) (string, bool) {
		e, hay := map[string]string{"192.0.2.4": ap, "192.0.2.2": sw, "": sw}[v.IP]
		return e, hay
	}
	s.Nombre = func(e string) (string, string) {
		if e == ap {
			return "AP Norte", "otro"
		}
		return "Switch", "switch"
	}
	s.Cambio = func(e string) { b.avisos = append(b.avisos, e) }
	b.s = s
}

func (b *banco) lee(v lectura.Version) *Leido {
	v.IP, v.Fuente = "192.0.2.4", "restconf"
	if v.Leido.IsZero() {
		v.Leido = b.ahora
	}
	b.s.Recibir(b.t.Context(), []lectura.Version{v})
	return b.s.De(ap)
}

func TestHistoria(t *testing.T) {
	b := nuevo(t)
	x := b.lee(lectura.Version{Version: "17.15.5", Serie: "EJ1"})
	t0 := b.ahora
	if x == nil || len(x.Cambios) != 0 || !x.Primera.Equal(t0) || len(b.avisos) != 1 {
		t.Fatalf("la primera vez no es un cambio: %+v %v", x, b.avisos)
	}
	b.ahora = b.ahora.Add(6 * time.Hour)
	if x = b.lee(lectura.Version{Version: "17.15.5", Serie: "EJ1"}); len(x.Cambios) != 0 || !x.Ultima.Equal(b.ahora) || !x.Primera.Equal(t0) || len(b.avisos) != 1 {
		t.Fatalf("%+v", x)
	}
	vista := b.ahora
	b.ahora = b.ahora.Add(6 * time.Hour) // dejó de decirla: no es un cambio
	if x = b.lee(lectura.Version{Serie: "EJ1"}); len(x.Cambios) != 0 || x.Ahora["version"] != "" {
		t.Fatalf("%+v", x)
	}
	b.reinicia() // lo sabido sobrevive
	b.ahora = b.ahora.Add(6 * time.Hour)
	x = b.lee(lectura.Version{Version: "17.15.6", Serie: "EJ1", SO: "IOS XE"})
	if len(x.Cambios) != 1 || x.Cambios[0].Antes != "17.15.5" || x.Cambios[0].Despues != "17.15.6" || x.Cambios[0].Campo != "version" || !x.Cambios[0].Cuando.Equal(vista) || !x.Cambios[0].Hasta.Equal(b.ahora) || !x.Primera.Equal(b.ahora) {
		t.Fatalf("%+v", x)
	}
	if len(b.avisos) != 2 || b.avisos[1] != ap {
		t.Error(b.avisos)
	}
	b.reinicia()
	if y := b.s.De(ap); len(y.Cambios) != 1 || y.Cambios[0].ID != x.Cambios[0].ID {
		t.Fatalf("%+v", y)
	}
	l := b.s.Entre(b.ahora.Add(-time.Minute), b.ahora.Add(time.Minute))
	if len(l) != 1 || l[0].Quien != nil || l[0].Tipo != "version" || l[0].Carril != "otros" || l[0].EquipoID != ap || l[0].Equipo != "otro" || l[0].NoSe[0].Campo != "quien" || l[0].Que != "Se vio otra versión en AP Norte: 17.15.5 → 17.15.6" {
		t.Errorf("%+v", l)
	}
	if l := b.s.Entre(b.ahora.Add(time.Minute), b.ahora.Add(time.Hour)); len(l) != 0 {
		t.Error(l)
	}
	b.s.Nombre = func(string) (string, string) { return "", "" }
	if l := b.s.Entre(b.ahora.Add(-time.Minute), b.ahora.Add(time.Minute)); len(l) != 0 {
		t.Error("de un equipo que ya no está", l)
	}
}

func TestNoSeAtribuye(t *testing.T) {
	b := nuevo(t)
	b.s.Recibir(t.Context(), []lectura.Version{
		{IP: "192.0.2.99", Version: "1", Fuente: "snmp", Leido: b.ahora},
		{IP: "192.0.2.4", Version: "1", Fuente: "inventada", Leido: b.ahora},
		{IP: "192.0.2.4", Version: "1", Fuente: "snmp"},
		{IP: "192.0.2.4", Version: "con\x00control", Serie: strings.Repeat("x", 121), Fuente: "snmp", Leido: b.ahora},
		{IP: "192.0.2.4", Fuente: "snmp", Leido: b.ahora},
		{IP: "192.0.2.4", Version: "1", Fuente: "snmp", Leido: b.ahora.Add(time.Hour)},
	})
	if x := b.s.De(ap); x != nil {
		t.Errorf("%+v", x)
	}
	b.s.Recibir(t.Context(), []lectura.Version{{Version: "6.6", Fuente: "sistema", Leido: b.ahora}})
	if x := b.s.De(sw); x == nil || x.Fuente != "sistema" {
		t.Errorf("%+v", x)
	}
}

func TestViejasYHora(t *testing.T) {
	b := nuevo(t)
	b.lee(lectura.Version{Version: "2"})
	if x := b.lee(lectura.Version{Version: "1", Leido: b.ahora.Add(-time.Hour)}); x.Ahora["version"] != "2" || len(x.Cambios) != 0 {
		t.Fatalf("una lectura vieja no cambia nada: %+v", x)
	}
	if x := b.lee(lectura.Version{Version: "1"}); len(x.Cambios) != 0 {
		t.Fatalf("ni la misma: %+v", x)
	}
	b.ahora = b.ahora.AddDate(3, 0, 0) // la hora se adelantó años…
	b.lee(lectura.Version{Version: "2"})
	b.ahora = b.ahora.AddDate(-3, 0, 1) // …y se corrigió
	x := b.lee(lectura.Version{Version: "3"})
	if x.Ahora["version"] != "3" || !x.Ultima.Equal(b.ahora) || len(x.Cambios) != 1 || x.Cambios[0].Cuando.After(x.Cambios[0].Hasta) {
		t.Fatalf("%+v", x)
	}
	b.reinicia()
	if y := b.s.De(ap); !y.Ultima.Equal(b.ahora) {
		t.Errorf("%+v", y)
	}
}

// La tarjeta no se gasta: sin cambios se guarda a lo más cada hora.
func TestPocasEscrituras(t *testing.T) {
	b := nuevo(t)
	lee := func() (v string) {
		if err := b.op.Lee().QueryRowContext(t.Context(), "SELECT valor FROM ajustes WHERE clave = ?", clave+ap).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	b.lee(lectura.Version{Version: "1"})
	antes := lee()
	for range 11 {
		b.ahora = b.ahora.Add(5 * time.Minute)
		b.lee(lectura.Version{Version: "1"})
	}
	if lee() != antes {
		t.Error("escribió")
	}
	if !b.s.De(ap).Ultima.Equal(b.ahora) {
		t.Error("en memoria sí se sabe")
	}
	b.ahora = b.ahora.Add(5 * time.Minute)
	b.lee(lectura.Version{Version: "1"})
	if lee() == antes {
		t.Error("ya pasó una hora")
	}
	for i := range maxCambios + 20 {
		b.ahora = b.ahora.Add(5 * time.Hour) // sin llegar al tope del día
		b.lee(lectura.Version{Version: strings.Repeat("x", 1+i%2)})
	}
	if x := b.s.De(ap); len(x.Cambios) != maxCambios || !x.Cambios[0].Hasta.Equal(b.ahora) {
		t.Error(len(x.Cambios))
	}
}

func TestDanada(t *testing.T) {
	b := nuevo(t)
	if err := b.op.Tx(t.Context(), func(tx base.Consultor) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO ajustes VALUES (?, '{')", clave+ap)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.reinicia()
	if x := b.lee(lectura.Version{Version: "1"}); x == nil || len(x.Cambios) != 0 {
		t.Errorf("%+v", x)
	}
}

// Una versión que va y viene no llena la historia: a lo más maxPorDia cambios por equipo al día.
func TestOscila(t *testing.T) {
	b := nuevo(t)
	for i := range 40 {
		b.ahora = b.ahora.Add(10 * time.Minute)
		b.lee(lectura.Version{Version: []string{"1", "2"}[i%2]})
	}
	x := b.s.De(ap)
	if len(x.Cambios) != maxPorDia || x.Ahora["version"] != "2" {
		t.Fatalf("%d %+v", len(x.Cambios), x.Ahora)
	}
	b.ahora = b.ahora.Add(24 * time.Hour)
	if x = b.lee(lectura.Version{Version: "3"}); len(x.Cambios) != maxPorDia+1 || x.Cambios[0].Antes != "2" {
		t.Fatalf("otro día sí: %+v", x.Cambios[0])
	}
}

// Lo que dice una cámara por ONVIF entra como lo leído, con su fuente (1.13).
func TestDeUnaCamaraONVIF(t *testing.T) {
	b := nuevo(t)
	b.s.Recibir(t.Context(), []lectura.Version{{IP: "192.0.2.4", Modelo: "IPC-1", Version: "V2.1", Fuente: lectura.PorONVIF, Leido: b.ahora}})
	if l := b.s.De(ap); l == nil || l.Fuente != "onvif" || l.Ahora["version"] != "V2.1" {
		t.Fatalf("%+v", l)
	}
}

// Por agente (1.14): el equipo viene con la versión, sin casar por IP; con otra fuente, el equipo que traiga no cuenta.
func TestDeUnAgente(t *testing.T) {
	b := nuevo(t)
	b.s.Recibir(t.Context(), []lectura.Version{{SO: "Windows 11 Pro 10.0.26100", Fuente: lectura.PorAgente, Equipo: "0197a000-0000-7000-8000-000000000077", Leido: b.ahora}})
	if x := b.s.De("0197a000-0000-7000-8000-000000000077"); x == nil || x.Fuente != lectura.PorAgente || x.Ahora["so"] != "Windows 11 Pro 10.0.26100" {
		t.Fatal(x)
	}
	b.s.Recibir(t.Context(), []lectura.Version{{IP: "192.0.2.4", SO: "x", Fuente: lectura.PorSNMP, Equipo: "0197a000-0000-7000-8000-000000000078", Leido: b.ahora}})
	if b.s.De("0197a000-0000-7000-8000-000000000078") != nil || b.s.De(ap) == nil {
		t.Error("con SNMP se casa por IP")
	}
	b.s.Recibir(t.Context(), []lectura.Version{{SO: "y", Fuente: lectura.PorAgente, Leido: b.ahora}})
	if b.s.De(sw) != nil {
		t.Error("por agente sin equipo no es de nadie")
	}
}
