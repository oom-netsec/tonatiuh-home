package omada

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const cid = "0123456789abcdef0123456789abcdef"

// sim answers Omada's Open API with a Viewer client: a token by client credentials; sites, clients and devices, paged.
type sim struct {
	mu      sync.Mutex
	asked   []string
	tokens  int
	expire  bool
	clients []map[string]any
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path)
	out := func(v any) { json.NewEncoder(w).Encode(v) }
	if r.URL.Path == "/openapi/authorize/token" {
		var a struct {
			OmadacID     string `json:"omadacId"`
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &a)
		if r.Method != "POST" || r.URL.Query().Get("grant_type") != "client_credentials" || a.OmadacID != cid || a.ClientID != "made-up-client" || a.ClientSecret != "made-up-secret" {
			out(map[string]any{"errorCode": -44106, "msg": "invalid client"})
			return
		}
		s.tokens++
		out(map[string]any{"errorCode": 0, "result": map[string]any{"accessToken": fmt.Sprint("AT-", s.tokens), "expiresIn": 7200}})
		return
	}
	if r.Header.Get("Authorization") != fmt.Sprint("AccessToken=AT-", s.tokens) || s.expire {
		s.expire = false
		out(map[string]any{"errorCode": -44112, "msg": "The access token has expired"})
		return
	}
	page := func(l []map[string]any) {
		var p, n int
		fmt.Sscan(r.URL.Query().Get("page"), &p)
		fmt.Sscan(r.URL.Query().Get("pageSize"), &n)
		from, to := min((p-1)*n, len(l)), min(p*n, len(l))
		out(map[string]any{"errorCode": 0, "result": map[string]any{"totalRows": len(l), "currentPage": p, "currentSize": n, "data": l[from:to]}})
	}
	switch r.URL.Path {
	case "/openapi/v1/" + cid + "/sites":
		page([]map[string]any{{"siteId": "site-1", "name": "Home"}})
	case "/openapi/v1/" + cid + "/sites/site-1/clients":
		page(s.clients)
	case "/openapi/v1/" + cid + "/sites/site-1/devices":
		page([]map[string]any{{"mac": "00-00-5E-00-53-A1", "name": "AP Hall", "model": "EAP650", "type": "ap", "clientNum": 2, "status": 1},
			{"mac": "00-00-5E-00-53-B1", "name": "Switch", "model": "SG2210MP", "type": "switch", "status": 1},
			{"mac": "00-00-5E-00-53-C1", "name": "Gateway", "model": "ER605", "type": "gateway", "status": 1}})
	default:
		out(map[string]any{"errorCode": -1007, "msg": "no permission"})
	}
}

func newSim() *sim {
	s := &sim{clients: []map[string]any{
		{"mac": "00-00-5E-00-53-21", "ip": "192.0.2.21", "name": "laptop", "wireless": true, "apName": "AP Hall", "radioId": 1, "rssi": -58},
		{"mac": "00-00-5E-00-53-22", "ip": "192.0.2.22", "hostName": "desk", "wireless": false, "switchName": "Switch", "port": 5},
		{"ip": "192.0.2.24", "name": "no mac", "wireless": true},
	}}
	for i := range 250 { // more than a page
		s.clients = append(s.clients, map[string]any{"mac": fmt.Sprintf("00-00-5E-00-53-%02X", 0x30+i%200), "wireless": false})
	}
	return s
}

func TestReadsSitesClientsAndDevicesPaged(t *testing.T) {
	s := newSim()
	h := httptest.NewServer(s)
	defer h.Close()
	r, err := New(h.URL, "", cid, "made-up-client", "made-up-secret")
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if d.DroppedNoMac != 1 || len(d.Clients) != 202 { // 2 named, 200 distinct made-up ones; the duplicates are one client
		t.Fatalf("%d %d", d.DroppedNoMac, len(d.Clients))
	}
	if c := d.Clients[0]; c.MAC != "00:00:5e:00:53:21" || *c.Wired || *c.AP != "AP Hall" || *c.Band != "5 GHz" || *c.RSSI != -58 || *c.Name != "laptop" {
		t.Errorf("%+v", c)
	}
	if c := d.Clients[1]; !*c.Wired || *c.Port != "Switch 5" || *c.Name != "desk" || c.Band != nil {
		t.Errorf("%+v", c)
	}
	if len(d.APs) != 1 || *d.APs[0].Clients != 2 || d.APs[0].MAC != "00:00:5e:00:53:a1" || len(d.Switches) != 1 || *d.Switches[0].Model != "SG2210MP" {
		t.Fatalf("%+v %+v", d.APs, d.Switches)
	}
	s.mu.Lock()
	s.expire = true
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err != nil || s.tokens != 2 {
		t.Fatal("an expired token is asked for again once", err, s.tokens)
	}
	for _, a := range s.asked {
		m, p, _ := strings.Cut(a, " ")
		if !Allowed(m, p) {
			t.Errorf("asked %s", a)
		}
	}
}

func TestWrongSecretAndID(t *testing.T) {
	h := httptest.NewServer(newSim())
	defer h.Close()
	bad, _ := New(h.URL, "", cid, "made-up-client", "wrong")
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "client ID or secret") {
		t.Fatal(err)
	}
	if _, err := New(h.URL, "", "../x", "c", "s"); err == nil {
		t.Fatal("the controller ID is hex, not a path")
	}
}
