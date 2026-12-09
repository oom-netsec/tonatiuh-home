package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/reading"
)

const (
	reservedSerial = "SERIE-RESERVADA-1"
	reservedNote   = "nota muy reservada"
)

// conFicha pone la de un equipo y devuelve su id y su MAC.
func (b *bench) withToken() (id string) {
	b.t.Helper()
	ids := b.fill()
	id = ids["DVR"]
	var e api.Device
	b.good(req{method: "GET", rpath: "/api/v1/equipos/" + id, role: "admin"}, &e)
	b.good(req{method: "PATCH", rpath: "/api/v1/equipos/" + id, role: "admin", body: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "serie": reservedSerial, "softwareVersion": "VERSION-ESCRITA",
		"compra": "2025-03-01", "garantia": b.now().In(b.s.c.Timezone).AddDate(0, 0, 24).Format(time.DateOnly), "etiquetas": []string{"Sala", "video", "ETIQUETA-RARA"}, "documentos": []any{map[string]any{"titulo": "Nota", "tipo": "nota", "valor": reservedNote}}}}}, &e)
	if *e.Serial != reservedSerial || len(*e.Documents) != 1 || *e.WarrantyDays != 24 || strings.Join(*e.Labels, ",") != "Sala,video,ETIQUETA-RARA" {
		b.t.Fatalf("%+v", e)
	}
	return id
}

// Serie y documentos: en ninguna lectura del lector ni de la pared; y la pared, nada de la ficha.
func TestReservedNotExits(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	b.s.Software.Match = func(reading.Version) (string, bool) { return id, true }
	for i, n := range []string{"SERIE-RESERVADA-A", "SERIE-RESERVADA-B"} {
		b.s.Software.Receive(t.Context(), []reading.Version{{IP: "192.0.2.10", Version: fmt.Sprint("VERSION-LEIDA-", i), Serial: n, Source: "snmp", Read: b.now().Add(time.Duration(i-5) * time.Second)}})
	}
	ids := map[string]string{"DVR": id}
	reserved := []string{"SERIE-RESERVADA", reservedNote}
	left := 0
	for _, or := range all(t) {
		if or.rpath.Method != "GET" || or.id == "eventosVivos" {
			continue
		}
		for _, role := range or.roles {
			w := b.ask(req{method: "GET", rpath: pathOf(or, ids), role: role, cab: map[string]string{"X-Pin": pin}})
			for _, r := range reserved {
				if strings.Contains(w.Body.String(), r) {
					if role != "admin" {
						t.Errorf("%s a %s: salió %s", or.id, role, r)
					}
					left++
				}
			}
			for _, r := range []string{"VERSION-ESCRITA", "ETIQUETA-RARA", "2025-03-01", "VERSION-LEIDA"} {
				if strings.Contains(w.Body.String(), r) {
					if role == "pared" {
						t.Errorf("%s a la pared: %s", or.id, r)
					}
					left++
				}
			}
		}
	}
	if left < 20 {
		t.Error("el admin sí lo ve", left)
	}
	for _, rpath := range []string{"/equipos/" + id + "/revisiones", "/operacion/bitacora", "/operacion/linea-tiempo?tipo=version", "/equipos/" + id + "/versiones", "/equipos?q=" + "serie-reservada"} {
		a, l := b.ask(req{method: "GET", rpath: "/api/v1" + rpath, role: "admin"}).Body.String(), b.ask(req{method: "GET", rpath: "/api/v1" + rpath, role: "lector"}).Body.String()
		if !strings.Contains(a, "SERIE-RESERVADA") || strings.Contains(l, "SERIE-RESERVADA") || strings.Contains(l, reservedNote) {
			t.Errorf("%s\nadmin %.400s\nlector %.400s", rpath, a, l)
		}
	}
	// buscar por la serie tampoco la delata
	var r struct{ Data []api.Device }
	b.good(req{method: "GET", rpath: "/api/v1/equipos?q=reservada", role: "lector"}, &r)
	if len(r.Data) != 0 {
		t.Error(r.Data)
	}
	b.good(req{method: "GET", rpath: "/api/v1/equipos?q=reservada", role: "admin"}, &r)
	if len(r.Data) != 1 {
		t.Error(r.Data)
	}
	// la pared tampoco encuentra por etiqueta: sería saberla (mutación ficha.go); el lector sí
	for role, n := range map[string]int{"pared": 0, "lector": 1} {
		b.good(req{method: "GET", rpath: "/api/v1/equipos?q=etiqueta-rara", role: role}, &r)
		if len(r.Data) != n {
			t.Error(role, r.Data)
		}
	}
	// lo demás de un asiento se queda
	if l := b.ask(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "lector"}).Body.String(); !strings.Contains(l, `softwareVersion`) {
		t.Error("quitó de más")
	}
}

func TestLabelsAndFilter(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var e api.Device
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "TV", "tipo": "tv", "etiquetas": []string{"sala", "Ñandú"}}}, &e)
	var l []struct {
		Label   string
		Devices int
	}
	b.get("etiquetas", "/equipos/etiquetas", &l)
	if fmt.Sprint(l) != "[{ETIQUETA-RARA 1} {Sala 2} {video 1} {Ñandú 1}]" {
		t.Error(l)
	}
	count := func(role string, q ...string) int {
		t.Helper()
		var r struct{ Data []api.Device }
		b.good(req{method: "GET", rpath: "/api/v1/equipos?" + url.Values{"etiqueta": q}.Encode(), role: role}, &r)
		return len(r.Data)
	}
	for _, x := range []struct {
		n int
		q []string
	}{{2, []string{"SALA"}}, {1, []string{"sala", "Video"}}, {0, []string{"video", "ñandú"}}, {1, []string{"ñandÚ"}}, {0, []string{"nandu"}}, {0, []string{"no hay"}}} {
		if n := count("lector", x.q...); n != x.n {
			t.Error(x, n)
		}
	}
	if n := count("pared", "sala"); n != 0 {
		t.Error("a la pared no se le dice qué etiquetas hay", n)
	}
	if w := b.ask(req{method: "PATCH", rpath: "/api/v1/equipos/" + id, role: "admin", body: map[string]any{"revision": 2, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "softwareLeido": nil}}}); w.Code != 400 {
		t.Error("lo leído no se escribe", w.Code)
	}
	if w := b.ask(req{method: "PATCH", rpath: "/api/v1/equipos/" + id, role: "admin", body: map[string]any{"revision": 2, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "compra": "2026-13-01"}}}); w.Code != 400 {
		t.Error(w.Code)
	}
}

func TestVersionsByApi(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var v api.Versions
	view := func() {
		t.Helper()
		v = api.Versions{}
		b.get("versiones", "/equipos/"+id+"/versiones", &v)
	}
	view()
	if v.UnreadReason == nil || (*v.Texts)["leidoNo"].Key != "version.no_se_lee" || v.Written.Version == nil || v.Written.Version.Who != "admin" || v.Written.Os != nil || v.Written.Serial != nil {
		t.Errorf("%+v", v)
	}
	reads := func(ago time.Duration, x reading.SwitchData) {
		t.Helper()
		j, _ := json.Marshal(x)
		if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
			t.Fatal(err)
		}
	}
	// llega con la lectura del switch y se casa por dirección, no por ser «el switch»
	base := func(view string, ago time.Duration) reading.SwitchData {
		k := 1
		return reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "arriba", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: mac(9), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(9): "192.0.2.10"},
			Versions: []reading.Version{{IP: "192.0.2.10", OS: "Sistema", Version: view, Source: "snmp", Read: b.now().Add(-ago)}, {IP: "192.0.2.222", Version: "9", Source: "snmp", Read: b.now()}}}
	}
	b.passes(2 * time.Minute) // lo leído es de después del alta
	reads(40*time.Second, base("1.0", 40*time.Second))
	reads(20*time.Second, base("1.1", 20*time.Second))
	view()
	if v.UnreadReason != nil || len(v.Data) != 1 || v.Data[0].Before != "1.0" || v.Data[0].After != "1.1" || v.Data[0].Source != "snmp" {
		t.Errorf("%+v", v)
	}
	var e api.Device
	b.get("equipo", "/equipos/"+id, &e)
	if e.SoftwareReading == nil || *e.SoftwareReading.Version != "1.1" || *e.SoftwareVersion != "VERSION-ESCRITA" || e.SoftwareReading.Serial != nil {
		t.Errorf("lo leído y lo escrito no se mezclan: %+v", e.SoftwareReading)
	}
	var l struct{ Data []api.TimelineChange }
	b.get("lineaTiempo", "/operacion/linea-tiempo?tipo=version", &l)
	if len(l.Data) != 1 || l.Data[0].Who != nil || l.Data[0].DeviceId == nil || l.Data[0].DeviceId.String() != id || l.Data[0].Device != "otro" {
		t.Errorf("%+v", l.Data)
	}
	for i := range 60 {
		b.passes(5 * time.Hour) // sin llegar al tope del día
		for _, r := range []string{"admin", "lector"} {
			b.ask(req{method: "GET", rpath: "/api/v1/sesion", role: r}) // que la sesión siga viva
		}
		b.s.Software.Receive(t.Context(), []reading.Version{{IP: "192.0.2.10", Version: fmt.Sprint("2.", i), Source: "snmp", Read: b.now()}})
	}
	view()
	if len(v.Data) != 50 || v.Next == nil {
		t.Fatal(len(v.Data))
	}
	b.get("versiones", "/equipos/"+id+"/versiones?cursor="+*v.Next, &v)
	if len(v.Data) != 11 || v.Next != nil {
		t.Error(len(v.Data), v.Next)
	}
	// dos equipos con esa dirección: de nadie
	var other api.Device
	if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Otro", "tipo": "tv", "interfaces": []any{map[string]any{"mac": mac(60), "modoIp": "fija", "ipEsperada": "192.0.2.10"}}}}); w.Code == 201 {
		_ = json.Unmarshal(w.Body.Bytes(), &other)
		if e, there := b.s.Match(reading.Version{IP: "192.0.2.10", Read: b.now()}); there {
			t.Error("se atribuyó a", e)
		}
	} else {
		t.Error(w.Code, w.Body)
	}
}

// Se reemplaza un equipo y el nuevo hereda su IP: lo que dijo el viejo no es historia del nuevo.
func TestVersionAfterReplacement(t *testing.T) {
	b := newBench(t)
	id := b.withToken() // DVR, mac(9), 192.0.2.10
	b.passes(2 * time.Minute)
	batch := func(m string, v reading.Version) {
		t.Helper()
		k := 1
		x := reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "arriba", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: m, IP: "192.0.2.10"}}}}, ARP: map[string]string{m: "192.0.2.10"}, Versions: []reading.Version{v}}
		j, _ := json.Marshal(x)
		if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
			t.Fatal(err)
		}
	}
	old := b.now().Add(-time.Minute)
	batch(mac(9), reading.Version{IP: "192.0.2.10", Version: "1.0", Source: "snmp", Read: old})
	if x := b.s.Software.De(id); x == nil || x.Now["version"] != "1.0" {
		t.Fatal(x)
	}
	b.passes(time.Second)
	var n api.Device
	b.good(req{method: "POST", rpath: "/api/v1/equipos/reemplazo", role: "admin", body: map[string]any{"viejo": id, "mac": mac(40)}}, &n)
	b.passes(time.Second)
	batch(mac(40), reading.Version{IP: "192.0.2.10", Version: "1.0", Source: "snmp", Read: old}) // la misma lectura de antes, guardada en el recolector
	if x := b.s.Software.De(n.Id.String()); x != nil {
		t.Fatalf("una lectura de antes del alta es del viejo: %+v", x)
	}
	batch(mac(40), reading.Version{IP: "192.0.2.10", Version: "2.0", Source: "snmp", Read: b.now()})
	if x := b.s.Software.De(n.Id.String()); x == nil || x.Now["version"] != "2.0" || len(x.Changes) != 0 {
		t.Fatalf("la primera vez no es un cambio: %+v", x)
	}
	if x := b.s.Software.De(id); x.Now["version"] != "1.0" || len(x.Changes) != 0 {
		t.Fatalf("al viejo no se le cambia nada: %+v", x)
	}
}

// La IP esperada es de uno, pero la ARP dice que ahí está otro: manda la MAC.
func TestVersionByMac(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var other api.Device
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Otro", "tipo": "tv", "macs": []string{mac(41)}}}, &other)
	b.passes(time.Second)
	k := 1
	x := reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "arriba", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: mac(41), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(41): "192.0.2.10"},
		Versions: []reading.Version{{IP: "192.0.2.10", Version: "7", Source: "snmp", Read: b.now()}}}
	j, _ := json.Marshal(x)
	if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
		t.Fatal(err)
	}
	if and := b.s.Software.De(other.Id.String()); and == nil || and.Now["version"] != "7" {
		t.Errorf("%+v", and)
	}
	if and := b.s.Software.De(id); and != nil {
		t.Errorf("%+v", and)
	}
}
