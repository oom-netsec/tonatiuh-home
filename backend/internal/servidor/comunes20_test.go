package servidor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
)

const idComunes = "00000000-0000-4000-8000-00000000c0e5"

func automatico(d api.Diagrama) (api.Grupo, int) {
	n, r := 0, api.Grupo{}
	for _, g := range d.Grupos {
		if g.Automatico != nil && *g.Automatico {
			n, r = n+1, g
		}
	}
	return r, n
}

// 1.20: «Dispositivos comunes»: lo llena el núcleo con los equipos personales sin nodo (los nuevos ya no reciben uno) y los «otro»
// vistos por Wi-Fi; va debajo de los grupos; no se guarda; arrastrar uno a otro grupo lo saca, y un nodo con su id no se guarda.
func TestDispositivosComunes(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	alta := func(nombre, tipo, m string) string {
		var e struct{ Id string }
		b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": nombre, "tipo": tipo, "macs": []string{m}}}, &e)
		return e.Id
	}
	// dos aprobados desde «por aprobar» (sin nodo, «otro»): uno visto por Wi-Fi, otro solo por cable
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: "00:00:5e:00:53:30", AP: "Norte", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30}}, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
	b.lote(lectura.Switch, lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: "00:00:5e:00:53:31"}}}}}, 0)
	if err := b.s.Inventario.Aprobar(ctx, inventario.Actor{Quien: "admin", Desde: "127.0.0.1"}, []string{"00:00:5e:00:53:30", "00:00:5e:00:53:31"}, func(string) (inventario.Visto, bool) { return inventario.Visto{}, true }); err != nil {
		t.Fatal(err)
	}
	f := b.s.Inventario.Foto()
	wifi, cable := f.DeMAC("00:00:5e:00:53:30").ID, f.DeMAC("00:00:5e:00:53:31").ID
	hecho := alta("Bocina a mano", "otro", "00:00:5e:00:53:32")       // dado de alta a mano: recibe nodo como siempre
	retirada := alta("Tableta vieja", "tableta", "00:00:5e:00:53:33") // personal y retirada: no va al automático
	if _, err := b.s.Inventario.Retirar(ctx, inventario.Actor{Quien: "admin", Desde: "127.0.0.1"}, retirada); err != nil {
		t.Fatal(err)
	}
	var d api.Diagrama
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/diagramas/principal", rol: "lector"}, &d)
	g, n := automatico(d)
	var en []string
	if g.Equipos != nil {
		for _, e := range *g.Equipos {
			en = append(en, e.String())
		}
	}
	if n != 1 || g.Id.String() != idComunes || g.Titulo != "Dispositivos comunes" || g.Textos == nil || (*g.Textos)["titulo"].Clave != "diagrama.grupo.comunes" || g.Alto != 0 ||
		!slices.Contains(en, ids["Teléfono"]) || !slices.Contains(en, ids["PC"]) || !slices.Contains(en, wifi) || slices.Contains(en, cable) || slices.Contains(en, ids["HP"]) || slices.Contains(en, hecho) || slices.Contains(en, retirada) {
		t.Fatalf("%+v %v", g, en)
	}
	if en[0] != wifi { // por nombre: el aprobado se llama «00:00:5e:00:53:30» (sin fabricante), luego «PC» y «Teléfono»
		t.Fatal("orden:", en)
	}
	for _, x := range d.Nodos {
		if slices.Contains(en, x.Equipo.String()) {
			t.Fatal("con nodo y en el automático:", x)
		}
	}
	// un grupo del dueño; el automático va debajo
	hogar := "0197a000-0000-7000-8000-0000000000aa"
	nodos := []map[string]any{}
	for _, x := range d.Nodos {
		nodos = append(nodos, map[string]any{"equipo": x.Equipo, "x": x.X, "y": x.Y, "grupo": nil})
	}
	nodos = append(nodos, map[string]any{"equipo": ids["Teléfono"], "x": 10, "y": 10, "grupo": hogar}, // arrastrado a Hogar
		map[string]any{"equipo": ids["PC"], "x": 10, "y": 500, "grupo": idComunes}) // dejado en el automático: no se guarda
	grupos := []map[string]any{{"id": hogar, "titulo": "Hogar", "color": "#dbeafe", "x": 20, "y": 0, "ancho": 500, "alto": 300},
		{"id": idComunes, "titulo": "Dispositivos comunes", "color": "#e5e7eb", "x": 0, "y": 0, "ancho": 1, "alto": 1, "automatico": true}} // se ignora
	var d2 api.Diagrama
	b.bien(pedido{metodo: "PUT", ruta: "/api/v1/red/diagramas/principal", rol: "admin", cuerpo: map[string]any{"revision": d.Revision, "nodos": nodos, "grupos": grupos}}, &d2)
	d = d2
	g, n = automatico(d)
	en = nil
	for _, e := range *g.Equipos {
		en = append(en, e.String())
	}
	if n != 1 || len(d.Grupos) != 2 || slices.Contains(en, ids["Teléfono"]) || !slices.Contains(en, ids["PC"]) || g.Y < 300 || g.X != 20 || g.Ancho < 400 {
		t.Fatalf("tras guardar: %+v %v %d tel=%s pc=%s", g, en, len(d.Grupos), ids["Teléfono"], ids["PC"])
	}
	if slices.ContainsFunc(d.Nodos, func(x api.Nodo) bool { return x.Equipo.String() == ids["PC"] }) {
		t.Fatal("se guardó el nodo dentro del automático")
	}
}

func (b *banco) diagrama20() (api.Diagrama, []string) {
	var d api.Diagrama
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/diagramas/principal", rol: "lector"}, &d)
	g, _ := automatico(d)
	var en []string
	for _, e := range *g.Equipos {
		en = append(en, e.String())
	}
	return d, en
}

func conNodo(d api.Diagrama, id string) bool {
	return slices.ContainsFunc(d.Nodos, func(n api.Nodo) bool { return n.Equipo.String() == id })
}

// Revisión de 1.20 (A y C): un equipo sin nodo que deja de caber en el automático (una tableta que pasa a tv; un «otro» que deja de
// verse por Wi-Fi) queda «fuera del diagrama», un estado previsto del editor: sigue en la lista de equipos vigentes, sin nodo, y nadie
// se lo pone solo. Leer el diagrama nunca escribe.
func TestFueraDelDiagramaSinNodoSolo(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	actor := inventario.Actor{Quien: "admin", Desde: "127.0.0.1"}
	vigente := func(id string) bool {
		var l struct{ Datos []struct{ Id string } }
		b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos?limite=500", rol: "lector"}, &l)
		return slices.ContainsFunc(l.Datos, func(x struct{ Id string }) bool { return x.Id == id })
	}
	// A: el Teléfono (sin nodo) pasa a tv, editado por la API
	e := b.s.Inventario.Foto().Equipo(ids["Teléfono"])
	b.bien(pedido{metodo: "PATCH", ruta: "/api/v1/equipos/" + e.ID, rol: "admin", cuerpo: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": e.Nombre, "tipo": "tv"}}}, nil)
	d, en := b.diagrama20()
	if slices.Contains(en, ids["Teléfono"]) || conNodo(d, ids["Teléfono"]) || !vigente(ids["Teléfono"]) {
		t.Fatal("la tv: ni en el automático, ni con nodo, y en la lista:", en)
	}
	// C: un «otro» aprobado, visto por Wi-Fi, luego solo por cable
	b.pasa(2 * time.Minute)
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: "00:00:5e:00:53:30", AP: "Norte", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30}}, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
	if err := b.s.Inventario.Aprobar(ctx, actor, []string{"00:00:5e:00:53:30"}, func(string) (inventario.Visto, bool) { return inventario.Visto{}, true }); err != nil {
		t.Fatal(err)
	}
	otro := b.s.Inventario.Foto().DeMAC("00:00:5e:00:53:30").ID
	if d, en = b.diagrama20(); !slices.Contains(en, otro) || conNodo(d, otro) {
		t.Fatal("el «otro» por Wi-Fi no está en el automático:", en)
	}
	b.pasa(5 * time.Minute)
	b.lote(lectura.Switch, lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/9", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: "00:00:5e:00:53:30"}}}}}, 0)
	antes := b.s.Inventario.Foto().Diagramas["principal"].Revision
	if d, en = b.diagrama20(); slices.Contains(en, otro) || conNodo(d, otro) || !vigente(otro) {
		t.Fatal("el «otro» que dejó el Wi-Fi: fuera del diagrama y en la lista:", en)
	}
	if d.Revision != antes || b.s.Inventario.Foto().Diagramas["principal"].Revision != antes {
		t.Fatal("se escribió el diagrama:", antes, d.Revision)
	}
}

// Revisión de 1.20: el dueño quita la HP del diagrama y guarda; tras una vuelta de lecturas sigue sin nodo y la revisión no sube (nada
// se la vuelve a poner: su siguiente guardado no da 409).
func TestQuitarDelDiagramaSeRespeta(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	d, _ := b.diagrama20()
	var nodos []map[string]any
	for _, x := range d.Nodos {
		if x.Equipo.String() != ids["HP"] {
			nodos = append(nodos, map[string]any{"equipo": x.Equipo, "x": x.X, "y": x.Y, "grupo": nil})
		}
	}
	var d2 api.Diagrama
	b.bien(pedido{metodo: "PUT", ruta: "/api/v1/red/diagramas/principal", rol: "admin", cuerpo: map[string]any{"revision": d.Revision, "nodos": nodos, "grupos": []any{}}}, &d2)
	b.pasa(2 * time.Minute)
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{}, APs: []lectura.AP{{Nombre: "Norte", Radios: []lectura.Radio{}}}}, 0)
	b.lote(lectura.Switch, lectura.DatosSwitch{Puertos: []lectura.Puerto{{Puerto: "Gi0/6", Estado: "arriba", MACs: []lectura.MACPuerto{{MAC: mac(6)}}}}}, 0)
	d3, _ := b.diagrama20()
	if conNodo(d3, ids["HP"]) || d3.Revision != d2.Revision {
		t.Fatal("le volvieron a poner nodo a la HP:", d2.Revision, d3.Revision)
	}
}

// Revisión de 1.20 (B): soltar en el automático uno que no cabe: 400 y nada se guarda; uno que cabe vuelve a él.
func TestSoltarEnComunesLoQueNoCabe(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	d, _ := b.diagrama20()
	nodos := func(grupoDe map[string]string) []map[string]any {
		var r []map[string]any
		for _, x := range d.Nodos {
			var g any
			if v, hay := grupoDe[x.Equipo.String()]; hay {
				g = v
			}
			r = append(r, map[string]any{"equipo": x.Equipo, "x": x.X, "y": x.Y, "grupo": g})
		}
		return r
	}
	w := b.pedir(pedido{metodo: "PUT", ruta: "/api/v1/red/diagramas/principal", rol: "admin", cuerpo: map[string]any{"revision": d.Revision, "nodos": nodos(map[string]string{ids["HP"]: idComunes}), "grupos": []any{}}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "error.diagrama.solo_comunes") || !strings.Contains(w.Body.String(), `"codigo":"solo_comunes"`) {
		t.Fatal(w.Code, w.Body)
	}
	if d2, _ := b.diagrama20(); d2.Revision != d.Revision || !conNodo(d2, ids["HP"]) {
		t.Fatal("se guardó algo")
	}
}
