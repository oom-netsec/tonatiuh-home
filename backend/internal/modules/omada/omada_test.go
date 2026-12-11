package omada

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"tonatiuh/backend/internal/reading"
)

const cid = "0123456789abcdef0123456789abcdef"

// sim answers Omada's Open API with a Viewer client: a token by client credentials; sites, clients and devices, paged.
type sim struct {
	mu      sync.Mutex
	asked   []string
	tokens  int
	expire  bool
	clients []map[string]any
	site    *string // the siteId it gives; nil: site-1
}

var site1 = "site-1"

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
		page([]map[string]any{{"siteId": *cmp.Or(s.site, &site1), "name": "Home"}})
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
	if len(d.Gateways) != 1 || d.Gateways[0].MAC != "00:00:5e:00:53:c1" || *d.Gateways[0].Model != "ER605" || *d.Gateways[0].Name != "Gateway" { // audit 0.4 (D9)
		t.Fatalf("%+v", d.Gateways)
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
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "client ID or secret") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
	if _, err := New(h.URL, "", "../x", "c", "s"); err == nil {
		t.Fatal("the controller ID is hex, not a path")
	}
}

// replay serves what Omada 6.3.0.112 answered in Release's lab to the Viewer client (scrubbed; the controller ID made up).
type replay struct{ rec map[string]json.RawMessage }

func (p replay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var site string
	json.Unmarshal(p.rec["siteId"], &site)
	base := "/openapi/v1/" + cid + "/sites"
	switch {
	case r.URL.Path == "/openapi/authorize/token" && r.Method == "POST":
		w.Write(p.rec["token"])
	case r.Header.Get("Authorization") != "AccessToken=made-up-token":
		w.Write([]byte(`{"errorCode":-44112,"msg":"expired"}`))
	case r.URL.Path == base:
		w.Write(p.rec["sites"])
	case r.URL.Path == base+"/"+site+"/clients":
		w.Write(p.rec["clients"])
	case r.URL.Path == base+"/"+site+"/devices":
		w.Write(p.rec["devices"])
	default:
		w.Write([]byte(`{"errorCode":-1007,"msg":"no permission"}`))
	}
}

// Nothing is adopted in the lab: the controller's token, site and paged answers are real; clients and devices are empty.
func TestLabRecording(t *testing.T) {
	b, err := os.ReadFile("testdata/lab-6.3.0.112.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]json.RawMessage
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(replay{rec})
	defer h.Close()
	r, _ := New(h.URL, "", cid, "made-up-client", "made-up-secret")
	d, err := r.Read(t.Context())
	if err != nil || len(d.Clients)+len(d.APs)+len(d.Switches) != 0 {
		t.Fatal(err, d)
	}
}

// TestLab reads the lab's controller when LAB_OMADA_URL is set (LAB_OMADA_FINGERPRINT, _ID, _CLIENT, _SECRET); otherwise skipped.
func TestLab(t *testing.T) {
	u := os.Getenv("LAB_OMADA_URL")
	if u == "" {
		t.Skip("no lab")
	}
	r, err := New(u, os.Getenv("LAB_OMADA_FINGERPRINT"), os.Getenv("LAB_OMADA_ID"), os.Getenv("LAB_OMADA_CLIENT"), os.Getenv("LAB_OMADA_SECRET"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		d, err := r.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%d clients, %d APs, %d switches", len(d.Clients), len(d.APs), len(d.Switches))
	}
}

// Audit 0.4 (C3): a siteId the controller gives that is not one is an error, never a panic or a request.
func TestBadSiteIDIsAnError(t *testing.T) {
	for _, site := range []string{"", "a/b", "site.1", strings.Repeat("s", 65)} {
		s := newSim()
		s.site = &site
		h := httptest.NewServer(s)
		r, _ := New(h.URL, "", cid, "made-up-client", "made-up-secret")
		_, err := r.Read(t.Context())
		h.Close()
		if err == nil || !strings.Contains(err.Error(), "not in the list") || slices.ContainsFunc(s.asked, func(a string) bool { return strings.Contains(a, "/sites/"+site+"/") && site != "" }) {
			t.Errorf("%q: %v %v", site, err, s.asked)
		}
	}
}

// Audit 0.4 (C23): a list that never ends stops at maxPages, with an error.
func TestPageCap(t *testing.T) {
	s := newSim()
	for len(s.clients) < pageSize*maxPages+1 {
		s.clients = append(s.clients, map[string]any{"mac": fmt.Sprintf("00-00-5E-00-%02X-%02X", len(s.clients)/256%256, len(s.clients)%256)})
	}
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", cid, "made-up-client", "made-up-secret")
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatal(err)
	}
	n := 0
	for _, a := range s.asked {
		if strings.HasSuffix(a, "/clients") {
			n++
		}
	}
	if n > maxPages {
		t.Fatal(n, "pages asked")
	}
}
