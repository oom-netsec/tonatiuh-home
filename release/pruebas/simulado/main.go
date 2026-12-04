// simulado hace de nucleo, recolector o ejecutor (según -X main.servicio) mientras el backend de verdad no está en la rama,
// y para ensayar versiones rotas (-X main.rota). Nunca se despliega a la Pi: construir.sh marca la versión como simulada.
package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

var servicio, version, rota string

func main() {
	log.SetFlags(0)
	switch servicio {
	case "nucleo":
		nucleo()
	case "recolector":
		escuchar(zocalo("/run/recolector/recolector.sock"))
	case "ejecutor":
		if rota == "ejecutor" {
			log.Fatal("versión rota a propósito")
		}
		escuchar(zocalo("/run/ejecutor/ejecutor.sock"))
	}
}

func escuchar(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		_ = c.Close()
	}
}

func zocalo(ruta string) net.Listener {
	_ = os.Remove(ruta)
	syscall.Umask(0o007)
	l, err := net.Listen("unix", ruta)
	if err != nil {
		log.Fatal(err)
	}
	return l
}

func nucleo() {
	marca := "/datos/operacion.db"
	if rota == "migracion" { // arruina la base y muere: la vuelta atrás debe traer la de antes
		if err := os.WriteFile(marca, []byte("basura"), 0o600); err != nil {
			log.Fatal(err)
		}
		log.Fatal("versión rota a propósito")
	}
	go escuchar(zocalo("/run/nucleo/nucleo.sock"))
	m := http.NewServeMux()
	m.HandleFunc("/api/v1/viva", func(w http.ResponseWriter, _ *http.Request) {
		if rota == "salud" {
			w.WriteHeader(503)
		}
		fmt.Fprintf(w, `{"ok":%t}`, rota != "salud")
	})
	m.HandleFunc("/api/v1/version", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, version) })
	m.HandleFunc("/api/v1/eco", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "xff=%s proto=%s\n", r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Forwarded-Proto"))
	})
	leidos := func(w http.ResponseWriter, r *http.Request) { // importar (contrato 1.15): cuánto le dejó pasar la puerta
		n, _ := io.Copy(io.Discard, r.Body)
		fmt.Fprintf(w, "leidos=%d", n)
	}
	m.HandleFunc("/api/v1/ajustes/importar", leidos)
	m.HandleFunc("/api/v1/ajustes/importar/", leidos)
	m.HandleFunc("/api/v1/eventos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; ; i++ {
			fmt.Fprintf(w, "id: %d\ndata: {}\n\n", i)
			if err := http.NewResponseController(w).Flush(); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	})
	m.HandleFunc("/interno/video", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("__Host-tonatiuh")
		if err != nil || c.Value != "prueba" {
			w.WriteHeader(401)
		} else if !strings.Contains(r.Header.Get("X-Forwarded-Uri"), "clave=buena") || strings.Contains(r.Header.Get("X-Forwarded-Uri"), "src=ajena") {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(204)
		}
	})
	log.Fatal((&http.Server{Addr: ":8080", Handler: m, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}
