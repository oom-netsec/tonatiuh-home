// Package registro arma los logs estructurados (JSON) y tapa lo que nunca debe salir en ellos.
package logging

import (
	"io"
	"log/slog"
	"regexp"
)

const hidden = "‹oculto›"

var (
	forbidden = regexp.MustCompile(`(?i)contras|passw|secret|token|cookie|llave|autoriz|authoriz|passphrase|clave|hash|^x?-?pin$`)
	// dentro de un valor: una URL con usuario:contraseña, o «password=…» / «token: …»
	inURL  = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	inText = regexp.MustCompile(`(?i)\b(\w*(?:contras|passw|secret|token|passphrase|clave)\w*|x?-?pin)(\s*[=:]\s*)\S+`) // «pin» sola: «ping» no
)

func cap(s string) string {
	s = inURL.ReplaceAllString(s, "://"+hidden+"@")
	return inText.ReplaceAllString(s, "${1}${2}"+hidden)
}

// Secreto es un texto que se oculta solo al imprimirse, registrarse o serializarse.
type Secret string

func (Secret) String() string               { return hidden }
func (Secret) GoString() string             { return hidden }
func (Secret) LogValue() slog.Value         { return slog.StringValue(hidden) }
func (Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// Valor entrega el texto real; usarlo solo al momento de autenticarse.
func (s Secret) Value() string { return string(s) }

// Nuevo crea un registrador JSON que oculta los atributos con nombre sensible.
func New(out io.Writer, level slog.Level, service string) *slog.Logger {
	m := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if forbidden.MatchString(a.Key) {
			return slog.String(a.Key, hidden)
		}
		switch v := a.Value.Any().(type) {
		case string:
			if t := cap(v); t != v {
				return slog.String(a.Key, t)
			}
		case error:
			return slog.String(a.Key, cap(v.Error()))
		}
		return a
	}})
	return slog.New(m).With("servicio", service)
}
