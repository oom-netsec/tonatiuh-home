// Package fault defines the domain errors that go out through the API in the contract's single format.
package fault

import (
	"errors"
	"fmt"

	"tonatiuh/backend/internal/texts"
)

// Failed is an expected error: HTTP code, stable identifier and a message for the user.
type Failed struct { // the tags are the format between services
	HTTP    int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Detail  map[string]any `json:"detail,omitempty"`
	Text    *texts.Text    `json:"text,omitempty"` // the same message by key
}

// T returns a copy with its key and data (contract/texts).
func (f *Failed) T(keyName string, data ...any) *Failed {
	c, t := *f, texts.T(keyName, data...)
	c.Text = &t
	return &c
}

func (f *Failed) Error() string { return f.Code + ": " + f.Message }

// Con returns a copy with detail.
func (f *Failed) Con(detail map[string]any) *Failed {
	c := *f
	c.Detail = detail
	return &c
}

// raw keys carry what a device or the network said, with its addresses.
var raw = map[string]bool{"error.switch.not_answering": true, "error.switch.copy": true, "error.collector.other": true, "error.bambu.other": true}

// Public is what can be told to anyone: the raw part stays for the administrator, the audit log and the log.
func (f *Failed) Public() *Failed {
	if f.Text != nil && !raw[f.Text.Key] {
		return f
	}
	c := *f
	c.Message = "The device is not responding"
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

// From returns the Failed inside err, or nil.
func From(err error) *Failed {
	var f *Failed
	if errors.As(err, &f) {
		return f
	}
	return nil
}
