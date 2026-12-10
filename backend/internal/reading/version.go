package reading

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// De dónde sale una versión leída.
const (
	BySNMP     = "snmp"
	ByRESTCONF = "restconf"
	FromSystem = "system"
	ByIPP      = "ipp"
	ByONVIF    = "onvif"
	ByAgent    = "agent" // Lo pone el núcleo con el equipo de la credencial
)

// Version es lo que un equipo dice de sí mismo. Vacío = no lo dijo. IP vacía: la máquina donde corre Tonatiuh.
type Version struct {
	IP      string    `json:"ip"`
	SO      string    `json:"os"`
	Version string    `json:"version"`
	Serial  string    `json:"serial"`
	Model   string    `json:"model"`
	Source  string    `json:"source"`
	Read    time.Time `json:"read"`
	Device  string    `json:"device,omitempty"` // solo con PorAgente: ya se sabe de quién es
}

// Vacia: no dijo nada.
func (v Version) Empty() bool {
	return v.SO == "" && v.Version == "" && v.Serial == "" && v.Model == ""
}

// DeEquipo limpia lo que dijo un aparato: un renglón, sin controles, corto; vacío si no es texto.
func FromDevice(t string) string {
	t = strings.TrimSpace(strings.TrimRight(t, "\x00"))
	if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > 120 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ""
	}
	return t
}
