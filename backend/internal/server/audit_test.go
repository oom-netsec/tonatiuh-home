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
		w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/auditoria", role: role})
		if strings.Contains(w.Body.String(), "muysecreta") {
			t.Error("salió un secreto")
		}
		var r api.Audit200JSONResponse
		b.good(req{method: "GET", rpath: "/api/v1/operacion/auditoria", role: role}, &r)
		if len(r) != 1 {
			t.Fatal(r)
		}
		return r[0]
	}
	if a := view("lector"); a.Rating != nil || or(a.Reason, "") != "Todavía no hay un respaldo" || a.Total != 24 || a.Reviewed != 0 {
		t.Fatalf("%+v", a)
	}
	b.backup()
	a := view("lector")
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
	if h == nil || len(h.Lines) != 1 || !strings.Contains(h.Lines[0].Text, "oculto") || h.Lines[0].N != 3 {
		t.Fatalf("%+v", h)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/auditoria", role: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
	rpath := "/api/v1/operacion/auditoria/switch/S11.line_vty_0_4/silencio"
	for _, x := range []struct {
		p    req
		code int
	}{
		{req{method: "PUT", rpath: rpath, role: "lector", body: map[string]any{"motivo": "porque sí"}}, 403},
		{req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"motivo": "   \n"}}, 400},
		{req{method: "PUT", rpath: strings.Replace(rpath, "S11.line_vty_0_4", "S99", 1), role: "admin", body: map[string]any{"motivo": "porque sí"}}, 404},
		{req{method: "PUT", rpath: strings.Replace(rpath, "switch", "ewc", 1), role: "admin", body: map[string]any{"motivo": "porque sí"}}, 404},
		{req{method: "DELETE", rpath: rpath, role: "admin"}, 404},
		{req{method: "PUT", rpath: rpath, role: "admin", body: map[string]any{"motivo": "cuarto cerrado"}}, 204},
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
		t.Error("lo silenciado no cuenta, ni cumple", *a.Rating, *m.Rating)
	}
	if w := b.ask(req{method: "DELETE", rpath: rpath, role: "admin"}); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if *view("admin").Rating != *a.Rating {
		t.Error("no se oyó")
	}
	var bit struct{ Data []api.AuditEntry }
	b.good(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "admin"}, &bit)
	if bit.Data[0].What != "auditoría: oír" || bit.Data[1].What != "auditoría: silenciar" || bit.Data[1].Detail != "cuarto cerrado" {
		t.Error(bit.Data[:2])
	}
}
