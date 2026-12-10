package live

import (
	"net/http"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// Internal serves the collector over its socket. It sits behind signing.Require.
func (v *LiveHub) Internal() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /batches", func(w http.ResponseWriter, r *http.Request) {
		var l reading.Batch
		if err := signing.Read(r, &l); err != nil {
			signing.Respond(w, err)
			return
		}
		o, err := v.Receive(r.Context(), l)
		if err != nil {
			signing.Respond(w, err)
			return
		}
		signing.Respond(w, o)
	})
	return m
}
