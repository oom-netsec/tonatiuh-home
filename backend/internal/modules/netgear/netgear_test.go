package netgear

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"tonatiuh/backend/internal/reading"
)

// sim is a Netgear router's SOAP service: SOAPLogin gives a session cookie; actions answer with ResponseCode 000, or 401 without it.
type sim struct {
	mu      sync.Mutex
	actions []string
	logins  int
	attach  string
}

func (s *sim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	act := strings.Trim(r.Header.Get("SOAPAction"), `"`)
	s.actions = append(s.actions, act)
	b, _ := io.ReadAll(r.Body)
	reply := func(name, code, inner string) {
		fmt.Fprintf(w, `<?xml version="1.0"?><soap-env:Envelope xmlns:soap-env="http://schemas.xmlsoap.org/soap/envelope/"><soap-env:Body><m:%sResponse xmlns:m="x">%s</m:%sResponse><ResponseCode>%s</ResponseCode></soap-env:Body></soap-env:Envelope>`, name, inner, name, code)
	}
	if r.URL.Path != "/soap/server_sa/" || r.Method != "POST" {
		w.WriteHeader(404)
		return
	}
	_, name, _ := strings.Cut(act, "#")
	if name == "SOAPLogin" {
		var q struct {
			User string `xml:"Body>SOAPLogin>Username"`
			Pass string `xml:"Body>SOAPLogin>Password"`
		}
		xml.Unmarshal(b, &q)
		if q.User != "admin" || q.Pass != "made-up-password" {
			reply(name, "401", "")
			return
		}
		s.logins++
		http.SetCookie(w, &http.Cookie{Name: "sess_id", Value: fmt.Sprint(s.logins), Path: "/"})
		reply(name, "000", "")
		return
	}
	if c, err := r.Cookie("sess_id"); err != nil || c.Value != fmt.Sprint(s.logins) {
		reply(name, "401", "")
		return
	}
	switch act {
	case "urn:NETGEAR-ROUTER:service:DeviceInfo:1#GetInfo":
		reply(name, "000", "<ModelName>RAX50</ModelName><Firmwareversion>V1.0.0.0</Firmwareversion><SerialNumber>SECRET-SERIAL</SerialNumber>")
	case "urn:NETGEAR-ROUTER:service:DeviceInfo:1#GetAttachDevice":
		reply(name, "000", "<NewAttachDevice>"+s.attach+"</NewAttachDevice>")
	default:
		reply(name, "501", "")
	}
}

func TestReadsAttachedDevicesAndModel(t *testing.T) {
	s := &sim{attach: "3@1;192.0.2.21;laptop;00:00:5E:00:53:21;wireless;433;80@2;192.0.2.22;&lt;unknown&gt;;00:00:5E:00:53:22;wired@3;192.0.2.23;nomac;;wired@4;192.0.2.24;ana@home;00:00:5E:00:53:24;wired@5;192.0.2.25;bad;zz:zz:zz:zz:zz:zz;wired"}
	h := httptest.NewServer(s)
	defer h.Close()
	r, err := New(h.URL, "", "", "made-up-password")
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *d.System.Model != "RAX50" || *d.System.Version != "V1.0.0.0" || d.System.UptimeS != nil {
		t.Fatalf("%+v", d.System)
	}
	// audit 0.4: a name with «@» keeps its client (C18); a MAC with no hex digits is dropped and counted (C9)
	if len(d.Clients) != 3 || d.DroppedNoMac != 2 || *d.Clients[2].Name != "ana@home" || *d.Clients[0].Wired || *d.Clients[0].Name != "laptop" || d.Clients[0].RSSI != nil || !*d.Clients[1].Wired || d.Clients[1].Name != nil {
		t.Fatalf("a signal in percent is not dBm, and «<unknown>» is no name: %+v", d.Clients)
	}
	if d.WAN != nil {
		t.Fatal("no traffic rates from this API: unknown")
	}
	for _, a := range s.actions {
		if !Allowed(a) {
			t.Errorf("asked %s", a)
		}
	}
	if s.logins != 1 {
		t.Fatal(s.logins)
	}
	s.mu.Lock()
	s.logins++ // the router restarted: the session is gone
	s.mu.Unlock()
	if _, err := r.Read(t.Context()); err != nil || s.logins != 3 {
		t.Fatal("logs in again once", err, s.logins)
	}
}

func TestWrongPassword(t *testing.T) {
	h := httptest.NewServer(&sim{})
	defer h.Close()
	r, _ := New(h.URL, "", "", "wrong")
	if _, err := r.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "user or password") || !errors.Is(err, reading.ErrRefused) {
		t.Fatal(err)
	}
}
