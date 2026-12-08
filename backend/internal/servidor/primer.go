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
	"tonatiuh/backend/internal/bitacora"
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

// TerminarPrimerArranque: la cuenta admin, su idioma, los ajustes y, al final, el PIN en el ejecutor; todo bajo el candado del primer
// arranque (Hacer). Si algo falla, la ficha sigue valiendo y reintentar con ella no repite lo ya hecho: la cuenta creada con esa ficha
// se reusa, y el PIN va al final porque fijarlo dos veces da 409.
func (s *Servidor) TerminarPrimerArranque(ctx context.Context, q api.TerminarPrimerArranqueRequestObject) (api.TerminarPrimerArranqueResponseObject, error) {
	b := q.Body
	a := Ajustes{Idioma: "en", Velocidad: true, Proveedor: o(b.Proveedor, ""), Casa: o(b.Casa, "")}
	if b.Idioma != nil {
		a.Idioma = string(*b.Idioma)
	}
	if b.Velocidad != nil {
		a.Velocidad = *b.Velocidad
	}
	desde := s.actor(ctx).Desde
	reanudado := s.Primer.Reanudado() // ya hay admin y solo falta el PIN: no se crea otra cuenta
	err := s.Primer.Hacer(b.Ficha, func() error {
		h := &s.primerHecho
		if h.ficha != b.Ficha {
			*h = primerHecho{ficha: b.Ficha}
		}
		if !reanudado && h.usuario != b.Admin.Usuario {
			c, err := s.Sesiones.Crear(ctx, sesiones.Datos{Usuario: b.Admin.Usuario, Nombre: b.Admin.Usuario, Rol: sesiones.Admin, Contrasena: &b.Admin.Contrasena}, "primer arranque", desde)
			if err != nil {
				return err
			}
			h.usuario, h.cuenta = b.Admin.Usuario, c.ID
		}
		if h.cuenta != "" {
			if err := s.Sesiones.PonerIdioma(ctx, h.cuenta, a.Idioma); err != nil {
				return err
			}
		}
		j, _ := json.Marshal(a)
		t := s.rutaAjustes()
		_ = os.Remove(t + ".nuevo")
		if err := errors.Join(os.WriteFile(t+".nuevo", j, 0o640), os.Chmod(t+".nuevo", 0o640), os.Rename(t+".nuevo", t)); err != nil { // el recolector lo lee por grupo
			return err
		}
		if h.pin == b.Pin { // ya puesto con esta ficha: falló lo de después (guardar que se terminó)
			return nil
		}
		if err := s.Acciones.FijarPIN(ctx, b.Pin); err != nil {
			return err
		}
		h.pin = b.Pin
		return nil
	})
	if err != nil {
		return nil, err
	}
	return api.TerminarPrimerArranque204Response{}, nil
}

// primerHecho: lo que ya hizo el asistente con una ficha, para que reintentar no lo repita. Solo se toca bajo el candado del primer arranque.
type primerHecho struct{ ficha, usuario, cuenta, pin string }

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

// MoverAjustes, al arrancar (de 0.1 a 0.2): en 0.1 ajustes.json quedaba en la carpeta de datos. Si en la de ajustes no hay y en datos
// sí, se copia (0640: el recolector lo lee por grupo) y se anota; el viejo se queda.
func (s *Servidor) MoverAjustes(ctx context.Context) error {
	viejo, nuevo := filepath.Join(s.c.Datos, ArchivoAjustes), s.rutaAjustes()
	if filepath.Clean(viejo) == filepath.Clean(nuevo) {
		return nil
	}
	if _, err := os.Stat(nuevo); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b, err := os.ReadFile(viejo)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_ = os.Remove(nuevo + ".nuevo")
	if err := errors.Join(os.WriteFile(nuevo+".nuevo", b, 0o640), os.Chmod(nuevo+".nuevo", 0o640), os.Rename(nuevo+".nuevo", nuevo)); err != nil {
		return err
	}
	return s.Libro.Asentar(ctx, bitacora.Asiento{Quien: "núcleo", Desde: "núcleo", Que: "ajustes movidos", OK: true, Detalle: "de " + viejo + " a " + nuevo})
}
