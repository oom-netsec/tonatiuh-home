// Package logging builds the structured (JSON) logs and hides what must never appear in them.
package logging

import (
	"io"
	"log/slog"
	"regexp"
)

const hidden = "‹hidden›"

var (
	forbidden = regexp.MustCompile(`(?i)contras|passw|secret|token|cookie|llave|autoriz|authoriz|passphrase|clave|hash|^x?-?pin$`)
	// inside a value: a URL with user:password, or «password=…» / «token: …»
	inURL  = regexp.MustCompile(`://[^\s/@:]+:[^\s/@]+@`)
	inText = regexp.MustCompile(`(?i)\b(\w*(?:contras|passw|secret|token|passphrase|clave)\w*|x?-?pin)(\s*[=:]\s*)\S+`) // «pin» alone: not «ping»
)

func cap(s string) string {
	s = inURL.ReplaceAllString(s, "://"+hidden+"@")
	return inText.ReplaceAllString(s, "${1}${2}"+hidden)
}

// Secret is a text that hides itself when printed, logged or serialized.
type Secret string

func (Secret) String() string               { return hidden }
func (Secret) GoString() string             { return hidden }
func (Secret) LogValue() slog.Value         { return slog.StringValue(hidden) }
func (Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// Value returns the real text; use it only at the moment of authenticating.
func (s Secret) Value() string { return string(s) }

// New creates a JSON logger that hides attributes with a sensitive name.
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
	return slog.New(m).With("service", service)
}
