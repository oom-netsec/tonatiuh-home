// Package textos lleva, junto al español que arma cada quien, la clave y los datos con que la interfaz lo dice en otro idioma (contrato/textos).
// Aquí no se traduce nada.
package textos

import "maps"

// Texto por clave. Los datos van sin formato y con el tipo que dice el catálogo.
type Texto struct {
	Clave string         `json:"clave"`
	Datos map[string]any `json:"datos"`
}

// Textos: campo → su texto.
type Textos map[string]Texto

// Puerto con su descripción, si tiene.
type Puerto struct {
	Puerto      string  `json:"puerto"`
	Descripcion *string `json:"descripcion"`
}

// Par de una prueba de cable.
type Par struct {
	Pines     string  `json:"pines"`
	Estado    string  `json:"estado"`
	Distancia *int    `json:"distancia"`
	Unidad    *string `json:"unidad"`
	// DistanciaEs (1.21): «largo» si es el largo del par (bien, sin terminar); «falla» si es la distancia a la falla (abierto, en corto…).
	// Nula sin distancia.
	DistanciaEs *string `json:"distanciaEs"`
}

// Vigia la ponen las pruebas: comprueba cada texto que se arma contra el catálogo. En servicio es nula.
var Vigia func(Texto)

// T arma un texto: clave y pares nombre, valor.
func T(clave string, datos ...any) Texto {
	t := Texto{clave, map[string]any{}}
	for i := 0; i+1 < len(datos); i += 2 {
		t.Datos[datos[i].(string)] = datos[i+1]
	}
	if Vigia != nil {
		Vigia(t)
	}
	return t
}

// Con agrega uno; nunca cambia el que recibe.
func (t Textos) Con(campo string, x Texto) Textos {
	r := maps.Clone(t)
	if r == nil {
		r = Textos{}
	}
	r[campo] = x
	return r
}
