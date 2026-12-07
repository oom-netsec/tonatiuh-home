package servidor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/fondo"
	"tonatiuh/backend/internal/inventario"
)

// Cabeceras con que se sirve un fondo: aunque se abra directo en el navegador, no ejecuta ni carga nada.
const (
	cspFondo = "sandbox; default-src 'none'; style-src 'unsafe-inline'"
	nosniff  = "nosniff"
)

func (s *Servidor) rutaFondo(piso string) string { return filepath.Join(s.c.Datos, "fondos", piso) }

func (s *Servidor) piso(id string) (inventario.Piso, bool) {
	for _, p := range s.Inventario.Foto().Pisos {
		if p.ID == id {
			return p, true
		}
	}
	return inventario.Piso{}, false
}

func nuevoPiso(b *api.PisoNuevo) inventario.PisoNuevo {
	return inventario.PisoNuevo{Titulo: b.Titulo, Orden: b.Orden, AnchoCm: b.AnchoCm, FondoCm: b.FondoCm}
}

func (s *Servidor) CrearPiso(ctx context.Context, q api.CrearPisoRequestObject) (api.CrearPisoResponseObject, error) {
	p, err := s.Inventario.CrearPiso(ctx, s.actor(ctx), nuevoPiso(q.Body))
	if err != nil {
		return nil, err
	}
	return pasar[api.CrearPiso201JSONResponse](pisoAPI(*p))
}

func (s *Servidor) EditarPiso(ctx context.Context, q api.EditarPisoRequestObject) (api.EditarPisoResponseObject, error) {
	p, err := s.Inventario.EditarPiso(ctx, s.actor(ctx), q.Piso, nuevoPiso(q.Body))
	if err != nil {
		return nil, err
	}
	return pasar[api.EditarPiso200JSONResponse](pisoAPI(*p))
}

func (s *Servidor) QuitarPiso(ctx context.Context, q api.QuitarPisoRequestObject) (api.QuitarPisoResponseObject, error) {
	if err := s.Inventario.QuitarPiso(ctx, s.actor(ctx), q.Piso); err != nil {
		return nil, err
	}
	s.borrarFondo(q.Piso)
	return api.QuitarPiso204Response{}, nil
}

func (s *Servidor) ImportarPisos(ctx context.Context, q api.ImportarPisosRequestObject) (api.ImportarPisosResponseObject, error) {
	var l []inventario.Piso
	if j, err := json.Marshal(*q.Body); err != nil || json.Unmarshal(j, &l) != nil {
		return nil, fallo.Invalido("pisos", "Los pisos no son válidos: forma").T("error.plano.pisos", "motivo", "forma")
	}
	if err := s.Inventario.ImportarPisos(ctx, s.actor(ctx), l); err != nil {
		return nil, err
	}
	quedan := map[string]bool{}
	r := []map[string]any{}
	for _, p := range s.Inventario.Foto().Pisos {
		quedan[p.ID] = true
		r = append(r, pisoAPI(p))
	}
	if d, err := os.ReadDir(filepath.Join(s.c.Datos, "fondos")); err == nil {
		for _, x := range d {
			if !quedan[x.Name()] {
				s.borrarFondo(x.Name())
			}
		}
	}
	return pasar[api.ImportarPisos200JSONResponse](r)
}

func (s *Servidor) borrarFondo(piso string) {
	if err := os.Remove(s.rutaFondo(piso)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("no se pudo borrar el fondo", "piso", piso, "error", err)
	}
}

func (s *Servidor) FondoPiso(_ context.Context, q api.FondoPisoRequestObject) (api.FondoPisoResponseObject, error) {
	p, hay := s.piso(q.Piso)
	if !hay || p.Fondo == nil {
		return nil, fallo.NoExiste("Ese piso no tiene fondo").T("error.plano.sin_fondo")
	}
	d, err := os.ReadFile(s.rutaFondo(q.Piso))
	if err != nil {
		return nil, fallo.NoExiste("Ese piso no tiene fondo").T("error.plano.sin_fondo")
	}
	h := api.FondoPiso200ResponseHeaders{ContentSecurityPolicy: cspFondo, XContentTypeOptions: nosniff}
	r, n := bytes.NewReader(d), int64(len(d))
	switch p.Fondo.Tipo {
	case "image/png":
		return api.FondoPiso200ImagepngResponse{Body: r, Headers: h, ContentLength: n}, nil
	case "image/jpeg":
		return api.FondoPiso200ImagejpegResponse{Body: r, Headers: h, ContentLength: n}, nil
	}
	return api.FondoPiso200ImagesvgXmlResponse{Body: r, Headers: h, ContentLength: n}, nil
}

func (s *Servidor) PonerFondoPiso(ctx context.Context, q api.PonerFondoPisoRequestObject) (api.PonerFondoPisoResponseObject, error) {
	if _, hay := s.piso(q.Piso); !hay {
		return nil, fallo.NoExiste("Ese piso no existe").T("error.plano.piso_no_existe")
	}
	d, err := io.ReadAll(io.LimitReader(q.Body, fondo.Max+1))
	if err != nil {
		return nil, err
	}
	img, err := fondo.Sanear(d)
	switch {
	case errors.Is(err, fondo.ErrGrande):
		return nil, fallo.Invalido("fondo_grande", "La imagen pasa de 2 MB").T("error.plano.fondo_grande")
	case errors.Is(err, fondo.ErrTipo):
		return nil, fallo.Invalido("fondo_tipo", "Solo PNG, JPEG o SVG").T("error.plano.fondo_tipo")
	case err != nil:
		return nil, fallo.Invalido("fondo_ilegible", "La imagen no se entiende").T("error.plano.fondo_ilegible")
	}
	ruta := s.rutaFondo(q.Piso)
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return nil, err
	}
	if err := errors.Join(os.WriteFile(ruta+".nuevo", img.Datos, 0o600), os.Rename(ruta+".nuevo", ruta)); err != nil {
		return nil, err
	}
	f := &inventario.Fondo{Tipo: img.Tipo, Bytes: len(img.Datos), Ancho: img.Ancho, Alto: img.Alto, Cambiado: s.c.Ahora().UTC()}
	if err := s.Inventario.PonerFondo(ctx, s.actor(ctx), q.Piso, f); err != nil {
		return nil, err
	}
	return pasar[api.PonerFondoPiso200JSONResponse](f)
}

func (s *Servidor) QuitarFondoPiso(ctx context.Context, q api.QuitarFondoPisoRequestObject) (api.QuitarFondoPisoResponseObject, error) {
	if _, hay := s.piso(q.Piso); !hay {
		return nil, fallo.NoExiste("Ese piso no existe").T("error.plano.piso_no_existe")
	}
	if err := s.Inventario.QuitarFondo(ctx, s.actor(ctx), q.Piso); err != nil {
		return nil, err
	}
	s.borrarFondo(q.Piso)
	return api.QuitarFondoPiso204Response{}, nil
}
