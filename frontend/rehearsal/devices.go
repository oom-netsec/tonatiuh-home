// equipos: los aparatos de mentira del ensayo con los servicios de verdad. SNMPv3, RESTCONF, MQTT, IPP, GitHub, UPnP, go2rtc, TFTP y la nube de Bambu.
// No vive en backend/: se compila con -overlay (real.sh) para poder usar sus equipos simulados sin tocarlo. Solo dentro de la red aislada de real.sh.
// Mandos en 127.0.0.1:9100: POST /bambu (parcial), /luz/{si,niega,muda}, /identidad/{buena,mala}, /portada/{N}, /puerto/{n}/{1,2}.
package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/mqtt/brokerfalso"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

const serie = "ENSAYO0000001"

func no(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func escucha(dir string) net.Listener {
	l, err := net.Listen("tcp", dir)
	no(err)
	return l
}

func servir(dir string, f http.HandlerFunc) { l := escucha(dir); go func() { no(http.Serve(l, f)) }() }

// certificado propio: de él salen el del EWC (por huella) y los de la nube (por la CA que se le da a los dos servicios).
func certificado(nombres ...string) (tls.Certificate, []byte) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	no(err)
	p := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "ensayo"}, DNSNames: nombres, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	d, err := x509.CreateCertificate(rand.Reader, p, p, &k.PublicKey, k)
	no(err)
	return tls.Certificate{Certificate: [][]byte{d}, PrivateKey: k}, d
}

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

// control: lo que una prueba le cambia al switch.
var control struct {
	mu      sync.Mutex
	corta   bool
	renglon string
}

// tftp hace de switch que manda su configuración.
func tftp(servidor, archivo string, datos []byte) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	a := &net.UDPAddr{IP: net.ParseIP(servidor), Port: 69}
	_, _ = c.WriteToUDP(append([]byte{0, 2}, archivo+"\x00octet\x00"...), a)
	b := make([]byte, 600)
	for n := 0; ; n++ {
		k, de, err := c.ReadFromUDP(b)
		if err != nil || k < 4 || b[1] != 4 || n*512 > len(datos) {
			return
		}
		parte := datos[n*512 : min(len(datos), (n+1)*512)]
		_, _ = c.WriteToUDP(append(binary.BigEndian.AppendUint16([]byte{0, 3}, uint16(n+1)), parte...), de)
	}
}

func elSwitch() *agentefalso.Agente {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(8640000), ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.1": 1, ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.10": 1, ".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": 20, ".1.3.6.1.4.1.9.9.13.1.3.1.3.1004": 50,
		".1.3.6.1.2.1.105.1.3.1.1.2.1": 240, ".1.3.6.1.2.1.105.1.3.1.1.4.1": 31, ".1.3.6.1.2.1.17.2.4.0": int64(4)}
	for n := 1; n <= 16; n++ {
		i, arriba := fmt.Sprint(10100+n), 1
		if n == 14 {
			arriba = 2
		}
		v[".1.3.6.1.2.1.31.1.1.1.1."+i] = fmt.Sprintf("Gi0/%d", n)
		v[".1.3.6.1.2.1.31.1.1.1.18."+i] = []string{"puerto ejemplo", ""}[n%2]
		v[".1.3.6.1.2.1.2.2.1.7."+i], v[".1.3.6.1.2.1.2.2.1.8."+i] = 1, arriba
		v[".1.3.6.1.2.1.31.1.1.1.15."+i], v[".1.3.6.1.2.1.10.7.2.1.19."+i] = 1000, 3
		for _, o := range []string{"31.1.1.1.6", "31.1.1.1.10", "2.2.1.14", "2.2.1.19", "2.2.1.9"} {
			v[".1.3.6.1.2.1."+o+"."+i] = int64(1000)
		}
		if n <= 8 {
			p := fmt.Sprintf("1.%d", n)
			v[".1.3.6.1.2.1.105.1.1.1.6."+p], v[".1.3.6.1.2.1.105.1.1.1.3."+p] = 3, 1
			v[".1.3.6.1.2.1.105.1.1.1.10."+p], v[".1.3.6.1.4.1.9.9.402.1.2.1.9."+p] = 4, 6400
		}
		v[fmt.Sprintf(".1.3.6.1.2.1.17.1.4.1.2.%d", n)] = 10100 + n
		v[".1.3.6.1.4.1.9.9.68.1.2.2.1.2."+i] = 1
	}
	for m, p := range map[int]int{1: 1, 4: 4, 0x10: 8, 0x71: 5, 0x50: 9, 0x51: 10, 0x99: 11, 0x52: 12, 0x53: 13, 0x54: 13, 0x55: 13} { // MAC → puerto
		v[fmt.Sprintf(".1.3.6.1.2.1.17.4.3.1.2.0.0.94.0.83.%d", m)], v[fmt.Sprintf(".1.3.6.1.2.1.17.4.3.1.3.0.0.94.0.83.%d", m)] = p, 3
		ip := m // 00:00:5e:00:53:71 ↔ 192.0.2.71
		if x, err := strconv.Atoi(fmt.Sprintf("%x", m)); err == nil {
			ip = x
		}
		v[fmt.Sprintf(".1.3.6.1.2.1.4.22.1.2.1.192.0.2.%d", ip)] = string([]byte{0, 0, 0x5e, 0, 0x53, byte(m)})
	}
	a, _, err := agentefalso.Abrir(v)
	no(err)
	vuelta := 0
	a.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		control.mu.Lock()
		corta, renglon := control.corta, control.renglon
		control.mu.Unlock()
		if p, hay := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.105.1.1.1.3.1."); hay && corta { // al quitarle la energía se cae; al regresarla, vuelve
			v[".1.3.6.1.2.1.2.2.1.8.1010"+p] = e.Valor
		}
		if p, hay := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); hay {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Valor
		}
		if i, hay := strings.CutPrefix(e.OID, ".1.3.6.1.4.1.9.9.390.1.2.1.1.1."); hay && e.Valor == 1 { // prueba de cable: el tercer par, abierto
			v[".1.3.6.1.4.1.9.9.390.1.2.1.1.2."+i], v[".1.3.6.1.4.1.9.9.390.1.2.1.1.4."+i] = 1, 1
			for p := 1; p <= 4; p++ {
				estado := 2
				if p == 3 {
					estado = 5
				}
				for c, x := range map[int]int{3: 12, 5: 7, 7: 2, 8: estado} {
					v[fmt.Sprintf(".1.3.6.1.4.1.9.9.390.1.2.2.1.%d.%s.%d", c, i, p)] = x
				}
			}
		}
		const copia = ".1.3.6.1.4.1.9.9.96.1.1.1.1."
		if f, hay := strings.CutPrefix(e.OID, copia+"14."); hay && e.Valor == 4 {
			v[copia+"10."+f] = 3
			if s, es := v[copia+"5."+f].(agentefalso.IP); es {
				vuelta++
				archivo, _ := v[copia+"6."+f].(string)
				go tftp(string(s), archivo, fmt.Appendf(nil, "! ensayo\nversion 15.2\nhostname SWITCH-ENSAYO\n!\ninterface GigabitEthernet0/9\n description vuelta %d\n%s!\ninterface GigabitEthernet0/4\n description puerto ejemplo\n!\nend\n", vuelta, renglon))
			}
		}
		return false, nil
	})
	go func() { // tráfico
		for i := int64(1); ; i++ {
			time.Sleep(2 * time.Second)
			for n := 1; n <= 13; n++ {
				a.Poner(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.6.%d", 10100+n), 1000+i*int64(n)*250000)
				a.Poner(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.10.%d", 10100+n), 1000+i*int64(n)*80000)
			}
		}
	}()
	return a
}

func ewc() string {
	c, d := certificado("ewc.invalid")
	l := tls.NewListener(escucha("192.0.2.3:443"), &tls.Config{Certificates: []tls.Certificate{c}})
	go func() {
		no(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, p, _ := r.BasicAuth(); p != "secreto-ewc-ensayo" {
				w.WriteHeader(401)
				return
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "capwap-data"):
				_, _ = io.WriteString(w, `{"x:c":[{"wtp-mac":"00:00:5e:00:53:04","name":"NORTE","ip-addr":"192.0.2.4","device-detail":{"static-info":{"ap-models":{"model":"EJ-AP"}}}},{"wtp-mac":"00:00:5e:00:53:05","name":"SUR","ip-addr":"192.0.2.5"}]}`)
			case strings.HasSuffix(r.URL.Path, "radio-oper-data"):
				_, _ = io.WriteString(w, `{"x:c":[{"wtp-mac":"00:00:5e:00:53:04","radio-slot-id":0,"oper-state":"radio-up","current-band-id":0,"phy-ht-cfg":{"cfg-data":{"curr-freq":6,"chan-width":20}}},{"wtp-mac":"00:00:5e:00:53:04","radio-slot-id":1,"oper-state":"radio-up","current-band-id":1,"phy-ht-cfg":{"cfg-data":{"curr-freq":36,"chan-width":80}}},{"wtp-mac":"00:00:5e:00:53:05","radio-slot-id":0,"oper-state":"radio-down","current-band-id":1}]}`)
			case strings.HasSuffix(r.URL.Path, "rrm-measurement"):
				_, _ = io.WriteString(w, `{"x:c":[{"wtp-mac":"00:00:5e:00:53:04","radio-slot-id":0,"load":{"cca-util-percentage":40,"stations":1}}]}`)
			case strings.HasSuffix(r.URL.Path, "client-oper-data"):
				_, _ = io.WriteString(w, `{"x:c":{"common-oper-data":[{"client-mac":"00:00:5e:00:53:aa","ap-name":"NORTE"},{"client-mac":"00:00:5e:00:53:ab","ap-name":"SUR"}],"dot11-oper-data":[{"ms-mac-address":"00:00:5e:00:53:aa","vap-ssid":"ENSAYO","current-channel":36,"ewlc-ms-phy-type":"client-dot11ax-5ghz-prot","ms-assoc-time":"2026-01-01T00:00:00Z"}],"traffic-stats":[{"ms-mac-address":"00:00:5e:00:53:aa","most-recent-rssi":-50,"most-recent-snr":40,"speed":433}],"sisf-db-mac":[{"mac-addr":"00:00:5e:00:53:aa","ipv4-binding":{"ip-key":{"ip-addr":"192.0.2.170"}}}]}}`)
			case strings.HasSuffix(r.URL.Path, "rogue-data"):
				_, _ = io.WriteString(w, `{"x:c":[{"rogue-address":"00:00:5e:00:53:01","ssid-max-rssi":"VECINO-EJEMPLO","max-detected-rssi":-70,"ap-name-max-rssi":"NORTE","last-channel":6},{"rogue-address":"00:00:5e:00:53:02","max-detected-rssi":-84,"ap-name-max-rssi":"SUR","last-channel":44}]}`)
			case strings.Contains(r.URL.Path, "native"), strings.Contains(r.URL.Path, "-cfg:"):
				_, _ = fmt.Fprintf(w, `{"hostname":"EWC-ENSAYO","leida":"%d"}`, time.Now().Unix())
			default:
				w.WriteHeader(204)
			}
		})))
	}()
	h := sha256.Sum256(d)
	return hex.EncodeToString(h[:])
}

func ipp(w http.ResponseWriter, _ *http.Request) {
	b := []byte{1, 1, 0, 0, 0, 0, 0, 1, 4}
	at := func(tipo byte, nombre string, v []byte) {
		b = append(binary.BigEndian.AppendUint16(append(b, tipo), uint16(len(nombre))), nombre...)
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(v))), v...)
	}
	at(0x23, "printer-state", []byte{0, 0, 0, 3})
	for i, c := range []string{"#00FFFF", "#FF00FF", "#FFFF00", "#000000"} {
		at(0x42, []string{"marker-colors", "", "", ""}[i], []byte(c))
	}
	for i, n := range []int32{80, 9, -2, 55} { // -2: no sabe
		at(0x21, []string{"marker-levels", "", "", ""}[i], binary.BigEndian.AppendUint32(nil, uint32(n)))
	}
	_, _ = w.Write(append(b, 3))
}

var bytesModem uint32

func upnp(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		_, _ = io.WriteString(w, `<root><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1</serviceType><controlURL>/control</controlURL></service></serviceList></device></root>`)
		return
	}
	bytesModem += 9_000_000
	for _, a := range []string{"Received", "Sent"} {
		if strings.Contains(r.Header.Get("SOAPAction"), a) {
			_, _ = fmt.Fprintf(w, `<x><NewTotalBytes%s>%d</NewTotalBytes%s></x>`, a, bytesModem, a)
		}
	}
}

func github(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/notifications"):
		_, _ = io.WriteString(w, `[{"repository":{"name":"ejemplo"},"subject":{"title":"Aviso de ejemplo"}}]`)
	case strings.HasPrefix(r.URL.Path, "/search"):
		_, _ = io.WriteString(w, `{"total_count":2}`)
	case strings.Contains(r.URL.Path, "/org/roto/"):
		_, _ = io.WriteString(w, `{"workflow_runs":[{"conclusion":"failure","status":"completed","updated_at":"2026-01-02T03:04:05Z"}]}`)
	case strings.Contains(r.URL.Path, "/org/vacio/"):
		_, _ = io.WriteString(w, `{"workflow_runs":[]}`)
	default:
		_, _ = io.WriteString(w, `{"workflow_runs":[{"conclusion":"","status":"in_progress","updated_at":"2026-01-02T03:04:05Z"}]}`)
	}
}

func go2rtc(ruta string) {
	l, err := net.Listen("unix", ruta)
	no(err)
	var mu sync.Mutex
	hay := map[string]any{}
	go func() {
		no(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch r.Method {
			case "PUT":
				hay[r.URL.Query().Get("name")] = map[string]any{"producers": []any{}}
			case "DELETE":
				delete(hay, r.URL.Query().Get("src"))
			default:
				_ = json.NewEncoder(w).Encode(hay)
			}
		})))
	}()
}

// nube de Bambu: MQTT con TLS, la lista de tareas y las imágenes.
type nube struct {
	mu      sync.Mutex
	b       *brokerfalso.Broker
	estado  map[string]any
	luz     string
	portada string // código con que contesta la API
	oyentes map[net.Conn]bool
}

func (n *nube) publicar(c net.Conn, v any) {
	j, _ := json.Marshal(v)
	brokerfalso.Publicar(c, "device/"+serie+"/report", string(j))
}

func (n *nube) todos(v any) {
	for c := range n.oyentes {
		n.publicar(c, v)
	}
}

func (n *nube) encender(carpeta string) {
	n.oyentes, n.luz, n.portada = map[net.Conn]bool{}, "si", "200"
	luces := func(m string) []any { return []any{map[string]any{"node": "chamber_light", "mode": m}} }
	n.estado = map[string]any{"gcode_state": "RUNNING", "subtask_name": "Pieza de ejemplo", "task_id": "111", "mc_percent": 42, "layer_num": 84, "total_layer_num": 200, "mc_remaining_time": 73,
		"nozzle_temper": 219.6, "nozzle_target_temper": 220, "bed_temper": 54.9, "bed_target_temper": 55, "lights_report": luces("off"), "print_error": 0, "hms": []any{},
		"ams": map[string]any{"tray_now": "1", "ams": []any{map[string]any{"id": "0", "humidity": "4", "tray": []any{map[string]any{"id": "0", "tray_type": "PLA", "tray_color": "F2F2F2FF"}, map[string]any{"id": "1", "tray_type": "PETG", "tray_color": "1A3C6EFF"}, map[string]any{"id": "2"}}}}}}
	n.b = &brokerfalso.Broker{
		AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, _ string) { n.mu.Lock(); n.oyentes[c] = true; n.mu.Unlock() },
		AlPublicar: func(c net.Conn, _, datos string) {
			n.mu.Lock()
			defer n.mu.Unlock()
			var m struct {
				System struct {
					N    string `json:"sequence_id"`
					Modo string `json:"led_mode"`
				} `json:"system"`
			}
			_ = json.Unmarshal([]byte(datos), &m)
			switch {
			case strings.Contains(datos, "pushall"):
				n.publicar(c, map[string]any{"print": n.estado})
			case m.System.Modo == "" || n.luz == "muda":
			case n.luz == "niega":
				n.publicar(c, map[string]any{"system": map[string]any{"command": "ledctrl", "sequence_id": m.System.N, "result": "fail"}})
			default:
				n.estado["lights_report"] = luces(m.System.Modo)
				n.todos(map[string]any{"print": map[string]any{"lights_report": luces(m.System.Modo)}})
			}
		}}
	c, d := certificado("us.mqtt.bambulab.com", "api.bambulab.com", "public-cdn.bblmw.com")
	no(os.WriteFile(filepath.Join(carpeta, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d}), 0o600))
	t := &tls.Config{Certificates: []tls.Certificate{c}}
	go n.b.Servir(tls.NewListener(escucha("127.0.0.1:8883"), t))
	l := tls.NewListener(escucha("127.0.0.1:443"), t)
	go func() { no(http.Serve(l, http.HandlerFunc(n.web))) }()
}

func (n *nube) web(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if r.Host == "api.bambulab.com" {
		if k, _ := strconv.Atoi(n.portada); k != 200 {
			w.WriteHeader(k)
			return
		}
		_, _ = fmt.Fprintf(w, `{"hits":[{"id":111,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/111.png"},{"id":222,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/222.png"}]}`, serie, serie)
		return
	}
	lado := 64 // la de 222 mide distinto: así la prueba sabe cuál se ve
	if strings.Contains(r.URL.Path, "222") {
		lado = 96
	}
	m := image.NewRGBA(image.Rect(0, 0, lado, lado))
	for i := range lado * lado {
		m.Set(i%lado, i/lado, color.RGBA{uint8(i % lado * 2), 120, 160, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	_, _ = w.Write(b.Bytes())
}

func main() {
	carpeta := os.Args[1]
	sw, huella := elSwitch(), ewc()
	n := &nube{}
	n.encender(carpeta)
	servir("192.0.2.76:631", ipp)
	servir("192.0.2.1:80", upnp)
	servir("127.0.0.1:9101", github)
	for _, d := range []string{"192.0.2.71:554", "192.0.2.10:554"} { // el puerto de video de las cámaras
		servir(d, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) })
	}
	go2rtc(filepath.Join(carpeta, "go2rtc.sock"))
	pc := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		go func() {
			for range 600 {
				brokerfalso.Publicar(c, tema, `{"cpu":7.5,"ram":20,"disco":61,"disco_c":61,"disco_e":12.5,"encendido_h":12.5,"sshd":true}`)
				time.Sleep(5 * time.Second)
			}
		}()
	}}
	go pc.Servir(escucha("127.0.0.1:1883"))

	m := http.NewServeMux()
	m.HandleFunc("POST /bambu", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		if json.NewDecoder(r.Body).Decode(&p) != nil {
			w.WriteHeader(400)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		for k, x := range p {
			n.estado[k] = x
		}
		n.todos(map[string]any{"print": p})
	})
	m.HandleFunc("POST /evento/{que}", func(_ http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.todos(map[string]any{"event": map[string]any{"event": "client." + r.PathValue("que")}})
	})
	m.HandleFunc("POST /luz/{modo}", func(_ http.ResponseWriter, r *http.Request) { n.mu.Lock(); n.luz = r.PathValue("modo"); n.mu.Unlock() })
	m.HandleFunc("POST /portada/{codigo}", func(_ http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		n.portada = r.PathValue("codigo")
		n.mu.Unlock()
	})
	m.HandleFunc("POST /identidad/{cual}", func(_ http.ResponseWriter, r *http.Request) {
		n.b.Ver(func() { n.b.Codigo = map[string]byte{"mala": 5}[r.PathValue("cual")] })
		n.mu.Lock()
		for c := range n.oyentes { // y se corta: al volver, la nube contesta lo nuevo
			_ = c.Close()
			delete(n.oyentes, c)
		}
		n.mu.Unlock()
	})
	m.HandleFunc("POST /corta/{si}", func(_ http.ResponseWriter, r *http.Request) {
		control.mu.Lock()
		control.corta = r.PathValue("si") == "si"
		control.mu.Unlock()
	})
	m.HandleFunc("POST /renglon", func(_ http.ResponseWriter, r *http.Request) { // uno más en Gi0/9
		b, _ := io.ReadAll(r.Body)
		control.mu.Lock()
		control.renglon = string(b)
		control.mu.Unlock()
	})
	m.HandleFunc("POST /puerto/{n}/{estado}", func(_ http.ResponseWriter, r *http.Request) {
		e, _ := strconv.Atoi(r.PathValue("estado"))
		sw.Poner(".1.3.6.1.2.1.2.2.1.8.101"+fmt.Sprintf("%02s", r.PathValue("n")), e)
	})
	l := escucha("127.0.0.1:9100")
	// listo: aquí está lo que hace falta para configurar los servicios
	j, _ := json.Marshal(map[string]any{"switch": sw.Puerto, "huella": huella, "serie": serie, "auth": agentefalso.Auth, "priv": agentefalso.Priv, "mac": mac(0x99)})
	no(os.WriteFile(filepath.Join(carpeta, "equipos.nuevo"), j, 0o600))
	no(os.Rename(filepath.Join(carpeta, "equipos.nuevo"), filepath.Join(carpeta, "equipos.json")))
	no(http.Serve(l, m))
}
