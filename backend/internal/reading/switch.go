package reading

import (
	"regexp"
	"slices"
	"strings"
)

// Principal es la clave del switch de siempre: su fuente es Switch y todo lo suyo se llama como antes.
const Main = "switch"

var (
	keyShape  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	portShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./:-]{0,31}$`)
)

// reservadas: las de los equipos que ya se respaldan (respaldos.Equipos); una prueba allá lo comprueba.
var reserved = []string{Main, WiFi, "modem", "tplink", "dvr", "other"}

// ClaveOtroSwitch: la de un switch que no es el principal. No puede chocar con la de otro equipo que se respalda.
func OtherSwitchKey(c string) bool {
	return keyShape.MatchString(c) && !slices.Contains(reserved, c)
}

// FuenteSwitch de una clave: «switch» el principal, «sw-<clave>» los demás.
func SwitchSource(keyName string) string {
	if keyName == Main {
		return Switch
	}
	return "sw-" + keyName
}

// ClaveSwitch de una fuente; falso si no es la de un switch.
func SwitchKey(source string) (string, bool) {
	if source == Switch {
		return Main, true
	}
	c, ok := strings.CutPrefix(source, "sw-")
	return c, ok && OtherSwitchKey(c)
}

// PuertoInterno: cómo se guarda un puerto en las series. El del principal, tal cual (como siempre); el de otro, «<clave> <puerto>»
// (el nombre de un puerto no lleva espacios, así que no se confunden).
func InternalPort(keyName, port string) string {
	if keyName == Main {
		return port
	}
	return keyName + " " + port
}

// SepararPuerto: la clave del switch y el puerto de uno guardado.
func SplitPort(internal string) (keyName, port string) {
	if c, p, ok := strings.Cut(internal, " "); ok {
		return c, p
	}
	return Main, internal
}

// DeOtroSwitch: si un texto guardado es un puerto de otro switch, su clave y el puerto. Un «AP Norte · 2.4 GHz» o una MAC no lo son.
func FromOtherSwitch(internal string) (keyName, port string, ok bool) {
	c, p, there := strings.Cut(internal, " ")
	if !there || !OtherSwitchKey(c) || !portShape.MatchString(p) {
		return "", "", false
	}
	return c, p, true
}
