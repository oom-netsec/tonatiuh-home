package executor

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/mqtt/fakebroker"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
)

// From the core's signed request to the simulated printer.
func TestLightOfPrinter3d(t *testing.T) {
	result := "success"
	b := &fakebroker.Broker{OnPublish: func(c net.Conn, _, d string) {
		var m struct {
			System struct {
				N string `json:"sequence_id"`
			} `json:"system"`
		}
		json.Unmarshal([]byte(d), &m)
		fakebroker.Publish(c, "device/SERIEDEPRUEBA01/report", `{"system":{"command":"ledctrl","sequence_id":"`+m.System.N+`","result":"`+result+`"}}`)
	}}
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Serve(l)
	var reg bytes.Buffer
	light := &Light{Log: slog.New(slog.NewTextHandler(&reg, nil))}
	socket := filepath.Join(t.TempDir(), "e.sock")
	key := signing.Key(strings.Repeat("k", 32))
	ls, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: signing.Require(key, time.Now, Server(nil, nil, nil, light, nil))}
	defer srv.Close()
	go srv.Serve(ls)
	ask := func(k signing.Key) *fault.Failed {
		return fault.From(signing.NewClient(socket, k).Request(context.Background(), "POST", "/light", orders.Light{On: true}, nil))
	}
	if f := ask(key); f == nil || f.HTTP != 503 || f.Code != "bambu" {
		t.Fatal("not configured", f)
	}
	light.Account = &bambu.Account{Server: l.Addr().String(), UID: "1", Serial: "SERIEDEPRUEBA01", ClientID: "x", Token: "ficha-secreta", TLS: s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	if f := ask(signing.Key(strings.Repeat("z", 32))); f == nil || f.HTTP != 401 {
		t.Fatal("without the core's signature", f)
	}
	if f := ask(key); f != nil {
		t.Fatal(f)
	}
	result = "failed"
	if f := ask(key); f == nil || f.HTTP != 409 {
		t.Fatal(f)
	}
	light.mu.Lock()
	if f := ask(key); f == nil || f.Code != "busy" {
		t.Fatal(f)
	}
	light.mu.Unlock()
	b.View(func() { b.Code = 5 })
	for range 3 {
		if f := ask(key); f == nil || f.HTTP != 503 || !strings.Contains(f.Message, "Link the printer again") || strings.Contains(f.Message, "secreta") {
			t.Fatal(f)
		}
	}
	b.View(func() {
		if b.Connections != 3 {
			t.Error("retried a rejection:", b.Connections)
		}
	})
	if strings.Contains(reg.String(), "secreta") || strings.Contains(reg.String(), "SERIEDE") {
		t.Fatal(reg.String())
	}
}
