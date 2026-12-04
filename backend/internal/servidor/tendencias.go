package servidor

import (
	"context"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/series"
)

func (s *Servidor) Tendencias(ctx context.Context, _ api.TendenciasRequestObject) (api.TendenciasResponseObject, error) {
	return recordar(&s.memo, "tendencias", 10*time.Minute, func() (r api.Tendencias200JSONResponse, err error) {
		ctx := context.WithoutCancel(ctx)
		b, puertos := s.informe(), s.Vivo.Foto().Puertos()
		as, err := s.Acciones.Entre(ctx, b.Hoy.AddDate(0, 0, -series.DiasLargo), b.Hoy)
		if err != nil {
			return r, err
		}
		var pruebas []informes.Prueba
		var hechas []informes.HechaEn
		for _, a := range as {
			if a.Accion == "probar_cable" {
				if strings.HasPrefix(a.Despues, "par ") {
					pruebas = append(pruebas, informes.Prueba{Puerto: a.Puerto, Texto: a.Despues, Cuando: a.Fin})
				}
			} else if a.Puerto != "" {
				hechas = append(hechas, informes.HechaEn{Puerto: a.Puerto, TS: a.Fin.Unix()})
			}
		}
		l, sin, err := b.Tendencias(ctx, puertos, s.unicos(puertos), pruebas, hechas)
		if err != nil {
			return r, err
		}
		return pasar[api.Tendencias200JSONResponse](map[string]any{"datos": l, "sinHistoria": sin, "calculado": b.Hoy.UTC()})
	})
}
