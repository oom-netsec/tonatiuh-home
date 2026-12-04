package cisco

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/paridad"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

var ctx = context.Background()

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

func agente(t *testing.T) (*agentefalso.Agente, *snmp.Cliente) {
	v := map[string]any{}
	pon := func(tabla, suf string, x any) {
		oid := rapidas[tabla]
		if oid == "" {
			oid = lentas[tabla]
		}
		v[oid+"."+suf] = x
	}
	pon("nombre", "1", "Vl1")
	for i, e := range [][3]int{{1, 1, 1000}, {1, 2, 10}, {2, 2, 10}} { // admin, oper, mbps
		idx := fmt.Sprint(10101 + i)
		pon("nombre", idx, fmt.Sprintf("Gi0/%d", i+1))
		pon("descripcion", idx, "puerto ejemplo")
		pon("admin", idx, e[0])
		pon("oper", idx, e[1])
		pon("mbps", idx, e[2])
		pon("duplex", idx, 3)
		pon("vlan", idx, 1)
		pon("troncal", idx, 2)
		pon("cambio", idx, 5000)
		for _, k := range []string{"in_oct", "out_oct", "in_err", "out_desc"} {
			pon(k, idx, int64(1000))
		}
		pon("puente_if", fmt.Sprint(i+1), 10101+i)
	}
	pon("arranque", "0", int64(100000))
	pon("fdb_puerto", "2.0.94.0.0.9", 1)
	pon("fdb_estado", "2.0.94.0.0.9", 3)
	pon("fdb_puerto", "2.0.94.0.0.8", 1)
	pon("fdb_estado", "2.0.94.0.0.8", 4) // propia del switch: no cuenta
	pon("arp", "1.192.0.2.9", "\x02\x00\x5e\x00\x00\x09")
	pon("cdp_id", "10102.7", "NORTE")
	pon("cdp_puerto", "10102.7", "GigabitEthernet0")
	pon("cdp_plataforma", "10102.7", "EJ")
	pon("poe_estado", "1.1", 3)
	pon("poe_clase", "1.1", 5)
	pon("poe_mw", "1.1", 13449)
	pon("poe_presupuesto", "1", 240)
	pon("poe_usado", "1", 38)
	pon("temperatura", "1004", 52)
	pon("cpu", "1", 24)
	pon("stp", "0", 7)
	for _, n := range []int{1, 10, 1002} {
		pon("vlans", fmt.Sprintf("1.%d", n), 1)
	}
	a := agentefalso.Nuevo(t, v)
	c, err := snmp.Nuevo(snmp.Config{Host: "127.0.0.1", Puerto: a.Puerto, Usuario: agentefalso.Usuario, Auth: agentefalso.Auth, Priv: agentefalso.Priv, Espera: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Cerrar)
	return a, c
}

func TestSwitchPorSNMP(t *testing.T) {
	a, c := agente(t)
	ahora := time.Unix(1_800_000_000, 0)
	s := NuevoSwitch(c, func() time.Time { return ahora })
	s.Host = "192.0.2.2"
	x, err := s.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(lectura.DatosSwitch)
	if d.Host != "192.0.2.2" { // con ella, el núcleo sabe qué equipo del inventario es cada switch (1.12)
		t.Error(d.Host)
	}
	p := d.Puertos[0]
	if len(d.Puertos) != 3 || p.Estado != "arriba" || p.EntradaBps != nil || p.PoE.Watts != 13.4 || p.PoE.Clase != 4 || *p.CambioHaceS != 950 ||
		!reflect.DeepEqual(p.MACs, []lectura.MACPuerto{{MAC: mac(9), IP: "192.0.2.9"}}) {
		t.Fatalf("%+v", p)
	}
	if d.Puertos[1].Estado != "abajo" || d.Puertos[1].Mbps != 0 || d.Puertos[1].Vecino.Nombre != "NORTE" || d.Puertos[2].Estado != "apagado" || d.Puertos[2].PoE != nil {
		t.Fatalf("%+v", d.Puertos)
	}
	if !reflect.DeepEqual(d.VLANs, []int{1, 10}) || *d.STPCambios != 7 || *d.Temperatura != 52 || *d.EncendidoS != 1000 {
		t.Fatalf("%+v", d)
	}
	a.Poner(rapidas["in_oct"]+".10101", int64(1000+75_000))
	a.Poner(rapidas["in_err"]+".10101", int64(1003))
	a.Poner(lentas["descripcion"]+".10101", "otra") // dentro del minuto no se relee
	ahora = ahora.Add(10 * time.Second)
	x, err = s.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	if p = x.(lectura.DatosSwitch).Puertos[0]; *p.EntradaBps != 60_000 || *p.Errores != 3 || p.Segundos != 10 || p.Descripcion != "puerto ejemplo" {
		t.Fatalf("%+v", p)
	}
	a.Poner(rapidas["in_oct"]+".10101", int64(5)) // el switch reinició sus contadores
	ahora = ahora.Add(60 * time.Second)
	x, _ = s.Leer(ctx, lectura.Ordenes{})
	if p = x.(lectura.DatosSwitch).Puertos[0]; p.EntradaBps != nil || p.Descripcion != "otra" {
		t.Fatalf("%+v", p)
	}
	a.Mudo(true)
	if _, err := s.Leer(ctx, lectura.Ordenes{}); err == nil {
		t.Fatal("un switch mudo no es un switch sin puertos")
	}
}

func TestSwitchIgualQueLaAppAnterior(t *testing.T) {
	var crudo map[string]map[string]any
	paridad.Datos(t, "switch.json", &crudo)
	var w struct {
		Puertos []struct {
			Puerto      string
			Estado      string
			Mbps        int
			Duplex      string
			Vlan        *int
			Troncal     bool
			Descripcion string
			Cambio      *int64 `json:"cambio_hace_s"`
			Poe         *lectura.PoE
			Vecino      *lectura.VecinoCDP
			Macs        []lectura.MACPuerto
			In          *int64 `json:"in_bps"`
			Out         *int64 `json:"out_bps"`
		}
		Total struct {
			Temperatura *float64
			Cpu         *float64 `json:"cpu_5min"`
			Usado       *float64 `json:"poe_usado_w"`
			Vlans       []int
			Arp         []struct{ Ip, Mac string }
		}
	}
	paridad.Python(t, `
from catalyst import switch
entra["arp"] = dict(sorted(entra["arp"].items(), key=lambda k: [int(x) for x in k[0].split(".")]))  # como lo recorre el switch
p0, _ = switch.traducir(entra, {})
prev = {k: {a: b - 1000 for a, b in v.items()} for k, v in switch.contadores(p0).items()}
p, t = switch.traducir(entra, {}, prev, 60)
print(json.dumps({"puertos": switch.publico(p), "total": t}))`, crudo, &w)
	c := tablas{}
	for k, m := range crudo {
		c[k] = map[string]snmp.Valor{}
		for suf, x := range m {
			switch v := x.(type) {
			case float64:
				c[k][suf] = snmp.Valor{Num: int64(v), EsNum: true}
			case string:
				if k == "arp" {
					b, _ := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(v), " ", ""))
					v = string(b)
				}
				c[k][suf] = snmp.Valor{Texto: v}
			}
		}
	}
	_, cont := traducir(c, nil, 0)
	for k, x := range cont {
		cont[k] = contadores{x.entrada - 1000, x.salida - 1000, x.errores - 1000, x.descartes - 1000}
	}
	d, _ := traducir(c, cont, 60)
	deMAC := map[string]bool{}
	for _, a := range w.Total.Arp {
		deMAC[a.Mac] = true
	}
	if len(d.Puertos) != len(w.Puertos) || len(d.ARP) != len(deMAC) {
		t.Fatal(len(d.Puertos), len(w.Puertos))
	}
	for i, p := range d.Puertos {
		x := w.Puertos[i]
		if p.Puerto != x.Puerto || p.Estado != x.Estado || p.Mbps != x.Mbps || p.Duplex != x.Duplex || !reflect.DeepEqual(p.VLAN, x.Vlan) || p.Troncal != x.Troncal ||
			p.Descripcion != x.Descripcion || !reflect.DeepEqual(p.CambioHaceS, x.Cambio) || !reflect.DeepEqual(p.PoE, x.Poe) || !reflect.DeepEqual(p.Vecino, x.Vecino) ||
			len(p.MACs) != len(x.Macs) || !reflect.DeepEqual(p.EntradaBps, x.In) || !reflect.DeepEqual(p.SalidaBps, x.Out) {
			t.Errorf("%s:\n%+v\n%+v", p.Puerto, p, x)
		}
		for j := range p.MACs {
			if p.MACs[j] != x.Macs[j] {
				t.Errorf("%s: MAC %d distinta (%s, %s)", p.Puerto, j, p.MACs[j].IP, x.Macs[j].IP)
			}
		}
	}
	if !reflect.DeepEqual(d.Temperatura, w.Total.Temperatura) || !reflect.DeepEqual(d.CPU, w.Total.Cpu) || !reflect.DeepEqual(d.PoEUsadoW, w.Total.Usado) || !reflect.DeepEqual(d.VLANs, append([]int{}, w.Total.Vlans...)) {
		t.Errorf("totales distintos")
	}
}

func ewcFalso(t *testing.T, rutas map[string]string) (*EWC, *[]string) {
	t.Helper()
	pedidas := &[]string{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		if r.Method != http.MethodGet || u != "lector" || p != "secreta" {
			w.WriteHeader(401)
			return
		}
		*pedidas = append(*pedidas, r.URL.String())
		if v, hay := rutas["extras"]; hay && strings.Contains(r.URL.RawQuery, "policy-data") { // la consulta aparte (1.17)
			if v == "" {
				w.WriteHeader(400)
				return
			}
			if v == "lenta" {
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return
			}
			w.Write([]byte(v))
			return
		}
		for k, v := range rutas {
			if strings.HasSuffix(r.URL.Path, k) {
				if v == "" {
					w.WriteHeader(204)
					return
				}
				w.Write([]byte(v))
				return
			}
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(s.Close)
	h := sha256.Sum256(s.Certificate().Raw)
	e, err := NuevoEWC(s.URL+"/restconf/data/", "lector", "secreta", hex.EncodeToString(h[:]))
	if err != nil {
		t.Fatal(err)
	}
	return e, pedidas
}

func TestEWCIgualQueLaAppAnterior(t *testing.T) {
	var crudo map[string]json.RawMessage
	paridad.Datos(t, "ewc.json", &crudo)
	rutas := map[string]string{}
	for k, v := range crudo {
		rutas[consultas[k][0]] = string(v)
	}
	e, pedidas := ewcFalso(t, rutas)
	x, err := e.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	if len(*pedidas) != 7 || // las cuatro de siempre, la aparte del cliente (1.17) y las dos de versión
		!strings.Contains(strings.Join(*pedidas, ""), "fields=common-oper-data(client-mac;ap-name)") {
		t.Fatal(*pedidas)
	}
	var w struct {
		Clientes []lectura.Cliente
		Aps      []struct {
			Nombre, Ip, Modelo string
			MAC                string `json:"mac_radio"`
			Radios             []struct {
				Banda        string
				Canal, Ancho *int
				Encendido    bool
				Uso          *int `json:"uso_canal"`
				Estaciones   *int
			}
		}
	}
	paridad.Python(t, `
from catalyst import ewc
c = ewc.clientes(entra, {})
for x in c: x["desde"] = x["desde"] or None
print(json.dumps({"clientes": c, "aps": ewc.aps(entra, c)}))`, crudo, &w)
	d := x.(lectura.DatosWiFi)
	if !reflect.DeepEqual(normal(d.Clientes), normal(w.Clientes)) {
		t.Errorf("clientes distintos: %d y %d", len(d.Clientes), len(w.Clientes))
	}
	if len(d.APs) != len(w.Aps) {
		t.Fatal(len(d.APs), len(w.Aps))
	}
	for i, a := range d.APs {
		b := w.Aps[i]
		if a.Nombre != b.Nombre || a.IP != b.Ip || a.Modelo != b.Modelo || a.MACRadio != b.MAC || len(a.Radios) != len(b.Radios) {
			t.Errorf("%+v\n%+v", a, b)
			continue
		}
		for j, r := range a.Radios {
			q := b.Radios[j]
			if !reflect.DeepEqual(r, lectura.Radio{Banda: q.Banda, Canal: q.Canal, AnchoMHz: q.Ancho, Encendido: q.Encendido, UsoCanal: q.Uso, Estaciones: q.Estaciones}) {
				t.Errorf("%s: radio %d", a.Nombre, j)
			}
		}
	}
}

func normal(c []lectura.Cliente) []lectura.Cliente {
	for i := range c {
		if c[i].Desde != nil {
			u := c[i].Desde.UTC()
			c[i].Desde = &u
		}
		c[i].Protocolo, c[i].Flujos, c[i].VLAN, c[i].Autenticacion = "", nil, nil, "" // 1.17: la app anterior no los tenía
	}
	return c
}

func TestEWCCasosRaros(t *testing.T) {
	aps := `{"x:capwap-data":[{"wtp-mac":"00:00:5e:00:53:01","name":"NORTE","ip-addr":"192.0.2.4"}]}`
	vacio := map[string]string{"client-oper-data": "", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""}
	e, _ := ewcFalso(t, vacio)
	x, err := e.Leer(ctx, lectura.Ordenes{})
	if err != nil || len(x.(lectura.DatosWiFi).Clientes) != 0 || x.(lectura.DatosWiFi).APs[0].Nombre != "Norte" {
		t.Fatalf("cero clientes es una lectura válida: %+v %v", x, err)
	}
	for nombre, rutas := range map[string]map[string]string{
		"sin APs": {"client-oper-data": "", "capwap-data": "", "radio-oper-data": "", "rrm-measurement": ""},
		"404":     {"client-oper-data": ""}, "no es JSON": {"client-oper-data": "<html>", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""},
	} {
		e, _ := ewcFalso(t, rutas)
		if _, err := e.Leer(ctx, lectura.Ordenes{}); err == nil || strings.Contains(err.Error(), "secreta") {
			t.Fatal(nombre, err)
		}
	}
	e, _ = ewcFalso(t, map[string]string{"client-oper-data": `{"x:client-oper-data":{"common-oper-data":[{"client-mac":"00:00:5E:00:53:09","ap-name":"SUR"}],
		"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","most-recent-rssi":-50,"speed":"866"}],"sisf-db-mac":[{"mac-addr":"00:00:5E:00:53:09","ipv4-binding":{"ip-key":{"ip-addr":"192.0.2.9"}}}]}}`,
		"capwap-data": aps, "radio-oper-data": "", "rrm-measurement": "", "rogue-data": `{"x:rogue-data":[{"rogue-address":"00:00:5e:00:53:01","last-channel":6,"max-detected-rssi":-60,"ap-name-max-rssi":"NORTE"},{"rogue-address":"00:00:5e:00:53:02"}]}`})
	x, err = e.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	if c := x.(lectura.DatosWiFi).Clientes[0]; c.MAC != mac(9) || c.Mbps != 866 || c.IP != "192.0.2.9" || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	v, err := e.Vecinos(ctx, lectura.Ordenes{})
	if err != nil || len(v.([]lectura.Vecino)) != 1 || v.([]lectura.Vecino)[0].Banda != "2.4 GHz" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestEWCSoloSuCertificado(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	e, err := NuevoEWC(s.URL, "lector", "secreta", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Leer(ctx, lectura.Ordenes{}); err == nil || !strings.Contains(err.Error(), "certificado") {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"http://192.0.2.1", strings.Repeat("ab", 32)}, {"https://192.0.2.1", ""}} {
		if _, err := NuevoEWC(m[0], "l", "s", m[1]); err == nil {
			t.Fatal(m)
		}
	}
}

func TestConfigEWC(t *testing.T) {
	rutas := map[string]string{}
	for _, m := range Modelos {
		rutas[m] = `{"` + m + `":{"b":1,"a":2}}`
	}
	e, _ := ewcFalso(t, rutas)
	d, err := e.Config(ctx)
	if err != nil || strings.Count(string(d), "native:native") != 2 || strings.Index(string(d), `"a": 2`) > strings.Index(string(d), `"b": 1`) {
		t.Fatal(string(d), err)
	}
	delete(rutas, Modelos[3])
	if _, err := e.Config(ctx); err == nil {
		t.Fatal("un modelo faltante no es una config completa")
	}
}

// Una MAC con varias IP: se mandan todas, para que elija quien sabe cuál debe tener.
func TestVariasIPsEnUnaMAC(t *testing.T) {
	m := snmp.Valor{Texto: "\x02\x00\x5e\x00\x00\x09"}
	d, _ := traducir(tablas{"arp": {"1.192.0.2.7": m, "1.192.0.2.155": m, "1.192.0.2.9": {Texto: "\x02\x00\x5e\x00\x00\x0a"}}}, nil, 0)
	if l := d.IPs["00:00:5e:00:53:09"]; len(d.IPs) != 1 || !slices.Contains(l, "192.0.2.7") || !slices.Contains(l, "192.0.2.155") || d.ARP["00:00:5e:00:53:09"] != "192.0.2.155" {
		t.Fatal(d.IPs, d.ARP)
	}
}

// 1.17: protocolo (de ewlc-ms-phy-type, en la misma consulta), y aparte flujos espaciales, VLAN y autenticación. Si la consulta aparte
// falla (un campo que esa versión no conoce), esos quedan vacíos y los clientes se leen igual.
func TestEWCDatosDelCliente(t *testing.T) {
	aps := `{"x:capwap-data":[{"wtp-mac":"00:00:5e:00:53:01","name":"NORTE","ip-addr":"192.0.2.4"}]}`
	principal := `{"x:client-oper-data":{"common-oper-data":[{"client-mac":"00:00:5E:00:53:09","ap-name":"SUR"}],
		"dot11-oper-data":[{"ms-mac-address":"00:00:5E:00:53:09","current-channel":36,"vap-ssid":"casa","ewlc-ms-phy-type":"client-dot11ax-5ghz-prot"}],
		"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","most-recent-rssi":-50,"speed":"866"}]}}`
	extras := `{"x:client-oper-data":{"traffic-stats":[{"ms-mac-address":"00:00:5E:00:53:09","spatial-stream":2}],
		"policy-data":[{"mac":"00:00:5E:00:53:09","res-vlan-id":10}],
		"dot11-oper-data":[{"ms-mac-address":"00:00:5E:00:53:09","ms-wifi":{"wpa-version":"wpa2","auth-key-mgmt":"dot11-akm-psk"}}]}}`
	e, _ := ewcFalso(t, map[string]string{"client-oper-data": principal, "extras": extras, "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	x, err := e.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	c := x.(lectura.DatosWiFi).Clientes[0]
	if c.Protocolo != "802.11ax" || c.Flujos == nil || *c.Flujos != 2 || c.VLAN == nil || *c.VLAN != 10 || c.Autenticacion != "WPA2-PSK" {
		t.Fatalf("%+v", c)
	}
	e, _ = ewcFalso(t, map[string]string{"client-oper-data": principal, "extras": "", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	if x, err = e.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal("la consulta aparte tumbó la lectura:", err)
	}
	if c := x.(lectura.DatosWiFi).Clientes[0]; c.Protocolo != "802.11ax" || c.Flujos != nil || c.VLAN != nil || c.Autenticacion != "" || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	e, _ = ewcFalso(t, map[string]string{"client-oper-data": principal, "extras": "lenta", "capwap-data": aps, "radio-oper-data": "", "rrm-measurement": ""})
	e.plazoExtras = 100 * time.Millisecond // revisión de 1.17: la aparte lleva su propio plazo (15 s); si tarda, solo ella queda nula
	inicio := time.Now()
	if x, err = e.Leer(ctx, lectura.Ordenes{}); err != nil || time.Since(inicio) > 3*time.Second {
		t.Fatal("la consulta lenta tumbó o detuvo la lectura:", err, time.Since(inicio))
	}
	if c := x.(lectura.DatosWiFi).Clientes[0]; c.Flujos != nil || c.RSSI != -50 {
		t.Fatalf("%+v", c)
	}
	if n, _ := NuevoEWC("https://192.0.2.1", "u", "c", strings.Repeat("ab", 32)); n.plazoExtras != 15*time.Second {
		t.Fatal(n.plazoExtras)
	}
}
