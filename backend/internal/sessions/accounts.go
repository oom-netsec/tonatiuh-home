package sessions

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

var userShape = regexp.MustCompile(`^[a-z0-9_.-]{3,30}$`)

// Account is a user.
type Account struct {
	ID, User, Name, Role string
	Active               bool
	LastIn               *time.Time
}

// Data is what can be set on an account; nil Password and Active = no change.
type Data struct {
	User, Name, Role string
	Password         *string
	Active           *bool
}

func (d Data) validate() error {
	switch {
	case !userShape.MatchString(d.User):
		return fault.Invalid("user", "Username: 3 to 30 lowercase letters, numbers, dots or hyphens").T("error.account.user")
	case strings.TrimSpace(d.Name) == "" || utf8.RuneCountInString(d.Name) > 60:
		return fault.Invalid("name", "The name is required, up to 60 characters").T("error.account.name", "n", 60)
	case d.Role != Admin && d.Role != Viewer:
		return fault.Invalid("role", "Unknown role").T("error.account.role")
	case d.Password != nil && (utf8.RuneCountInString(*d.Password) < minKey || len(*d.Password) > maxKey):
		return fault.Invalid("password", "The password must be %d to %d characters long", minKey, maxKey).T("error.account.password", "min", minKey, "max", maxKey)
	}
	return nil
}

const accountColumns = "id, user, name, role, active, last_login"

func readAccount(f interface{ Scan(...any) error }) (c Account, err error) {
	var last sql.NullInt64
	err = f.Scan(&c.ID, &c.User, &c.Name, &c.Role, &c.Active, &last)
	if last.Valid {
		t := time.Unix(last.Int64, 0).UTC()
		c.LastIn = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fault.NotFound("That user doesn't exist").T("error.account.not_found")
	}
	return c, err
}

// Accounts lists the users.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.b.Reads().QueryContext(ctx, "SELECT "+accountColumns+" FROM users ORDER BY user")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := []Account{}
	for rows.Next() {
		c, err := readAccount(rows)
		if err != nil {
			return nil, err
		}
		r = append(r, c)
	}
	return r, rows.Err()
}

// Create adds a user.
func (s *Service) Create(ctx context.Context, d Data, who, since string) (Account, error) {
	if err := d.validate(); err != nil {
		return Account{}, err
	}
	if d.Password == nil {
		return Account{}, fault.Invalid("password", "Password missing").T("error.account.missing_password")
	}
	h, err := hash(ctx, *d.Password)
	if err != nil {
		return Account{}, err
	}
	c := Account{ID: ids.New(), User: d.User, Name: d.Name, Role: d.Role, Active: d.Active == nil || *d.Active}
	return c, s.b.Tx(ctx, func(tx db.Querier) error {
		if err := s.free(ctx, tx, d.User, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO users (id, user, name, role, active, key, created) VALUES (?,?,?,?,?,?,?)",
			c.ID, c.User, c.Name, c.Role, c.Active, h, s.now().Unix()); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "create user", c.User, true, "role "+c.Role)
	})
}

func (s *Service) free(ctx context.Context, tx db.Querier, user, except string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE user = ? AND id <> ?", user, except).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fault.Conflict("duplicate_user", "That username is already taken").T("error.account.repeated")
	}
	return nil
}

// Edit changes a user. Changing the role or password, or deactivating it, closes its sessions.
func (s *Service) Edit(ctx context.Context, id string, d Data, who, since string) (Account, error) {
	if err := d.validate(); err != nil {
		return Account{}, err
	}
	var h *string
	if d.Password != nil {
		x, err := hash(ctx, *d.Password)
		if err != nil {
			return Account{}, err
		}
		h = &x
	}
	var c Account
	return c, s.b.Tx(ctx, func(tx db.Querier) (err error) {
		if c, err = readAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM users WHERE id = ?", id)); err != nil {
			return err
		}
		before := c
		if err := s.free(ctx, tx, d.User, id); err != nil {
			return err
		}
		c.User, c.Name, c.Role = d.User, d.Name, d.Role
		if d.Active != nil {
			c.Active = *d.Active
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET user = ?, name = ?, role = ?, active = ?, key = COALESCE(?, key) WHERE id = ?",
			c.User, c.Name, c.Role, c.Active, h, id); err != nil {
			return err
		}
		if err := s.adminRemains(ctx, tx); err != nil {
			return err
		}
		if before.Role != c.Role || !c.Active || h != nil {
			for _, q := range []string{"DELETE FROM sessions WHERE user = ?", "DELETE FROM user_devices WHERE user = ?"} {
				if _, err := tx.ExecContext(ctx, q, id); err != nil {
					return err
				}
			}
		}
		detail := "role " + c.Role
		if h != nil {
			detail += ", new password"
		}
		if !c.Active {
			detail += ", deactivated"
		}
		return s.record(ctx, tx, who, since, "edit user", c.User, true, detail)
	})
}

// Delete removes a user and closes its sessions.
func (s *Service) Delete(ctx context.Context, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		c, err := readAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM users WHERE id = ?", id))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", "panels "+id); err != nil { // they go with the account
			return err
		}
		if err := s.adminRemains(ctx, tx); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "delete user", c.User, true, "")
	})
}

func (s *Service) adminRemains(ctx context.Context, tx db.Querier) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role = 'admin' AND active").Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fault.Conflict("last_admin", "There must be at least one active administrator").T("error.account.last_admin")
	}
	return nil
}

// Key is a wall key (without its secret).
type Key struct {
	ID, Name, Language string
	Created            time.Time
	Last               *time.Time
}

// Keys lists the current keys.
func (s *Service) Keys(ctx context.Context) ([]Key, error) {
	rows, err := s.b.Reads().QueryContext(ctx, "SELECT id, name, created, last, preferences FROM wall_keys WHERE revoked IS NULL ORDER BY created")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := []Key{}
	for rows.Next() {
		var l Key
		var created int64
		var last sql.NullInt64
		var prefs string
		if err := rows.Scan(&l.ID, &l.Name, &created, &last, &prefs); err != nil {
			return nil, err
		}
		l.Created, l.Language = time.Unix(created, 0).UTC(), readPreferences(prefs).Language
		if last.Valid {
			t := time.Unix(last.Int64, 0).UTC()
			l.Last = &t
		}
		r = append(r, l)
	}
	return r, rows.Err()
}

// CreateKey returns the key and its secret, which is never shown again. Without a language, the factory default.
func (s *Service) CreateKey(ctx context.Context, name, language, who, since string) (Key, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 40 {
		return Key{}, "", fault.Invalid("name", "The name is required, up to 40 characters").T("error.account.name", "n", 40)
	}
	secret, h := newSecret()
	p := factoryDefault
	p.Language = cmp.Or(language, p.Language)
	j, err := json.Marshal(p)
	if err != nil {
		return Key{}, "", err
	}
	l := Key{ID: ids.New(), Name: name, Language: p.Language, Created: s.now().UTC().Truncate(time.Second)}
	err = s.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO wall_keys (id, name, fingerprint, created, preferences) VALUES (?,?,?,?,?)", l.ID, l.Name, h, l.Created.Unix(), string(j)); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "create wall key", name, true, "")
	})
	return l, secret, err
}

// RevokeKey invalidates it and closes its sessions.
func (s *Service) RevokeKey(ctx context.Context, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		var name string
		err := tx.QueryRowContext(ctx, "UPDATE wall_keys SET revoked = ? WHERE id = ? AND revoked IS NULL RETURNING name", s.now().Unix(), id).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.NotFound("Not found").T("error.request.not_found")
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE key = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", "wall panel "+id); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "revoke wall key", name, true, "")
	})
}

// IsAdmin reports whether that account (by its id) exists, is an administrator and is active.
func (s *Service) IsAdmin(ctx context.Context, account string) (bool, error) {
	var si bool
	err := s.b.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND role = 'admin' AND active)", account).Scan(&si)
	return si, err
}

// SetLanguage sets a freshly created account's language (the first run, 0.1).
func (s *Service) SetLanguage(ctx context.Context, account, language string) error {
	j, err := json.Marshal(Preferences{Language: language})
	if err != nil {
		return err
	}
	return s.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "UPDATE users SET preferences = ? WHERE id = ?", string(j), account)
		return err
	})
}

// HasAdmin reports whether some admin account is active. Without one, the first run is still pending.
func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	var n int
	err := s.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role = 'admin' AND active").Scan(&n)
	return n > 0, err
}
