package reading

import "testing"

func TestSourceAndKeyOfEverySwitch(t *testing.T) {
	for _, c := range []struct{ keyName, source string }{{keyName: "switch", source: "switch"}, {keyName: "sotano", source: "sw-sotano"}, {keyName: "sw-2", source: "sw-sw-2"}} {
		if f := SwitchSource(c.keyName); f != c.source {
			t.Error(c.keyName, f)
		}
		if k, ok := SwitchKey(c.source); !ok || k != c.keyName {
			t.Error(c.source, k, ok)
		}
	}
	for _, f := range []string{"ewc", "sw-", "sw-Sotano", "sw-switch", "sw-ewc", "sw-a b", "switch2"} {
		if _, ok := SwitchKey(f); ok {
			t.Error("no es de un switch:", f)
		}
	}
	for _, c := range []string{"sotano", "s", "sw-2", "a23456789012345678901234"} {
		if !OtherSwitchKey(c) {
			t.Error("válida:", c)
		}
	}
	for _, c := range []string{"switch", "ewc", "", "2a", "Sotano", "a_b", "a234567890123456789012345", "a b"} {
		if OtherSwitchKey(c) {
			t.Error("no válida:", c)
		}
	}
}

func TestInternalPortOfEverySwitch(t *testing.T) {
	for _, c := range []struct{ keyName, port, internal string }{{keyName: "switch", port: "Gi0/9", internal: "Gi0/9"}, {keyName: "sotano", port: "Gi0/9", internal: "sotano Gi0/9"}, {keyName: "sw-2", port: "1:2", internal: "sw-2 1:2"}} {
		if i := InternalPort(c.keyName, c.port); i != c.internal {
			t.Error(c, i)
		}
		if k, p := SplitPort(c.internal); k != c.keyName || p != c.port {
			t.Error(c, k, p)
		}
	}
}

func TestOfOtherSwitchOnlyIfIsAPort(t *testing.T) {
	if c, p, ok := FromOtherSwitch("sotano Gi0/9"); !ok || c != "sotano" || p != "Gi0/9" {
		t.Error(c, p, ok)
	}
	for _, x := range []string{"Gi0/9", "AP Norte · 2.4 GHz", "AP Norte", "00:00:5e:00:53:01", "switch Gi0/9", "sotano Gi0/9 x", "sotano "} {
		if _, _, ok := FromOtherSwitch(x); ok {
			t.Error(x)
		}
	}
}
