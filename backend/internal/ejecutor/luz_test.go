package ejecutor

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
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/mqtt/brokerfalso"
	"tonatiuh/backend/internal/ordenes"
)

// De la petición firmada del núcleo a la impresora simulada.
func TestLuzDeLaImpresora3D(t *testing.T) {
	resultado := "success"
	b := &brokerfalso.Broker{AlPublicar: func(c net.Conn, _, d string) {
		var m struct {
			System struct {
				N string `json:"sequence_id"`
			} `json:"system"`
		}
		json.Unmarshal([]byte(d), &m)
		brokerfalso.Publicar(c, "device/SERIEDEPRUEBA01/report", `{"system":{"command":"ledctrl","sequence_id":"`+m.System.N+`","result":"`+resultado+`"}}`)
	}}
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go b.Servir(l)
	var reg bytes.Buffer
	luz := &Luz{Log: slog.New(slog.NewTextHandler(&reg, nil))}
	zocalo := filepath.Join(t.TempDir(), "e.sock")
	llave := firma.Llave(strings.Repeat("k", 32))
	ls, err := net.Listen("unix", zocalo)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: firma.Exigir(llave, time.Now, Servidor(nil, nil, nil, luz, nil))}
	defer srv.Close()
	go srv.Serve(ls)
	pedir := func(k firma.Llave) *fallo.Fallo {
		return fallo.De(firma.NuevoCliente(zocalo, k).Pedir(context.Background(), "POST", "/luz", ordenes.Luz{Encendida: true}, nil))
	}
	if f := pedir(llave); f == nil || f.HTTP != 503 || f.Codigo != "bambu" {
		t.Fatal("sin configurar", f)
	}
	luz.Cuenta = &bambu.Cuenta{Servidor: l.Addr().String(), UID: "1", Serie: "SERIEDEPRUEBA01", ClienteID: "x", Token: "ficha-secreta", TLS: s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	if f := pedir(firma.Llave(strings.Repeat("z", 32))); f == nil || f.HTTP != 401 {
		t.Fatal("sin firma del núcleo", f)
	}
	if f := pedir(llave); f != nil {
		t.Fatal(f)
	}
	resultado = "failed"
	if f := pedir(llave); f == nil || f.HTTP != 409 {
		t.Fatal(f)
	}
	luz.mu.Lock()
	if f := pedir(llave); f == nil || f.Codigo != "ocupado" {
		t.Fatal(f)
	}
	luz.mu.Unlock()
	b.Ver(func() { b.Codigo = 5 })
	for range 3 {
		if f := pedir(llave); f == nil || f.HTTP != 503 || !strings.Contains(f.Mensaje, "Vuelve a vincular") || strings.Contains(f.Mensaje, "secreta") {
			t.Fatal(f)
		}
	}
	b.Ver(func() {
		if b.Conexiones != 3 {
			t.Error("reintentó un rechazo:", b.Conexiones)
		}
	})
	if strings.Contains(reg.String(), "secreta") || strings.Contains(reg.String(), "SERIEDE") {
		t.Fatal(reg.String())
	}
}
