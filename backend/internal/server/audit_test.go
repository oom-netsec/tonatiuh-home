package server

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
)

func TestAuditOfBackup(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(false)
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community muysecreta RO\nenable password 7 muysecreta\nline vty 0 4\n exec-timeout 0 0\n", 1)
	view := func(role string) api.Audit {
		t.Helper()
		w := b.ask(req{method: "GET", rpath: "/api/v1/operations/audit", role: role})
		if strings.Contains(w.Body.String(), "muysecreta") {
			t.Error("a secret came out")
		}
		var r api.Audit200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/operations/audit", role: role}, &r)
		if len(r) != 1 {
			t.Fatal(r)
		}
		return r[0]
	}
	if a := view("viewer"); a.Rating != nil || o(a.Reason, "") != "There is no backup yet" || a.Total != 24 || a.Reviewed != 0 {
		t.Fatalf("%+v", a)
	}
	b.backup()
	a := view("viewer")
	if a.Rating == nil || a.Backup == nil || a.Reviewed+len(a.Unknown) != 24 {
		t.Fatalf("%+v", a)
	}
	which := func(a api.Audit, id string) *api.AuditFinding {
		for i := range a.Findings {
			if a.Findings[i].Id == id {
				return &a.Findings[i]
			}
		}
		return nil
	}
	h := which(a, "S1")
	if h == nil || len(h.Lines) != 1 || !strings.Contains(h.Lines[0].Text, "hidden") || h.Lines[0].N != 3 {
		t.Fatalf("%+v", h)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operations/audit", role: "wall"}); w.Code != 403 {
		t.Error(w.Code)
	}
	rpath := "/api/v1/operations/audit/switch/S11.line_vty_0_4/silence"
	for _, x := range []struct {
		p    req
		code int
	}{
		{p: req{method: "PUT", rpath: rpath, role: "viewer", body: map[string]any{"reason": "just because"}}, code: 403},
		{p: req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"reason": "   \n"}}, code: 400},
		{p: req{method: "PUT", rpath: strings.Replace(rpath, "S11.line_vty_0_4", "S99", 1), role: "admin", body: map[string]any{"reason": "just because"}}, code: 404},
		{p: req{method: "PUT", rpath: strings.Replace(rpath, "switch", "ewc", 1), role: "admin", body: map[string]any{"reason": "just because"}}, code: 404},
		{p: req{method: "DELETE", rpath: rpath, role: "admin"}, code: 404},
		{p: req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"reason": "cuarto cerrado"}}, code: 204},
	} {
		if w := b.ask(x.p); w.Code != x.code {
			t.Error(x.p.method, x.p.rpath, w.Code, w.Body)
		}
	}
	m := view("admin")
	if h := which(m, "S11.line_vty_0_4"); h == nil || h.Silenced == nil || h.Silenced.Reason != "cuarto cerrado" || h.Silenced.Who != "admin" || time.Since(h.Silenced.When) > time.Minute {
		t.Fatalf("%+v", h)
	}
	if *m.Rating <= *a.Rating || m.Pass != a.Pass {
		t.Error("what is silenced neither counts nor passes", *a.Rating, *m.Rating)
	}
	if w := b.ask(req{method: "DELETE", rpath: rpath, role: "admin"}); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if *view("admin").Rating != *a.Rating {
		t.Error("it was not unsilenced")
	}
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "admin"}, &bit)
	if bit.Data[0].What != "audit: unsilence" || bit.Data[1].What != "audit: silence" || bit.Data[1].Detail != "cuarto cerrado" {
		t.Error(bit.Data[:2])
	}
}
