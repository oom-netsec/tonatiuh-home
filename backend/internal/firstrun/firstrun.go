// Package primer es el primer arranque: un código de un uso, que imprime el instalador, se cambia por una ficha que deja crear la
// primera cuenta admin y fijar el PIN. Sin el código, nadie en la red se queda con el panel.
package firstrun

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
)

const (
	CodeFile  = "primer-arranque.txt"  // el código en claro, solo para el host (instalador y «tonatiuh estado»)
	stateFile = "primer-arranque.json" // su hash y si ya se terminó

	alphabet       = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // sin 0, O, 1, I ni L
	length         = 8
	life           = 24 * time.Hour
	tokenLife      = 30 * time.Minute
	maxFailures    = 5   // per origin (audit 0.3: it used to be for everyone, so any device on the LAN could lock the owner out)
	globalFailures = 100 // from all origins within bloqueo: 31⁸ codes, so this gets nowhere, and a device changing its IP still waits
	maxOrigins     = 1024
	block          = 15 * time.Minute
)

// intentos of one origin.
type attempts struct {
	failures int
	until    time.Time // locked until
}

type state struct {
	Hash     string `json:"hash"`
	Created  int64  `json:"creado"`
	Finished bool   `json:"terminado"`
	Resumed  bool   `json:"reanudado,omitempty"` // ya hay admin; solo falta el PIN
}

// Primer guarda el estado en su carpeta. Los fallos y la ficha viven en memoria: reiniciar el núcleo exige acceso al host.
type First struct {
	folder string
	now    func() time.Time

	mu       sync.Mutex
	e        state
	failures int       // from every origin, since desde
	since    time.Time // when the global count started
	until    time.Time // bloqueado hasta, para todos (past fallosGlobal)
	origins  map[string]*attempts
	token    [32]byte // hash de la vigente; cero = ninguna
	expires  time.Time
}

// Abrir lee el estado, o lo crea con un código nuevo. hayAdmin: ya hay una cuenta admin (la CLI), así que no hay asistente.
func Open(folder string, now func() time.Time, hasAdmin bool) (*First, error) {
	p := &First{folder: folder, now: now}
	b, err := os.ReadFile(filepath.Join(folder, stateFile))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &p.e); err != nil {
			return nil, err
		}
		if hasAdmin && !p.e.Finished && !p.e.Resumed {
			return p, p.finish()
		}
		return p, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	case hasAdmin:
		p.e.Finished = true
		return p, p.save()
	}
	return p, p.newer(false)
}

// nuevo código, escrito para el host, y el asistente pendiente. Con p.mu tomado (o antes de compartir p).
func (p *First) newer(resumed bool) error {
	c := newCode()
	h := sha256.Sum256(c)
	p.e = state{Hash: hex.EncodeToString(h[:]), Created: p.now().Unix(), Resumed: resumed}
	p.failures, p.until, p.token = 0, time.Time{}, [32]byte{}
	if err := write(filepath.Join(p.folder, CodeFile), append(c, '\n')); err != nil {
		return err
	}
	return p.save()
}

// Revisar, bajo el mismo candado que Hacer (terminar no puede pasar en medio): con el asistente ya terminado, f mira si hay que
// reabrirlo (hay admin pero el ejecutor no tiene PIN), y si dice que sí, se reabre con un código nuevo; al terminar solo se fija el
// PIN. Con el asistente abierto no hace nada.
func (p *First) Review(f func() (reopen bool, err error)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.e.Finished {
		return nil
	}
	yes, err := f()
	if err != nil || !yes {
		return err
	}
	return p.newer(true)
}

// Reanudado: el asistente se reabrió porque faltaba el PIN; la cuenta admin ya existe.
func (p *First) Resumed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Finished && p.e.Resumed
}

// nuevoCodigo: 8 símbolos del alfabeto sin ambiguos, cada uno uniforme (rand.Int no tiene sesgo).
func newCode() []byte {
	c := make([]byte, length)
	for i := range c {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err) // crypto/rand no falla en Linux
		}
		c[i] = alphabet[n.Int64()]
	}
	return c
}

// Pendiente: el asistente todavía existe.
func (p *First) Pending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Finished
}

func done() error {
	return fault.NotFound("El primer arranque ya se hizo").T("error.primer_arranque.hecho")
}

// Reclamar cambia el código por una ficha de un uso. 5 fallos seguidos bloquean 15 minutos para todos.
func (p *First) Claim(code, origin string) (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.origins == nil {
		p.origins = map[string]*attempts{}
	}
	or := p.origins[origin]
	if or == nil {
		for k, x := range p.origins { // bounded: the ones whose lock is over go first
			if len(p.origins) < maxOrigins {
				break
			}
			if !now.Before(x.until) {
				delete(p.origins, k)
			}
		}
		or = &attempts{}
		if len(p.origins) < maxOrigins {
			p.origins[origin] = or
		}
	}
	until := p.until
	if or.until.After(until) {
		until = or.until
	}
	switch {
	case p.e.Finished:
		return "", time.Time{}, done()
	case now.Before(until):
		s := int(math.Ceil(until.Sub(now).Seconds()))
		return "", time.Time{}, fault.TooMany("Demasiados intentos: espera %d s", s).T("error.primer_arranque.tope", "segundos", s).With(map[string]any{"segundos": s})
	case now.Sub(time.Unix(p.e.Created, 0)) >= life:
		return "", time.Time{}, fault.NoSession("codigo_vencido", "El código venció: crea la cuenta desde la consola, como dice el manual de instalación").T("error.primer_arranque.vencido")
	case p.token != [32]byte{} && now.Before(p.expires): // de un uso: mientras su ficha vale, ya se gastó
		return "", time.Time{}, fault.NoSession("codigo", "Ese código no es").T("error.primer_arranque.codigo")
	}
	h := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(p.e.Hash)) != 1 {
		if or.failures++; or.failures >= maxFailures {
			or.failures, or.until = 0, now.Add(block)
		}
		if now.Sub(p.since) >= block {
			p.failures, p.since = 0, now
		}
		if p.failures++; p.failures >= globalFailures {
			p.failures, p.until = 0, now.Add(block)
		}
		return "", time.Time{}, fault.NoSession("codigo", "Ese código no es").T("error.primer_arranque.codigo")
	}
	or.failures = 0
	f := rand.Text() + rand.Text() // 52 caracteres base32, 260 bits
	p.token, p.expires = sha256.Sum256([]byte(f)), now.Add(tokenLife)
	return f, p.expires, nil
}

// Espera: los segundos de Retry-After de un error de Reclamar; 0 si no es por el tope.
func Wait(err error) int {
	if f := fault.De(err); f != nil && f.HTTP == 429 {
		s, _ := f.Detail["segundos"].(int)
		return s
	}
	return 0
}

// Validar la ficha sin gastarla.
func (p *First) Validate(token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.validate(token)
}

func (p *First) validate(token string) error {
	if p.e.Finished {
		return done()
	}
	h := sha256.Sum256([]byte(token))
	if p.token == [32]byte{} || subtle.ConstantTimeCompare(h[:], p.token[:]) != 1 || !p.now().Before(p.expires) {
		return fault.NoSession("ficha", "La ficha no vale o venció: vuelve a escribir el código").T("error.primer_arranque.ficha")
	}
	return nil
}

// Terminar gasta la ficha: el asistente deja de existir y el código se borra.
func (p *First) Finish(token string) error { return p.Do(token, func() error { return nil }) }

// Hacer, bajo candado de principio a fin: valida la ficha, corre f y, si salió bien, termina. Si f falla, la ficha sigue valiendo.
func (p *First) Do(token string, f func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.validate(token); err != nil {
		return err
	}
	if err := f(); err != nil {
		return err
	}
	return p.finish()
}

// terminar: en memoria solo si quedó guardado; si el disco falla, el asistente sigue y la ficha vale.
func (p *First) finish() error {
	e := p.e
	e.Finished, e.Resumed = true, false
	if err := os.Remove(filepath.Join(p.folder, CodeFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := save(p.folder, e); err != nil {
		return err
	}
	p.e, p.token = e, [32]byte{}
	return nil
}

func (p *First) save() error { return save(p.folder, p.e) }

func save(folder string, e state) error {
	b, _ := json.Marshal(e)
	return write(filepath.Join(folder, stateFile), b)
}

// escribir de una vez (temporal y rename), 0600.
func write(rpath string, b []byte) error {
	t := rpath + ".nuevo"
	if err := os.WriteFile(t, b, 0o600); err != nil {
		return err
	}
	return os.Rename(t, rpath)
}
