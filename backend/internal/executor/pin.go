// Package ejecutor es lo único que cambia la red: lista cerrada de acciones, PIN, puertos protegidos y relectura de cada cambio.
package executor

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

	"tonatiuh/backend/internal/fault"
)

const (
	iterations  = 200_000
	maxFailures = 5
	block       = 15 * time.Minute
)

var pinFormat = regexp.MustCompile(`^pbkdf2_sha256\$(\d{1,7})\$([0-9a-f]{32})\$([0-9a-f]{64})$`)

// HashearPIN da el mismo formato que la app anterior: pbkdf2_sha256$<iteraciones>$<sal hex>$<hash hex>.
func HashPIN(pin string) (string, error) {
	out := make([]byte, 16)
	_, _ = rand.Read(out)
	return hashWith(pin, out, iterations)
}

func hashWith(pin string, out []byte, n int) (string, error) {
	h, err := pbkdf2.Key(sha256.New, pin, out, n, sha256.Size)
	return fmt.Sprintf("pbkdf2_sha256$%d$%x$%x", n, out, h), err
}

// Guardia verifica el PIN y bloquea tras 5 fallos seguidos, para todos, 15 minutos.
// El bloqueo vive en memoria: reiniciar el ejecutor exige acceso al servidor.
type Guard struct {
	mu        sync.Mutex
	rpath     string
	now       func() time.Time
	n         int
	out, hash []byte
	failures  int
	until     time.Time
}

// NuevaGuardia lee PIN_HASH=… del archivo. Sin archivo o sin hash válido queda inactiva: no se puede hacer nada con PIN.
func NewGuard(rpath string, now func() time.Time) *Guard {
	g := &Guard{rpath: rpath, now: now}
	if i, err := os.Stat(rpath); err != nil || i.Mode().Perm()&0o077 != 0 { // solo su dueño: si otro lo lee, no vale
		return g
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return g
	}
	l := bufio.NewScanner(bytes.NewReader(d))
	for l.Scan() {
		v, is := strings.CutPrefix(strings.TrimSpace(l.Text()), "PIN_HASH=")
		if m := pinFormat.FindStringSubmatch(v); is && m != nil {
			g.n, _ = strconv.Atoi(m[1])
			g.out, _ = hex.DecodeString(m[2])
			g.hash, _ = hex.DecodeString(m[3])
		}
	}
	return g
}

// Activa dice si hay PIN configurado.
func (g *Guard) Active() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active()
}

func (g *Guard) active() bool { return g.hash != nil && g.n > 0 }

var newPin = regexp.MustCompile(`^[0-9]{6,8}$`)

// Fijar el PIN del primer arranque (0.1): solo si no hay uno. Se escribe de una vez, 0600, y vale sin reiniciar.
func (g *Guard) Set(pin string) error {
	if !newPin.MatchString(pin) {
		return fault.Invalid("pin", "El PIN es de 6 a 8 dígitos").T("error.pin.formato")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active() {
		return fault.Conflict("pin_puesto", "Ya hay PIN: no se cambia desde el asistente").T("error.pin.puesto")
	}
	h, err := HashPIN(pin)
	if err != nil {
		return err
	}
	t := g.rpath + ".nuevo"
	if err := os.WriteFile(t, []byte("PIN_HASH="+h+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(t, g.rpath); err != nil {
		return err
	}
	m := pinFormat.FindStringSubmatch(h)
	g.n, _ = strconv.Atoi(m[1])
	g.out, _ = hex.DecodeString(m[2])
	g.hash, _ = hex.DecodeString(m[3])
	return nil
}

// Huella del PIN de ahora: cambia con él, y con ella no se prueba ningún PIN.
func (g *Guard) Fingerprint() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active() {
		return ""
	}
	h := sha256.Sum256(append(append([]byte("permiso"), g.out...), g.hash...))
	return hex.EncodeToString(h[:8])
}

// Verificar pasa si el PIN es correcto. Los intentos van de uno en uno: no se cuelan varios a la vez.
func (g *Guard) Verify(pin string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active() {
		return fault.NotAvailable("ejecutor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.ejecutor.sin_pin").With(map[string]any{"motivo": "sin_pin"})
	}
	if r := g.until.Sub(g.now()); r > 0 {
		return fault.Blocked("Demasiados intentos: bloqueado %d min", int(r/time.Minute)+1).T("error.pin.bloqueado", "n", int(r/time.Minute)+1)
	}
	if pin = strings.TrimSpace(pin); pin != "" && len(pin) <= 64 {
		k, err := pbkdf2.Key(sha256.New, pin, g.out, g.n, sha256.Size)
		if err != nil {
			return err
		}
		if hmac.Equal(k, g.hash) {
			g.failures = 0
			return nil
		}
	}
	g.failures++
	f := fault.NoSession("pin", "PIN incorrecto").T("error.pin.incorrecto")
	if g.failures >= maxFailures {
		g.failures, g.until = 0, g.now().Add(block)
		f = f.With(map[string]any{"bloqueo": true})
	}
	return f
}
