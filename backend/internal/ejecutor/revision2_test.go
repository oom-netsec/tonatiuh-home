package ejecutor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

// tarda dice cuándo pasa algo mientras se espera.
func (b *banco) tarda(f func(total time.Duration)) {
	ini := b.reloj.ahora()
	b.a.esperar = func(_ context.Context, d time.Duration) {
		b.mu.Lock()
		b.esperas = append(b.esperas, d)
		b.mu.Unlock()
		b.reloj.pasa(d)
		f(b.reloj.ahora().Sub(ini))
	}
}

// 4. El switch calla a media corrida: insiste hasta que contesta, y regresa.
func TestInsisteEnRegresar(t *testing.T) {
	for _, calla := range []time.Duration{2 * time.Minute, time.Hour} {
		b := nuevoBanco(t)
		b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			if strings.HasPrefix(e.OID, oidPoE) && e.Valor == 2 {
				v[oidOper+"."+idx(5)] = 2
				go b.ag.Mudo(true)
			}
			return false, nil
		})
		b.tarda(func(d time.Duration) {
			if d > calla {
				b.ag.Mudo(false)
			}
		})
		o := ordenes.Plan{ID: ids.Nuevo(), Cambios: tres()}
		e, err := b.plan(o)
		if err != nil {
			t.Fatal(err)
		}
		if calla < topeVuelta {
			if e.Fase != ordenes.Deshecha {
				t.Errorf("%v: %+v", calla, e)
			}
			b.ag.Mudo(false)
			b.intacto()
			continue
		}
		if e.Fase != ordenes.Revisar || e.Hechos[0].Estado != ordenes.NoSeSabe || e.Hechos[1].Estado != ordenes.NoSeSabe {
			t.Errorf("de lo que no se leyó no se sabe: %+v", e)
		}
		// y se puede volver a intentar
		b.ag.Mudo(false)
		b.ag.Reaccionar(reaccion)
		for i := range o.Cambios {
			o.Cambios[i].Si = e.Hechos[i].Antes
		}
		r, err := b.plan(ordenes.Plan{Parte: ordenes.ParteRegresar, Cambios: o.Cambios})
		if err != nil || r.Fase != ordenes.Deshecha || r.Hechos[0].Estado != ordenes.Regresado {
			t.Errorf("%+v %v", r, err)
		}
		b.intacto()
	}
}

// 5. El final no se pudo anotar: al volver no se deshace, y se dice que hay que mirar.
func TestFinalSinAnotarNoSeDeshace(t *testing.T) {
	b := nuevoBanco(t)
	o := ordenes.Plan{ID: ids.Nuevo(), Cambios: tres()[:2]}
	b.tarda(func(time.Duration) { b.a.c.Diario = filepath.Join(b.dir, "no", "cabe") }) // ya se escribió todo y se espera: se llena el disco
	if e, err := b.plan(o); err != nil || e.Fase != ordenes.Hecha {
		t.Fatalf("%+v %v", e, err)
	}
	n := len(b.ag.Escrituras())
	b.reiniciar()
	b.a.Esperar()
	if e, err := b.estadoPlan(o.ID); err != nil || e.Fase != ordenes.Revisar || len(b.ag.Escrituras()) != n {
		t.Fatalf("%+v %v", e, err)
	}
}

// D8. Ceros y renglones enormes no impiden arrancar ni se llevan lo demás.
func TestDiarioConCeros(t *testing.T) {
	b := nuevoBanco(t)
	a := b.bien(pedido{accion: "descripcion", valor: texto("x")})
	ruta := filepath.Join(b.dir, "acciones.jsonl")
	f, _ := os.OpenFile(ruta, os.O_APPEND|os.O_WRONLY, 0o600)
	f.Write(make([]byte, 3<<20))
	f.Close()
	e := b.bien(pedido{accion: "descripcion", valor: texto("y")})
	b.reiniciar()
	for _, id := range []string{a.ID, e.ID} {
		if x, err := b.a.Estado(id); err != nil || x.Fase != ordenes.Hecha {
			t.Error(err)
		}
	}
}

// 5. Si vuelve a caber, el final sí queda anotado.
func TestFinalSeReintenta(t *testing.T) {
	b := nuevoBanco(t)
	bueno, n := b.a.c.Diario, 0
	b.tarda(func(time.Duration) {
		if n++; n == 1 {
			b.a.c.Diario = filepath.Join(b.dir, "no", "cabe")
		} else if n == 4 {
			b.a.c.Diario = bueno
		}
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()[:2]})
	if err != nil || e.Fase != ordenes.Hecha {
		t.Fatalf("%+v %v", e, err)
	}
	b.reiniciar()
	if r, _ := b.a.EstadoPlan(e.ID); r.Fase != ordenes.Hecha {
		t.Error(r.Fase)
	}
}

// 5. Un renglón partido no se lleva al siguiente.
func TestDiarioPartido(t *testing.T) {
	b := nuevoBanco(t)
	f, err := os.OpenFile(filepath.Join(b.dir, "acciones.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"plan":{"id":"x","pue`)
	f.Close()
	a := ordenes.Estado{ID: ids.Nuevo(), Accion: "descripcion", Fase: ordenes.Hecha}
	if err := b.a.recordar(&a, true); err != nil { // su único renglón
		t.Fatal(err)
	}
	e, err := b.plan(ordenes.Plan{Cambios: tres()[1:2]})
	if err != nil {
		t.Fatal(err)
	}
	b.reiniciar()
	if x, err := b.a.Estado(a.ID); err != nil || x.Fase != ordenes.Hecha {
		t.Error("se perdió la acción", err)
	}
	if x, err := b.a.EstadoPlan(e.ID); err != nil || x.Fase != ordenes.Hecha {
		t.Error("se perdió el plan", err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "acciones.jsonl"))
	for _, l := range strings.Split(string(d), "\n")[1:] {
		if l != "" && !json.Valid([]byte(l)) {
			t.Error(l)
		}
	}
}

// Menor: con el enlace caído al empezar también se espera a lo que el simulacro vio; y con enlace que no vio, no se hace.
func TestVecinoYEnlace(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Poner(oidOper+"."+idx(5), 2)
	if e, err := b.plan(ordenes.Plan{Cambios: tres(), Vecino: &ordenes.Vecino{Tipo: "cdp", Nombre: "NORTE"}, VecinoS: 120}); err != nil || e.Fase != ordenes.Deshecha {
		t.Errorf("%+v %v", e, err)
	}
	b.intacto()
	b.ag.Poner(oidOper+"."+idx(5), 1)
	n := len(b.ag.Escrituras())
	b.leer("")
	if _, err := b.a.EjecutarPlan(ctx, ordenes.Plan{ID: ids.Nuevo(), Puerto: "Gi0/5", Parte: ordenes.ParteAplicar, Cambios: tres(), PIN: pin, Origen: lan, Confirmado: true}); codigo(err) != 409 || len(b.ag.Escrituras()) != n {
		t.Error(err)
	}
}

// A2. Al regresar se escribió y no se pudo comprobar: se sigue intentando, y si ya regresó, se dice.
func TestRegresoSinComprobar(t *testing.T) {
	b := nuevoBanco(t)
	b.a.e = borraTras{b.a.e, b.ag} // en cuanto escribe el 1 de antes, el switch calla
	var callado time.Duration
	b.tarda(func(d time.Duration) {
		if v := b.ag.Valor(oidVLAN + "." + idx(5)); v == 1 && callado == 0 {
			callado = d
		} else if callado > 0 && d > callado+time.Minute {
			b.ag.Mudo(false)
		}
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()[1:2], Vecino: &ordenes.Vecino{Tipo: "cdp", Nombre: "NORTE"}, VecinoS: 20})
	if err != nil || e.Fase != ordenes.Deshecha || e.Hechos[0].Estado != ordenes.Regresado {
		t.Fatalf("%+v %v", e, err)
	}
	b.intacto()
}

// 10. Troncal por configuración: apagado no lo parece, pero su VLAN de acceso no se toca.
func TestTroncalConfigurado(t *testing.T) {
	for modo, http := range map[int]int{1: 400, 5: 400, 2: 0, 4: 0} {
		b := nuevoBanco(t)
		b.ag.Poner(oidModo+"."+idx(5), modo)
		if _, err := b.plan(ordenes.Plan{Cambios: tres()}); codigo(err) != http {
			t.Error(modo, err)
		}
	}
}

// Antes de escribir cada cosa, ya está en el diario que se va a intentar.
func TestSeAnotaAntesDeEscribir(t *testing.T) {
	b := nuevoBanco(t)
	diario, falta := filepath.Join(b.dir, "acciones.jsonl"), map[string]string{oidAlias: "descripcion", oidVLAN: "vlan", oidPoE: "poe_apagar"}
	var mal []string
	b.ag.Reaccionar(func(_ map[string]any, e agentefalso.Escritura) (bool, error) {
		d, _ := os.ReadFile(diario)
		b.mu.Lock()
		defer b.mu.Unlock()
		for oid, accion := range falta {
			if strings.HasPrefix(e.OID, oid+".") {
				delete(falta, oid)
				if !strings.Contains(string(d), `"accion":"`+accion+`"`) || !intentado(string(d), accion) {
					mal = append(mal, accion)
				}
			}
		}
		return false, nil
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()})
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil || e.Fase != ordenes.Hecha || len(falta) != 0 || len(mal) != 0 {
		t.Fatal(e.Fase, err, falta, mal)
	}
}

func intentado(diario, accion string) bool {
	l := strings.Split(strings.TrimSpace(diario), "\n")
	var r struct{ Plan ordenes.EstadoPlan }
	json.Unmarshal([]byte(l[len(l)-1]), &r)
	for _, h := range r.Plan.Hechos {
		if h.Accion == accion {
			return h.Estado == ordenes.Intentado
		}
	}
	return false
}

// Gi0/1 y Gi0/3: ninguna parte de ningún plan.
func TestNingunaParteEnLosProhibidos(t *testing.T) {
	b := nuevoBanco(t)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{}`), 0o600)
	for _, p := range []string{"Gi0/1", "Gi0/3"} {
		for parte, c := range map[string]ordenes.CambioPlan{ordenes.ParteAplicar: cambioPlan("descripcion", "x", ""), ordenes.PartePrender: cambioPlan("prender", "", "apagado"), ordenes.ParteDeshacer: cambioPlan("descripcion", "x", ""), ordenes.ParteRegresar: cambioPlan("descripcion", "x", "")} {
			b.leer("")
			_, err := b.a.EjecutarPlan(ctx, ordenes.Plan{ID: ids.Nuevo(), Puerto: p, Parte: parte, Cambios: []ordenes.CambioPlan{c}, PIN: pin, Origen: lan, Confirmado: true})
			if codigo(err) != 403 || fallo.De(err).Texto.Clave != "error.plan.puerto" {
				t.Error(p, parte, err)
			}
		}
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Error(b.ag.Escrituras())
	}
}

// B1. El índice ya es de otro puerto: no se escribe más, y el motivo es ese.
func TestIndiceCambiado(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if strings.HasPrefix(e.OID, oidVLAN) {
			v[oidNombre+"."+idx(5)] = "Gi0/6"
		}
		return false, nil
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()})
	if err != nil || e.Fase != ordenes.Revisar || !strings.Contains(e.Detalle, "cambió de índice") || len(b.en(oidPoE+".1.5")) != 0 || len(b.en(oidVLAN+"."+idx(5))) != 1 {
		t.Fatalf("%+v %v %v", e, err, b.ag.Escrituras())
	}
}
