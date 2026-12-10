package server

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
)

func (b *bench) syslog(t time.Time, text string) {
	b.t.Helper()
	t = t.UTC()
	d := filepath.Join(b.s.c.Syslog, "switch", t.Format("2006-01"))
	if err := os.MkdirAll(d, 0o700); err != nil {
		b.t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(d, t.Format("2006-01-02")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		b.t.Fatal(err)
	}
	fmt.Fprintf(f, `{"received":%q,"device":"switch","ip":"192.0.2.2","facility":"local7","severity":5,"level":"notice","cisco":"SYS-5-CONFIG_I","text":%q,"raw":"x"}`+"\n", t.Format(time.RFC3339Nano), text)
	if err := f.Close(); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) timeline(q string) (r api.Timeline200JSONResponse) {
	b.t.Helper()
	b.passes(16 * time.Second) // what is remembered
	b.good(req{method: "GET", rpath: "/api/v1/operations/timeline?" + q, role: "viewer"}, &r)
	return r
}

func say(r api.Timeline200JSONResponse) string {
	var l []string
	for _, c := range r.Data {
		l = append(l, string(c.Type)+":"+c.What)
	}
	return strings.Join(l, " | ")
}

func TestTimelineTime(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	if r := b.timeline(""); len(r.Data) != 0 || r.Next != nil {
		t.Fatalf("%+v", r)
	}
	b.backup()
	b.passes(time.Hour)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV\n ip secreto password 7 muysecreta", 1)
	b.passes(time.Hour)
	b.backup()
	r := b.timeline("")
	if len(r.Data) != 2 || say(r) != "lines:Gi0/8 changed; there is one candidate, unproven | session:Someone touched the configuration" || r.Data[0].Who != nil || *r.Data[0].Candidates[0].Who != "ana" || *r.Data[0].Candidates[0].Since != "192.0.2.60" || *r.Data[0].Port != "Gi0/8" || r.Data[0].BackupB == nil || len(r.Options.Who) != 1 {
		t.Fatalf("%+v", r)
	}
	if r.Data[0].Unchecked != nil && *r.Data[0].Unchecked || r.Data[1].Unchecked == nil || !*r.Data[1].Unchecked {
		t.Error("only the session comes from syslog alone", r.Data[0].Unchecked, r.Data[1].Unchecked)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/timeline", role: "viewer"}); strings.Contains(w.Body.String(), "muysecreta") {
		t.Error("a secret came out")
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/timeline", role: "wall"}); w.Code != 403 {
		t.Error(w.Code)
	}
	// the same configuration after touching it: it stayed the same
	b.passes(time.Hour)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	b.passes(time.Hour)
	b.backup()
	if r = b.timeline(""); len(r.Data) != 3 || !r.Data[0].Unchanged {
		t.Fatal(say(r))
	}
	// a plan is a single change, with its template
	b.ej.ends = allRemains
	b.live("free", 1, true, 0)
	b.passes(3 * time.Minute)
	b.live("free", 1, true, 0)
	m := b.dryRun("Gi0/9", "template=pc&description=PC&vlan=10&read=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/network/switch/ports/Gi0%2F9/plan", map[string]any{"template": "pc", "description": "PC", "vlan": 10, "fingerprint": *m.Fingerprint}), &e)
	b.plan(e.Id.String())
	b.s.Actions.Wait()
	r = b.timeline("type=plan")
	if say(r) != "plan:For a PC on Gi0/9" || len(r.Data[0].Blocks[0].Rows) != 3 {
		t.Fatalf("%s %+v", say(r), r.Data)
	}
	for q, n := range map[string]int{"device=ewc": 0, "who=ana": 3, "who=nadie": 0, "q=FOR+A+pc": 1, "q=TV": 0, "q=secreto": 1, "type=effect": 0, "type=session": 2} {
		if r := b.timeline(q); len(r.Data) != n {
			t.Error(q, say(r))
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/timeline?cursor=zz", role: "viewer"}); w.Code != http.StatusBadRequest {
		t.Error(w.Code)
	}
}

// One by one none is lost or repeated, not even those of the same instant or those of months ago.
func TestTimelineTimeByPages(t *testing.T) {
	b := newBench(t)
	now := b.now()
	want := map[string]bool{}
	ins := func(ago time.Duration, i int) {
		id := fmt.Sprintf("0197a000-0000-7000-8000-0000000000%02d", i)
		x := now.Add(-ago).Unix()
		if err := b.op.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, before, after, detail, start, end, who, since) VALUES (?,'off','Gi0/9','done','up','off','',?,?,'jefe','192.0.2.9')", id, x, x)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		want["a-"+id] = true
	}
	for i, d := range []time.Duration{time.Hour, time.Hour, time.Hour, 20 * 24 * time.Hour, 100 * 24 * time.Hour, 100 * 24 * time.Hour, 182 * 24 * time.Hour} {
		ins(d, i)
	}
	for _, bound := range []int{1, 2, 100} {
		seen, cursor, n := map[string]bool{}, "", 0
		for {
			r := b.timeline(fmt.Sprintf("limit=%d&cursor=%s", bound, cursor))
			for _, c := range r.Data {
				if seen[c.Id] {
					t.Error("repeated", c.Id)
				}
				seen[c.Id] = true
			}
			if n++; r.Next == nil || n > 30 {
				break
			}
			cursor = *r.Next
		}
		if len(seen) != len(want) {
			t.Errorf("limit %d: %d of %d in %d pages", bound, len(seen), len(want), n)
		}
	}
}

// B14, the audit's case: backup A, a CONFIG_I that changes something, backup B, and the window asked for starting between A and the
// CONFIG_I. What changed can't come out as «touched and stayed the same». It didn't reproduce (segment loads backup B and Join
// attributes it): it stays as a guard.
func TestTimelineEdgeBetweenBackupAndConfig(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	b.backup()
	b.passes(time.Hour)
	b.backup() // A: no changes, a «seen» before the CONFIG_I
	a := b.now()
	b.passes(15 * time.Minute)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV2", 1)
	b.passes(5 * time.Minute)
	b.backup() // B, with the change
	b.passes(time.Hour)
	b.backup() // no changes: a «seen» afterwards
	r := b.timeline("since=" + url.QueryEscape(a.Add(10*time.Minute).UTC().Format(time.RFC3339)))
	for _, x := range r.Data {
		if x.Unchanged {
			t.Fatalf("came out unchanged: %s", say(r))
		}
	}
	if !strings.Contains(say(r), "Gi0/8 changed") {
		t.Fatalf("the change didn't come out: %s", say(r))
	}
}
