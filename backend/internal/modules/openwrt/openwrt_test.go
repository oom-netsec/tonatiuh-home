package openwrt

import (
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
	"time"

	"tonatiuh/backend/internal/reading"
)

// sim answers ubus over HTTP like rpcd: a login, then calls with the session; one that is not in the ACL is «access denied».
type sim struct {
	mu       sync.Mutex
	calls    []string
	answers  map[string]json.RawMessage // "object method" → result[1]
	sessions int
	expire   bool // the next call finds the session expired
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID     int               `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	b, _ := io.ReadAll(r.Body)
	if r.URL.Path != "/ubus" || r.Method != "POST" || json.Unmarshal(b, &q) != nil || q.Method != "call" || len(q.Params) != 4 {
		http.Error(w, "bad", 400)
		return
	}
	var sid, obj, m string
	json.Unmarshal(q.Params[0], &sid)
	json.Unmarshal(q.Params[1], &obj)
	json.Unmarshal(q.Params[2], &m)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, obj+" "+m)
	reply := func(v string) { io.WriteString(w, `{"jsonrpc":"2.0","id":`+fmt.Sprint(q.ID)+`,`+v+`}`) }
	if obj == "session" && m == "login" {
		var a struct{ Username, Password string }
		json.Unmarshal(q.Params[3], &a)
		if a.Username != "tonatiuh" || a.Password != "made-up-password" {
			reply(`"result":[6]`)
			return
		}
		s.sessions++
		reply(`"result":[0,{"ubus_rpc_session":"s` + fmt.Sprint(s.sessions) + `","timeout":300}]`)
		return
	}
	if s.expire || sid != "s"+fmt.Sprint(s.sessions) {
		s.expire = false
		reply(`"error":{"code":-32002,"message":"Access denied"}`)
		return
	}
	a, ok := s.answers[obj+" "+m]
	if !ok {
		reply(`"error":{"code":-32002,"message":"Access denied"}`)
		return
	}
	if obj == "iwinfo" {
		var d struct{ Device string }
		json.Unmarshal(q.Params[3], &d)
		if x, ok := s.answers[obj+" "+m+" "+d.Device]; ok {
			a = x
		}
	}
	reply(`"result":[0,` + string(a) + `]`)
}

func fixture(t *testing.T) *sim { t.Helper(); return fixtureFrom(t, "testdata/ubus.json") }

func fixtureFrom(t *testing.T, file string) *sim {
	t.Helper()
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

func TestReadsLeasesWiFiInterfacesAndSystem(t *testing.T) {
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
	if d.System.Name == nil || *d.System.Name != "router" || *d.System.Version != "OpenWrt 25.12.6" || *d.System.UptimeS != 86400 || d.System.Model == nil {
		t.Fatalf("%+v", d.System)
	}
	by := map[string]int{}
	for i, c := range d.Clients {
		by[c.MAC] = i
	}
	if len(d.Clients) != 3 || d.DroppedNoMac != 0 {
		t.Fatalf("%+v", d.Clients)
	}
	// a lease and on the Wi-Fi: connected now, with its band and signal
	if c := d.Clients[by["00:00:5e:00:53:21"]]; c.LeaseOnly || c.Wired == nil || *c.Wired || *c.Band != "5 GHz" || *c.RSSI != -58 || *c.IP != "192.0.2.21" || *c.Name != "laptop" || *c.AP != "phy1-ap0" {
		t.Errorf("%+v", c)
	}
	// a lease only: whether it is there now is not known
	if c := d.Clients[by["00:00:5e:00:53:22"]]; !c.LeaseOnly || c.Wired != nil || c.Band != nil || c.RSSI != nil || *c.IP != "192.0.2.22" || c.Name != nil {
		t.Errorf("%+v", c)
	}
	// on the Wi-Fi with no lease (a fixed address): no IP
	if c := d.Clients[by["00:00:5e:00:53:23"]]; c.LeaseOnly || c.IP != nil || *c.Band != "2.4 GHz" {
		t.Errorf("%+v", c)
	}
	if len(d.Interfaces) != 2 || d.Interfaces[0].Name != "lan" || *d.Interfaces[0].State != "up" || *d.Interfaces[0].Mbps != 1000 || d.Interfaces[0].InBps != nil || *d.Interfaces[1].State != "down" {
		t.Fatalf("%+v", d.Interfaces) // no rate on the first reading
	}
	now = now.Add(10 * time.Second)
	s.mu.Lock()
	s.answers["luci-rpc getNetworkDevices"] = json.RawMessage(strings.Replace(string(s.answers["luci-rpc getNetworkDevices"]), `"rx_bytes": 1000000`, `"rx_bytes": 1012500`, 1))
	s.mu.Unlock()
	d, _ = r.Read(t.Context())
	if x := d.Interfaces[0]; x.InBps == nil || *x.InBps != 10000 || *x.OutBps != 0 {
		t.Fatalf("%+v", x)
	}
	// it asked only its closed list, and logged in once for both readings
	for _, c := range s.calls {
		if !slices.Contains(Calls, c) {
			t.Errorf("asked %s", c)
		}
	}
	if s.sessions != 1 {
		t.Fatal(s.sessions)
	}
}

func TestSessionExpiresWrongPasswordAndACL(t *testing.T) {
	s := fixture(t)
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.expire = true
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err != nil || s.sessions != 2 {
		t.Fatal("an expired session logs in again once", err, s.sessions)
	}
	bad, _ := New(h.URL, "", "tonatiuh", "wrong", time.Now)
	if _, err := bad.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "user or password") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.answers, "luci-rpc getDHCPLeases")
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "luci-rpc getDHCPLeases") || !strings.Contains(err.Error(), "ACL") {
		t.Fatal("without the ACL it says which call", err)
	}
}

// Audit 0.4 (C4): a login that fails for another reason says that reason: over https without a fingerprint, the one to pin.
func TestLoginSaysTheRealError(t *testing.T) {
	h := httptest.NewTLSServer(fixture(t))
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err == nil || strings.Contains(err.Error(), "user or password") || !strings.Contains(err.Error(), "certificate is") {
		t.Fatal(err)
	}
}

func TestClientWithoutMACIsDropped(t *testing.T) {
	s := fixture(t)
	s.answers["luci-rpc getDHCPLeases"] = json.RawMessage(`{"dhcp_leases":[{"hostname":"x","ipaddr":"192.0.2.30","macaddr":""},{"ipaddr":"192.0.2.31","macaddr":"00:00:5E:00:53:31"}]}`)
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	d, err := r.Read(t.Context())
	if err != nil || d.DroppedNoMac != 1 || !slices.ContainsFunc(d.Clients, func(c reading.NetClient) bool { return c.MAC == "00:00:5e:00:53:31" }) {
		t.Fatal(err, d.DroppedNoMac, d.Clients)
	}
}

// The answers OpenWrt 25.12.6 gave in Release's lab (release/lab, the read-only ACL of the guide), scrubbed to documentation
// addresses. No radios in a VM: the Wi-Fi part stays with the made-up fixture.
func TestLabRecording(t *testing.T) {
	s := fixtureFrom(t, "testdata/lab-25.12.6.json")
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *d.System.Version != "OpenWrt 25.12.6" || *d.System.Name != "lab-openwrt" || d.System.UptimeS == nil {
		t.Fatalf("%+v", d.System)
	}
	if len(d.Clients) != 1 || d.Clients[0].MAC != "00:00:5e:00:53:20" || !d.Clients[0].LeaseOnly || *d.Clients[0].IP != "192.0.2.123" || *d.Clients[0].Name != "lab-client" {
		t.Fatalf("%+v", d.Clients)
	}
	if len(d.Interfaces) != 2 || d.Interfaces[0].Name != "lan" || *d.Interfaces[0].State != "up" || d.Interfaces[0].Mbps != nil {
		t.Fatalf("a bridge's speed is -1: unknown, %+v", d.Interfaces)
	}
}

// TestLab reads the lab's OpenWrt itself when LAB_OPENWRT_URL is set (with LAB_OPENWRT_USER and LAB_OPENWRT_PASS); otherwise skipped.
func TestLab(t *testing.T) {
	u := os.Getenv("LAB_OPENWRT_URL")
	if u == "" {
		t.Skip("no lab")
	}
	r, err := New(u, "", os.Getenv("LAB_OPENWRT_USER"), os.Getenv("LAB_OPENWRT_PASS"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		d, err := r.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(d)
		t.Logf("%d clients, %d interfaces, %s", len(d.Clients), len(d.Interfaces), b[:min(len(b), 200)])
		if d.System.Version == nil || len(d.Interfaces) == 0 {
			t.Fatal("empty")
		}
		time.Sleep(2 * time.Second)
	}
}

// Audit 0.4 (C22): a radio list this long is not radios: refused before asking two calls for each.
func TestTooManyRadios(t *testing.T) {
	s := fixture(t)
	names := make([]string, 3000)
	for i := range names {
		names[i] = fmt.Sprint("phy", i)
	}
	j, _ := json.Marshal(map[string]any{"devices": names})
	s.answers["iwinfo devices"] = j
	h := httptest.NewServer(s)
	defer h.Close()
	r, _ := New(h.URL, "", "tonatiuh", "made-up-password", time.Now)
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "radios") {
		t.Fatal(err)
	}
}
