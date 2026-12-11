package reading

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Where a read version comes from.
const (
	BySNMP     = "snmp"
	ByRESTCONF = "restconf"
	FromSystem = "system"
	ByIPP      = "ipp"
	ByONVIF    = "onvif"
	ByAgent    = "agent" // The core sets it with the credential's device
)

// Version is what a device says about itself. Empty = it didn't say. Empty IP: the machine Tonatiuh runs on.
type Version struct {
	IP      string    `json:"ip"`
	SO      string    `json:"os"`
	Version string    `json:"version"`
	Serial  string    `json:"serial"`
	Model   string    `json:"model"`
	Source  string    `json:"source"`
	Read    time.Time `json:"read"`
	Device  string    `json:"device,omitempty"` // only with ByAgent: it is already known whose it is
}

// Empty: it said nothing.
func (v Version) Empty() bool {
	return v.SO == "" && v.Version == "" && v.Serial == "" && v.Model == ""
}

// ErrRefused: the device refused the credentials (wrong user, password, key or token). A module wraps it so the engine backs off
// instead of retrying the admin login every minute (audit 0.4, C5).
var ErrRefused = errors.New("refused")

// Said: a device's own message as it may go into an error: control characters out, at most 200 characters (audit 0.4, C2: a
// hostile controller's 5 MB message must not reach the queue or the screen).
func Said(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, t)
	if r := []rune(strings.TrimSpace(t)); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return strings.TrimSpace(t)
}

// FromDevice cleans what a device said: one line, no control characters, short; empty if it isn't text.
func FromDevice(t string) string {
	t = strings.TrimSpace(strings.TrimRight(t, "\x00"))
	if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > 120 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ""
	}
	return t
}
