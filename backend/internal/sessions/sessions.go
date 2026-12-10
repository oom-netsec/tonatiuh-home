// Package sessions handles users, sessions and wall keys: who is who and how long it lasts.
package sessions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

const (
	NoUse       = 12 * time.Hour      // closed if unused
	MaxLife     = 30 * 24 * time.Hour // and in any case after 30 days, except the wall
	touchEvery  = time.Minute         // «last» is not written more often than this (SD card)
	window      = 15 * time.Minute
	maxSessions = 20 // live per account or key: the oldest is closed
)

// Roles.
const (
	Admin  = "admin"
	Viewer = "viewer"
	Wall   = "wall"
)

// Account returns the session's account; empty for a wall.
func (s Session) Account() string {
	if s.userID == nil {
		return ""
	}
	return *s.userID
}

// Key returns the wall's key; empty for an account.
func (s Session) Key() string {
	if s.key == nil {
		return ""
	}
	return *s.key
}

// Preferences of whoever is looking.
type Preferences struct {
	Theme        string `json:"theme"`
	Level        string `json:"level"`
	ReduceMotion bool   `json:"reduceMotion"`
	Language     string `json:"language"` // es | en
}

var factoryDefault = Preferences{Theme: "gold", Level: "auto", Language: "en"} // English is the canonical language since 0.3

// Session is a valid session.
type Session struct {
	ID, User, Role string // User: account name or «wall: name»
	userID, key    *string
	Expires        time.Time
	Preferences    Preferences
}

// Service manages accounts and sessions on the operations database.
type Service struct {
	b         *db.Base
	bit       *auditlog.AuditLog
	now       func() time.Time
	byPair    *bound // account + IP
	byIP      *bound
	byAccount *bound
	good      *bound // logins that did open a session, per account or key (B11)
	decoy     string
}

// New prepares the service.
func New(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, now func() time.Time) (*Service, error) {
	s, err := hash(ctx, "decoy: spends the same time on an account that does not exist")
	if err != nil {
		return nil, err
	}
	return &Service{b: b, bit: bit, now: now, decoy: s, byPair: newLimit(5, window, now), byIP: newLimit(20, window, now), byAccount: newLimit(30, window, now), good: newLimit(20, window, now)}, nil
}

func (s *Service) record(ctx context.Context, tx db.Querier, who, since, what, object string, ok bool, detail string) error {
	return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(object), OK: ok, Detail: detail})
}

// Login checks user and password and opens a session. It returns the cookie's secret.
func (s *Service) Login(ctx context.Context, user, password, since, device string) (Session, string, error) {
	account := strings.ToLower(strings.TrimSpace(user))
	if len(account) > 30 || len(password) > maxKey {
		account, password = "", ""
	}
	if s.good.full(account) { // only someone who knows the password fills it: checked before spending the Argon2
		return Session{}, "", tooMany()
	}
	pair := account + "\x00" + since
	if !s.byPair.take(pair) {
		return Session{}, "", tooMany()
	}
	if !s.byIP.take(since) {
		return Session{}, "", tooMany()
	}
	// the per-account limit stops whoever tries from many IPs; a device the account already signed in from neither uses it up nor
	// suffers it (nobody locks the owner out of their own iPad), and it still has its per account+IP and per IP limits
	known, err := s.known(ctx, account, since)
	if err != nil {
		return Session{}, "", err
	}
	if !known && !s.byAccount.take(account) {
		return Session{}, "", tooMany()
	}
	var id, role, saved string
	var active bool
	err = s.b.Reads().QueryRowContext(ctx, "SELECT id, role, key, active FROM users WHERE user = ?", account).Scan(&id, &role, &saved, &active)
	exists := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		saved, err = s.decoy, nil
	}
	if err != nil {
		return Session{}, "", err
	}
	// if whoever tries drops the connection, the attempt is still checked and recorded
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer end()
	good, err := matches(ctx, password, saved)
	if err != nil {
		return Session{}, "", err
	}
	if !good || !exists || !active {
		who := "unknown"
		if exists { // a name that does not exist is not stored: it is often the password typed into the wrong field
			who = account
		}
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			return s.record(ctx, tx, who, since, "login", "", false, "wrong username or password")
		}); err != nil {
			return Session{}, "", err
		}
		return Session{}, "", fault.NoSession("credential", "Wrong username or password").T("error.session.credential")
	}
	s.byPair.forget(pair)
	s.byIP.ret(since)
	if !known {
		s.byAccount.ret(account)
	}
	if !s.good.take(account) {
		return Session{}, "", tooMany()
	}
	return s.open(ctx, &id, nil, saved, account, since, device)
}

// WallLogin opens a read-only session with a device's key.
func (s *Service) WallLogin(ctx context.Context, key, since, device string) (Session, string, error) {
	if !s.byIP.take(since) {
		return Session{}, "", tooMany()
	}
	var id, name string
	err := s.b.Reads().QueryRowContext(ctx, "SELECT id, name FROM wall_keys WHERE fingerprint = ? AND revoked IS NULL", fingerprint(key)).Scan(&id, &name)
	ctx = context.WithoutCancel(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			return s.record(ctx, tx, "unknown", since, "wall login", "", false, "unknown or revoked key")
		}); err != nil {
			return Session{}, "", err
		}
		return Session{}, "", fault.NoSession("credential", "Unknown or revoked key").T("error.session.key")
	}
	if err != nil {
		return Session{}, "", err
	}
	s.byIP.ret(since)
	if !s.good.take("llave " + id) {
		return Session{}, "", tooMany()
	}
	return s.open(ctx, nil, &id, "", "wall: "+name, since, device)
}

// known reports whether that account signed in from that IP in the last 30 days.
func (s *Service) known(ctx context.Context, account, since string) (si bool, err error) {
	err = s.b.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM user_devices a JOIN users u ON u.id = a.user WHERE u.user = ? AND a.since = ? AND a.last > ?)",
		account, since, s.now().Add(-MaxLife).Unix()).Scan(&si)
	return si, err
}

func tooMany() error {
	return fault.TooMany("Too many attempts. Wait 15 minutes.").T("error.session.too_many")
}

// open opens a session, if the password (keyName) or the key still hold: they may have changed while being checked.
func (s *Service) open(ctx context.Context, user, key *string, keyName, who, since, device string) (Session, string, error) {
	secret, h := newSecret()
	t := s.now().Unix()
	err := s.b.Tx(ctx, func(tx db.Querier) error {
		var ok bool
		q, args := "SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND key = ? AND active)", []any{user, keyName}
		if key != nil {
			q, args = "SELECT EXISTS (SELECT 1 FROM wall_keys WHERE id = ? AND revoked IS NULL)", []any{key}
		}
		if err := tx.QueryRowContext(ctx, q, args...).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fault.NoSession("credential", "Wrong username or password").T("error.session.credential")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sessions VALUES (?,?,?,?,?,?,?,?)", ids.New(), h, user, key, since, trim(device, 200), t, t); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE (user IS ?1 AND key IS ?2) AND id NOT IN (
			SELECT id FROM sessions WHERE user IS ?1 AND key IS ?2 ORDER BY start DESC, rowid DESC LIMIT ?3)`, user, key, maxSessions); err != nil {
			return err
		}
		var id *string
		q, id = "UPDATE users SET last_login = ? WHERE id = ?", user
		if key != nil {
			q, id = "UPDATE wall_keys SET last = ? WHERE id = ?", key
		}
		if _, err := tx.ExecContext(ctx, q, t, *id); err != nil {
			return err
		}
		what := "login"
		if key != nil {
			what = "wall login"
		} else if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO user_devices VALUES (?,?,?)", *user, since, t); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, what, "", true, "")
	})
	if err != nil {
		return Session{}, "", err
	}
	ses, err := s.Validate(ctx, secret)
	return ses, secret, err
}

func trim(t string, n int) string {
	t = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == utf8.RuneError {
			return -1
		}
		return r
	}, t)
	if r := []rune(t); len(r) > n {
		return string(r[:n])
	}
	return t
}

// Validate returns the secret's session, or a 401. It extends «last».
func (s *Service) Validate(ctx context.Context, secret string) (Session, error) {
	return s.validate(ctx, secret, true)
}

// Watch is Validate without counting as use.
func (s *Service) Watch(ctx context.Context, secret string) (Session, error) {
	return s.validate(ctx, secret, false)
}

func (s *Service) validate(ctx context.Context, secret string, use bool) (Session, error) {
	var ses Session
	var user, role, wall sql.NullString
	var active sql.NullBool
	var prefs string
	var start, last int64
	var revoked sql.NullInt64
	err := s.b.Reads().QueryRowContext(ctx, `SELECT s.id, s.user, s.key, s.start, s.last, u.user, u.role, u.active, l.name, l.revoked, COALESCE(u.preferences, l.preferences)
		FROM sessions s LEFT JOIN users u ON u.id = s.user LEFT JOIN wall_keys l ON l.id = s.key WHERE s.fingerprint = ?`, fingerprint(secret)).
		Scan(&ses.ID, &ses.userID, &ses.key, &start, &last, &user, &role, &active, &wall, &revoked, &prefs)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, noSession()
	}
	if err != nil {
		return Session{}, err
	}
	t := s.now()
	limit := time.Unix(start, 0).Add(MaxLife)
	ses.Expires = time.Unix(last, 0).Add(NoUse)
	if ses.key == nil && limit.Before(ses.Expires) { // the wall has no maximum life: it closes when its key is revoked or unused
		ses.Expires = limit
	}
	if !t.Before(ses.Expires) || (ses.userID != nil && !active.Bool) || revoked.Valid {
		return Session{}, noSession()
	}
	ses.User, ses.Role = user.String, role.String
	if ses.key != nil {
		ses.User, ses.Role = "wall: "+wall.String, Wall
	}
	ses.Preferences = readPreferences(prefs)
	if use && t.Sub(time.Unix(last, 0)) >= touchEvery {
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "UPDATE sessions SET last = ? WHERE id = ?", t.Unix(), ses.ID)
			return err
		}); err != nil {
			return Session{}, err
		}
		ses.Expires = t.Add(NoUse)
		if ses.key == nil && limit.Before(ses.Expires) {
			ses.Expires = limit
		}
	}
	return ses, nil
}

func noSession() error {
	return fault.NoSession("no_session", "Sign in first").T("error.session.login")
}

func readPreferences(t string) Preferences {
	p := factoryDefault
	if t != "" {
		if err := json.Unmarshal([]byte(t), &p); err != nil {
			return factoryDefault
		}
	}
	return p
}

// Logout closes the session.
func (s *Service) Logout(ctx context.Context, ses Session, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", ses.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, ses.User, since, "logout", "", true, "")
	})
}

// SavePreferences saves those of the own account or wall.
func (s *Service) SavePreferences(ctx context.Context, ses Session, p Preferences) (Preferences, error) {
	err := s.b.Tx(ctx, func(tx db.Querier) error {
		table, id := "users", ses.userID
		if ses.key != nil {
			table, id = "wall_keys", ses.key
		}
		if p.Language == "" { // unchanged unless given; read here: another screen may have changed it
			var before string
			if err := tx.QueryRowContext(ctx, "SELECT preferences FROM "+table+" WHERE id = ?", *id).Scan(&before); err != nil {
				return err
			}
			p.Language = readPreferences(before).Language
		}
		j, err := json.Marshal(p)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE "+table+" SET preferences = ? WHERE id = ?", string(j), *id)
		return err
	})
	return p, err
}

// Open is a session in the administrator's list.
type Open struct {
	ID, User, Since, Device string
	Start, Last             time.Time
}

// Open lists the current sessions.
func (s *Service) Open(ctx context.Context) ([]Open, error) {
	t := s.now()
	rows, err := s.b.Reads().QueryContext(ctx, `SELECT s.id, COALESCE(u.user, 'wall: ' || l.name), s.since, s.device, s.start, s.last
		FROM sessions s LEFT JOIN users u ON u.id = s.user LEFT JOIN wall_keys l ON l.id = s.key
		WHERE s.last > ? AND (s.key IS NOT NULL OR s.start > ?) ORDER BY s.last DESC`, t.Add(-NoUse).Unix(), t.Add(-MaxLife).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := []Open{}
	for rows.Next() {
		var a Open
		var ini, last int64
		if err := rows.Scan(&a.ID, &a.User, &a.Since, &a.Device, &ini, &last); err != nil {
			return nil, err
		}
		a.Start, a.Last = time.Unix(ini, 0).UTC(), time.Unix(last, 0).UTC()
		r = append(r, a)
	}
	return r, rows.Err()
}

// Close revokes a session.
func (s *Service) Close(ctx context.Context, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		if err := one(tx.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id)); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "close session", id, true, "")
	})
}

// Prune deletes expired sessions.
func (s *Service) Prune(ctx context.Context) error {
	t := s.now()
	return s.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE last <= ? OR (key IS NULL AND start <= ?)", t.Add(-NoUse).Unix(), t.Add(-MaxLife).Unix())
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM user_devices WHERE last <= ?", t.Add(-MaxLife).Unix())
		}
		return err
	})
}

func one(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, fault.NotFound("Not found").T("error.request.not_found"))
	}
	return nil
}
