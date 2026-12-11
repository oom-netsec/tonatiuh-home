package opnsense

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"tonatiuh/backend/internal/reading"
)

// sim answers OPNsense's API like the lab's reader key: basic auth with key and secret, 403 outside its privileges.
type sim struct {
	mu      sync.Mutex
	asked   []string
	answers map[string]json.RawMessage
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path)
	if k, p, ok := r.BasicAuth(); !ok || k != "made-up-key" || p != "made-up-secret" {
		w.WriteHeader(401)
		return
	}
	a, ok := s.answers[r.URL.Path]
	if r.Method != "GET" || !ok {
		w.WriteHeader(403)
		return
	}
	w.Write(a)
}

func fixture(t *testing.T) *sim { return fixtureFrom(t, "testdata/api.json") }

func fixtureFrom(t *testing.T, file string) *sim {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := &sim{}
	if err := json.Unmarshal(b, &s.answers); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestReadsLeasesInterfacesAndWAN(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r, err := New(h.URL, "", "made-up-key", "made-up-secret", func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if d.System.Name != nil || d.System.Version != nil || d.System.UptimeS != nil {
		t.Fatalf("its privileges do not cover the system: unknown, %+v", d.System)
	}
	if len(d.Clients) != 2 || d.DroppedNoMac != 1 || d.Clients[0].MAC != "00:00:5e:00:53:21" || !d.Clients[0].LeaseOnly || *d.Clients[0].Name != "laptop" || d.Clients[1].Name != nil {
		t.Fatalf("%+v", d.Clients) // «*» is no name
	}
	if len(d.Interfaces) != 3 || d.Interfaces[0].Name != "LAN" || *d.Interfaces[0].State != "up" || *d.Interfaces[0].Mbps != 1000 || *d.Interfaces[1].Mbps != 10000 || *d.Interfaces[2].State != "off" {
		t.Fatalf("%+v", d.Interfaces)
	}
	if d.WAN == nil || *d.WAN.State != "up" || d.WAN.InBps != nil {
		t.Fatalf("%+v", d.WAN)
	}
	now = now.Add(10 * time.Second)
	s.mu.Lock()
	s.answers["/api/interfaces/overview/interfaces_info"] = json.RawMessage(strings.Replace(string(s.answers["/api/interfaces/overview/interfaces_info"]), `"bytes received": "5000"`, `"bytes received": "17500"`, 1))
	s.mu.Unlock()
	d, _ = r.Read(t.Context())
	if *d.WAN.InBps != 10000 || *d.Interfaces[1].InBps != 10000 {
		t.Fatalf("%+v", d.WAN)
	}
	for _, a := range s.asked {
		m, p, _ := strings.Cut(a, " ")
		if m != "GET" || !slices.Contains(Paths, p) {
			t.Errorf("asked %s", a)
		}
	}
}

func TestWrongKeyAndMissingPrivilege(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	bad, _ := New(h.URL, "", "made-up-key", "wrong", time.Now)
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "key or secret") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
	delete(s.answers, "/api/dnsmasq/leases/search")
	r, _ := New(h.URL, "", "made-up-key", "made-up-secret", time.Now)
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "privilege") || !strings.Contains(err.Error(), "dnsmasq/leases") {
		t.Fatal(err)
	}
}

// What OPNsense 26.7 answered in Release's lab to a key with «Status: Interfaces» and Dnsmasq, scrubbed. interfaces_info carries no
// statistics there, and the statistics and gateway status are 403 with those privileges: rates and gateways stay unknown.
func TestLabRecording(t *testing.T) {
	s := fixtureFrom(t, "testdata/lab-26.7.json")
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "made-up-key", "made-up-secret", time.Now)
	for range 2 {
		d, err := r.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Clients) != 1 || d.Clients[0].MAC != "00:00:5e:00:53:20" || *d.Clients[0].Name != "lab-client" || *d.Clients[0].IP != "192.0.2.132" {
			t.Fatalf("%+v", d.Clients)
		}
		if len(d.Interfaces) != 2 || d.Interfaces[0].Name != "LAN" || *d.Interfaces[0].Mbps != 10000 || d.Interfaces[0].InBps != nil || d.WAN == nil || *d.WAN.State != "up" || d.WAN.InBps != nil {
			t.Fatalf("no loopback or unassigned ones, no rates: %+v %+v", d.Interfaces, d.WAN)
		}
	}
}

// TestLab reads the lab's OPNsense when LAB_OPNSENSE_URL is set (LAB_OPNSENSE_FINGERPRINT, _KEY, _SECRET); otherwise skipped.
func TestLab(t *testing.T) {
	u := os.Getenv("LAB_OPNSENSE_URL")
	if u == "" {
		t.Skip("no lab")
	}
	r, err := New(u, os.Getenv("LAB_OPNSENSE_FINGERPRINT"), os.Getenv("LAB_OPNSENSE_KEY"), os.Getenv("LAB_OPNSENSE_SECRET"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d clients, %d interfaces, WAN %v", len(d.Clients), len(d.Interfaces), d.WAN != nil)
}
