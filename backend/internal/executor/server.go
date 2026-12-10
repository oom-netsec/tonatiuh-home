package executor

import (
	"net/http"
	"slices"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/signing"
)

// Other is another switch of the executor: its actions and its copier.
type Other struct {
	Key string
	A   *Actions
	C   *Copier
}

// Server serves the core over the socket. It sits behind signing.Require. g is the PIN guard; a and c, the main switch's (nil without
// a switch: every write says not_configured); others, the other switches: a request goes to the one with its key (in the body or in
// ?switch=), and a lookup by id to whichever has it.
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
		return nil, nil, fault.NotFound("There is no switch “%s”", keyName).T("error.switch.not_found", "key", keyName)
	}
	for _, x := range others {
		all = append(all, x.A)
	}
	// search: the first one that knows that id; if none, what the main one says (not found)
	search := func(f func(*Actions) error) error {
		err := error(fault.NotFound("That action doesn't exist").T("error.action.not_found"))
		for _, x := range all {
			if err = f(x); fault.From(err) == nil || fault.From(err).HTTP != http.StatusNotFound {
				return err
			}
		}
		return err
	}
	m.HandleFunc("GET /switches", func(w http.ResponseWriter, _ *http.Request) { // the ones that can be written to, the main one first
		l := []string{}
		if a != nil {
			l = append(l, "switch")
		}
		for _, x := range others {
			l = append(l, x.Key)
		}
		respond(w, l, nil)
	})
	m.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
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
	m.HandleFunc("POST /pin/set", func(w http.ResponseWriter, r *http.Request) { // 0.1: the first run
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
	m.HandleFunc("POST /actions", func(w http.ResponseWriter, r *http.Request) {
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
	m.HandleFunc("POST /light", func(w http.ResponseWriter, r *http.Request) {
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
	m.HandleFunc("GET /actions/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e orders.State
		err := search(func(x *Actions) (err error) { e, err = x.State(r.PathValue("id")); return err })
		respond(w, e, err)
	})
	m.HandleFunc("POST /plans", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Plan
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err == nil && x != a { // plans only on the main switch (as in the core)
			err = fault.Conflict("actions_only", "On “%s” there are no port plans for now: only on the main switch", o.Switch).T("error.switch.actions_only", "key", o.Switch)
		}
		if err != nil {
			signing.Respond(w, err)
			return
		}
		e, err := x.RunPlan(r.Context(), o)
		respond(w, e, err)
	})
	m.HandleFunc("GET /plans/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e orders.PlanState
		err := search(func(x *Actions) (err error) { e, err = x.PlanState(r.PathValue("id")); return err })
		respond(w, e, err)
	})
	m.HandleFunc("GET /permissions", func(w http.ResponseWriter, _ *http.Request) {
		l := []orders.Permission{}
		for _, x := range all {
			l = append(l, x.Permissions()...)
		}
		respond(w, l, nil)
	})
	m.HandleFunc("POST /permissions", func(w http.ResponseWriter, r *http.Request) {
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
	m.HandleFunc("DELETE /permissions/{id}", func(w http.ResponseWriter, r *http.Request) {
		var err error
		for _, x := range all { // only from the switch that has it; if none has it, it no longer runs: not an error
			if slices.ContainsFunc(x.Permissions(), func(p orders.Permission) bool { return p.ID == r.PathValue("id") }) {
				err = x.Remove(r.PathValue("id"))
				break
			}
		}
		respond(w, true, err)
	})
	m.HandleFunc("POST /permissions/{id}/run", func(w http.ResponseWriter, r *http.Request) {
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
	m.HandleFunc("GET /wifi/set", func(w http.ResponseWriter, r *http.Request) { respond(w, b.View(r.Context(), false), nil) })
	m.HandleFunc("POST /wifi", func(w http.ResponseWriter, r *http.Request) {
		var o orders.Block
		if err := signing.Read(r, &o); err != nil {
			signing.Respond(w, err)
			return
		}
		c, err := b.Change(r.Context(), o)
		respond(w, c, err)
	})
	m.HandleFunc("GET /wifi/changes/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := b.State(r.PathValue("id"))
		respond(w, c, err)
	})
	m.HandleFunc("GET /available", func(w http.ResponseWriter, r *http.Request) {
		x, _, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			signing.Respond(w, err)
			return
		}
		d, err := x.Available(r.Context())
		respond(w, d, err)
	})
	m.HandleFunc("GET /protected", func(w http.ResponseWriter, r *http.Request) {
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
	m.HandleFunc("POST /config/{which}", func(w http.ResponseWriter, r *http.Request) {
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

// noSwitch: the factory install has no switch; writing to it is not configured.
var noSwitch = fault.NotAvailable("not_configured", "No switch is configured in the executor").T("error.switch.not_configured").Con(map[string]any{"reason": "not_configured"})

func respond(w http.ResponseWriter, data any, err error) {
	if err != nil {
		data = err
	}
	signing.Respond(w, data)
}
