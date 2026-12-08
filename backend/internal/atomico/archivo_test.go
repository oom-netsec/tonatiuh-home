package atomico

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Audit 0.3 E2: a write that fails (disk full) must not replace what was there, nor leave the temporary file behind.
func TestEscribirTodoONada(t *testing.T) {
	d := t.TempDir()
	r := filepath.Join(d, "secretos")
	if err := Escribir(r, []byte("viejo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if i, _ := os.Stat(r); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	antes := escribir
	defer func() { escribir = antes }()
	escribir = func(*os.File, []byte) (int, error) { return 0, errors.New("no space left on device") }
	if err := Escribir(r, []byte("nuevo"), 0o600); err == nil {
		t.Fatal("the write failed")
	}
	if b, _ := os.ReadFile(r); string(b) != "viejo" {
		t.Fatal("replaced after a failed write:", string(b))
	}
	if l, _ := os.ReadDir(d); len(l) != 1 {
		t.Fatal("the temporary file stays:", l)
	}
	escribir = antes
	if err := Escribir(r, []byte("nuevo"), 0o640); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(r); string(b) != "nuevo" {
		t.Fatal(string(b))
	}
	if i, _ := os.Stat(r); i.Mode().Perm() != 0o640 {
		t.Fatal("the mode is the one asked, whatever the umask:", i.Mode())
	}
}
