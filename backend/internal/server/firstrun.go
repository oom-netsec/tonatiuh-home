package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/atomic"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/sessions"
)

// SettingsFile: what was answered in the first run, in the settings folder. The collector reads it to turn on the speed test.
const SettingsFile = "settings.json"

// Settings of the installation (0.1).
type Settings struct {
	Language string `json:"language"`
	Speed    bool   `json:"speed"`
	Provider string `json:"provider,omitempty"`
	Home     string `json:"home,omitempty"`
}

func (s *Server) settingsPath() string {
	return filepath.Join(cmp.Or(s.c.Settings, s.c.Data), SettingsFile)
}

func (s *Server) settings() (a Settings) {
	b, err := os.ReadFile(s.settingsPath())
	if err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return
}

// caFingerprint: SHA-256 of the local CA's certificate (DER). Accepts the file in PEM or DER.
func (s *Server) caFingerprint() (string, error) {
	b, err := readCA(s.c.CA)
	if err != nil {
		return "", fault.NotAvailable("no_data", "There is no local CA yet: wait for the gateway to start").T("error.no_data.ca")
	}
	if p, _ := pem.Decode(b); p != nil {
		b = p.Bytes
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func (s *Server) FirstRun(context.Context, api.FirstRunRequestObject) (api.FirstRunResponseObject, error) {
	h, err := s.caFingerprint()
	if err != nil {
		return nil, err
	}
	return api.FirstRun200JSONResponse{Pending: s.First.Pending(), CaFingerprint: h}, nil
}

func (s *Server) ClaimFirstRun(ctx context.Context, q api.ClaimFirstRunRequestObject) (api.ClaimFirstRunResponseObject, error) {
	f, expires, err := s.First.Claim(q.Body.Code, s.actor(ctx).Since) // the limit is per origin (audit 0.3)
	if err != nil {
		return nil, err
	}
	return api.ClaimFirstRun200JSONResponse{Token: f, Expires: expires}, nil
}

// FinishFirstRun: the admin account, its language, the settings and, last, the PIN on the executor; all under the first-run lock
// (Do). If something fails, the token stays valid and retrying with it does not repeat what is done: the account created with that
// token is reused, and the PIN goes last because setting it twice gives 409.
func (s *Server) FinishFirstRun(ctx context.Context, q api.FinishFirstRunRequestObject) (api.FinishFirstRunResponseObject, error) {
	b := q.Body
	a := Settings{Language: "en", Speed: true, Provider: o(b.Provider, ""), Home: o(b.Home, "")}
	if b.Language != nil {
		a.Language = string(*b.Language)
	}
	if b.Speed != nil {
		a.Speed = *b.Speed
	}
	since := s.actor(ctx).Since
	resumed := s.First.Resumed() // there is already an admin and only the PIN is missing: no other account is created
	err := s.First.Do(b.Token, func() error {
		h := &s.firstDone
		if h.token != b.Token {
			*h = firstDone{token: b.Token}
		}
		if !resumed && h.user != b.Admin.User {
			c, err := s.Sessions.Create(ctx, sessions.Data{User: b.Admin.User, Name: b.Admin.User, Role: sessions.Admin, Password: &b.Admin.Password}, "first run", since)
			if err != nil {
				return err
			}
			h.user, h.account = b.Admin.User, c.ID
		}
		if h.account != "" {
			if err := s.Sessions.SetLanguage(ctx, h.account, a.Language); err != nil {
				return err
			}
		}
		j, _ := json.Marshal(a)
		t := s.settingsPath()
		if err := atomic.Write(t, j, 0o640); err != nil { // the collector reads it through its group
			return err
		}
		if h.pin == b.Pin { // already set with this token: what came after failed (saving that it finished)
			return nil
		}
		if err := s.Actions.SetPIN(ctx, b.Pin); err != nil {
			return err
		}
		h.pin = b.Pin
		return nil
	})
	if err != nil {
		return nil, err
	}
	return api.FinishFirstRun204Response{}, nil
}

// firstDone: what the wizard already did with a token, so a retry does not repeat it. Only touched under the first-run lock.
type firstDone struct{ token, user, account, pin string }

// readCA from a path or from a URL on the edge (Caddy keeps its CA 0600 under another user: the core cannot read it from disk).
func readCA(where string) ([]byte, error) {
	if !strings.HasPrefix(where, "http://") && !strings.HasPrefix(where, "https://") {
		return os.ReadFile(where)
	}
	h := &http.Client{Timeout: 3 * time.Second}
	r, err := h.Get(where)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the edge answered %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 64<<10))
}

// MoveSettings, at startup (0.1 to 0.2): in 0.1 the settings file lived in the data folder. If the settings folder has none and the
// data folder does, it is copied (0640: the collector reads it through its group) and logged; the old one stays.
func (s *Server) MoveSettings(ctx context.Context) error {
	old, newer := filepath.Join(s.c.Data, SettingsFile), s.settingsPath()
	if filepath.Clean(old) == filepath.Clean(newer) {
		return nil
	}
	if _, err := os.Stat(newer); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b, err := os.ReadFile(old)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := atomic.Write(newer, b, 0o640); err != nil {
		return err
	}
	return s.Book.Append(ctx, auditlog.AuditEntry{Who: "core", Since: "core", What: "settings moved", OK: true, Detail: "from " + old + " to " + newer})
}
