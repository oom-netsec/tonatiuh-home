package arranque

import (
	"os"
	"path/filepath"
	"testing"
)

// Menor (1.16): una contraseña conserva sus espacios y comillas de las orillas; solo se quita un par de comillas que la envuelve.
func TestSecretosNoRecortan(t *testing.T) {
	r := filepath.Join(t.TempDir(), "x.env")
	os.WriteFile(r, []byte("# nota\nA=con espacio \nB=\"entre comillas\"\nC='a\n  E=e\r\n"), 0o600)
	s, err := Secretos(r)
	if err != nil {
		t.Fatal(err)
	}
	for k, w := range map[string]string{"A": "con espacio ", "B": "entre comillas", "C": "'a", "E": "e"} {
		if g := s[k].Valor(); g != w {
			t.Errorf("%s: %q, quería %q", k, g, w)
		}
	}
	os.Chmod(r, 0o644)
	if _, err := Secretos(r); err == nil {
		t.Fatal("con 644 no vale")
	}
}
