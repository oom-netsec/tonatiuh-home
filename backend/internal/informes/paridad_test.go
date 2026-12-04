package informes

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/paridad"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos/catalogo"
	"tonatiuh/backend/internal/wifi"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

// minuto es una lectura completa, que se le da igual a las dos apps.
type minuto struct {
	TS       int64              `json:"ts"`
	Clientes []lectura.Cliente  `json:"clientes"`
	Puertos  []lectura.Puerto   `json:"puertos"`
	Metricas map[string]float64 `json:"metricas"`
	SinWiFi  bool               `json:"sinWifi"` // el EWC no contestó: no se guarda nada
}

const minutos = 36 * 60

func entero(n int64) *int64 { return &n }

func cliente(m int, ap, banda string, canal, rssi int) lectura.Cliente {
	return lectura.Cliente{MAC: mac(m), AP: ap, SSID: "red", Banda: banda, Canal: canal, RSSI: rssi, SNR: 30, Mbps: 100, IP: fmt.Sprintf("192.0.2.%d", m)}
}

// escenario sintético de 36 h: caídas, corte de luz, cortes de internet, saltos, señal mala, presencia por Wi-Fi y por cable.
func escenario(t0 int64) []minuto {
	r := []minuto{}
	for i := range int64(minutos) {
		m := minuto{TS: t0 + i*60, Metricas: map[string]float64{"net.internet": 1, "net.modem": 1, "net.proveedor_falla": 0, "net.latencia": 12, "ap.Norte.5.uso_canal": 60, "ap.Sur.2.4.uso_canal": 20, "sw.Gi0/5.poe_uso_w": 12.5, "sw.Gi0/6.poe_uso_w": 7}}
		luz := i >= 900 && i < 906
		for k := range 4 { // fijos
			if !luz {
				m.Clientes = append(m.Clientes, cliente(10+k, "Norte", "5 GHz", 36, -50-5*k))
			}
		}
		switch { // teléfono
		case i < 300:
			m.Clientes = append(m.Clientes, cliente(1, "Norte", "5 GHz", 36, -55))
		case i < 420:
			m.Clientes = append(m.Clientes, cliente(1, "Sur", "2.4 GHz", 6, -60))
		case i >= 800 && i < 1000 || i >= 1500:
			m.Clientes = append(m.Clientes, cliente(1, "Sur", "5 GHz", 44, -62))
		}
		if i > 1400 && i < 1500 { // señal mala, en 2.4
			m.Clientes = append(m.Clientes, cliente(2, "Sur", "2.4 GHz", 6, -82))
		}
		if i > 1200 && i < 2100 && (i/10)%2 == 0 { // entra y sale
			m.Clientes = append(m.Clientes, cliente(3, "Norte", "5 GHz", 36, -66))
		}
		if i > 1000 && i < 1400 { // salta cada 12 minutos y es fijo
			ap := "Norte"
			if (i/12)%2 == 0 {
				ap = "Sur"
			}
			m.Clientes = append(m.Clientes, cliente(14, ap, "5 GHz", 36, -70))
		}
		if i >= 600 && i < 604 {
			m.Metricas["net.internet"], m.Metricas["net.proveedor_falla"] = 0, 1
			delete(m.Metricas, "net.latencia")
		}
		if i >= 1100 && i < 1103 {
			m.Metricas["net.internet"], m.Metricas["net.modem"] = 0, 0
			delete(m.Metricas, "net.latencia")
		}
		if i%240 == 17 {
			m.Metricas["net.bajada"], m.Metricas["net.subida"] = 90+float64(i%7), 40
		}
		n := map[string]float64{"Norte": 0, "Sur": 0}
		for _, c := range m.Clientes {
			n[c.AP]++
		}
		m.Metricas["ap.Norte.clientes"], m.Metricas["ap.Sur.clientes"] = n["Norte"], n["Sur"]
		p := func(num int, desc, estado string, mbps int, vecino string) lectura.Puerto {
			x := lectura.Puerto{Puerto: fmt.Sprintf("Gi0/%d", num), N: num, Descripcion: desc, Estado: estado, Mbps: mbps, Duplex: "full", MACs: []lectura.MACPuerto{}, Segundos: 60,
				EntradaBps: entero(int64(num) * 1000), SalidaBps: entero(2000), Errores: entero(0), Descartes: entero(0)}
			if vecino != "" {
				x.Vecino = &lectura.VecinoCDP{Nombre: vecino}
				x.PoE = &lectura.PoE{Estado: "entregando", Clase: 4, Watts: 12.5}
			}
			return x
		}
		m.SinWiFi = i >= 2000 && i < 2012
		estado9, estado5, estado8 := "arriba", "arriba", "arriba"
		if i >= 508 && i < 510 { // a 5 min de la caída anterior: es el mismo incidente
			estado8 = "abajo"
		}
		if i == 200 || (i >= 500 && i < 503) || luz {
			estado9 = "abajo"
		}
		if i >= 1700 && i < 1702 {
			estado5 = "abajo"
		}
		nueve, tres, ocho := p(9, "Equipo", estado9, 1000, ""), p(3, "TP-Link", "arriba", 1000, ""), p(8, "DVR", estado8, 100, "")
		if i < 100 {
			nueve.Mbps = 100
		}
		if estado9 == "arriba" && i > 800 {
			nueve.Errores = entero(1)
			nueve.Descartes = entero(5)
		}
		nueve.MACs = append(nueve.MACs, lectura.MACPuerto{MAC: mac(30), IP: "192.0.2.30"})
		if i >= 1010 && i < 1300 || i >= 1490 && i < 1520 { // el teléfono, por el estudio
			tres.MACs = append(tres.MACs, lectura.MACPuerto{MAC: mac(1)})
		}
		m.Puertos = []lectura.Puerto{tres, p(5, "AP", estado5, 1000, "NORTE"), ocho, nueve}
		r = append(r, m)
	}
	return r
}

func mensajes(t0 int64) (r []syslogred.Mensaje) {
	for _, x := range []struct {
		i     int64
		cisco string
		texto string
	}{{200*60 - 23, "LINK-3-UPDOWN", "Interface GigabitEthernet0/9, changed state to down"}, {200*60 + 31, "LINK-3-UPDOWN", "Interface GigabitEthernet0/9, changed state to up"},
		{501 * 60, "SYS-5-CONFIG_I", "Configured from console by jefe on vty0 (192.0.2.60)"}, {2000 * 60, "SYS-5-RESTART", "System restarted --"},
		{300 * 60, "APMGR", "AP Event: AP Name: SUR MAC: x Disjoined"}} {
		r = append(r, syslogred.Mensaje{Recibido: time.Unix(t0+x.i, 0).UTC().Format(time.RFC3339), Equipo: "switch", Cisco: x.cisco, Texto: x.texto})
	}
	return
}

type banco struct {
	Base
	escena []minuto
	t0     int64
}

func preparar(t *testing.T) banco {
	t.Helper()
	zona, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Skip(err)
	}
	ahora := time.Now().Truncate(time.Minute)
	t0 := ahora.Unix() - (minutos-1)*60
	dir := t.TempDir()
	abrir := func(n string, m string) *base.Base {
		f := migraciones.Operacion
		if m == "series" {
			f = migraciones.Series
		}
		b, err := base.Abrir(ctx, filepath.Join(dir, n), f, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.Cerrar() })
		return b
	}
	reloj := func() time.Time { return ahora }
	s, err := series.Abrir(ctx, abrir("s.db", "series"), reloj, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	o := abrir("o.db", "operacion")
	inv, err := inventario.Abrir(ctx, o, bitacora.Nueva(o, "", time.Now), time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	var eq []*inventario.Equipo
	agrega := func(n int, nombre, ap string, l *inventario.Lugar, fijo, presencia bool) {
		m := mac(n)
		e := &inventario.Equipo{ID: fmt.Sprintf("0197a000-0000-7000-8000-%012d", n), Nombre: nombre, Tipo: "otro", Icono: "otro", Etapa: inventario.EnUso, Vigilancia: inventario.Vigilancia{Tipo: "ninguna"},
			Interfaces: []inventario.Interfaz{{ID: fmt.Sprintf("0197a000-0000-7000-9000-%012d", n), MAC: &m, ModoIP: "dhcp"}}, Lugar: l, RolRed: inventario.RolRed{PuntoFijo: fijo, Presencia: presencia}}
		if ap != "" {
			e.RolRed.AP = &ap
		}
		eq = append(eq, e)
	}
	agrega(1, "Teléfono", "", nil, false, true)
	for k := range 4 {
		agrega(10+k, fmt.Sprintf("Fijo %d", k), "", &inventario.Lugar{Piso: "pb", X: float64(100 * k), Y: 400 + 60*float64(k*k)}, true, false)
	}
	agrega(14, "Fijo 4", "", &inventario.Lugar{Piso: "p1", X: 10, Y: 20}, true, false)
	agrega(20, "AP Norte", "Norte", &inventario.Lugar{Piso: "pb", X: 50, Y: 60}, true, false)
	agrega(21, "AP Sur", "Sur", &inventario.Lugar{Piso: "p1", X: 250, Y: 60}, true, false)
	if err := inv.Importar(ctx, inventario.Actor{}, inventario.Importacion{Equipos: eq, Red: inventario.Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.71", Hasta: 80},
		Diagrama: inventario.Diagrama{ID: "principal"}, Pisos: []inventario.Piso{{ID: "pb", AlturaCm: 260}, {ID: "p1", AlturaCm: 260}, {ID: "p2", AlturaCm: 260}}}); err != nil {
		t.Fatal(err)
	}
	b := banco{Base: Base{S: s, Inv: inv.Foto(), Zona: zona, Hoy: ahora}, escena: escenario(t0), t0: t0}
	sigue := map[string]bool{mac(1): true}
	for i, m := range b.escena {
		if !m.SinWiFi {
			s.WiFi(m.TS, m.Clientes)
		}
		s.Switch(m.TS, m.Puertos, PuertoEstudio, func(x string) bool { return sigue[x] })
		if err := s.Metricas(m.TS, m.Metricas); err != nil {
			t.Fatal(err)
		}
		if i%400 == 0 {
			if err := s.Vaciar(ctx, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Mantener(ctx, true); err != nil {
		t.Fatal(err)
	}
	return b
}

const enPython = `
import datetime, tempfile, os, time
from catalyst import historia, salud_red, incidentes, estadisticas, proveedor, energia, expediente, tiempo, presencia, mapa, distancia
d = tempfile.mkdtemp()
h = historia.Historia(os.path.join(d, "h.db"))
def puerto(p):
    return {**p, "in_bps": p["entradaBps"], "out_bps": p["salidaBps"]}
seguidos = entra["seguidos"]
for m in entra["escena"]:
    if not m["sinWifi"]: h.guardar(m["ts"], m["clientes"] or [])
    ps = [puerto(p) for p in m["puertos"]]
    h.guardar_switch(m["ts"], ps)
    h.guardar_metricas(m["ts"], m["metricas"])
    h.guardar_cable([(m["ts"], x["mac"], p["puerto"]) for p in ps if p["puerto"] == "Gi0/3" for x in p["macs"] if x["mac"] in seguidos])
ahora = entra["ahora"]
h.resumir_horas(ahora)
ult = entra["escena"][-1]
ps, cl = [puerto(p) for p in ult["puertos"]], ult["clientes"] or []
inv = entra["inv"]
nombres, fijos = inv["nombres"], inv["fijos"]
aps = entra["aps"]
msjs = entra["mensajes"]
aps_piso = {k: v["piso"] for k, v in inv["aps"].items()}
pres = inv["presencia"]
ultima = {v["mac"]: v["ultima"] for v in h.vistos()}
for m in h.mac_puertos(): ultima[m["mac"]] = max(ultima.get(m["mac"], 0), m["ultima"])
fotos = [tiempo.foto(h, ts, ps, {}) for ts in entra["fotos"]]
print(json.dumps({
  "salud": salud_red.revisar(h, ps, aps, cl, ahora, nombres, fijos, msjs),
  "incidentes": incidentes.construir(h, msjs, ps, ahora, 7, nombres, fijos),
  "estadisticas": estadisticas.ultimos(h, 3, presencia=pres, hoy=datetime.date.fromtimestamp(ahora)),
  "proveedor": proveedor.resumen(h, ahora),
  "energia": energia.resumen(h, ahora, {}),
  "expediente": {m: expediente.armar(h, m, ahora, 7) for m in entra["expedientes"]},
  "fotos": fotos,
  "presencia": presencia.estado_actual(pres, cl, ps, ultima, aps_piso, ahora),
  "linea": presencia.linea_de_tiempo(presencia.unir(h.serie(pres[0]["mac"], ahora - 3600 * 36), [{"ts": x["ts"], "ap": "Estudio"} for x in h.serie_cable(pres[0]["mac"], ahora - 3600 * 36)]), aps_piso, ahora, 36),
  "mapa": mapa.construir(inv, cl, lambda mac: None),
}))`

func TestMismosHechosQueLaAppAnterior(t *testing.T) {
	b := preparar(t)
	canal, uso, est, no := 36, 60, 5, false
	_ = no
	aps := []lectura.AP{{Nombre: "Norte", MACRadio: "00:00:5e:00:53:20", Radios: []lectura.Radio{{Banda: "5 GHz", Canal: &canal, Encendido: true, UsoCanal: &uso, Estaciones: &est}}},
		{Nombre: "Sur", MACRadio: "00:00:5e:00:53:21", Radios: []lectura.Radio{{Banda: "5 GHz", Canal: &canal}}}}
	nombres, fijos, apsInv := map[string]string{}, map[string]any{}, map[string]any{}
	for _, e := range b.Inv.Vigentes() {
		nombres[e.MACs()[0]] = e.Nombre
		if e.Lugar != nil {
			l := map[string]any{"piso": e.Lugar.Piso, "x": e.Lugar.X, "y": e.Lugar.Y, "nombre": e.Nombre}
			fijos[e.MACs()[0]] = l
			if e.RolRed.AP != nil {
				apsInv[*e.RolRed.AP] = l
			}
		}
	}
	var apsPy []map[string]any
	for _, a := range aps {
		x := map[string]any{"nombre": a.Nombre, "mac_radio": a.MACRadio}
		var rad []map[string]any
		for _, r := range a.Radios {
			rad = append(rad, map[string]any{"banda": r.Banda, "canal": r.Canal, "encendido": r.Encendido, "uso_canal": r.UsoCanal, "estaciones": r.Estaciones})
		}
		x["radios"] = rad
		apsPy = append(apsPy, x)
	}
	fotos := []int64{b.t0 + 150*60, b.t0 + 201*60 - 5, b.t0 + 903*60, b.t0 + 1450*60 + 20, b.t0 + 2100*60, b.t0 + 2008*60}
	exp := []string{mac(1), mac(3), mac(14), mac(99)}
	var w struct {
		Salud []struct {
			Nivel, Regla, Objeto, Que, Revisar string
		}
		Incidentes []struct {
			Inicio                int64
			Fin                   *int64
			Causa, Titulo, Porque string
			Linea                 []struct {
				TS            int64
				Texto, Fuente string
			}
		}
		Estadisticas []struct {
			Fecha    string
			Max      int     `json:"max_clientes"`
			Hora     *string `json:"hora_max"`
			Nuevos   int
			Roamings int
			Caidas   int `json:"caidas_puertos"`
			Top      []struct {
				Puerto string
				Bytes  int64
			} `json:"top_puertos"`
			Presencia map[string]int `json:"presencia_min"`
		}
		Proveedor struct {
			Dias []struct {
				Fecha                    string
				Minutos, Proveedor, Casa    int
				Sin                      int `json:"sin_internet"`
				Disponibilidad           float64
				Latencia, Bajada, Subida *float64
			}
			Meses []struct {
				Mes            string
				Disponibilidad float64
			}
		}
		Energia struct {
			Watts, Kwh float64
			Horas      int
			Puertos    []struct {
				Puerto string
				Watts  float64
				Kwh    float64 `json:"kwh_mes"`
			}
		}
		Expediente map[string]*struct {
			Primera, Ultima int64
			Minutos         int
			Aps             []struct {
				Ap  string
				Min int
			}
			Bandas []struct {
				Banda string
				Min   int
			}
			Ssids                   []string
			Senal                   struct{ Min, Prom, Max *float64 }
			Hora                    []int `json:"por_hora"`
			Roamings, Desconexiones int
			Ips                     []string
		}
		Fotos []struct {
			Wifi     *int64 `json:"ts_wifi"`
			Clientes []struct {
				Mac, Ap string
				Rssi    int
			}
			Puertos []struct {
				Puerto, Estado string
				Mbps           int
				In             *int64 `json:"in_bps"`
				Out            *int64 `json:"out_bps"`
			}
		}
		Presencia []struct {
			Nombre, Donde string
			En            bool `json:"en_casa"`
			Piso          *string
			Visto         *int64
		}
		Linea []struct {
			Desde, Hasta int64
			En           bool `json:"en_casa"`
			Piso         *string
		}
		Mapa struct {
			Aps []struct {
				Nombre, Fuente string
				P0, N          float64
			}
			Clientes []struct {
				Mac  string
				D    float64  `json:"d_cm"`
				Min  float64  `json:"d_min_cm"`
				Max  float64  `json:"d_max_cm"`
				Real *float64 `json:"real_cm"`
			}
		}
	}
	ult := b.escena[len(b.escena)-1]
	msjs := mensajes(b.t0)
	paridad.Python(t, enPython, map[string]any{"escena": b.escena, "ahora": b.Hoy.Unix(), "mensajes": msjs, "aps": apsPy, "seguidos": []string{mac(1)}, "fotos": fotos, "expedientes": exp,
		"inv": map[string]any{"nombres": nombres, "fijos": fijos, "aps": apsInv, "presencia": []map[string]string{{"nombre": "Teléfono", "mac": mac(1)}}, "pisos": []string{}}}, &w)

	t.Run("salud", func(t *testing.T) {
		h, err := b.Salud(ctx, ult.Puertos, aps, ult.Clientes, msjs)
		if err != nil {
			t.Fatal(err)
		}
		var a, z []string
		for _, x := range h {
			if err := catalogo.Mismos(x.Textos, map[string]string{"que": x.Que, "revisar": x.Revisar}); err != nil {
				t.Error(err)
			}
			a = append(a, fmt.Sprint(x.Nivel, "|", x.Regla, "|", x.Objeto, "|", x.Que, "|", x.Revisar))
		}
		for _, x := range w.Salud {
			z = append(z, fmt.Sprint(x.Nivel, "|", x.Regla, "|", x.Objeto, "|", x.Que, "|", x.Revisar))
		}
		sort.Strings(a)
		sort.Strings(z)
		if len(a) < 8 || !reflect.DeepEqual(a, z) {
			t.Errorf("\n%v\n%v", a, z)
		}
	})
	t.Run("incidentes", func(t *testing.T) {
		l, err := b.Incidentes(ctx, 7, ult.Puertos, msjs, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(l) != len(w.Incidentes) || len(l) < 7 {
			t.Fatalf("%d y %d\n%+v", len(l), len(w.Incidentes), l)
		}
		for i, x := range l {
			y := w.Incidentes[i]
			if err := catalogo.Mismos(x.Textos, map[string]string{"titulo": x.Titulo, "porque": x.Porque}); err != nil {
				t.Error(err)
			}
			for _, r := range x.Linea {
				if err := catalogo.Mismos(r.Textos, map[string]string{"texto": r.Texto}); err != nil {
					t.Error(err)
				}
			}
			lin, _ := json.Marshal(x.Linea)
			lin2, _ := json.Marshal(y.Linea)
			if x.Inicio != y.Inicio || !reflect.DeepEqual(x.Fin, y.Fin) || x.Causa != y.Causa || x.Titulo != y.Titulo || x.Porque != y.Porque || !mismasLineas(lin, lin2) {
				t.Errorf("%+v\n%+v", x, y)
			}
		}
	})
	t.Run("estadísticas", func(t *testing.T) {
		l, err := b.Estadisticas(ctx, 3)
		if err != nil {
			t.Fatal(err)
		}
		for i, x := range l {
			y := w.Estadisticas[i]
			if x.Fecha != y.Fecha || x.MaxClientes != y.Max || !reflect.DeepEqual(x.HoraMax, y.Hora) || x.Nuevos != y.Nuevos || x.Saltos != y.Roamings || x.CaidasPuertos != y.Caidas || len(x.Top) != len(y.Top) {
				t.Errorf("%+v\n%+v", x, y)
			}
			for j := range x.Top {
				if x.Top[j].Puerto != y.Top[j].Puerto || x.Top[j].Bytes != y.Top[j].Bytes {
					t.Error(x.Top[j], y.Top[j])
				}
			}
			for n, m := range y.Presencia {
				if d := x.PresenciaMin[n] - m; d < -2 || d > 2 {
					t.Error(n, x.PresenciaMin[n], m)
				}
			}
		}
	})
	t.Run("proveedor", func(t *testing.T) {
		dias, meses, err := b.Proveedor(ctx)
		if err != nil || len(dias) != len(w.Proveedor.Dias) || len(meses) != len(w.Proveedor.Meses) {
			t.Fatal(len(dias), len(w.Proveedor.Dias), len(meses), err)
		}
		for i, x := range dias {
			y := w.Proveedor.Dias[i]
			if x.Nombre != y.Fecha || x.Minutos != y.Minutos || x.SinInternet != y.Sin || x.PorProveedor != y.Proveedor || x.EnCasa != y.Casa || x.Disponibilidad != y.Disponibilidad ||
				!reflect.DeepEqual(x.Latencia, y.Latencia) || !reflect.DeepEqual(x.Bajada, y.Bajada) || !reflect.DeepEqual(x.Subida, y.Subida) {
				t.Errorf("%+v\n%+v", x, y)
			}
		}
		for i, x := range meses {
			if y := w.Proveedor.Meses[i]; x.Nombre != y.Mes || math.Abs(x.Disponibilidad-y.Disponibilidad) > .3 {
				t.Errorf("%+v\n%+v", x, y)
			}
		}
	})
	t.Run("energía", func(t *testing.T) {
		total, horas, l, _, err := b.Energia(ctx, ult.Puertos)
		if err != nil || total.Watts != w.Energia.Watts || horas != w.Energia.Horas || len(l) != len(w.Energia.Puertos) {
			t.Fatal(total, horas, w.Energia, err)
		}
		for i, x := range l {
			if y := w.Energia.Puertos[i]; x.Puerto != y.Puerto || x.Watts != y.Watts || x.KWhMes != y.Kwh {
				t.Error(x, y)
			}
		}
	})
	t.Run("expediente", func(t *testing.T) {
		for _, m := range exp {
			e := b.Inv.DeMAC(m)
			if e == nil {
				e = &inventario.Equipo{Interfaces: []inventario.Interfaz{{MAC: &m}}}
			}
			x, err := b.Expediente(ctx, e.MACs(), 7)
			y := w.Expediente[m]
			if err != nil || (x == nil) != (y == nil) {
				t.Fatal(m, x, y, err)
			}
			if x == nil {
				continue
			}
			ap, ba := map[string]int{}, map[string]int{}
			for _, a := range y.Aps {
				ap[a.Ap] = a.Min
			}
			for _, a := range y.Bandas {
				ba[a.Banda] = a.Min
			}
			if x.Primera != y.Primera || x.Ultima != y.Ultima || x.Minutos != y.Minutos || !reflect.DeepEqual(x.PorAP, ap) || !reflect.DeepEqual(x.PorBanda, ba) ||
				!reflect.DeepEqual(x.SSIDs, y.Ssids) || !reflect.DeepEqual(x.IPs, y.Ips) || x.Saltos != y.Roamings || x.Salidas != y.Desconexiones || !reflect.DeepEqual(x.PorHora[:], y.Hora) {
				t.Errorf("%s\n%+v\n%+v", m, x, y)
			}
			if x.Senal == nil || x.Senal.Min != *y.Senal.Min || x.Senal.Prom != *y.Senal.Prom || x.Senal.Max != *y.Senal.Max {
				t.Errorf("%s %+v %+v", m, x.Senal, y.Senal)
			}
		}
	})
	t.Run("máquina del tiempo", func(t *testing.T) {
		for i, ts := range fotos {
			c, cuando, p, err := b.Foto(ctx, ts, ult.Puertos)
			y := w.Fotos[i]
			if err != nil || len(c) != len(y.Clientes) || (cuando == 0) != (y.Wifi == nil) {
				t.Fatal(i, len(c), len(y.Clientes), err)
			}
			for _, x := range c {
				if !slices.ContainsFunc(y.Clientes, func(z struct {
					Mac, Ap string
					Rssi    int
				}) bool {
					return z.Mac == x.MAC && z.Ap == x.AP && z.Rssi == x.RSSI
				}) {
					t.Error(i, x)
				}
			}
			for j, x := range p {
				z := y.Puertos[j]
				if x.Puerto != z.Puerto || x.Estado != z.Estado || x.Mbps != z.Mbps || !reflect.DeepEqual(x.Entrada, z.In) || !reflect.DeepEqual(x.Salida, z.Out) {
					t.Errorf("%d %+v %+v", i, x, z)
				}
			}
		}
	})
	t.Run("presencia", func(t *testing.T) {
		p := b.Presencia(ult.Clientes, ult.Puertos)
		for i, x := range p {
			y := w.Presencia[i]
			if x.Equipo.Nombre != y.Nombre || x.EnCasa != y.En || x.Donde != y.Donde || !reflect.DeepEqual(x.Piso, y.Piso) || !reflect.DeepEqual(x.Vista, y.Visto) {
				t.Errorf("%+v %+v", x, y)
			}
		}
		l, err := b.LineaPresencia(ctx, b.Inv.DeMAC(mac(1)), 36)
		if err != nil || len(l) != len(w.Linea) {
			t.Fatalf("%v\n%+v\n%+v", err, l, w.Linea)
		}
		for i, x := range l {
			y := w.Linea[i]
			if x.EnCasa != y.En || !reflect.DeepEqual(x.Piso, y.Piso) || x.Desde-y.Desde > 120 || y.Desde-x.Desde > 120 || x.Hasta-y.Hasta > 120 || y.Hasta-x.Hasta > 120 {
				t.Errorf("%d %+v %+v", i, x, y)
			}
		}
	})
	t.Run("mapa", func(t *testing.T) {
		a, an := wifi.Mapa(b.Inv, ult.Clientes, func(c lectura.Cliente) float64 { return float64(c.RSSI) })
		if len(a) != len(w.Mapa.Aps) || len(an) != len(w.Mapa.Clientes) {
			t.Fatal(a, w.Mapa)
		}
		for _, x := range a {
			for _, y := range w.Mapa.Aps {
				f := y.Fuente
				if f == "típica" {
					f = "tipica"
				}
				if x.AP == y.Nombre && (x.P0 != y.P0 || x.N != y.N || x.Fuente != f) {
					t.Errorf("%+v %+v", x, y)
				}
			}
		}
		for i, x := range an {
			if y := w.Mapa.Clientes[i]; x.MAC != y.Mac || x.D != y.D || x.DMin != y.Min || x.DMax != y.Max || !reflect.DeepEqual(x.Real, y.Real) {
				t.Errorf("%+v %+v", x, y)
			}
		}
	})
}

func mismasLineas(a, b []byte) bool {
	var x, y []map[string]any
	json.Unmarshal(a, &x)
	json.Unmarshal(b, &y)
	if len(x) != len(y) {
		return false
	}
	f := func(l []map[string]any) (r []string) {
		for _, m := range l {
			t := m["TS"]
			if t == nil {
				t = m["ts"]
			}
			texto, fuente := m["Texto"], m["Fuente"]
			r = append(r, fmt.Sprint(t, texto, fuente))
		}
		sort.Strings(r)
		return
	}
	return reflect.DeepEqual(f(x), f(y))
}

// Una caída importada de HA, de cuando aquí no se medía, cuenta en Proveedor igual que en internet; y una medida y guardada no cuenta dos veces.
func TestProveedorCuentaLasCaidasGuardadas(t *testing.T) {
	zona, _ := time.LoadLocation("Etc/GMT+6")
	ahora := time.Date(2026, 6, 10, 12, 0, 0, 0, zona)
	reloj := func() time.Time { return ahora }
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "s.db"), migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	s, err := series.Abrir(ctx, b, reloj, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	en := func(d, h, m int) int64 { return time.Date(2026, 6, d, h, m, 0, 0, zona).Unix() }
	for ts := en(9, 0, 0); ts < en(10, 0, 0); ts += 60 { // ayer: medido, con 10 min caído que también se guardaron
		v := 1.0
		if ts >= en(9, 5, 0) && ts < en(9, 5, 10) {
			v = 0
		}
		if err := s.Metricas(ts, map[string]float64{"net.internet": v, "net.proveedor_falla": 1 - v}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []series.Caida{{Inicio: en(9, 5, 0), Fin: en(9, 5, 10)}, {Inicio: en(9, 8, 0), Fin: en(9, 8, 5)}, {Inicio: en(4, 10, 0), Fin: en(4, 10, 24)}, {Inicio: en(2, 23, 50), Fin: en(3, 0, 20)}} {
		s.PonerCaida(c)
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Mantener(ctx, true); err != nil {
		t.Fatal(err)
	}
	dias, meses, err := Base{S: s, Zona: zona, Hoy: ahora}.Proveedor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// ayer: 10 medidos (y guardados) y 5 que HA vio y la medición no
	quiero := map[string][4]int{"2026-06-09": {1440, 15, 15, 0}, "2026-06-04": {1440, 24, 24, 0}, "2026-06-03": {1440, 20, 20, 0}, "2026-06-02": {1440, 10, 10, 0}}
	for _, p := range dias {
		if w := quiero[p.Nombre]; w != [4]int{p.Minutos, p.SinInternet, p.PorProveedor, p.EnCasa} {
			t.Errorf("%+v", p)
		}
		delete(quiero, p.Nombre)
	}
	if len(quiero) != 0 {
		t.Error("faltan", quiero)
	}
	if len(meses) != 1 || meses[0].SinInternet != 69 || meses[0].PorProveedor != 69 || meses[0].Minutos != 4*1440 || meses[0].Disponibilidad < 98.7 || meses[0].Disponibilidad > 98.9 {
		t.Errorf("%+v", meses)
	}
}
