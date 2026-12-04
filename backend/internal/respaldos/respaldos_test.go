package respaldos

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/paridad"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos/catalogo"
)

var ctx = context.Background()

const cfg = `Building configuration...

! Last configuration change at 10:00:00 UTC
version 15.2
hostname Switch
enable secret 9 $9$ABCDEF
username jefe privilege 15 secret 9 $9$XYZ
snmp-server community publica RO
snmp-server user panel G v3 auth sha ClaveAuth1 priv aes 128 ClavePriv1
key-string 7 0822455D0A16
snmp-server host 192.0.2.5 version 2c ComunidadX
archive
 path ftp://usr:ClaveFTP@192.0.2.5/x
 wpa-psk ascii 0 MiClave123
crypto pki certificate chain TP
 certificate self-signed 01
  30820241 308201AA
  	quit
interface GigabitEthernet0/1
 description Modem
 switchport mode access
interface GigabitEthernet0/2
 description Otro
 switchport mode access
 shutdown
end
`

const jsonEWC = `{"Cisco-IOS-XE-native:native":{"hostname":"EWC","enable":{"secret":"x1"},"wlan":[{"psk":"clave-psk","ssid":"red","n":12345678901234567890}]}}`

type banco struct {
	r     *Respaldos
	bit   *bitacora.Bitacora
	ahora time.Time
	sw    string
	err   error
	veces int
	dir   string

	arranques atomic.Int32
}

func nuevo(t *testing.T) *banco {
	t.Helper()
	x := &banco{ahora: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC), sw: cfg, dir: filepath.Join(t.TempDir(), "respaldos")}
	reloj := func() time.Time { return x.ahora }
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	x.bit = bitacora.Nueva(b, "", reloj)
	x.r = Nuevos(x.dir, b, x.bit, reloj, slog.New(slog.DiscardHandler), map[string]Fuente{
		"switch": func(context.Context) ([]byte, error) { x.veces++; return []byte(x.sw), x.err },
		"ewc":    func(context.Context) ([]byte, error) { return []byte(jsonEWC), nil },
	}, map[string]Fuente{"switch": func(context.Context) ([]byte, error) {
		x.arranques.Add(1)
		return []byte(strings.Replace(strings.Replace(x.sw, "  30820241 308201AA\n  \tquit\n", "", 1), "certificate self-signed 01", "certificate self-signed 01 nvram:x.cer", 1)), x.err
	}})
	return x
}

func codigo(err error) int {
	if f := fallo.De(err); f != nil {
		return f.HTTP
	}
	return 0
}

func mismos(t *testing.T, l []informes.Hallazgo) {
	t.Helper()
	for _, h := range l {
		if err := catalogo.Mismos(h.Textos, map[string]string{"que": h.Que, "revisar": h.Revisar, "objeto": h.Objeto}); err != nil {
			t.Error(err)
		}
	}
}

func (x *banco) tomar(t *testing.T) (Respaldo, bool) {
	t.Helper()
	r, n, err := x.r.Tomar(ctx, "switch", "boton", "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	return r, n
}

func TestTomarYNoRepetir(t *testing.T) {
	x := nuevo(t)
	a, n := x.tomar(t)
	if !n || a.ID != "20260601-120000" || a.Tipo != "texto" {
		t.Fatalf("%+v", a)
	}
	i, _ := os.Stat(filepath.Join(x.dir, "switch", a.archivo))
	d, _ := os.Stat(filepath.Join(x.dir, "switch"))
	if i.Mode().Perm() != 0o600 || d.Mode().Perm() != 0o700 {
		t.Fatal(i.Mode(), d.Mode())
	}
	x.sw = strings.Replace(x.sw, "10:00:00", "11:00:00", 1) // solo cambió el encabezado
	if b, n := x.tomar(t); n || b.ID != a.ID {
		t.Fatal("repitió")
	}
	x.sw = strings.Replace(x.sw, "description Otro", "description Nuevo", 1)
	if b, n := x.tomar(t); !n || b.ID != "20260601-120001" {
		t.Fatal("dos en el mismo segundo no se pisan", b.ID)
	}
	l, err := x.r.Lista(ctx)
	if err != nil || len(l) != 6 || len(l[0].Respaldos) != 2 || !l[0].Automatico || !l[0].Arranque || l[1].Arranque || l[2].Automatico || l[0].Respaldos[0].ID != "20260601-120001" {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestIncompletaOFallidaNoSeGuarda(t *testing.T) {
	x := nuevo(t)
	for _, malo := range []string{"", "hostname A\n", "version\nend", strings.TrimSuffix(cfg, "end\n")} {
		x.sw = malo
		if _, _, err := x.r.Tomar(ctx, "switch", "boton", "jefe", "x"); codigo(err) != 502 {
			t.Fatalf("%q %v", malo, err)
		}
	}
	x.err = errors.New("clave interna 123")
	if _, _, err := x.r.Tomar(ctx, "switch", "boton", "jefe", "x"); err == nil {
		t.Fatal()
	}
	p, _ := x.bit.Pagina(ctx, 0, 10)
	if len(p) != 5 || p[0].OK || strings.Contains(p[0].Detalle, "interna") {
		t.Fatalf("%+v", p)
	}
	if l, _ := x.r.Lista(ctx); len(l[0].Respaldos) != 0 {
		t.Fatal("guardó")
	}
	if _, _, err := x.r.Tomar(ctx, "modem", "boton", "j", "x"); codigo(err) != 409 {
		t.Fatal(err)
	}
	if _, _, err := x.r.Tomar(ctx, "../switch", "boton", "j", "x"); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestVerSinSecretos(t *testing.T) {
	x := nuevo(t)
	a, _ := x.tomar(t)
	v, err := x.r.Ver(ctx, "switch", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"ABCDEF", "XYZ", "publica", "ClaveAuth1", "ClavePriv1", "0822455D0A16", "MiClave123", "ComunidadX", "ClaveFTP"} {
		if strings.Contains(v, s) {
			t.Error("se vio", s)
		}
	}
	if !strings.Contains(v, "hostname Switch") || strings.Count(v, "‹oculto") != 8 {
		t.Fatal(v)
	}
	e, _, err := x.r.Tomar(ctx, "ewc", "boton", "j", "x")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = x.r.Ver(ctx, "ewc", e.ID); err != nil || strings.Contains(v, "clave-psk") || strings.Contains(v, `"x1"`) || !strings.Contains(v, "12345678901234567890") || !strings.Contains(v, `"red"`) {
		t.Fatal(v, err)
	}
}

func TestDescargarBorrarSubir(t *testing.T) {
	x := nuevo(t)
	a, _ := x.tomar(t)
	d, n, err := x.r.Descargar(ctx, "switch", a.ID, "jefe", "x")
	if err != nil || string(d) != cfg || n != "switch-20260601-120000.cfg" {
		t.Fatal(n, err)
	}
	os.WriteFile(filepath.Join(x.dir, "switch", a.archivo), []byte("alterado"), 0o600)
	if _, _, err := x.r.Descargar(ctx, "switch", a.ID, "jefe", "x"); codigo(err) != 409 {
		t.Fatal("entregó un archivo alterado", err)
	}
	if err := x.r.Borrar(ctx, "switch", a.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if err := x.r.Borrar(ctx, "switch", a.ID, "jefe", "x"); codigo(err) != 404 {
		t.Fatal(err)
	}
	if f, _ := os.ReadDir(filepath.Join(x.dir, "switch")); len(f) != 0 {
		t.Fatal(f)
	}
	s, err := x.r.Subir(ctx, "modem", []byte{1, 2, 3}, "jefe", "x")
	if err != nil || s.Tipo != "binario" || s.Origen != "subido" {
		t.Fatal(s, err)
	}
	if _, err := x.r.Ver(ctx, "modem", s.ID); codigo(err) != 409 {
		t.Fatal(err)
	}
	for _, c := range []struct {
		e string
		d []byte
		w int
	}{{"switch", []byte("x"), 409}, {"modem", nil, 400}, {"modem", make([]byte, maximo+1), 400}, {"nada", []byte("x"), 404}} {
		if _, err := x.r.Subir(ctx, c.e, c.d, "j", "x"); codigo(err) != c.w {
			t.Fatal(c.e, err)
		}
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { x.r.Subir(ctx, "dvr", []byte(fmt.Sprint("archivo ", i)), "j", "x") })
	}
	wg.Wait()
	l, _ := x.r.Lista(ctx)
	if len(l[4].Respaldos) != 8 {
		t.Fatal(len(l[4].Respaldos))
	}
	for _, y := range l[4].Respaldos {
		if _, _, err := x.r.Descargar(ctx, "dvr", y.ID, "j", "x"); err != nil {
			t.Fatal("una subida pisó a otra", err)
		}
	}
	if _, err := x.r.Ver(ctx, "modem", "../../etc/passwd"); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestComparar(t *testing.T) {
	x := nuevo(t)
	a, _ := x.tomar(t)
	x.ahora = x.ahora.Add(time.Hour)
	x.sw = strings.Replace(strings.Replace(cfg, "publica RO", "otra RO", 1), "10:00:00", "12:00:00", 1)
	c, err := x.r.Comparar(ctx, "switch", a.ID, "ahora", "jefe")
	if err != nil || c.Cambia != 1 || c.Quita+c.Agrega != 0 || len(c.Filas) < 20 {
		t.Fatalf("se ve que cambió una contraseña, sin verla: %+v %v", c, err)
	}
	n := x.veces
	for range 3 { // quien mira no le pide al equipo a cada rato
		x.r.Comparar(ctx, "switch", a.ID, "ahora", "jefe")
	}
	if x.veces != n {
		t.Fatal(x.veces)
	}
	if c, err = x.r.Comparar(ctx, "switch", "ahora", "arranque", "jefe"); err != nil || c.Cambia+c.Quita+c.Agrega != 0 {
		t.Fatalf("el certificado no es diferencia: %+v %v", c, err)
	}
	if c, err = x.r.CompararPuertos(ctx, "switch", a.ID, "Gi0/1", "Gi0/2", "jefe"); err != nil || c.Cambia != 1 || c.Agrega != 1 || c.Quita != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	for _, p := range [][4]string{{"switch", a.ID, "Gi0/1", "Gi0/99"}, {"switch", a.ID, ".*", "Gi0/1"}, {"ewc", a.ID, "Gi0/1", "Gi0/1"}, {"switch", "no", "Gi0/1", "Gi0/1"}} {
		if _, err := x.r.CompararPuertos(ctx, p[0], p[1], p[2], p[3], "jefe"); codigo(err) != 404 {
			t.Fatal(p, err)
		}
	}
	for _, p := range [][3]string{{"nada", "a", "b"}, {"switch", "a", "b"}, {"ewc", "arranque", "arranque"}, {"modem", "ahora", "ahora"}} {
		if _, err := x.r.Comparar(ctx, p[0], p[1], p[2], "jefe"); codigo(err) != 404 {
			t.Fatal(p, err)
		}
	}
}

func TestSemanalYRetencion(t *testing.T) {
	x := nuevo(t)
	buena := true
	corre := func(d time.Duration) int {
		x.ahora = x.ahora.Add(d)
		n := x.veces
		_ = x.r.Automatico(ctx, buena)
		return x.veces - n
	}
	if corre(0) != 1 || corre(6*24*time.Hour) != 0 || corre(25*time.Hour) != 1 {
		t.Fatal("una vez por semana")
	}
	x.err = errors.New("no contesta")
	if corre(7*24*time.Hour) != 1 || corre(time.Hour) != 0 || corre(24*time.Hour) != 1 {
		t.Fatal("si falla, al día siguiente")
	}
	if corre(24*time.Hour) != 0 || corre(24*time.Hour) != 1 || corre(3*24*time.Hour) != 0 || corre(24*time.Hour) != 1 || corre(6*24*time.Hour) != 0 || corre(24*time.Hour) != 1 || corre(7*24*time.Hour) != 1 {
		t.Fatal("cada falla espera más, hasta una semana")
	}
	mismos(t, x.r.Hallazgos(ctx))
	if h := x.r.Hallazgos(ctx); len(h) != 1 || h[0].Nivel != "revisar" || h[0].Regla != "respaldo" || h[0].Objeto != "Switch 3560-CX" || !strings.Contains(h[0].Que, "6 veces") {
		t.Fatalf("%+v", h)
	}
	x.err = nil
	if corre(7*24*time.Hour) != 1 || len(x.r.Hallazgos(ctx)) != 0 {
		t.Fatal("al salir bien ya no se avisa")
	}
	x.err = errors.New("no contesta")
	if corre(7*24*time.Hour) != 1 || corre(24*time.Hour) != 1 {
		t.Fatal("al salir bien se vuelve a empezar la cuenta")
	}
	x.err = nil
	for i := range 30 { // más de medio año con cambios cada semana
		x.sw = strings.Replace(cfg, "hostname Switch", fmt.Sprintf("hostname S%d", i), 1)
		corre(8 * 24 * time.Hour)
	}
	if _, err := x.r.Subir(ctx, "modem", []byte("x"), "j", "x"); err != nil {
		t.Fatal(err)
	}
	l, _ := x.r.Lista(ctx)
	corte := x.ahora.AddDate(0, -Meses, 0)
	if n := len(l[0].Respaldos); n < 20 || n > 24 || l[0].Respaldos[n-1].Tomado.Before(corte) {
		t.Fatal(n)
	}
	x.err = errors.New("no contesta")
	buena = false
	n := len(l[0].Respaldos)
	corre(400 * 24 * time.Hour)
	if l, _ = x.r.Lista(ctx); len(l[0].Respaldos) != n {
		t.Fatal("podó sin confiar en la hora")
	}
	buena = true
	corre(25 * time.Hour)
	l, _ = x.r.Lista(ctx)
	if len(l[0].Respaldos) != 1 || len(l[1].Respaldos) != 1 || len(l[2].Respaldos) != 1 {
		t.Fatal("el más nuevo de cada equipo nunca se borra, ni lo subido")
	}
	f, _ := os.ReadDir(filepath.Join(x.dir, "switch"))
	if len(f) != 1 {
		t.Fatal("quedaron archivos sin renglón", len(f))
	}
}

// Sin TFTP propio no se intenta: ni se le pide nada al switch, ni cuenta como falla, ni llena la bitácora; y Salud lo dice.
func TestSinTFTPNoSeIntenta(t *testing.T) {
	x := nuevo(t)
	var listo error = fallo.NoDisponible("sin_tftp", "Todavía no se puede")
	x.r.Listo = map[string]func(context.Context) error{"switch": func(context.Context) error { return listo }}
	for range 30 {
		x.ahora = x.ahora.Add(time.Hour)
		if err := x.r.Automatico(ctx, true); err != nil || x.veces != 0 {
			t.Fatal(err, x.veces)
		}
	}
	h := x.r.Hallazgos(ctx)
	mismos(t, h)
	if len(h) != 1 || h[0].Nivel != "revisar" || h[0].Regla != "respaldo" || h[0].Objeto != "Switch 3560-CX" || h[0].Que != "No se respalda solo: el puerto 69 de la Pi no es de Tonatiuh (falta la capa tftp)" {
		t.Fatalf("%+v", h)
	}
	if l, _ := x.r.Lista(ctx); len(l[1].Respaldos) != 1 {
		t.Fatal("el EWC no usa TFTP: se respalda igual")
	}
	vivo := func(i int, quiero *bool, no string) {
		t.Helper()
		l, err := x.r.Lista(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if e := l[i].EnVivo; (e == nil) != (quiero == nil) || e != nil && *e != *quiero || l[i].EnVivoNo != no {
			t.Errorf("%s: %v %q", l[i].ID, e, l[i].EnVivoNo)
		}
	}
	si, no := true, false
	vivo(0, &no, "Todavía no se puede") // se sabe antes de pedirlo
	vivo(1, &si, "")
	vivo(2, nil, "") // se sube a mano
	listo = errors.New("el ejecutor no contesta")
	x.r.Revisar(ctx)
	vivo(0, nil, "") // no se sabe
	listo = nil
	x.r.Revisar(ctx)
	vivo(0, &si, "")
	if x.veces != 0 {
		t.Fatal("revisar no le pide nada al switch")
	}
	if x.ahora = x.ahora.Add(time.Hour); x.r.Automatico(ctx, true) != nil || x.veces != 1 || len(x.r.Hallazgos(ctx)) != 0 {
		t.Fatal("con TFTP se toma a la hora siguiente y se deja de avisar", x.veces)
	}
	listo = errors.New("el ejecutor no contesta") // no se sabe: se intenta como siempre y lo que pase queda anotado
	if x.ahora = x.ahora.Add(8 * 24 * time.Hour); x.r.Automatico(ctx, true) != nil || x.veces != 2 {
		t.Fatal(x.veces)
	}
}

// Configuraciones al azar: la comparación y el tapado deben salir igual que en la app anterior.
func TestIgualQueLaAppAnterior(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	palabras := []string{"description", "switchport", "shutdown", "vlan", "ip", "no", "access", "trunk", "!", "10", "20", "secret 9 abc", "password clave", "community x RO", "ntp clock-period 1", "", "key 7 zz", "name"}
	texto := func(n int) (l []string) {
		for range n {
			s := strings.Repeat(" ", r.IntN(2))
			for range r.IntN(4) + 1 {
				s += palabras[r.IntN(len(palabras))] + " "
			}
			l = append(l, strings.TrimRight(s, " "))
		}
		return
	}
	mutar := func(a []string) (b []string) {
		for _, x := range a {
			switch r.IntN(8) {
			case 0:
			case 1:
				b = append(b, x+" mas")
			case 2:
				b = append(b, texto(1)[0], x)
			default:
				b = append(b, x)
			}
		}
		return
	}
	// estas dos líneas la app anterior las mostraba: aquí se tapan a propósito
	sinNuevos := strings.NewReplacer("snmp-server host 192.0.2.5 version 2c ComunidadX\n", "", " path ftp://usr:ClaveFTP@192.0.2.5/x\n", "").Replace(cfg)
	type caso struct{ A, B []string }
	casos := []caso{{[]string{}, texto(3)}, {texto(3), []string{}}, {renglones(sinNuevos), renglones(strings.Replace(sinNuevos, "Otro", "Distinto", 1))}}
	for range 150 {
		a := texto(r.IntN(40) + 1)
		casos = append(casos, caso{a, mutar(a)})
	}
	casos = append(casos, caso{texto(250), texto(250)}) // bloques enormes
	var w []struct {
		Filas []struct {
			T      string
			A, B   *string
			Na, Nb *int
		}
		Tapado string
	}
	paridad.Python(t, `
from catalyst import respaldos as r
r._marca = lambda v: "‹oculto›"
print(json.dumps([{"filas": r.filas(c["A"] or [], c["B"] or []), "tapado": r.tapar("\n".join(c["A"] or []).encode(), "cfg")} for c in entra]))`, casos, &w)
	for i, c := range casos {
		g, err := comparar(ctx, c.A, c.B, "a", "b")
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Filas) != len(w[i].Filas) {
			t.Fatalf("caso %d: %d y %d filas", i, len(g.Filas), len(w[i].Filas))
		}
		for j, f := range g.Filas {
			if y := w[i].Filas[j]; !reflect.DeepEqual(f, Fila{y.T, y.A, y.B, y.Na, y.Nb}) {
				t.Fatalf("caso %d fila %d: %+v %+v", i, j, f, y)
			}
		}
		v, _ := nuevoTapador().tapar([]byte(strings.Join(c.A, "\n")), "texto")
		if x := quitaMarca(v); x != w[i].Tapado {
			t.Fatalf("caso %d tapado:\n%s\n%s", i, x, w[i].Tapado)
		}
	}
}

func quitaMarca(s string) string {
	for {
		i := strings.Index(s, "‹oculto ")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], "›")
		s = s[:i] + "‹oculto›" + s[i+j+len("›"):]
	}
}

func TestMigraMensualASemanal(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "o.db")
	viejas := fstest.MapFS{}
	for _, n := range []string{"0001_base.sql", "0002_inventario.sql", "0003_respaldos_acciones.sql"} {
		d, err := fs.ReadFile(migraciones.Operacion, n)
		if err != nil {
			t.Fatal(err)
		}
		viejas[n] = &fstest.MapFile{Data: d}
	}
	b, err := base.Abrir(ctx, ruta, viejas, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO respaldos VALUES ('switch','a','a.cfg','texto',1,1,'mensual','x'),('dvr','b','b.bin','binario',1,1,'subido','y')")
		return err
	})
	b.Cerrar()
	if b, err = base.Abrir(ctx, ruta, migraciones.Operacion, time.Now); err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	l, err := leerFilas(ctx, b.Lee(), "ORDER BY equipo")
	if err != nil || len(l) != 2 || l[0].Origen != "subido" || l[1].Origen != "semanal" {
		t.Fatal(l, err)
	}
}

// Dos configuraciones hechas de renglones repetidos: el trabajo tiene tope y lo que falta sale como reemplazo, sin perder renglones.
func TestCompararConTope(t *testing.T) {
	var a, b []string
	for i := range 800 {
		a, b = append(a, "x", fmt.Sprintf("a%d", i)), append(b, "x", fmt.Sprintf("b%d", i))
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	c, err := comparar(ctx, a, b, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&m1)
	if mb := (m1.TotalAlloc - m0.TotalAlloc) >> 20; mb > 100 {
		t.Errorf("%d MB", mb)
	}
	var ra, rb []string
	for _, f := range c.Filas {
		if f.A != nil {
			ra = append(ra, *f.A)
		}
		if f.B != nil {
			rb = append(rb, *f.B)
		}
	}
	if !slices.Equal(ra, a) || !slices.Equal(rb, b) {
		t.Error("se perdieron o movieron renglones")
	}
	cortada, fin := context.WithCancel(ctx)
	fin()
	if _, err := comparar(cortada, a, b, "a", "b"); !errors.Is(err, context.Canceled) {
		t.Error("siguió tras cortarse la petición", err)
	}
	// una a la vez: la segunda espera, y se va si su petición se corta
	x := nuevo(t)
	x.r.turno <- struct{}{}
	poco, fin2 := context.WithTimeout(ctx, 30*time.Millisecond)
	defer fin2()
	if _, err := x.r.unaComparacion(poco, a, b, "a", "b"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("no esperó su turno", err)
	}
}

// Lo que se le pide a un equipo se ve mientras pasa: empieza, lee, guarda y termina, bien o mal. Comparar sin pedirle nada no es una tarea.
func TestTareasALaVista(t *testing.T) {
	x := nuevo(t)
	var mu sync.Mutex
	var av []string
	ult := tareas.Tarea{}
	x.r.Tareas = tareas.Nuevo(time.Now, func(y tareas.Tarea) {
		mu.Lock()
		defer mu.Unlock()
		av, ult = append(av, y.Clase+" "+y.Equipo+" "+y.Fase+" "+y.Paso+" "+y.Quien), y
		if y.Detalle != "" {
			if err := catalogo.Mismos(y.Textos, map[string]string{"detalle": y.Detalle, "nombre": y.Nombre}); err != nil {
				t.Error(err)
			}
		}
	})
	van := func(que string, quiero ...string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(av, quiero) || len(x.r.Tareas.Actuales()) != 0 {
			t.Errorf("%s: %q", que, av)
		}
		av = nil
	}
	a, _ := x.tomar(t)
	van("tomar", "respaldo switch en_curso  jefe", "respaldo switch en_curso leyendo jefe", "respaldo switch en_curso guardando jefe", "respaldo switch hecha  jefe")
	if ult.Detalle != "guardado "+a.ID {
		t.Error(ult)
	}
	x.tomar(t)
	if ult.Detalle != "sin cambios desde "+a.ID {
		t.Error(ult)
	}
	av = nil
	if _, err := x.r.Comparar(ctx, "switch", "ahora", a.ID, "jefe"); err != nil {
		t.Fatal(err)
	}
	van("recién leído: no se le pide nada")
	x.ahora = x.ahora.Add(time.Hour)
	if _, err := x.r.Comparar(ctx, "switch", "ahora", "arranque", "jefe"); err != nil {
		t.Fatal(err)
	}
	una := []string{"leer_config switch en_curso  jefe", "leer_config switch en_curso leyendo jefe", "leer_config switch hecha  jefe"}
	van("en vivo", append(slices.Clone(una), una...)...)
	x.err = fallo.Equipo("El switch no contesta: x").T("error.switch.no_contesta", "motivo", "x")
	x.ahora = x.ahora.Add(time.Hour)
	if _, _, err := x.r.Tomar(ctx, "switch", "boton", "jefe", "x"); err == nil {
		t.Fatal()
	}
	if ult.Fase != ordenes.Fallo || ult.Detalle != "El equipo no contesta" {
		t.Errorf("%+v", ult)
	}
	av, x.err = nil, nil
	x.ahora = x.ahora.Add(30 * 24 * time.Hour)
	_ = x.r.Automatico(ctx, false)
	if len(av) < 3 || av[0] != "respaldo switch en_curso  automático" {
		t.Error(av)
	}
	av = nil
	x.r.Listo = map[string]func(context.Context) error{"switch": func(context.Context) error { return fallo.NoDisponible("sin_tftp", "no") }}
	x.r.Revisar(ctx)
	x.err = fallo.NoDisponible("sin_tftp", "no").T("error.switch.sin_tftp")
	_, _, _ = x.r.Tomar(ctx, "switch", "boton", "jefe", "x")
	van("ni se le va a pedir")
}

// Cerrar la app a media lectura no la corta: termina, se ve terminar y le sirve al siguiente. Dos pantallas piden una sola.
func TestCerrarLaAppNoCortaLaLectura(t *testing.T) {
	x := nuevo(t)
	var mu sync.Mutex
	var av []string
	x.r.Tareas = tareas.Nuevo(time.Now, func(y tareas.Tarea) { mu.Lock(); av = append(av, y.Fase); mu.Unlock() })
	sigue, entro := make(chan struct{}), make(chan error, 4)
	x.r.fuentes["switch"] = func(c context.Context) ([]byte, error) {
		x.veces++
		entro <- nil
		<-sigue
		return []byte(x.sw), c.Err()
	}
	c, cerrar := context.WithCancel(ctx)
	listo := make(chan error, 2)
	go func() { _, err := x.r.Comparar(c, "switch", "ahora", "ahora", "jefe"); listo <- err }()
	<-entro
	cerrar()
	go func() { _, err := x.r.Comparar(ctx, "switch", "ahora", "ahora", "otro"); listo <- err }()
	if l := x.r.Tareas.Actuales(); len(l) != 1 || l[0].Quien != "jefe" {
		t.Errorf("%+v", l)
	}
	close(sigue)
	<-listo
	<-listo
	if x.veces != 1 || !slices.Equal(av, []string{"en_curso", "en_curso", "hecha"}) {
		t.Error(x.veces, av)
	}
}

// Cien que abren la comparación y se van no dejan lecturas en fila: las que esperan lo mismo comparten una, aunque falle, y sin nadie esperando no se pide.
func TestLecturasSinFila(t *testing.T) {
	x := nuevo(t)
	entro, sigue := make(chan struct{}, 200), make(chan struct{})
	var n atomic.Int32
	x.r.fuentes["switch"] = func(context.Context) ([]byte, error) {
		n.Add(1)
		entro <- struct{}{}
		<-sigue
		return nil, fallo.Equipo("no").T("error.respaldo.incompleta")
	}
	c, irse := context.WithCancel(ctx)
	listo := make(chan error, 300)
	pide := func(c context.Context, que string) {
		go func() { _, err := x.r.Comparar(c, "switch", que, que, "jefe"); listo <- err }()
	}
	for range 100 {
		pide(c, "ahora")
	}
	<-entro
	for range 100 { // otra lectura, que tiene que esperar su turno
		pide(c, "arranque")
	}
	time.Sleep(50 * time.Millisecond)
	irse()
	for range 200 {
		if err := <-listo; err == nil {
			t.Fatal("no había nada que dar")
		}
	}
	close(sigue) // la empezada termina
	x.hasta(t, "Tomar en cuanto acaba la que ya iba", func() bool {
		x.r.fuentes["switch"] = func(context.Context) ([]byte, error) { return []byte(x.sw), nil }
		_, _, err := x.r.Tomar(ctx, "switch", "boton", "jefe", "x")
		return err == nil
	})
	if n.Load() != 1 || x.arranques.Load() != 0 {
		t.Fatal(n.Load(), x.arranques.Load())
	}
}

func TestLecturaConPanico(t *testing.T) {
	x := nuevo(t)
	var ult tareas.Tarea
	x.r.Tareas = tareas.Nuevo(time.Now, func(y tareas.Tarea) { ult = y })
	bueno := x.r.fuentes["switch"]
	x.r.fuentes["switch"] = func(context.Context) ([]byte, error) { panic("x") }
	if _, err := x.r.Comparar(ctx, "switch", "ahora", "ahora", "jefe"); err == nil || ult.Fase != ordenes.Fallo {
		t.Fatal(err, ult)
	}
	func() {
		defer func() { _ = recover() }()
		_, _, _ = x.r.Tomar(ctx, "switch", "boton", "jefe", "x")
	}()
	if ult.Fase != ordenes.Fallo || strings.Contains(ult.Detalle, "guardado") || len(x.r.Tareas.Actuales()) != 0 {
		t.Fatalf("%+v", ult)
	}
	x.r.fuentes["switch"] = bueno
	if _, err := x.r.Comparar(ctx, "switch", "ahora", "ahora", "jefe"); err != nil {
		t.Fatal("quedó tomado", err)
	}
}

func (x *banco) hasta(t *testing.T, que string, f func() bool) {
	t.Helper()
	for limite := time.Now().Add(5 * time.Second); !f(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(limite) {
			t.Fatal(que)
		}
	}
}

// Los que se quedan esperando lo mismo comparten una sola lectura, también si falla.
func TestLaMismaLecturaSeComparte(t *testing.T) {
	x := nuevo(t)
	sigue := make(chan struct{})
	var n atomic.Int32
	x.r.fuentes["switch"] = func(context.Context) ([]byte, error) {
		n.Add(1)
		<-sigue
		return nil, fallo.Equipo("no").T("error.respaldo.incompleta")
	}
	listo := make(chan error, 50)
	for range 50 {
		go func() { _, err := x.r.Comparar(ctx, "switch", "ahora", "ahora", "jefe"); listo <- err }()
	}
	x.hasta(t, "que esperen los 50", func() bool {
		x.r.muVuelo.Lock()
		defer x.r.muVuelo.Unlock()
		v := x.r.vuelos["switch/ahora"]
		return v != nil && v.esperan == 50
	})
	close(sigue)
	for range 50 {
		if err := <-listo; fallo.De(err) == nil {
			t.Fatal(err)
		}
	}
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}

// B12 y menores (1.16): en JSON, un token y una URL con usuario:contraseña dentro de un valor; en IOS, la autenticación de HSRP, VRRP
// y NHRP, el community-map y el tabulador como separador.
func TestTaparLoQueSeEscapaba(t *testing.T) {
	tp := nuevoTapador()
	j, err := tp.tapar([]byte(`{"servidor":{"url":"https://admin:ClaveURL@192.0.2.5/api","token":"TokenX","nombre":"red"}}`), "json")
	if err != nil || strings.Contains(j, "ClaveURL") || strings.Contains(j, "TokenX") || !strings.Contains(j, `"red"`) || !strings.Contains(j, "192.0.2.5/api") {
		t.Fatal(j, err)
	}
	ios, _ := tp.tapar([]byte("interface Vlan1\n standby 1 authentication ClaveHSRP\n standby 2 authentication md5 key-string ClaveMD5\n vrrp 1 authentication text ClaveVRRP\n ip nhrp authentication ClaveNHRP\nsnmp mib community-map ComunidadMap context x\nusername u password\tClaveTab\n"), "ios")
	for _, s := range []string{"ClaveHSRP", "ClaveMD5", "ClaveVRRP", "ClaveNHRP", "ComunidadMap", "ClaveTab"} {
		if strings.Contains(ios, s) {
			t.Error("se vio", s, ios)
		}
	}
	if !strings.Contains(ios, "interface Vlan1") {
		t.Fatal(ios)
	}
}

// Menor (1.16): una fila cuyo archivo ya no está no tira la línea de tiempo con un 500: de ese lapso no se sabe qué cambió.
func TestFilaSinArchivoNoTiraLaLinea(t *testing.T) {
	x := nuevo(t)
	a, _ := x.tomar(t)
	x.ahora = x.ahora.Add(time.Hour)
	x.sw = strings.Replace(x.sw, "\nend", "\ninterface GigabitEthernet0/7\n description nueva\nend", 1)
	x.tomar(t)
	if err := os.Remove(filepath.Join(x.dir, "switch", a.archivo)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := x.r.Cambios(ctx, "switch", x.ahora.Add(-2*time.Hour), x.ahora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// Menores (1.16): podar quita los archivos huérfanos (sin fila, o un .parcial de una escritura cortada) y también poda los respaldos
// de un switch que ya no está en la configuración.
func TestPodarHuerfanosYQuitados(t *testing.T) {
	x := nuevo(t)
	x.tomar(t)
	d := filepath.Join(x.dir, "switch")
	viejo := x.ahora.Add(-2 * time.Hour)
	for _, n := range []string{".parcial-123", "20200101-000000.cfg"} {
		os.WriteFile(filepath.Join(d, n), []byte("x"), 0o600)
		os.Chtimes(filepath.Join(d, n), viejo, viejo)
	}
	reciente := filepath.Join(d, ".parcial-ahora") // de una escritura en curso
	os.WriteFile(reciente, []byte("x"), 0o600)
	os.Chtimes(reciente, x.ahora, x.ahora)
	if err := x.r.b.Tx(ctx, func(tx base.Consultor) error { // de un switch que ya no está, de hace un año
		_, err := tx.ExecContext(ctx, "INSERT INTO respaldos ("+columnas+") VALUES ('sw9','20250101-000000','20250101-000000.cfg','texto',1,?,'semanal','x')", x.ahora.AddDate(-1, 0, 0).Unix())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.r.b.Tx(ctx, func(tx base.Consultor) error { // y otro más nuevo del mismo, que se queda
		_, err := tx.ExecContext(ctx, "INSERT INTO respaldos ("+columnas+") VALUES ('sw9','20250201-000000','20250201-000000.cfg','texto',1,?,'semanal','x')", x.ahora.AddDate(-1, 1, 0).Unix())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.r.podar(ctx); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".parcial-123", "20200101-000000.cfg"} {
		if _, err := os.Stat(filepath.Join(d, n)); err == nil {
			t.Error("quedó", n)
		}
	}
	if _, err := os.Stat(reciente); err != nil {
		t.Error("borró uno en curso")
	}
	var n int
	x.r.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM respaldos WHERE equipo = 'sw9'").Scan(&n)
	if n != 1 {
		t.Error("los del switch quitado no se podan:", n)
	}
}

// Menor (1.16): el semanal que choca con otro respaldo en curso no se cuenta como falla: se toma en la vuelta siguiente.
func TestSemanalQueChocaNoEsFalla(t *testing.T) {
	x := nuevo(t)
	x.r.mu.Lock() // otro respaldo en curso
	err := x.r.Automatico(ctx, true)
	x.r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, fallas, err := x.r.intento(ctx, "switch"); err != nil || fallas != 0 {
		t.Fatal("se contó como falla:", fallas, err)
	}
}
