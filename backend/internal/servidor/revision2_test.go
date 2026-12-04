package servidor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
)

// puertoNueve cambia solo Gi0/9 en la foto.
func (b *banco) puertoNueve(cambia func(*lectura.Puerto)) {
	b.t.Helper()
	d := *b.v.Foto().Switch
	d.Puertos = append([]lectura.Puerto{}, d.Puertos...)
	for i := range d.Puertos {
		if d.Puertos[i].Puerto == "Gi0/9" {
			cambia(&d.Puertos[i])
		}
	}
	j, _ := json.Marshal(d)
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora(), CadaS: 60, Datos: j}); err != nil {
		b.t.Fatal(err)
	}
}

func conAP(p *lectura.Puerto) { p.Estado, p.Vecino = "arriba", &lectura.VecinoCDP{Nombre: "NORTE"} }

func pasarJSON(t *testing.T, j []byte, x any) {
	t.Helper()
	if err := json.Unmarshal(j, x); err != nil {
		t.Fatal(err)
	}
}

// 1. Lo que hay detrás cambió después del simulacro leído en vivo: no se aplica el de antes.
func TestAparecioAlgoTrasElSimulacro(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(false)
	b.puertoNueve(func(p *lectura.Puerto) { p.Estado = "abajo" })
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	b.puertoNueve(conAP)
	for _, si := range []bool{false, true} {
		w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella, "confirmado": si}))
		if w.Code != 409 || codigo(w) != "cambio" {
			t.Errorf("confirmado %v: %d %s", si, w.Code, w.Body)
		}
	}
	if b.ej.plan.ID != "" {
		t.Error("llegó al ejecutor")
	}
}

// 2. Lo que se pega y venía en un respaldo viejo no cuenta como comprobado; y comprobar caduca.
func TestPrenderExigeComprobarDeVerdad(t *testing.T) {
	b := nuevoBanco(t)
	b.ej.acaba = quedaTodo
	c := b.conPuertos(true)
	pegado := " description libre\n switchport mode access\n switchport nonegotiate\n storm-control broadcast level 5.00\n spanning-tree portfast edge\n spanning-tree bpduguard enable\n"
	*c = strings.Replace(*c, " description libre\n", pegado, 1)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella}), &e)
	q := b.plan(e.Id.String())
	if !strings.Contains(resultados(q), "modo=pendiente") {
		t.Error("un respaldo no comprueba:", resultados(q))
	}
	prender := b.conPIN("POST", "/red/planes/"+e.Id.String()+"/prender", map[string]any{})
	if w := b.pedir(prender); w.Code != 409 || codigo(w) != "falta_comprobar" {
		t.Error("prendió sin comprobar", w.Code)
	}
	*c = strings.Replace(*c, " description libre\n", " description PC\n switchport access vlan 10\n power inline never\n", 1)
	comprobar := pedido{metodo: "POST", ruta: "/api/v1/red/planes/" + e.Id.String() + "/comprobar", rol: "admin"}
	b.bien(comprobar, &q)
	if !strings.Contains(strings.Join(puedes(q), " "), "prender") {
		t.Fatal(resultados(q))
	}
	b.pasa(11 * time.Minute)
	if w := b.pedir(prender); w.Code != 409 || codigo(w) != "falta_comprobar" {
		t.Error("lo comprobado hace rato no sirve", w.Code)
	}
	b.bien(comprobar, nil)
	b.bien(prender, nil)
	b.plan(e.Id.String())
}

func puedes(q api.PlanEstado) (l []string) {
	for _, x := range q.Puede {
		l = append(l, string(x))
	}
	return l
}

// 3. Uno «todo para pegar» no pisa al que corre.
func TestPlanParaPegarNoPisaAlQueCorre(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(false)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella, "confirmado": true}), &e)
	m = b.simulacro("Gi0/9", "plantilla=ap&descripcion=libre&leer=true")
	if w := b.pedir(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "ap", "descripcion": "libre", "huella": *m.Huella, "confirmado": true})); w.Code != 409 || codigo(w) != "ocupado" {
		t.Error(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	b.ej.acaba = quedaTodo
	b.ej.mu.Unlock()
	if q := b.plan(e.Id.String()); q.Plantilla != "pc" || !strings.Contains(strings.Join(puedes(q), " "), "deshacer") {
		t.Errorf("%+v", q)
	}
}

// 10. Troncal por configuración, aunque apagado no lo parezca.
func TestTroncalConfiguradoNoLlevaPlantillaDePC(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	*c = strings.Replace(*c, " description libre\n", " description libre\n switchport mode trunk\n", 1)
	b.respaldar()
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC", rol: "admin"}); w.Code != 403 || codigo(w) != "no_reconozco" || !strings.Contains(w.Body.String(), "switchport mode trunk") {
		t.Error(w.Code, w.Body)
	}
	var r api.PlantillasPuerto200JSONResponse
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas", rol: "admin"}, &r)
	if r.Plantillas[1].MotivoNo == nil {
		t.Error("se ofrece en un troncal")
	}
}

// 8. Silenciar una comunidad no calla la que se agregue después.
func TestSilencioAtadoALosRenglones(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(false)
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community una RO\n", 1)
	b.respaldar()
	ruta := "/api/v1/operacion/auditoria/switch/S1/silencio"
	b.bien(pedido{metodo: "PUT", ruta: ruta, rol: "admin", cuerpo: map[string]any{"motivo": "la usa el NAS"}}, nil)
	mudo := func() bool {
		var r api.Auditoria200JSONResponse
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/auditoria", rol: "admin"}, &r)
		for _, h := range r[0].Hallazgos {
			if h.Id == "S1" {
				return h.Silenciado != nil
			}
		}
		t.Fatal("sin S1")
		return false
	}
	if !mudo() {
		t.Fatal("no se silenció")
	}
	*c = strings.Replace(*c, "hostname SW\n", "hostname SW\nsnmp-server community otra RW\n", 1)
	b.pasa(time.Minute)
	b.respaldar()
	if mudo() {
		t.Error("una comunidad nueva nació silenciada")
	}
}

// Menor: deshacer lo que corta pide «Entiendo».
func TestDeshacerPideEntiendo(t *testing.T) {
	b := nuevoBanco(t)
	b.ej.acaba = quedaTodo
	b.conPuertos(true)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella}), &e)
	b.plan(e.Id.String())
	if w := b.pedir(b.conPIN("POST", "/red/planes/"+e.Id.String()+"/deshacer", map[string]any{})); w.Code != 428 {
		t.Error(w.Code)
	}
}

// Menor: una descripción que no se podría reponer por SNMP se pega a mano, con su inverso de verdad.
func TestLoQueNoSePodriaRegresarSePega(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	*c = strings.Replace(*c, " description libre\n", " description Cámara\n power inline static max 15400\n switchport access vlan 20\n", 1)
	b.vivo("Cámara", 20, true, 0)
	b.respaldar()
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	for _, r := range m.Renglones {
		if (r.Id == "descripcion" || r.Id == "poe" || r.Id == "vlan") && r.Hace != "a_mano" {
			t.Error(r.Id, r.Hace)
		}
	}
	for _, x := range []string{"description Cámara", "power inline static max 15400", "switchport access vlan 20"} {
		if !strings.Contains(strings.Join(m.Inverso, "|"), x) {
			t.Error(x, m.Inverso)
		}
	}
}

// Con la foto vieja no se afirma nada.
func TestFotoViejaNoSimula(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(true)
	b.respaldar()
	b.pasa(time.Hour)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?plantilla=pc&descripcion=PC", rol: "admin"}); w.Code != 503 {
		t.Error(w.Code)
	}
}

// Cursor del futuro: nunca se sale de «hasta».
func TestLineaCursorFuturo(t *testing.T) {
	b := nuevoBanco(t)
	b.conPuertos(false)
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/linea-tiempo?cursor=9223372036854775807~", rol: "lector"}); w.Code != 200 && w.Code != 400 {
		t.Error(w.Code)
	}
	r := b.linea("cursor=9000000000000000000~&hasta=2026-01-01T00:00:00Z")
	if len(r.Datos) != 0 {
		t.Error(dicen(r))
	}
}

var _ = ordenes.EnCurso
