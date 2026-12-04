package servidor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/sesiones"
)

// ArchivoAjustes: lo que se contestó en el primer arranque, en la carpeta de datos. El recolector lo lee para encender velocidad.
const ArchivoAjustes = "ajustes.json"

// Ajustes de la instalación (0.1).
type Ajustes struct {
	Idioma    string `json:"idioma"`
	Velocidad bool   `json:"velocidad"`
	Proveedor string `json:"proveedor,omitempty"`
	Casa      string `json:"casa,omitempty"`
}

func (s *Servidor) ajustes() (a Ajustes) {
	b, err := os.ReadFile(filepath.Join(s.c.Datos, ArchivoAjustes))
	if err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return
}

// huellaCA: SHA-256 del certificado (DER) de la CA local. Acepta el archivo en PEM o DER.
func (s *Servidor) huellaCA() (string, error) {
	b, err := os.ReadFile(s.c.CA)
	if err != nil {
		return "", fallo.NoDisponible("sin_datos", "Todavía no hay CA local: espera a que arranque la puerta").T("error.sin_datos.ca")
	}
	if p, _ := pem.Decode(b); p != nil {
		b = p.Bytes
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func (s *Servidor) PrimerArranque(context.Context, api.PrimerArranqueRequestObject) (api.PrimerArranqueResponseObject, error) {
	h, err := s.huellaCA()
	if err != nil {
		return nil, err
	}
	return api.PrimerArranque200JSONResponse{Pendiente: s.Primer.Pendiente(), HuellaCA: h}, nil
}

func (s *Servidor) ReclamarPrimerArranque(_ context.Context, q api.ReclamarPrimerArranqueRequestObject) (api.ReclamarPrimerArranqueResponseObject, error) {
	f, vence, err := s.Primer.Reclamar(q.Body.Codigo)
	if err != nil {
		return nil, err
	}
	return api.ReclamarPrimerArranque200JSONResponse{Ficha: f, Vence: vence}, nil
}

// TerminarPrimerArranque: PIN en el ejecutor, la cuenta admin, los ajustes, y la ficha se gasta. Si algo falla antes del final, la ficha
// sigue valiendo hasta que venza.
func (s *Servidor) TerminarPrimerArranque(ctx context.Context, q api.TerminarPrimerArranqueRequestObject) (api.TerminarPrimerArranqueResponseObject, error) {
	b := q.Body
	if err := s.Primer.Validar(b.Ficha); err != nil {
		return nil, err
	}
	a := Ajustes{Idioma: "es", Velocidad: true, Proveedor: o(b.Proveedor, ""), Casa: o(b.Casa, "")}
	if b.Idioma != nil {
		a.Idioma = string(*b.Idioma)
	}
	if b.Velocidad != nil {
		a.Velocidad = *b.Velocidad
	}
	desde := s.actor(ctx).Desde
	if err := s.Acciones.FijarPIN(ctx, b.Pin); err != nil {
		return nil, err
	}
	c, err := s.Sesiones.Crear(ctx, sesiones.Datos{Usuario: b.Admin.Usuario, Nombre: b.Admin.Usuario, Rol: sesiones.Admin, Contrasena: &b.Admin.Contrasena}, "primer arranque", desde)
	if err != nil {
		return nil, err
	}
	j, _ := json.Marshal(a)
	t := filepath.Join(s.c.Datos, ArchivoAjustes)
	if err := errors.Join(s.Sesiones.PonerIdioma(ctx, c.ID, a.Idioma), os.WriteFile(t+".nuevo", j, 0o644), os.Rename(t+".nuevo", t)); err != nil {
		return nil, err
	}
	return api.TerminarPrimerArranque204Response{}, s.Primer.Terminar(b.Ficha)
}
