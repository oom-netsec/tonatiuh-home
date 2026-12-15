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
		y := key(x)
		if z, there := m[x.ID]; there {
			y.Panel = uidP(&z.ID)
		}
		r = append(r, y)
	}
	return r, err
}

func key(x sessions.Key) api.WallKey {
	i := api.WallKeyLanguage(x.Language)
	return api.WallKey{Id: uid(x.ID), Name: x.Name, Created: x.Created, Last: x.Last, Language: &i}
}

func (s *Server) CreateWallKey(ctx context.Context, q api.CreateWallKeyRequestObject) (api.CreateWallKeyResponseObject, error) {
	p := de(ctx)
	l, secret, err := s.Sessions.CreateKey(ctx, q.Body.Name, string(o(q.Body.Language, "")), p.ses.User, p.ip)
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

// errorText: the key of a source's error as the asker sees it: the reasons that have one (TP-Link, Bambu rejected) and the public
// text; a device's own words (the admin's raw error) have none.
func errorText(err *string) *texts.Text {
	var t texts.Text
	switch {
	case err == nil:
		return nil
	case whySource[*err] != "":
		t = texts.T(whySource[*err])
	case *err == (&fault.Failed{}).Public().Message:
		t = texts.T("error.device.not_answering")
	default:
		return nil
	}
	return &t
}

// publicError: a source's error carries the collector's addresses, users and URLs; outside the admin, the public text.
func publicError(e *string) *string {
	if e == nil || whySource[*e] != "" { // those carry nothing secret
		return e
	}
	m := (&fault.Failed{Message: *e}).Public().Message
	return &m
}

// PublishSource on the live stream: complete only to the admin.
func (s *Server) PublishSource(f live.Source) {
	s.Events.PublishAdmin("source", s.Source(f, f.Error), s.Source(f, publicError(f.Error)))
}

// Source in the contract's shape (it also goes out on the live stream).
// err: the one the asker sees (complete or public).
func (s *Server) Source(f live.Source, err *string) api.Source {
	r := api.Source{Id: f.ID, State: api.SourceState(f.State), LastGood: f.LastGood, Error: err, IntervalS: f.EveryS}
	t := texts.Texts{}
	if k := errorText(err); k != nil {
		t["error"] = *k
	}
	datum := func(k string) any { // from the key/value pairs
		for i := 0; i+1 < len(f.DataNote); i += 2 {
			if f.DataNote[i] == k {
				return f.DataNote[i+1]
			}
		}
		return nil
	}
	switch f.Note { // what is worth knowing about a healthy source
	case "source.probes.nothing":
		r.Note = new("Nothing to measure: the inventory has no devices to watch and the default gateway is unknown")
	case "source.probes.gateway":
		r.Note = new(fmt.Sprintf("The inventory has no devices to watch: measuring the default gateway (%v)", datum("ip")))
	case "source.syslog.dropped":
		r.Note = new(fmt.Sprintf("Not stored since it started: %v from devices that aren't in the inventory and %v debug or over the limit", datum("foreign"), datum("dropped")))
	}
	if r.Note != nil {
		t["note"] = texts.T(f.Note, f.DataNote...)
	}
	if len(t) > 0 {
		r.Texts = inAPI(t)
	}
	return r
}

// whySource: the source errors that are public by design (no addresses, users or URLs) with their key: they travel like this to the
// viewer and the wall too, in both languages. The others are covered with the generic one.
var whySource = map[string]string{reading.TplinkBusy: "tplink.busy", reading.TplinkBlocked: "tplink.blocked", reading.TplinkPassword: "tplink.password",
	reading.TplinkOwnSession: "tplink.own_session", reading.TplinkRejection: "tplink.rejection", bambu.ErrRejected.Error(): "error.bambu.rejected"}

var contractVersion string // the embedded contract's; read at startup

func (s *Server) About(context.Context, api.AboutRequestObject) (api.AboutResponseObject, error) {
	m, c := usage()
	return api.About200JSONResponse{Version: s.c.Version, Commit: s.c.Commit, Contract: contractVersion, MemoryMb: float32(m), CpuPct: float32(c), Since: notZero(s.Since), Available: s.available(),
		DocsBase: docsBase(s.c.Repo, s.c.Version), DeviceReportUrl: deviceReport(s.c.Repo), SiteBase: siteBase(s.c.Repo, s.c.Version)}, nil
}

var release = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

// docsBase: the guides of the running version; a build that is not a release reads main. Without a repo (development), nil.
func docsBase(repo, version string) *string {
	if !repoShape.MatchString(repo) {
		return nil
	}
	r := repo + "blob/main/"
	if release.MatchString(version) {
		r = repo + "blob/v" + version + "/"
	}
	return &r
}

// repoShape: what the linker may set as the repository (https, a host, a path, a final «/»); anything else gives no links, so a
// hand-built binary with a bad -X bootstrap.Repo never puts it in a page.
var repoShape = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~-]+)+/$`)

// siteBase: the docs site (GitHub Pages) of the running release, derived from the repository: only https://github.com/<owner>/<repo>
// has one. Any other host or form, or a build that is not a published release (x.y.z), gives none.
func siteBase(repo, version string) *string {
	m := githubRepo.FindStringSubmatch(repo)
	if m == nil || !published.MatchString(version) {
		return nil
	}
	name := m[2]
	if n := len(name) - len(".git"); n >= 0 && strings.EqualFold(name[n:], ".git") { // a clone URL's .git, in any case, is not part of the name
		name = name[:n]
	}
	if name == "" || name == "." || name == ".." {
		return nil
	}
	r := "https://" + strings.ToLower(m[1]) + ".github.io/" + name + "/v" + version + "/"
	return &r
}

// published: the site has only released versions (x.y.z); an -rc build has no pages there and the app falls back to docsBase.
var published = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

var githubRepo = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)/?$`)

func deviceReport(repo string) *string {
	if !repoShape.MatchString(repo) {
		return nil
	}
	r := repo + "issues/new?template=device_report.yml"
	return &r
}

// Started records when this version first started, and returns it. No new table: in settings.
func Started(ctx context.Context, b *db.Base, version string, now time.Time) (since time.Time, err error) {
	err = b.Tx(ctx, func(tx db.Querier) error {
		var j string
		var x struct {
			Since   time.Time `json:"since"`
			Version string    `json:"version"`
		}
		// An earlier version stored it as 'version since', which versions read as a device: it is moved once.
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO settings SELECT 'about since', value FROM settings WHERE key = 'version since'"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = 'version since'"); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'about since'").Scan(&j)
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
			_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES ('about since', ?)", string(d))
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

// available: what desplegar.sh left from the laptop. The server never looks for it on the internet. Missing, damaged or malformed: nil.
func (s *Server) available() *api.AvailableVersion {
	if s.c.Notices == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(s.c.Notices, "available.json"), os.O_RDONLY|syscall.O_NONBLOCK, 0) // a pipe doesn't block anyone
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

// usage of the core: resident memory in MB and average CPU of one core since it started.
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
