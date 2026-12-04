package vivo

import (
	"net/http"

	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/lectura"
)

// Interno atiende al recolector por su socket. Va detrás de firma.Exigir.
func (v *Vivo) Interno() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /lotes", func(w http.ResponseWriter, r *http.Request) {
		var l lectura.Lote
		if err := firma.Leer(r, &l); err != nil {
			firma.Responder(w, err)
			return
		}
		o, err := v.Recibir(r.Context(), l)
		if err != nil {
			firma.Responder(w, err)
			return
		}
		firma.Responder(w, o)
	})
	return m
}
