package vivo

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/series"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
func id(n int) string  { return fmt.Sprintf("0197a000-0000-7000-8000-%012d", n) }

type banco struct {
	t     *testing.T
	v     *Vivo
	s     *series.Series
	ahora time.Time
	av    []string
	abrir func() *Vivo
}

func f(v float64) *float64 { return &v }

var f64 = f

func nuevo(t *testing.T) *banco {
	t.Helper()
	x := &banco{t: t, ahora: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	reloj := func() time.Time { return x.ahora }
	d := t.TempDir()
	o, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := base.Abrir(ctx, filepath.Join(d, "s.db"), migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { o.Cerrar(); b.Cerrar() })
	inv, err := inventario.Abrir(ctx, o, bitacora.Nueva(o, "", reloj), reloj, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	var eq []*inventario.Equipo
	n := 0
	agrega := func(nombre, tipo, vig, regla, ip string, apaga, calidad bool) *inventario.Equipo {
		n++
		m := mac(n)
		e := &inventario.Equipo{ID: id(n), Nombre: nombre, Tipo: tipo, Icono: tipo, Etapa: inventario.EnUso, Vigilancia: inventario.Vigilancia{Tipo: vig, SeApagaAProposito: apaga, Calidad: calidad},
			Interfaces: []inventario.Interfaz{{ID: id(100 + n), MAC: &m, ModoIP: "dhcp"}}}
		if regla != "" {
			e.RolRed.Regla = &regla
		}
		if ip != "" {
			e.Interfaces[0].ModoIP, e.Interfaces[0].IPEsperada = "fija", &ip
		}
		eq = append(eq, e)
		return e
	}
	agrega("Simple", "tv", "ping", "", "192.0.2.1", false, false)           // 1
	agrega("Apagable", "tv", "ping", "", "192.0.2.2", true, false)          // 2
	agrega("Calidad", "modem", "ping", "", "192.0.2.3", false, true)        // 3
	agrega("Switch", "switch", "ping", "switch", "192.0.2.4", false, false) // 4
	k := 1
	agrega("Cámara", "dvr", "fuente", "camaras", "192.0.2.5", false, false).Flujos = []inventario.Flujo{{Tipo: "dahua", Canal: &k, Secreto: "puesto"}, {Tipo: "dahua", Canal: func() *int { k := 2; return &k }()}} // 5
	agrega("PC", "computadora", "fuente", "computadora", "", false, false)                                                                                                                                          // 6
	agrega("HP", "impresora", "ping", "impresora", "192.0.2.7", false, false)                                                                                                                                       // 7
	agrega("Pi", "servidor", "ninguna", "fijo", "", false, false)                                                                                                                                                   // 8
	agrega("Internet", "internet", "fuente", "internet", "", false, false)                                                                                                                                          // 9
	agrega("Nada", "iot", "ninguna", "", "", false, false)                                                                                                                                                          // 10
	agrega("DHCP", "tv", "ping", "", "", false, false)                                                                                                                                                              // 11
	e := agrega("EWC", "controlador", "ping", "", "192.0.2.12", false, false)                                                                                                                                       // 12
	e.RolRed.EmisorSyslog = true
	agrega("Lazo", "tv", "ping", "", "127.0.0.1", false, false) // 13: nunca se vigila a sí misma
	if err := inv.Importar(ctx, inventario.Actor{}, inventario.Importacion{Equipos: eq, Red: inventario.Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.71", Hasta: 80}, Diagrama: inventario.Diagrama{ID: "principal"}}); err != nil {
		t.Fatal(err)
	}
	if x.s, err = series.Abrir(ctx, b, reloj, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	x.abrir = func() *Vivo {
		v, err := Nuevo(ctx, x.s, inv.Foto, reloj, slog.New(slog.DiscardHandler), Avisos{
			Estado:  func(e, s string, _ time.Time) { x.av = append(x.av, "estado "+e[len(e)-2:]+" "+s) },
			Trafico: func(time.Time, []lectura.Puerto) { x.av = append(x.av, "trafico") }, Red: func(e series.Evento) { x.av = append(x.av, e.Tipo) },
			Cambio: func(q string) { x.av = append(x.av, "cambio "+q) }, Fuente: func(y Fuente) { x.av = append(x.av, "fuente "+y.ID+" "+y.Estado) }})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x.v = x.abrir()
	return x
}

func (x *banco) lote(fuente string, d any, e string) (lectura.Ordenes, error) {
	j, _ := json.Marshal(d)
	if e != "" {
		j = nil
	}
	return x.v.Recibir(ctx, lectura.Lote{Fuente: fuente, Cuando: x.ahora, CadaS: 60, Datos: j, Error: e})
}

func (x *banco) manda(fuente string, d any) lectura.Ordenes {
	x.t.Helper()
	o, err := x.lote(fuente, d, "")
	if err != nil {
		x.t.Fatal(fuente, err)
	}
	return o
}

func (x *banco) es(n int, w string) {
	x.t.Helper()
	if e, _ := x.v.Estado(id(n)); e != w {
		x.t.Errorf("equipo %d: %s, se esperaba %s", n, e, w)
	}
}

func sonda(n int, ok bool, ms, perdida float64) lectura.Sonda {
	s := lectura.Sonda{Equipo: id(n), OK: ok, PerdidaPct: perdida}
	if ok {
		s.LatenciaMs = f(ms)
	}
	return s
}

func TestEstados(t *testing.T) {
	x := nuevo(t)
	for n := range 10 {
		if n+1 != 8 {
			x.es(n+1, "desconocido") // sin datos no se inventa que cayó
		}
	}
	x.manda(lectura.Sondas, []lectura.Sonda{sonda(1, true, 1, 0), sonda(2, false, 0, 100), sonda(3, true, 200, 0), sonda(4, true, 1, 0), sonda(7, true, 1, 0)})
	x.manda(lectura.Switch, lectura.DatosSwitch{CPU: f(20), Temperatura: f(50)})
	x.manda(lectura.Impresora, lectura.DatosImpresora{Estado: "lista"})
	x.manda(lectura.Camaras, []lectura.DatosCamara{{Flujo: id(5) + "-1", OK: true}, {Flujo: id(5) + "-2"}})
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f(1), Leido: x.ahora})
	x.manda(lectura.Internet, lectura.DatosInternet{EnLinea: true, Modem: true, LatenciaMs: f(10), PerdidaPct: f(0)})
	for n, w := range map[int]string{1: "ok", 2: "aviso", 3: "aviso", 4: "ok", 5: "aviso", 6: "ok", 7: "ok", 8: "ok", 9: "ok", 10: "desconocido"} {
		x.es(n, w)
	}
	x.manda(lectura.Sondas, []lectura.Sonda{sonda(1, false, 0, 100), sonda(3, true, 5, 33), sonda(4, true, 1, 0), sonda(7, false, 0, 100)})
	x.manda(lectura.Switch, lectura.DatosSwitch{CPU: f(90)})
	x.manda(lectura.Camaras, []lectura.DatosCamara{})
	x.manda(lectura.Internet, lectura.DatosInternet{Modem: true})
	for n, w := range map[int]string{1: "caido", 3: "aviso", 4: "aviso", 5: "caido", 7: "aviso", 9: "caido"} {
		x.es(n, w)
	}
	x.manda(lectura.Sondas, []lectura.Sonda{sonda(4, false, 0, 100)})
	x.es(4, "caido")
	x.ahora = x.ahora.Add(11 * time.Minute)
	x.v.Vigilar()
	x.es(1, "desconocido") // las sondas dejaron de llegar: ya no se sabe
	x.es(6, "desconocido") // y a la PC ya nadie la escucha
	for range 11 {
		x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6)})
		x.ahora = x.ahora.Add(time.Minute)
	}
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6)})
	x.es(6, "caido")
	if err := x.s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	v := x.abrir() // el estado y su «desde» sobreviven a un reinicio
	if e, d := v.Estado(id(6)); e != "caido" || d == nil || !d.Equal(x.ahora) {
		t.Fatal(e, d)
	}
}

// Tras reiniciar con la PC apagada: pasado el tiempo de espera es caída, o aviso si se apaga a propósito. Sin quien escuche no se sabe.
func TestComputadoraApagadaDesdeElArranque(t *testing.T) {
	x := nuevo(t)
	callada := lectura.DatosPC{MAC: mac(6)}
	for range 9 {
		x.manda(lectura.PC, callada)
		x.es(6, "desconocido")
		x.ahora = x.ahora.Add(time.Minute)
	}
	x.ahora = x.ahora.Add(2 * time.Minute)
	x.manda(lectura.PC, callada)
	x.es(6, "caido")
	if _, hay := x.v.Foto().PC(x.v.inv().Equipo(id(6))); hay {
		t.Error("no hay datos que mostrar")
	}
	e := x.v.inv().Equipo(id(6))
	f, fu := x.v.Foto(), map[string]Fuente{lectura.PC: {Estado: "ok"}}
	tolerado, sola := *e, *e
	tolerado.Vigilancia.SeApagaAProposito = true
	sola.Vigilancia.Tipo = "ninguna"
	if n := estadoDe(&tolerado, f, fu, x.ahora); n != "aviso" {
		t.Error("se apaga a propósito:", n)
	}
	if n := estadoDe(&sola, f, fu, x.ahora); n != "desconocido" {
		t.Error("sin vigilar:", n)
	}
	if n := estadoDe(e, f, map[string]Fuente{lectura.PC: {Estado: "caido"}}, x.ahora); n != "desconocido" {
		t.Error("nadie escucha:", n)
	}
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	x.es(6, "ok")
	x.manda(lectura.PC, callada)
	if d, hay := x.v.Foto().PC(e); !hay || d.CPU == nil {
		t.Error("callarse un rato no borra lo último que dijo")
	}
	x.es(6, "ok")
}

// Dada de alta en la interfaz (sin regla) y vigilada por su fuente: su estado sale de lo que reporta. Con ping, del ping.
func TestComputadoraSinReglaTieneEstado(t *testing.T) {
	x := nuevo(t)
	e := *x.v.inv().Equipo(id(6))
	e.RolRed.Regla = nil
	fu := map[string]Fuente{lectura.PC: {Estado: "ok"}, lectura.Sondas: {Estado: "ok"}}
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	es := func(que, w string) {
		t.Helper()
		if n := estadoDe(&e, x.v.Foto(), fu, x.ahora); n != w {
			t.Errorf("%s: %s, se esperaba %s", que, n, w)
		}
	}
	es("reportó", "ok")
	x.ahora = x.ahora.Add(11 * time.Minute)
	es("se calló", "caido")
	e.Vigilancia.Tipo = "ping"
	x.manda(lectura.Sondas, []lectura.Sonda{sonda(6, true, 1, 0)})
	es("por ping", "ok")
	otra := "en_linea"
	e.Vigilancia.Tipo, e.RolRed.Regla = "fuente", &otra
	es("con otra regla", "desconocido")
}

// La PC habla, se calla y además se pierde el broker: sin quien escuche no se sabe, y al volver el reloj empieza de cero.
func TestComputadoraYBrokerCaido(t *testing.T) {
	x := nuevo(t)
	callada := lectura.DatosPC{MAC: mac(6)}
	pasan := func(n int, silencio bool) {
		for range n {
			x.ahora = x.ahora.Add(time.Minute)
			if silencio {
				x.manda(lectura.PC, callada)
			} else {
				x.v.Vigilar()
			}
		}
	}
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	x.es(6, "ok")
	pasan(11, true)
	x.es(6, "caido") // hablaba, se escucha y calla
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	pasan(20, false)
	x.es(6, "desconocido") // el que se cayó es el broker
	pasan(1, true)
	x.es(6, "desconocido") // volvió el broker: aún no pasa el tiempo de espera
	pasan(9, true)
	x.es(6, "desconocido")
	pasan(2, true)
	x.es(6, "caido")
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	x.es(6, "ok")
}

// Callada desde las 12:00 y broker caído 8 horas: el tiempo sin escuchar no cuenta como silencio.
func TestElSilencioCuentaSoloEscuchando(t *testing.T) {
	for que, corte := range map[string]func(*banco){
		"sin lotes":    func(x *banco) { x.ahora = x.ahora.Add(8 * time.Hour) },
		"con su error": func(x *banco) { x.ahora = x.ahora.Add(2 * time.Minute); x.lote(lectura.PC, nil, "sin conexión") },
	} {
		x := nuevo(t)
		callada := lectura.DatosPC{MAC: mac(6)}
		for range 9 {
			x.manda(lectura.PC, callada)
			x.ahora = x.ahora.Add(time.Minute)
		}
		corte(x)
		for k := range 11 {
			x.ahora = x.ahora.Add(time.Minute)
			x.manda(lectura.PC, callada)
			if e, _ := x.v.Estado(id(6)); e != "desconocido" {
				t.Fatalf("%s, minuto %d: %s", que, k, e)
			}
		}
		x.ahora = x.ahora.Add(time.Minute)
		x.manda(lectura.PC, callada)
		x.es(6, "caido")
	}
}

// Sin vigilar nunca es una caída, aunque antes hablara.
func TestComputadoraSinVigilar(t *testing.T) {
	x := nuevo(t)
	e := *x.v.inv().Equipo(id(6))
	e.Vigilancia.Tipo = "ninguna"
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), Leido: x.ahora})
	x.ahora = x.ahora.Add(time.Hour)
	if n := estadoDe(&e, x.v.Foto(), map[string]Fuente{lectura.PC: {Estado: "ok"}}, x.ahora); n != "desconocido" {
		t.Error(n)
	}
}

// Habla, pero no se le entiende: está viva, y la fuente dice qué pasa.
func TestComputadoraIlegible(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f64(1), Leido: x.ahora})
	for range 30 {
		x.ahora = x.ahora.Add(time.Minute)
		j, _ := json.Marshal(lectura.DatosPC{MAC: mac(6), Leido: x.ahora})
		if _, err := x.v.Recibir(ctx, lectura.Lote{Fuente: lectura.PC, Cuando: x.ahora, CadaS: 60, Datos: j, Error: "estado ilegible"}); err != nil {
			t.Fatal(err)
		}
	}
	x.es(6, "ok")
	if y := x.v.Fuentes()[0]; y.Estado != "aviso" || y.Error == nil || *y.Error != "estado ilegible" {
		t.Errorf("%+v", y)
	}
	if d, _ := x.v.Foto().PC(x.v.inv().Equipo(id(6))); d.CPU != nil || !d.Leido.Equal(x.ahora) {
		t.Errorf("%+v", d)
	}
}

// El puerto de salida cambia en cada intento: no es otra noticia.
func TestFuenteNoRepitePorElPuerto(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.Host, lectura.DatosHost{})
	x.av = nil
	for _, e := range []string{"read tcp 192.0.2.9:41234->192.0.2.1:1883: i/o timeout", "read tcp 192.0.2.9:55001->192.0.2.1:1883: i/o timeout", "read udp [2001:db8::9]:5000->[2001:db8::1]:53: i/o timeout", "read udp [2001:db8::9]:5001->[2001:db8::1]:53: i/o timeout"} {
		x.lote(lectura.Host, nil, e)
	}
	n := 0
	for _, a := range x.av {
		if strings.HasPrefix(a, "fuente host") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d avisos", n)
	}
	if y := x.v.Fuentes()[0]; *y.Error != "read udp [2001:db8::1]:53: i/o timeout" {
		t.Error(*y.Error)
	}
}

// El porcentaje recuerda 10 min; el estado, solo lo reciente.
func TestInternetSeRecuperaPronto(t *testing.T) {
	x := nuevo(t)
	for _, p := range []struct {
		diez, ya float64
		w        string
	}{{0, 0, "ok"}, {10, 33.3, "aviso"}, {10, 0, "ok"}, {3.3, 11.1, "ok"}, {6.7, 11.1, "aviso"}} {
		x.manda(lectura.Internet, map[string]any{"enLinea": true, "modem": true, "latenciaMs": 10, "perdidaPct": p.diez, "perdidaRecientePct": p.ya})
		x.es(9, p.w)
	}
}

func TestVoltajeDelHost(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.Host, lectura.DatosHost{})
	if slices.Contains(x.s.Claves(), "host.bajo_voltaje") {
		t.Error("lo que no se pudo leer no es un cero")
	}
	x.manda(lectura.Host, lectura.DatosHost{BajoVoltaje: new(true)})
	if l, err := x.s.Metrica(ctx, "host.bajo_voltaje", x.ahora.Unix()-10, x.ahora.Unix()+10); err != nil || len(l) != 1 || l[0].V != 1 {
		t.Error(l, err)
	}
}

func TestFuentes(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.Host, lectura.DatosHost{})
	if _, err := x.lote(lectura.Switch, nil, "SNMP: no contesta"); err != nil {
		t.Fatal(err)
	}
	estado := func() (r []string) {
		for _, y := range x.v.Fuentes() {
			r = append(r, y.ID+" "+y.Estado)
		}
		return
	}
	if e := estado(); !slices.Equal(e, []string{"host ok", "switch caido"}) {
		t.Fatal(e)
	}
	if x.v.Foto().Switch != nil {
		t.Fatal("un error no es una lectura vacía")
	}
	x.ahora = x.ahora.Add(4 * time.Minute)
	x.lote(lectura.Host, nil, "falló")
	if e := estado(); e[0] != "host aviso" {
		t.Fatal(e)
	}
	x.ahora = x.ahora.Add(10 * time.Minute)
	if e := estado(); e[0] != "host caido" {
		t.Fatal(e)
	}
}

// Quien mira la página se entera de por qué falla, aunque el estado siga igual.
func TestFuenteAvisaSiCambiaElError(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.Host, lectura.DatosHost{})
	avisos := func() (n int) {
		for _, a := range x.av {
			if strings.HasPrefix(a, "fuente host") {
				n++
			}
		}
		return
	}
	for i, p := range []struct {
		error string
		n     int
	}{{"sin conexión", 1}, {"sin conexión", 2}, {"rechazada", 3}, {"rechazada", 3}} {
		if _, err := x.lote(lectura.Host, nil, p.error); err != nil {
			t.Fatal(err)
		}
		if n := avisos(); n != p.n {
			t.Errorf("paso %d (%s): %d avisos, se esperaban %d", i, p.error, n, p.n)
		}
	}
}

func TestRechazaLoInvalido(t *testing.T) {
	x := nuevo(t)
	for i, l := range []lectura.Lote{{Fuente: "otra", Cuando: x.ahora}, {Fuente: lectura.Host, Cuando: x.ahora.Add(time.Hour)}, {Fuente: lectura.Host, Cuando: x.ahora.Add(-3 * time.Hour)},
		{Fuente: lectura.Host, Cuando: x.ahora, Datos: []byte(`{"deMas":1}`)}, {Fuente: lectura.Host, Cuando: x.ahora, Datos: []byte(`x`)}, {Fuente: lectura.Host, Cuando: x.ahora},
		{Fuente: lectura.WiFi, Cuando: x.ahora, Datos: []byte(`{"clientes":[{"mac":"x","ap":"N"}],"aps":[]}`)}} {
		if _, err := x.v.Recibir(ctx, l); fallo.De(err) == nil || fallo.De(err).HTTP != 400 {
			t.Error(i, err)
		}
	}
}

func TestOrdenes(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(11), IP: "192.0.2.111", AP: "N"}, {MAC: mac(1), IP: "192.0.2.99", AP: "N"}}})
	x.v.EnVivo(true)
	o := x.manda(lectura.Host, lectura.DatosHost{})
	ip := map[string]string{}
	for _, y := range o.Objetivos {
		ip[y.Equipo] = y.IP
	}
	if ip[id(11)] != "192.0.2.111" || ip[id(1)] != "192.0.2.1" || ip[id(2)] != "192.0.2.2" {
		t.Fatal("sin IP fija se vigila donde está ahora; con ella, la que debe tener", ip)
	}
	if _, hay := ip[id(13)]; hay || len(ip) != 7 || !o.EnVivo {
		t.Fatal(ip)
	}
	if len(o.Emisores) != 1 || o.Emisores[0] != (lectura.Emisor{IP: "192.0.2.12", Nombre: "ewc"}) {
		t.Fatal(o.Emisores)
	}
	if len(o.Camaras) != 2 || o.Camaras[1].Flujo != id(5)+"-2" || o.Camaras[1].Canal != 2 {
		t.Fatal(o.Camaras)
	}
	if o.Camaras[0].SinSecreto || !o.Camaras[1].SinSecreto { // Sin la contraseña puesta, el recolector no usa la guardada
		t.Fatal("sinSecreto:", o.Camaras)
	}
}

func TestCaidasDeInternet(t *testing.T) {
	x := nuevo(t)
	paso := func(en, modem bool) {
		x.manda(lectura.Internet, lectura.DatosInternet{EnLinea: en, Modem: modem})
		x.ahora = x.ahora.Add(time.Minute)
	}
	paso(true, true)
	paso(false, true)
	if x.v.CaidaEnCurso() == nil {
		t.Fatal("hay una en curso")
	}
	paso(false, true)
	paso(false, true)
	paso(true, true)
	paso(false, false) // ni el módem: no es de Proveedor
	paso(true, true)
	if err := x.s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	c, err := x.s.Caidas(ctx, 0)
	if err != nil || len(c) != 1 || c[0].Fin-c[0].Inicio != 180 || x.v.CaidaEnCurso() != nil {
		t.Fatal(c, err)
	}
	paso(false, true) // una lectura mala y luego horas sin recolector: no es una caída de horas
	x.ahora = x.ahora.Add(5 * time.Hour)
	if x.v.CaidaEnCurso() != nil {
		t.Fatal("dejó de medirse: no se sabe")
	}
	paso(true, true)
	for range 60 {
		paso(false, true)
	}
	x.s.Vaciar(ctx, true)
	x.v = x.abrir() // el núcleo se reinicia a media caída
	for range 59 {
		paso(false, true)
	}
	paso(true, true)
	x.s.Vaciar(ctx, true)
	if c, _ = x.s.Caidas(ctx, 0); len(c) != 2 || c[0].Fin-c[0].Inicio != 119*60 {
		t.Fatal(c)
	}
}

func TestMetricasYAvisos(t *testing.T) {
	x := nuevo(t)
	n := func(v int64) *int64 { return &v }
	u := 40
	x.manda(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(1), AP: "N"}}, APs: []lectura.AP{{Nombre: "N", Radios: []lectura.Radio{{Banda: "5 GHz", Encendido: true, UsoCanal: &u}, {Banda: "2.4 GHz"}}}}})
	x.manda(lectura.Switch, lectura.DatosSwitch{CPU: f(1), Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", EntradaBps: n(1), SalidaBps: n(2), Segundos: 60, PoE: &lectura.PoE{Estado: "entregando", Watts: 9}}}})
	x.manda(lectura.Consumo, lectura.DatosConsumo{BajadaBps: 1})
	x.manda(lectura.Velocidad, lectura.DatosVelocidad{BajadaMbps: 1})
	x.manda(lectura.Sondas, []lectura.Sonda{sonda(3, true, 5, 0), {Equipo: "borrado", OK: true}})
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(6), CPU: f(1), RAM: f(2), Leido: x.ahora})
	k := x.s.Claves()
	for _, w := range []string{"ap.N.clientes", "ap.N.5.uso_canal", "sw.cpu", "sw.Gi0/9.poe_uso_w", "sw.Gi0/9.entrada", "net.consumo_bajada", "net.bajada", "eq." + id(3) + ".latencia", "pc." + id(6) + ".cpu"} {
		if !slices.Contains(k, w) {
			t.Error("falta", w)
		}
	}
	for _, w := range []string{"trafico", "nuevo", "conecta", "cambio internet", "cambio resumen", "fuente ewc ok", "estado 03 ok"} {
		if !slices.Contains(x.av, w) {
			t.Error("no avisó", w, x.av)
		}
	}
}

// Con dos IP en la misma MAC (o una vieja) se vigila la que debe tener; verse solo en otra es un aviso, nunca una caída.
func TestLaIPEsperadaManda(t *testing.T) {
	x := nuevo(t)
	sw := func(puerto bool, ips ...string) map[string]any {
		d := map[string]any{"vlans": []int{}, "puertos": []any{}, "arp": map[string]string{mac(1): ips[len(ips)-1]}}
		if puerto {
			d["puertos"] = []lectura.Puerto{{Puerto: "Gi0/1", N: 1, Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: mac(1), IP: ips[len(ips)-1]}}}}
		}
		if len(ips) > 1 {
			d["ips"] = map[string][]string{mac(1): ips}
		}
		return d
	}
	vigila := func(que string, o lectura.Ordenes) {
		t.Helper()
		for _, y := range o.Objetivos {
			if y.Equipo == id(1) && y.IP != "192.0.2.1" {
				t.Error(que, y.IP)
			}
		}
	}
	vigila("solo se ve la otra", x.manda(lectura.Switch, sw(true, "192.0.2.155")))
	x.manda(lectura.Sondas, []lectura.Sonda{{Equipo: id(1)}})
	x.es(1, "aviso")
	x.manda(lectura.Switch, sw(false, "192.0.2.155")) // la tabla ARP recuerda horas: no prueba que esté
	x.es(1, "caido")
	vigila("tiene las dos", x.manda(lectura.Switch, sw(true, "192.0.2.1", "192.0.2.155")))
	if f := x.v.Foto(); f.Switch.ARP[mac(1)] != "192.0.2.1" || f.Switch.Puertos[0].MACs[0].IP != "192.0.2.1" {
		t.Error(f.Switch.ARP, f.Switch.Puertos)
	}
	x.es(1, "caido") // está en la suya y no contesta
	x.manda(lectura.Sondas, []lectura.Sonda{{Equipo: id(1), OK: true}})
	x.es(1, "ok")
}

// La que se inventa sin DHCP, la de multidifusión y la de otra red no son la IP de nadie, ni pisan la buena.
func TestIPImposible(t *testing.T) {
	x := nuevo(t)
	e := x.v.inv().Equipo(id(11))
	con := func(ip string) string {
		x.ahora = x.ahora.Add(time.Minute)
		x.manda(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(11), IP: ip, AP: "Norte"}}})
		return x.v.IPDe(e)
	}
	for _, ip := range []string{"192.0.2.69", "169.254.81.24", "224.0.0.5", "198.51.100.7", "0.0.0.0", "fe80::1", ""} {
		if r := con(ip); r != "192.0.2.69" {
			t.Error(ip, r)
		}
	}
	x.manda(lectura.Switch, map[string]any{"vlans": []int{}, "puertos": []any{}, "arp": map[string]string{mac(11): "169.254.81.24"}})
	if r := x.v.IPDe(e); r != "192.0.2.69" || x.s.Vistos()[mac(11)].IP != "192.0.2.69" {
		t.Error("ARP", r)
	}
}

func TestLaVelocidadSobreviveAUnReinicio(t *testing.T) {
	x := nuevo(t)
	if x.v.Foto().Velocidad != nil {
		t.Fatal()
	}
	x.manda(lectura.Velocidad, lectura.DatosVelocidad{BajadaMbps: 300, SubidaMbps: 90})
	if err := x.s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if f := x.abrir().Foto(); f.Velocidad == nil || f.Velocidad.BajadaMbps != 300 || f.Velocidad.SubidaMbps != 90 || !f.VelocidadEn.Equal(x.ahora) {
		t.Fatalf("%+v %v", f.Velocidad, f.VelocidadEn)
	}
}

// Un fallo aislado no cambia el color de la fuente; dos seguidos, o una lectura a medias, sí.
func TestUnFalloAisladoNoEsAviso(t *testing.T) {
	x := nuevo(t)
	es := func(que, w string) {
		t.Helper()
		for _, f := range x.v.Fuentes() {
			if f.ID == lectura.Consumo && f.Estado != w {
				t.Errorf("%s: %s", que, f.Estado)
			}
		}
	}
	falla := func() { x.ahora = x.ahora.Add(time.Minute); x.lote(lectura.Consumo, nil, "EOF") }
	falla()
	es("nunca ha leído", "caido")
	x.manda(lectura.Consumo, lectura.DatosConsumo{})
	falla()
	es("una", "ok")
	falla()
	es("dos seguidas", "aviso")
	x.ahora = x.ahora.Add(time.Minute)
	x.manda(lectura.Consumo, lectura.DatosConsumo{})
	es("se repuso", "ok")
	j, _ := json.Marshal(lectura.DatosConsumo{})
	x.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Consumo, Cuando: x.ahora, CadaS: 60, Datos: j, Error: "a medias"})
	es("a medias", "aviso")
	x.manda(lectura.Consumo, lectura.DatosConsumo{})
	x.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Consumo, Cuando: x.ahora, CadaS: 4 * 3600, Error: "EOF"})
	es("la siguiente es en horas", "aviso")
	x.manda(lectura.Bambu, lectura.DatosBambu{})
	x.lote(lectura.Bambu, nil, "rechazada")
	if y := x.v.Fuentes()[0]; y.ID != lectura.Bambu || y.Estado != "aviso" || y.Error == nil {
		t.Errorf("no lo repite: %+v", y)
	}
}

// Audit 0.3: a neighbor network's name is whatever someone else broadcasts: it arrives without control characters and at most 32
// bytes (an SSID's limit) before it is stored or shown.
func TestSSIDVecinoLimpio(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.Vecinos, []lectura.Vecino{{MAC: mac(50), SSID: "red\n\x1b[2Jajena" + strings.Repeat("x", 40), RSSI: -60, AP: "Norte", Banda: "2.4 GHz", Canal: 6}})
	v := x.v.Foto().Vecinos
	if len(v) != 1 || strings.ContainsAny(v[0].SSID, "\n\x1b") || len(v[0].SSID) > 32 || !strings.HasPrefix(v[0].SSID, "red[2Jajena") {
		t.Fatalf("%+v", v)
	}
}

// Audit 0.3: the computers' maps were never emptied: a MAC that stops publishing (the block changed, the computer is gone) stayed
// forever. After a day without saying anything, it leaves.
func TestPCsQueYaNoHablanSalen(t *testing.T) {
	x := nuevo(t)
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(60), CPU: new(1.0), Leido: x.ahora})
	x.ahora = x.ahora.Add(25 * time.Hour)
	x.manda(lectura.PC, lectura.DatosPC{MAC: mac(61), CPU: new(2.0), Leido: x.ahora})
	f := x.v.Foto()
	if _, hay := f.PCs[mac(60)]; hay || len(f.PCs) != 1 {
		t.Fatalf("%+v", f.PCs)
	}
	if _, hay := f.PCsEscucha[mac(60)]; hay {
		t.Fatalf("%+v", f.PCsEscucha)
	}
}
