package servidor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/textos"
)

func TestProgramar(t *testing.T) {
	b := nuevoBanco(t)
	c := map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}
	p := b.conPIN("POST", "/programadas", c)
	for rol, k := range map[string]int{"lector": 403, "pared": 403} {
		q := p
		q.rol = rol
		if w := b.pedir(q); w.Code != k {
			t.Error(rol, w.Code)
		}
	}
	malo := p
	malo.cab = map[string]string{"X-Pin": "000000"}
	b.ej.pines = 0
	if w := b.pedir(malo); w.Code != 401 || b.ej.pines != 1 { // un intento no cuenta dos
		t.Error(w.Code, b.ej.pines)
	}
	var x api.Programada
	b.ej.pines = 0
	if w := b.pedir(p); w.Code != 201 || b.ej.pines != 1 || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !x.Activa || x.Siguiente == nil || x.Siguiente.Weekday() != time.Monday || x.Quien != "admin" || x.MotivoNo != nil || x.Ultima != nil || x.Zona != "UTC" {
		t.Errorf("%+v", x)
	}
	var l api.Programadas200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/programadas", rol: "lector"}, &l)
	if len(l.Datos) != 1 || l.Maximo != 20 {
		t.Errorf("%+v", l)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/programadas", rol: "pared"}); w.Code != 403 {
		t.Error("la pared la ve", w.Code)
	}
	if k, r := b.comoSesion("lector", "DELETE", "/programadas/"+x.Id.String(), nil); k != 403 {
		t.Error(k, r)
	}
	if k, r := b.comoSesion("admin", "DELETE", "/programadas/"+x.Id.String(), nil); k != 204 {
		t.Error(k, r)
	}
	if k, r := b.comoSesion("admin", "DELETE", "/programadas/"+x.Id.String(), nil); k != 409 {
		t.Error(k, r)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/programadas", rol: "admin"}, &l)
	if d := l.Datos[0]; d.Activa || d.Cancelada == nil || d.Siguiente != nil {
		t.Errorf("%+v", d)
	}
}

func TestSimularProgramada(t *testing.T) {
	b := nuevoBanco(t)
	var r api.SimularProgramada200JSONResponse
	u := "/api/v1/programadas/simular?puerto=Gi0/9&hora=04:00&"
	b.bien(pedido{metodo: "GET", ruta: u + "accion=bounce&tipo=semanal&dias=lunes,jueves", rol: "admin"}, &r)
	if len(r.Siguientes) != 5 || r.MotivoNo != nil || r.Aviso != nil {
		t.Errorf("%+v", r)
	}
	b.bien(pedido{metodo: "GET", ruta: u + "accion=vlan&tipo=semanal&dias=lunes", rol: "admin"}, &r)
	if r.MotivoNo == nil || r.Textos == nil {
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
		if w := b.pedir(pedido{metodo: "GET", ruta: q, rol: "admin"}); w.Code != k {
			t.Error(q, w.Code, w.Body)
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: u + "accion=bounce&tipo=semanal&dias=lunes", rol: "lector"}); w.Code != 403 {
		t.Error(w.Code)
	}
	b.ej.mu.Lock()
	defer b.ej.mu.Unlock()
	if s := strings.Join(b.ej.pidio, " "); strings.Contains(s, "/permisos") {
		t.Error("simular pidió algo", s)
	}
}

func TestCorridasYSaludDeProgramadas(t *testing.T) {
	b := nuevoBanco(t)
	p := programadas.Programada{ID: "0197a000-0000-7000-8000-000000000031", Accion: "bounce", Puerto: "Gi0/9", Cuando: agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"lunes"}}, Zona: "UTC", Quien: "admin", Activa: true, Creada: time.Now().UTC()}
	for i := range 5 {
		p.Corridas = append(p.Corridas, programadas.Corrida{N: 5 - i, Tocaba: time.Now().UTC().AddDate(0, 0, -i), Resultado: programadas.NoSeHizo, Motivo: "A esa hora Tonatiuh no estaba corriendo", Textos: textos.Textos{"motivo": textos.T("programada.no.apagado")}})
	}
	j, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.op.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?,?)", "programada "+p.ID, string(j))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var v []time.Time
	u := "/api/v1/programadas/" + p.ID + "/corridas?limite=2"
	for c := ""; ; {
		var r api.CorridasProgramada200JSONResponse
		b.bien(pedido{metodo: "GET", ruta: u + c, rol: "lector"}, &r)
		for _, x := range r.Datos {
			v = append(v, x.Tocaba)
		}
		if r.Siguiente == nil {
			break
		}
		c = "&cursor=" + *r.Siguiente
	}
	if len(v) != 5 || !slices.IsSortedFunc(v, func(a, b time.Time) int { return b.Compare(a) }) {
		t.Error(v)
	}
	esta := func() bool {
		l, err := b.s.hallazgosProgramadas(ctx)
		return err == nil && len(l) == 1 && l[0].Textos["que"].Clave == "hallazgo.programada.que"
	}
	if !esta() {
		t.Error("no está en Salud")
	}
	b.pasa(8 * 24 * time.Hour)
	if esta() {
		t.Error("sigue en Salud a los 8 días")
	}
}

func TestAccionParedSinProgramada(t *testing.T) {
	b := nuevoBanco(t)
	e := ordenes.Estado{ID: "0197a000-0000-7000-8000-000000000051", Accion: "bounce", Fase: ordenes.EnCurso, Programada: "0197a000-0000-7000-8000-000000000052"}
	if b.s.Accion(e).Programada == nil || b.s.AccionPared(e).Programada != nil {
		t.Error("la pared ve el programado, o los demás no")
	}
}

// Cuando el ejecutor ya no la correría, se dice en la lista.
func TestMotivoNoSinPermiso(t *testing.T) {
	b := nuevoBanco(t)
	var x api.Programada
	b.bien(b.conPIN("POST", "/programadas", map[string]any{"accion": "bounce", "puerto": "Gi0/9", "cuando": map[string]any{"tipo": "semanal", "hora": "04:00", "dias": []string{"lunes"}}, "confirmado": true}), &x)
	if err := b.s.Agenda.Revisar(ctx); err != nil { // el ejecutor falso no guarda permisos
		t.Fatal(err)
	}
	var l api.Programadas200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/programadas", rol: "admin"}, &l)
	if d := l.Datos[0]; d.MotivoNo == nil || (*d.Textos)["motivoNo"].Clave != "programada.no.permiso" {
		t.Errorf("%+v", d)
	}
}
