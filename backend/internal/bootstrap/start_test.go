package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
)

// Minor: a password keeps its leading and trailing spaces and quotes; only one pair of wrapping quotes is removed.
func TestSecretsNotTrim(t *testing.T) {
	r := filepath.Join(t.TempDir(), "x.env")
	os.WriteFile(r, []byte("# nota\nA=con espacio \nB=\"entre comillas\"\nC='a\n  E=e\r\n"), 0o600)
	s, err := Secrets(r)
	if err != nil {
		t.Fatal(err)
	}
	for k, w := range map[string]string{"A": "con espacio ", "B": "entre comillas", "C": "'a", "E": "e"} {
		if g := s[k].Value(); g != w {
			t.Errorf("%s: %q, wanted %q", k, g, w)
		}
	}
	os.Chmod(r, 0o644)
	if _, err := Secrets(r); err == nil {
		t.Fatal("644 is not accepted")
	}
}
