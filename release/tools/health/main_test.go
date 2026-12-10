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

func TestModos(t *testing.T) {
	d := t.TempDir()
	mux := http.NewServeMux()
	mux.HandleFunc("/bien", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/mal", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	s := httptest.NewServer(mux)
	defer s.Close()
	zocalo := filepath.Join(d, "s")
	l, err := net.Listen("unix", zocalo)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { _ = http.Serve(l, mux) }()
	nuevo, viejo := filepath.Join(d, "nuevo"), filepath.Join(d, "viejo")
	for _, f := range []string{nuevo, viejo} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	antes := time.Now().Add(-time.Hour)
	if err := os.Chtimes(viejo, antes, antes); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		bien bool
		a    []string
	}{
		{true, []string{"http", s.URL + "/bien"}}, {false, []string{"http", s.URL + "/mal"}}, {false, []string{"http", "http://127.0.0.1:1/"}},
		{true, []string{"http+unix", zocalo, "/bien"}}, {false, []string{"http+unix", zocalo, "/mal"}},
		{true, []string{"socket", zocalo}}, {false, []string{"socket", zocalo + "x"}},
		{true, []string{"tcp", s.Listener.Addr().String()}}, {false, []string{"tcp", "127.0.0.1:1"}},
		{true, []string{"recent", nuevo, "60"}}, {false, []string{"recent", viejo, "60"}}, {false, []string{"recent", nuevo + "x", "60"}},
		{false, nil}, {false, []string{"otro", "x"}}, {false, []string{"run", "9", "/bin/true"}}, {false, []string{"reciente", nuevo, "60"}},
	} {
		if err := correr(c.a); (err == nil) != c.bien {
			t.Errorf("%v: %v", c.a, err)
		}
	}
}
