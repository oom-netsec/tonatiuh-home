package unifi

import (
	"encoding/json"
	"errors"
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

// sim answers the UniFi Network application: POST /api/login gives a session cookie; without it, LoginRequired; a read-only admin
// reads stat/*.
type sim struct {
	mu      sync.Mutex
	asked   []string
	answers map[string]json.RawMessage
	logins  int
	expire  bool
	console bool // a UniFi OS console: /api/auth/login and /proxy/network
	gone404 int  // a classic controller that answers 404 this many times (starting up)
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.Method+" "+r.URL.Path)
	login := "/api/login"
	if !s.console && (r.URL.Path == "/api/auth/login" || strings.HasPrefix(r.URL.Path, "/proxy/") || s.gone404 > 0) { // not a console's
		if s.gone404 > 0 {
			s.gone404--
		}
		w.WriteHeader(404)
		return
	}
	if s.console {
		if r.URL.Path == "/api/login" {
			w.WriteHeader(404)
			return
		}
		login = "/api/auth/login"
		if p, ok := strings.CutPrefix(r.URL.Path, "/proxy/network"); ok {
			r.URL.Path = p
		} else if r.URL.Path != login {
			w.WriteHeader(404)
			return
		}
	}
	if r.URL.Path == login && r.Method == "POST" {
		var a struct{ Username, Password string }
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &a)
		if a.Username != "tonatiuh" || a.Password != "made-up-password" {
			w.WriteHeader(400)
			io.WriteString(w, `{"meta":{"rc":"error","msg":"api.err.Invalid"},"data":[]}`)
			return
		}
		s.logins++
		http.SetCookie(w, &http.Cookie{Name: "unifises", Value: "s" + string(rune('0'+s.logins)), Path: "/"})
		io.WriteString(w, `{"meta":{"rc":"ok"},"data":[]}`)
		return
	}
	c, err := r.Cookie("unifises")
	if err != nil || s.expire || c.Value != "s"+string(rune('0'+s.logins)) {
		s.expire = false
		w.WriteHeader(401)
		io.WriteString(w, `{"meta":{"rc":"error","msg":"api.err.LoginRequired"},"data":[]}`)
		return
	}
	a, ok := s.answers[r.URL.Path]
	if r.Method != "GET" || !ok {
		w.WriteHeader(403)
		io.WriteString(w, `{"meta":{"rc":"error","msg":"api.err.NoPermission"},"data":[]}`)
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

func TestReadsClientsAPsAndSwitches(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	r, err := New(h.URL, "", "", "tonatiuh", "made-up-password")
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *d.System.Version != "UniFi Network 10.6.109" || *d.System.Name != "Home" || *d.System.UptimeS != 86400 {
		t.Fatalf("%+v", d.System)
	}
	if len(d.Clients) != 3 || d.DroppedNoMac != 1 {
		t.Fatalf("%+v", d.Clients)
	}
	if c := d.Clients[0]; *c.Wired || *c.AP != "AP Hall" || *c.Band != "5 GHz" || *c.RSSI != -58 || *c.Name != "laptop" || c.LeaseOnly {
		t.Errorf("%+v", c)
	}
	if c := d.Clients[1]; !*c.Wired || *c.Port != "Switch 5" || *c.Name != "Desk PC" || c.Band != nil || c.RSSI != nil {
		t.Errorf("%+v", c)
	}
	if c := d.Clients[2]; *c.Band != "2.4 GHz" || c.IP != nil || c.Name != nil {
		t.Errorf("%+v", c)
	}
	if len(d.APs) != 1 || *d.APs[0].Name != "AP Hall" || *d.APs[0].Clients != 2 || *d.APs[0].Model != "U6LR" {
		t.Fatalf("%+v", d.APs)
	}
	if len(d.Switches) != 1 || len(d.Switches[0].Ports) != 3 || *d.Switches[0].Ports[0].PoE != true || *d.Switches[0].Ports[1].PoE || *d.Switches[0].Ports[2].State != "down" || d.Switches[0].Ports[2].Mbps != nil {
		t.Fatalf("%+v", d.Switches)
	}
	s.mu.Lock()
	s.expire = true
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err != nil || s.logins != 2 {
		t.Fatal("an expired session logs in again once", err, s.logins)
	}
	for _, a := range s.asked {
		if !slices.Contains(Requests, a) {
			t.Errorf("asked %s", a)
		}
	}
}

func TestWrongPasswordNoPermissionAndSite(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	bad, _ := New(h.URL, "", "", "tonatiuh", "wrong")
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "user or password") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
	other, _ := New(h.URL, "", "branch", "tonatiuh", "made-up-password")
	if _, err := other.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "branch") {
		t.Fatal("another site: its paths", err)
	}
	if _, err := New(h.URL, "", "../x", "tonatiuh", "p"); err == nil {
		t.Fatal("a site is a name, not a path")
	}
}

// What UniFi Network 10.6.109 answered in Release's lab to a local read-only admin, scrubbed. Nothing adopted: no clients, APs or
// switches; their reading stays with the made-up fixture.
func TestLabRecording(t *testing.T) {
	s := fixtureFrom(t, "testdata/lab-10.6.109.json")
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "", "tonatiuh", "made-up-password")
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *d.System.Version != "UniFi Network 10.6.109" || *d.System.Name != "lab-unifi" || len(d.Clients)+len(d.APs)+len(d.Switches) != 0 {
		t.Fatalf("%+v", d)
	}
}

// TestLab reads the lab's controller when LAB_UNIFI_URL is set (LAB_UNIFI_FINGERPRINT, _USER, _PASS); otherwise skipped.
func TestLab(t *testing.T) {
	u := os.Getenv("LAB_UNIFI_URL")
	if u == "" {
		t.Skip("no lab")
	}
	r, err := New(u, os.Getenv("LAB_UNIFI_FINGERPRINT"), "", os.Getenv("LAB_UNIFI_USER"), os.Getenv("LAB_UNIFI_PASS"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		d, err := r.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %d clients, %d APs", *d.System.Version, len(d.Clients), len(d.APs))
	}
}

// A UniFi OS console: the classic login is not there (404), so it logs in at /api/auth/login and reads under /proxy/network.
func TestUniFiOSConsole(t *testing.T) {
	s := fixture(t)
	s.console = true
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "", "tonatiuh", "made-up-password")
	d, err := r.Read(t.Context())
	if err != nil || len(d.Clients) == 0 {
		t.Fatal(d, err)
	}
	for _, a := range s.asked {
		if a != "POST /api/login" && !slices.Contains(Requests, a) { // the console's paths are in the list too (its second check)
			t.Errorf("asked %s", a)
		}
	}
	if !slices.Contains(s.asked, "GET /proxy/network/api/s/default/stat/sta") {
		t.Fatal(s.asked)
	}
	bad, _ := New(h.URL, "", "", "tonatiuh", "wrong")
	if _, err := bad.Read(t.Context()); !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
}

// Verification 0.4 (VC2): one 404 from a classic controller (starting up) does not leave it stuck as a console.
func TestOne404IsNotAConsole(t *testing.T) {
	s := fixture(t)
	s.gone404 = 1
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "", "tonatiuh", "made-up-password")
	r.Read(t.Context()) // the classic login answered 404 once, and so did the console's
	if _, err := r.Read(t.Context()); err != nil || r.console {
		t.Fatal("stuck as a console", err, r.console)
	}
}

// Verification 0.4 (VC6): a console's expired session (401) logs in again once.
func TestConsoleSessionExpires(t *testing.T) {
	s := fixture(t)
	s.console = true
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "", "tonatiuh", "made-up-password")
	if _, err := r.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.expire = true
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err != nil || s.logins != 2 {
		t.Fatal("logs in again once", err, s.logins)
	}
}
