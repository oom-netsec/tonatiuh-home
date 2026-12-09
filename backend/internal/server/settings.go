package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/live"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
	"unicode/utf8"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/sessions"
)

func user(c sessions.Account) api.User {
	return api.User{Id: uid(c.ID), User: c.User, Name: c.Name, Role: api.UserRole(c.Role), Active: c.Active, LastLogin: c.LastIn}
}

func dataOf(n api.NewUser) sessions.Data {
	return sessions.Data{User: n.User, Name: n.Name, Role: string(n.Role), Password: n.Password, Active: n.Active}
}

func (s *Server) ListUsers(ctx context.Context, _ api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	l, err := s.Sessions.Accounts(ctx)
	r := api.ListUsers200JSONResponse{}
	for _, c := range l {
		r = append(r, user(c))
	}
	return r, err
}

func (s *Server) CreateUser(ctx context.Context, q api.CreateUserRequestObject) (api.CreateUserResponseObject, error) {
	p := de(ctx)
	c, err := s.Sessions.Create(ctx, dataOf(*q.Body), p.ses.User, p.ip)
	return api.CreateUser201JSONResponse(user(c)), err
}

func (s *Server) EditUser(ctx context.Context, q api.EditUserRequestObject) (api.EditUserResponseObject, error) {
	p := de(ctx)
	c, err := s.Sessions.Edit(ctx, q.User, dataOf(*q.Body), p.ses.User, p.ip)
	return api.EditUser200JSONResponse(user(c)), err
}

func (s *Server) DeleteUser(ctx context.Context, q api.DeleteUserRequestObject) (api.DeleteUserResponseObject, error) {
	p := de(ctx)
	return api.DeleteUser204Response{}, s.Sessions.Delete(ctx, q.User, p.ses.User, p.ip)
}

func (s *Server) ListSessions(ctx context.Context, _ api.ListSessionsRequestObject) (api.ListSessionsResponseObject, error) {
	l, err := s.Sessions.Open(ctx)
	r := api.ListSessions200JSONResponse{}
	for _, x := range l {
		r = append(r, api.OpenSession{Id: uid(x.ID), User: x.User, Since: x.Since, Device: x.Device, Start: x.Start, Last: x.Last, Current: x.ID == de(ctx).ses.ID})
	}
	return r, err
}

func (s *Server) CloseSession(ctx context.Context, q api.CloseSessionRequestObject) (api.CloseSessionResponseObject, error) {
	p := de(ctx)
	return api.CloseSession204Response{}, s.Sessions.Close(ctx, q.Session, p.ses.User, p.ip)
}

func (s *Server) ListWallKeys(ctx context.Context, _ api.ListWallKeysRequestObject) (api.ListWallKeysResponseObject, error) {
	l, err := s.Sessions.Keys(ctx)
	r := api.ListWallKeys200JSONResponse{}
	if err != nil {
		return nil, err
	}
	m, err := s.Sets.FromWall(ctx)
	for _, x := range l {
		and := key(x)
		if z, there := m[x.ID]; there {
			and.Panel = uidP(&z.ID)
		}
		r = append(r, and)
	}
	return r, err
}

func key(x sessions.Key) api.WallKey {
	i := api.WallKeyLanguage(x.Language)
	return api.WallKey{Id: uid(x.ID), Name: x.Name, Created: x.Created, Last: x.Last, Language: &i}
}

func (s *Server) CreateWallKey(ctx context.Context, q api.CreateWallKeyRequestObject) (api.CreateWallKeyResponseObject, error) {
	p := de(ctx)
	l, secret, err := s.Sessions.CreateKey(ctx, q.Body.Name, string(or(q.Body.Language, "")), p.ses.User, p.ip)
	return api.CreateWallKey201JSONResponse{Key: secret, Data: key(l)}, err
}

func (s *Server) RevokeWallKey(ctx context.Context, q api.RevokeWallKeyRequestObject) (api.RevokeWallKeyResponseObject, error) {
	p := de(ctx)
	return api.RevokeWallKey204Response{}, s.Sessions.RevokeKey(ctx, q.Key, p.ses.User, p.ip)
}

func (s *Server) Sources(ctx context.Context, _ api.SourcesRequestObject) (api.SourcesResponseObject, error) {
	r := api.Sources200JSONResponse{}
	admin := de(ctx).ses.Role == sessions.Admin
	for _, f := range s.LiveHub.Sources() {
		if !admin {
			f.Error = publicError(f.Error)
		}
		r = append(r, s.Source(f, f.Error))
	}
	return r, nil
}

// errorPublico: el error de una fuente trae direcciones, usuarios y URLs del recolector; fuera del admin, el texto público.
func publicError(e *string) *string {
	if e == nil || whySource[*e] != "" { // esos no traen nada secreto
		return e
	}
	m := (&fault.Failed{Message: *e}).Public().Message
	return &m
}

// PublicarFuente por el flujo en vivo: completo solo al admin.
func (s *Server) PublishSource(f live.Source) {
	s.Events.PublishAdmin("fuente", s.Source(f, f.Error), s.Source(f, publicError(f.Error)))
}

// Fuente en la forma del contrato (también sale por el flujo en vivo).
// err: el que ve quien lo pide (completo o público).
func (s *Server) Source(f live.Source, err *string) api.Source {
	r := api.Source{Id: f.ID, State: api.SourceState(f.State), LastGood: f.LastGood, Error: err, IntervalS: f.EveryS}
	t := texts.Texts{}
	if err != nil {
		if k := whySource[*err]; k != "" { // TP-Link y Bambu rechazada: el porqué en los dos idiomas
			t["error"] = texts.T(k)
		}
	}
	datum := func(k string) any { // from the key/value pairs
		for i := 0; i+1 < len(f.DataNote); i += 2 {
			if f.DataNote[i] == k {
				return f.DataNote[i+1]
			}
		}
		return nil
	}
	switch f.Note { // lo que conviene saber de una fuente sana
	case "fuente.sondas.nada":
		r.Note = new("Nada que medir: el inventario no tiene equipos que vigilar y no se conoce la puerta de enlace")
	case "fuente.sondas.puerta":
		r.Note = new(fmt.Sprintf("El inventario no tiene equipos que vigilar: se mide la puerta de enlace (%v)", datum("ip")))
	case "fuente.syslog.descartados":
		r.Note = new(fmt.Sprintf("Sin guardar desde que arrancó: %v de equipos que no están en el inventario y %v de depuración o de más", datum("ajenos"), datum("descartados")))
	}
	if r.Note != nil {
		t["nota"] = texts.T(f.Note, f.DataNote...)
	}
	if len(t) > 0 {
		r.Texts = inAPI(t)
	}
	return r
}

// porqueFuente: los errores de fuente públicos por diseño (sin direcciones, usuarios ni URLs) con su clave: viajan así también al lector
// y a la pared, en los dos idiomas. Los demás se tapan con el genérico.
var whySource = map[string]string{reading.TplinkBusy: "tplink.ocupado", reading.TplinkBlocked: "tplink.bloqueado", reading.TplinkPassword: "tplink.contrasena",
	reading.TplinkOwnSession: "tplink.sesion_propia", reading.TplinkRejection: "tplink.rechazo", bambu.ErrRejected.Error(): "error.bambu.rechazada"}

var contractVersion string // la del contrato incrustado; se lee al arrancar

func (s *Server) About(context.Context, api.AboutRequestObject) (api.AboutResponseObject, error) {
	m, c := usage()
	return api.About200JSONResponse{Version: s.c.Version, Commit: s.c.Commit, Contract: contractVersion, MemoryMb: float32(m), CpuPct: float32(c), Since: notZero(s.Since), Available: s.available()}, nil
}

// Arranco anota cuándo arrancó por primera vez esta versión, y lo devuelve. Sin tabla nueva: en ajustes.
func Started(ctx context.Context, b *db.Base, version string, now time.Time) (since time.Time, err error) {
	err = b.Tx(ctx, func(tx db.Querier) error {
		var j string
		var x struct {
			Version string    `json:"version"`
			Since   time.Time `json:"desde"`
		}
		// Una versión anterior la guardaba como 'version desde', que versiones leía como un equipo: se muda una vez.
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO ajustes SELECT 'acerca desde', valor FROM ajustes WHERE clave = 'version desde'"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = 'version desde'"); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = 'acerca desde'").Scan(&j)
		if err == nil && json.Unmarshal([]byte(j), &x) == nil && x.Version == version {
			since = x.Since
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		x.Version, x.Since, since = version, now.UTC(), now.UTC()
		d, err := json.Marshal(x)
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES ('acerca desde', ?)", string(d))
		}
		return err
	})
	return since, err
}

var (
	listVersion   = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}-[0-9a-f]{10}(-[a-z0-9]+)*$`)
	readyCommit   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	readyContract = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// disponible: lo que dejó desplegar.sh desde la laptop. El servidor nunca lo busca en internet. Ausente, dañado o con algo fuera de forma: nulo.
func (s *Server) available() *api.AvailableVersion {
	if s.c.Notices == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(s.c.Notices, "disponible.json"), os.O_RDONLY|syscall.O_NONBLOCK, 0) // una tubería no detiene a nadie
	if err != nil {
		return nil
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() {
		return nil
	}
	d, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	var x api.AvailableVersion
	if err != nil || len(d) > 64<<10 || json.Unmarshal(d, &x) != nil || !listVersion.MatchString(x.Version) || !readyCommit.MatchString(x.Commit) ||
		!readyContract.MatchString(x.Contract) || x.Prepared.IsZero() || len(x.Changes) > 40 || len(x.Steps) > 10 {
		return nil
	}
	for _, l := range [][]string{x.Changes, x.Steps} {
		for _, t := range l {
			if utf8.RuneCountInString(t) > 300 || !utf8.ValidString(t) {
				return nil
			}
		}
	}
	x.Changes, x.Steps = orCmp(x.Changes), orCmp(x.Steps)
	x.New = x.Version != s.c.Version && (s.Since.IsZero() || x.Prepared.After(s.Since))
	return &x
}

var start = time.Now()

// consumo del núcleo: memoria residente en MB y CPU promedio de un núcleo desde que arrancó.
func usage() (mb, pct float64) {
	if d, err := os.ReadFile("/proc/self/statm"); err == nil {
		if f := strings.Fields(string(d)); len(f) > 1 {
			p, _ := strconv.ParseFloat(f[1], 64)
			mb = p * float64(os.Getpagesize()) / (1 << 20)
		}
	} else {
		x := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
		metrics.Read(x)
		mb = float64(x[0].Value.Uint64()) / (1 << 20)
	}
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		s := float64(u.Utime.Sec+u.Stime.Sec) + float64(u.Utime.Usec+u.Stime.Usec)/1e6
		pct = 100 * s / max(1, time.Since(start).Seconds())
	}
	return math.Round(mb*10) / 10, math.Round(pct*100) / 100
}
