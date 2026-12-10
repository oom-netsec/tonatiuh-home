package mikrotik

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// sim answers RouterOS's REST: GET only, basic auth; a path that is not there (a package not installed) is 400 «no such command».
type sim struct {
	mu      sync.Mutex
	asked   []string
	answers map[string]json.RawMessage
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path)
	if u, p, ok := r.BasicAuth(); !ok || u != "tonatiuh" || p != "made-up-password" {
		w.WriteHeader(401)
		w.Write([]byte(`{"error":401,"message":"Unauthorized"}`))
		return
	}
	a, ok := s.answers[r.URL.Path]
	if r.Method != "GET" || !ok {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":400,"message":"Bad Request","detail":"no such command"}`))
		return
	}
	w.Write(a)
}

func fixture(t *testing.T) *sim {
	b, err := os.ReadFile("testdata/rest.json")
	if err != nil {
		t.Fatal(err)
	}
	s := &sim{}
	if err := json.Unmarshal(b, &s.answers); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReadsLeasesWiFiCAPsMANInterfacesAndSystem(t *testing.T) {
	s := fixture(t)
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
	if *d.System.Name != "router" || *d.System.Version != "RouterOS 7.25.3 (stable)" || *d.System.Model != "Made-up RB" || *d.System.UptimeS != 93784 {
		t.Fatalf("%+v", d.System)
	}
	by := map[string]int{}
	for i, c := range d.Clients {
		by[c.MAC] = i
	}
	if len(d.Clients) != 3 {
		t.Fatalf("%+v", d.Clients) // a lease that is not bound is not a client
	}
	if c := d.Clients[by["00:00:5e:00:53:21"]]; c.LeaseOnly || *c.Wired || *c.Band != "5 GHz" || *c.RSSI != -58 || *c.IP != "192.0.2.21" || *c.Name != "laptop" || *c.AP != "wifi1" {
		t.Errorf("%+v", c)
	}
	if c := d.Clients[by["00:00:5e:00:53:22"]]; !c.LeaseOnly || c.Wired != nil || c.Name != nil {
		t.Errorf("%+v", c)
	}
	if c := d.Clients[by["00:00:5e:00:53:23"]]; c.LeaseOnly || c.IP != nil || *c.Band != "2.4 GHz" || *c.RSSI != -66 || *c.AP != "cap-wifi2" {
		t.Errorf("CAPsMAN: %+v", c)
	}
	if len(d.Interfaces) != 3 || d.Interfaces[0].Name != "ether1" || *d.Interfaces[0].State != "up" || *d.Interfaces[1].State != "off" || d.Interfaces[0].Mbps != nil {
		t.Fatalf("%+v", d.Interfaces)
	}
	now = now.Add(10 * time.Second)
	s.mu.Lock()
	s.answers["/rest/interface"] = json.RawMessage(strings.Replace(string(s.answers["/rest/interface"]), `"rx-byte": "1000000"`, `"rx-byte": "1012500"`, 1))
	delete(s.answers, "/rest/interface/wifi/registration-table") // the wifi package is not there: no clients from it, not an error
	s.mu.Unlock()
	d, err = r.Read(t.Context())
	if err != nil || *d.Interfaces[0].InBps != 10000 || d.Clients[by["00:00:5e:00:53:21"]].Wired != nil {
		t.Fatal(err, d.Interfaces[0], d.Clients)
	}
	for _, a := range s.asked {
		m, p, _ := strings.Cut(a, " ")
		if m != "GET" || !slices.Contains(Paths, p) {
			t.Errorf("asked %s", a)
		}
	}
}

func TestWrongPasswordAndMissingPermission(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	bad, _ := New(h.URL, "", "tonatiuh", "wrong", time.Now)
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "user or password") {
		t.Fatal(err)
	}
	delete(s.answers, "/rest/ip/dhcp-server/lease")
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "/rest/ip/dhcp-server/lease") {
		t.Fatal("what it needs is an error, not an empty list", err)
	}
}
