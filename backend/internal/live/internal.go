package live

import (
	"net/http"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// Interno atiende al recolector por su socket. Va detrás de firma.Exigir.
func (v *LiveHub) Internal() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /lotes", func(w http.ResponseWriter, r *http.Request) {
		var l reading.Batch
		if err := signing.Read(r, &l); err != nil {
			signing.Respond(w, err)
			return
		}
		or, err := v.Receive(r.Context(), l)
		if err != nil {
			signing.Respond(w, err)
			return
		}
		signing.Respond(w, or)
	})
	return m
}
