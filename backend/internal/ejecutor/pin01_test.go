package ejecutor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 0.1: el primer arranque fija el PIN por el socket. Solo si no hay uno; queda en el archivo, 0600, y vale sin reiniciar.
func TestFijarPIN(t *testing.T) {
	r := filepath.Join(t.TempDir(), "pin.env")
	g := NuevaGuardia(r, time.Now)
	for _, malo := range []string{"", "12345", "123456789", "12a456", " 123456"} {
		if codigo(g.Fijar(malo)) != 400 {
			t.Fatal("6 a 8 dígitos:", malo)
		}
	}
	if g.Activa() {
		t.Fatal("un PIN malo no se queda")
	}
	if err := g.Fijar("24681357"); err != nil {
		t.Fatal(err)
	}
	if !g.Activa() || g.Verificar("24681357") != nil || codigo(g.Verificar("11111111")) != 401 {
		t.Fatal("vale sin reiniciar")
	}
	if i, err := os.Stat(r); err != nil || i.Mode().Perm() != 0o600 {
		t.Fatal(i, err)
	}
	if !NuevaGuardia(r, time.Now).Activa() || NuevaGuardia(r, time.Now).Verificar("24681357") != nil {
		t.Fatal("tras reiniciar sigue")
	}
	if codigo(g.Fijar("13572468")) != 409 {
		t.Fatal("con PIN puesto no se cambia por aquí")
	}
	if g.Verificar("24681357") != nil {
		t.Fatal("el de antes sigue")
	}
}

// Sin PIN, el ejecutor rechaza toda escritura (y no toca el switch).
func TestSinPINNadaSeEscribe(t *testing.T) {
	b := nuevoBanco(t)
	b.a.guardia = NuevaGuardia(filepath.Join(t.TempDir(), "no-hay"), b.reloj.ahora)
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 503 {
		t.Fatal(err)
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Fatal("tocó el switch sin PIN")
	}
}
