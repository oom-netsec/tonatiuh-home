package servidor

import (
	"context"
	"errors"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/paneles"
)

func (s *Servidor) panel(x paneles.Panel) (api.Panel, error) { return pasar[api.Panel](x) }

func (s *Servidor) juego(j paneles.Juego) (r api.Paneles, err error) {
	r.Paneles = []api.Panel{}
	for _, x := range j.Paneles {
		y, err := s.panel(x)
		if err != nil {
			return r, err
		}
		r.Paneles = append(r.Paneles, y)
	}
	r.Abre = uidP(j.Abre)
	r.Maximo.Paneles, r.Maximo.Piezas, r.Maximo.Bytes = paneles.MaxPaneles, paneles.MaxPiezas, paneles.MaxBytes
	return r, nil
}

// Paneles de quien pregunta.
func (s *Servidor) Paneles(ctx context.Context, _ api.PanelesRequestObject) (api.PanelesResponseObject, error) {
	j, err := s.Juegos.De(ctx, de(ctx).ses.Cuenta())
	if err != nil {
		return nil, err
	}
	r, err := s.juego(j)
	return api.Paneles200JSONResponse(r), err
}

func (s *Servidor) CrearPanel(ctx context.Context, q api.CrearPanelRequestObject) (api.CrearPanelResponseObject, error) {
	x, err := pasar[paneles.Panel](q.Body)
	if err != nil {
		return nil, err
	}
	if x, err = s.Juegos.Crear(ctx, de(ctx).ses.Cuenta(), x); err != nil {
		return nil, err
	}
	r, err := s.panel(x)
	return api.CrearPanel201JSONResponse(r), err
}

func (s *Servidor) GuardarPanel(ctx context.Context, q api.GuardarPanelRequestObject) (api.GuardarPanelResponseObject, error) {
	x, err := pasar[paneles.Panel](q.Body)
	if err != nil {
		return nil, err
	}
	x.ID = q.Panel
	x, err = s.Juegos.Guardar(ctx, de(ctx).ses.Cuenta(), x)
	var otra paneles.ErrRevision
	if errors.As(err, &otra) {
		actual, err := s.panel(otra.Actual)
		if err != nil {
			return nil, err
		}
		return nil, fallo.Conflicto("revision", "Otra pantalla guardó ese panel: se muestra lo último").T("error.panel.revision").Con(map[string]any{"actual": actual})
	}
	if err != nil {
		return nil, err
	}
	r, err := s.panel(x)
	return api.GuardarPanel200JSONResponse(r), err
}

func (s *Servidor) BorrarPanel(ctx context.Context, q api.BorrarPanelRequestObject) (api.BorrarPanelResponseObject, error) {
	return api.BorrarPanel204Response{}, s.Juegos.Borrar(ctx, de(ctx).ses.Cuenta(), q.Panel)
}

func textoID(id *openapi_types.UUID) *string {
	if id == nil {
		return nil
	}
	t := id.String()
	return &t
}

func (s *Servidor) OrdenarPaneles(ctx context.Context, q api.OrdenarPanelesRequestObject) (api.OrdenarPanelesResponseObject, error) {
	var l []string
	for _, x := range q.Body.Orden {
		l = append(l, x.String())
	}
	j, err := s.Juegos.Ordenar(ctx, de(ctx).ses.Cuenta(), l, textoID(q.Body.Abre))
	if err != nil {
		return nil, err
	}
	r, err := s.juego(j)
	return api.OrdenarPaneles200JSONResponse(r), err
}

// PanelPared: el de esta pared y ningún otro.
func (s *Servidor) PanelPared(ctx context.Context, _ api.PanelParedRequestObject) (api.PanelParedResponseObject, error) {
	m, err := s.Juegos.DePared(ctx)
	if err != nil {
		return nil, err
	}
	var r api.PanelPared200JSONResponse
	if x, hay := m[de(ctx).ses.Llave()]; hay {
		y, err := s.panel(x)
		if err != nil {
			return nil, err
		}
		r.Panel = &y
	}
	return r, nil
}

func (s *Servidor) PonerPanelPared(ctx context.Context, q api.PonerPanelParedRequestObject) (api.PonerPanelParedResponseObject, error) {
	l, err := s.Sesiones.Llaves(ctx)
	if err != nil {
		return nil, err
	}
	p := de(ctx)
	for _, x := range l {
		if x.ID == q.Llave {
			return api.PonerPanelPared204Response{}, s.Juegos.PonerEnPared(ctx, x.ID, x.Nombre, p.ses.Cuenta(), textoID(q.Body.Panel), p.ses.Usuario, p.ip)
		}
	}
	return nil, fallo.NoExiste("No existe").T("error.peticion.no_existe")
}
