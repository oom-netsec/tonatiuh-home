package ids

import "testing"

// B7: solo la forma canónica; lo demás se guardaría crudo y la API lo devolvería distinto (un DELETE daría 404).
func TestSoloCanonico(t *testing.T) {
	bien := "0197a000-0000-7000-8000-000000000001"
	if !Valido(bien) || !Valido(Nuevo()) {
		t.Fatal("canónico")
	}
	for _, x := range []string{"", "a", "0197A000-0000-7000-8000-000000000001", "0197a000000070008000000000000001", "{" + bien + "}", "urn:uuid:" + bien} {
		if Valido(x) {
			t.Error(x)
		}
	}
}
