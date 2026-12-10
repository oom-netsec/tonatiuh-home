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
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Detail  map[string]any `json:"detail,omitempty"`
	Text    *texts.Text    `json:"text,omitempty"` // el mismo mensaje por clave
}

// T devuelve una copia con su clave y sus datos (contrato/textos).
func (f *Failed) T(keyName string, data ...any) *Failed {
	c, t := *f, texts.T(keyName, data...)
	c.Text = &t
	return &c
}

func (f *Failed) Error() string { return f.Code + ": " + f.Message }

// Con devuelve una copia con detalle.
func (f *Failed) Con(detail map[string]any) *Failed {
	c := *f
	c.Detail = detail
	return &c
}

// crudos llevan lo que dijo un aparato o la red, con sus direcciones.
var raw = map[string]bool{"error.switch.not_answering": true, "error.switch.copy": true, "error.collector.other": true, "error.bambu.other": true}

// Publico es lo que se le puede decir a cualquiera: lo crudo se queda para quien administra, la bitácora y el log.
func (f *Failed) Public() *Failed {
	if f.Text != nil && !raw[f.Text.Key] {
		return f
	}
	c := *f
	c.Message = "El equipo no contesta"
	return c.T("error.device.not_answering")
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
func NotFound(format string, a ...any) *Failed { return newer(404, "not_found", format, a...) }
func Conflict(code, format string, a ...any) *Failed {
	return newer(409, code, format, a...)
}
func Blocked(format string, a ...any) *Failed { return newer(423, "pin_blocked", format, a...) }
func ConfirmMissing(format string, a ...any) *Failed {
	return newer(428, "confirm_missing", format, a...)
}
func TooMany(format string, a ...any) *Failed {
	return newer(429, "too_many_attempts", format, a...)
}
func Device(format string, a ...any) *Failed {
	return newer(502, "device_not_responding", format, a...)
}
func NotAvailable(code, format string, a ...any) *Failed {
	return newer(503, code, format, a...)
}

// De devuelve el Fallo que haya dentro de err, o nil.
func From(err error) *Failed {
	var f *Failed
	if errors.As(err, &f) {
		return f
	}
	return nil
}
