package lectura

import (
	"regexp"
	"slices"
	"strings"
)

// Principal es la clave del switch de siempre (contrato 1.12): su fuente es Switch y todo lo suyo se llama como antes.
const Principal = "switch"

var (
	formaClave  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	formaPuerto = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./:-]{0,31}$`)
)

// reservadas: las de los equipos que ya se respaldan (respaldos.Equipos); una prueba allá lo comprueba.
var reservadas = []string{Principal, WiFi, "modem", "tplink", "dvr", "otro"}

// ClaveOtroSwitch: la de un switch que no es el principal. No puede chocar con la de otro equipo que se respalda.
func ClaveOtroSwitch(c string) bool {
	return formaClave.MatchString(c) && !slices.Contains(reservadas, c)
}

// FuenteSwitch de una clave: «switch» el principal, «sw-<clave>» los demás.
func FuenteSwitch(clave string) string {
	if clave == Principal {
		return Switch
	}
	return "sw-" + clave
}

// ClaveSwitch de una fuente; falso si no es la de un switch.
func ClaveSwitch(fuente string) (string, bool) {
	if fuente == Switch {
		return Principal, true
	}
	c, ok := strings.CutPrefix(fuente, "sw-")
	return c, ok && ClaveOtroSwitch(c)
}

// PuertoInterno: cómo se guarda un puerto en las series. El del principal, tal cual (como siempre); el de otro, «<clave> <puerto>»
// (el nombre de un puerto no lleva espacios, así que no se confunden).
func PuertoInterno(clave, puerto string) string {
	if clave == Principal {
		return puerto
	}
	return clave + " " + puerto
}

// SepararPuerto: la clave del switch y el puerto de uno guardado.
func SepararPuerto(interno string) (clave, puerto string) {
	if c, p, ok := strings.Cut(interno, " "); ok {
		return c, p
	}
	return Principal, interno
}

// DeOtroSwitch: si un texto guardado es un puerto de otro switch, su clave y el puerto. Un «AP Norte · 2.4 GHz» o una MAC no lo son.
func DeOtroSwitch(interno string) (clave, puerto string, ok bool) {
	c, p, hay := strings.Cut(interno, " ")
	if !hay || !ClaveOtroSwitch(c) || !formaPuerto.MatchString(p) {
		return "", "", false
	}
	return c, p, true
}
