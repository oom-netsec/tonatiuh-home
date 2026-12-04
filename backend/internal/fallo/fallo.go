// Package fallo define los errores de dominio que salen por la API con el formato único del contrato.
package fallo

import (
	"errors"
	"fmt"

	"tonatiuh/backend/internal/textos"
)

// Fallo es un error esperado: código HTTP, identificador estable y mensaje para el usuario.
type Fallo struct { // las etiquetas son el formato entre servicios
	HTTP    int            `json:"-"`
	Codigo  string         `json:"codigo"`
	Mensaje string         `json:"mensaje"`
	Detalle map[string]any `json:"detalle,omitempty"`
	Texto   *textos.Texto  `json:"texto,omitempty"` // el mismo mensaje por clave
}

// T devuelve una copia con su clave y sus datos (contrato/textos).
func (f *Fallo) T(clave string, datos ...any) *Fallo {
	c, t := *f, textos.T(clave, datos...)
	c.Texto = &t
	return &c
}

func (f *Fallo) Error() string { return f.Codigo + ": " + f.Mensaje }

// Con devuelve una copia con detalle.
func (f *Fallo) Con(detalle map[string]any) *Fallo {
	c := *f
	c.Detalle = detalle
	return &c
}

// crudos llevan lo que dijo un aparato o la red, con sus direcciones.
var crudos = map[string]bool{"error.switch.no_contesta": true, "error.switch.copia": true, "error.recolector.otro": true, "error.bambu.otro": true}

// Publico es lo que se le puede decir a cualquiera: lo crudo se queda para quien administra, la bitácora y el log.
func (f *Fallo) Publico() *Fallo {
	if f.Texto != nil && !crudos[f.Texto.Clave] {
		return f
	}
	c := *f
	c.Mensaje = "El equipo no contesta"
	return c.T("error.aparato.no_contesta")
}

func nuevo(http int, codigo, formato string, a ...any) *Fallo {
	return &Fallo{HTTP: http, Codigo: codigo, Mensaje: fmt.Sprintf(formato, a...)}
}

func Invalido(codigo, formato string, a ...any) *Fallo { return nuevo(400, codigo, formato, a...) }
func SinSesion(codigo, formato string, a ...any) *Fallo {
	return nuevo(401, codigo, formato, a...)
}
func Prohibido(codigo, formato string, a ...any) *Fallo {
	return nuevo(403, codigo, formato, a...)
}
func NoExiste(formato string, a ...any) *Fallo { return nuevo(404, "no_existe", formato, a...) }
func Conflicto(codigo, formato string, a ...any) *Fallo {
	return nuevo(409, codigo, formato, a...)
}
func Bloqueado(formato string, a ...any) *Fallo { return nuevo(423, "pin_bloqueado", formato, a...) }
func FaltaConfirmar(formato string, a ...any) *Fallo {
	return nuevo(428, "falta_confirmar", formato, a...)
}
func Demasiados(formato string, a ...any) *Fallo {
	return nuevo(429, "demasiados_intentos", formato, a...)
}
func Equipo(formato string, a ...any) *Fallo { return nuevo(502, "equipo_no_responde", formato, a...) }
func NoDisponible(codigo, formato string, a ...any) *Fallo {
	return nuevo(503, codigo, formato, a...)
}

// De devuelve el Fallo que haya dentro de err, o nil.
func De(err error) *Fallo {
	var f *Fallo
	if errors.As(err, &f) {
		return f
	}
	return nil
}
