// Package textos lleva, junto al español que arma cada quien, la clave y los datos con que la interfaz lo dice en otro idioma (contrato/textos).
// Aquí no se traduce nada.
package texts

import "maps"

// Texto por clave. Los datos van sin formato y con el tipo que dice el catálogo.
type Text struct {
	Key  string         `json:"clave"`
	Data map[string]any `json:"datos"`
}

// Textos: campo → su texto.
type Texts map[string]Text

// Puerto con su descripción, si tiene.
type Port struct {
	Port        string  `json:"puerto"`
	Description *string `json:"descripcion"`
}

// Par de una prueba de cable.
type Pair struct {
	Pins     string  `json:"pines"`
	State    string  `json:"estado"`
	Distance *int    `json:"distancia"`
	Unit     *string `json:"unidad"`
	// DistanciaEs: «largo» si es el largo del par (bien, sin terminar); «falla» si es la distancia a la falla (abierto, en corto…).
	// Nula sin distancia.
	IsDistance *string `json:"distanciaEs"`
}

// Vigia la ponen las pruebas: comprueba cada texto que se arma contra el catálogo. En servicio es nula.
var Watchman func(Text)

// T arma un texto: clave y pares nombre, valor.
func T(keyName string, data ...any) Text {
	t := Text{keyName, map[string]any{}}
	for i := 0; i+1 < len(data); i += 2 {
		t.Data[data[i].(string)] = data[i+1]
	}
	if Watchman != nil {
		Watchman(t)
	}
	return t
}

// Con agrega uno; nunca cambia el que recibe.
func (t Texts) With(field string, x Text) Texts {
	r := maps.Clone(t)
	if r == nil {
		r = Texts{}
	}
	r[field] = x
	return r
}
