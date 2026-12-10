package reading

import (
	"regexp"
	"strconv"
	"strings"
)

var macShape = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

// ValidMAC says whether it is a lowercase MAC with colons.
func ValidMAC(m string) bool { return macShape.MatchString(m) }

// MAC normalizes «AA-BB…» or «0000.5e00.53ee» to lowercase with colons; empty if it isn't a MAC.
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

// PrivateMAC says whether it is «locally administered»: the kind iOS and Android make up per network.
func PrivateMAC(m string) bool {
	if len(m) < 2 {
		return false
	}
	b, err := strconv.ParseUint(m[:2], 16, 8)
	return err == nil && b&2 != 0
}
