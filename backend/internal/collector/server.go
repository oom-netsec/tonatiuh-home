package collector

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/wsd"
)

// EstadoConector es lo que el recolector sabe de un conector: si corre y, si corre, su entrega más grande.
type ConnectorState struct {
	ID        string   `json:"id"`
	State     string   `json:"estado"` // apagado | incompleto | corre
	Missing   []string `json:"falta"`
	Error     string   `json:"error,omitempty"`
	LargestKb *int     `json:"mayorKb"`
	// MayorKbDesde: desde cuándo se mide MayorKb.
	LargestKbSince *time.Time `json:"mayorKbDesde,omitempty"`
	// 0.2, el rearme: Bloque es el cambiado del bloque con que se armó (nulo: sin bloque); Armado, cuándo; Fallo, por qué no se
	// pudo armar con él.
	Block  *time.Time `json:"bloque"`
	Armed  *time.Time `json:"armado"`
	Failed string     `json:"fallo,omitempty"`
}

// Prueba de un bloque propuesto: una lectura, sin guardarlo. Tiempo: se pasó de su tope. Nunca trae secretos.
type Test struct {
	OK         bool    `json:"ok"`
	DurationMs int     `json:"duracionMs"`
	Read       []Read  `json:"leido"`
	Error      *string `json:"error"`
	Time       bool    `json:"tiempo,omitempty"`
}

// Leido por fuente.
type Read struct {
	Source  string  `json:"fuente"`
	Count   *int    `json:"conteo"`
	Version *string `json:"version"`
}

// Conectores: lo que el servidor necesita de los conectores vivos.
type Connectors interface {
	States() []ConnectorState
	Set() map[string]bool // los secretos con valor, solo el nombre
	ChangeSecrets(map[string]*string) error
	RunTest(ctx context.Context, id string, fields map[string]any, secrets map[string]*string) Test
	Legacy() map[string]map[string]any // los bloques de recolector.json de antes de 0.2, para migrarlos
}

// Servidor atiende lo que el núcleo pide: guardar la contraseña de una cámara, la lectura pesada del EWC, la portada de la impresora 3D y cómo va
// cada conector. Va detrás de firma.Exigir.
func Server(a home.Store, configEWC, cover func(context.Context) ([]byte, error), connectors Connectors, wsdFolder string) http.Handler {
	m := http.NewServeMux()
	noWSD := fault.NotAvailable("recolector", "Descubrir cámaras no está configurado en esta instalación").T("error.camara.no_disponible")
	m.HandleFunc("GET /camaras/descubiertas", func(w http.ResponseWriter, _ *http.Request) { // Lo último que contestó la LAN
		if wsdFolder == "" {
			signing.Respond(w, noWSD)
			return
		}
		r, err := wsd.Read(wsdFolder)
		if errors.Is(err, os.ErrNotExist) {
			r, err = wsd.Result{Cameras: []wsd.Camera{}}, nil
		}
		if err != nil {
			signing.Respond(w, fault.NotAvailable("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
			return
		}
		signing.Respond(w, r)
	})
	var asking sync.Mutex
	m.HandleFunc("POST /camaras/descubrir", func(w http.ResponseWriter, r *http.Request) { // deja «pedir»; quien pregunta en la red del servidor escribe
		if wsdFolder == "" {
			signing.Respond(w, noWSD)
			return
		}
		asking.Lock()
		defer asking.Unlock()
		if x, err := wsd.Read(wsdFolder); err == nil && time.Since(x.Asked) < time.Minute {
			signing.Respond(w, fault.TooMany("Ya se preguntó hace menos de un minuto: espera un poco").T("error.camara.descubrir_tope"))
			return
		}
		since := time.Now().Add(-time.Second)
		if err := os.WriteFile(filepath.Join(wsdFolder, wsd.Request), nil, 0o660); err != nil {
			signing.Respond(w, fault.NotAvailable("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
			return
		}
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end) && r.Context().Err() == nil; time.Sleep(200 * time.Millisecond) {
			if x, err := wsd.Read(wsdFolder); err == nil && x.Asked.After(since) {
				signing.Respond(w, x)
				return
			}
		}
		signing.Respond(w, fault.NotAvailable("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
	})
	var underTest sync.Mutex
	m.HandleFunc("POST /camaras/probar", func(w http.ResponseWriter, r *http.Request) { // Una a la vez, a lo más 10 s, solo esos puertos
		var p home.Test
		if err := signing.Read(r, &p); err != nil {
			signing.Respond(w, err)
			return
		}
		if !underTest.TryLock() {
			signing.Respond(w, fault.TooMany("Ya hay una prueba en curso: espera a que termine").T("error.camara.probar_uno"))
			return
		}
		defer underTest.Unlock()
		ports := slices.Clone(home.TestPorts)
		if p.Port > 0 {
			ports = append(ports, p.Port)
		}
		signing.Respond(w, home.RunTest(r.Context(), p, ports))
	})
	m.HandleFunc("GET /conectores", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.States()) })
	m.HandleFunc("GET /conectores/secretos", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.Set()) })
	m.HandleFunc("GET /conectores/heredados", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.Legacy()) })
	m.HandleFunc("PUT /conectores/secretos", func(w http.ResponseWriter, r *http.Request) {
		var c map[string]*string
		if err := signing.Read(r, &c); err != nil {
			signing.Respond(w, err)
			return
		}
		if err := connectors.ChangeSecrets(c); err != nil {
			signing.Respond(w, fault.NotAvailable("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var blockTesting sync.Mutex
	m.HandleFunc("POST /conectores/{conector}/probar", func(w http.ResponseWriter, r *http.Request) { // una a la vez
		var b struct {
			Fields  map[string]any     `json:"campos"`
			Secrets map[string]*string `json:"secretos"`
		}
		if err := signing.Read(r, &b); err != nil {
			signing.Respond(w, err)
			return
		}
		if !blockTesting.TryLock() {
			signing.Respond(w, fault.TooMany("Ya hay una prueba en curso: espera a que termine").T("error.conector.prueba_ocupada"))
			return
		}
		defer blockTesting.Unlock()
		signing.Respond(w, connectors.RunTest(r.Context(), r.PathValue("conector"), b.Fields, b.Secrets))
	})
	var one sync.Mutex
	m.HandleFunc("PUT /camaras/{equipo}/secreto", func(w http.ResponseWriter, r *http.Request) {
		var c home.Credential
		if err := signing.Read(r, &c); err != nil {
			signing.Respond(w, err)
			return
		}
		if err := a.Set(r.PathValue("equipo"), c); err != nil {
			signing.Respond(w, fault.NotAvailable("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /ewc/config", func(w http.ResponseWriter, r *http.Request) {
		if configEWC == nil {
			signing.Respond(w, fault.NotAvailable("recolector", "El EWC no está configurado").T("error.recolector.ewc"))
			return
		}
		if !one.TryLock() {
			signing.Respond(w, fault.Conflict("ocupado", "Ya se está leyendo el EWC").T("error.recolector.ewc_ocupado"))
			return
		}
		defer one.Unlock()
		ctx, end := context.WithTimeout(r.Context(), 80*time.Second)
		defer end()
		d, err := configEWC(ctx)
		var f *fault.Failed
		if errors.As(err, &f) { // ya dice qué pasó (sin configurar)
			signing.Respond(w, f)
			return
		}
		if err != nil {
			signing.Respond(w, fault.Device("%v", err).T("error.recolector.otro", "motivo", err.Error()))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	m.HandleFunc("GET /bambu/portada", func(w http.ResponseWriter, r *http.Request) {
		if cover == nil {
			signing.Respond(w, fault.NotAvailable("bambu", "La impresora 3D no está configurada").T("error.bambu.sin_configurar"))
			return
		}
		d, err := cover(r.Context())
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	return m
}
