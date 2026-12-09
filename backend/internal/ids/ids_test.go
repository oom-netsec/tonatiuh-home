package ids

import "testing"

// B7: solo la forma canónica; lo demás se guardaría crudo y la API lo devolvería distinto (un DELETE daría 404).
func TestCanonicalOnly(t *testing.T) {
	good := "0197a000-0000-7000-8000-000000000001"
	if !Valid(good) || !Valid(New()) {
		t.Fatal("canónico")
	}
	for _, x := range []string{"", "a", "0197A000-0000-7000-8000-000000000001", "0197a000000070008000000000000001", "{" + good + "}", "urn:uuid:" + good} {
		if Valid(x) {
			t.Error(x)
		}
	}
}
