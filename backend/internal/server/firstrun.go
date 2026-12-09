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

// ArchivoAjustes: lo que se contestó en el primer arranque, en la carpeta de datos. El recolector lo lee para encender velocidad.
const SettingsFile = "ajustes.json"

// Ajustes de la instalación (0.1).
type Settings struct {
	Language string `json:"idioma"`
	Speed    bool   `json:"velocidad"`
	Provider string `json:"proveedor,omitempty"`
	Home     string `json:"casa,omitempty"`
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

// huellaCA: SHA-256 del certificado (DER) de la CA local. Acepta el archivo en PEM o DER.
func (s *Server) caFingerprint() (string, error) {
	b, err := readCA(s.c.CA)
	if err != nil {
		return "", fault.NotAvailable("sin_datos", "Todavía no hay CA local: espera a que arranque la puerta").T("error.sin_datos.ca")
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

// TerminarPrimerArranque: la cuenta admin, su idioma, los ajustes y, al final, el PIN en el ejecutor; todo bajo el candado del primer
// arranque (Hacer). Si algo falla, la ficha sigue valiendo y reintentar con ella no repite lo ya hecho: la cuenta creada con esa ficha
// se reusa, y el PIN va al final porque fijarlo dos veces da 409.
func (s *Server) FinishFirstRun(ctx context.Context, q api.FinishFirstRunRequestObject) (api.FinishFirstRunResponseObject, error) {
	b := q.Body
	a := Settings{Language: "en", Speed: true, Provider: or(b.Provider, ""), Home: or(b.Home, "")}
	if b.Language != nil {
		a.Language = string(*b.Language)
	}
	if b.Speed != nil {
		a.Speed = *b.Speed
	}
	since := s.actor(ctx).Since
	resumed := s.First.Resumed() // ya hay admin y solo falta el PIN: no se crea otra cuenta
	err := s.First.Do(b.Token, func() error {
		h := &s.firstDone
		if h.token != b.Token {
			*h = firstDone{token: b.Token}
		}
		if !resumed && h.user != b.Admin.User {
			c, err := s.Sessions.Create(ctx, sessions.Data{User: b.Admin.User, Name: b.Admin.User, Role: sessions.Admin, Password: &b.Admin.Password}, "primer arranque", since)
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
		if err := atomic.Write(t, j, 0o640); err != nil { // el recolector lo lee por grupo
			return err
		}
		if h.pin == b.Pin { // ya puesto con esta ficha: falló lo de después (guardar que se terminó)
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

// primerHecho: lo que ya hizo el asistente con una ficha, para que reintentar no lo repita. Solo se toca bajo el candado del primer arranque.
type firstDone struct{ token, user, account, pin string }

// leerCA de una ruta o de una URL de la puerta (Caddy guarda su CA 0600 con otro usuario: el núcleo no la puede leer del disco).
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
		return nil, fmt.Errorf("la puerta dijo %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 64<<10))
}

// MoverAjustes, al arrancar (de 0.1 a 0.2): en 0.1 ajustes.json quedaba en la carpeta de datos. Si en la de ajustes no hay y en datos
// sí, se copia (0640: el recolector lo lee por grupo) y se anota; el viejo se queda.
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
	return s.Book.Append(ctx, auditlog.AuditEntry{Who: "núcleo", Since: "núcleo", What: "ajustes movidos", OK: true, Detail: "de " + old + " a " + newer})
}
