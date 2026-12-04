package ejecutor

import (
	"net/http"
	"slices"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ordenes"
)

// Otro switch del ejecutor (1.12): sus acciones y su copiador.
type Otro struct {
	Clave string
	A     *Acciones
	C     *Copiador
}

// Servidor atiende al núcleo por el socket. Va detrás de firma.Exigir. g es la guardia del PIN; a y c, los del principal (nulos sin
// switch: cada escritura dice no_configurado); otros, los demás switches: lo que se pide va al de su clave (en el cuerpo o en ?switch=),
// y lo que se busca por id, al que lo tenga.
func Servidor(g *Guardia, a *Acciones, c *Copiador, luz *Luz, b *Bloqueos, otros ...Otro) http.Handler {
	m := http.NewServeMux()
	var todas []*Acciones
	if a != nil {
		todas = append(todas, a)
	}
	de := func(clave string) (*Acciones, *Copiador, error) {
		if (clave == "" || clave == "switch") && a == nil {
			return nil, nil, sinSwitch
		}
		if clave == "" || clave == "switch" {
			return a, c, nil
		}
		for _, x := range otros {
			if x.Clave == clave {
				return x.A, x.C, nil
			}
		}
		return nil, nil, fallo.NoExiste("No hay un switch «%s»", clave).T("error.switch.no_existe", "clave", clave)
	}
	for _, x := range otros {
		todas = append(todas, x.A)
	}
	// buscar: el primero que conoce ese id; si ninguno, lo que dice el principal (no existe)
	buscar := func(f func(*Acciones) error) error {
		err := error(fallo.NoExiste("Esa acción no existe").T("error.accion.no_existe"))
		for _, x := range todas {
			if err = f(x); fallo.De(err) == nil || fallo.De(err).HTTP != http.StatusNotFound {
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
		for _, x := range otros {
			l = append(l, x.Clave)
		}
		responder(w, l, nil)
	})
	m.HandleFunc("GET /salud", func(w http.ResponseWriter, _ *http.Request) {
		firma.Responder(w, map[string]bool{"pin": g.Activa()})
	})
	m.HandleFunc("POST /pin", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.PIN
		err := firma.Leer(r, &o)
		if err == nil {
			err = g.Verificar(o.PIN)
		}
		if err != nil {
			firma.Responder(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /pin/fijar", func(w http.ResponseWriter, r *http.Request) { // 0.1: el primer arranque
		var o ordenes.PIN
		err := firma.Leer(r, &o)
		if err == nil {
			err = g.Fijar(o.PIN)
		}
		if err != nil {
			firma.Responder(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /acciones", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.Accion
		if err := firma.Leer(r, &o); err != nil {
			firma.Responder(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err != nil {
			firma.Responder(w, err)
			return
		}
		e, err := x.Ejecutar(r.Context(), o)
		responder(w, e, err)
	})
	m.HandleFunc("POST /luz", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.Luz
		err := firma.Leer(r, &o)
		if err == nil {
			err = luz.Poner(r.Context(), o.Encendida)
		}
		if err != nil {
			firma.Responder(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("GET /acciones/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e ordenes.Estado
		err := buscar(func(x *Acciones) (err error) { e, err = x.Estado(r.PathValue("id")); return err })
		responder(w, e, err)
	})
	m.HandleFunc("POST /planes", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.Plan
		if err := firma.Leer(r, &o); err != nil {
			firma.Responder(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err == nil && x != a { // planes, solo en el principal (como en el núcleo)
			err = fallo.Conflicto("solo_acciones", "En «%s» por ahora no hay planes de puerto: solo en el principal", o.Switch).T("error.switch.solo_acciones", "clave", o.Switch)
		}
		if err != nil {
			firma.Responder(w, err)
			return
		}
		e, err := x.EjecutarPlan(r.Context(), o)
		responder(w, e, err)
	})
	m.HandleFunc("GET /planes/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e ordenes.EstadoPlan
		err := buscar(func(x *Acciones) (err error) { e, err = x.EstadoPlan(r.PathValue("id")); return err })
		responder(w, e, err)
	})
	m.HandleFunc("GET /permisos", func(w http.ResponseWriter, _ *http.Request) {
		l := []ordenes.Permiso{}
		for _, x := range todas {
			l = append(l, x.Permisos()...)
		}
		responder(w, l, nil)
	})
	m.HandleFunc("POST /permisos", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.PermisoNuevo
		if err := firma.Leer(r, &o); err != nil {
			firma.Responder(w, err)
			return
		}
		x, _, err := de(o.Switch)
		if err != nil {
			firma.Responder(w, err)
			return
		}
		p, err := x.Permitir(r.Context(), o)
		responder(w, p, err)
	})
	m.HandleFunc("DELETE /permisos/{id}", func(w http.ResponseWriter, r *http.Request) {
		var err error
		for _, x := range todas { // solo del switch que lo tiene; si ninguno lo tiene, ya no corre: no es error
			if slices.ContainsFunc(x.Permisos(), func(p ordenes.Permiso) bool { return p.ID == r.PathValue("id") }) {
				err = x.Quitar(r.PathValue("id"))
				break
			}
		}
		responder(w, true, err)
	})
	m.HandleFunc("POST /permisos/{id}/correr", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.Ocasion
		if err := firma.Leer(r, &o); err != nil {
			firma.Responder(w, err)
			return
		}
		var e ordenes.Estado
		err := buscar(func(x *Acciones) (err error) { e, err = x.CorrerPermiso(r.Context(), r.PathValue("id"), o); return err })
		responder(w, e, err)
	})
	m.HandleFunc("GET /wifi", func(w http.ResponseWriter, r *http.Request) { responder(w, b.Ver(r.Context(), true), nil) })
	m.HandleFunc("GET /wifi/puesto", func(w http.ResponseWriter, r *http.Request) { responder(w, b.Ver(r.Context(), false), nil) })
	m.HandleFunc("POST /wifi", func(w http.ResponseWriter, r *http.Request) {
		var o ordenes.Bloqueo
		if err := firma.Leer(r, &o); err != nil {
			firma.Responder(w, err)
			return
		}
		c, err := b.Cambiar(r.Context(), o)
		responder(w, c, err)
	})
	m.HandleFunc("GET /wifi/cambios/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := b.Estado(r.PathValue("id"))
		responder(w, c, err)
	})
	m.HandleFunc("GET /disponibles", func(w http.ResponseWriter, r *http.Request) {
		x, _, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			firma.Responder(w, err)
			return
		}
		d, err := x.Disponibles(r.Context())
		responder(w, d, err)
	})
	m.HandleFunc("GET /protegidos", func(w http.ResponseWriter, r *http.Request) {
		x, _, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			firma.Responder(w, err)
			return
		}
		p, err := x.Protegidos(r.Context())
		responder(w, p, err)
	})
	m.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		_, x, err := de(r.URL.Query().Get("switch"))
		if err == nil {
			err = x.Listo()
		}
		responder(w, true, err)
	})
	m.HandleFunc("POST /config/{cual}", func(w http.ResponseWriter, r *http.Request) {
		_, x, err := de(r.URL.Query().Get("switch"))
		if err != nil {
			firma.Responder(w, err)
			return
		}
		d, err := x.Copiar(r.Context(), r.PathValue("cual"))
		if err != nil {
			firma.Responder(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	return m
}

// sinSwitch: la instalación de fábrica no tiene switch; escribir en él no está configurado.
var sinSwitch = fallo.NoDisponible("no_configurado", "No hay switch configurado en el ejecutor").T("error.switch.no_configurado").Con(map[string]any{"motivo": "no_configurado"})

func responder(w http.ResponseWriter, datos any, err error) {
	if err != nil {
		datos = err
	}
	firma.Responder(w, datos)
}
