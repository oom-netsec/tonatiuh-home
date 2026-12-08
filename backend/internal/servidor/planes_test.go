package servidor

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/textos"
)

const cabeza = "version 15.2\nhostname SW\n"

// conPuertos: Gi0/5 con AP, Gi0/9 de PC apagado y Gi0/8 con algo en la VLAN 1.
func (b *banco) conPuertos(apagado bool) (config *string) {
	b.t.Helper()
	c := cabeza + "interface GigabitEthernet0/5\n description AP\ninterface GigabitEthernet0/8\n description TV\ninterface GigabitEthernet0/9\n description libre\n shutdown\n!\nend\n"
	fuente := map[string]respaldos.Fuente{"switch": func(context.Context) ([]byte, error) { return []byte(c), nil }}
	b.s.Respaldos = respaldos.Nuevos(b.t.TempDir(), b.op, b.bit, b.ahora, slog.New(slog.DiscardHandler), fuente, fuente)
	b.vivo("libre", 1, apagado, 0)
	return &c
}

func (b *banco) vivo(descripcion string, vlan int, apagado bool, hace time.Duration) {
	b.t.Helper()
	uno := 1
	est := map[bool]string{true: "apagado", false: "arriba"}[apagado]
	d := lectura.DatosSwitch{VLANs: []int{1, 10}, ARP: map[string]string{}, Puertos: []lectura.Puerto{
		{Puerto: "Gi0/11", N: 11, Estado: "arriba", VLAN: &uno, MACs: []lectura.MACPuerto{}},
		{Puerto: "Gi0/5", N: 5, Descripcion: "AP", Estado: "arriba", VLAN: &uno, PoE: &lectura.PoE{Estado: "entregando"}, Vecino: &lectura.VecinoCDP{Nombre: "NORTE"}, MACs: []lectura.MACPuerto{}},
		{Puerto: "Gi0/8", N: 8, Descripcion: "TV", Estado: "arriba", VLAN: &uno, MACs: []lectura.MACPuerto{{MAC: mac(60)}}},
		{Puerto: "Gi0/9", N: 9, Descripcion: descripcion, Estado: est, VLAN: &vlan, PoE: &lectura.PoE{Estado: "buscando"}, MACs: []lectura.MACPuerto{}},
		{Puerto: "Gi0/10", N: 10, Descripcion: "troncal", Estado: "arriba", Troncal: true, MACs: []lectura.MACPuerto{}}}}
	j, _ := json.Marshal(d)
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora().Add(-hace), CadaS: 60, Datos: j}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *banco) pasa(d time.Duration) { b.mu.Lock(); b.desfase += d; b.mu.Unlock() }

func (b *banco) respaldar() {
	b.t.Helper()
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/respaldos/switch", rol: "admin"}, nil)
}

func (b *banco) simulacro(puerto, q string) (r api.Simulacro) {
	b.t.Helper()
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/" + strings.ReplaceAll(puerto, "/", "%2F") + "/simulacro?" + q, rol: "admin"}, &r)
	return r
}

func quedaTodo(p ordenes.Plan, e *ordenes.EstadoPlan) {
	e.Fase, e.Detalle, e.Textos, e.Paso = ordenes.Hecha, "quedó como el simulacro", textos.Textos{"detalle": textos.T("planestado.hecha")}, ""
	for _, c := range p.Cambios {
		v := ordenes.Objetivo(c.Accion, c.Valor)
		e.Hechos = append(e.Hechos, ordenes.HechoPlan{Renglon: c.Renglon, Accion: c.Accion, Antes: c.Si, Quiero: v, Estado: ordenes.Quedo, Cuando: time.Now()})
		e.Escrituras = append(e.Escrituras, ordenes.EscrituraPlan{Accion: c.Accion, Antes: c.Si, Despues: v, OK: true, Cuando: time.Now()})
	}
}

func (b *banco) conPIN(metodo, ruta string, cuerpo any) pedido {
	return pedido{metodo: metodo, ruta: "/api/v1" + ruta, rol: "admin", cuerpo: cuerpo, cab: map[string]string{"X-Pin": pin}}
}

// hasta que el plan termine.
func (b *banco) plan(id string) (p api.PlanEstado) {
	b.t.Helper()
	for range 100 {
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/planes/" + id, rol: "lector"}, &p)
		if p.Fase != "en_curso" {
			return p
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.t.Fatal("no termina")
	return p
}

func resultados(p api.PlanEstado) string {
	var l []string
	for _, r := range p.Renglones {
		l = append(l, r.Id+"="+string(r.Resultado))
	}
	return strings.Join(l, " ")
}

func TestPlantillasPuerto(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	de := func(puerto string) string {
		var r api.PlantillasPuerto200JSONResponse
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/" + strings.ReplaceAll(puerto, "/", "%2F") + "/plantillas", rol: "lector"}, &r)
		var l []string
		for _, p := range r.Plantillas {
			l = append(l, string(p.Id)+":"+o(p.MotivoNo, "sí"))
		}
		return strings.Join(l, " | ")
	}
	for puerto, quiero := range map[string]string{
		"Gi0/11": "ap:En este puerto no se aplican plantillas | pc:En este puerto no se aplican plantillas",
		"Gi0/8":  "ap:Este puerto no da energía | pc:sí",
		"Gi0/9":  "ap:sí | pc:sí",
		"Gi0/10": "ap:Este puerto no da energía | pc:Es troncal: su VLAN de acceso no aplica",
	} {
		if x := de(puerto); x != quiero {
			t.Error(puerto, x)
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", rol: "pared"}); w.Code != 403 {
		t.Error("la pared", w.Code)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F77/plantillas", rol: "admin"}); w.Code != 404 {
		t.Error(w.Code)
	}
}

func TestSimulacroDePuerto(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	ruta := "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC+Oficina&vlan=10"
	if w := b.pedir(pedido{metodo: "GET", ruta: ruta, rol: "admin"}); w.Code != 409 || codigo(w) != "sin_config" {
		t.Fatal(w.Code, w.Body)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: ruta + "&leer=true", rol: "lector"}); w.Code != 403 {
		t.Fatal("un lector le pidió al switch", w.Code)
	}
	b.respaldar()
	if x := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=false"); x.Huella != nil || x.Origen != "respaldo" || x.Respaldo == nil {
		t.Fatalf("con un respaldo solo se mira: %+v", x)
	}
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true")
	if m.Huella == nil || m.Origen != "ahora" || m.Corta || m.Vecino != nil || len(m.Renglones) != 9 || m.Copiar[1] != "interface GigabitEthernet0/9" || len(m.Copiar) != 8 {
		t.Fatalf("%+v", m)
	}
	if x := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true"); *x.Huella != *m.Huella {
		t.Error("la huella cambia sola")
	}
	if x := b.simulacro("Gi0/9", "plantilla=pc&descripcion=Otra&vlan=10&leer=true"); *x.Huella == *m.Huella {
		t.Error("la huella no ve la descripción")
	}
	*c = strings.Replace(*c, " shutdown", " switchport mode access\n shutdown", 1)
	if x := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true"); x.Origen != "ahora" || x.Respaldo != nil || len(x.Copiar) != 7 || *x.Huella == *m.Huella {
		t.Fatalf("%+v", x)
	}
	// un AP vivo: «power inline static» puede cortarlo, se espera más
	if x := b.simulacro("Gi0/5", "plantilla=ap&descripcion=AP&leer=true"); !x.Corta || x.EsperaS != 300 || x.Vecino == nil || x.Vecino.Nombre != "NORTE" || !slices.Contains(x.Avisos, "Puede cortarle la energía a lo que está conectado: en este switch no se sabe") {
		t.Fatalf("%+v", x)
	}
	if x := b.simulacro("Gi0/8", "plantilla=pc&descripcion=TV&vlan=1&leer=true"); x.Corta || x.Vecino.Tipo != "mac" {
		t.Fatalf("%+v", x)
	}
	for q, quiero := range map[string]int{"Gi0%2F11/simulacro?plantilla=pc": 403, "Gi0%2F13/simulacro?plantilla=ap": 403, "Gi0%2F10/simulacro?plantilla=pc": 403, "Gi0%2F9/simulacro?plantilla=pc&vlan=77": 400, "Gi0%2F9/simulacro?plantilla=pc&descripcion=%C3%B1": 400, "Gi0%2F77/simulacro?plantilla=pc": 404} {
		if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/" + q, rol: "admin"}); w.Code != quiero {
			t.Error(q, w.Code, w.Body)
		}
	}
}

func TestPlanEntero(t *testing.T) {
	b := nuevoBanco(t)
	b.ej.acaba = quedaTodo
	c := b.conPuertos(true)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC+Oficina&vlan=10&leer=true")
	cuerpo := map[string]any{"plantilla": "pc", "descripcion": "PC Oficina", "vlan": 10, "huella": *m.Huella}
	ruta := "/red/switch/puertos/Gi0%2F9/plan"

	malo := map[string]any{"plantilla": "pc", "descripcion": "PC Oficina", "vlan": 1, "huella": *m.Huella}
	if w := b.pedir(b.conPIN("POST", ruta, malo)); w.Code != 409 || codigo(w) != "cambio" {
		t.Fatal("otra VLAN que la aprobada", w.Code, w.Body)
	}
	p := b.conPIN("POST", ruta, cuerpo)
	p.cab["X-Pin"] = "000000"
	if w := b.pedir(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	var e api.PlanEstado
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", rol: "admin"}, nil)
	if x, err := b.s.Acciones.PlanDe(ctx, "Gi0/9"); err != nil || x != nil {
		t.Fatal("un PIN malo no deja plan", x, err)
	}
	b.bien(b.conPIN("POST", ruta, cuerpo), &e)
	if e.Fase != "en_curso" || len(b.ej.plan.Cambios) != 3 || *b.ej.plan.Cambios[1].Valor != "10" || b.ej.plan.Cambios[1].Si != "1" || b.ej.plan.Cambios[2].Si != "prendido" {
		t.Fatalf("%+v %+v", e, b.ej.plan)
	}
	q := b.plan(e.Id.String())
	if q.Fase != "hecha" || resultados(q) != "descripcion=quedo modo=pendiente vlan=quedo negociar=pendiente poe=quedo tormenta=pendiente portfast=pendiente bpduguard=pendiente prender=pendiente" || q.Detalle != "listo; falta comprobar lo pegado y prender" || !slices.Equal(q.Puede, []api.PlanEstadoPuede{"comprobar", "deshacer", "darPorBueno"}) {
		t.Fatalf("%+v %s", q, resultados(q))
	}
	if w := b.pedir(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{})); w.Code != 409 {
		t.Fatal("prendió sin comprobar", w.Code)
	}
	// pega todo menos uno
	pegado := " description PC Oficina\n switchport mode access\n switchport access vlan 10\n switchport nonegotiate\n power inline never\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n"
	antes := *c
	*c = strings.Replace(antes, " description libre\n", pegado, 1)
	comprobar := pedido{metodo: "POST", ruta: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", rol: "admin"}
	b.bien(comprobar, &q)
	if resultados(q) != "descripcion=quedo modo=quedo vlan=quedo negociar=quedo poe=quedo tormenta=quedo portfast=quedo bpduguard=falta prender=pendiente" || !slices.Equal(q.Copiar, []string{"configure terminal", "interface GigabitEthernet0/9", "spanning-tree bpduguard enable", "end"}) || slices.Contains(q.Puede, "prender") {
		t.Fatalf("%+v %s", q, resultados(q))
	}
	*c = strings.Replace(antes, " description libre\n", pegado+" spanning-tree bpduguard enable\n", 1) // enseguida: no sirve lo leído hace un momento
	b.bien(comprobar, &q)
	if !slices.Contains(q.Puede, "prender") || len(q.Copiar) != 0 {
		t.Fatalf("%+v %s", q, resultados(q))
	}
	b.bien(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{}), nil)
	if q = b.plan(e.Id.String()); q.Detalle != "quedó como el simulacro" || !strings.HasSuffix(resultados(q), "prender=quedo") || b.ej.plan.Cambios[0].Accion != "prender" || b.ej.plan.Vecino != nil {
		t.Fatalf("%+v %s", q, resultados(q))
	}
	if si, err := b.s.Acciones.SinGuardar(ctx); err != nil || !si {
		t.Error("lo escrito cuenta como sin guardar", err)
	}
	// deshacer: de lo último a lo primero
	b.vivo("PC Oficina", 10, false, 0)
	b.bien(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true}), nil)
	q = b.plan(e.Id.String())
	if !q.Inicio.After(e.Inicio) {
		t.Error("el inicio es el de la primera corrida", e.Inicio, q.Inicio)
	}
	var l []string
	for _, x := range b.ej.plan.Cambios {
		l = append(l, x.Accion+" "+o(x.Valor, "-")+" si "+x.Si)
	}
	if q.Fase != "deshecha" || strings.Join(l, ", ") != "apagar - si prendido, poe_prender - si apagado, vlan 1 si 10, descripcion libre si PC Oficina" || len(q.Puede) != 1 {
		t.Fatalf("%+v %v", q, l)
	}
	// todo quedó en la bitácora
	var bit struct{ Datos []api.Asiento }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}, &bit)
	cuenta := map[string]int{}
	for _, a := range bit.Datos {
		cuenta[fmt.Sprint(a.Que, a.Ok)]++
	}
	if cuenta["plan: aplicartrue"] != 2 || cuenta["plan: aplicarfalse"] != 1 || cuenta["accion: vlantrue"] != 2 || cuenta["plan: prendertrue"] != 2 || cuenta["plan: deshacertrue"] != 2 {
		t.Error(cuenta)
	}
}

func TestPlanQueSeDeshizo(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(false)
	b.respaldar()
	b.ej.acaba = func(p ordenes.Plan, e *ordenes.EstadoPlan) {
		quedaTodo(p, e)
		e.Fase, e.Detalle, e.Textos, e.Crudo = ordenes.Deshecha, "PC no volvió en 120 s: se regresó todo", textos.Textos{"detalle": textos.T("planestado.deshecha.vecino", "vecino", "PC", "n", 120)}, "crudo 192.0.2.1"
		for i := range e.Hechos {
			e.Hechos[i].Estado = ordenes.Regresado
		}
	}
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	cuerpo := map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella}
	if w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", cuerpo)); w.Code != 428 {
		t.Fatal("corta y no pidió «Entiendo»", w.Code)
	}
	cuerpo["confirmado"] = true
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", cuerpo), &e)
	q := b.plan(e.Id.String())
	if q.Fase != "deshecha" || !strings.HasPrefix(resultados(q), "descripcion=se_deshizo") || slices.Contains(q.Puede, "deshacer") {
		t.Fatalf("%+v", q)
	}
	w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/planes/" + e.Id.String(), rol: "lector"})
	if strings.Contains(w.Body.String(), "crudo") {
		t.Error("salió lo crudo")
	}
	// Audit 0.3 N2: the bitácora gives the wall and the reader only the clean part; what the device said is for the admin.
	b.s.Acciones.Esperar()
	if s := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}).Body.String(); !strings.Contains(s, "crudo 192.0.2.1") {
		t.Errorf("the admin sees it all: %.500s", s)
	}
	for _, rol := range []string{"lector", "pared"} {
		if s := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: rol}).Body.String(); strings.Contains(s, "crudo 192.0.2.1") || !strings.Contains(s, "PC no volvió en 120 s") {
			t.Errorf("%s: %.800s", rol, s)
		}
	}
}

// Si no se pudo regresar: se dice por renglón lo que se sabe, con motivos honestos, y se puede insistir.
func TestPlanSinRegresarSeReintenta(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.respaldar()
	b.ej.acaba = func(p ordenes.Plan, e *ordenes.EstadoPlan) {
		quedaTodo(p, e)
		if p.Parte == ordenes.ParteRegresar {
			e.Fase = ordenes.Deshecha
			for i := range e.Hechos {
				e.Hechos[i].Estado = ordenes.Regresado
			}
			return
		}
		e.Fase, e.Detalle, e.Textos = ordenes.Fallo, "«VLAN» no se pudo regresar: mira el puerto", textos.Textos{"detalle": textos.T("planestado.fallo", "accion", "vlan")}
		e.Hechos[0].Estado, e.Hechos[1].Estado, e.Hechos[2].Estado = ordenes.Regresado, ordenes.NoSeSabe, ordenes.NoQuedo
	}
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella}), &e)
	q := b.plan(e.Id.String())
	if q.Fase != "fallo" || !strings.Contains(resultados(q), "descripcion=se_deshizo") || !strings.Contains(resultados(q), "vlan=no_se_sabe") || !strings.Contains(resultados(q), "poe=no_quedo") || !slices.Contains(q.Puede, "regresar") {
		t.Fatalf("%+v %s", q, resultados(q))
	}
	for _, n := range q.NoPuede {
		if n.Que == "prender" && n.Motivo != "Primero hay que regresarlo o darlo por bueno" {
			t.Error(n)
		}
	}
	ruta := "/red/planes/" + e.Id.String() + "/regresar"
	if w := b.pedir(b.conPIN("POST", ruta, map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
	b.bien(b.conPIN("POST", ruta, map[string]any{"confirmado": true}), nil)
	q = b.plan(e.Id.String())
	if l := b.ej.plan.Cambios; b.ej.plan.Parte != ordenes.ParteRegresar || len(l) != 1 || l[0].Accion != "vlan" || l[0].Si != "1" || *l[0].Valor != "10" {
		t.Fatalf("%+v", b.ej.plan)
	}
	if q.Fase != "deshecha" || !strings.Contains(resultados(q), "vlan=se_deshizo") || slices.Contains(q.Puede, "deshacer") {
		t.Fatalf("%+v %s", q, resultados(q))
	}
}

// Mientras corre: la portada lo trae, y a la pared sin lo que se escribe.
func TestPlanEnLaPortada(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=SECRETA&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "SECRETA", "huella": *m.Huella}), &e)
	ver := func(rol string) (api.Resumen, string) {
		w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/casa", rol: rol})
		var r api.Resumen
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, _ := ver("lector"); r.Plan == nil || len(r.Plan.Renglones) != 9 || r.Accion != nil {
		t.Fatalf("%+v", r.Plan)
	}
	if r, c := ver("pared"); r.Plan == nil || len(r.Plan.Renglones) != 0 || strings.Contains(c, "SECRETA") {
		t.Fatalf("%+v", r.Plan)
	}
	if w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "SECRETA", "huella": *m.Huella})); w.Code != 409 || codigo(w) != "ocupado" {
		t.Error(w.Code, w.Body)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", rol: "admin"}); w.Code != 409 {
		t.Error(w.Code)
	}
	b.ej.mu.Lock()
	b.ej.acaba = quedaTodo
	b.ej.mu.Unlock()
	b.plan(e.Id.String())
	b.s.Acciones.Esperar()
	if r, _ := ver("lector"); r.Plan != nil {
		t.Error("sigue en la portada")
	}
}

// Todo para pegar: no hay qué mandar, pero el PIN se pide y el plan se puede comprobar.
func TestPlanSoloParaPegar(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(false)
	b.respaldar()
	m := b.simulacro("Gi0/5", "plantilla=ap&descripcion=AP&leer=true")
	p := b.conPIN("POST", "/red/switch/puertos/Gi0%2F5/plan", map[string]any{"plantilla": "ap", "descripcion": "AP", "huella": *m.Huella, "confirmado": true})
	p.cab["X-Pin"] = "000000"
	if w := b.pedir(p); w.Code != 401 {
		t.Fatal(w.Code)
	}
	p.cab["X-Pin"] = pin
	var e api.PlanEstado
	b.bien(p, &e)
	if e.Fase != "hecha" || b.ej.plan.ID != "" || !slices.Equal(e.Puede, []api.PlanEstadoPuede{"comprobar", "darPorBueno"}) || e.Detalle != "listo; falta comprobar lo pegado" {
		t.Fatalf("%+v", e)
	}
}

// Leído en vivo y sin respaldo: se aplica ese simulacro mientras se recuerda.
func TestPlanDeLoLeidoEnVivo(t *testing.T) {
	b := nuevoBanco(t)
	b.ej.acaba = quedaTodo
	b.conPuertos(true)
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&leer=true")
	cuerpo := map[string]any{"plantilla": "pc", "descripcion": "PC", "huella": *m.Huella}
	b.pasa(duraHuella + time.Minute)
	b.vivo("libre", 1, true, 0)
	if w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", cuerpo)); w.Code != 409 {
		t.Fatal("un simulacro viejo", w.Code)
	}
	b.vivo("libre", 1, true, 0)
	m = b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&leer=true")
	cuerpo["huella"] = *m.Huella
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", cuerpo), &e)
	b.plan(e.Id.String())
	b.vivo("otra", 1, true, 0)
	b.pasa(asienta + time.Minute)
	b.vivo("otra", 1, true, 0)
	if w := b.pedir(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{"confirmado": true})); w.Code != 409 || !strings.Contains(w.Body.String(), "ya cambió") {
		t.Fatal("el puerto ya cambió", w.Code, w.Body)
	}
}
