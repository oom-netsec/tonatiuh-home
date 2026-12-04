// Package versiones recuerda qué software dijo tener cada equipo y cuándo se vio otro. Nada de aquí se escribe a mano, y quién lo cambió no se sabe.
package versiones

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/textos"
)

const (
	clave      = "version " // en ajustes, con el id del equipo
	maxCambios = 100        // por equipo
	maxPorDia  = 6          // por equipo: una que va y viene no llena la historia
	margen     = 2 * time.Minute
	guardaCada = time.Hour // la hora de la última lectura; un cambio se guarda al momento
)

// Campos de los que se lleva historia.
var Campos = []string{"so", "version", "serie", "modelo"}

// Dato visto: qué y la última vez.
type Dato struct {
	Valor  string    `json:"valor"`
	Ultima time.Time `json:"ultima"`
}

// Cambio visto entre dos lecturas.
type Cambio struct {
	ID      string    `json:"id"`
	Equipo  string    `json:"-"`
	Campo   string    `json:"campo"`
	Antes   string    `json:"antes"`
	Despues string    `json:"despues"`
	Cuando  time.Time `json:"cuando"` // la última vez que se vio lo de antes
	Hasta   time.Time `json:"hasta"`  // la primera que se vio lo nuevo
	Fuente  string    `json:"fuente"`
}

// Leido de un equipo. Ahora: lo que dijo la última vez (lo que no dijo, falta). Sabido: lo último que sí dijo de cada campo.
type Leido struct {
	Ahora   map[string]string `json:"ahora"`
	Sabido  map[string]Dato   `json:"sabido"`
	Fuente  string            `json:"fuente"`
	Primera time.Time         `json:"primera"`
	Ultima  time.Time         `json:"ultima"`
	Cambios []Cambio          `json:"cambios"` // del más nuevo

	guardado time.Time
}

// Servicio de versiones.
type Servicio struct {
	b     *base.Base
	ahora func() time.Time
	log   *slog.Logger

	Casar  func(lectura.Version) (equipo string, hay bool) // de qué equipo es; con ninguno o con varios, de nadie
	Nombre func(equipo string) (nombre, linea string)
	Cambio func(equipo string)

	mu sync.Mutex
	m  map[string]*Leido
}

// Nuevo servicio, con lo guardado.
func Nuevo(ctx context.Context, b *base.Base, ahora func() time.Time, log *slog.Logger) (*Servicio, error) {
	s := &Servicio{b: b, ahora: ahora, log: log, m: map[string]*Leido{}, Casar: func(lectura.Version) (string, bool) { return "", false }, Nombre: func(string) (string, string) { return "", "" }, Cambio: func(string) {}}
	f, err := b.Lee().QueryContext(ctx, "SELECT clave, valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(clave), clave)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		x := &Leido{}
		if err := json.Unmarshal([]byte(v), x); err != nil || x.Sabido == nil { // uno dañado empieza de nuevo
			log.Error("versión que no se entiende", "error", err)
			continue
		}
		x.guardado = x.Ultima
		s.m[strings.TrimPrefix(k, clave)] = x
	}
	return s, f.Err()
}

func datos(v lectura.Version) map[string]string {
	m := map[string]string{}
	for k, x := range map[string]string{"so": v.SO, "version": v.Version, "serie": v.Serie, "modelo": v.Modelo} {
		if x = lectura.DeEquipo(x); x != "" {
			m[k] = x
		}
	}
	return m
}

// Recibir lo que dijeron los equipos. Lo que no casa con uno solo no se atribuye a nadie.
func (s *Servicio) Recibir(ctx context.Context, l []lectura.Version) {
	for _, v := range l {
		d := datos(v)
		if len(d) == 0 || v.Leido.IsZero() || !slices.Contains([]string{lectura.PorSNMP, lectura.PorRESTCONF, lectura.DelSistema, lectura.PorIPP, lectura.PorONVIF, lectura.PorAgente}, v.Fuente) {
			continue
		}
		e, hay := s.Casar(v)
		if v.Fuente == lectura.PorAgente { // el equipo es el de su credencial, no el de una IP
			e, hay = v.Equipo, v.Equipo != ""
		}
		if !hay {
			continue
		}
		if cambio, err := s.anotar(ctx, e, v, d); err != nil {
			s.log.Error("versión sin guardar", "equipo", e, "error", err)
		} else if cambio {
			s.Cambio(e)
		}
	}
}

func (s *Servicio) anotar(ctx context.Context, equipo string, v lectura.Version, d map[string]string) (cambio bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := v.Leido.UTC()
	antes := s.m[equipo]
	if t.After(s.ahora().Add(margen)) { // del futuro: su hora no es de fiar
		return false, nil
	}
	adelantada := antes != nil && antes.Ultima.After(s.ahora().Add(margen)) // la hora estuvo adelantada y ya se corrigió
	if antes != nil && !adelantada && !t.After(antes.Ultima) {              // la misma lectura otra vez, o una vieja
		return false, nil
	}
	n := &Leido{Ahora: d, Sabido: map[string]Dato{}, Fuente: v.Fuente, Primera: t, Ultima: t}
	if antes != nil {
		n.Primera, n.guardado = antes.Primera, antes.guardado
		if adelantada {
			n.Primera, n.guardado = t, time.Time{}
		}
		maps.Copy(n.Sabido, antes.Sabido)
		n.Cambios = slices.Clone(antes.Cambios)
		for _, k := range Campos {
			x, hay := antes.Sabido[k]
			if y := d[k]; hay && y != "" && y != x.Valor && enUnDia(n.Cambios, t) < maxPorDia {
				if x.Ultima.After(t) { // lo de antes se vio con la hora adelantada
					x.Ultima = t
				}
				n.Cambios = slices.Insert(n.Cambios, 0, Cambio{ID: ids.Nuevo(), Campo: k, Antes: x.Valor, Despues: y, Cuando: x.Ultima, Hasta: t, Fuente: v.Fuente})
				n.Primera, cambio = t, true
			}
		}
		n.Cambios = n.Cambios[:min(len(n.Cambios), maxCambios)]
	}
	otro := antes == nil || !maps.Equal(antes.Ahora, d)
	for k, y := range d {
		n.Sabido[k] = Dato{y, t}
	}
	if otro || t.Sub(n.guardado) >= guardaCada {
		n.guardado = t
		j, err := json.Marshal(n)
		if err != nil {
			return false, err
		}
		if err := s.b.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave+equipo, string(j))
			return err
		}); err != nil {
			return false, err // sin guardar no se da por visto: se intenta con la siguiente
		}
	}
	s.m[equipo] = n
	return cambio || antes == nil, nil
}

func enUnDia(l []Cambio, t time.Time) (n int) {
	for _, c := range l {
		if t.Sub(c.Hasta) < 24*time.Hour {
			n++
		}
	}
	return n
}

// De un equipo lo que se sabe; nulo si nada.
func (s *Servicio) De(equipo string) *Leido {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[equipo] // no se modifica: cada lectura hace uno nuevo
}

var dicho = map[string][2]string{"so": {"Se vio otro sistema en ", "linea.version.so"}, "version": {"Se vio otra versión en ", "linea.version.version"}, "serie": {"Se vio otra serie en ", "linea.version.serie"}, "modelo": {"Se vio otro modelo en ", "linea.version.modelo"}}

// Entre dos momentos, para la línea de tiempo. Sin autor.
func (s *Servicio) Entre(desde, hasta time.Time) (l []linea.Cambio) {
	s.mu.Lock()
	m := maps.Clone(s.m)
	s.mu.Unlock()
	for e, x := range m {
		nombre, equipo := s.Nombre(e)
		if nombre == "" { // ya no está
			continue
		}
		for _, c := range x.Cambios {
			if c.Hasta.Before(desde) || c.Hasta.After(hasta) {
				continue
			}
			h := c.Hasta
			l = append(l, linea.Cambio{ID: "v-" + c.ID, Equipo: equipo, EquipoID: e, Carril: "otros", Tipo: "version", Cuando: c.Cuando, Hasta: &h, Que: dicho[c.Campo][0] + nombre + ": " + c.Antes + " → " + c.Despues,
				T: textos.T(dicho[c.Campo][1], "equipo", nombre, "antes", c.Antes, "despues", c.Despues), Origenes: []linea.Origen{{Tipo: "version", Ref: c.ID, Cuando: c.Hasta}},
				NoSe: []linea.NoSe{{Campo: "quien", Motivo: "Se leyó del equipo, y él no dice quién lo cambió", T: textos.T("linea.motivo.version")}}})
		}
	}
	return l
}
