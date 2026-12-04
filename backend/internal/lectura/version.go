package lectura

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// De dónde sale una versión leída.
const (
	PorSNMP     = "snmp"
	PorRESTCONF = "restconf"
	DelSistema  = "sistema"
	PorIPP      = "ipp"
	PorONVIF    = "onvif"
	PorAgente   = "agente" // 1.14: lo pone el núcleo con el equipo de la credencial
)

// Version es lo que un equipo dice de sí mismo. Vacío = no lo dijo. IP vacía: la máquina donde corre Tonatiuh.
type Version struct {
	IP      string    `json:"ip"`
	SO      string    `json:"so"`
	Version string    `json:"version"`
	Serie   string    `json:"serie"`
	Modelo  string    `json:"modelo"`
	Fuente  string    `json:"fuente"`
	Leido   time.Time `json:"leido"`
	Equipo  string    `json:"equipo,omitempty"` // solo con PorAgente: ya se sabe de quién es
}

// Vacia: no dijo nada.
func (v Version) Vacia() bool {
	return v.SO == "" && v.Version == "" && v.Serie == "" && v.Modelo == ""
}

// DeEquipo limpia lo que dijo un aparato: un renglón, sin controles, corto; vacío si no es texto.
func DeEquipo(t string) string {
	t = strings.TrimSpace(strings.TrimRight(t, "\x00"))
	if t == "" || !utf8.ValidString(t) || utf8.RuneCountInString(t) > 120 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
		return ""
	}
	return t
}
