package executor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 0.1: el primer arranque fija el PIN por el socket. Solo si no hay uno; queda en el archivo, 0600, y vale sin reiniciar.
func TestSetPin(t *testing.T) {
	r := filepath.Join(t.TempDir(), "pin.env")
	g := NewGuard(r, time.Now)
	for _, bad := range []string{"", "12345", "123456789", "12a456", " 123456"} {
		if code(g.Set(bad)) != 400 {
			t.Fatal("6 a 8 dígitos:", bad)
		}
	}
	if g.Active() {
		t.Fatal("un PIN malo no se queda")
	}
	if err := g.Set("24681357"); err != nil {
		t.Fatal(err)
	}
	if !g.Active() || g.Verify("24681357") != nil || code(g.Verify("11111111")) != 401 {
		t.Fatal("vale sin reiniciar")
	}
	if i, err := os.Stat(r); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal(i, err)
	}
	if !NewGuard(r, time.Now).Active() || NewGuard(r, time.Now).Verify("24681357") != nil {
		t.Fatal("tras reiniciar sigue")
	}
	if code(g.Set("13572468")) != 409 {
		t.Fatal("con PIN puesto no se cambia por aquí")
	}
	if g.Verify("24681357") != nil {
		t.Fatal("el de antes sigue")
	}
}

// Sin PIN, el ejecutor rechaza toda escritura (y no toca el switch).
func TestWithoutPinNothingWrites(t *testing.T) {
	b := newBench(t)
	b.a.guard = NewGuard(filepath.Join(t.TempDir(), "no-hay"), b.clock.now)
	if _, err := b.ask(req{action: "apagar"}); code(err) != 503 {
		t.Fatal(err)
	}
	if len(b.ag.Writes()) != 0 {
		t.Fatal("tocó el switch sin PIN")
	}
}
