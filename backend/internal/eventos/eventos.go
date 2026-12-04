// Package eventos es el flujo en vivo (SSE): reparte, guarda los últimos para reanudar y suelta a quien no alcanza a leer.
package eventos

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	guardados = 512
	enCola    = 64
	maximo    = 48 // flujos abiertos en total
	porSesion = 6
	porDueno  = 12 // por cuenta o llave: una llave de pared con muchas sesiones no los llena (B10)
	paraAdmin = 6  // los últimos, solo para un admin
)

// Evento listo para mandar.
type Evento struct {
	n     int64
	tipo  string
	json  []byte
	pared []byte   // lo que le llega a la pared; nulo = lo mismo
	admin []byte   // lo que le llega al admin; nulo = lo mismo (1.16)
	solo  []string // a quiénes (cuenta o llave); nulo = a todos
	nunca bool     // a la pared no
}

// Centro reparte a todos los flujos.
type Centro struct {
	mu       sync.Mutex
	arranque string // un id de otro arranque no se puede reanudar
	n        int64
	ultimos  []Evento
	oyentes  map[*Flujo]struct{}
	miran    int
	enVivo   func(bool)
}

// Nuevo centro. enVivo avisa cuando alguien empieza o deja de mirar.
func Nuevo(enVivo func(bool)) *Centro {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return &Centro{arranque: hex.EncodeToString(b), oyentes: map[*Flujo]struct{}{}, enVivo: enVivo}
}

// Flujo de una pestaña.
type Flujo struct {
	C     <-chan Evento
	c     chan Evento
	Lento bool // se llenó su cola: se cortó
	Todo  bool // no se pudo reanudar: hay que volver a pedir todo
	quien string
	dueno string // su cuenta o su llave
	mira  bool   // cuenta como alguien que mira en vivo (la pared no: está prendida siempre)
}

// Publicar a todos. Nunca espera a nadie.
func (c *Centro) Publicar(tipo string, datos any) {
	if j, err := json.Marshal(datos); err == nil {
		c.publicar(Evento{tipo: tipo, json: j})
	}
}

// PublicarPara todos, pero a la pared lo suyo.
func (c *Centro) PublicarPara(tipo string, datos, pared any) {
	j, err := json.Marshal(datos)
	p, err2 := json.Marshal(pared)
	if err == nil && err2 == nil {
		c.publicar(Evento{tipo: tipo, json: j, pared: p})
	}
}

// PublicarAdmin a todos: al admin lo completo y a los demás lo público.
func (c *Centro) PublicarAdmin(tipo string, admin, demas any) {
	j, err := json.Marshal(demas)
	a, err2 := json.Marshal(admin)
	if err == nil && err2 == nil {
		c.publicar(Evento{tipo: tipo, json: j, admin: a})
	}
}

// PublicarSolo a las sesiones de esas cuentas o llaves.
func (c *Centro) PublicarSolo(tipo string, datos any, quienes ...string) {
	if j, err := json.Marshal(datos); err == nil && len(quienes) > 0 {
		c.publicar(Evento{tipo: tipo, json: j, solo: quienes})
	}
}

// PublicarSinPared a todos menos a las paredes.
func (c *Centro) PublicarSinPared(tipo string, datos any) {
	if j, err := json.Marshal(datos); err == nil {
		c.publicar(Evento{tipo: tipo, json: j, nunca: true})
	}
}

// Para dice si le toca a esa sesión: su cuenta o su llave, y si es una pared.
func (e Evento) Para(quien string, pared bool) bool {
	return !(pared && e.nunca) && (e.solo == nil || slices.Contains(e.solo, quien))
}

func (c *Centro) publicar(e Evento) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	e.n = c.n
	if e.tipo != "latido" {
		if c.ultimos = append(c.ultimos, e); len(c.ultimos) > guardados {
			c.ultimos = append([]Evento{}, c.ultimos[1:]...)
		}
	}
	for f := range c.oyentes {
		select {
		case f.c <- e:
		default:
			f.Lento = true
			c.quitar(f)
		}
	}
}

// Abrir un flujo; quien es su sesión y dueno su cuenta o llave; ultimo, su Last-Event-ID; mira = alguien lo está viendo. Falso si ya hay
// demasiados: en total (los últimos, solo para un admin), de esa sesión o de esa cuenta o llave.
func (c *Centro) Abrir(quien, dueno, ultimo string, mira, admin bool) (*Flujo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	suyos, deDueno := 0, 0
	for f := range c.oyentes {
		if f.quien == quien {
			suyos++
		}
		if f.dueno == dueno {
			deDueno++
		}
	}
	tope := maximo
	if !admin {
		tope -= paraAdmin
	}
	if len(c.oyentes) >= tope || suyos >= porSesion || deDueno >= porDueno {
		return nil, false
	}
	var atras []Evento
	f := &Flujo{quien: quien, dueno: dueno, mira: mira}
	if ultimo != "" {
		arranque, num, _ := strings.Cut(ultimo, "-")
		n, err := strconv.ParseInt(num, 10, 64)
		desde := c.n + 1
		if len(c.ultimos) > 0 {
			desde = c.ultimos[0].n
		}
		if err != nil || arranque != c.arranque || n > c.n || (n < desde-1 && c.n > 0) {
			f.Todo = true
		} else {
			for _, e := range c.ultimos {
				if e.n > n {
					atras = append(atras, e)
				}
			}
		}
	}
	f.c = make(chan Evento, enCola+len(atras))
	f.C = f.c
	for _, e := range atras {
		f.c <- e
	}
	c.oyentes[f] = struct{}{}
	if mira {
		if c.miran++; c.miran == 1 {
			c.enVivo(true)
		}
	}
	return f, true
}

// Cerrar un flujo.
func (c *Centro) Cerrar(f *Flujo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quitar(f)
}

func (c *Centro) quitar(f *Flujo) {
	if _, hay := c.oyentes[f]; !hay {
		return
	}
	delete(c.oyentes, f)
	close(f.c)
	if f.mira {
		if c.miran--; c.miran == 0 {
			c.enVivo(false)
		}
	}
}

// Abiertos cuenta los flujos.
func (c *Centro) Abiertos() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.oyentes) }

// Texto del evento en formato SSE, para una pared, un admin o los demás.
func (c *Centro) Texto(e Evento, pared, admin bool) []byte {
	var b bytes.Buffer
	j := e.json
	switch {
	case pared && e.pared != nil:
		j = e.pared
	case admin && e.admin != nil:
		j = e.admin
	}
	fmt.Fprintf(&b, "id: %s-%d\nevent: %s\ndata: %s\n\n", c.arranque, e.n, e.tipo, j)
	return b.Bytes()
}
