package server

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/sessions"
)

const heartbeat = 15 * time.Second

// shortcut: 400 días, lo más que dejan los navegadores; después la pared pide su llave. Renovar la cookie si estorba.
const wallCookie = 400 * 24 * 60 * 60

func session(x sessions.Session) api.Session {
	return api.Session{User: x.User, Role: api.Role(x.Role), Expires: x.Expires.UTC(),
		Preferences: preferences(x.Preferences)}
}

func preferences(p sessions.Preferences) api.Preferences {
	i := api.PreferencesLanguage(p.Language)
	return api.Preferences{Topic: api.PreferencesTopic(p.Topic), Level: api.PreferencesLevel(p.Level), ReduceMotion: p.ReduceMotion, Language: &i}
}

// conGalleta entrega la sesión con su cookie. __Host-: solo HTTPS, solo este servidor, sin dominio.
type withCookie struct {
	body   api.Login200JSONResponse
	secret string
	lasts  int
}

func (c withCookie) set(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: c.secret, Path: "/", MaxAge: c.lasts, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (c withCookie) VisitLoginResponse(w http.ResponseWriter) error {
	c.set(w)
	return c.body.VisitLoginResponse(w)
}

func (c withCookie) VisitWallLoginResponse(w http.ResponseWriter) error {
	c.set(w)
	return api.WallLogin200JSONResponse(c.body).VisitWallLoginResponse(w)
}

type noCookie struct{}

func (noCookie) VisitLogoutResponse(w http.ResponseWriter) error {
	withCookie{lasts: -1}.set(w)
	return api.Logout204Response{}.VisitLogoutResponse(w)
}

func (s *Server) Live(context.Context, api.LiveRequestObject) (api.LiveResponseObject, error) {
	return api.Live200JSONResponse{Ok: true}, nil
}

func (s *Server) Login(ctx context.Context, q api.LoginRequestObject) (api.LoginResponseObject, error) {
	p := de(ctx)
	ses, secret, err := s.Sessions.Login(ctx, q.Body.User, q.Body.Password, p.ip, p.r.UserAgent())
	if err != nil {
		return nil, err
	}
	s.closePrevious(ctx, p)
	return withCookie{api.Login200JSONResponse(session(ses)), secret, int(sessions.MaxLife / time.Second)}, nil
}

func (s *Server) WallLogin(ctx context.Context, q api.WallLoginRequestObject) (api.WallLoginResponseObject, error) {
	p := de(ctx)
	ses, secret, err := s.Sessions.WallLogin(ctx, q.Body.Key, p.ip, p.r.UserAgent())
	if err != nil {
		return nil, err
	}
	s.closePrevious(ctx, p)
	return withCookie{api.Login200JSONResponse(session(ses)), secret, wallCookie}, nil
}

// cerrarAnterior: la cookie con la que llegó, si seguía valiendo, ya no. Si falla, la nueva vale igual.
func (s *Server) closePrevious(ctx context.Context, p *request) {
	c, err := p.r.Cookie(cookie)
	if err != nil {
		return
	}
	if old, err := s.Sessions.Validate(ctx, c.Value); err == nil {
		_ = s.Sessions.Logout(ctx, old, p.ip)
	}
}

func (s *Server) WhoAmI(ctx context.Context, _ api.WhoAmIRequestObject) (api.WhoAmIResponseObject, error) {
	return api.WhoAmI200JSONResponse(session(de(ctx).ses)), nil
}

func (s *Server) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	p := de(ctx)
	return noCookie{}, s.Sessions.Logout(ctx, p.ses, p.ip)
}

func (s *Server) OwnPreferences(ctx context.Context, q api.OwnPreferencesRequestObject) (api.OwnPreferencesResponseObject, error) {
	p, err := s.Sessions.SavePreferences(ctx, de(ctx).ses, sessions.Preferences{Topic: string(q.Body.Topic), Level: string(q.Body.Level), ReduceMotion: q.Body.ReduceMotion, Language: string(or(q.Body.Language, ""))})
	return api.OwnPreferences200JSONResponse(preferences(p)), err
}

// flujo en vivo.
type stream struct {
	s   *Server
	ctx context.Context
	p   *request
}

func (s *Server) LiveEvents(ctx context.Context, _ api.LiveEventsRequestObject) (api.LiveEventsResponseObject, error) {
	return stream{s, ctx, de(ctx)}, nil
}

func (f stream) VisitLiveEventsResponse(w http.ResponseWriter) error {
	x, there := f.s.Events.Open(f.p.ses.ID, cmp.Or(f.p.ses.Account(), f.p.ses.Key()), f.p.r.Header.Get("Last-Event-ID"), f.p.ses.Role != sessions.Wall, f.p.ses.Role == sessions.Admin)
	if !there {
		return fault.TooMany("Hay demasiadas pantallas abiertas").T("error.sesion.pantallas")
	}
	defer f.s.Events.Close(x)
	c := http.NewResponseController(w)
	send := func(b []byte) error {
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
	start := "retry: 3000\n\n"
	if x.All { // ya no se tiene lo que se perdió: volver a pedir todo
		start += "event: inventario\ndata: {\"objeto\":\"todo\",\"id\":\"\",\"revision\":0}\n\n"
	}
	if send([]byte(start)) != nil {
		return nil
	}
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	for {
		select {
		case <-f.ctx.Done():
			return nil
		case <-f.s.end:
			return nil
		case e, continues := <-x.C:
			if !continues { // no alcanzó a leer: que se reconecte y reanude
				return nil
			}
			if !e.For(cmp.Or(f.p.ses.Account(), f.p.ses.Key()), f.p.ses.Role == sessions.Wall) {
				continue
			}
			if send(f.s.Events.Text(e, f.p.ses.Role == sessions.Wall, f.p.ses.Role == sessions.Admin)) != nil {
				return nil
			}
		case <-t.C:
			if !f.s.continues(f.ctx, f.p) { // salió, la revocaron o venció
				return nil
			}
			b, _ := time.Now().UTC().MarshalJSON()
			if send([]byte("event: latido\ndata: {\"cuando\":"+string(b)+"}\n\n")) != nil {
				return nil
			}
		}
	}
}

// sigue vigente la sesión del flujo. Mirar no cuenta como uso, salvo en la pared, que solo mira.
func (s *Server) continues(ctx context.Context, p *request) bool {
	g, err := p.r.Cookie(cookie)
	if err != nil {
		return false
	}
	if p.ses.Role == sessions.Wall {
		_, err = s.Sessions.Validate(ctx, g.Value)
	} else {
		_, err = s.Sessions.Watch(ctx, g.Value)
	}
	return err == nil
}

// Terminar corta los flujos abiertos (al apagar).
func (s *Server) Finish() { s.once.Do(func() { close(s.end) }) }
