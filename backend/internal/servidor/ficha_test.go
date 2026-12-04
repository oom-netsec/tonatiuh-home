package servidor

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/lectura"
)

const (
	serieReservada = "SERIE-RESERVADA-1"
	notaReservada  = "nota muy reservada"
)

// conFicha pone la de un equipo y devuelve su id y su MAC.
func (b *banco) conFicha() (id string) {
	b.t.Helper()
	ids := b.llenar()
	id = ids["DVR"]
	var e api.Equipo
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + id, rol: "admin"}, &e)
	b.bien(pedido{metodo: "PATCH", ruta: "/api/v1/equipos/" + id, rol: "admin", cuerpo: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "serie": serieReservada, "softwareVersion": "VERSION-ESCRITA",
		"compra": "2025-03-01", "garantia": b.ahora().In(b.s.c.Zona).AddDate(0, 0, 24).Format(time.DateOnly), "etiquetas": []string{"Sala", "video", "ETIQUETA-RARA"}, "documentos": []any{map[string]any{"titulo": "Nota", "tipo": "nota", "valor": notaReservada}}}}}, &e)
	if *e.Serie != serieReservada || len(*e.Documentos) != 1 || *e.GarantiaDias != 24 || strings.Join(*e.Etiquetas, ",") != "Sala,video,ETIQUETA-RARA" {
		b.t.Fatalf("%+v", e)
	}
	return id
}

// Serie y documentos: en ninguna lectura del lector ni de la pared; y la pared, nada de la ficha.
func TestLoReservadoNoSale(t *testing.T) {
	b := nuevoBanco(t)
	id := b.conFicha()
	b.s.Software.Casar = func(lectura.Version) (string, bool) { return id, true }
	for i, n := range []string{"SERIE-RESERVADA-A", "SERIE-RESERVADA-B"} {
		b.s.Software.Recibir(t.Context(), []lectura.Version{{IP: "192.0.2.10", Version: fmt.Sprint("VERSION-LEIDA-", i), Serie: n, Fuente: "snmp", Leido: b.ahora().Add(time.Duration(i-5) * time.Second)}})
	}
	ids := map[string]string{"DVR": id}
	reservado := []string{"SERIE-RESERVADA", notaReservada}
	salio := 0
	for _, o := range todas(t) {
		if o.ruta.Method != "GET" || o.id == "eventosVivos" {
			continue
		}
		for _, rol := range o.roles {
			w := b.pedir(pedido{metodo: "GET", ruta: rutaDe(o, ids), rol: rol, cab: map[string]string{"X-Pin": pin}})
			for _, r := range reservado {
				if strings.Contains(w.Body.String(), r) {
					if rol != "admin" {
						t.Errorf("%s a %s: salió %s", o.id, rol, r)
					}
					salio++
				}
			}
			for _, r := range []string{"VERSION-ESCRITA", "ETIQUETA-RARA", "2025-03-01", "VERSION-LEIDA"} {
				if strings.Contains(w.Body.String(), r) {
					if rol == "pared" {
						t.Errorf("%s a la pared: %s", o.id, r)
					}
					salio++
				}
			}
		}
	}
	if salio < 20 {
		t.Error("el admin sí lo ve", salio)
	}
	for _, ruta := range []string{"/equipos/" + id + "/revisiones", "/operacion/bitacora", "/operacion/linea-tiempo?tipo=version", "/equipos/" + id + "/versiones", "/equipos?q=" + "serie-reservada"} {
		a, l := b.pedir(pedido{metodo: "GET", ruta: "/api/v1" + ruta, rol: "admin"}).Body.String(), b.pedir(pedido{metodo: "GET", ruta: "/api/v1" + ruta, rol: "lector"}).Body.String()
		if !strings.Contains(a, "SERIE-RESERVADA") || strings.Contains(l, "SERIE-RESERVADA") || strings.Contains(l, notaReservada) {
			t.Errorf("%s\nadmin %.400s\nlector %.400s", ruta, a, l)
		}
	}
	// buscar por la serie tampoco la delata
	var r struct{ Datos []api.Equipo }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos?q=reservada", rol: "lector"}, &r)
	if len(r.Datos) != 0 {
		t.Error(r.Datos)
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos?q=reservada", rol: "admin"}, &r)
	if len(r.Datos) != 1 {
		t.Error(r.Datos)
	}
	// la pared tampoco encuentra por etiqueta: sería saberla (mutación ficha.go); el lector sí
	for rol, n := range map[string]int{"pared": 0, "lector": 1} {
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos?q=etiqueta-rara", rol: rol}, &r)
		if len(r.Datos) != n {
			t.Error(rol, r.Datos)
		}
	}
	// lo demás de un asiento se queda
	if l := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "lector"}).Body.String(); !strings.Contains(l, `softwareVersion`) {
		t.Error("quitó de más")
	}
}

func TestEtiquetasYFiltro(t *testing.T) {
	b := nuevoBanco(t)
	id := b.conFicha()
	var e api.Equipo
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "TV", "tipo": "tv", "etiquetas": []string{"sala", "Ñandú"}}}, &e)
	var l []struct {
		Etiqueta string
		Equipos  int
	}
	b.get("etiquetas", "/equipos/etiquetas", &l)
	if fmt.Sprint(l) != "[{ETIQUETA-RARA 1} {Sala 2} {video 1} {Ñandú 1}]" {
		t.Error(l)
	}
	cuantos := func(rol string, q ...string) int {
		t.Helper()
		var r struct{ Datos []api.Equipo }
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos?" + url.Values{"etiqueta": q}.Encode(), rol: rol}, &r)
		return len(r.Datos)
	}
	for _, x := range []struct {
		n int
		q []string
	}{{2, []string{"SALA"}}, {1, []string{"sala", "Video"}}, {0, []string{"video", "ñandú"}}, {1, []string{"ñandÚ"}}, {0, []string{"nandu"}}, {0, []string{"no hay"}}} {
		if n := cuantos("lector", x.q...); n != x.n {
			t.Error(x, n)
		}
	}
	if n := cuantos("pared", "sala"); n != 0 {
		t.Error("a la pared no se le dice qué etiquetas hay", n)
	}
	if w := b.pedir(pedido{metodo: "PATCH", ruta: "/api/v1/equipos/" + id, rol: "admin", cuerpo: map[string]any{"revision": 2, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "softwareLeido": nil}}}); w.Code != 400 {
		t.Error("lo leído no se escribe", w.Code)
	}
	if w := b.pedir(pedido{metodo: "PATCH", ruta: "/api/v1/equipos/" + id, rol: "admin", cuerpo: map[string]any{"revision": 2, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "compra": "2026-13-01"}}}); w.Code != 400 {
		t.Error(w.Code)
	}
}

func TestVersionesPorLaAPI(t *testing.T) {
	b := nuevoBanco(t)
	id := b.conFicha()
	var v api.Versiones
	ver := func() {
		t.Helper()
		v = api.Versiones{}
		b.get("versiones", "/equipos/"+id+"/versiones", &v)
	}
	ver()
	if v.LeidoNo == nil || (*v.Textos)["leidoNo"].Clave != "version.no_se_lee" || v.Escrito.Version == nil || v.Escrito.Version.Quien != "admin" || v.Escrito.So != nil || v.Escrito.Serie != nil {
		t.Errorf("%+v", v)
	}
	lee := func(hace time.Duration, x lectura.DatosSwitch) {
		t.Helper()
		j, _ := json.Marshal(x)
		if _, err := b.v.Recibir(t.Context(), lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora().Add(-hace), CadaS: 60, Datos: j}); err != nil {
			t.Fatal(err)
		}
	}
	// llega con la lectura del switch y se casa por dirección, no por ser «el switch»
	base := func(ver string, hace time.Duration) lectura.DatosSwitch {
		k := 1
		return lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", N: 9, Estado: "arriba", Mbps: 100, VLAN: &k, MACs: []lectura.MACPuerto{{MAC: mac(9), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(9): "192.0.2.10"},
			Versiones: []lectura.Version{{IP: "192.0.2.10", SO: "Sistema", Version: ver, Fuente: "snmp", Leido: b.ahora().Add(-hace)}, {IP: "192.0.2.222", Version: "9", Fuente: "snmp", Leido: b.ahora()}}}
	}
	b.pasa(2 * time.Minute) // lo leído es de después del alta
	lee(40*time.Second, base("1.0", 40*time.Second))
	lee(20*time.Second, base("1.1", 20*time.Second))
	ver()
	if v.LeidoNo != nil || len(v.Datos) != 1 || v.Datos[0].Antes != "1.0" || v.Datos[0].Despues != "1.1" || v.Datos[0].Fuente != "snmp" {
		t.Errorf("%+v", v)
	}
	var e api.Equipo
	b.get("equipo", "/equipos/"+id, &e)
	if e.SoftwareLeido == nil || *e.SoftwareLeido.Version != "1.1" || *e.SoftwareVersion != "VERSION-ESCRITA" || e.SoftwareLeido.Serie != nil {
		t.Errorf("lo leído y lo escrito no se mezclan: %+v", e.SoftwareLeido)
	}
	var l struct{ Datos []api.CambioLinea }
	b.get("lineaTiempo", "/operacion/linea-tiempo?tipo=version", &l)
	if len(l.Datos) != 1 || l.Datos[0].Quien != nil || l.Datos[0].EquipoId == nil || l.Datos[0].EquipoId.String() != id || l.Datos[0].Equipo != "otro" {
		t.Errorf("%+v", l.Datos)
	}
	for i := range 60 {
		b.pasa(5 * time.Hour) // sin llegar al tope del día
		for _, r := range []string{"admin", "lector"} {
			b.pedir(pedido{metodo: "GET", ruta: "/api/v1/sesion", rol: r}) // que la sesión siga viva
		}
		b.s.Software.Recibir(t.Context(), []lectura.Version{{IP: "192.0.2.10", Version: fmt.Sprint("2.", i), Fuente: "snmp", Leido: b.ahora()}})
	}
	ver()
	if len(v.Datos) != 50 || v.Siguiente == nil {
		t.Fatal(len(v.Datos))
	}
	b.get("versiones", "/equipos/"+id+"/versiones?cursor="+*v.Siguiente, &v)
	if len(v.Datos) != 11 || v.Siguiente != nil {
		t.Error(len(v.Datos), v.Siguiente)
	}
	// dos equipos con esa dirección: de nadie
	var otro api.Equipo
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Otro", "tipo": "tv", "interfaces": []any{map[string]any{"mac": mac(60), "modoIp": "fija", "ipEsperada": "192.0.2.10"}}}}); w.Code == 201 {
		_ = json.Unmarshal(w.Body.Bytes(), &otro)
		if e, hay := b.s.Casar(lectura.Version{IP: "192.0.2.10", Leido: b.ahora()}); hay {
			t.Error("se atribuyó a", e)
		}
	} else {
		t.Error(w.Code, w.Body)
	}
}

// Se reemplaza un equipo y el nuevo hereda su IP: lo que dijo el viejo no es historia del nuevo.
func TestVersionTrasReemplazo(t *testing.T) {
	b := nuevoBanco(t)
	id := b.conFicha() // DVR, mac(9), 192.0.2.10
	b.pasa(2 * time.Minute)
	lote := func(m string, v lectura.Version) {
		t.Helper()
		k := 1
		x := lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", N: 9, Estado: "arriba", Mbps: 100, VLAN: &k, MACs: []lectura.MACPuerto{{MAC: m, IP: "192.0.2.10"}}}}, ARP: map[string]string{m: "192.0.2.10"}, Versiones: []lectura.Version{v}}
		j, _ := json.Marshal(x)
		if _, err := b.v.Recibir(t.Context(), lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora(), CadaS: 60, Datos: j}); err != nil {
			t.Fatal(err)
		}
	}
	viejo := b.ahora().Add(-time.Minute)
	lote(mac(9), lectura.Version{IP: "192.0.2.10", Version: "1.0", Fuente: "snmp", Leido: viejo})
	if x := b.s.Software.De(id); x == nil || x.Ahora["version"] != "1.0" {
		t.Fatal(x)
	}
	b.pasa(time.Second)
	var n api.Equipo
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos/reemplazo", rol: "admin", cuerpo: map[string]any{"viejo": id, "mac": mac(40)}}, &n)
	b.pasa(time.Second)
	lote(mac(40), lectura.Version{IP: "192.0.2.10", Version: "1.0", Fuente: "snmp", Leido: viejo}) // la misma lectura de antes, guardada en el recolector
	if x := b.s.Software.De(n.Id.String()); x != nil {
		t.Fatalf("una lectura de antes del alta es del viejo: %+v", x)
	}
	lote(mac(40), lectura.Version{IP: "192.0.2.10", Version: "2.0", Fuente: "snmp", Leido: b.ahora()})
	if x := b.s.Software.De(n.Id.String()); x == nil || x.Ahora["version"] != "2.0" || len(x.Cambios) != 0 {
		t.Fatalf("la primera vez no es un cambio: %+v", x)
	}
	if x := b.s.Software.De(id); x.Ahora["version"] != "1.0" || len(x.Cambios) != 0 {
		t.Fatalf("al viejo no se le cambia nada: %+v", x)
	}
}

// La IP esperada es de uno, pero la ARP dice que ahí está otro: manda la MAC.
func TestVersionPorMAC(t *testing.T) {
	b := nuevoBanco(t)
	id := b.conFicha()
	var otro api.Equipo
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Otro", "tipo": "tv", "macs": []string{mac(41)}}}, &otro)
	b.pasa(time.Second)
	k := 1
	x := lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", N: 9, Estado: "arriba", Mbps: 100, VLAN: &k, MACs: []lectura.MACPuerto{{MAC: mac(41), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(41): "192.0.2.10"},
		Versiones: []lectura.Version{{IP: "192.0.2.10", Version: "7", Fuente: "snmp", Leido: b.ahora()}}}
	j, _ := json.Marshal(x)
	if _, err := b.v.Recibir(t.Context(), lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora(), CadaS: 60, Datos: j}); err != nil {
		t.Fatal(err)
	}
	if y := b.s.Software.De(otro.Id.String()); y == nil || y.Ahora["version"] != "7" {
		t.Errorf("%+v", y)
	}
	if y := b.s.Software.De(id); y != nil {
		t.Errorf("%+v", y)
	}
}
