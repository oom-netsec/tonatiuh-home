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
	FromSystem = "sistema"
	ByIPP      = "ipp"
	ByONVIF    = "onvif"
	ByAgent    = "agente" // Lo pone el núcleo con el equipo de la credencial
)

// Version es lo que un equipo dice de sí mismo. Vacío = no lo dijo. IP vacía: la máquina donde corre Tonatiuh.
type Version struct {
	IP      string    `json:"ip"`
	OS      string    `json:"so"`
	Version string    `json:"version"`
	Serial  string    `json:"serie"`
	Model   string    `json:"modelo"`
	Source  string    `json:"fuente"`
	Read    time.Time `json:"leido"`
	Device  string    `json:"equipo,omitempty"` // solo con PorAgente: ya se sabe de quién es
}

// Vacia: no dijo nada.
func (v Version) Empty() bool {
	return v.OS == "" && v.Version == "" && v.Serial == "" && v.Model == ""
}

// DeEquipo limpia lo que dijo un aparato: un renglón, sin controles, corto; vacío si no es texto.
func FromDevice(t string) string {
	t = strings.TrimSpace(strings.TrimRight(t, "\x00"))
	if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > 120 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ""
	}
	return t
}
