package servidor

import (
	"context"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/inventario"
)

// tipoCuarto por su nombre; abierto si no tiene techo.
func tipoCuarto(c inventario.Cuarto) (tipo string, abierto bool) {
	tipo = "cuarto"
	n := strings.ToLower(c.Nombre)
	for _, x := range [][2]string{{"escalera", "escalera"}, {"pasillo", "pasillo"}, {"terraza", "terraza"}, {"garage", "cochera"}, {"garaje", "cochera"}, {"cochera", "cochera"}} {
		if strings.Contains(n, x[0]) {
			tipo = x[1]
			break
		}
	}
	return tipo, c.Estilo == "punteado" || c.Estilo == "pergola" || strings.Contains(strings.ToLower(c.Nota), "sin techo") || tipo == "cochera"
}

func punto(p []float64) *[]float32 {
	if len(p) != 2 {
		return nil
	}
	return &[]float32{float32(p[0]), float32(p[1])}
}

func puntos(l [][]float64) [][]float32 {
	r := [][]float32{}
	for _, p := range l {
		if x := punto(p); x != nil {
			r = append(r, *x)
		}
	}
	return r
}

// Maqueta de la casa, sin proyectar.
func (s *Servidor) Maqueta(context.Context, api.MaquetaRequestObject) (api.MaquetaResponseObject, error) {
	pisos := s.Inventario.Foto().Pisos
	w, h := medidas(pisos...)
	r := api.Maqueta200JSONResponse{Terreno: []float32{float32(w), float32(h)}, Pisos: []api.PisoMaqueta{}}
	for _, p := range pisos {
		x := api.PisoMaqueta{Id: p.ID, Titulo: p.Titulo, Cuartos: []api.CuartoMaqueta{}}
		for _, c := range p.Cuartos {
			pol := puntos(c.Puntos)
			if len(pol) < 3 {
				pol = puntos([][]float64{{c.X, c.Y}, {c.X + c.Ancho, c.Y}, {c.X + c.Ancho, c.Y + c.Fondo}, {c.X, c.Y + c.Fondo}})
			}
			tipo, abierto := tipoCuarto(c)
			x.Cuartos = append(x.Cuartos, api.CuartoMaqueta{Nombre: c.Nombre, Tipo: api.CuartoMaquetaTipo(tipo), Abierto: abierto, Poligono: pol, Estilo: texto(c.Estilo), Nota: texto(c.Nota), Etiqueta: punto(c.Etiqueta), Acostado: punto(c.Acostado)})
		}
		if e := puntos(p.Dibujo.Escalera); len(e) >= 3 {
			x.Escalera = &struct {
				Nombre   string      `json:"nombre"`
				Poligono [][]float32 `json:"poligono"`
			}{p.Dibujo.EscaleraNombre, e}
		}
		if e := puntos(p.Dibujo.Entrada); len(e) == 2 {
			x.Entrada = &e
		}
		r.Pisos = append(r.Pisos, x)
	}
	return r, nil
}
