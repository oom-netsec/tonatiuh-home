package servidor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/ordenes"
)

// Contrato 1.12 en revisión: una clave que no es la del principal no existe y nunca cae en él (sobre todo al escribir).
func TestOtroSwitchTodaviaNoExiste(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	antes := len(b.ej.pidio)
	b.ej.mu.Unlock()
	for _, p := range []pedido{
		{metodo: "GET", ruta: "/api/v1/red/switch?switch=sotano", rol: "lector"},
		{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9?switch=sotano", rol: "lector"},
		{metodo: "GET", ruta: "/api/v1/acciones?switch=sotano", rol: "admin"},
		{metodo: "POST", ruta: "/api/v1/acciones", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
	} {
		w := b.pedir(p)
		if w.Code != 404 || codigo(w) != "no_existe" || !strings.Contains(w.Body.String(), "error.switch.no_existe") {
			t.Errorf("%s %s: %d %s", p.metodo, p.ruta, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	for _, x := range b.ej.pidio[antes:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("llegó al ejecutor:", x)
		}
	}
	b.ej.mu.Unlock()
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/red/switch?switch=switch", rol: "lector"}); w.Code != 200 {
		t.Error(w.Code, w.Body)
	}
}

// Contrato 1.12, tanda A: otro switch se lee y se enseña como el principal; no se le escribe (sin escritura configurada).
func TestOtroSwitchSeLeeYNoSeLeEscribe(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.lote("sw-sotano", lectura.DatosSwitch{Host: "192.0.2.250", VLANs: []int{1, 20}, Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", Mbps: 1000, Descripcion: "bodega"}}}, 0)
	var l []struct {
		Clave, Nombre, Fuente string
		Principal, Escribe    bool
		Equipo                *string
		Puertos               *int
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switches", rol: "pared"}, &l)
	if len(l) != 2 || l[0].Clave != "switch" || !l[0].Principal || l[0].Fuente != "switch" || !l[0].Escribe ||
		l[1].Clave != "sotano" || l[1].Principal || l[1].Fuente != "sw-sotano" || l[1].Escribe || l[1].Equipo != nil || l[1].Nombre != "sotano" || l[1].Puertos == nil || *l[1].Puertos != 1 {
		t.Fatalf("%+v", l)
	}
	var sw struct {
		Puertos []struct{ Puerto, Descripcion string }
		Vlans   []int
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch?switch=sotano", rol: "lector"}, &sw)
	if len(sw.Puertos) != 1 || sw.Puertos[0].Puerto != "Gi0/9" || sw.Puertos[0].Descripcion != "bodega" || !slices.Equal(sw.Vlans, []int{1, 20}) {
		t.Fatalf("%+v", sw)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9?switch=sotano", rol: "lector"}, nil)
	var disp []struct {
		Puerto   *string
		Acciones []string
		MotivoNo *string
		Textos   map[string]struct{ Clave string }
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/acciones?switch=sotano", rol: "admin"}, &disp)
	if len(disp) != 1 || *disp[0].Puerto != "Gi0/9" || len(disp[0].Acciones) != 0 || disp[0].MotivoNo == nil || disp[0].Textos["motivoNo"].Clave != "accion.motivo_no.sin_escritura" {
		t.Fatalf("%+v", disp)
	}
	var pl struct {
		Plantillas []struct {
			MotivoNo *string
			Textos   map[string]struct{ Clave string }
		}
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plantillas?switch=sotano", rol: "admin"}, &pl)
	for _, x := range pl.Plantillas {
		if x.MotivoNo == nil || x.Textos["motivoNo"].Clave != "accion.motivo_no.sin_escritura" {
			t.Errorf("%+v", x)
		}
	}
	b.ej.mu.Lock()
	antes := len(b.ej.pidio)
	b.ej.mu.Unlock()
	for _, p := range []pedido{
		{metodo: "POST", ruta: "/api/v1/acciones", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": "123456"}},
		{metodo: "POST", ruta: "/api/v1/programadas", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano", "cuando": map[string]any{"tipo": "una", "fecha": "2030-01-01", "hora": "03:00"}}, cab: map[string]string{"X-Pin": "123456"}},
		{metodo: "POST", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plan?switch=sotano", rol: "admin", cuerpo: map[string]any{"plantilla": "pc", "huella": "x"}, cab: map[string]string{"X-Pin": "123456"}},
		{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?switch=sotano&plantilla=pc", rol: "admin"},
	} {
		if w := b.pedir(p); w.Code != 409 || codigo(w) != "sin_escritura" || !strings.Contains(w.Body.String(), "error.switch.sin_escritura") {
			t.Errorf("%s %s: %d %s", p.metodo, p.ruta, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	if len(b.ej.pidio) != antes {
		t.Error("llegó al ejecutor:", b.ej.pidio[antes:])
	}
	b.ej.mu.Unlock()
}

// Con un solo switch, la lista es solo el principal.
func TestConUnSoloSwitchLaListaEsElPrincipal(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var l []struct{ Clave string }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switches", rol: "lector"}, &l)
	if len(l) != 1 || l[0].Clave != "switch" {
		t.Fatal(l)
	}
}

// Dónde está una MAC y los eventos de puerto de otro switch: con su nombre y su clave; el puerto, tal cual.
func TestOtroSwitchEnDondeYEnEventos(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	nueva := "00:00:5e:00:53:7e"
	b.lote("sw-sotano", lectura.DatosSwitch{Host: "192.0.2.250", Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: nueva}}}}}, time.Minute)
	b.lote("sw-sotano", lectura.DatosSwitch{Host: "192.0.2.250", Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "abajo", MACs: []lectura.MACPuerto{{MAC: nueva}}}}}, 0)
	var pa []struct{ Mac, Donde string }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/por-aprobar", rol: "admin"}, &pa)
	i := slices.IndexFunc(pa, func(x struct{ Mac, Donde string }) bool { return x.Mac == nueva })
	if i < 0 || pa[i].Donde != "sotano Gi0/9" {
		t.Fatalf("%+v", pa)
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Datos []struct {
			Tipo, Objeto string
			Switch       *string
			A            *string
		}
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/eventos", rol: "lector"}, &ev)
	var puerto, mac bool
	for _, e := range ev.Datos {
		if e.Tipo == "puerto" && e.Objeto == "Gi0/9" && e.Switch != nil && *e.Switch == "sotano" {
			puerto = true
		}
		if e.Tipo == "mac_nueva" && e.Objeto == nueva && e.A != nil && *e.A == "sotano Gi0/9" {
			mac = true
		}
	}
	if !puerto || !mac {
		t.Errorf("%+v", ev.Datos)
	}
}

// Otro switch al que el ejecutor escribe (1.12, tanda B): sus acciones, sus protegidos (con el enlace) y la acción va a él.
func TestOtroSwitchConEscritura(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.otros = []string{"sotano"}
	b.ej.mu.Unlock()
	b.lote("sw-sotano", lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba"}, {Puerto: "Gi0/24", Estado: "arriba"}}}, 0)
	b.s.Acciones.Refrescar()
	var l []struct {
		Clave   string
		Escribe bool
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switches", rol: "admin"}, &l)
	if len(l) != 2 || !l[1].Escribe {
		t.Fatalf("%+v", l)
	}
	var disp []struct {
		Puerto   *string
		Acciones []string
		MotivoNo *string
		Textos   map[string]struct {
			Clave string
			Datos map[string]string
		}
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/acciones?switch=sotano", rol: "admin"}, &disp)
	if len(disp) != 3 || disp[1].Puerto == nil || *disp[1].Puerto != "Gi0/9" || !slices.Equal(disp[1].Acciones, []string{"apagar"}) || disp[1].MotivoNo != nil ||
		disp[2].Textos["aviso"].Clave != "accion.protegido.enlace_switch" || disp[2].Textos["aviso"].Datos["nombre"] != "principal.casa" {
		t.Fatalf("%+v", disp)
	}
	var sw struct {
		Puertos []struct {
			Puerto    string
			Protegido *struct{ Aviso string }
		}
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/switch?switch=sotano", rol: "lector"}, &sw)
	if sw.Puertos[1].Puerto != "Gi0/24" || sw.Puertos[1].Protegido == nil || sw.Puertos[1].Protegido.Aviso != "Enlace con principal.casa" {
		t.Fatalf("%+v", sw)
	}
	var e struct{ Id, Switch, Puerto string }
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/acciones", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	} else if json.Unmarshal(w.Body.Bytes(), &e); e.Switch != "sotano" || e.Puerto != "Gi0/9" {
		t.Fatal(w.Body)
	}
	var x struct{ Switch, Puerto string }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/acciones/" + e.Id, rol: "admin"}, &x)
	if x.Switch != "sotano" || x.Puerto != "Gi0/9" {
		t.Errorf("%+v", x)
	}
}

// Planes y simulacros todavía solo en el principal: en otro switch con escritura se niegan y nada va al ejecutor.
func TestOtroSwitchSoloAcciones(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.otros = []string{"sotano"}
	b.ej.mu.Unlock()
	b.lote("sw-sotano", lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba"}}}, 0)
	b.s.Acciones.Refrescar()
	b.ej.mu.Lock()
	antes := len(b.ej.pidio)
	b.ej.mu.Unlock()
	for _, p := range []pedido{
		{metodo: "POST", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/plan?switch=sotano", rol: "admin", cuerpo: map[string]any{"plantilla": "pc", "huella": "x"}, cab: map[string]string{"X-Pin": pin}},
		{metodo: "GET", ruta: "/api/v1/red/switch/puertos/Gi0%2F9/simulacro?switch=sotano&plantilla=pc", rol: "admin"},
	} {
		if w := b.pedir(p); w.Code != 409 || codigo(w) != "solo_acciones" {
			t.Errorf("%s %s: %d %s", p.metodo, p.ruta, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	for _, x := range b.ej.pidio[antes:] {
		if strings.HasPrefix(x, "POST") {
			t.Error("llegó al ejecutor:", x)
		}
	}
	b.ej.mu.Unlock()
}

// Un cambio programado en otro switch con escritura: el permiso lleva su clave, y la programada también.
func TestOtroSwitchProgramada(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.otros = []string{"sotano"}
	b.ej.mu.Unlock()
	b.lote("sw-sotano", lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba"}}}, 0)
	b.s.Acciones.Refrescar()
	cuando := map[string]any{"tipo": "una", "fecha": b.ahora().Add(48 * time.Hour).In(b.s.c.Zona).Format("2006-01-02"), "hora": "03:00"}
	w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/programadas", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9", "switch": "sotano", "cuando": cuando}, cab: map[string]string{"X-Pin": pin}})
	var x struct{ Switch, Puerto string }
	if json.Unmarshal(w.Body.Bytes(), &x); w.Code != 201 || x.Switch != "sotano" || x.Puerto != "Gi0/9" {
		t.Fatal(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	ok := slices.ContainsFunc(b.ej.permisos, func(p ordenes.Permiso) bool { return p.Switch == "sotano" && p.Puerto == "Gi0/9" })
	b.ej.mu.Unlock()
	if !ok {
		t.Error("el permiso no llevó su switch")
	}
	var l struct {
		Datos []struct{ Switch, Puerto string }
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/programadas", rol: "admin"}, &l)
	if len(l.Datos) != 1 || l.Datos[0].Switch != "sotano" {
		t.Errorf("%+v", l)
	}
}

// B19 (1.16): el simulacro de una programada mira las acciones del switch que se pidió, no las del principal.
func TestSimularProgramadaEnOtroSwitch(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.otros = []string{"sotano"}
	b.ej.mu.Unlock()
	b.lote("sw-sotano", lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba"}, {Puerto: "Gi0/24", Estado: "arriba"}}}, 0)
	b.s.Acciones.Refrescar()
	var r struct {
		Aviso, MotivoNo *string
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/programadas/simular?switch=sotano&puerto=Gi0/24&hora=04:00&accion=apagar&tipo=semanal&dias=lunes", rol: "admin"}, &r)
	if r.Aviso == nil || *r.Aviso != "Enlace con principal.casa" || r.MotivoNo == nil {
		t.Fatalf("%+v", r)
	}
}
