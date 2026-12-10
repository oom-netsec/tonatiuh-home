package pinned

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
