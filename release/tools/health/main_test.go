package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestModes(t *testing.T) {
	d := t.TempDir()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/bad", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	s := httptest.NewServer(mux)
	defer s.Close()
	sock := filepath.Join(d, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { _ = http.Serve(l, mux) }()
	fresh, stale := filepath.Join(d, "fresh"), filepath.Join(d, "stale")
	for _, f := range []string{fresh, stale} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := time.Now().Add(-time.Hour)
	if err := os.Chtimes(stale, before, before); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ok bool
		a  []string
	}{
		{true, []string{"http", s.URL + "/ok"}}, {false, []string{"http", s.URL + "/bad"}}, {false, []string{"http", "http://127.0.0.1:1/"}},
		{true, []string{"http+unix", sock, "/ok"}}, {false, []string{"http+unix", sock, "/bad"}},
		{true, []string{"socket", sock}}, {false, []string{"socket", sock + "x"}},
		{true, []string{"tcp", s.Listener.Addr().String()}}, {false, []string{"tcp", "127.0.0.1:1"}},
		{true, []string{"recent", fresh, "60"}}, {false, []string{"recent", stale, "60"}}, {false, []string{"recent", fresh + "x", "60"}},
		{false, nil}, {false, []string{"other", "x"}}, {false, []string{"run", "9", "/bin/true"}}, {false, []string{"reciente", fresh, "60"}}, // the old Spanish name is not accepted
	} {
		if err := run(c.a); (err == nil) != c.ok {
			t.Errorf("%v: %v", c.a, err)
		}
	}
}
