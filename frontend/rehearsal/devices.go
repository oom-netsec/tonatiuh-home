// devices: the rehearsal's fake devices for the real services. SNMPv3, RESTCONF, MQTT, IPP, GitHub, UPnP, go2rtc, TFTP and the Bambu cloud.
// It does not live in backend/: it is built with -overlay (real.sh) to use backend's simulated devices without touching it. Only inside real.sh's isolated network.
// Controls on 127.0.0.1:9100: POST /bambu (partial), /light/{on,deny,mute}, /identity/{good,bad}, /cover/{N}, /cut/{on,off}, /line, /event/{what}, /port/{n}/{1,2}.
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

	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/snmp/fakeagent"
)

const serial = "ENSAYO0000001"

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func listen(dir string) net.Listener {
	l, err := net.Listen("tcp", dir)
	must(err)
	return l
}

func serve(dir string, f http.HandlerFunc) { l := listen(dir); go func() { must(http.Serve(l, f)) }() }

// self-signed certificate: the EWC's comes from it (pinned by fingerprint) and so do the cloud's (via the CA given to both services).
func certificate(names ...string) (tls.Certificate, []byte) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	p := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "ensayo"}, DNSNames: names, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	d, err := x509.CreateCertificate(rand.Reader, p, p, &k.PublicKey, k)
	must(err)
	return tls.Certificate{Certificate: [][]byte{d}, PrivateKey: k}, d
}

func mac(n int) string { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }

// control: what a test changes on the switch.
var control struct {
	mu   sync.Mutex
	cut  bool
	line string
}

// tftp plays the switch sending its configuration.
func tftp(server, file string, data []byte) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	a := &net.UDPAddr{IP: net.ParseIP(server), Port: 69}
	_, _ = c.WriteToUDP(append([]byte{0, 2}, file+"\x00octet\x00"...), a)
	b := make([]byte, 600)
	for n := 0; ; n++ {
		k, from, err := c.ReadFromUDP(b)
		if err != nil || k < 4 || b[1] != 4 || n*512 > len(data) {
			return
		}
		part := data[n*512 : min(len(data), (n+1)*512)]
		_, _ = c.WriteToUDP(append(binary.BigEndian.AppendUint16([]byte{0, 3}, uint16(n+1)), part...), from)
	}
}

func fakeSwitch() *fakeagent.Agent {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(8640000), ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.1": 1, ".1.3.6.1.4.1.9.9.46.1.3.1.1.2.1.10": 1, ".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": 20, ".1.3.6.1.4.1.9.9.13.1.3.1.3.1004": 50,
		".1.3.6.1.2.1.105.1.3.1.1.2.1": 240, ".1.3.6.1.2.1.105.1.3.1.1.4.1": 31, ".1.3.6.1.2.1.17.2.4.0": int64(4)}
	for n := 1; n <= 16; n++ {
		i, up := fmt.Sprint(10100+n), 1
		if n == 14 {
			up = 2
		}
		v[".1.3.6.1.2.1.31.1.1.1.1."+i] = fmt.Sprintf("Gi0/%d", n)
		v[".1.3.6.1.2.1.31.1.1.1.18."+i] = []string{"puerto ejemplo", ""}[n%2]
		v[".1.3.6.1.2.1.2.2.1.7."+i], v[".1.3.6.1.2.1.2.2.1.8."+i] = 1, up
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
	for m, p := range map[int]int{1: 1, 4: 4, 0x10: 8, 0x71: 5, 0x50: 9, 0x51: 10, 0x99: 11, 0x52: 12, 0x53: 13, 0x54: 13, 0x55: 13} { // MAC → port
		v[fmt.Sprintf(".1.3.6.1.2.1.17.4.3.1.2.0.0.94.0.83.%d", m)], v[fmt.Sprintf(".1.3.6.1.2.1.17.4.3.1.3.0.0.94.0.83.%d", m)] = p, 3
		ip := m // 00:00:5e:00:53:71 ↔ 192.0.2.71
		if x, err := strconv.Atoi(fmt.Sprintf("%x", m)); err == nil {
			ip = x
		}
		v[fmt.Sprintf(".1.3.6.1.2.1.4.22.1.2.1.192.0.2.%d", ip)] = string([]byte{0, 0, 0x5e, 0, 0x53, byte(m)})
	}
	a, _, err := fakeagent.Open(v)
	must(err)
	round := 0
	a.React(func(v map[string]any, e fakeagent.Write) (bool, error) {
		control.mu.Lock()
		cut, line := control.cut, control.line
		control.mu.Unlock()
		if p, ok := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.105.1.1.1.3.1."); ok && cut { // cutting its power takes it down; restoring it brings it back
			v[".1.3.6.1.2.1.2.2.1.8.1010"+p] = e.Value
		}
		if p, ok := strings.CutPrefix(e.OID, ".1.3.6.1.2.1.2.2.1.7."); ok {
			v[".1.3.6.1.2.1.2.2.1.8."+p] = e.Value
		}
		if i, ok := strings.CutPrefix(e.OID, ".1.3.6.1.4.1.9.9.390.1.2.1.1.1."); ok && e.Value == 1 { // cable test: the third pair, open
			v[".1.3.6.1.4.1.9.9.390.1.2.1.1.2."+i], v[".1.3.6.1.4.1.9.9.390.1.2.1.1.4."+i] = 1, 1
			for p := 1; p <= 4; p++ {
				status := 2
				if p == 3 {
					status = 5
				}
				for c, x := range map[int]int{3: 12, 5: 7, 7: 2, 8: status} {
					v[fmt.Sprintf(".1.3.6.1.4.1.9.9.390.1.2.2.1.%d.%s.%d", c, i, p)] = x
				}
			}
		}
		const copyTable = ".1.3.6.1.4.1.9.9.96.1.1.1.1."
		if f, ok := strings.CutPrefix(e.OID, copyTable+"14."); ok && e.Value == 4 {
			v[copyTable+"10."+f] = 3
			if s, isIP := v[copyTable+"5."+f].(fakeagent.IP); isIP {
				round++
				file, _ := v[copyTable+"6."+f].(string)
				go tftp(string(s), file, fmt.Appendf(nil, "! ensayo\nversion 15.2\nhostname SWITCH-ENSAYO\n!\ninterface GigabitEthernet0/9\n description vuelta %d\n%s!\ninterface GigabitEthernet0/4\n description puerto ejemplo\n!\nend\n", round, line))
			}
		}
		return false, nil
	})
	go func() { // traffic
		for i := int64(1); ; i++ {
			time.Sleep(2 * time.Second)
			for n := 1; n <= 13; n++ {
				a.Set(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.6.%d", 10100+n), 1000+i*int64(n)*250000)
				a.Set(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.10.%d", 10100+n), 1000+i*int64(n)*80000)
			}
		}
	}()
	return a
}

func ewc() string {
	c, d := certificate("ewc.invalid")
	l := tls.NewListener(listen("192.0.2.3:443"), &tls.Config{Certificates: []tls.Certificate{c}})
	go func() {
		must(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	at := func(tag byte, name string, v []byte) {
		b = append(binary.BigEndian.AppendUint16(append(b, tag), uint16(len(name))), name...)
		b = append(binary.BigEndian.AppendUint16(b, uint16(len(v))), v...)
	}
	at(0x23, "printer-state", []byte{0, 0, 0, 3})
	for i, c := range []string{"#00FFFF", "#FF00FF", "#FFFF00", "#000000"} {
		at(0x42, []string{"marker-colors", "", "", ""}[i], []byte(c))
	}
	for i, n := range []int32{80, 9, -2, 55} { // -2: unknown
		at(0x21, []string{"marker-levels", "", "", ""}[i], binary.BigEndian.AppendUint32(nil, uint32(n)))
	}
	_, _ = w.Write(append(b, 3))
}

var modemBytes uint32

func upnp(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		_, _ = io.WriteString(w, `<root><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1</serviceType><controlURL>/control</controlURL></service></serviceList></device></root>`)
		return
	}
	modemBytes += 9_000_000
	for _, a := range []string{"Received", "Sent"} {
		if strings.Contains(r.Header.Get("SOAPAction"), a) {
			_, _ = fmt.Fprintf(w, `<x><NewTotalBytes%s>%d</NewTotalBytes%s></x>`, a, modemBytes, a)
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

func go2rtc(path string) {
	l, err := net.Listen("unix", path)
	must(err)
	var mu sync.Mutex
	streams := map[string]any{}
	go func() {
		must(http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch r.Method {
			case "PUT":
				streams[r.URL.Query().Get("name")] = map[string]any{"producers": []any{}}
			case "DELETE":
				delete(streams, r.URL.Query().Get("src"))
			default:
				_ = json.NewEncoder(w).Encode(streams)
			}
		})))
	}()
}

// Bambu cloud: MQTT over TLS, the task list and the images.
type cloud struct {
	mu        sync.Mutex
	b         *fakebroker.Broker
	status    map[string]any
	light     string
	cover     string // status code the API answers with
	listeners map[net.Conn]bool
}

func (n *cloud) publish(c net.Conn, v any) {
	j, _ := json.Marshal(v)
	fakebroker.Publish(c, "device/"+serial+"/report", string(j))
}

func (n *cloud) broadcast(v any) {
	for c := range n.listeners {
		n.publish(c, v)
	}
}

func (n *cloud) start(dir string) {
	n.listeners, n.light, n.cover = map[net.Conn]bool{}, "on", "200"
	lights := func(m string) []any { return []any{map[string]any{"node": "chamber_light", "mode": m}} }
	n.status = map[string]any{"gcode_state": "RUNNING", "subtask_name": "Pieza de ejemplo", "task_id": "111", "mc_percent": 42, "layer_num": 84, "total_layer_num": 200, "mc_remaining_time": 73,
		"nozzle_temper": 219.6, "nozzle_target_temper": 220, "bed_temper": 54.9, "bed_target_temper": 55, "lights_report": lights("off"), "print_error": 0, "hms": []any{},
		"ams": map[string]any{"tray_now": "1", "ams": []any{map[string]any{"id": "0", "humidity": "4", "tray": []any{map[string]any{"id": "0", "tray_type": "PLA", "tray_color": "F2F2F2FF"}, map[string]any{"id": "1", "tray_type": "PETG", "tray_color": "1A3C6EFF"}, map[string]any{"id": "2"}}}}}}
	n.b = &fakebroker.Broker{
		OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, _ string) { n.mu.Lock(); n.listeners[c] = true; n.mu.Unlock() },
		OnPublish: func(c net.Conn, _, data string) {
			n.mu.Lock()
			defer n.mu.Unlock()
			var m struct {
				System struct {
					N    string `json:"sequence_id"`
					Mode string `json:"led_mode"`
				} `json:"system"`
			}
			_ = json.Unmarshal([]byte(data), &m)
			switch {
			case strings.Contains(data, "pushall"):
				n.publish(c, map[string]any{"print": n.status})
			case m.System.Mode == "" || n.light == "mute":
			case n.light == "deny":
				n.publish(c, map[string]any{"system": map[string]any{"command": "ledctrl", "sequence_id": m.System.N, "result": "fail"}})
			default:
				n.status["lights_report"] = lights(m.System.Mode)
				n.broadcast(map[string]any{"print": map[string]any{"lights_report": lights(m.System.Mode)}})
			}
		}}
	c, d := certificate("us.mqtt.bambulab.com", "api.bambulab.com", "public-cdn.bblmw.com")
	must(os.WriteFile(filepath.Join(dir, "ca.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d}), 0o600))
	t := &tls.Config{Certificates: []tls.Certificate{c}}
	go n.b.Serve(tls.NewListener(listen("127.0.0.1:8883"), t))
	l := tls.NewListener(listen("127.0.0.1:443"), t)
	go func() { must(http.Serve(l, http.HandlerFunc(n.web))) }()
}

func (n *cloud) web(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if r.Host == "api.bambulab.com" {
		if k, _ := strconv.Atoi(n.cover); k != 200 {
			w.WriteHeader(k)
			return
		}
		_, _ = fmt.Fprintf(w, `{"hits":[{"id":111,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/111.png"},{"id":222,"deviceId":%q,"cover":"https://public-cdn.bblmw.com/222.png"}]}`, serial, serial)
		return
	}
	side := 64 // 222's is a different size: that way the test knows which one is shown
	if strings.Contains(r.URL.Path, "222") {
		side = 96
	}
	m := image.NewRGBA(image.Rect(0, 0, side, side))
	for i := range side * side {
		m.Set(i%side, i/side, color.RGBA{uint8(i % side * 2), 120, 160, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	_, _ = w.Write(b.Bytes())
}

func main() {
	dir := os.Args[1]
	sw, fingerprint := fakeSwitch(), ewc()
	n := &cloud{}
	n.start(dir)
	serve("192.0.2.76:631", ipp)
	serve("192.0.2.1:80", upnp)
	serve("127.0.0.1:9101", github)
	for _, d := range []string{"192.0.2.71:554", "192.0.2.10:554"} { // the cameras' video port
		serve(d, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) })
	}
	go2rtc(filepath.Join(dir, "go2rtc.sock"))
	pc := &fakebroker.Broker{OnSubscribe: func(_ *fakebroker.Broker, c net.Conn, topic string) {
		go func() {
			for range 600 {
				fakebroker.Publish(c, topic, `{"cpu":7.5,"ram":20,"disco":61,"disco_c":61,"disco_e":12.5,"encendido_h":12.5,"sshd":true}`)
				time.Sleep(5 * time.Second)
			}
		}()
	}}
	go pc.Serve(listen("127.0.0.1:1883"))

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
			n.status[k] = x
		}
		n.broadcast(map[string]any{"print": p})
	})
	m.HandleFunc("POST /event/{what}", func(_ http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.broadcast(map[string]any{"event": map[string]any{"event": "client." + r.PathValue("what")}})
	})
	m.HandleFunc("POST /light/{mode}", func(_ http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		n.light = r.PathValue("mode")
		n.mu.Unlock()
	})
	m.HandleFunc("POST /cover/{code}", func(_ http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		n.cover = r.PathValue("code")
		n.mu.Unlock()
	})
	m.HandleFunc("POST /identity/{which}", func(_ http.ResponseWriter, r *http.Request) {
		n.b.View(func() { n.b.Code = map[string]byte{"bad": 5}[r.PathValue("which")] })
		n.mu.Lock()
		for c := range n.listeners { // and cut them off: on reconnect, the cloud answers with the new identity
			_ = c.Close()
			delete(n.listeners, c)
		}
		n.mu.Unlock()
	})
	m.HandleFunc("POST /cut/{on}", func(_ http.ResponseWriter, r *http.Request) {
		control.mu.Lock()
		control.cut = r.PathValue("on") == "on"
		control.mu.Unlock()
	})
	m.HandleFunc("POST /line", func(_ http.ResponseWriter, r *http.Request) { // one more line under Gi0/9
		b, _ := io.ReadAll(r.Body)
		control.mu.Lock()
		control.line = string(b)
		control.mu.Unlock()
	})
	m.HandleFunc("POST /port/{n}/{state}", func(_ http.ResponseWriter, r *http.Request) {
		e, _ := strconv.Atoi(r.PathValue("state"))
		sw.Set(".1.3.6.1.2.1.2.2.1.8.101"+fmt.Sprintf("%02s", r.PathValue("n")), e)
	})
	l := listen("127.0.0.1:9100")
	// ready: here is what is needed to configure the services
	j, _ := json.Marshal(map[string]any{"switch": sw.Port, "fingerprint": fingerprint, "series": serial, "user": fakeagent.User, "auth": fakeagent.Auth, "priv": fakeagent.Priv, "mac": mac(0x99)})
	must(os.WriteFile(filepath.Join(dir, "devices.new"), j, 0o600))
	must(os.Rename(filepath.Join(dir, "devices.new"), filepath.Join(dir, "devices.json")))
	must(http.Serve(l, m))
}
