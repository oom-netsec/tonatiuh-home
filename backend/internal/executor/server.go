package executor

import (
	"net/http"
	"slices"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
)

// Otro switch del ejecutor: sus acciones y su copiador.
type Other struct {
	Key string
	A   *Actions
	C   *Copier
}

// Servidor atiende al núcleo por el socket. Va detrás de firma.Exigir. g es la guardia del PIN; a y c, los del principal (nulos sin
// switch: cada escritura dice no_configurado); otros, los demás switches: lo que se pide va al de su clave (en el cuerpo o en ?switch=),
// y lo que se busca por id, al que lo tenga.
func Server(g *Guard, a *Actions, c *Copier, light *Light, b *Blocks, others ...Other) http.Handler {
	m := http.NewServeMux()
	var all []*Actions
	if a != nil {
		all = append(all, a)
	}
	de := func(keyName string) (*Actions, *Copier, error) {
		if (keyName == "" || keyName == "switch") && a == nil {
			return nil, nil, noSwitch
		}
		if keyName == "" || keyName == "switch" {
			return a, c, nil
		}
		for _, x := range others {
			if x.Key == keyName {
				return x.A, x.C, nil
			}
		}
		return nil, nil, fault.NotFound("No hay un switch «%s»", keyName).T("error.switch.not_found", "key", keyName)
	}
	for _, x := range others {
		all = append(all, x.A)
	}
	// buscar: el primero que conoce ese id; si ninguno, lo que dice el principal (no existe)
	search := func(f func(*Actions) error) error {
		err := error(fault.NotFound("Esa acción no existe").T("error.action.not_found"))
		for _, x := range all {
			if err = f(x); fault.From(err) == nil || fault.From(err).HTTP != http.StatusNotFound {
				return err
			}
		}
		return err
	}
	m.HandleFunc("GET /switches", func(w http.ResponseWriter, _ *http.Request) { // a los que se puede escribir, el principal primero
		l := []string{}
		if a != nil {
			l = append(l, "switch")
		}
		for _, x := range others {
			l = append(l, x.Key)
		}
		respond(w, l, nil)
	})
	m.HandleFunc("GET /salud", func(w http.ResponseWriter, _ *http.Request) {
		signing.Respond(w, map[string]bool{"pin": g.Active()})
	})
	m.HandleFunc("POST /pin", func(w http.ResponseWriter, r *http.Request) {
		var o orders.PIN
		err := signing.Read(r, &o)
		if err == nil {
			err = g.Verify(o.PIN)
		}
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /pin/fijar", func(w http.ResponseWriter, r *http.Request) { // 0.1: el primer arranque
		var o orders.PIN
		err := signing.Read(r, &o)
		if err == nil {
			err = g.Set(o.PIN)
		}
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /acciones", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Action
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err != nil {
			signing.Respond(w, err)
			return
		}
		e, err := x.Run(r.Context(), o)
		respond(w, e, err)
	})
	m.HandleFunc("POST /luz", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Light
		err := signing.Read(r, &o)
		if err == nil {
			err = light.Set(r.Context(), o.On)
		}
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("GET /acciones/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e orders.State
		err := search(func(x *Actions) (err error) { e, err = x.State(r.PathValue("id")); return err })
		respond(w, e, err)
	})
	m.HandleFunc("POST /planes", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Plan
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err == nil && x != a { // planes, solo en el principal (como en el núcleo)
			err = fault.Conflict("actions_only", "En «%s» por ahora no hay planes de puerto: solo en el principal", o.Switch).T("error.switch.actions_only", "key", o.Switch)
		}
		if err != nil {
			signing.Respond(w, err)
			return
		}
		e, err := x.RunPlan(r.Context(), o)
		respond(w, e, err)
	})
	m.HandleFunc("GET /planes/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e orders.PlanState
		err := search(func(x *Actions) (err error) { e, err = x.PlanState(r.PathValue("id")); return err })
		respond(w, e, err)
	})
	m.HandleFunc("GET /permisos", func(w http.ResponseWriter, _ *http.Request) {
		l := []orders.Permission{}
		for _, x := range all {
			l = append(l, x.Permissions()...)
		}
		respond(w, l, nil)
	})
	m.HandleFunc("POST /permisos", func(w http.ResponseWriter, r *http.Request) {
		var o orders.NewPermission
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err != nil {
			signing.Respond(w, err)
			return
		}
		p, err := x.Allow(r.Context(), o)
		respond(w, p, err)
	})
	m.HandleFunc("DELETE /permisos/{id}", func(w http.ResponseWriter, r *http.Request) {
		var err error
		for _, x := range all { // solo del switch que lo tiene; si ninguno lo tiene, ya no corre: no es error
			if slices.ContainsFunc(x.Permissions(), func(p orders.Permission) bool { return p.ID == r.PathValue("id") }) {
				err = x.Remove(r.PathValue("id"))
				break
			}
		}
		respond(w, true, err)
	})
	m.HandleFunc("POST /permisos/{id}/correr", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Occasion
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		var e orders.State
		err := search(func(x *Actions) (err error) { e, err = x.RunPermission(r.Context(), r.PathValue("id"), o); return err })
		respond(w, e, err)
	})
	m.HandleFunc("GET /wifi", func(w http.ResponseWriter, r *http.Request) { respond(w, b.View(r.Context(), true), nil) })
	m.HandleFunc("GET /wifi/puesto", func(w http.ResponseWriter, r *http.Request) { respond(w, b.View(r.Context(), false), nil) })
	m.HandleFunc("POST /wifi", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Block
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		c, err := b.Change(r.Context(), o)
		respond(w, c, err)
	})
	m.HandleFunc("GET /wifi/cambios/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := b.State(r.PathValue("id"))
		respond(w, c, err)
	})
	m.HandleFunc("GET /disponibles", func(w http.ResponseWriter, r *http.Request) {
		x, _, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			signing.Respond(w, err)
			return
		}
		d, err := x.Available(r.Context())
		respond(w, d, err)
	})
	m.HandleFunc("GET /protegidos", func(w http.ResponseWriter, r *http.Request) {
		x, _, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			signing.Respond(w, err)
			return
		}
		p, err := x.Protected(r.Context())
		respond(w, p, err)
	})
	m.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		_, x, err := de(r.URL.Query().Get("switch"))
		if err == nil {
			err = x.Ready()
		}
		respond(w, true, err)
	})
	m.HandleFunc("POST /config/{cual}", func(w http.ResponseWriter, r *http.Request) {
		_, x, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			signing.Respond(w, err)
			return
		}
		d, err := x.Copy(r.Context(), r.PathValue("which"))
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	return m
}

// sinSwitch: la instalación de fábrica no tiene switch; escribir en él no está configurado.
var noSwitch = fault.NotAvailable("not_configured", "No hay switch configurado en el ejecutor").T("error.switch.not_configured").Con(map[string]any{"reason": "not_configured"})

func respond(w http.ResponseWriter, data any, err error) {
	if err != nil {
		data = err
	}
	signing.Respond(w, data)
}
