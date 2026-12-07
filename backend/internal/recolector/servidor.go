package recolector

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/wsd"
)

// EstadoConector es lo que el recolector sabe de un conector: si corre y, si corre, su entrega más grande.
type EstadoConector struct {
	ID      string   `json:"id"`
	Estado  string   `json:"estado"` // apagado | incompleto | corre
	Falta   []string `json:"falta"`
	Error   string   `json:"error,omitempty"`
	MayorKb *int     `json:"mayorKb"`
	// MayorKbDesde: desde cuándo se mide MayorKb.
	MayorKbDesde *time.Time `json:"mayorKbDesde,omitempty"`
	// 0.2, el rearme: Bloque es el cambiado del bloque con que se armó (nulo: sin bloque); Armado, cuándo; Fallo, por qué no se
	// pudo armar con él.
	Bloque *time.Time `json:"bloque"`
	Armado *time.Time `json:"armado"`
	Fallo  string     `json:"fallo,omitempty"`
}

// Prueba de un bloque propuesto: una lectura, sin guardarlo. Tiempo: se pasó de su tope. Nunca trae secretos.
type Prueba struct {
	OK         bool    `json:"ok"`
	DuracionMs int     `json:"duracionMs"`
	Leido      []Leido `json:"leido"`
	Error      *string `json:"error"`
	Tiempo     bool    `json:"tiempo,omitempty"`
}

// Leido por fuente.
type Leido struct {
	Fuente  string  `json:"fuente"`
	Conteo  *int    `json:"conteo"`
	Version *string `json:"version"`
}

// Conectores: lo que el servidor necesita de los conectores vivos.
type Conectores interface {
	Estados() []EstadoConector
	Puestos() map[string]bool // los secretos con valor, solo el nombre
	CambiarSecretos(map[string]*string) error
	Probar(ctx context.Context, id string, campos map[string]any, secretos map[string]*string) Prueba
	Heredados() map[string]map[string]any // los bloques de recolector.json de antes de 0.2, para migrarlos
}

// Servidor atiende lo que el núcleo pide: guardar la contraseña de una cámara, la lectura pesada del EWC, la portada de la impresora 3D y cómo va
// cada conector. Va detrás de firma.Exigir.
func Servidor(a casa.Almacen, configEWC, portada func(context.Context) ([]byte, error), conectores Conectores, carpetaWSD string) http.Handler {
	m := http.NewServeMux()
	sinWSD := fallo.NoDisponible("recolector", "Descubrir cámaras no está configurado en esta instalación").T("error.camara.no_disponible")
	m.HandleFunc("GET /camaras/descubiertas", func(w http.ResponseWriter, _ *http.Request) { // Lo último que contestó la LAN
		if carpetaWSD == "" {
			firma.Responder(w, sinWSD)
			return
		}
		r, err := wsd.Leer(carpetaWSD)
		if errors.Is(err, os.ErrNotExist) {
			r, err = wsd.Resultado{Camaras: []wsd.Camara{}}, nil
		}
		if err != nil {
			firma.Responder(w, fallo.NoDisponible("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
			return
		}
		firma.Responder(w, r)
	})
	var pidiendo sync.Mutex
	m.HandleFunc("POST /camaras/descubrir", func(w http.ResponseWriter, r *http.Request) { // deja «pedir»; quien pregunta en la red del servidor escribe
		if carpetaWSD == "" {
			firma.Responder(w, sinWSD)
			return
		}
		pidiendo.Lock()
		defer pidiendo.Unlock()
		if x, err := wsd.Leer(carpetaWSD); err == nil && time.Since(x.Preguntado) < time.Minute {
			firma.Responder(w, fallo.Demasiados("Ya se preguntó hace menos de un minuto: espera un poco").T("error.camara.descubrir_tope"))
			return
		}
		desde := time.Now().Add(-time.Second)
		if err := os.WriteFile(filepath.Join(carpetaWSD, wsd.Pedir), nil, 0o660); err != nil {
			firma.Responder(w, fallo.NoDisponible("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
			return
		}
		for fin := time.Now().Add(6 * time.Second); time.Now().Before(fin) && r.Context().Err() == nil; time.Sleep(200 * time.Millisecond) {
			if x, err := wsd.Leer(carpetaWSD); err == nil && x.Preguntado.After(desde) {
				firma.Responder(w, x)
				return
			}
		}
		firma.Responder(w, fallo.NoDisponible("recolector", "No se pudo preguntar en la LAN").T("error.camara.descubrir_no"))
	})
	var probando sync.Mutex
	m.HandleFunc("POST /camaras/probar", func(w http.ResponseWriter, r *http.Request) { // Una a la vez, a lo más 10 s, solo esos puertos
		var p casa.Prueba
		if err := firma.Leer(r, &p); err != nil {
			firma.Responder(w, err)
			return
		}
		if !probando.TryLock() {
			firma.Responder(w, fallo.Demasiados("Ya hay una prueba en curso: espera a que termine").T("error.camara.probar_uno"))
			return
		}
		defer probando.Unlock()
		puertos := slices.Clone(casa.PuertosProbar)
		if p.Puerto > 0 {
			puertos = append(puertos, p.Puerto)
		}
		firma.Responder(w, casa.Probar(r.Context(), p, puertos))
	})
	m.HandleFunc("GET /conectores", func(w http.ResponseWriter, _ *http.Request) { firma.Responder(w, conectores.Estados()) })
	m.HandleFunc("GET /conectores/secretos", func(w http.ResponseWriter, _ *http.Request) { firma.Responder(w, conectores.Puestos()) })
	m.HandleFunc("GET /conectores/heredados", func(w http.ResponseWriter, _ *http.Request) { firma.Responder(w, conectores.Heredados()) })
	m.HandleFunc("PUT /conectores/secretos", func(w http.ResponseWriter, r *http.Request) {
		var c map[string]*string
		if err := firma.Leer(r, &c); err != nil {
			firma.Responder(w, err)
			return
		}
		if err := conectores.CambiarSecretos(c); err != nil {
			firma.Responder(w, fallo.NoDisponible("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var probandoBloque sync.Mutex
	m.HandleFunc("POST /conectores/{conector}/probar", func(w http.ResponseWriter, r *http.Request) { // una a la vez
		var b struct {
			Campos   map[string]any     `json:"campos"`
			Secretos map[string]*string `json:"secretos"`
		}
		if err := firma.Leer(r, &b); err != nil {
			firma.Responder(w, err)
			return
		}
		if !probandoBloque.TryLock() {
			firma.Responder(w, fallo.Demasiados("Ya hay una prueba en curso: espera a que termine").T("error.conector.prueba_ocupada"))
			return
		}
		defer probandoBloque.Unlock()
		firma.Responder(w, conectores.Probar(r.Context(), r.PathValue("conector"), b.Campos, b.Secretos))
	})
	var una sync.Mutex
	m.HandleFunc("PUT /camaras/{equipo}/secreto", func(w http.ResponseWriter, r *http.Request) {
		var c casa.Credencial
		if err := firma.Leer(r, &c); err != nil {
			firma.Responder(w, err)
			return
		}
		if err := a.Poner(r.PathValue("equipo"), c); err != nil {
			firma.Responder(w, fallo.NoDisponible("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /ewc/config", func(w http.ResponseWriter, r *http.Request) {
		if configEWC == nil {
			firma.Responder(w, fallo.NoDisponible("recolector", "El EWC no está configurado").T("error.recolector.ewc"))
			return
		}
		if !una.TryLock() {
			firma.Responder(w, fallo.Conflicto("ocupado", "Ya se está leyendo el EWC").T("error.recolector.ewc_ocupado"))
			return
		}
		defer una.Unlock()
		ctx, fin := context.WithTimeout(r.Context(), 80*time.Second)
		defer fin()
		d, err := configEWC(ctx)
		var f *fallo.Fallo
		if errors.As(err, &f) { // ya dice qué pasó (sin configurar)
			firma.Responder(w, f)
			return
		}
		if err != nil {
			firma.Responder(w, fallo.Equipo("%v", err).T("error.recolector.otro", "motivo", err.Error()))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	m.HandleFunc("GET /bambu/portada", func(w http.ResponseWriter, r *http.Request) {
		if portada == nil {
			firma.Responder(w, fallo.NoDisponible("bambu", "La impresora 3D no está configurada").T("error.bambu.sin_configurar"))
			return
		}
		d, err := portada(r.Context())
		if err != nil {
			firma.Responder(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	return m
}
