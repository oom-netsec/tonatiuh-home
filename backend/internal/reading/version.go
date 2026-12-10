package reading

import (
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

// FromDevice cleans what a device said: one line, no control characters, short; empty if it isn't text.
func FromDevice(t string) string {
	t = strings.TrimSpace(strings.TrimRight(t, "\x00"))
	if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > 120 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ""
	}
	return t
}
