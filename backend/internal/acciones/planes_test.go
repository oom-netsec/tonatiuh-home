package acciones

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"tonatiuh/backend/internal/base"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/plantillas"
	"tonatiuh/backend/internal/textos"
)

func unPlan() Plan {
	v := "PC"
	return Plan{ID: ids.Nuevo(), Puerto: "Gi0/9", Plantilla: "pc", Quien: "jefe", Inicio: time.Now().UTC(), Copiar: []string{}, Inverso: []string{},
		Renglones: []RenglonPlan{{Paso: plantillas.Paso{ID: "descripcion", Accion: "descripcion", Valor: &v, Comando: "description PC"}, Resultado: ordenes.Pendiente}}}
}

var unCambio = func() []ordenes.CambioPlan {
	v := "PC"
	return []ordenes.CambioPlan{{Renglon: "descripcion", Accion: "descripcion", Valor: &v}}
}()

func (x *banco) correr(p Plan) (Plan, error) {
	return x.a.CorrerPlan(ctx, Aplicar, "482913", "jefe", "192.0.2.9", false, func() (Pedido, error) { return Pedido{Plan: p, Cambios: unCambio}, nil })
}

// El núcleo se reinicia con un plan corriendo: lo sigue y lo cierra una sola vez.
func TestPlanRecuperado(t *testing.T) {
	x := nuevo(t)
	p := unPlan()
	p.Fase, p.Corre = ordenes.EnCurso, &Corrida{ids.Nuevo(), Aplicar, "jefe", "192.0.2.9"}
	j, _ := json.Marshal(p)
	if err := x.a.exec(ctx, "INSERT INTO ajustes VALUES (?,?)", clavePlan+p.Puerto, string(j)); err != nil {
		t.Fatal(err)
	}
	ahora := time.Now().UTC()
	fin := ordenes.EstadoPlan{Fase: ordenes.Hecha, Detalle: "quedó como el simulacro", Textos: textos.Textos{"detalle": textos.T("planestado.hecha")}, Fin: &ahora,
		Hechos: []ordenes.HechoPlan{{Renglon: "descripcion", Accion: "descripcion", Quiero: "PC", Estado: ordenes.Quedo, Cuando: ahora}}, Escrituras: []ordenes.EscrituraPlan{{Accion: "descripcion", Despues: "PC", OK: true, Cuando: ahora}}}
	x.f.plan = &fin
	if err := x.a.Recuperar(ctx); err != nil {
		t.Fatal(err)
	}
	if v := x.a.PlanActual(); v == nil || v.ID != p.ID {
		t.Fatal(v)
	}
	x.a.Esperar()
	r, err := x.a.Plan(ctx, p.ID)
	if err != nil || r.Fase != ordenes.Hecha || !r.Renglones[0].Hizo || r.Corre != nil || x.a.PlanActual() != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if err := x.a.cerrarPlan(ctx, p, fin); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := x.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM acciones WHERE accion = 'descripcion' AND fase = 'hecha'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Rechazado, el anterior sigue ahí. Sin respuesta, se sigue preguntando.
func TestPlanRechazadoNoBorraElAnterior(t *testing.T) {
	x := nuevo(t)
	antes := unPlan()
	antes.Fase = ordenes.Hecha
	j, _ := json.Marshal(antes)
	if err := x.a.exec(ctx, "INSERT INTO ajustes VALUES (?,?)", clavePlan+antes.Puerto, string(j)); err != nil {
		t.Fatal(err)
	}
	x.f.err = fallo.Conflicto("cambio", "x").T("error.plan.cambio")
	if _, err := x.correr(unPlan()); fallo.De(err) == nil || fallo.De(err).HTTP != 409 {
		t.Fatal(err)
	}
	if p, err := x.a.PlanDe(ctx, "Gi0/9"); err != nil || p.ID != antes.ID {
		t.Fatal(p, err)
	}
	x.f.err = firma.ErrSinRespuesta
	n := unPlan()
	if _, err := x.correr(n); fallo.De(err) == nil || fallo.De(err).HTTP != 503 {
		t.Fatal(err)
	}
	x.a.Esperar() // el ejecutor no lo conoce
	if p, err := x.a.Plan(ctx, n.ID); err != nil || p.Fase != ordenes.Revisar {
		t.Fatalf("%+v %v", p, err)
	}
	x.rastro(t)
}

// Dos administradores a la vez: mientras uno decide y manda, el otro espera y ve lo que quedó.
func TestPlanesDeUnoEnUno(t *testing.T) {
	x := nuevo(t)
	ahora := time.Now().UTC()
	x.f.plan = &ordenes.EstadoPlan{Fase: ordenes.EnCurso, Inicio: ahora}
	var dentro, juntos atomic.Int32
	var ocupados atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := x.a.CorrerPlan(ctx, Aplicar, "482913", "jefe", "192.0.2.9", false, func() (Pedido, error) {
				if dentro.Add(1) > 1 {
					juntos.Add(1)
				}
				defer dentro.Add(-1)
				time.Sleep(20 * time.Millisecond)
				return Pedido{Plan: unPlan(), Cambios: unCambio}, nil
			})
			if f := fallo.De(err); f != nil && f.Codigo == "ocupado" {
				ocupados.Add(1)
			}
		})
	}
	wg.Wait()
	if juntos.Load() != 0 || ocupados.Load() != 7 {
		t.Error(juntos.Load(), ocupados.Load())
	}
	x.f.mu.Lock()
	x.f.plan = &ordenes.EstadoPlan{Fase: ordenes.Hecha, Fin: &ahora, Detalle: "quedó como el simulacro", Textos: textos.Textos{"detalle": textos.T("planestado.hecha")}}
	x.f.mu.Unlock()
	x.a.Esperar()
}

// El ejecutor no conoce el plan: lo que se le mandó no se sabe si quedó, y se puede regresar; lo demás, no.
func TestPlanQueElEjecutorNoConoce(t *testing.T) {
	x := nuevo(t)
	p := unPlan()
	ya := "ya"
	p.Renglones = append(p.Renglones, RenglonPlan{Paso: plantillas.Paso{ID: "vlan", Accion: "vlan", Valor: &ya, Estado: plantillas.YaEsta}, Resultado: ordenes.Quedo},
		RenglonPlan{Paso: plantillas.Paso{ID: "modo", AMano: true, Estado: plantillas.Cambia}, Resultado: ordenes.Pendiente}, RenglonPlan{Paso: plantillas.Paso{ID: Prender, Accion: "prender", Estado: plantillas.Cambia}, Resultado: ordenes.Pendiente})
	if _, err := x.correr(p); err != nil {
		t.Fatal(err)
	}
	x.a.Esperar()
	r, err := x.a.Plan(ctx, p.ID)
	if err != nil || r.Fase != ordenes.Revisar || !r.Abierto() {
		t.Fatalf("%+v %v", r, err)
	}
	for i, hizo := range []bool{true, false, false, false} {
		if r.Renglones[i].Hizo != hizo || (r.Renglones[i].Resultado == ordenes.NoSeSabe) != hizo {
			t.Errorf("%+v", r.Renglones[i])
		}
	}
	if !strings.Contains(x.rastro(t), "accion: descripcion|plan: aplicar: se mandó y no se sabe si quedó") {
		t.Error(x.rastro(t))
	}
	if si, err := x.a.SinGuardar(ctx); err != nil || !si {
		t.Error("sin guardar", si, err)
	}
}

// B15 (1.16): una fila «plan …» ilegible (disco dañado, edición a mano, versión anterior) se registra y se salta; el núcleo arranca.
func TestPlanIlegibleNoDetieneElArranque(t *testing.T) {
	x := nuevo(t)
	if err := x.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES ('plan Gi0/9', '{dañado')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := x.a.Recuperar(ctx); err != nil {
		t.Fatal(err)
	}
}
