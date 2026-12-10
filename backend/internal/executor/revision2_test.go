package executor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

// takes says when something happens while waiting.
func (b *bench) takes(f func(total time.Duration)) {
	ini := b.clock.now()
	b.a.wait = func(_ context.Context, d time.Duration) {
		b.mu.Lock()
		b.waits = append(b.waits, d)
		b.mu.Unlock()
		b.clock.passes(d)
		f(b.clock.now().Sub(ini))
	}
}

// 4. The switch goes silent mid-run: it keeps trying until it answers, and reverts.
func TestInsistsInRevert(t *testing.T) {
	for _, silences := range []time.Duration{2 * time.Minute, time.Hour} {
		b := newBench(t)
		b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
			if strings.HasPrefix(e.OID, poeOid) && e.Value == 2 {
				v[operOid+"."+idx(5)] = 2
				go b.ag.Mute(true)
			}
			return false, nil
		})
		b.takes(func(d time.Duration) {
			if d > silences {
				b.ag.Mute(false)
			}
		})
		o := orders.Plan{ID: ids.New(), Changes: three()}
		e, err := b.plan(o)
		if err != nil {
			t.Fatal(err)
		}
		if silences < roundLimit {
			if e.Phase != orders.Undone {
				t.Errorf("%v: %+v", silences, e)
			}
			b.ag.Mute(false)
			b.intact()
			continue
		}
		if e.Phase != orders.Review || e.Done[0].State != orders.UnknownKnows || e.Done[1].State != orders.UnknownKnows {
			t.Errorf("what was not read is unknown: %+v", e)
		}
		// and it can be tried again
		b.ag.Mute(false)
		b.ag.React(reaction)
		for i := range o.Changes {
			o.Changes[i].Si = e.Done[i].Before
		}
		r, err := b.plan(orders.Plan{Part: orders.RevertPart, Changes: o.Changes})
		if err != nil || r.Phase != orders.Undone || r.Done[0].State != orders.Returned {
			t.Errorf("%+v %v", r, err)
		}
		b.intact()
	}
}

// 5. The outcome could not be recorded: on return it is not undone, and it says it needs checking.
func TestFinalWithoutRecordNotUndoes(t *testing.T) {
	b := newBench(t)
	o := orders.Plan{ID: ids.New(), Changes: three()[:2]}
	b.takes(func(time.Duration) { b.a.c.Journal = filepath.Join(b.dir, "no", "room") }) // everything was written and it is waiting: the disk fills up
	if e, err := b.plan(o); err != nil || e.Phase != orders.Done {
		t.Fatalf("%+v %v", e, err)
	}
	n := len(b.ag.Writes())
	b.restart()
	b.a.Wait()
	if e, err := b.planState(o.ID); err != nil || e.Phase != orders.Review || len(b.ag.Writes()) != n {
		t.Fatalf("%+v %v", e, err)
	}
}

// D8. Zeros and huge lines do not prevent startup or take the rest with them.
func TestJournalWithZeros(t *testing.T) {
	b := newBench(t)
	a := b.good(req{action: "description", value: text("x")})
	rpath := filepath.Join(b.dir, "actions.jsonl")
	f, _ := os.OpenFile(rpath, os.O_APPEND|os.O_WRONLY, 0o600)
	f.Write(make([]byte, 3<<20))
	f.Close()
	e := b.good(req{action: "description", value: text("y")})
	b.restart()
	for _, id := range []string{a.ID, e.ID} {
		if x, err := b.a.State(id); err != nil || x.Phase != orders.Done {
			t.Error(err)
		}
	}
}

// 5. If there is room again, the outcome is recorded.
func TestFinalRetries(t *testing.T) {
	b := newBench(t)
	good, n := b.a.c.Journal, 0
	b.takes(func(time.Duration) {
		if n++; n == 1 {
			b.a.c.Journal = filepath.Join(b.dir, "no", "room")
		} else if n == 4 {
			b.a.c.Journal = good
		}
	})
	e, err := b.plan(orders.Plan{Changes: three()[:2]})
	if err != nil || e.Phase != orders.Done {
		t.Fatalf("%+v %v", e, err)
	}
	b.restart()
	if r, _ := b.a.PlanState(e.ID); r.Phase != orders.Done {
		t.Error(r.Phase)
	}
}

// 5. A broken line does not take the next one with it.
func TestSplitJournal(t *testing.T) {
	b := newBench(t)
	f, err := os.OpenFile(filepath.Join(b.dir, "actions.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"plan":{"id":"x","pue`)
	f.Close()
	a := orders.State{ID: ids.New(), Action: "description", Phase: orders.Done}
	if err := b.a.remember(&a, true); err != nil { // its only line
		t.Fatal(err)
	}
	e, err := b.plan(orders.Plan{Changes: three()[1:2]})
	if err != nil {
		t.Fatal(err)
	}
	b.restart()
	if x, err := b.a.State(a.ID); err != nil || x.Phase != orders.Done {
		t.Error("the action was lost", err)
	}
	if x, err := b.a.PlanState(e.ID); err != nil || x.Phase != orders.Done {
		t.Error("the plan was lost", err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "actions.jsonl"))
	for _, l := range strings.Split(string(d), "\n")[1:] {
		if l != "" && !json.Valid([]byte(l)) {
			t.Error(l)
		}
	}
}

// Minor: with the link down at the start it still waits for what the dry run saw; and with a link it did not see, nothing is done.
func TestNeighborAndLink(t *testing.T) {
	b := newBench(t)
	b.ag.Set(operOid+"."+idx(5), 2)
	if e, err := b.plan(orders.Plan{Changes: three(), Neighbor: &orders.Neighbor{Type: "cdp", Name: "NORTE"}, NeighborS: 120}); err != nil || e.Phase != orders.Undone {
		t.Errorf("%+v %v", e, err)
	}
	b.intact()
	b.ag.Set(operOid+"."+idx(5), 1)
	n := len(b.ag.Writes())
	b.read("")
	if _, err := b.a.RunPlan(ctx, orders.Plan{ID: ids.New(), Port: "Gi0/5", Part: orders.ApplyPart, Changes: three(), PIN: pin, Origin: lan, Confirmed: true}); code(err) != 409 || len(b.ag.Writes()) != n {
		t.Error(err)
	}
}

// A2. When reverting it was written and could not be verified: it keeps trying, and if it already reverted, it says so.
func TestReturnWithoutCheck(t *testing.T) {
	b := newBench(t)
	b.a.e = afterDeletes{b.a.e, b.ag} // as soon as it writes the previous 1, the switch goes silent
	var silent time.Duration
	b.takes(func(d time.Duration) {
		if v := b.ag.Value(vlanOid + "." + idx(5)); v == 1 && silent == 0 {
			silent = d
		} else if silent > 0 && d > silent+time.Minute {
			b.ag.Mute(false)
		}
	})
	e, err := b.plan(orders.Plan{Changes: three()[1:2], Neighbor: &orders.Neighbor{Type: "cdp", Name: "NORTE"}, NeighborS: 20})
	if err != nil || e.Phase != orders.Undone || e.Done[0].State != orders.Returned {
		t.Fatalf("%+v %v", e, err)
	}
	b.intact()
}

// 10. Trunk by configuration: shut down it does not look like one, but its access VLAN is not touched.
func TestConfiguredTrunk(t *testing.T) {
	for mode, http := range map[int]int{1: 400, 5: 400, 2: 0, 4: 0} {
		b := newBench(t)
		b.ag.Set(modeOid+"."+idx(5), mode)
		if _, err := b.plan(orders.Plan{Changes: three()}); code(err) != http {
			t.Error(mode, err)
		}
	}
}

// Before writing each thing, the journal already says it is going to be tried.
func TestRecordsBeforeOfWrite(t *testing.T) {
	b := newBench(t)
	journal, missing := filepath.Join(b.dir, "actions.jsonl"), map[string]string{aliasOid: "description", vlanOid: "vlan", poeOid: "poe_off"}
	var bad []string
	b.ag.React(func(_ map[string]any, e fakeagent.Write) (bool, error) {
		d, _ := os.ReadFile(journal)
		b.mu.Lock()
		defer b.mu.Unlock()
		for oid, action := range missing {
			if strings.HasPrefix(e.OID, oid+".") {
				delete(missing, oid)
				if !strings.Contains(string(d), `"action":"`+action+`"`) || !tried(string(d), action) {
					bad = append(bad, action)
				}
			}
		}
		return false, nil
	})
	e, err := b.plan(orders.Plan{Changes: three()})
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil || e.Phase != orders.Done || len(missing) != 0 || len(bad) != 0 {
		t.Fatal(e.Phase, err, missing, bad)
	}
}

func tried(journal, action string) bool {
	l := strings.Split(strings.TrimSpace(journal), "\n")
	var r struct{ Plan orders.PlanState }
	json.Unmarshal([]byte(l[len(l)-1]), &r)
	for _, h := range r.Plan.Done {
		if h.Action == action {
			return h.State == orders.Tried
		}
	}
	return false
}

// Gi0/8 and Gi0/7: no part of any plan.
func TestNonePartInForbidden(t *testing.T) {
	b := newBench(t)
	os.WriteFile(filepath.Join(b.dir, "protected.json"), []byte(`{}`), 0o600)
	for _, p := range []string{"Gi0/8", "Gi0/7"} {
		for part, c := range map[string]orders.PlanChange{orders.ApplyPart: planChange("description", "x", ""), orders.OnPart: planChange("on", "", "off"), orders.UndoPart: planChange("description", "x", ""), orders.RevertPart: planChange("description", "x", "")} {
			b.read("")
			_, err := b.a.RunPlan(ctx, orders.Plan{ID: ids.New(), Port: p, Part: part, Changes: []orders.PlanChange{c}, PIN: pin, Origin: lan, Confirmed: true})
			if code(err) != 403 || fault.From(err).Text.Key != "error.plan.port" {
				t.Error(p, part, err)
			}
		}
	}
	if len(b.ag.Writes()) != 0 {
		t.Error(b.ag.Writes())
	}
}

// B1. The index now belongs to another port: nothing more is written, and that is the reason given.
func TestChangedIndex(t *testing.T) {
	b := newBench(t)
	b.ag.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		if strings.HasPrefix(e.OID, vlanOid) {
			v[nameOid+"."+idx(5)] = "Gi0/6"
		}
		return false, nil
	})
	e, err := b.plan(orders.Plan{Changes: three()})
	if err != nil || e.Phase != orders.Review || !strings.Contains(e.Detail, "changed its index") || len(b.en(poeOid+".1.5")) != 0 || len(b.en(vlanOid+"."+idx(5))) != 1 {
		t.Fatalf("%+v %v %v", e, err, b.ag.Writes())
	}
}
