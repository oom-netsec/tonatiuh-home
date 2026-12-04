package servidor

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/sesiones"
)

const latido = 15 * time.Second

// shortcut: 400 días, lo más que dejan los navegadores; después la pared pide su llave. Renovar la cookie si estorba.
const galletaPared = 400 * 24 * 60 * 60

func sesion(x sesiones.Sesion) api.Sesion {
	return api.Sesion{Usuario: x.Usuario, Rol: api.Rol(x.Rol), Expira: x.Expira.UTC(),
		Preferencias: preferencias(x.Preferencias)}
}

func preferencias(p sesiones.Preferencias) api.Preferencias {
	i := api.PreferenciasIdioma(p.Idioma)
	return api.Preferencias{Tema: api.PreferenciasTema(p.Tema), Nivel: api.PreferenciasNivel(p.Nivel), ReducirMovimiento: p.ReducirMovimiento, Idioma: &i}
}

// conGalleta entrega la sesión con su cookie. __Host-: solo HTTPS, solo este servidor, sin dominio.
type conGalleta struct {
	cuerpo  api.Entrar200JSONResponse
	secreto string
	dura    int
}

func (c conGalleta) poner(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: galleta, Value: c.secreto, Path: "/", MaxAge: c.dura, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (c conGalleta) VisitEntrarResponse(w http.ResponseWriter) error {
	c.poner(w)
	return c.cuerpo.VisitEntrarResponse(w)
}

func (c conGalleta) VisitEntrarParedResponse(w http.ResponseWriter) error {
	c.poner(w)
	return api.EntrarPared200JSONResponse(c.cuerpo).VisitEntrarParedResponse(w)
}

type sinGalleta struct{}

func (sinGalleta) VisitSalirResponse(w http.ResponseWriter) error {
	conGalleta{dura: -1}.poner(w)
	return api.Salir204Response{}.VisitSalirResponse(w)
}

func (s *Servidor) Viva(context.Context, api.VivaRequestObject) (api.VivaResponseObject, error) {
	return api.Viva200JSONResponse{Ok: true}, nil
}

func (s *Servidor) Entrar(ctx context.Context, q api.EntrarRequestObject) (api.EntrarResponseObject, error) {
	p := de(ctx)
	ses, secreto, err := s.Sesiones.Entrar(ctx, q.Body.Usuario, q.Body.Contrasena, p.ip, p.r.UserAgent())
	if err != nil {
		return nil, err
	}
	s.cerrarAnterior(ctx, p)
	return conGalleta{api.Entrar200JSONResponse(sesion(ses)), secreto, int(sesiones.MaximaVida / time.Second)}, nil
}

func (s *Servidor) EntrarPared(ctx context.Context, q api.EntrarParedRequestObject) (api.EntrarParedResponseObject, error) {
	p := de(ctx)
	ses, secreto, err := s.Sesiones.EntrarPared(ctx, q.Body.Llave, p.ip, p.r.UserAgent())
	if err != nil {
		return nil, err
	}
	s.cerrarAnterior(ctx, p)
	return conGalleta{api.Entrar200JSONResponse(sesion(ses)), secreto, galletaPared}, nil
}

// cerrarAnterior: la cookie con la que llegó, si seguía valiendo, ya no (1.16). Si falla, la nueva vale igual.
func (s *Servidor) cerrarAnterior(ctx context.Context, p *peticion) {
	c, err := p.r.Cookie(galleta)
	if err != nil {
		return
	}
	if vieja, err := s.Sesiones.Validar(ctx, c.Value); err == nil {
		_ = s.Sesiones.Salir(ctx, vieja, p.ip)
	}
}

func (s *Servidor) QuienSoy(ctx context.Context, _ api.QuienSoyRequestObject) (api.QuienSoyResponseObject, error) {
	return api.QuienSoy200JSONResponse(sesion(de(ctx).ses)), nil
}

func (s *Servidor) Salir(ctx context.Context, _ api.SalirRequestObject) (api.SalirResponseObject, error) {
	p := de(ctx)
	return sinGalleta{}, s.Sesiones.Salir(ctx, p.ses, p.ip)
}

func (s *Servidor) PreferenciasPropias(ctx context.Context, q api.PreferenciasPropiasRequestObject) (api.PreferenciasPropiasResponseObject, error) {
	p, err := s.Sesiones.GuardarPreferencias(ctx, de(ctx).ses, sesiones.Preferencias{Tema: string(q.Body.Tema), Nivel: string(q.Body.Nivel), ReducirMovimiento: q.Body.ReducirMovimiento, Idioma: string(o(q.Body.Idioma, ""))})
	return api.PreferenciasPropias200JSONResponse(preferencias(p)), err
}

// flujo en vivo.
type flujo struct {
	s   *Servidor
	ctx context.Context
	p   *peticion
}

func (s *Servidor) EventosVivos(ctx context.Context, _ api.EventosVivosRequestObject) (api.EventosVivosResponseObject, error) {
	return flujo{s, ctx, de(ctx)}, nil
}

func (f flujo) VisitEventosVivosResponse(w http.ResponseWriter) error {
	x, hay := f.s.Eventos.Abrir(f.p.ses.ID, cmp.Or(f.p.ses.Cuenta(), f.p.ses.Llave()), f.p.r.Header.Get("Last-Event-ID"), f.p.ses.Rol != sesiones.Pared, f.p.ses.Rol == sesiones.Admin)
	if !hay {
		return fallo.Demasiados("Hay demasiadas pantallas abiertas").T("error.sesion.pantallas")
	}
	defer f.s.Eventos.Cerrar(x)
	c := http.NewResponseController(w)
	mandar := func(b []byte) error {
		if err := c.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		return c.Flush()
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	inicio := "retry: 3000\n\n"
	if x.Todo { // ya no se tiene lo que se perdió: volver a pedir todo
		inicio += "event: inventario\ndata: {\"objeto\":\"todo\",\"id\":\"\",\"revision\":0}\n\n"
	}
	if mandar([]byte(inicio)) != nil {
		return nil
	}
	t := time.NewTicker(latido)
	defer t.Stop()
	for {
		select {
		case <-f.ctx.Done():
			return nil
		case <-f.s.fin:
			return nil
		case e, sigue := <-x.C:
			if !sigue { // no alcanzó a leer: que se reconecte y reanude
				return nil
			}
			if !e.Para(cmp.Or(f.p.ses.Cuenta(), f.p.ses.Llave()), f.p.ses.Rol == sesiones.Pared) {
				continue
			}
			if mandar(f.s.Eventos.Texto(e, f.p.ses.Rol == sesiones.Pared, f.p.ses.Rol == sesiones.Admin)) != nil {
				return nil
			}
		case <-t.C:
			if !f.s.sigue(f.ctx, f.p) { // salió, la revocaron o venció
				return nil
			}
			b, _ := time.Now().UTC().MarshalJSON()
			if mandar([]byte("event: latido\ndata: {\"cuando\":"+string(b)+"}\n\n")) != nil {
				return nil
			}
		}
	}
}

// sigue vigente la sesión del flujo. Mirar no cuenta como uso, salvo en la pared, que solo mira.
func (s *Servidor) sigue(ctx context.Context, p *peticion) bool {
	g, err := p.r.Cookie(galleta)
	if err != nil {
		return false
	}
	if p.ses.Rol == sesiones.Pared {
		_, err = s.Sesiones.Validar(ctx, g.Value)
	} else {
		_, err = s.Sesiones.Mirar(ctx, g.Value)
	}
	return err == nil
}

// Terminar corta los flujos abiertos (al apagar).
func (s *Servidor) Terminar() { s.unaVez.Do(func() { close(s.fin) }) }
