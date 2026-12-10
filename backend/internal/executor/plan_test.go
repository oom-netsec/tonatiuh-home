package executor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp/fakeagent"
	"tonatiuh/backend/internal/texts/catalog"
)

func planChange(action, value, si string) orders.PlanChange {
	c := orders.PlanChange{Line: action, Action: action, Si: si}
	if value != "" {
		c.Value = &value
	}
	return c
}

func three() []orders.PlanChange {
	return []orders.PlanChange{planChange("description", "PC", ""), planChange("vlan", "10", "1"), planChange("poe_off", "", "on")}
}

func (b *bench) plan(o orders.Plan) (orders.PlanState, error) {
	b.t.Helper()
	if o.ID == "" {
		o.ID = ids.New()
	}
	if o.Port == "" {
		o.Port = "Gi0/5"
	}
	if o.PIN == "" {
		o.PIN = pin
	}
	if o.Origin == "" {
		o.Origin = lan
	}
	if o.Part == "" {
		o.Part = orders.ApplyPart
	}
	b.read("")
	if o.Neighbor == nil {
		o.Neighbor = &orders.Neighbor{Type: "link", Name: "PC"}
	}
	if _, err := b.a.RunPlan(ctx, o); err != nil {
		return orders.PlanState{}, err
	}
	b.a.Wait()
	return b.planState(o.ID)
}

func (b *bench) planState(id string) (orders.PlanState, error) {
	b.t.Helper()
	e, err := b.a.PlanState(id)
	if err == nil && e.Phase != orders.InProgress {
		if m := catalog.Same(e.Texts, map[string]string{"detail": e.Detail}); m != nil {
			b.t.Error(m)
		}
	}
	return e, err
}

// como dice si el puerto quedó como al principio.
func (b *bench) intact() {
	b.t.Helper()
	i := idx(5)
	if d, v, p, a := b.ag.Value(aliasOid+"."+i), b.ag.Value(vlanOid+"."+i), b.ag.Value(poeOid+".1.5"), b.ag.Value(adminOid+"."+i); fmt.Sprint(d) != "" || v != 1 || p != 1 || a != 1 {
		b.t.Errorf("no se regresó: %q %v %v %v", d, v, p, a)
	}
}

func TestPlanRemains(t *testing.T) {
	b := newBench(t)
	b.ag.Set(cdpOid+"."+idx(5)+".1", "NORTE")
	e, err := b.plan(orders.Plan{Changes: three(), Neighbor: &orders.Neighbor{Type: "cdp", Name: "NORTE"}, NeighborS: 120})
	if err != nil || e.Phase != orders.Done || e.End == nil || len(e.Done) != 3 || len(e.Writes) != 3 || !e.Writes[2].OK {
		t.Fatalf("%+v %v", e, err)
	}
	for _, h := range e.Done {
		if h.State != orders.Remained {
			t.Error(h)
		}
	}
	if b.ag.Value(aliasOid+"."+idx(5)) != "PC" || b.ag.Value(vlanOid+"."+idx(5)) != 10 || b.ag.Value(poeOid+".1.5") != 2 {
		t.Fatal(b.ag.Writes())
	}
	for _, x := range b.ag.Writes() {
		if strings.HasPrefix(x.OID, archiveOid) {
			t.Fatal("un plan nunca guarda", x)
		}
	}
	if !slices.Contains(b.waits, recordS*time.Second) {
		t.Fatal("se miró lo de detrás antes de que se pudiera caer", b.waits)
	}
	b.restart() // el diario lo recuerda
	if e, err := b.planState(e.ID); err != nil || e.Phase != orders.Done {
		t.Fatal(e, err)
	}
	b.good(req{action: "description", value: text("otra")}) // el turno quedó libre
}

func TestRejectedPlan(t *testing.T) {
	b := newBench(t)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{"Gi0/8":{"blocks":["vlan"]},"Gi0/7":{"blocks":["apagar"]},"Gi0/5":{"blocks":["apagar"],"warning":"AP"},"Gi0/9":{"warning":"cuidado"}}`), 0o600)
	for name, c := range map[string]struct {
		o    orders.Plan
		http int
	}{
		"prohibido":                    {o: orders.Plan{Port: "Gi0/8", Changes: three(), Confirmed: true}, http: 403},
		"prohibido 3":                  {o: orders.Plan{Port: "Gi0/7", Changes: three()[:1], Confirmed: true}, http: 403},
		"nada":                         {o: orders.Plan{}, http: 409},
		"acción ajena":                 {o: orders.Plan{Changes: []orders.PlanChange{planChange("bounce", "", "")}}, http: 400},
		"save":                         {o: orders.Plan{Changes: []orders.PlanChange{planChange("save", "", "")}}, http: 400},
		"repetida":                     {o: orders.Plan{Changes: []orders.PlanChange{three()[0], three()[0]}}, http: 400},
		"no se podría regresar":        {o: orders.Plan{Part: orders.OnPart, Changes: []orders.PlanChange{planChange("on", "", "off")}}, http: 403},
		"fuera de orden":               {o: orders.Plan{Changes: []orders.PlanChange{three()[1], three()[0]}}, http: 400},
		"otra parte":                   {o: orders.Plan{Changes: []orders.PlanChange{planChange("on", "", "off")}}, http: 400},
		"parte que no hay":             {o: orders.Plan{Part: "x", Changes: three()}, http: 400},
		"VLAN de antes que no hay":     {o: orders.Plan{Changes: []orders.PlanChange{planChange("vlan", "10", "77")}}, http: 400},
		"descripción que no se repone": {o: orders.Plan{Changes: []orders.PlanChange{planChange("description", "PC", "Cámara")}}, http: 400},
		"sin confirmar":                {o: orders.Plan{Port: "Gi0/9", Changes: three()[:1]}, http: 428},
		"ya no está así":               {o: orders.Plan{Changes: []orders.PlanChange{three()[0], planChange("vlan", "10", "2")}}, http: 409},
		"VLAN que no hay":              {o: orders.Plan{Changes: []orders.PlanChange{planChange("vlan", "77", "1")}}, http: 400},
		"PIN malo":                     {o: orders.Plan{Changes: three(), PIN: "000000"}, http: 401},
		"de fuera":                     {o: orders.Plan{Changes: three(), Origin: "203.0.113.9"}, http: 403},
		"puerto raro":                  {o: orders.Plan{Port: "Gi0/05", Changes: three()}, http: 400},
	} {
		c.o.Confirmed = name != "sin confirmar"
		if _, err := b.plan(c.o); code(err) != c.http {
			t.Error(name, err)
		}
	}
	if l := b.ag.Writes(); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestPlanUndoesOnly(t *testing.T) {
	yesFalls := func(oid string, value any) func(map[string]any, fakeagent.Write) (bool, error) {
		return func(v map[string]any, e fakeagent.Write) (bool, error) {
			if e.OID == oid { // se cae con el cambio y vuelve al regresarlo
				v[operOid+"."+idx(5)] = map[bool]int{true: 2, false: 1}[e.Value == value]
			}
			return false, nil
		}
	}
	for name, c := range map[string]struct {
		neighbor *orders.Neighbor
		react    func(map[string]any, fakeagent.Write) (bool, error)
		detail   string
	}{
		"el switch rechaza el último": {neighbor: nil, react: func(_ map[string]any, e fakeagent.Write) (bool, error) {
			if strings.HasPrefix(e.OID, poeOid) {
				return false, errors.New("no")
			}
			return false, nil
		}, detail: "«Cortar PoE» no quedó"},
		"el enlace no vuelve": {neighbor: &orders.Neighbor{Type: "link", Name: "PC"}, react: yesFalls(vlanOid+"."+idx(5), 10), detail: "PC no volvió en 60 s"},
		"el vecino no vuelve": {neighbor: &orders.Neighbor{Type: "cdp", Name: "NORTE"}, react: nil, detail: "NORTE no volvió en 120 s"},
		"la MAC está en otro": {neighbor: &orders.Neighbor{Type: "mac", Name: "PC", MAC: "00:00:5e:00:53:0a"}, react: nil, detail: "PC no volvió en 120 s"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.ag.Set(cdpOid+"."+idx(5)+".1", "OTRO")
			b.ag.Set(fdbOid+".0.0.94.0.83.10", 7)
			b.ag.Set(bridgeOid+".7", 10109)
			if c.react != nil {
				b.ag.React(c.react)
			}
			e, err := b.plan(orders.Plan{Changes: three(), Neighbor: c.neighbor, NeighborS: 120})
			if err != nil || e.Phase != orders.Undone || !strings.Contains(e.Detail, c.detail) {
				t.Fatalf("%+v %v", e, err)
			}
			if e.Done[0].State != orders.Returned {
				t.Error(e.Done)
			}
			b.intact()
		})
	}
}

func TestPlanMacReturned(t *testing.T) {
	b := newBench(t)
	b.ag.Set(fdbOid+".0.0.94.0.83.10", 7)
	b.ag.Set(bridgeOid+".7", 10105)
	if e, err := b.plan(orders.Plan{Changes: three()[1:2], Neighbor: &orders.Neighbor{Type: "mac", Name: "PC", MAC: "00:00:5e:00:53:0a"}, NeighborS: 120}); err != nil || e.Phase != orders.Done {
		t.Fatalf("%+v %v", e, err)
	}
}

// Sin nada detrás, o solo la descripción, no se espera a nadie.
func TestPlanWithoutWait(t *testing.T) {
	b := newBench(t)
	if e, err := b.plan(orders.Plan{Changes: three()[:1], Neighbor: &orders.Neighbor{Type: "cdp", Name: "NORTE"}, NeighborS: 120}); err != nil || e.Phase != orders.Done || len(b.waits) != 0 {
		t.Fatalf("%+v %v %v", e, err, b.waits)
	}
	if e, err := b.plan(orders.Plan{Port: "Gi0/16", Part: orders.OnPart, Changes: []orders.PlanChange{planChange("on", "", "off")}}); err != nil || e.Phase != orders.Done || b.ag.Value(adminOid+"."+idx(16)) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestPlanNotCouldRevert(t *testing.T) {
	b := newBench(t)
	vlan, n := vlanOid+"."+idx(5), 0
	b.ag.React(func(_ map[string]any, e fakeagent.Write) (bool, error) {
		if strings.HasPrefix(e.OID, poeOid) {
			return false, errors.New("no")
		}
		if e.OID == vlan {
			if n++; n > 1 {
				return false, errors.New("no")
			}
		}
		return false, nil
	})
	e, err := b.plan(orders.Plan{Changes: three()})
	if err != nil || e.Phase != orders.Failed || !strings.Contains(e.Detail, "«VLAN» no se pudo regresar") || e.Raw == "" {
		t.Fatalf("%+v %v", e, err)
	}
	if b.ag.Value(aliasOid+"."+idx(5)) != "" { // lo demás sí se regresa
		t.Fatal(b.ag.Writes())
	}
}

// Lo que alguien cambió en medio no se pisa al regresar.
func TestPlanNotForeignOverwrites(t *testing.T) {
	b := newBench(t)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if strings.HasPrefix(e.OID, poeOid) {
			v[aliasOid+"."+idx(5)] = "de alguien"
			return false, errors.New("no")
		}
		return false, nil
	})
	e, err := b.plan(orders.Plan{Changes: three()})
	if err != nil || e.Phase != orders.Failed || b.ag.Value(aliasOid+"."+idx(5)) != "de alguien" || b.ag.Value(vlanOid+"."+idx(5)) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

// D1. Cortado a la mitad: al arrancar no se escribe nada, en ningún caso; se dice lo que se sabe y se puede regresar con el PIN.
func TestToStartNotWrites(t *testing.T) {
	for _, port := range []string{"Gi0/5", "Gi0/7", "Gi0/99"} { // aunque el diario diga un puerto intocable
		for _, state := range []string{orders.Tried, orders.Remained, orders.Returned, orders.Pending} {
			b := newBench(t)
			e := &orders.PlanState{ID: ids.New(), Port: port, Phase: orders.InProgress, Start: b.clock.now(), Done: []orders.PlanDone{
				{Line: "description", Action: "description", Before: "", Want: "PC", State: orders.Remained}, {Line: "vlan", Action: "vlan", Before: "1", Want: "10", State: state}}}
			if err := b.a.recordPlan(e, true); err != nil {
				t.Fatal(err)
			}
			b.ag.Set(aliasOid+"."+idx(5), "PC")
			b.ag.Set(vlanOid+"."+idx(5), 10)
			b.restart()
			b.a.Wait()
			r, err := b.planState(e.ID)
			want := map[string]string{orders.Tried: orders.UnknownKnows}[state]
			if want == "" {
				want = state
			}
			if err != nil || r.Phase != orders.Review || r.Done[0].State != orders.Remained || r.Done[1].State != want {
				t.Fatalf("%+v %v", r, err)
			}
			if len(b.ag.Writes()) != 0 || !b.a.turn.TryLock() {
				t.Fatal(port, b.ag.Writes())
			}
			b.a.turn.Unlock()
			b.restart()
			if r, _ := b.planState(e.ID); r.Phase != orders.Review {
				t.Error(r.Phase)
			}
			if port != "Gi0/5" || state == orders.Pending || state == orders.Returned {
				continue
			}
			c := three()[:2]
			if r, err := b.plan(orders.Plan{Part: orders.RevertPart, Changes: c}); err != nil || r.Phase != orders.Undone {
				t.Fatalf("%+v %v", r, err)
			}
			b.intact()
		}
	}
}

// D2. No se pudo anotar, no contestó, no se tocó nada: cada motivo el suyo.
func TestHonestReasons(t *testing.T) {
	b := newBench(t)
	n := 0
	b.ag.React(func(_ map[string]any, e fakeagent.Write) (bool, error) {
		if n++; n == 1 { // ya escribió lo primero: el diario deja de poderse escribir
			os.Remove(filepath.Join(b.dir, "actions.jsonl"))
			os.Mkdir(filepath.Join(b.dir, "actions.jsonl"), 0o700)
		}
		return false, nil
	})
	if e, err := b.plan(orders.Plan{Changes: three()}); err != nil || e.Phase != orders.Undone || e.Detail != "no se pudo anotar: se regresó todo" {
		t.Errorf("%+v %v", e, err)
	}
	b.intact()
	b = newBench(t)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if e.Value == 10 {
			go b.ag.Mute(true)
		}
		return false, nil
	})
	b.takes(func(time.Duration) { b.ag.Mute(false) })
	if e, err := b.plan(orders.Plan{Changes: three()}); err != nil || e.Phase != orders.Undone || e.Detail != "el switch no contestó: se regresó todo" {
		t.Errorf("%+v %v", e, err)
	}
	b.intact()
}

// leer deja la configuración como recién leída del switch.
func (b *bench) read(line string) {
	c := "hostname SW\n"
	for _, n := range []string{"1", "3", "5", "9", "16"} {
		c += "interface GigabitEthernet0/" + n + "\n description x\n" + line
	}
	b.a.Read([]byte(c+"end\n"), b.a.time())
}

// M1, D7. El ejecutor decide con lo que él leyó, y hace poco; y niega lo mismo que el núcleo.
func TestExecutorDecidesWithLive(t *testing.T) {
	b := newBench(t)
	o := orders.Plan{ID: ids.New(), Port: "Gi0/5", Part: orders.ApplyPart, Changes: three(), PIN: pin, Origin: lan, Neighbor: &orders.Neighbor{Type: "link", Name: "PC"}}
	asks := func(what string, http int) {
		t.Helper()
		n := len(b.ag.Writes())
		if _, err := b.a.RunPlan(ctx, o); code(err) != http || len(b.ag.Writes()) != n || strings.Contains(fmt.Sprint(err), "secreta") {
			t.Error(what, err)
		}
	}
	asks("sin leer", 409)
	b.read(" ip algo secreta\n")
	asks("renglón desconocido", 403)
	b.read("")
	b.clock.passes(readLasts + time.Second)
	asks("leída hace mucho", 409)
	b.read("")
	b.good(req{action: "description", port: "Gi0/9", value: text("z")})
	asks("cambió algo desde que se leyó", 409)
	time := b.a.time()
	b.good(req{action: "description", port: "Gi0/9", value: text("y")})
	b.a.Read([]byte("interface GigabitEthernet0/5\n description x\nend\n"), time)
	asks("cambió mientras se leía", 409)
	b.a.Read([]byte("interface GigabitEthernet0/9\n description x\nend\n"), b.a.time())
	asks("sin ese puerto", 409)
}

func TestPlanWithoutJournalNotTouchesNothing(t *testing.T) {
	b := newBench(t)
	b.a.c.Journal = filepath.Join(b.dir, "no", "exists")
	if _, err := b.plan(orders.Plan{Changes: three()}); code(err) != 503 || len(b.ag.Writes()) != 0 {
		t.Fatal(err, b.ag.Writes())
	}
	if !b.a.turn.TryLock() {
		t.Fatal("se quedó con el turno")
	}
}

func TestBusyPlan(t *testing.T) {
	b := newBench(t)
	waitTime, loose := make(chan struct{}), make(chan struct{})
	b.ag.React(func(map[string]any, fakeagent.Write) (bool, error) {
		select {
		case <-waitTime:
		default:
			close(waitTime)
			<-loose
		}
		return false, nil
	})
	o := orders.Plan{ID: ids.New(), Port: "Gi0/5", Part: orders.ApplyPart, Changes: three(), PIN: pin, Origin: lan, Neighbor: &orders.Neighbor{Type: "link", Name: "PC"}}
	b.read("")
	if _, err := b.a.RunPlan(ctx, o); err != nil {
		t.Fatal(err)
	}
	<-waitTime
	if b.a.turn.TryLock() {
		t.Error("el turno está libre")
	}
	f := fault.From(b.a.busy())
	if f == nil || f.Detail["id"] != o.ID || f.Detail["port"] != "Gi0/5" {
		t.Error(f)
	}
	close(loose)
	b.a.Wait()
}

// Mutación plan.go: con una acción en curso, lo leído no vale para aplicar aunque sea reciente (casi todo lo tapan el turno y la
// relectura; queda una carrera estrecha).
func TestLiveWithActionInProgress(t *testing.T) {
	b := newBench(t)
	a := b.a
	a.mu.Lock()
	a.readItem = readItem{lines: []string{"interface GigabitEthernet0/5", " switchport mode access", "!"}, when: a.now(), time: a.changes}
	a.mu.Unlock()
	if _, err := a.live("Gi0/5"); err != nil {
		t.Fatal("sin nada en curso sí vale:", err)
	}
	a.mu.Lock()
	a.progress = &orders.State{Action: "off"}
	a.mu.Unlock()
	if _, err := a.live("Gi0/5"); code(err) != 409 || fault.From(err).Code != "no_config" {
		t.Fatal(err)
	}
}

// Menor: al regresar, lo que se va a escribir (Si) se valida aunque el cambio no traiga Valor; y una VLAN que no es número no
// se escribe como 0.
func TestValidRevertThatWrites(t *testing.T) {
	b := newBench(t)
	length := strings.Repeat("ñ", 225) // 450 bytes, no ASCII
	c := []orders.PlanChange{{Line: "description", Action: "description", Si: length}}
	if _, err := b.plan(orders.Plan{Part: orders.RevertPart, Changes: c}); code(err) != 400 {
		t.Fatal("descripción sin validar:", err)
	}
	c = []orders.PlanChange{{Line: "vlan", Action: "vlan", Si: " 10"}}
	if _, err := b.plan(orders.Plan{Part: orders.RevertPart, Changes: c}); code(err) != 400 {
		t.Fatal("vlan sin validar:", err)
	}
	for _, e := range b.ag.Writes() {
		t.Fatal("escribió:", e)
	}
}

// Menor: pin.env se lee solo si nadie más que su dueño puede (como la llave de la firma).
func TestPinOnlyWith600(t *testing.T) {
	d := t.TempDir()
	r := pinFile(t, d)
	if !NewGuard(r, time.Now).Active() {
		t.Fatal("con 600 vale")
	}
	os.Chmod(r, 0o644)
	if NewGuard(r, time.Now).Active() {
		t.Fatal("con 644 no vale")
	}
}
