// Package fallo define los errores de dominio que salen por la API con el formato único del contrato.
package fault

import (
	"errors"
	"fmt"

	"tonatiuh/backend/internal/texts"
)

// Fallo es un error esperado: código HTTP, identificador estable y mensaje para el usuario.
type Failed struct { // las etiquetas son el formato entre servicios
	HTTP    int            `json:"-"`
	Code    string         `json:"codigo"`
	Message string         `json:"mensaje"`
	Detail  map[string]any `json:"detalle,omitempty"`
	Text    *texts.Text    `json:"texto,omitempty"` // el mismo mensaje por clave
}

// T devuelve una copia con su clave y sus datos (contrato/textos).
func (f *Failed) T(keyName string, data ...any) *Failed {
	c, t := *f, texts.T(keyName, data...)
	c.Text = &t
	return &c
}

func (f *Failed) Error() string { return f.Code + ": " + f.Message }

// Con devuelve una copia con detalle.
func (f *Failed) With(detail map[string]any) *Failed {
	c := *f
	c.Detail = detail
	return &c
}

// crudos llevan lo que dijo un aparato o la red, con sus direcciones.
var raw = map[string]bool{"error.switch.no_contesta": true, "error.switch.copia": true, "error.recolector.otro": true, "error.bambu.otro": true}

// Publico es lo que se le puede decir a cualquiera: lo crudo se queda para quien administra, la bitácora y el log.
func (f *Failed) Public() *Failed {
	if f.Text != nil && !raw[f.Text.Key] {
		return f
	}
	c := *f
	c.Message = "El equipo no contesta"
	return c.T("error.aparato.no_contesta")
}

func newer(http int, code, format string, a ...any) *Failed {
	return &Failed{HTTP: http, Code: code, Message: fmt.Sprintf(format, a...)}
}

func Invalid(code, format string, a ...any) *Failed { return newer(400, code, format, a...) }
func NoSession(code, format string, a ...any) *Failed {
	return newer(401, code, format, a...)
}
func Forbidden(code, format string, a ...any) *Failed {
	return newer(403, code, format, a...)
}
func NotFound(format string, a ...any) *Failed { return newer(404, "no_existe", format, a...) }
func Conflict(code, format string, a ...any) *Failed {
	return newer(409, code, format, a...)
}
func Blocked(format string, a ...any) *Failed { return newer(423, "pin_bloqueado", format, a...) }
func ConfirmMissing(format string, a ...any) *Failed {
	return newer(428, "falta_confirmar", format, a...)
}
func TooMany(format string, a ...any) *Failed {
	return newer(429, "demasiados_intentos", format, a...)
}
func Device(format string, a ...any) *Failed { return newer(502, "equipo_no_responde", format, a...) }
func NotAvailable(code, format string, a ...any) *Failed {
	return newer(503, code, format, a...)
}

// De devuelve el Fallo que haya dentro de err, o nil.
func De(err error) *Failed {
	var f *Failed
	if errors.As(err, &f) {
		return f
	}
	return nil
}
