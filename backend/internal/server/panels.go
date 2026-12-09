package server

import (
	"context"
	"errors"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/panels"
)

func (s *Server) panel(x panels.Panel) (api.Panel, error) { return pass[api.Panel](x) }

func (s *Server) set(j panels.Set) (r api.Panels, err error) {
	r.Panels = []api.Panel{}
	for _, x := range j.Panels {
		and, err := s.panel(x)
		if err != nil {
			return r, err
		}
		r.Panels = append(r.Panels, and)
	}
	r.Opens = uidP(j.Opens)
	r.Max.Panels, r.Max.Pieces, r.Max.Bytes = panels.MaxPanels, panels.MaxPieces, panels.MaxBytes
	return r, nil
}

// Paneles de quien pregunta.
func (s *Server) Panels(ctx context.Context, _ api.PanelsRequestObject) (api.PanelsResponseObject, error) {
	j, err := s.Sets.De(ctx, de(ctx).ses.Account())
	if err != nil {
		return nil, err
	}
	r, err := s.set(j)
	return api.Panels200JSONResponse(r), err
}

func (s *Server) CreatePanel(ctx context.Context, q api.CreatePanelRequestObject) (api.CreatePanelResponseObject, error) {
	x, err := pass[panels.Panel](q.Body)
	if err != nil {
		return nil, err
	}
	if x, err = s.Sets.Create(ctx, de(ctx).ses.Account(), x); err != nil {
		return nil, err
	}
	r, err := s.panel(x)
	return api.CreatePanel201JSONResponse(r), err
}

func (s *Server) SavePanel(ctx context.Context, q api.SavePanelRequestObject) (api.SavePanelResponseObject, error) {
	x, err := pass[panels.Panel](q.Body)
	if err != nil {
		return nil, err
	}
	x.ID = q.Panel
	x, err = s.Sets.Save(ctx, de(ctx).ses.Account(), x)
	var other panels.ErrRevision
	if errors.As(err, &other) {
		current, err := s.panel(other.Current)
		if err != nil {
			return nil, err
		}
		return nil, fault.Conflict("revision", "Otra pantalla guardó ese panel: se muestra lo último").T("error.panel.revision").With(map[string]any{"actual": current})
	}
	if err != nil {
		return nil, err
	}
	r, err := s.panel(x)
	return api.SavePanel200JSONResponse(r), err
}

func (s *Server) DeletePanel(ctx context.Context, q api.DeletePanelRequestObject) (api.DeletePanelResponseObject, error) {
	return api.DeletePanel204Response{}, s.Sets.Delete(ctx, de(ctx).ses.Account(), q.Panel)
}

func textID(id *openapi_types.UUID) *string {
	if id == nil {
		return nil
	}
	t := id.String()
	return &t
}

func (s *Server) SortPanels(ctx context.Context, q api.SortPanelsRequestObject) (api.SortPanelsResponseObject, error) {
	var l []string
	for _, x := range q.Body.Order {
		l = append(l, x.String())
	}
	j, err := s.Sets.Sort(ctx, de(ctx).ses.Account(), l, textID(q.Body.Opens))
	if err != nil {
		return nil, err
	}
	r, err := s.set(j)
	return api.SortPanels200JSONResponse(r), err
}

// PanelPared: el de esta pared y ningún otro.
func (s *Server) WallPanel(ctx context.Context, _ api.WallPanelRequestObject) (api.WallPanelResponseObject, error) {
	m, err := s.Sets.FromWall(ctx)
	if err != nil {
		return nil, err
	}
	var r api.WallPanel200JSONResponse
	if x, there := m[de(ctx).ses.Key()]; there {
		and, err := s.panel(x)
		if err != nil {
			return nil, err
		}
		r.Panel = &and
	}
	return r, nil
}

func (s *Server) SetWallPanel(ctx context.Context, q api.SetWallPanelRequestObject) (api.SetWallPanelResponseObject, error) {
	l, err := s.Sessions.Keys(ctx)
	if err != nil {
		return nil, err
	}
	p := de(ctx)
	for _, x := range l {
		if x.ID == q.Key {
			return api.SetWallPanel204Response{}, s.Sets.SetInWall(ctx, x.ID, x.Name, p.ses.Account(), textID(q.Body.Panel), p.ses.User, p.ip)
		}
	}
	return nil, fault.NotFound("No existe").T("error.peticion.no_existe")
}
