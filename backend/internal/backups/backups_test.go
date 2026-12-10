package backups

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts/catalog"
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

const jsonEWC = `{"Cisco-IOS-XE-native:native":{"hostname":"EWC","enable":{"secret":"x1"},"wlan":[{"psk":"clave-psk","ssid":"network","n":12345678901234567890}]}}`

type bench struct {
	r     *Backups
	bit   *auditlog.AuditLog
	now   time.Time
	sw    string
	err   error
	times int
	dir   string

	starts atomic.Int32
}

func newer(t *testing.T) *bench {
	t.Helper()
	x := &bench{now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC), sw: cfg, dir: filepath.Join(t.TempDir(), "backups")}
	clock := func() time.Time { return x.now }
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	x.bit = auditlog.New(b, "", clock)
	x.r = New(x.dir, b, x.bit, clock, slog.New(slog.DiscardHandler), map[string]Source{
		"switch": func(context.Context) ([]byte, error) { x.times++; return []byte(x.sw), x.err },
		"ewc":    func(context.Context) ([]byte, error) { return []byte(jsonEWC), nil },
	}, map[string]Source{"switch": func(context.Context) ([]byte, error) {
		x.starts.Add(1)
		return []byte(strings.Replace(strings.Replace(x.sw, "  30820241 308201AA\n  \tquit\n", "", 1), "certificate self-signed 01", "certificate self-signed 01 nvram:x.cer", 1)), x.err
	}})
	return x
}

func code(err error) int {
	if f := fault.From(err); f != nil {
		return f.HTTP
	}
	return 0
}

func same(t *testing.T, l []reports.Finding) {
	t.Helper()
	for _, h := range l {
		if err := catalog.Same(h.Texts, map[string]string{"what": h.What, "review": h.Review, "object": h.Object}); err != nil {
			t.Error(err)
		}
	}
}

func (x *bench) take(t *testing.T) (Backup, bool) {
	t.Helper()
	r, n, err := x.r.Take(ctx, "switch", "button", "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	return r, n
}

func TestTakeAndNotRepeat(t *testing.T) {
	x := newer(t)
	a, n := x.take(t)
	if !n || a.ID != "20260601-120000" || a.Type != "text" {
		t.Fatalf("%+v", a)
	}
	i, _ := os.Stat(filepath.Join(x.dir, "switch", a.file))
	d, _ := os.Stat(filepath.Join(x.dir, "switch"))
	if i.Mode().Perm() != 0o600 || d.Mode().Perm() != 0o700 {
		t.Fatal(i.Mode(), d.Mode())
	}
	x.sw = strings.Replace(x.sw, "10:00:00", "11:00:00", 1) // solo cambió el encabezado
	if b, n := x.take(t); n || b.ID != a.ID {
		t.Fatal("repitió")
	}
	x.sw = strings.Replace(x.sw, "description Otro", "description Nuevo", 1)
	if b, n := x.take(t); !n || b.ID != "20260601-120001" {
		t.Fatal("dos en el mismo segundo no se pisan", b.ID)
	}
	l, err := x.r.List(ctx)
	if err != nil || len(l) != 6 || len(l[0].Backups) != 2 || !l[0].Automatic || !l[0].Start || l[1].Start || l[2].Automatic || l[0].Backups[0].ID != "20260601-120001" {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestIncompleteFailedOrNotKeeps(t *testing.T) {
	x := newer(t)
	for _, bad := range []string{"", "hostname A\n", "version\nend", strings.TrimSuffix(cfg, "end\n")} {
		x.sw = bad
		if _, _, err := x.r.Take(ctx, "switch", "button", "jefe", "x"); code(err) != 502 {
			t.Fatalf("%q %v", bad, err)
		}
	}
	x.err = errors.New("clave interna 123")
	if _, _, err := x.r.Take(ctx, "switch", "button", "jefe", "x"); err == nil {
		t.Fatal()
	}
	p, _ := x.bit.Page(ctx, 0, 10)
	if len(p) != 5 || p[0].OK || strings.Contains(p[0].Detail, "interna") {
		t.Fatalf("%+v", p)
	}
	if l, _ := x.r.List(ctx); len(l[0].Backups) != 0 {
		t.Fatal("guardó")
	}
	if _, _, err := x.r.Take(ctx, "modem", "button", "j", "x"); code(err) != 409 {
		t.Fatal(err)
	}
	if _, _, err := x.r.Take(ctx, "../switch", "button", "j", "x"); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestViewWithoutSecrets(t *testing.T) {
	x := newer(t)
	a, _ := x.take(t)
	v, err := x.r.View(ctx, "switch", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"ABCDEF", "XYZ", "publishes", "ClaveAuth1", "ClavePriv1", "0822455D0A16", "MiClave123", "ComunidadX", "ClaveFTP"} {
		if strings.Contains(v, s) {
			t.Error("se vio", s)
		}
	}
	if !strings.Contains(v, "hostname Switch") || strings.Count(v, "‹oculto") != 8 {
		t.Fatal(v)
	}
	e, _, err := x.r.Take(ctx, "ewc", "button", "j", "x")
	if err != nil {
		t.Fatal(err)
	}
	if v, err = x.r.View(ctx, "ewc", e.ID); err != nil || strings.Contains(v, "clave-psk") || strings.Contains(v, `"x1"`) || !strings.Contains(v, "12345678901234567890") || !strings.Contains(v, `"red"`) {
		t.Fatal(v, err)
	}
}

func TestDownloadDeleteUpload(t *testing.T) {
	x := newer(t)
	a, _ := x.take(t)
	d, n, err := x.r.Download(ctx, "switch", a.ID, "jefe", "x")
	if err != nil || string(d) != cfg || n != "switch-20260601-120000.cfg" {
		t.Fatal(n, err)
	}
	os.WriteFile(filepath.Join(x.dir, "switch", a.file), []byte("alterado"), 0o600)
	if _, _, err := x.r.Download(ctx, "switch", a.ID, "jefe", "x"); code(err) != 409 {
		t.Fatal("entregó un archivo alterado", err)
	}
	if err := x.r.Delete(ctx, "switch", a.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if err := x.r.Delete(ctx, "switch", a.ID, "jefe", "x"); code(err) != 404 {
		t.Fatal(err)
	}
	if f, _ := os.ReadDir(filepath.Join(x.dir, "switch")); len(f) != 0 {
		t.Fatal(f)
	}
	s, err := x.r.Upload(ctx, "modem", []byte{1, 2, 3}, "jefe", "x")
	if err != nil || s.Type != "binary" || s.Origin != "uploaded" {
		t.Fatal(s, err)
	}
	if _, err := x.r.View(ctx, "modem", s.ID); code(err) != 409 {
		t.Fatal(err)
	}
	for _, c := range []struct {
		e string
		d []byte
		w int
	}{{e: "switch", d: []byte("x"), w: 409}, {e: "modem", d: nil, w: 400}, {e: "modem", d: make([]byte, maximum+1), w: 400}, {e: "nada", d: []byte("x"), w: 404}} {
		if _, err := x.r.Upload(ctx, c.e, c.d, "j", "x"); code(err) != c.w {
			t.Fatal(c.e, err)
		}
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { x.r.Upload(ctx, "dvr", []byte(fmt.Sprint("archivo ", i)), "j", "x") })
	}
	wg.Wait()
	l, _ := x.r.List(ctx)
	if len(l[4].Backups) != 8 {
		t.Fatal(len(l[4].Backups))
	}
	for _, y := range l[4].Backups {
		if _, _, err := x.r.Download(ctx, "dvr", y.ID, "j", "x"); err != nil {
			t.Fatal("una subida pisó a otra", err)
		}
	}
	if _, err := x.r.View(ctx, "modem", "../../etc/passwd"); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestCompare(t *testing.T) {
	x := newer(t)
	a, _ := x.take(t)
	x.now = x.now.Add(time.Hour)
	x.sw = strings.Replace(strings.Replace(cfg, "publica RO", "otra RO", 1), "10:00:00", "12:00:00", 1)
	c, err := x.r.Compare(ctx, "switch", a.ID, "running", "jefe")
	if err != nil || c.Changes != 1 || c.Removes+c.Adds != 0 || len(c.Rows) < 20 {
		t.Fatalf("se ve que cambió una contraseña, sin verla: %+v %v", c, err)
	}
	n := x.times
	for range 3 { // quien mira no le pide al equipo a cada rato
		x.r.Compare(ctx, "switch", a.ID, "running", "jefe")
	}
	if x.times != n {
		t.Fatal(x.times)
	}
	if c, err = x.r.Compare(ctx, "switch", "running", "startup", "jefe"); err != nil || c.Changes+c.Removes+c.Adds != 0 {
		t.Fatalf("el certificado no es diferencia: %+v %v", c, err)
	}
	if c, err = x.r.ComparePorts(ctx, "switch", a.ID, "Gi0/1", "Gi0/2", "jefe"); err != nil || c.Changes != 1 || c.Adds != 1 || c.Removes != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	for _, p := range [][4]string{{"switch", a.ID, "Gi0/1", "Gi0/99"}, {"switch", a.ID, ".*", "Gi0/1"}, {"ewc", a.ID, "Gi0/1", "Gi0/1"}, {"switch", "no", "Gi0/1", "Gi0/1"}} {
		if _, err := x.r.ComparePorts(ctx, p[0], p[1], p[2], p[3], "jefe"); code(err) != 404 {
			t.Fatal(p, err)
		}
	}
	for _, p := range [][3]string{{"nada", "a", "b"}, {"switch", "a", "b"}, {"ewc", "startup", "startup"}, {"modem", "running", "running"}} {
		if _, err := x.r.Compare(ctx, p[0], p[1], p[2], "jefe"); code(err) != 404 {
			t.Fatal(p, err)
		}
	}
}

func TestWeeklyAndRetention(t *testing.T) {
	x := newer(t)
	good := true
	runs := func(d time.Duration) int {
		x.now = x.now.Add(d)
		n := x.times
		_ = x.r.Automatic(ctx, good)
		return x.times - n
	}
	if runs(0) != 1 || runs(6*24*time.Hour) != 0 || runs(25*time.Hour) != 1 {
		t.Fatal("una vez por semana")
	}
	x.err = errors.New("no contesta")
	if runs(7*24*time.Hour) != 1 || runs(time.Hour) != 0 || runs(24*time.Hour) != 1 {
		t.Fatal("si falla, al día siguiente")
	}
	if runs(24*time.Hour) != 0 || runs(24*time.Hour) != 1 || runs(3*24*time.Hour) != 0 || runs(24*time.Hour) != 1 || runs(6*24*time.Hour) != 0 || runs(24*time.Hour) != 1 || runs(7*24*time.Hour) != 1 {
		t.Fatal("cada falla espera más, hasta una semana")
	}
	same(t, x.r.Findings(ctx))
	if h := x.r.Findings(ctx); len(h) != 1 || h[0].Level != "review" || h[0].Rule != "backup" || h[0].Object != "Switch" || !strings.Contains(h[0].What, "6 veces") {
		t.Fatalf("%+v", h)
	}
	x.err = nil
	if runs(7*24*time.Hour) != 1 || len(x.r.Findings(ctx)) != 0 {
		t.Fatal("al salir bien ya no se avisa")
	}
	x.err = errors.New("no contesta")
	if runs(7*24*time.Hour) != 1 || runs(24*time.Hour) != 1 {
		t.Fatal("al salir bien se vuelve a empezar la cuenta")
	}
	x.err = nil
	for i := range 30 { // más de medio año con cambios cada semana
		x.sw = strings.Replace(cfg, "hostname Switch", fmt.Sprintf("hostname S%d", i), 1)
		runs(8 * 24 * time.Hour)
	}
	if _, err := x.r.Upload(ctx, "modem", []byte("x"), "j", "x"); err != nil {
		t.Fatal(err)
	}
	l, _ := x.r.List(ctx)
	cut := x.now.AddDate(0, -Months, 0)
	if n := len(l[0].Backups); n < 20 || n > 24 || l[0].Backups[n-1].Taken.Before(cut) {
		t.Fatal(n)
	}
	x.err = errors.New("no contesta")
	good = false
	n := len(l[0].Backups)
	runs(400 * 24 * time.Hour)
	if l, _ = x.r.List(ctx); len(l[0].Backups) != n {
		t.Fatal("podó sin confiar en la hora")
	}
	good = true
	runs(25 * time.Hour)
	l, _ = x.r.List(ctx)
	if len(l[0].Backups) != 1 || len(l[1].Backups) != 1 || len(l[2].Backups) != 1 {
		t.Fatal("el más nuevo de cada equipo nunca se borra, ni lo subido")
	}
	f, _ := os.ReadDir(filepath.Join(x.dir, "switch"))
	if len(f) != 1 {
		t.Fatal("quedaron archivos sin renglón", len(f))
	}
}

// Sin TFTP propio no se intenta: ni se le pide nada al switch, ni cuenta como falla, ni llena la bitácora; y Salud lo dice.
func TestWithoutTftpNotTries(t *testing.T) {
	x := newer(t)
	var ready error = fault.NotAvailable("no_tftp", "Todavía no se puede")
	x.r.Ready = map[string]func(context.Context) error{"switch": func(context.Context) error { return ready }}
	for range 30 {
		x.now = x.now.Add(time.Hour)
		if err := x.r.Automatic(ctx, true); err != nil || x.times != 0 {
			t.Fatal(err, x.times)
		}
	}
	h := x.r.Findings(ctx)
	same(t, h)
	if len(h) != 1 || h[0].Level != "review" || h[0].Rule != "backup" || h[0].Object != "Switch" || h[0].What != "No se respalda solo: el puerto 69 del servidor no es de Tonatiuh (falta la capa tftp)" {
		t.Fatalf("%+v", h)
	}
	if l, _ := x.r.List(ctx); len(l[1].Backups) != 1 {
		t.Fatal("el EWC no usa TFTP: se respalda igual")
	}
	live := func(i int, want *bool, no string) {
		t.Helper()
		l, err := x.r.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if e := l[i].Live; (e == nil) != (want == nil) || e != nil && *e != *want || l[i].LiveNot != no {
			t.Errorf("%s: %v %q", l[i].ID, e, l[i].LiveNot)
		}
	}
	si, no := true, false
	live(0, &no, "Todavía no se puede") // se sabe antes de pedirlo
	live(1, &si, "")
	live(2, nil, "") // se sube a mano
	ready = errors.New("el ejecutor no contesta")
	x.r.Review(ctx)
	live(0, nil, "") // no se sabe
	ready = nil
	x.r.Review(ctx)
	live(0, &si, "")
	if x.times != 0 {
		t.Fatal("revisar no le pide nada al switch")
	}
	if x.now = x.now.Add(time.Hour); x.r.Automatic(ctx, true) != nil || x.times != 1 || len(x.r.Findings(ctx)) != 0 {
		t.Fatal("con TFTP se toma a la hora siguiente y se deja de avisar", x.times)
	}
	ready = errors.New("el ejecutor no contesta") // no se sabe: se intenta como siempre y lo que pase queda anotado
	if x.now = x.now.Add(8 * 24 * time.Hour); x.r.Automatic(ctx, true) != nil || x.times != 2 {
		t.Fatal(x.times)
	}
}

func TestMonthlyMigratesWeeklyTo(t *testing.T) {
	rpath := filepath.Join(t.TempDir(), "o.db")
	old := fstest.MapFS{}
	for _, n := range []string{"0001_base.sql", "0002_inventario.sql", "0003_respaldos_acciones.sql"} {
		d, err := fs.ReadFile(migrations.Operations, n)
		if err != nil {
			t.Fatal(err)
		}
		old[n] = &fstest.MapFile{Data: d}
	}
	b, err := db.Open(ctx, rpath, old, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO backups VALUES ('switch','a','a.cfg','text',1,1,'monthly','x'),('dvr','b','b.bin','binary',1,1,'uploaded','y')")
		return err
	})
	b.Close()
	if b, err = db.Open(ctx, rpath, migrations.Operations, time.Now); err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	l, err := readRows(ctx, b.Reads(), "ORDER BY device")
	if err != nil || len(l) != 2 || l[0].Origin != "uploaded" || l[1].Origin != "weekly" {
		t.Fatal(l, err)
	}
}

// Dos configuraciones hechas de renglones repetidos: el trabajo tiene tope y lo que falta sale como reemplazo, sin perder renglones.
func TestCompareWithLimit(t *testing.T) {
	var a, b []string
	for i := range 800 {
		a, b = append(a, "x", fmt.Sprintf("a%d", i)), append(b, "x", fmt.Sprintf("b%d", i))
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	c, err := compare(ctx, a, b, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&m1)
	if mb := (m1.TotalAlloc - m0.TotalAlloc) >> 20; mb > 100 {
		t.Errorf("%d MB", mb)
	}
	var ra, rb []string
	for _, f := range c.Rows {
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
	cut, end := context.WithCancel(ctx)
	end()
	if _, err := compare(cut, a, b, "a", "b"); !errors.Is(err, context.Canceled) {
		t.Error("siguió tras cortarse la petición", err)
	}
	// una a la vez: la segunda espera, y se va si su petición se corta
	x := newer(t)
	x.r.turn <- struct{}{}
	little, end2 := context.WithTimeout(ctx, 30*time.Millisecond)
	defer end2()
	if _, err := x.r.aComparison(little, a, b, "a", "b"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error("no esperó su turno", err)
	}
}

// Lo que se le pide a un equipo se ve mientras pasa: empieza, lee, guarda y termina, bien o mal. Comparar sin pedirle nada no es una tarea.
func TestTasksSeenTo(t *testing.T) {
	x := newer(t)
	var mu sync.Mutex
	var av []string
	last := tasks.Task{}
	x.r.Tasks = tasks.New(time.Now, func(y tasks.Task) {
		mu.Lock()
		defer mu.Unlock()
		av, last = append(av, y.Class+" "+y.Device+" "+y.Phase+" "+y.Step+" "+y.Who), y
		if y.Detail != "" {
			if err := catalog.Same(y.Texts, map[string]string{"detail": y.Detail, "name": y.Name}); err != nil {
				t.Error(err)
			}
		}
	})
	goes := func(what string, want ...string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(av, want) || len(x.r.Tasks.Current()) != 0 {
			t.Errorf("%s: %q", what, av)
		}
		av = nil
	}
	a, _ := x.take(t)
	goes("take", "respaldo switch en_curso  jefe", "respaldo switch en_curso leyendo jefe", "respaldo switch en_curso guardando jefe", "respaldo switch hecha  jefe")
	if last.Detail != "guardado "+a.ID {
		t.Error(last)
	}
	x.take(t)
	if last.Detail != "sin cambios desde "+a.ID {
		t.Error(last)
	}
	av = nil
	if _, err := x.r.Compare(ctx, "switch", "running", a.ID, "jefe"); err != nil {
		t.Fatal(err)
	}
	goes("recién leído: no se le pide nada")
	x.now = x.now.Add(time.Hour)
	if _, err := x.r.Compare(ctx, "switch", "running", "startup", "jefe"); err != nil {
		t.Fatal(err)
	}
	one := []string{"leer_config switch en_curso  jefe", "leer_config switch en_curso leyendo jefe", "leer_config switch hecha  jefe"}
	goes("en vivo", append(slices.Clone(one), one...)...)
	x.err = fault.Device("El switch no contesta: x").T("error.switch.not_answering", "reason", "x")
	x.now = x.now.Add(time.Hour)
	if _, _, err := x.r.Take(ctx, "switch", "button", "jefe", "x"); err == nil {
		t.Fatal()
	}
	if last.Phase != orders.Failed || last.Detail != "El equipo no contesta" {
		t.Errorf("%+v", last)
	}
	av, x.err = nil, nil
	x.now = x.now.Add(30 * 24 * time.Hour)
	_ = x.r.Automatic(ctx, false)
	if len(av) < 3 || av[0] != "respaldo switch en_curso  automático" {
		t.Error(av)
	}
	av = nil
	x.r.Ready = map[string]func(context.Context) error{"switch": func(context.Context) error { return fault.NotAvailable("no_tftp", "no") }}
	x.r.Review(ctx)
	x.err = fault.NotAvailable("no_tftp", "no").T("error.switch.no_tftp")
	_, _, _ = x.r.Take(ctx, "switch", "button", "jefe", "x")
	goes("ni se le va a pedir")
}

// Cerrar la app a media lectura no la corta: termina, se ve terminar y le sirve al siguiente. Dos pantallas piden una sola.
func TestCloseAppNotCutsReading(t *testing.T) {
	x := newer(t)
	var mu sync.Mutex
	var av []string
	x.r.Tasks = tasks.New(time.Now, func(y tasks.Task) { mu.Lock(); av = append(av, y.Phase); mu.Unlock() })
	continues, entered := make(chan struct{}), make(chan error, 4)
	x.r.sources["switch"] = func(c context.Context) ([]byte, error) {
		x.times++
		entered <- nil
		<-continues
		return []byte(x.sw), c.Err()
	}
	c, closeFn := context.WithCancel(ctx)
	ready := make(chan error, 2)
	go func() { _, err := x.r.Compare(c, "switch", "running", "running", "jefe"); ready <- err }()
	<-entered
	closeFn()
	go func() { _, err := x.r.Compare(ctx, "switch", "running", "running", "other"); ready <- err }()
	if l := x.r.Tasks.Current(); len(l) != 1 || l[0].Who != "jefe" {
		t.Errorf("%+v", l)
	}
	close(continues)
	<-ready
	<-ready
	if x.times != 1 || !slices.Equal(av, []string{"in_progress", "in_progress", "done"}) {
		t.Error(x.times, av)
	}
}

// Cien que abren la comparación y se van no dejan lecturas en fila: las que esperan lo mismo comparten una, aunque falle, y sin nadie esperando no se pide.
func TestReadingsWithoutRow(t *testing.T) {
	x := newer(t)
	entered, continues := make(chan struct{}, 200), make(chan struct{})
	var n atomic.Int32
	x.r.sources["switch"] = func(context.Context) ([]byte, error) {
		n.Add(1)
		entered <- struct{}{}
		<-continues
		return nil, fault.Device("no").T("error.backup.incomplete")
	}
	c, leave := context.WithCancel(ctx)
	ready := make(chan error, 300)
	asks := func(c context.Context, what string) {
		go func() { _, err := x.r.Compare(c, "switch", what, what, "jefe"); ready <- err }()
	}
	for range 100 {
		asks(c, "running")
	}
	<-entered
	for range 100 { // otra lectura, que tiene que esperar su turno
		asks(c, "startup")
	}
	time.Sleep(50 * time.Millisecond)
	leave()
	for range 200 {
		if err := <-ready; err == nil {
			t.Fatal("no había nada que dar")
		}
	}
	close(continues) // la empezada termina
	x.until(t, "Tomar en cuanto acaba la que ya iba", func() bool {
		x.r.sources["switch"] = func(context.Context) ([]byte, error) { return []byte(x.sw), nil }
		_, _, err := x.r.Take(ctx, "switch", "button", "jefe", "x")
		return err == nil
	})
	if n.Load() != 1 || x.starts.Load() != 0 {
		t.Fatal(n.Load(), x.starts.Load())
	}
}

func TestReadingWithPanic(t *testing.T) {
	x := newer(t)
	var last tasks.Task
	x.r.Tasks = tasks.New(time.Now, func(y tasks.Task) { last = y })
	good := x.r.sources["switch"]
	x.r.sources["switch"] = func(context.Context) ([]byte, error) { panic("x") }
	if _, err := x.r.Compare(ctx, "switch", "running", "running", "jefe"); err == nil || last.Phase != orders.Failed {
		t.Fatal(err, last)
	}
	func() {
		defer func() { _ = recover() }()
		_, _, _ = x.r.Take(ctx, "switch", "button", "jefe", "x")
	}()
	if last.Phase != orders.Failed || strings.Contains(last.Detail, "saved") || len(x.r.Tasks.Current()) != 0 {
		t.Fatalf("%+v", last)
	}
	x.r.sources["switch"] = good
	if _, err := x.r.Compare(ctx, "switch", "running", "running", "jefe"); err != nil {
		t.Fatal("quedó tomado", err)
	}
}

func (x *bench) until(t *testing.T, what string, f func() bool) {
	t.Helper()
	for bound := time.Now().Add(5 * time.Second); !f(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(bound) {
			t.Fatal(what)
		}
	}
}

// Los que se quedan esperando lo mismo comparten una sola lectura, también si falla.
func TestSameReadingShares(t *testing.T) {
	x := newer(t)
	continues := make(chan struct{})
	var n atomic.Int32
	x.r.sources["switch"] = func(context.Context) ([]byte, error) {
		n.Add(1)
		<-continues
		return nil, fault.Device("no").T("error.backup.incomplete")
	}
	ready := make(chan error, 50)
	for range 50 {
		go func() { _, err := x.r.Compare(ctx, "switch", "running", "running", "jefe"); ready <- err }()
	}
	x.until(t, "que esperen los 50", func() bool {
		x.r.flightMu.Lock()
		defer x.r.flightMu.Unlock()
		v := x.r.flights["switch/ahora"]
		return v != nil && v.expect == 50
	})
	close(continues)
	for range 50 {
		if err := <-ready; fault.From(err) == nil {
			t.Fatal(err)
		}
	}
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}

// B12 y menores: en JSON, un token y una URL con usuario:contraseña dentro de un valor; en IOS, la autenticación de HSRP, VRRP
// y NHRP, el community-map y el tabulador como separador.
func TestCapThatEscaped(t *testing.T) {
	tp := newCapper()
	j, err := tp.cap([]byte(`{"servidor":{"url":"https://admin:ClaveURL@192.0.2.5/api","token":"TokenX","name":"network"}}`), "json")
	if err != nil || strings.Contains(j, "ClaveURL") || strings.Contains(j, "TokenX") || !strings.Contains(j, `"red"`) || !strings.Contains(j, "192.0.2.5/api") {
		t.Fatal(j, err)
	}
	ios, _ := tp.cap([]byte("interface Vlan1\n standby 1 authentication ClaveHSRP\n standby 2 authentication md5 key-string ClaveMD5\n vrrp 1 authentication text ClaveVRRP\n ip nhrp authentication ClaveNHRP\nsnmp mib community-map ComunidadMap context x\nusername u password\tClaveTab\n"), "ios")
	for _, s := range []string{"ClaveHSRP", "ClaveMD5", "ClaveVRRP", "ClaveNHRP", "ComunidadMap", "ClaveTab"} {
		if strings.Contains(ios, s) {
			t.Error("se vio", s, ios)
		}
	}
	if !strings.Contains(ios, "interface Vlan1") {
		t.Fatal(ios)
	}
}

// Menor: una fila cuyo archivo ya no está no tira la línea de tiempo con un 500: de ese lapso no se sabe qué cambió.
func TestRowWithoutFileNotDropsTimeline(t *testing.T) {
	x := newer(t)
	a, _ := x.take(t)
	x.now = x.now.Add(time.Hour)
	x.sw = strings.Replace(x.sw, "\nend", "\ninterface GigabitEthernet0/7\n description nueva\nend", 1)
	x.take(t)
	if err := os.Remove(filepath.Join(x.dir, "switch", a.file)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := x.r.Changes(ctx, "switch", x.now.Add(-2*time.Hour), x.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// Menores: podar quita los archivos huérfanos (sin fila, o un .parcial de una escritura cortada) y también poda los respaldos
// de un switch que ya no está en la configuración.
func TestOrphanPruneRemovedAnd(t *testing.T) {
	x := newer(t)
	x.take(t)
	d := filepath.Join(x.dir, "switch")
	old := x.now.Add(-2 * time.Hour)
	for _, n := range []string{".parcial-123", "20200101-000000.cfg"} {
		os.WriteFile(filepath.Join(d, n), []byte("x"), 0o600)
		os.Chtimes(filepath.Join(d, n), old, old)
	}
	recent := filepath.Join(d, ".parcial-ahora") // de una escritura en curso
	os.WriteFile(recent, []byte("x"), 0o600)
	os.Chtimes(recent, x.now, x.now)
	if err := x.r.b.Tx(ctx, func(tx db.Querier) error { // de un switch que ya no está, de hace un año
		_, err := tx.ExecContext(ctx, "INSERT INTO backups ("+columns+") VALUES ('sw9','20250101-000000','20250101-000000.cfg','text',1,?,'weekly','x')", x.now.AddDate(-1, 0, 0).Unix())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.r.b.Tx(ctx, func(tx db.Querier) error { // y otro más nuevo del mismo, que se queda
		_, err := tx.ExecContext(ctx, "INSERT INTO backups ("+columns+") VALUES ('sw9','20250201-000000','20250201-000000.cfg','text',1,?,'weekly','x')", x.now.AddDate(-1, 1, 0).Unix())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.r.prune(ctx); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".parcial-123", "20200101-000000.cfg"} {
		if _, err := os.Stat(filepath.Join(d, n)); err == nil {
			t.Error("quedó", n)
		}
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("borró uno en curso")
	}
	var n int
	x.r.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM backups WHERE device = 'sw9'").Scan(&n)
	if n != 1 {
		t.Error("los del switch quitado no se podan:", n)
	}
}

// Menor: el semanal que choca con otro respaldo en curso no se cuenta como falla: se toma en la vuelta siguiente.
func TestWeeklyThatClashesNotIsFailure(t *testing.T) {
	x := newer(t)
	x.r.mu.Lock() // otro respaldo en curso
	err := x.r.Automatic(ctx, true)
	x.r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, failures, err := x.r.attempt(ctx, "switch"); err != nil || failures != 0 {
		t.Fatal("se contó como falla:", failures, err)
	}
}
