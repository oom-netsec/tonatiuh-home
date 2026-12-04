package servidor

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
)

func TestAuditoriaDelRespaldo(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(false)
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community muysecreta RO\nenable password 7 muysecreta\nline vty 0 4\n exec-timeout 0 0\n", 1)
	ver := func(rol string) api.Auditoria {
		t.Helper()
		w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/auditoria", rol: rol})
		if strings.Contains(w.Body.String(), "muysecreta") {
			t.Error("salió un secreto")
		}
		var r api.Auditoria200JSONResponse
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/auditoria", rol: rol}, &r)
		if len(r) != 1 {
			t.Fatal(r)
		}
		return r[0]
	}
	if a := ver("lector"); a.Calificacion != nil || o(a.Motivo, "") != "Todavía no hay un respaldo" || a.Total != 24 || a.Revisadas != 0 {
		t.Fatalf("%+v", a)
	}
	b.respaldar()
	a := ver("lector")
	if a.Calificacion == nil || a.Respaldo == nil || a.Revisadas+len(a.NoSeSabe) != 24 {
		t.Fatalf("%+v", a)
	}
	cual := func(a api.Auditoria, id string) *api.HallazgoAuditoria {
		for i := range a.Hallazgos {
			if a.Hallazgos[i].Id == id {
				return &a.Hallazgos[i]
			}
		}
		return nil
	}
	h := cual(a, "S1")
	if h == nil || len(h.Lineas) != 1 || !strings.Contains(h.Lineas[0].Texto, "oculto") || h.Lineas[0].N != 3 {
		t.Fatalf("%+v", h)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/auditoria", rol: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
	ruta := "/api/v1/operacion/auditoria/switch/S11.line_vty_0_4/silencio"
	for _, x := range []struct {
		p    pedido
		code int
	}{
		{pedido{metodo: "PUT", ruta: ruta, rol: "lector", cuerpo: map[string]any{"motivo": "porque sí"}}, 403},
		{pedido{metodo: "PUT", ruta: ruta, rol: "admin", cuerpo: map[string]any{"motivo": "   \n"}}, 400},
		{pedido{metodo: "PUT", ruta: strings.Replace(ruta, "S11.line_vty_0_4", "S99", 1), rol: "admin", cuerpo: map[string]any{"motivo": "porque sí"}}, 404},
		{pedido{metodo: "PUT", ruta: strings.Replace(ruta, "switch", "ewc", 1), rol: "admin", cuerpo: map[string]any{"motivo": "porque sí"}}, 404},
		{pedido{metodo: "DELETE", ruta: ruta, rol: "admin"}, 404},
		{pedido{metodo: "PUT", ruta: ruta, rol: "admin", cuerpo: map[string]any{"motivo": "cuarto cerrado"}}, 204},
	} {
		if w := b.pedir(x.p); w.Code != x.code {
			t.Error(x.p.metodo, x.p.ruta, w.Code, w.Body)
		}
	}
	m := ver("admin")
	if h := cual(m, "S11.line_vty_0_4"); h == nil || h.Silenciado == nil || h.Silenciado.Motivo != "cuarto cerrado" || h.Silenciado.Quien != "admin" || time.Since(h.Silenciado.Cuando) > time.Minute {
		t.Fatalf("%+v", h)
	}
	if *m.Calificacion <= *a.Calificacion || m.Cumplen != a.Cumplen {
		t.Error("lo silenciado no cuenta, ni cumple", *a.Calificacion, *m.Calificacion)
	}
	if w := b.pedir(pedido{metodo: "DELETE", ruta: ruta, rol: "admin"}); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if *ver("admin").Calificacion != *a.Calificacion {
		t.Error("no se oyó")
	}
	var bit struct{ Datos []api.Asiento }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}, &bit)
	if bit.Datos[0].Que != "auditoría: oír" || bit.Datos[1].Que != "auditoría: silenciar" || bit.Datos[1].Detalle != "cuarto cerrado" {
		t.Error(bit.Datos[:2])
	}
}
