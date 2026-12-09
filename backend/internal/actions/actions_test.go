package actions

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

var ctx = context.Background()

type fake struct {
	mu        sync.Mutex
	err       error
	plan      *orders.PlanState
	end       *orders.State // cómo termina; nulo = no se sabe
	asks      []string
	disp      []orders.Available
	noRead    error    // lo que lee del switch falla con esto
	onRequest func()   // corre al recibir un POST, antes de contestar
	slow      string   // esta ruta no contesta hasta que se acaba su tiempo
	switches  []string // lo que contesta GET /switches
}

func (f *fake) Request(ctx context.Context, method, rpath string, data, destination any) error {
	if ctx.Err() != nil && f.slow != "" { // como el de verdad: sin tiempo no contesta (solo en las pruebas que lo piden)
		return ctx.Err()
	}
	f.mu.Lock()
	if f.slow != "" && rpath == f.slow {
		f.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	defer f.mu.Unlock()
	f.asks = append(f.asks, method+" "+rpath)
	if method == "POST" {
		if f.onRequest != nil {
			f.onRequest()
		}
		if f.err != nil {
			return f.err
		}
		if or, is := data.(orders.Plan); is {
			*destination.(*orders.PlanState) = orders.PlanState{ID: or.ID, Phase: orders.InProgress}
		}
		if or, is := data.(orders.Action); is {
			*destination.(*orders.State) = orders.State{ID: or.ID, Action: or.Action, Port: or.Port, Phase: orders.InProgress, Start: time.Now()}
		}
		return nil
	}
	switch d := destination.(type) {
	case *orders.PlanState:
		if f.plan == nil {
			return fault.NotFound("no")
		}
		*d = *f.plan
	case *orders.State:
		if f.end == nil {
			return fault.NotFound("no")
		}
		*d = *f.end
		d.ID = rpath[len("/acciones/"):]
	case *[]orders.Available:
		if f.noRead != nil {
			return f.noRead
		}
		*d = []orders.Available{{Actions: []string{"guardar"}}}
		if f.disp != nil {
			*d = f.disp
		}
	case *map[string]orders.Protected:
		*d = map[string]orders.Protected{"Gi0/7": {Warning: "x"}}
	case *[]string:
		*d = f.switches
	}
	return nil
}

type bench struct {
	a   *Actions
	f   *fake
	bit *auditlog.AuditLog
	b   *db.Base
	mu  sync.Mutex
	av  []orders.State
}

func newer(t *testing.T) *bench {
	t.Helper()
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	x := &bench{f: &fake{}, bit: auditlog.New(b, "", time.Now), b: b}
	c, end := context.WithCancel(ctx)
	x.a = New(c, x.f, b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(e orders.State) { x.mu.Lock(); x.av = append(x.av, e); x.mu.Unlock() })
	x.a.notKnows = 0
	t.Cleanup(func() { end(); x.a.Wait(); b.Close() })
	return x
}

func text(s string) *string { return &s }

func (x *bench) ask(action string) (orders.State, error) {
	return x.a.Run(ctx, orders.Action{Action: action, Port: text("Gi0/9"), PIN: "482913", Origin: "192.0.2.9"}, "jefe")
}

func (x *bench) trace(t *testing.T) string {
	t.Helper()
	p, err := x.bit.Page(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, a := range p {
		b.WriteString(a.What + "|" + a.Detail + "|")
	}
	if strings.Contains(b.String(), "482913") {
		t.Fatal("el PIN quedó en la bitácora")
	}
	return b.String()
}

func TestAcceptedContinuesUntilEnd(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "apagar", Port: text("Gi0/9"), Phase: orders.Done, Before: text("arriba"), After: text("apagado"), Detail: "arriba → apagado",
		Texts: texts.Texts{"antes": texts.T("accion.estado.arriba"), "despues": texts.T("accion.estado.apagado"), "detalle": texts.T("accion.cambio", "antes", texts.T("accion.estado.arriba"), "despues", texts.T("accion.estado.apagado"))}}
	e, err := x.ask("apagar")
	if err != nil || e.Phase != orders.InProgress {
		t.Fatal(e, err)
	}
	x.a.Wait()
	if e, err = x.a.State(ctx, e.ID); err != nil || e.Phase != orders.Done || *e.After != "apagado" || e.End == nil || len(e.Texts) != 3 {
		t.Fatal(e, err)
	}
	if len(x.av) != 2 || x.av[1].Phase != orders.Done || len(x.av[1].Texts) != 3 {
		t.Fatal(x.av)
	}
	if r := x.trace(t); !strings.Contains(r, "accion: apagar|arriba → apagado|accion: apagar|aceptada") {
		t.Fatal(r)
	}
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("hay cambios sin guardar")
	}
	x.f.end = &orders.State{Action: "probar_cable", Phase: orders.Done}
	x.ask("probar_cable")
	x.a.Wait()
	x.f.end = &orders.State{Action: "guardar", Phase: orders.Failed}
	x.ask("guardar")
	x.a.Wait()
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("un guardar fallido no guardó")
	}
	x.f.end = &orders.State{Action: "guardar", Phase: orders.Done}
	x.ask("guardar")
	x.a.Wait()
	if s, _ := x.a.NoSave(ctx); s {
		t.Fatal("ya se guardó")
	}
	if h, err := x.a.Done(ctx, 0); err != nil || len(h) != 3 || h[0].Port != "Gi0/9" {
		t.Fatal(h, err)
	}
}

func TestRejectedLeavesTrace(t *testing.T) {
	x := newer(t)
	x.f.err = fault.NoSession("pin", "PIN incorrecto").With(map[string]any{"bloqueo": true})
	if _, err := x.ask("apagar"); fault.De(err) == nil || fault.De(err).HTTP != 401 {
		t.Fatal(err)
	}
	if r := x.trace(t); !strings.Contains(r, "PIN incorrecto") || !strings.Contains(r, "bloqueo|") {
		t.Fatal(r)
	}
	var n int
	x.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM acciones").Scan(&n)
	if n != 0 {
		t.Fatal("una rechazada no es una acción")
	}
	if err := x.a.PIN(ctx, "1", "jefe", "x", "borrar respaldo", "switch"); fault.De(err) == nil {
		t.Fatal(err)
	}
	x.f.err = nil
	if err := x.a.PIN(ctx, "1", "jefe", "x", "y", "z"); err != nil {
		t.Fatal(err)
	}
}

func TestWithoutExecutor(t *testing.T) {
	x := newer(t)
	x.f.err = signing.ErrNoService
	if _, err := x.ask("apagar"); fault.De(err) == nil || fault.De(err).HTTP != 503 {
		t.Fatal(err)
	}
	if r := x.trace(t); !strings.Contains(r, "no contesta") {
		t.Fatal(r)
	}
	x.f.err = signing.ErrNoResponse
	_, err := x.ask("apagar")
	if f := fault.De(err); f == nil || f.HTTP != 503 || f.Detail["accion"] == nil || strings.Contains(f.Message, "no se hizo") {
		t.Fatal(err)
	}
	x.a.Wait() // el ejecutor dice que no la conoce: termina como fallo, con rastro
	if r := x.trace(t); !strings.Contains(r, "no sabe cómo terminó") {
		t.Fatal(r)
	}
}

func TestCutConnectionNotDeletesTrace(t *testing.T) {
	x := newer(t)
	x.f.err = fault.NoSession("pin", "PIN incorrecto")
	c, cut := context.WithCancel(ctx)
	cut()
	if err := x.a.PIN(c, "1", "jefe", "192.0.2.9", "borrar", "x"); fault.De(err) == nil {
		t.Fatal(err)
	}
	c, cut = context.WithCancel(ctx) // Se corta mientras el ejecutor contesta, no antes de llegar a él
	x.f.onRequest = cut
	x.a.Run(c, orders.Action{Action: "apagar", Port: text("Gi0/9"), PIN: "1", Origin: "192.0.2.9"}, "jefe")
	if r := x.trace(t); strings.Count(r, "PIN incorrecto") != 2 || !slices.Contains(x.f.asks, "POST /acciones") {
		t.Fatal(r, x.f.asks)
	}
}

func TestRecoverAfterRestart(t *testing.T) {
	x := newer(t)
	x.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.Done, After: text("arriba")}
	if err := x.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if e, _ := x.a.State(ctx, "0197a000-0000-7000-8000-000000000001"); e.Phase != orders.Done {
		t.Fatal(e)
	}
	if _, err := x.a.State(ctx, "x"); fault.De(err) == nil || fault.De(err).HTTP != 404 {
		t.Fatal(err)
	}
}

// Quien mira recibe lo último leído; quien pregunta al ejecutor es solo Refrescar.
func TestAvailableNotQuestion(t *testing.T) {
	x := newer(t)
	if _, err := x.a.Available(); fault.De(err) == nil || fault.De(err).HTTP != 503 || len(x.f.asks) != 0 {
		t.Fatal("antes de la primera lectura no se inventa una lista", err, x.f.asks)
	}
	x.a.Refresh()
	for range 5 {
		if d, err := x.a.Available(); err != nil || len(d) != 1 || x.a.Protected()["Gi0/7"].Warning == "" {
			t.Fatal(d, err)
		}
	}
	if len(x.f.asks) != 3 { // protegidos, disponibles y a qué otros switches escribe: solo al refrescar
		t.Fatal(x.f.asks)
	}
	x.f.noRead = signing.ErrNoResponse
	x.a.Refresh()
	if _, err := x.a.Available(); fault.De(err) == nil || fault.De(err).HTTP != 503 || x.a.Protected()["Gi0/7"].Warning == "" {
		t.Fatal("con el switch mudo: 503, y los protegidos siguen", err)
	}
	x.f.noRead = nil
	x.a.Refresh()
	if _, err := x.a.Available(); err != nil {
		t.Fatal(err)
	}
}

// Quien se entera de que una acción terminó ya ve lo que se puede hacer después de ella.
func TestToFinishReturnsToRead(t *testing.T) {
	x := newer(t)
	x.a.Refresh()
	x.f.end = &orders.State{Action: "apagar", Phase: orders.Done}
	var seen []orders.Available
	x.a.notify = func(e orders.State) {
		if e.Phase == orders.Done {
			seen, _ = x.a.Available()
		} else {
			x.f.mu.Lock()
			x.f.disp = []orders.Available{{Actions: []string{"prender"}}}
			x.f.mu.Unlock()
		}
	}
	if _, err := x.ask("apagar"); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if len(seen) != 1 || seen[0].Actions[0] != "prender" {
		t.Fatal(seen)
	}
}

func TestLightLeavesTrace(t *testing.T) {
	x := newer(t)
	not := false
	if err := x.a.Light(ctx, true, &not, "jefe", "192.0.2.9", "equipo-1", "3D"); err != nil {
		t.Fatal(err)
	}
	r := x.trace(t)
	p, err := x.bit.Page(ctx, 0, 10)
	if err != nil || len(p) != 2 || len(x.f.asks) != 1 || x.f.asks[0] != "POST /luz" {
		t.Fatal(err, r, x.f.asks)
	}
	for _, a := range p {
		if a.Who != "jefe" || a.Since != "192.0.2.9" || a.What != "luz de la impresora 3D" || *a.Before != "apagada" || *a.After != "encendida" || !a.OK || *a.Object != "equipo-1" {
			t.Fatalf("%+v", a)
		}
	}
	for _, c := range []struct {
		e    error
		http int
	}{{signing.ErrNoService, 503}, {signing.ErrNoResponse, 503}, {fault.Conflict("impresora", "no quiso"), 409}, {fault.NoSession("firma", "x"), 503}} {
		x.f.err = c.e
		if f := fault.De(x.a.Light(ctx, false, nil, "jefe", "x", "e", "3D")); f == nil || f.HTTP != c.http {
			t.Error(c.e, f)
		}
	}
	if p, _ = x.bit.Page(ctx, 0, 20); len(p) != 10 {
		t.Fatal("cada intento deja su asiento y su resultado", len(p))
	}
	x.f.asks = nil
	x.b.Close() // sin bitácora no hay cambio
	if err := x.a.Light(ctx, true, nil, "jefe", "x", "e", "3D"); err == nil || len(x.f.asks) != 0 {
		t.Fatal("se cambió sin asiento", err, x.f.asks)
	}
}

// Repetir lo mismo mientras otra acción corre deja un solo renglón; otra orden, otra persona u otra acción en curso, el suyo. Los PIN malos, todos.
func TestBusyFullNotAuditLog(t *testing.T) {
	x := newer(t)
	busy := func(id string) error {
		return fault.Conflict("ocupado", "Hay otra acción en curso: bounce en Gi0/9").With(map[string]any{"id": id})
	}
	lines := func() int {
		p, err := x.bit.Page(ctx, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(p)
	}
	asks := func(what, who, since string, err error, want int) {
		t.Helper()
		x.f.err = err
		before := lines()
		for range 4 {
			if _, e := x.a.Run(ctx, orders.Action{Action: what, Port: text("Gi0/9"), PIN: "482913", Origin: since}, who); fault.De(e) == nil {
				t.Fatal(e)
			}
		}
		if n := lines() - before; n != want {
			t.Errorf("%s %s %s: %d renglones", what, who, since, n)
		}
	}
	asks("apagar", "jefe", "192.0.2.9", busy("a"), 1)
	asks("prender", "jefe", "192.0.2.9", busy("a"), 1)
	asks("apagar", "otro", "192.0.2.9", busy("a"), 1)
	asks("apagar", "jefe", "192.0.2.10", busy("a"), 1)
	asks("apagar", "jefe", "192.0.2.9", busy("b"), 1)
	asks("apagar", "jefe", "192.0.2.9", fault.NoSession("pin", "PIN incorrecto"), 4)
	asks("apagar", "jefe", "192.0.2.9", fault.Conflict("ocupado", "sin decir cuál"), 4)
}

// Los textos por clave viven en memoria: tras un reinicio queda el español guardado, y la bitácora nunca los lleva.
func TestTextsOnlyInMemory(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "guardar", Phase: orders.Done, Detail: "configuración guardada", Texts: texts.Texts{"detalle": texts.T("accion.guardada")}}
	e, err := x.ask("guardar")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if e, _ = x.a.State(ctx, e.ID); len(e.Texts) != 1 {
		t.Fatalf("%+v", e)
	}
	other := New(ctx, x.f, x.b, x.bit, time.Now, slog.New(slog.DiscardHandler), func(orders.State) {})
	if e, err = other.State(ctx, e.ID); err != nil || e.Texts != nil || e.Detail != "configuración guardada" {
		t.Fatalf("%+v %v", e, err)
	}
	for range maxMemory + 5 {
		x.a.remember(orders.State{ID: ids.New()})
	}
	if len(x.a.recall) != maxMemory || len(x.a.order) != maxMemory {
		t.Fatal(len(x.a.recall), len(x.a.order))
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

// De la primera a la última pantalla: empieza, cada paso, y el final; y quien entra a media la ve.
func TestProgressOfAction(t *testing.T) {
	x := newer(t)
	if x.a.Current() != nil {
		t.Fatal()
	}
	goes := func(phase, step string) {
		x.f.mu.Lock()
		x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: phase, Step: step, LastsS: 65, Detail: map[string]string{orders.Done: "reiniciado: arriba"}[phase]}
		x.f.mu.Unlock()
	}
	goes(orders.InProgress, "apagando")
	e, err := x.ask("bounce")
	if err != nil || e.Who != "jefe" || x.a.Current() == nil || x.a.Current().ID != e.ID {
		t.Fatal(e, err)
	}
	x.until(t, "el primer paso", func() bool { return x.a.Current().Step == "apagando" })
	goes(orders.InProgress, "esperando_enlace")
	x.until(t, "el segundo", func() bool { return x.a.Current().Step == "esperando_enlace" })
	if v, err := x.a.State(ctx, e.ID); err != nil || v.Step != "esperando_enlace" || v.LastsS != 65 || v.Who != "jefe" {
		t.Errorf("%+v %v", v, err)
	}
	time.Sleep(3 * probe) // sin cambios no se repite
	goes(orders.Done, "")
	x.a.Wait()
	x.mu.Lock()
	defer x.mu.Unlock()
	var steps []string
	for _, a := range x.av {
		if a.Who != "jefe" {
			t.Errorf("%+v", a)
		}
		steps = append(steps, a.Phase+" "+a.Step)
	}
	if !slices.Equal(steps, []string{"en_curso ", "en_curso apagando", "en_curso esperando_enlace", "hecha "}) || x.a.Current() != nil {
		t.Error(steps, x.a.Current())
	}
	if v, _ := x.a.State(ctx, e.ID); v.Phase != orders.Done || v.Who != "jefe" || v.LastsS != 65 || v.Step != "" {
		t.Errorf("%+v", v)
	}
}

// El núcleo se reinicia a media acción: el ejecutor sigue, y en cuanto contesta vuelve a verse, con quien la mandó. Una que él no conoce no se enseña como en curso.
func TestProgressAfterRestart(t *testing.T) {
	x := newer(t)
	x.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000001','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.InProgress, Step: "esperando", LastsS: 65}
	if err := x.a.Recover(ctx); err != nil || x.a.Current() != nil {
		t.Fatal("todavía no se sabe si corre", err)
	}
	x.until(t, "que vuelva a verse", func() bool {
		a := x.a.Current()
		return a != nil && a.Step == "esperando" && a.Who == "jefe" && a.LastsS == 65
	})
	x.f.mu.Lock()
	x.f.end = &orders.State{Action: "bounce", Port: text("Gi0/9"), Phase: orders.Failed, Detail: "no"}
	x.f.mu.Unlock()
	x.a.Wait()
	if x.a.Current() != nil || x.av[len(x.av)-1].Phase != orders.Failed {
		t.Fatalf("%+v", x.av)
	}
	and := newer(t)
	and.a.exec(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES ('0197a000-0000-7000-8000-000000000002','bounce','Gi0/9','en_curso','',1,'jefe','192.0.2.9')")
	if err := and.a.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	and.a.Wait()
	if len(and.av) != 1 || and.av[0].Phase != orders.Failed || and.a.Current() != nil {
		t.Fatalf("%+v", and.av)
	}
	z := newer(t)
	z.f.err = fault.Conflict("ocupado", "x")
	if z.ask("apagar"); z.a.Current() != nil || len(z.av) != 0 {
		t.Fatal("una rechazada nunca corrió")
	}
}

func TestLightSees(t *testing.T) {
	x := newer(t)
	var av []tasks.Task
	x.a.Tasks = tasks.New(time.Now, func(and tasks.Task) { av = append(av, and) })
	before := false
	if err := x.a.Light(ctx, true, &before, "jefe", "192.0.2.9", "id-3d", "Impresora"); err != nil {
		t.Fatal(err)
	}
	x.f.err = signing.ErrNoResponse
	if err := x.a.Light(ctx, false, nil, "jefe", "192.0.2.9", "id-3d", "Impresora"); err == nil {
		t.Fatal()
	}
	if len(av) != 4 || av[0].Phase != orders.InProgress || av[0].Name != "Impresora" || av[0].Who != "jefe" || *av[0].Before != "apagada" || av[1].Phase != orders.Done || av[3].Phase != orders.Failed || len(x.a.Tasks.Current()) != 0 {
		t.Fatalf("%+v", av)
	}
	for _, and := range []tasks.Task{av[1], av[3]} {
		if err := catalog.Same(and.Texts, map[string]string{"detalle": and.Detail, "despues": *and.After}); err != nil {
			t.Error(err)
		}
	}
}

// Lo crudo va a la bitácora y a ningún otro lado.
func TestRawOnlyToAuditLog(t *testing.T) {
	x := newer(t)
	x.f.end = &orders.State{Action: "apagar", Port: text("Gi0/9"), Phase: orders.Failed, Detail: "el equipo no contesta", Raw: "write udp 192.0.2.61->192.0.2.2", Texts: texts.Texts{"detalle": texts.T("accion.fallo.equipo")}}
	e, err := x.ask("apagar")
	if err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if !strings.Contains(x.trace(t), "192.0.2.61") {
		t.Error("no quedó rastro de qué dijo")
	}
	e, _ = x.a.State(ctx, e.ID)
	j, _ := json.Marshal(append(x.av, e))
	if strings.Contains(string(j), "192.0.2") || e.Detail != "el equipo no contesta" {
		t.Errorf("%s", j)
	}
}

// B17 y B18, con un segundo switch con escritura: el asiento final dice de qué switch es, y «sin guardar» del principal no lo
// apaga un «guardar» en otro.
func TestOtherSwitchInAuditEntryAndWithoutSave(t *testing.T) {
	x := newer(t)
	sw2 := func(action string, port *string) {
		t.Helper()
		x.f.mu.Lock()
		x.f.end = &orders.State{Switch: "sw2", Action: action, Port: port, Phase: orders.Done}
		x.f.mu.Unlock()
		if _, err := x.a.Run(ctx, orders.Action{Switch: "sw2", Action: action, Port: port, PIN: "482913", Origin: "192.0.2.9"}, "jefe"); err != nil {
			t.Fatal(err)
		}
		x.a.Wait()
	}
	x.f.mu.Lock()
	x.f.end = &orders.State{Action: "apagar", Port: text("Gi0/9"), Phase: orders.Done}
	x.f.mu.Unlock()
	x.ask("apagar")
	x.a.Wait()
	sw2("apagar", text("Gi0/2"))
	sw2("guardar", nil)
	if s, _ := x.a.NoSave(ctx); !s {
		t.Fatal("el principal sigue sin guardar")
	}
	p, err := x.bit.Page(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range p {
		if a.What == "accion: apagar" && a.Detail != "aceptada" && a.Object != nil && *a.Object == "Gi0/2" {
			t.Fatal("el asiento final no dice el switch:", *a.Object)
		}
	}
}

// Menor: si el principal se come su tiempo, los otros switches tienen el suyo: no quedan «todavía no se lee».
func TestRefreshEverySwitchItsTime(t *testing.T) {
	x := newer(t)
	defer func(d time.Duration) { dispLimit = d }(dispLimit)
	dispLimit = 200 * time.Millisecond
	x.f.mu.Lock()
	x.f.slow, x.f.switches = "/disponibles", []string{"switch", "sw2"}
	x.f.mu.Unlock()
	x.a.Refresh()
	if _, err := x.a.AvailableOf("sw2"); err != nil {
		t.Fatal(err)
	}
}

// Menor: una acción suelta que acabó «no se sabe» (el ejecutor ya no la conoce) pudo cambiar la configuración: cuenta como sin
// guardar.
func TestNotKnowsAccountWithoutSave(t *testing.T) {
	x := newer(t)
	x.a.notKnows = 0
	if _, err := x.ask("apagar"); err != nil {
		t.Fatal(err)
	}
	x.a.Wait()
	if s, err := x.a.NoSave(ctx); err != nil || !s {
		t.Fatal("no se sabe y no cuenta", s, err)
	}
}
