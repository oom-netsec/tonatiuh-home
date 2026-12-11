package tr064

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"tonatiuh/backend/internal/reading"
)

const desc = `<?xml version="1.0"?>
<root xmlns="urn:dslforum-org:device-1-0"><device><deviceType>urn:dslforum-org:device:InternetGatewayDevice:1</deviceType>
<serviceList>
 <service><serviceType>urn:dslforum-org:service:DeviceInfo:1</serviceType><controlURL>/upnp/control/deviceinfo</controlURL></service>
 <service><serviceType>urn:dslforum-org:service:Hosts:1</serviceType><controlURL>/upnp/control/hosts</controlURL></service>
 <service><serviceType>urn:dslforum-org:service:X_AVM-DE_Dect:1</serviceType><controlURL>/upnp/control/x_dect</controlURL></service>
</serviceList>
<deviceList><device><deviceType>urn:dslforum-org:device:WANDevice:1</deviceType><serviceList>
 <service><serviceType>urn:dslforum-org:service:WANCommonInterfaceConfig:1</serviceType><controlURL>/upnp/control/wancommonifconfig1</controlURL></service>
</serviceList></device></deviceList></device></root>`

// sim is a TR-064 device: its description open, every action behind HTTP Digest (MD5, qop auth), as FRITZ!OS does.
type sim struct {
	mu       sync.Mutex
	actions  []string
	hosts    []map[string]string
	received uint32
	omit     map[string]bool // arguments it leaves out of its answers
	desc     string          // its description, if not the usual one
	latin1   bool            // it answers with an ISO-8859-1 prolog
}

var param = regexp.MustCompile(`(\w+)="?([^",]*)"?`)

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/tr64desc.xml" && r.Method == "GET" {
		io.WriteString(w, cmp.Or(s.desc, desc))
		return
	}
	a := map[string]string{}
	for _, m := range param.FindAllStringSubmatch(strings.TrimPrefix(r.Header.Get("Authorization"), "Digest "), -1) {
		a[m[1]] = m[2]
	}
	ha1, ha2 := md("tonatiuh:F!Box SOAP-Auth:made-up-password"), md(r.Method+":"+a["uri"])
	if a["nonce"] != "N1" || a["response"] != md(ha1+":N1:"+a["nc"]+":"+a["cnonce"]+":auth:"+ha2) || a["uri"] != r.URL.Path {
		w.Header().Set("WWW-Authenticate", `Digest realm="F!Box SOAP-Auth", nonce="N1", algorithm=MD5, qop="auth"`)
		w.WriteHeader(401)
		return
	}
	act := r.Header.Get("SoapAction")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actions = append(s.actions, r.URL.Path+" "+act)
	b, _ := io.ReadAll(r.Body)
	_, name, _ := strings.Cut(strings.Trim(act, `"`), "#")
	out := map[string]string{}
	switch strings.Trim(act, `"`) {
	case "urn:dslforum-org:service:DeviceInfo:1#GetInfo":
		out = map[string]string{"NewModelName": "FRITZ!Box 7590", "NewSoftwareVersion": "154.08.00", "NewUpTime": "86400", "NewSerialNumber": "SECRET-SERIAL"}
	case "urn:dslforum-org:service:Hosts:1#GetHostNumberOfEntries":
		out = map[string]string{"NewHostNumberOfEntries": fmt.Sprint(len(s.hosts))}
	case "urn:dslforum-org:service:Hosts:1#GetGenericHostEntry":
		var q struct {
			Index int `xml:"Body>GetGenericHostEntry>NewIndex"`
		}
		xml.Unmarshal(b, &q)
		out = s.hosts[q.Index]
	case "urn:dslforum-org:service:WANCommonInterfaceConfig:1#GetCommonLinkProperties":
		out = map[string]string{"NewPhysicalLinkStatus": "Up", "NewWANAccessType": "DSL"}
	case "urn:dslforum-org:service:WANCommonInterfaceConfig:1#GetTotalBytesReceived":
		out = map[string]string{"NewTotalBytesReceived": fmt.Sprint(s.received)}
	case "urn:dslforum-org:service:WANCommonInterfaceConfig:1#GetTotalBytesSent":
		out = map[string]string{"NewTotalBytesSent": "1000"}
	default:
		w.WriteHeader(500)
		io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultstring>UPnPError</faultstring><detail><UPnPError><errorCode>401</errorCode></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
		return
	}
	var x strings.Builder
	for k, v := range out {
		if !s.omit[k] {
			fmt.Fprintf(&x, "<%s>%s</%s>", k, v, k)
		}
	}
	if s.latin1 {
		fmt.Fprintf(w, `<?xml version="1.0" encoding="ISO-8859-1"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="x">%s</u:%sResponse></s:Body></s:Envelope>`, name, strings.ReplaceAll(x.String(), "laptop", "Sal\xf3n"), name)
		return
	}
	fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="x">%s</u:%sResponse></s:Body></s:Envelope>`, name, x.String(), name)
}

func newSim() *sim {
	return &sim{received: 1000, hosts: []map[string]string{
		{"NewIPAddress": "192.0.2.21", "NewMACAddress": "00:00:5E:00:53:21", "NewHostName": "laptop", "NewActive": "1", "NewInterfaceType": "802.11"},
		{"NewIPAddress": "192.0.2.22", "NewMACAddress": "00:00:5E:00:53:22", "NewHostName": "desk", "NewActive": "1", "NewInterfaceType": "Ethernet"},
		{"NewIPAddress": "192.0.2.23", "NewMACAddress": "00:00:5E:00:53:23", "NewHostName": "away", "NewActive": "0", "NewInterfaceType": "802.11"},
		{"NewIPAddress": "192.0.2.24", "NewMACAddress": "", "NewHostName": "nomac", "NewActive": "1", "NewInterfaceType": ""},
	}}
}

func TestReadsHostsWANAndDevice(t *testing.T) {
	s := newSim()
	h := httptest.NewServer(s)
	defer h.Close()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r, err := New(h.URL, "", "tonatiuh", "made-up-password", func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *d.System.Model != "FRITZ!Box 7590" || *d.System.Version != "154.08.00" || *d.System.UptimeS != 86400 {
		t.Fatalf("%+v", d.System)
	}
	if len(d.Clients) != 2 || d.DroppedNoMac != 1 || *d.Clients[0].Wired || !*d.Clients[1].Wired || *d.Clients[0].Name != "laptop" || d.Clients[0].Band != nil || d.Clients[0].LeaseOnly {
		t.Fatalf("an inactive host is not here now: %+v", d.Clients)
	}
	if d.WAN == nil || *d.WAN.State != "up" || d.WAN.InBps != nil {
		t.Fatalf("%+v", d.WAN)
	}
	now = now.Add(10 * time.Second)
	s.mu.Lock()
	s.received = 1000 + 12500
	s.mu.Unlock()
	d, _ = r.Read(t.Context())
	if *d.WAN.InBps != 10000 || *d.WAN.OutBps != 0 {
		t.Fatalf("%+v", d.WAN)
	}
	s.mu.Lock()
	s.received = 5 // 32-bit counter wrapped or the box restarted: no rate, never a negative one
	s.mu.Unlock()
	now = now.Add(10 * time.Second)
	if d, _ = r.Read(t.Context()); d.WAN.InBps != nil {
		t.Fatal(*d.WAN.InBps)
	}
	for _, a := range s.actions {
		_, act, _ := strings.Cut(a, " ")
		if !Allowed(strings.Trim(act, `"`)) {
			t.Errorf("asked %s", a)
		}
	}
	if strings.Contains(fmt.Sprint(d), "SECRET-SERIAL") {
		t.Fatal("the serial number is not kept")
	}
}

func TestWrongPassword(t *testing.T) {
	h := httptest.NewServer(newSim())
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "wrong", time.Now)
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "user or password") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
}

// Audit 0.4: what the device leaves out is not a fact (C16), and a Latin-1 answer is read (C19).
func TestAbsentIsNotAFactAndLatin1(t *testing.T) {
	s := newSim()
	s.omit = map[string]bool{"NewPhysicalLinkStatus": true, "NewTotalBytesReceived": true}
	s.latin1 = true
	h := httptest.NewServer(s)
	defer h.Close()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", func() time.Time { return now })
	d, err := r.Read(t.Context())
	if err != nil || d.WAN == nil || d.WAN.State != nil || d.WAN.InBps != nil || *d.Clients[0].Name != "Salón" {
		t.Fatalf("%+v %v", d, err)
	}
	s.mu.Lock()
	s.omit, s.received = nil, 1<<30
	s.mu.Unlock()
	now = now.Add(time.Minute)
	if d, _ = r.Read(t.Context()); d.WAN.InBps != nil { // the counter it did not give before is not 0: no rate from it
		t.Fatal(*d.WAN.InBps)
	}
	s.mu.Lock()
	s.omit = map[string]bool{"NewHostNumberOfEntries": true}
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "how many hosts") {
		t.Fatal("no count is not 0 clients", err)
	}
}

// Audit 0.4 (C23): a control URL that is not a path on the device (an SSRF) is not used; more hosts than maxHosts is an error.
func TestControlURLAndHostCap(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	s := newSim()
	s.desc = strings.ReplaceAll(desc, "<controlURL>/upnp/control/deviceinfo</controlURL>", "<controlURL>"+other.URL+"/x</controlURL>")
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err == nil || elsewhere.Load() != 0 {
		t.Fatal("a control URL elsewhere was used", err, elsewhere.Load())
	}
	s = newSim()
	for len(s.hosts) <= maxHosts {
		s.hosts = append(s.hosts, s.hosts[0])
	}
	h2 := httptest.NewServer(s)
	defer h2.Close()
	r, _ = New(h2.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatal(err)
	}
}
