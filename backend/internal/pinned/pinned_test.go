package pinned

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPSNeedsTheFingerprintAndSaysTheOneSeen(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
	defer s.Close()
	sum := sha256.Sum256(s.Certificate().Raw)
	fp := hex.EncodeToString(sum[:])

	c, err := New(s.URL, "", time.Second, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), "/"); err == nil || !strings.Contains(err.Error(), fp) {
		t.Fatalf("without a fingerprint it reads nothing and says the one seen: %v", err)
	}
	c, _ = New(s.URL, strings.ToUpper(fp[:2])+":"+fp[2:], time.Second, 1<<10) // the wizard may paste it with colons or upper case
	if b, err := c.Get(t.Context(), "/"); err != nil || string(b) != "ok" {
		t.Fatal(string(b), err)
	}
	c, _ = New(s.URL, strings.Repeat("ab", 32), time.Second, 1<<10)
	if _, err := c.Get(t.Context(), "/"); err == nil || !strings.Contains(err.Error(), fp) {
		t.Fatalf("another certificate: %v", err)
	}
	if _, err := New(s.URL, "zz", time.Second, 1<<10); err == nil {
		t.Fatal("a fingerprint that is not SHA-256")
	}
	if _, err := New("ftp://192.0.2.1", "", time.Second, 1<<10); err == nil {
		t.Fatal("only http and https")
	}
}

func TestCapsTimeAndSize(t *testing.T) {
	slow := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			io.WriteString(w, strings.Repeat("x", 2048))
		case "/slow":
			<-slow
		case "/redirect":
			http.Redirect(w, r, "http://192.0.2.99/", http.StatusFound)
		case "/post":
			b, _ := io.ReadAll(r.Body)
			w.Write(append([]byte(r.Method+" "), b...))
		default:
			http.Error(w, "no", http.StatusForbidden)
		}
	}))
	defer func() { close(slow); s.Close() }()
	c, err := New(s.URL, "", 200*time.Millisecond, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), "/big"); err == nil || !strings.Contains(err.Error(), "1 KB") {
		t.Fatalf("size: %v", err)
	}
	if _, err := c.Get(t.Context(), "/slow"); err == nil {
		t.Fatal("time")
	}
	if _, err := c.Get(t.Context(), "/redirect"); err == nil {
		t.Fatal("a redirect is not followed")
	}
	if _, err := c.Get(t.Context(), "/nope"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("status: %v", err)
	}
	if b, err := c.Post(t.Context(), "/post", "application/json", []byte(`{"a":1}`), nil); err != nil || string(b) != `POST {"a":1}` {
		t.Fatal(string(b), err)
	}
}

// Audit 0.4: an address with a path or query would make every request miss (C14); a fingerprint with http would be ignored (C11);
// a fingerprint with colons, as openssl prints it, is the same one (C13).
func TestAddressAndFingerprintShapes(t *testing.T) {
	fp := strings.Repeat("ab", 32)
	for _, bad := range [][2]string{{"https://192.0.2.1/cgi-bin/luci", fp}, {"https://192.0.2.1/?x=1", fp}, {"https://u:p@192.0.2.1", fp}, {"http://192.0.2.1", fp}, {"https://192.0.2.1#a", fp}} {
		if _, err := New(bad[0], bad[1], time.Second, 1<<10); err == nil {
			t.Errorf("%s accepted", bad[0])
		}
	}
	for _, good := range [][2]string{{"https://192.0.2.1/", fp}, {"https://192.0.2.1:8443", strings.ToUpper(fp)}, {"http://192.0.2.1:5000", ""}} {
		if _, err := New(good[0], good[1], time.Second, 1<<10); err != nil {
			t.Errorf("%s: %v", good[0], err)
		}
	}
	colons := strings.TrimSuffix(strings.Repeat("AB:", 32), ":")
	if Fingerprint(colons) != fp || Fingerprint(" "+fp+" ") != fp {
		t.Fatal(Fingerprint(colons))
	}
}

// Audit 0.4 (C23): a redirect to a reachable place is still not followed; HTTP_PROXY is never used; TLS below 1.2 is refused.
func TestNoRedirectNoProxyNoOldTLS(t *testing.T) {
	var reached, proxied atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied.Add(1) }))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	dev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL+"/x", http.StatusFound) }))
	defer dev.Close()
	c, err := New(dev.URL, "", time.Second, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	c.Get(t.Context(), "/")
	tr := c.h.Transport.(*http.Transport) // the env proxy skips loopback, so look too: no proxy at all, and TLS 1.2 at least
	if tr.Proxy != nil || tr.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Fatal("a proxy or old TLS is allowed")
	}
	if reached.Load() != 0 || proxied.Load() != 0 {
		t.Fatal("followed a redirect or went through the proxy", reached.Load(), proxied.Load())
	}
	old := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	old.TLS = &tls.Config{MaxVersion: tls.VersionTLS11}
	old.StartTLS()
	defer old.Close()
	s := sha256.Sum256(old.Certificate().Raw)
	o, err := New(old.URL, hex.EncodeToString(s[:]), time.Second, 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Get(t.Context(), "/"); err == nil || reached.Load() != 0 {
		t.Fatal("TLS 1.1 was accepted")
	}
}
