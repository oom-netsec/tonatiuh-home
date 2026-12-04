package servidor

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

func (s *Servidor) rutaAjustes() string {
	return filepath.Join(cmp.Or(s.c.Ajustes, s.c.Datos), ArchivoAjustes)
}

func (s *Servidor) ajustes() (a Ajustes) {
	b, err := os.ReadFile(s.rutaAjustes())
	if err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return
}

// huellaCA: SHA-256 del certificado (DER) de la CA local. Acepta el archivo en PEM o DER.
func (s *Servidor) huellaCA() (string, error) {
	b, err := leerCA(s.c.CA)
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
	t := s.rutaAjustes()
	if err := s.Sesiones.PonerIdioma(ctx, c.ID, a.Idioma); err != nil {
		return nil, err
	}
	_ = os.Remove(t + ".nuevo")
	if err := errors.Join(os.WriteFile(t+".nuevo", j, 0o640), os.Chmod(t+".nuevo", 0o640), os.Rename(t+".nuevo", t)); err != nil { // el recolector lo lee por grupo
		return nil, err
	}
	return api.TerminarPrimerArranque204Response{}, s.Primer.Terminar(b.Ficha)
}

// leerCA de una ruta o de una URL de la puerta (Caddy guarda su CA 0600 con otro usuario: el núcleo no la puede leer del disco).
func leerCA(donde string) ([]byte, error) {
	if !strings.HasPrefix(donde, "http://") && !strings.HasPrefix(donde, "https://") {
		return os.ReadFile(donde)
	}
	h := &http.Client{Timeout: 3 * time.Second}
	r, err := h.Get(donde)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("la puerta dijo %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 64<<10))
}
