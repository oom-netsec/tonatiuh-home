// Package primer es el primer arranque: un código de un uso, que imprime el instalador, se cambia por una ficha que deja crear la
// primera cuenta admin y fijar el PIN. Sin el código, nadie en la red se queda con el panel.
package primer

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

	"tonatiuh/backend/internal/fallo"
)

const (
	ArchivoCodigo = "primer-arranque.txt"  // el código en claro, solo para el host (instalador y «tonatiuh estado»)
	archivoEstado = "primer-arranque.json" // su hash y si ya se terminó

	alfabeto     = "ABCDEFGHJKMNPQRSTUVWXYZ23456789" // sin 0, O, 1, I ni L
	largo        = 8
	vida         = 24 * time.Hour
	vidaFicha    = 30 * time.Minute
	fallosMax    = 5   // per origin (audit 0.3: it used to be for everyone, so any device on the LAN could lock the owner out)
	fallosGlobal = 100 // from all origins within bloqueo: 31⁸ codes, so this gets nowhere, and a device changing its IP still waits
	maxOrigenes  = 1024
	bloqueo      = 15 * time.Minute
)

// intentos of one origin.
type intentos struct {
	fallos int
	hasta  time.Time // locked until
}

type estado struct {
	Hash      string `json:"hash"`
	Creado    int64  `json:"creado"`
	Terminado bool   `json:"terminado"`
	Reanudado bool   `json:"reanudado,omitempty"` // ya hay admin; solo falta el PIN
}

// Primer guarda el estado en su carpeta. Los fallos y la ficha viven en memoria: reiniciar el núcleo exige acceso al host.
type Primer struct {
	carpeta string
	ahora   func() time.Time

	mu       sync.Mutex
	e        estado
	fallos   int       // from every origin, since desde
	desde    time.Time // when the global count started
	hasta    time.Time // bloqueado hasta, para todos (past fallosGlobal)
	origenes map[string]*intentos
	ficha    [32]byte // hash de la vigente; cero = ninguna
	vence    time.Time
}

// Abrir lee el estado, o lo crea con un código nuevo. hayAdmin: ya hay una cuenta admin (la CLI), así que no hay asistente.
func Abrir(carpeta string, ahora func() time.Time, hayAdmin bool) (*Primer, error) {
	p := &Primer{carpeta: carpeta, ahora: ahora}
	b, err := os.ReadFile(filepath.Join(carpeta, archivoEstado))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &p.e); err != nil {
			return nil, err
		}
		if hayAdmin && !p.e.Terminado && !p.e.Reanudado {
			return p, p.terminar()
		}
		return p, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	case hayAdmin:
		p.e.Terminado = true
		return p, p.guardar()
	}
	return p, p.nuevo(false)
}

// nuevo código, escrito para el host, y el asistente pendiente. Con p.mu tomado (o antes de compartir p).
func (p *Primer) nuevo(reanudado bool) error {
	c := nuevoCodigo()
	h := sha256.Sum256(c)
	p.e = estado{Hash: hex.EncodeToString(h[:]), Creado: p.ahora().Unix(), Reanudado: reanudado}
	p.fallos, p.hasta, p.ficha = 0, time.Time{}, [32]byte{}
	if err := escribir(filepath.Join(p.carpeta, ArchivoCodigo), append(c, '\n')); err != nil {
		return err
	}
	return p.guardar()
}

// Revisar, bajo el mismo candado que Hacer (terminar no puede pasar en medio): con el asistente ya terminado, f mira si hay que
// reabrirlo (hay admin pero el ejecutor no tiene PIN), y si dice que sí, se reabre con un código nuevo; al terminar solo se fija el
// PIN. Con el asistente abierto no hace nada.
func (p *Primer) Revisar(f func() (reabrir bool, err error)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.e.Terminado {
		return nil
	}
	si, err := f()
	if err != nil || !si {
		return err
	}
	return p.nuevo(true)
}

// Reanudado: el asistente se reabrió porque faltaba el PIN; la cuenta admin ya existe.
func (p *Primer) Reanudado() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Terminado && p.e.Reanudado
}

// nuevoCodigo: 8 símbolos del alfabeto sin ambiguos, cada uno uniforme (rand.Int no tiene sesgo).
func nuevoCodigo() []byte {
	c := make([]byte, largo)
	for i := range c {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alfabeto))))
		if err != nil {
			panic(err) // crypto/rand no falla en Linux
		}
		c[i] = alfabeto[n.Int64()]
	}
	return c
}

// Pendiente: el asistente todavía existe.
func (p *Primer) Pendiente() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.e.Terminado
}

func hecho() error {
	return fallo.NoExiste("El primer arranque ya se hizo").T("error.primer_arranque.hecho")
}

// Reclamar cambia el código por una ficha de un uso. 5 fallos seguidos bloquean 15 minutos para todos.
func (p *Primer) Reclamar(codigo, origen string) (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ahora := p.ahora()
	if p.origenes == nil {
		p.origenes = map[string]*intentos{}
	}
	o := p.origenes[origen]
	if o == nil {
		for k, x := range p.origenes { // bounded: the ones whose lock is over go first
			if len(p.origenes) < maxOrigenes {
				break
			}
			if !ahora.Before(x.hasta) {
				delete(p.origenes, k)
			}
		}
		o = &intentos{}
		if len(p.origenes) < maxOrigenes {
			p.origenes[origen] = o
		}
	}
	hasta := p.hasta
	if o.hasta.After(hasta) {
		hasta = o.hasta
	}
	switch {
	case p.e.Terminado:
		return "", time.Time{}, hecho()
	case ahora.Before(hasta):
		s := int(math.Ceil(hasta.Sub(ahora).Seconds()))
		return "", time.Time{}, fallo.Demasiados("Demasiados intentos: espera %d s", s).T("error.primer_arranque.tope", "segundos", s).Con(map[string]any{"segundos": s})
	case ahora.Sub(time.Unix(p.e.Creado, 0)) >= vida:
		return "", time.Time{}, fallo.SinSesion("codigo_vencido", "El código venció: crea la cuenta desde la consola, como dice el manual de instalación").T("error.primer_arranque.vencido")
	case p.ficha != [32]byte{} && ahora.Before(p.vence): // de un uso: mientras su ficha vale, ya se gastó
		return "", time.Time{}, fallo.SinSesion("codigo", "Ese código no es").T("error.primer_arranque.codigo")
	}
	h := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(codigo))))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(h[:])), []byte(p.e.Hash)) != 1 {
		if o.fallos++; o.fallos >= fallosMax {
			o.fallos, o.hasta = 0, ahora.Add(bloqueo)
		}
		if ahora.Sub(p.desde) >= bloqueo {
			p.fallos, p.desde = 0, ahora
		}
		if p.fallos++; p.fallos >= fallosGlobal {
			p.fallos, p.hasta = 0, ahora.Add(bloqueo)
		}
		return "", time.Time{}, fallo.SinSesion("codigo", "Ese código no es").T("error.primer_arranque.codigo")
	}
	o.fallos = 0
	f := rand.Text() + rand.Text() // 52 caracteres base32, 260 bits
	p.ficha, p.vence = sha256.Sum256([]byte(f)), ahora.Add(vidaFicha)
	return f, p.vence, nil
}

// Espera: los segundos de Retry-After de un error de Reclamar; 0 si no es por el tope.
func Espera(err error) int {
	if f := fallo.De(err); f != nil && f.HTTP == 429 {
		s, _ := f.Detalle["segundos"].(int)
		return s
	}
	return 0
}

// Validar la ficha sin gastarla.
func (p *Primer) Validar(ficha string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.validar(ficha)
}

func (p *Primer) validar(ficha string) error {
	if p.e.Terminado {
		return hecho()
	}
	h := sha256.Sum256([]byte(ficha))
	if p.ficha == [32]byte{} || subtle.ConstantTimeCompare(h[:], p.ficha[:]) != 1 || !p.ahora().Before(p.vence) {
		return fallo.SinSesion("ficha", "La ficha no vale o venció: vuelve a escribir el código").T("error.primer_arranque.ficha")
	}
	return nil
}

// Terminar gasta la ficha: el asistente deja de existir y el código se borra.
func (p *Primer) Terminar(ficha string) error { return p.Hacer(ficha, func() error { return nil }) }

// Hacer, bajo candado de principio a fin: valida la ficha, corre f y, si salió bien, termina. Si f falla, la ficha sigue valiendo.
func (p *Primer) Hacer(ficha string, f func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.validar(ficha); err != nil {
		return err
	}
	if err := f(); err != nil {
		return err
	}
	return p.terminar()
}

// terminar: en memoria solo si quedó guardado; si el disco falla, el asistente sigue y la ficha vale.
func (p *Primer) terminar() error {
	e := p.e
	e.Terminado, e.Reanudado = true, false
	if err := os.Remove(filepath.Join(p.carpeta, ArchivoCodigo)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := guardar(p.carpeta, e); err != nil {
		return err
	}
	p.e, p.ficha = e, [32]byte{}
	return nil
}

func (p *Primer) guardar() error { return guardar(p.carpeta, p.e) }

func guardar(carpeta string, e estado) error {
	b, _ := json.Marshal(e)
	return escribir(filepath.Join(carpeta, archivoEstado), b)
}

// escribir de una vez (temporal y rename), 0600.
func escribir(ruta string, b []byte) error {
	t := ruta + ".nuevo"
	if err := os.WriteFile(t, b, 0o600); err != nil {
		return err
	}
	return os.Rename(t, ruta)
}
