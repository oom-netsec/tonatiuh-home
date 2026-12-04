// Package registro arma los logs estructurados (JSON) y tapa lo que nunca debe salir en ellos.
package registro

import (
	"io"
	"log/slog"
	"regexp"
)

const oculto = "‹oculto›"

var (
	prohibidas = regexp.MustCompile(`(?i)contras|passw|secret|token|cookie|llave|autoriz|authoriz|passphrase|clave|hash|^x?-?pin$`)
	// dentro de un valor (1.16): una URL con usuario:contraseña, o «password=…» / «token: …»
	enURL   = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	enTexto = regexp.MustCompile(`(?i)\b(\w*(?:contras|passw|secret|token|passphrase|clave)\w*|x?-?pin)(\s*[=:]\s*)\S+`) // «pin» sola: «ping» no
)

func tapar(s string) string {
	s = enURL.ReplaceAllString(s, "://"+oculto+"@")
	return enTexto.ReplaceAllString(s, "${1}${2}"+oculto)
}

// Secreto es un texto que se oculta solo al imprimirse, registrarse o serializarse.
type Secreto string

func (Secreto) String() string               { return oculto }
func (Secreto) GoString() string             { return oculto }
func (Secreto) LogValue() slog.Value         { return slog.StringValue(oculto) }
func (Secreto) MarshalText() ([]byte, error) { return []byte(oculto), nil }

// Valor entrega el texto real; usarlo solo al momento de autenticarse.
func (s Secreto) Valor() string { return string(s) }

// Nuevo crea un registrador JSON que oculta los atributos con nombre sensible.
func Nuevo(salida io.Writer, nivel slog.Level, servicio string) *slog.Logger {
	m := slog.NewJSONHandler(salida, &slog.HandlerOptions{Level: nivel, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if prohibidas.MatchString(a.Key) {
			return slog.String(a.Key, oculto)
		}
		switch v := a.Value.Any().(type) {
		case string:
			if t := tapar(v); t != v {
				return slog.String(a.Key, t)
			}
		case error:
			return slog.String(a.Key, tapar(v.Error()))
		}
		return a
	}})
	return slog.New(m).With("servicio", servicio)
}
