package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/atomic"
	"tonatiuh/backend/internal/background"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
)

// Cabeceras con que se sirve un fondo: aunque se abra directo en el navegador, no ejecuta ni carga nada.
const (
	backgroundCsp = "sandbox; default-src 'none'; style-src 'unsafe-inline'"
	nosniff       = "nosniff"
)

func (s *Server) backgroundPath(floor string) string { return filepath.Join(s.c.Data, "fondos", floor) }

func (s *Server) floor(id string) (inventory.Floor, bool) {
	for _, p := range s.Inventory.Snapshot().Floors {
		if p.ID == id {
			return p, true
		}
	}
	return inventory.Floor{}, false
}

func newFloor(b *api.NewFloor) inventory.NewFloor {
	return inventory.NewFloor{Title: b.Title, Order: b.Order, WidthCm: b.WidthCm, BackgroundCm: b.DepthCm}
}

func (s *Server) CreateFloor(ctx context.Context, q api.CreateFloorRequestObject) (api.CreateFloorResponseObject, error) {
	p, err := s.Inventory.CreateFloor(ctx, s.actor(ctx), newFloor(q.Body))
	if err != nil {
		return nil, err
	}
	return pass[api.CreateFloor201JSONResponse](apiFloor(*p))
}

func (s *Server) EditFloor(ctx context.Context, q api.EditFloorRequestObject) (api.EditFloorResponseObject, error) {
	p, err := s.Inventory.EditFloor(ctx, s.actor(ctx), q.Floor, newFloor(q.Body))
	if err != nil {
		return nil, err
	}
	return pass[api.EditFloor200JSONResponse](apiFloor(*p))
}

func (s *Server) RemoveFloor(ctx context.Context, q api.RemoveFloorRequestObject) (api.RemoveFloorResponseObject, error) {
	if err := s.Inventory.RemoveFloor(ctx, s.actor(ctx), q.Floor); err != nil {
		return nil, err
	}
	s.deleteBackground(q.Floor)
	return api.RemoveFloor204Response{}, nil
}

func (s *Server) ImportFloors(ctx context.Context, q api.ImportFloorsRequestObject) (api.ImportFloorsResponseObject, error) {
	var l []inventory.Floor
	if j, err := json.Marshal(*q.Body); err != nil || json.Unmarshal(j, &l) != nil {
		return nil, fault.Invalid("pisos", "Los pisos no son válidos: forma").T("error.plano.pisos", "motivo", "forma")
	}
	if err := s.Inventory.ImportFloors(ctx, s.actor(ctx), l); err != nil {
		return nil, err
	}
	remain := map[string]bool{}
	r := []map[string]any{}
	for _, p := range s.Inventory.Snapshot().Floors {
		remain[p.ID] = true
		r = append(r, apiFloor(p))
	}
	if d, err := os.ReadDir(filepath.Join(s.c.Data, "fondos")); err == nil {
		for _, x := range d {
			if !remain[x.Name()] {
				s.deleteBackground(x.Name())
			}
		}
	}
	return pass[api.ImportFloors200JSONResponse](r)
}

func (s *Server) deleteBackground(floor string) {
	if err := os.Remove(s.backgroundPath(floor)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("no se pudo borrar el fondo", "piso", floor, "error", err)
	}
}

func (s *Server) FloorBackground(_ context.Context, q api.FloorBackgroundRequestObject) (api.FloorBackgroundResponseObject, error) {
	p, there := s.floor(q.Floor)
	if !there || p.Background == nil {
		return nil, fault.NotFound("Ese piso no tiene fondo").T("error.plano.sin_fondo")
	}
	d, err := os.ReadFile(s.backgroundPath(q.Floor))
	if err != nil {
		return nil, fault.NotFound("Ese piso no tiene fondo").T("error.plano.sin_fondo")
	}
	h := api.FloorBackground200ResponseHeaders{ContentSecurityPolicy: backgroundCsp, XContentTypeOptions: nosniff}
	r, n := bytes.NewReader(d), int64(len(d))
	switch p.Background.Type {
	case "image/png":
		return api.FloorBackground200ImagepngResponse{Body: r, Headers: h, ContentLength: n}, nil
	case "image/jpeg":
		return api.FloorBackground200ImagejpegResponse{Body: r, Headers: h, ContentLength: n}, nil
	}
	return api.FloorBackground200ImagesvgXmlResponse{Body: r, Headers: h, ContentLength: n}, nil
}

func (s *Server) SetFloorBackground(ctx context.Context, q api.SetFloorBackgroundRequestObject) (api.SetFloorBackgroundResponseObject, error) {
	if _, there := s.floor(q.Floor); !there {
		return nil, fault.NotFound("Ese piso no existe").T("error.plano.piso_no_existe")
	}
	d, err := io.ReadAll(io.LimitReader(q.Body, background.Max+1))
	if err != nil {
		return nil, err
	}
	img, err := background.Sanitize(d)
	switch {
	case errors.Is(err, background.ErrLarge):
		return nil, fault.Invalid("fondo_grande", "La imagen pasa de 2 MB").T("error.plano.fondo_grande")
	case errors.Is(err, background.ErrType):
		return nil, fault.Invalid("fondo_tipo", "Solo PNG, JPEG o SVG").T("error.plano.fondo_tipo")
	case err != nil:
		return nil, fault.Invalid("fondo_ilegible", "La imagen no se entiende").T("error.plano.fondo_ilegible")
	}
	rpath := s.backgroundPath(q.Floor)
	if err := os.MkdirAll(filepath.Dir(rpath), 0o700); err != nil {
		return nil, err
	}
	if err := atomic.Write(rpath, img.Data, 0o600); err != nil {
		return nil, err
	}
	f := &inventory.Background{Type: img.Type, Bytes: len(img.Data), Width: img.Width, Height: img.Height, Changed: s.c.Now().UTC()}
	if err := s.Inventory.SetBackground(ctx, s.actor(ctx), q.Floor, f); err != nil {
		return nil, err
	}
	return pass[api.SetFloorBackground200JSONResponse](f)
}

func (s *Server) RemoveFloorBackground(ctx context.Context, q api.RemoveFloorBackgroundRequestObject) (api.RemoveFloorBackgroundResponseObject, error) {
	if _, there := s.floor(q.Floor); !there {
		return nil, fault.NotFound("Ese piso no existe").T("error.plano.piso_no_existe")
	}
	if err := s.Inventory.RemoveBackground(ctx, s.actor(ctx), q.Floor); err != nil {
		return nil, err
	}
	s.deleteBackground(q.Floor)
	return api.RemoveFloorBackground204Response{}, nil
}
