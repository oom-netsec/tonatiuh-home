package servidor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/textos"
)

func (b *banco) aplicar(vlan int) (api.PlanEstado, int, string) {
	b.t.Helper()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": vlan, "huella": *m.Huella, "confirmado": true}))
	var e api.PlanEstado
	if w.Code == 202 {
		pasarJSON(b.t, w.Body.Bytes(), &e)
	}
	return e, w.Code, codigo(w)
}

// D3. Con un plan sin cerrar no se pone otro, hasta deshacerlo, regresarlo o darlo por bueno.
func TestSinCerrarNoSePoneOtro(t *testing.T) {
	for _, como := range []string{ordenes.Hecha, ordenes.Fallo, ordenes.Revisar} {
		b := nuevoBanco(t)
		b.conPuertos(true)
		b.respaldar()
		b.ej.acaba = func(p ordenes.Plan, e *ordenes.EstadoPlan) {
			quedaTodo(p, e)
			if como != ordenes.Hecha {
				e.Fase, e.Detalle, e.Textos = como, "se cortó a la mitad: revisa el puerto", textos.Textos{"detalle": textos.T("planestado.revisar.cortado")}
				e.Hechos[1].Estado = ordenes.NoSeSabe
			}
		}
		e, k, _ := b.aplicar(10)
		if k != 202 {
			t.Fatal(k)
		}
		q := b.plan(e.Id.String())
		if string(q.Fase) != como {
			t.Fatalf("%+v", q)
		}
		if _, k, c := b.aplicar(10); k != 409 || c != "sin_cerrar" {
			t.Error(como, k, c)
		}
		ruta := "/red/planes/" + e.Id.String() + "/dar-por-bueno"
		malo := b.conPIN("POST", ruta, nil)
		malo.cab["X-Pin"] = "000000"
		if w := b.pedir(malo); w.Code != 401 {
			t.Error(w.Code)
		}
		if _, k, _ := b.aplicar(10); k != 409 {
			t.Error("un PIN malo lo cerró")
		}
		if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1" + ruta, rol: "lector", cab: map[string]string{"X-Pin": pin}}); w.Code != 403 {
			t.Error(w.Code)
		}
		n := len(b.ej.plan.Cambios)
		b.bien(b.conPIN("POST", ruta, nil), &q)
		if q.Cerrado == nil || len(q.Puede) != 0 || len(b.ej.plan.Cambios) != n {
			t.Errorf("%+v", q)
		}
		for _, x := range []string{"deshacer", "regresar", "prender", "dar-por-bueno"} {
			p := b.conPIN("POST", "/red/planes/"+e.Id.String()+"/"+x, map[string]any{"confirmado": true, "deTodosModos": true})
			if x == "dar-por-bueno" {
				p.cuerpo = nil
			} else if x != "prender" {
				p.cuerpo = map[string]any{"confirmado": true}
			}
			if w := b.pedir(p); w.Code != 409 {
				t.Error(x, w.Code, w.Body)
			}
		}
		var bit struct{ Datos []api.Asiento }
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}, &bit)
		if !slices.ContainsFunc(bit.Datos, func(a api.Asiento) bool { return a.Que == "plan: dar por bueno" && a.Ok }) {
			t.Error("sin rastro")
		}
		if _, k, _ := b.aplicar(10); k != 202 {
			t.Error("cerrado y no deja", k)
		}
	}
}

// M1. Al deshacer se espera a lo que hay ahora, no a lo que había; y lo que cambia decide cuánto.
func TestDeshacerRecalculaLaEspera(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.respaldar()
	b.ej.acaba = quedaTodo
	e, _, _ := b.aplicar(10)
	if b.ej.plan.Vecino != nil || b.ej.plan.VecinoS != 0 {
		t.Fatalf("%+v", b.ej.plan)
	}
	b.plan(e.Id.String())
	b.puertoNueve(conAP)
	b.bien(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true}), nil)
	if v := b.ej.plan.Vecino; v == nil || v.Nombre != "NORTE" || b.ej.plan.VecinoS != 300 {
		t.Fatalf("%+v", b.ej.plan)
	}
}

// D7. Un renglón que no se conoce se nombra, tapado.
func TestRenglonDesconocidoTapado(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n ip ospf message-digest-key 1 md5 muysecreta\n", 1)
	b.respaldar()
	w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=ap&descripcion=x", rol: "admin"})
	if w.Code != 403 || codigo(w) != "no_reconozco" || strings.Contains(w.Body.String(), "muysecreta") {
		t.Error(w.Code, w.Body)
	}
	w = b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", rol: "lector"})
	if strings.Contains(w.Body.String(), "muysecreta") || !strings.Contains(w.Body.String(), "no reconozco") {
		t.Error(w.Body)
	}
}

// M1. Aplicar pide el simulacro leído en vivo, y de hace poco.
func TestAplicarPideLoVivo(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	aplica := func(huella string) (int, string) {
		w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": huella, "confirmado": true}))
		return w.Code, codigo(w)
	}
	if k, c := aplica(strings.Repeat("a", 64)); k != 409 || c != "sin_config" {
		t.Error("una huella que no salió de leer", k, c)
	}
	b.pasa(duraHuella + time.Minute)
	b.vivo("libre", 1, true, 0)
	if k, c := aplica(*m.Huella); k != 409 || c != "sin_config" {
		t.Error("leído hace mucho", k, c)
	}
	m = b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	b.s.simulacros.m = nil // el núcleo se reinició
	if k, c := aplica(*m.Huella); k != 409 || c != "sin_config" {
		t.Error(k, c)
	}
	if b.ej.plan.ID != "" {
		t.Error("llegó al ejecutor")
	}
	m = b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	if k, _ := aplica(*m.Huella); k != 202 {
		t.Error(k)
	}
}

// En «revisar» no se deshace: se regresa, y solo lo que se hizo o no se sabe; lo que nunca se intentó, no.
func TestEnRevisarSeRegresaLoHecho(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.ej.acaba = func(p ordenes.Plan, e *ordenes.EstadoPlan) {
		quedaTodo(p, e)
		if p.Parte == ordenes.ParteRegresar {
			e.Fase = ordenes.Deshecha
			return
		}
		e.Fase, e.Detalle, e.Textos = ordenes.Revisar, "se cortó a la mitad: revisa el puerto", textos.Textos{"detalle": textos.T("planestado.revisar.cortado")}
		e.Hechos[1].Estado, e.Hechos[2].Estado, e.Escrituras = ordenes.NoSeSabe, ordenes.Pendiente, e.Escrituras[:1]
	}
	e, _, _ := b.aplicar(10)
	q := b.plan(e.Id.String())
	if !strings.Contains(resultados(q), "descripcion=quedo") || !strings.Contains(resultados(q), "vlan=no_se_sabe") || !strings.Contains(resultados(q), "poe=pendiente") {
		t.Fatal(resultados(q))
	}
	if w := b.pedir(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true})); w.Code != 409 || slices.Contains(q.Puede, "deshacer") || !slices.Contains(q.Puede, "regresar") {
		t.Error(w.Code, q.Puede)
	}
	// B2. Lo que no se sabe cuenta como posible cambio, y queda en la bitácora
	if si, err := b.s.Acciones.SinGuardar(ctx); err != nil || !si {
		t.Error("sin guardar", si, err)
	}
	var bit struct{ Datos []api.Asiento }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}, &bit)
	if !slices.ContainsFunc(bit.Datos, func(a api.Asiento) bool {
		return a.Que == "accion: vlan" && !a.Ok && strings.Contains(a.Detalle, "no se sabe")
	}) || slices.ContainsFunc(bit.Datos, func(a api.Asiento) bool { return a.Que == "accion: poe_apagar" }) {
		t.Error("bitácora")
	}
	b.bien(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/regresar", map[string]any{"confirmado": true}), nil)
	var l []string
	for _, c := range b.ej.plan.Cambios {
		l = append(l, c.Accion)
	}
	if strings.Join(l, " ") != "descripcion vlan" {
		t.Error(l)
	}
	b.plan(e.Id.String())
}
