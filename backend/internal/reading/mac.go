package reading

import (
	"regexp"
	"strconv"
	"strings"
)

var macShape = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

// MACValida dice si es una MAC en minúsculas con dos puntos.
func ValidMAC(m string) bool { return macShape.MatchString(m) }

// MAC normaliza «AA-BB…» o «0000.5e00.53ee» a minúsculas con dos puntos; vacío si no es una MAC.
func MAC(t string) string {
	clean := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(t))
	if len(clean) != 12 {
		return ""
	}
	p := make([]string, 6)
	for i := range p {
		p[i] = clean[i*2 : i*2+2]
	}
	if m := strings.Join(p, ":"); ValidMAC(m) {
		return m
	}
	return ""
}

// MACPrivada dice si es «localmente administrada»: la que inventan iOS y Android por red.
func PrivateMAC(m string) bool {
	if len(m) < 2 {
		return false
	}
	b, err := strconv.ParseUint(m[:2], 16, 8)
	return err == nil && b&2 != 0
}
