package informes

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/series"
)

var fondo = context.Background()

type historia struct {
	t *testing.T
	b *base.Base
	Base
}

// conHistoria: 2026-12-20 12:00 en México, con un equipo fijo.
func conHistoria(t *testing.T) *historia {
	t.Helper()
	z, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Fatal(err)
	}
	hoy := time.Date(2026, 12, 20, 12, 0, 0, 0, z)
	reloj := func() time.Time { return hoy }
	d := t.TempDir()
	abrir := func(n string, m fs.FS) *base.Base {
		x, err := base.Abrir(fondo, filepath.Join(d, n), m, reloj)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { x.Cerrar() })
		return x
	}
	b, op := abrir("s.db", migraciones.Series), abrir("o.db", migraciones.Operacion)
	inv, err := inventario.Abrir(fondo, op, bitacora.Nueva(op, "", reloj), reloj, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	mac := "00:00:5e:00:53:e5"
	fijo := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000005", Nombre: "Fijo", Tipo: "otro", Icono: "otro", Etapa: inventario.EnUso, Vigilancia: inventario.Vigilancia{Tipo: "ninguna"},
		Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000005", MAC: &mac, ModoIP: "dhcp"}}, Lugar: &inventario.Lugar{Piso: "pb", X: 1, Y: 1}, RolRed: inventario.RolRed{PuntoFijo: true}}
	if err := inv.Importar(fondo, inventario.Actor{Quien: "p", Desde: "127.0.0.1"}, inventario.Importacion{Equipos: []*inventario.Equipo{fijo}, Red: inventario.Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.71", Hasta: 80}, Diagrama: inventario.Diagrama{ID: "p", Titulo: "x", Nodos: []inventario.Nodo{}, Grupos: []inventario.Grupo{}},
		Pisos: []inventario.Piso{{ID: "pb", Titulo: "x", AlturaCm: 260, Muros: [][]float64{}, Cuartos: []inventario.Cuarto{}}}}); err != nil {
		t.Fatal(err)
	}
	s, err := series.Abrir(fondo, b, reloj, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return &historia{t, b, Base{S: s, Inv: inv.Foto(), Zona: z, Hoy: hoy}}
}

func (h *historia) sql(q string, a ...any) {
	h.t.Helper()
	if err := h.b.Tx(fondo, func(tx base.Consultor) error { _, err := tx.ExecContext(fondo, q, a...); return err }); err != nil {
		h.t.Fatal(err)
	}
}

// horas de una métrica, una por hora, en [ini, fin).
func (h *historia) horas(clave string, v float64, ini, fin time.Time) {
	for t := ini.Unix(); t < fin.Unix(); t += 3600 {
		h.sql("INSERT INTO metricas_hora VALUES (?,?,?,?,?,3600)", clave, t, v, v, v)
	}
}

func nada(string) string { return "" }

func TestReporteMensual(t *testing.T) {
	h := conHistoria(t)
	z := h.Zona
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, z)
	dic := time.Date(2026, 12, 1, 0, 0, 0, 0, z)
	h.horas("net.internet", 1, nov, h.Hoy)
	h.horas("net.proveedor_falla", 0, nov, h.Hoy)
	h.horas("net.consumo_bajada", 8e6, nov.AddDate(0, 0, 10), dic) // 3.6 GB por hora, desde el 11
	h.horas("sw.poe_w", 50, nov, dic)
	c := nov.Add(50 * time.Hour)
	h.sql("INSERT INTO caidas_internet VALUES (?,?)", c.Unix(), c.Unix()+1800)
	h.sql("INSERT INTO caidas_internet VALUES (?,?)", dic.Unix()-600, dic.Unix()+600) // empieza en noviembre
	h.sql("INSERT INTO puertos_muestras VALUES ('X1',?,60,8000000,0,0,0)", h.Hoy.Unix()-100)
	ms, err := h.Meses(fondo)
	if err != nil || len(ms) != 2 || ms[0].Mes != "2026-12" || ms[0].Completo || !ms[1].Completo || !ms[1].Desde.Equal(nov) {
		t.Fatalf("%+v %v", ms, err)
	}
	r, err := h.Mensual(fondo, ms[1], nada, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Dias) != 30 || r.Dias[0].Fecha != "2026-11-01" || *r.Dias[0].Disponibilidad != 100 || *r.Dias[2].SinInternet != 30 || r.Dias[0].BajadaGb != nil || *r.Dias[10].BajadaGb != 86.4 {
		t.Errorf("%+v", r.Dias[:3])
	}
	if r.TotalCaidas != 2 || r.Caidas[0].Minutos != 30 || r.Internet.SinInternet != 40 || r.Internet.PorProveedor != 40 || r.Internet.EnCasa != 0 {
		t.Errorf("%+v %+v", r.Caidas, r.Internet)
	}
	if *r.Bajada != 1728 || r.Subida != nil || *r.KWh != 36 {
		t.Error(*r.Bajada, r.Subida, *r.KWh)
	}
	clave := func(c Cobertura) string { return c.Textos["motivo"].Clave }
	if r.CInternet.Pct != 100 || r.CInternet.Motivo != nil || clave(r.CConsumo) != "reporte.cobertura.antes" || r.CConsumo.Pct != 66 {
		t.Errorf("%+v %+v", r.CInternet, r.CConsumo)
	}
	if clave(r.CPuertos) != "reporte.cobertura.podado" {
		t.Errorf("%+v", r.CPuertos)
	}
	r, err = h.Mensual(fondo, ms[0], nada, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Dias) != 31 || r.Dias[25].Disponibilidad != nil || clave(r.CInternet) != "reporte.cobertura.en_curso" || clave(r.CKWh) != "reporte.cobertura.nada" || r.KWh != nil {
		t.Errorf("%+v %+v", r.CInternet, r.CKWh)
	}
	if len(r.Puertos) != 1 || r.Puertos[0].GB != 0.06 || r.TotalCaidas != 0 {
		t.Errorf("%+v", r.Puertos)
	}
}

// muestras de un puerto: una por día de hace a hasta, que vale un día entero.
func (h *historia) puerto(p string, desde, hasta int, errores int) {
	for d := desde; d <= hasta; d++ {
		h.sql("INSERT INTO puertos_muestras VALUES (?,?,86400,1000,1000,?,0)", p, h.Hoy.Unix()-int64(d)*86400-43200, errores)
	}
}

func buscar(l []Tendencia, que, puerto string) *Tendencia {
	i := slices.IndexFunc(l, func(t Tendencia) bool { return t.Que == que && t.Puerto != nil && *t.Puerto == puerto })
	if i < 0 {
		return nil
	}
	return &l[i]
}

func TestTendenciasDePuertos(t *testing.T) {
	h := conHistoria(t)
	var ps []lectura.Puerto
	for _, p := range []string{"X1", "X2", "X3", "X4", "X5"} {
		ps = append(ps, lectura.Puerto{Puerto: p, Estado: "arriba", Mbps: 100, Descripcion: "d" + p})
	}
	h.puerto("X1", 0, 2, 900)
	h.puerto("X1", 3, 29, 1)
	h.puerto("X2", 0, 6, 0) // se compuso
	h.puerto("X2", 7, 29, 500)
	h.puerto("X3", 0, 29, 3) // parejo
	h.puerto("X4", 0, 12, 0) // poca historia
	n := func(s string) *string { return &s }
	h.sql("INSERT INTO eventos VALUES (?,'velocidad','X1',?,?)", h.Hoy.Unix()-6*86400, n("1000"), n("100"))
	h.sql("INSERT INTO eventos VALUES (?,'mac_movida','00:00:5e:00:53:e1','X9','X1')", h.Hoy.Unix()-86400)
	hora := func(d int) time.Time { return h.Hoy.AddDate(0, 0, -d).UTC() }
	bien, mal := "par 1-2 bien (10 m) · par 3-6 bien (10 m)", "par 1-2 bien (10 m) · par 3-6 abierto a 4 m"
	l, sin, err := h.Tendencias(fondo, ps, map[string]string{"X1": "e1"}, []Prueba{{"X1", bien, hora(5)}, {"X1", mal, hora(1)}, {"X2", mal, hora(3)}, {"X3", bien, hora(3)}, {"X3", "par 1-2 no se puede medir · par 3-6 bien", hora(1)}}, []HechaEn{{"X1", h.Hoy.Unix() - 100}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ que, puerto, veredicto string }{{"errores", "X1", "se_degrada"}, {"errores", "X2", "mejora"}, {"errores", "X3", "estable"}, {"descartes", "X1", "estable"}, {"velocidad", "X1", "se_degrada"}, {"velocidad", "X3", "estable"}, {"cable", "X1", "se_degrada"}, {"cable", "X3", "estable"}} {
		x := buscar(l, c.que, c.puerto)
		if x == nil || x.Veredicto != c.veredicto || x.Textos["motivo"].Clave == "" || x.Textos["regla"].Clave == "" {
			t.Errorf("%v %+v", c, x)
		}
	}
	x := buscar(l, "errores", "X1")
	if x.Confianza != "alta" || x.Desde == nil || !x.Desde.Equal(hora(3)) || len(x.PuedeSer) != 3 || x.Textos["puedeSer.2"].Clave != "tendencia.puede.accion" || *x.Equipo != "e1" || x.Revisar == nil {
		t.Errorf("%+v", x)
	}
	if v := buscar(l, "velocidad", "X1"); len(v.Cambios) != 1 || *v.Antes.Valor != 1000 || *v.Ahora.Valor != 100 {
		t.Errorf("%+v", v)
	}
	if l[0].Veredicto != "se_degrada" {
		t.Error("lo que se degrada va primero")
	}
	faltan := map[string]int{}
	for _, s := range sin {
		faltan[s.Que+" "+*s.Puerto] = s.Faltan
	}
	if faltan["errores X4"] != 8 || faltan["cable X2"] != 1 || buscar(l, "errores", "X4") != nil {
		t.Error(faltan)
	}
	if fmt.Sprint(buscar(l, "errores", "X5")) != "<nil>" || faltan["errores X5"] != 0 {
		t.Error("de un puerto sin nadie no se opina")
	}
}

func TestTendenciaDeSenal(t *testing.T) {
	h := conHistoria(t)
	mac := "00:00:5e:00:53:e5"
	for d := range 30 {
		rssi, ap := -50, "Norte"
		if d < 7 {
			rssi, ap = -63, "Sur"
		}
		f := h.Hoy.Unix() - int64(d)*86400
		h.sql("INSERT INTO muestras VALUES (?,?,?,?,'r','5 GHz',36,?,30,300,'')", mac, f-80000, f-100, ap, rssi)
	}
	l, sin, err := h.Tendencias(fondo, nil, nil, nil, nil)
	if err != nil || len(l) != 1 || len(sin) != 0 {
		t.Fatalf("%+v %+v %v", l, sin, err)
	}
	if x := l[0]; x.Veredicto != "se_degrada" || *x.Antes.Valor != -50 || *x.Ahora.Valor != -63 || x.Objeto.Objeto != "cliente" || len(x.PuedeSer) != 1 || x.Textos["puedeSer.0"].Clave != "tendencia.puede.ap" || x.Confianza != "alta" || x.Serie == nil {
		t.Errorf("%+v", x)
	}
}

func TestCaidasDeEquipos(t *testing.T) {
	h := conHistoria(t)
	ini := time.Date(2026, 12, 1, 0, 0, 0, 0, h.Zona)
	m := Mes{Mes: "2026-12", Ini: ini.Unix(), Fin: ini.AddDate(0, 1, 0).Unix(), Desde: ini}
	e := func(min int, tipo, objeto string, de, a any) {
		h.sql("INSERT INTO eventos VALUES (?,?,?,?,?)", ini.Unix()+int64(min)*60, tipo, objeto, de, a)
	}
	mac := "00:00:5e:00:53:e5"
	e(10, "desconecta", mac, "Norte", nil)
	e(25, "conecta", mac, nil, "Norte")
	e(30, "puerto", "X1", "arriba", "abajo")
	e(40, "puerto", "X1", "abajo", "arriba")
	e(50, "puerto", "X2", "arriba", "abajo") // nadie en él
	id := h.Inv.Vigentes()[0].ID
	l, err := h.caidasDeEquipos(fondo, m, map[string]string{"X1": id})
	if err != nil || len(l) != 1 || l[0].Caidas != 2 || l[0].Minutos != 25 {
		t.Errorf("%+v %v", l, err)
	}
}

// Lo que no se midió no sale como 0 ni como 100.
func TestReporteNoInventa(t *testing.T) {
	h := conHistoria(t)
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, h.Zona)
	h.horas("net.internet", 1, nov.AddDate(0, 0, 10), nov.AddDate(0, 1, 0))
	c := nov.Add(50 * time.Hour) // importada: ese día aquí no se medía
	h.sql("INSERT INTO caidas_internet VALUES (?,?)", c.Unix(), c.Unix()+1800)
	h.horas("sw.cpu", 10, nov.AddDate(0, 0, 25), nov.AddDate(0, 1, 0))
	ms, err := h.Meses(fondo)
	if err != nil {
		t.Fatal(err)
	}
	r, err := h.Mensual(fondo, ms[0], nada, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := r.Dias[2]; d.Disponibilidad != nil || d.SinInternet != nil {
		t.Errorf("%v %v", *d.Disponibilidad, *d.SinInternet)
	}
	if r.Internet.Minutos != 20*24*60 || r.Proveedor || !r.Medido {
		t.Errorf("%+v", r.Internet)
	}
	if r.CInternet.Pct != 66 || r.CSucesos.Pct != 16 { // del switch solo se sabe desde el 26
		t.Error(r.CInternet.Pct, r.CSucesos.Pct)
	}
	// dos muestras lejanas no son un mes medido
	dic := time.Date(2026, 12, 1, 0, 0, 0, 0, h.Zona)
	h.sql("INSERT INTO puertos_muestras VALUES ('X1',?,60,1,0,0,0), ('X1',?,60,1,0,0,0)", dic.Unix()+60, h.Hoy.Unix()-60)
	h.horas("net.internet", 1, dic, h.Hoy)
	if ms, err = h.Meses(fondo); err != nil {
		t.Fatal(err)
	}
	if r, err = h.Mensual(fondo, ms[0], nada, nil); err != nil || r.CPuertos.Pct != 0 || r.CPuertos.Desde == nil {
		t.Errorf("%+v %v", r.CPuertos, err)
	}
}

// B13 (1.16): lo que no se midió (el recolector parado, sin lectura) no es «fuera»: no sale como franja. Solo lo medido sin el equipo.
func TestPresenciaConHuecos(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	hr := func(x float64) int64 { return ahora - int64(x*3600) }
	tel := "00:00:5e:00:53:31"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO muestras VALUES (?,?,?,'Norte','casa','5',36,-50,30,400,'192.0.2.31')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), ahora}} { // el recolector paró entre medio
		h.sql("INSERT INTO metricas VALUES ('ap.Norte.clientes',?,?,3)", m[0], m[1])
	}
	e := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000031", Nombre: "Tel", Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000031", MAC: &tel}}}
	l, err := h.LineaPresencia(fondo, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var fuera []Franja
	for _, f := range l {
		if !f.EnCasa {
			fuera = append(fuera, f)
			if f.Hasta > hr(3.5)+series.CadaLectura && f.Desde < hr(2.5) {
				t.Errorf("fuera sin medir: %+v", f)
			}
		}
	}
	if len(fuera) != 2 || fuera[0].Desde != hr(4) || fuera[1].Hasta != hr(2) {
		t.Fatalf("lo medido sí es fuera: %+v", l)
	}
}

// B13 (1.16): la energía dice sus huecos; no son ceros.
func TestEnergiaConHuecos(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	h.sql("INSERT INTO metricas VALUES ('sw.poe_w',?,?,40)", ahora-10*3600, ahora-6*3600)
	h.sql("INSERT INTO metricas VALUES ('sw.poe_w',?,?,40)", ahora-2*3600, ahora)
	_, _, _, huecos, err := h.Energia(fondo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(huecos) != 2 || huecos[1] != [2]int64{ahora - 6*3600 + series.CadaLectura, ahora - 2*3600} || huecos[0][1] != ahora-10*3600 {
		t.Fatalf("%v", huecos)
	}
}

// Menor (1.16): la foto de un momento sin lectura del switch cerca no inventa puertos «arriba» con sus Mbps.
func TestFotoSinLecturaNoInventa(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	p := []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", Mbps: 1000}}
	_, _, sale, err := h.Foto(fondo, ahora-3*3600, p)
	if err != nil || len(sale) != 0 {
		t.Fatalf("%+v %v", sale, err)
	}
	h.sql("INSERT INTO puertos_muestras VALUES ('Gi0/9',?,60,8000,8000,0,0)", ahora-3*3600)
	if _, _, sale, err = h.Foto(fondo, ahora-3*3600, p); err != nil || len(sale) != 1 || sale[0].Mbps != 1000 {
		t.Fatalf("con lectura sí: %+v %v", sale, err)
	}
}

// Revisión de 1.16: si en las últimas 24 h se llegó al tope de MACs seguidas, Salud lo dice.
func TestSaludAvisaElTopeDeMACs(t *testing.T) {
	h := conHistoria(t)
	l, err := h.Salud(fondo, nil, nil, nil, nil)
	if err != nil || slices.ContainsFunc(l, func(x Hallazgo) bool { return x.Regla == "macs_tope" }) {
		t.Fatal("sin tope no avisa", l, err)
	}
	h.S.Inventariadas(func(string) bool { return false })
	for i := range 2049 {
		h.S.Switch(h.Hoy.Unix()-100+int64(i%2), []lectura.Puerto{{Puerto: "Gi0/5", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: fmt.Sprintf("00:00:5e:00:%02x:%02x", i/256, i%256)}}}}, "Gi0/3", func(string) bool { return false })
	}
	if l, err = h.Salud(fondo, nil, nil, nil, nil); err != nil || !slices.ContainsFunc(l, func(x Hallazgo) bool { return x.Regla == "macs_tope" }) {
		t.Fatal("no avisó del tope", l, err)
	}
}

// Revisión de 1.16: un aparato por Wi-Fi da hueco cuando el EWC o los AP no midieron, aunque el switch sí.
func TestPresenciaWiFiConElEWCCaido(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	hr := func(x float64) int64 { return ahora - int64(x*3600) }
	tel := "00:00:5e:00:53:32"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO muestras VALUES (?,?,?,'Norte','casa','5',36,-50,30,400,'192.0.2.32')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), ahora}} { // el EWC no contestó entre medio
		h.sql("INSERT INTO metricas VALUES ('ap.Norte.clientes',?,?,3)", m[0], m[1])
	}
	h.sql("INSERT INTO metricas VALUES ('sw.cpu',?,?,5)", hr(6), ahora) // el switch, bien todo el rato
	e := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000032", Nombre: "Tel", Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000032", MAC: &tel}}}
	l, err := h.LineaPresencia(fondo, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range l {
		if !f.EnCasa && f.Hasta > hr(3.5)+series.CadaLectura && f.Desde < hr(2.5) {
			t.Fatalf("fuera sin que el Wi-Fi midiera: %+v", l)
		}
	}
}

// Revisión de 1.16: un equipo solo por cable da hueco cuando su switch no midió, aunque el Wi-Fi sí.
func TestPresenciaCableConElSwitchSinMedir(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	hr := func(x float64) int64 { return ahora - int64(x*3600) }
	pc := "00:00:5e:00:53:33"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO muestras_cable VALUES (?,?,?,'Gi0/3')", pc, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), ahora}} { // el switch no contestó entre medio
		h.sql("INSERT INTO metricas VALUES ('sw.poe_w',?,?,40)", m[0], m[1])
	}
	h.sql("INSERT INTO metricas VALUES ('ap.Norte.clientes',?,?,3)", hr(6), ahora) // el Wi-Fi, bien todo el rato
	e := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000033", Nombre: "PC", Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000033", MAC: &pc}}}
	l, err := h.LineaPresencia(fondo, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var fuera int
	for _, f := range l {
		if !f.EnCasa {
			fuera++
			if f.Hasta > hr(3.5)+series.CadaLectura && f.Desde < hr(2.5) {
				t.Fatalf("fuera sin que el switch midiera: %+v", l)
			}
		}
	}
	if fuera == 0 {
		t.Fatalf("lo medido sí es fuera: %+v", l)
	}
}

// 1.20: la línea de presencia de quien anda por el TP-Link usa los huecos del TP-Link (tplink.medido), no los del controlador; y su piso
// es el del estudio.
func TestPresenciaConHuecosDelTplink(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	hr := func(x float64) int64 { return ahora - int64(x*3600) }
	tel := "00:00:5e:00:53:32"
	for _, m := range [][2]int64{{hr(5), hr(4)}, {hr(2), hr(1)}} {
		h.sql("INSERT INTO muestras VALUES (?,?,?,'TP-Link estudio','casa','5',0,-100,0,72,'192.0.2.32')", tel, m[0], m[1])
	}
	for _, m := range [][2]int64{{hr(6), hr(3.5)}, {hr(2.5), ahora}} { // el TP-Link no se leyó entre medio; el controlador, nunca
		h.sql("INSERT INTO metricas VALUES ('tplink.medido',?,?,1)", m[0], m[1])
	}
	h.sql("INSERT INTO metricas VALUES ('ap.Norte.clientes',?,?,3)", hr(6), hr(4.5)) // el controlador dejó de medir: no es hueco del TP-Link
	e := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000032", Nombre: "Lap", Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000032", MAC: &tel}}}
	l, err := h.LineaPresencia(fondo, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	var fuera []Franja
	for _, f := range l {
		if !f.EnCasa {
			fuera = append(fuera, f)
		} else if f.Piso == nil || *f.Piso != "pb" {
			t.Errorf("piso: %+v", f)
		}
	}
	if len(fuera) != 2 || fuera[0].Desde != hr(4) || fuera[1].Hasta != hr(2) {
		t.Fatalf("%+v", l)
	}
}

// Revisión de 1.20 (E): en los tramos del TP-Link la gracia es su ritmo (17 min): pasar de 5 a 2.4 GHz entre dos vueltas no es «fuera».
func TestPresenciaTplinkConSuRitmo(t *testing.T) {
	h := conHistoria(t)
	ahora := h.Hoy.Unix()
	hr := func(x float64) int64 { return ahora - int64(x*3600) }
	tel := "00:00:5e:00:53:33"
	h.sql("INSERT INTO muestras VALUES (?,?,?,'TP-Link estudio','casa','5',0,-100,0,72,'192.0.2.33')", tel, hr(3), hr(2))
	h.sql("INSERT INTO muestras VALUES (?,?,?,'TP-Link estudio','casa','2.4',0,-100,0,72,'192.0.2.33')", tel, hr(2)+900, hr(1))
	h.sql("INSERT INTO metricas VALUES ('tplink.medido',?,?,1)", hr(4), ahora)
	e := &inventario.Equipo{ID: "0197a000-0000-7000-8000-000000000033", Nombre: "Tel", Interfaces: []inventario.Interfaz{{ID: "0197a000-0000-7000-9000-000000000033", MAC: &tel}}}
	l, err := h.LineaPresencia(fondo, e, 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range l {
		if !f.EnCasa && f.Desde >= hr(2) && f.Hasta <= hr(2)+900 {
			t.Fatalf("fuera entre dos vueltas del TP-Link: %+v", l)
		}
	}
}
