package reading

import (
	"regexp"
	"slices"
	"strings"
)

// Main is the key of the usual switch: its source is Switch and everything of its own keeps its old name.
const Main = "switch"

var (
	keyShape  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	portShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./:-]{0,31}$`)
)

// reserved: those of the devices already backed up (backups.Devices); a test there checks it.
var reserved = []string{Main, WiFi, "modem", "tplink", "dvr", "other"}

// ReservedKeys: the keys a switch can't take (the contract's reservedKeys, connectors.yaml; a test there checks they agree).
func ReservedKeys() []string { return slices.Clone(reserved) }

// OtherSwitchKey: the key of a switch that isn't the main one. It can't clash with another device that is backed up.
func OtherSwitchKey(c string) bool {
	return keyShape.MatchString(c) && !slices.Contains(reserved, c)
}

// SwitchSource of a key: «switch» for the main one, «sw-<key>» for the others.
func SwitchSource(keyName string) string {
	if keyName == Main {
		return Switch
	}
	return "sw-" + keyName
}

// SwitchKey of a source; false if it isn't a switch's.
func SwitchKey(source string) (string, bool) {
	if source == Switch {
		return Main, true
	}
	c, ok := strings.CutPrefix(source, "sw-")
	return c, ok && OtherSwitchKey(c)
}

// InternalPort: how a port is stored in the series. The main one's, as is (as always); another's, «<key> <port>»
// (a port name has no spaces, so they aren't confused).
func InternalPort(keyName, port string) string {
	if keyName == Main {
		return port
	}
	return keyName + " " + port
}

// SplitPort: the switch key and the port of a stored one.
func SplitPort(internal string) (keyName, port string) {
	if c, p, ok := strings.Cut(internal, " "); ok {
		return c, p
	}
	return Main, internal
}

// FromOtherSwitch: if a stored text is a port of another switch, its key and the port. An «AP Norte · 2.4 GHz» or a MAC aren't.
func FromOtherSwitch(internal string) (keyName, port string, ok bool) {
	c, p, there := strings.Cut(internal, " ")
	if !there || !OtherSwitchKey(c) || !portShape.MatchString(p) {
		return "", "", false
	}
	return c, p, true
}
