// Package ejecutor es lo único que cambia la red: lista cerrada de acciones, PIN, puertos protegidos y relectura de cada cambio.
package ejecutor

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fallo"
)

const (
	iteraciones = 200_000
	fallosMax   = 5
	bloqueo     = 15 * time.Minute
)

var formatoPIN = regexp.MustCompile(`^pbkdf2_sha256\$(\d{1,7})\$([0-9a-f]{32})\$([0-9a-f]{64})$`)

// HashearPIN da el mismo formato que la app anterior: pbkdf2_sha256$<iteraciones>$<sal hex>$<hash hex>.
func HashearPIN(pin string) (string, error) {
	sal := make([]byte, 16)
	_, _ = rand.Read(sal)
	return hashearCon(pin, sal, iteraciones)
}

func hashearCon(pin string, sal []byte, n int) (string, error) {
	h, err := pbkdf2.Key(sha256.New, pin, sal, n, sha256.Size)
	return fmt.Sprintf("pbkdf2_sha256$%d$%x$%x", n, sal, h), err
}

// Guardia verifica el PIN y bloquea tras 5 fallos seguidos, para todos, 15 minutos.
// El bloqueo vive en memoria: reiniciar el ejecutor exige acceso a la Pi.
type Guardia struct {
	mu        sync.Mutex
	ahora     func() time.Time
	n         int
	sal, hash []byte
	fallos    int
	hasta     time.Time
}

// NuevaGuardia lee PIN_HASH=… del archivo. Sin archivo o sin hash válido queda inactiva: no se puede hacer nada con PIN.
func NuevaGuardia(ruta string, ahora func() time.Time) *Guardia {
	g := &Guardia{ahora: ahora}
	if i, err := os.Stat(ruta); err != nil || i.Mode().Perm()&0o077 != 0 { // solo su dueño: si otro lo lee, no vale (1.16)
		return g
	}
	d, err := os.ReadFile(ruta)
	if err != nil {
		return g
	}
	l := bufio.NewScanner(bytes.NewReader(d))
	for l.Scan() {
		v, es := strings.CutPrefix(strings.TrimSpace(l.Text()), "PIN_HASH=")
		if m := formatoPIN.FindStringSubmatch(v); es && m != nil {
			g.n, _ = strconv.Atoi(m[1])
			g.sal, _ = hex.DecodeString(m[2])
			g.hash, _ = hex.DecodeString(m[3])
		}
	}
	return g
}

// Activa dice si hay PIN configurado.
func (g *Guardia) Activa() bool { return g.hash != nil && g.n > 0 }

// Huella del PIN de ahora: cambia con él, y con ella no se prueba ningún PIN.
func (g *Guardia) Huella() string {
	if !g.Activa() {
		return ""
	}
	h := sha256.Sum256(append(append([]byte("permiso"), g.sal...), g.hash...))
	return hex.EncodeToString(h[:8])
}

// Verificar pasa si el PIN es correcto. Los intentos van de uno en uno: no se cuelan varios a la vez.
func (g *Guardia) Verificar(pin string) error {
	if !g.Activa() {
		return fallo.NoDisponible("ejecutor", "No hay PIN configurado en la Pi: las acciones están desactivadas").T("error.ejecutor.sin_pin").Con(map[string]any{"motivo": "sin_pin"})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r := g.hasta.Sub(g.ahora()); r > 0 {
		return fallo.Bloqueado("Demasiados intentos: bloqueado %d min", int(r/time.Minute)+1).T("error.pin.bloqueado", "n", int(r/time.Minute)+1)
	}
	if pin = strings.TrimSpace(pin); pin != "" && len(pin) <= 64 {
		k, err := pbkdf2.Key(sha256.New, pin, g.sal, g.n, sha256.Size)
		if err != nil {
			return err
		}
		if hmac.Equal(k, g.hash) {
			g.fallos = 0
			return nil
		}
	}
	g.fallos++
	f := fallo.SinSesion("pin", "PIN incorrecto").T("error.pin.incorrecto")
	if g.fallos >= fallosMax {
		g.fallos, g.hasta = 0, g.ahora().Add(bloqueo)
		f = f.Con(map[string]any{"bloqueo": true})
	}
	return f
}
