package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

func TestSchedule(t *testing.T) {
	b := newBench(t)
	c := map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}
	p := b.withPIN("POST", "/programadas", c)
	for role, k := range map[string]int{"lector": 403, "pared": 403} {
		q := p
		q.role = role
		if w := b.ask(q); w.Code != k {
			t.Error(role, w.Code)
		}
	}
	bad := p
	bad.cab = map[string]string{"X-Pin": "000000"}
	b.eg.pins = 0
	if w := b.ask(bad); w.Code != 401 || b.eg.pins != 1 { // un intento no cuenta dos
		t.Error(w.Code, b.eg.pins)
	}
	var x api.ScheduledChange
	b.eg.pins = 0
	if w := b.ask(p); w.Code != 201 || b.eg.pins != 1 || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !x.Active || x.Next == nil || x.Next.Weekday() != time.Monday || x.Who != "admin" || x.WhyNot != nil || x.Last != nil || x.Timezone != "UTC" {
		t.Errorf("%+v", x)
	}
	var l api.ScheduledChanges200JSONResponse
	b.good(req{method: "GET", rpath: "/api/v1/programadas", role: "lector"}, &l)
	if len(l.Data) != 1 || l.Max != 20 {
		t.Errorf("%+v", l)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/programadas", role: "pared"}); w.Code != 403 {
		t.Error("la pared la ve", w.Code)
	}
	if k, r := b.sessionHow("lector", "DELETE", "/programadas/"+x.Id.String(), nil); k != 403 {
		t.Error(k, r)
	}
	if k, r := b.sessionHow("admin", "DELETE", "/programadas/"+x.Id.String(), nil); k != 204 {
		t.Error(k, r)
	}
	if k, r := b.sessionHow("admin", "DELETE", "/programadas/"+x.Id.String(), nil); k != 409 {
		t.Error(k, r)
	}
	b.good(req{method: "GET", rpath: "/api/v1/programadas", role: "admin"}, &l)
	if d := l.Data[0]; d.Active || d.Cancelled == nil || d.Next != nil {
		t.Errorf("%+v", d)
	}
}

func TestSimulateScheduled(t *testing.T) {
	b := newBench(t)
	var r api.SimulateScheduledChange200JSONResponse
	u := "/api/v1/programadas/simular?puerto=Gi0/9&hora=04:00&"
	b.good(req{method: "GET", rpath: u + "accion=bounce&tipo=semanal&dias=lunes,jueves", role: "admin"}, &r)
	if len(r.Next) != 5 || r.WhyNot != nil || r.Warning != nil {
		t.Errorf("%+v", r)
	}
	b.good(req{method: "GET", rpath: u + "accion=vlan&tipo=semanal&dias=lunes", role: "admin"}, &r)
	if r.WhyNot == nil || r.Texts == nil {
		t.Errorf("%+v", r)
	}
	for q, k := range map[string]int{
		u + "accion=bounce&tipo=semanal&dias=lunes,lunes":                                           400,
		u + "accion=bounce&tipo=semanal":                                                            400,
		u + "accion=bounce&tipo=una&fecha=2020-01-01":                                               400,
		u + "accion=bounce&tipo=una&fecha=2099-01-01":                                               400,
		u + "accion=guardar&tipo=semanal&dias=lunes":                                                400,
		"/api/v1/programadas/simular?puerto=Gi9/9&hora=04:00&accion=bounce&tipo=semanal&dias=lunes": 404,
	} {
		if w := b.ask(req{method: "GET", rpath: q, role: "admin"}); w.Code != k {
			t.Error(q, w.Code, w.Body)
		}
	}
	if w := b.ask(req{method: "GET", rpath: u + "accion=bounce&tipo=semanal&dias=lunes", role: "lector"}); w.Code != 403 {
		t.Error(w.Code)
	}
	b.eg.mu.Lock()
	defer b.eg.mu.Unlock()
	if s := strings.Join(b.eg.requested, " "); strings.Contains(s, "/permisos") {
		t.Error("simular pidió algo", s)
	}
}

func TestRunsAndHealthOfScheduled(t *testing.T) {
	b := newBench(t)
	p := scheduled.Scheduled{ID: "0197a000-0000-7000-8000-000000000031", Action: "bounce", Port: "Gi0/9", When: scheduler.When{Type: "semanal", Hour: "04:00", Days: []string{"lunes"}}, Timezone: "UTC", Who: "admin", Active: true, Created: time.Now().UTC()}
	for i := range 5 {
		p.Runs = append(p.Runs, scheduled.Run{N: 5 - i, Due: time.Now().UTC().AddDate(0, 0, -i), Result: scheduled.UnknownDid, Reason: "A esa hora Tonatiuh no estaba corriendo", Texts: texts.Texts{"motivo": texts.T("programada.no.apagado")}})
	}
	j, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.op.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?,?)", "programada "+p.ID, string(j))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var v []time.Time
	u := "/api/v1/programadas/" + p.ID + "/corridas?limite=2"
	for c := ""; ; {
		var r api.ScheduledChangeRuns200JSONResponse
		b.good(req{method: "GET", rpath: u + c, role: "lector"}, &r)
		for _, x := range r.Data {
			v = append(v, x.Due)
		}
		if r.Next == nil {
			break
		}
		c = "&cursor=" + *r.Next
	}
	if len(v) != 5 || !slices.IsSortedFunc(v, func(a, b time.Time) int { return b.Compare(a) }) {
		t.Error(v)
	}
	is := func() bool {
		l, err := b.s.scheduledFindings(ctx)
		return err == nil && len(l) == 1 && l[0].Texts["que"].Key == "hallazgo.programada.que"
	}
	if !is() {
		t.Error("no está en Salud")
	}
	b.passes(8 * 24 * time.Hour)
	if is() {
		t.Error("sigue en Salud a los 8 días")
	}
}

func TestActionWallWithoutScheduled(t *testing.T) {
	b := newBench(t)
	e := orders.State{ID: "0197a000-0000-7000-8000-000000000051", Action: "bounce", Phase: orders.InProgress, Scheduled: "0197a000-0000-7000-8000-000000000052"}
	if b.s.Action(e).ScheduledChange == nil || b.s.WallAction(e).ScheduledChange != nil {
		t.Error("la pared ve el programado, o los demás no")
	}
}

// Cuando el ejecutor ya no la correría, se dice en la lista.
func TestReasonNotWithoutPermission(t *testing.T) {
	b := newBench(t)
	var x api.ScheduledChange
	b.good(b.withPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), &x)
	if err := b.s.Scheduler.Review(ctx); err != nil { // el ejecutor falso no guarda permisos
		t.Fatal(err)
	}
	var l api.ScheduledChanges200JSONResponse
	b.good(req{method: "GET", rpath: prefix + "/programadas", role: "admin"}, &l)
	if d := l.Data[0]; d.WhyNot == nil || (*d.Texts)["motivoNo"].Key != "programada.no.permiso" {
		t.Errorf("%+v", d)
	}
}
