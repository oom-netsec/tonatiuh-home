package inventario

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"

	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
)

// MaxPisos de una casa.
const MaxPisos = 8

var idPiso = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,23}$`)

// PisoNuevo: lo que pide «Pared» para un piso vacío o para cambiarlo (0.2).
type PisoNuevo struct {
	Titulo           string
	Orden            *int // su lugar, de 0; nulo: al final (o donde estaba, al editar)
	AnchoCm, FondoCm int
}

func (n PisoNuevo) validar() error {
	switch {
	case n.Titulo == "" || len([]rune(n.Titulo)) > 40:
		return fallo.Invalido("titulo", "Los pisos no son válidos: titulo").T("error.plano.pisos", "motivo", "titulo")
	case n.AnchoCm < 100 || n.AnchoCm > 100000 || n.FondoCm < 100 || n.FondoCm > 100000:
		return fallo.Invalido("medidas", "Los pisos no son válidos: medidas").T("error.plano.pisos", "motivo", "medidas")
	}
	return nil
}

func noHayPiso() error { return fallo.NoExiste("Ese piso no existe").T("error.plano.piso_no_existe") }

// insertarPiso con sus columnas por nombre (la tabla crece con las migraciones).
func (c *cambio) insertarPiso(n int, p Piso, muros, cuartos, dibujo []byte) error {
	var fondo *string
	if p.Fondo != nil {
		j, err := json.Marshal(p.Fondo)
		if err != nil {
			return err
		}
		s := string(j)
		fondo = &s
	}
	return c.exec("INSERT INTO pisos (id, orden, titulo, altura_cm, muros, cuartos, dibujo, ancho_cm, fondo_cm, fondo) VALUES (?,?,?,?,?,?,?,?,?,?)",
		p.ID, n, p.Titulo, p.AlturaCm, string(muros), string(cuartos), string(dibujo), p.AnchoCm, p.FondoCm, fondo)
}

// guardarPisos: los pisos, en ese orden, en lugar de los que había. Los equipos de un piso que ya no está se quedan sin lugar.
func (c *cambio) guardarPisos(l []Piso, que, objeto string) error {
	if err := c.exec("DELETE FROM pisos"); err != nil {
		return err
	}
	quedan := map[string]bool{}
	for n, p := range l {
		if p.Muros == nil {
			p.Muros = [][]float64{}
		}
		if p.Cuartos == nil {
			p.Cuartos = []Cuarto{}
		}
		muros, err1 := json.Marshal(p.Muros)
		cuartos, err2 := json.Marshal(p.Cuartos)
		dibujo, err3 := json.Marshal(p.Dibujo)
		if err := errors.Join(err1, err2, err3, c.insertarPiso(n, p, muros, cuartos, dibujo)); err != nil {
			return err
		}
		quedan[p.ID] = true
	}
	for _, e := range c.f.Equipos {
		if e.Lugar != nil && !quedan[e.Lugar.Piso] {
			x := copia(e)
			x.Lugar = nil
			if err := c.ponerEquipo(x, "Su piso ya no está"); err != nil {
				return err
			}
		}
	}
	c.otro = true
	c.asiento = &bitacora.Asiento{Que: "inventario: " + que, Objeto: bitacora.Texto(objeto), OK: true}
	return nil
}

func (c *cambio) indicePiso(id string) int {
	return slices.IndexFunc(c.f.Pisos, func(p Piso) bool { return p.ID == id })
}

// CrearPiso vacío, sin cuartos ni muros; el id lo pone el núcleo.
func (v *Inventario) CrearPiso(ctx context.Context, a Actor, n PisoNuevo) (*Piso, error) {
	if err := n.validar(); err != nil {
		return nil, err
	}
	var r Piso
	_, err := v.cambiar(ctx, a, "piso", n.Titulo, func(c *cambio) error {
		if len(c.f.Pisos) >= MaxPisos {
			return fallo.Conflicto("demasiados", "A lo más %d pisos", MaxPisos).T("error.plano.demasiados_pisos", "n", MaxPisos)
		}
		id := "p" + ids.Nuevo()[len(ids.Nuevo())-8:]
		for c.indicePiso(id) >= 0 {
			id = "p" + ids.Nuevo()[len(ids.Nuevo())-8:]
		}
		r = Piso{ID: id, Titulo: n.Titulo, AlturaCm: 260, AnchoCm: &n.AnchoCm, FondoCm: &n.FondoCm}
		l := slices.Clone(c.f.Pisos)
		i := len(l)
		if n.Orden != nil {
			i = min(*n.Orden, len(l))
		}
		return c.guardarPisos(slices.Insert(l, i, r), "piso", "creó «"+n.Titulo+"»")
	})
	return &r, err
}

// EditarPiso: nombre, orden y medidas; sus cuartos, muros y fondo se quedan.
func (v *Inventario) EditarPiso(ctx context.Context, a Actor, id string, n PisoNuevo) (*Piso, error) {
	if err := n.validar(); err != nil {
		return nil, err
	}
	var r Piso
	_, err := v.cambiar(ctx, a, "piso", id, func(c *cambio) error {
		i := c.indicePiso(id)
		if i < 0 {
			return noHayPiso()
		}
		r = c.f.Pisos[i]
		r.Titulo, r.AnchoCm, r.FondoCm = n.Titulo, &n.AnchoCm, &n.FondoCm
		l := slices.Delete(slices.Clone(c.f.Pisos), i, i+1)
		if n.Orden != nil {
			i = min(*n.Orden, len(l))
		}
		return c.guardarPisos(slices.Insert(l, i, r), "piso", "cambió «"+n.Titulo+"»")
	})
	return &r, err
}

// QuitarPiso con su fondo; sus equipos se quedan sin lugar.
func (v *Inventario) QuitarPiso(ctx context.Context, a Actor, id string) error {
	_, err := v.cambiar(ctx, a, "piso", id, func(c *cambio) error {
		i := c.indicePiso(id)
		if i < 0 {
			return noHayPiso()
		}
		return c.guardarPisos(slices.Delete(slices.Clone(c.f.Pisos), i, i+1), "piso", "quitó «"+c.f.Pisos[i].Titulo+"»")
	})
	return err
}

// ImportarPisos en el formato de GET /casa/pisos: reemplaza la geometría; el fondo de los que siguen se conserva.
func (v *Inventario) ImportarPisos(ctx context.Context, a Actor, l []Piso) error {
	vistos := map[string]bool{}
	for i, p := range l {
		switch {
		case !idPiso.MatchString(p.ID) || vistos[p.ID]:
			return fallo.Invalido("pisos", "Los pisos no son válidos: id %d", i+1).T("error.plano.pisos", "motivo", "id "+strconv.Itoa(i+1))
		case p.Titulo == "" || len([]rune(p.Titulo)) > 40:
			return fallo.Invalido("pisos", "Los pisos no son válidos: titulo %d", i+1).T("error.plano.pisos", "motivo", "titulo "+strconv.Itoa(i+1))
		}
		vistos[p.ID] = true
	}
	if len(l) == 0 || len(l) > MaxPisos {
		return fallo.Invalido("pisos", "Los pisos no son válidos: cantidad").T("error.plano.pisos", "motivo", "cantidad")
	}
	_, err := v.cambiar(ctx, a, "piso", "importó los pisos", func(c *cambio) error {
		n := slices.Clone(l)
		for i := range n {
			if j := c.indicePiso(n[i].ID); j >= 0 {
				n[i].Fondo = c.f.Pisos[j].Fondo
			} else {
				n[i].Fondo = nil
			}
		}
		return c.guardarPisos(n, "piso", "importó "+strconv.Itoa(len(n))+" pisos")
	})
	return err
}

// PonerFondo: lo que se sabe de la imagen de fondo de un piso (el archivo ya quedó guardado); nulo lo quita.
func (v *Inventario) PonerFondo(ctx context.Context, a Actor, id string, f *Fondo) error {
	_, err := v.cambiar(ctx, a, "fondo de piso", id, func(c *cambio) error {
		i := c.indicePiso(id)
		if i < 0 {
			return noHayPiso()
		}
		if f == nil && c.f.Pisos[i].Fondo == nil {
			return fallo.NoExiste("Ese piso no tiene fondo").T("error.plano.sin_fondo")
		}
		var j *string
		if f != nil {
			b, err := json.Marshal(f)
			if err != nil {
				return err
			}
			s := string(b)
			j = &s
		}
		c.otro = true
		c.asiento = &bitacora.Asiento{Que: "inventario: fondo de piso", Objeto: bitacora.Texto(id), OK: true}
		return c.exec("UPDATE pisos SET fondo = ? WHERE id = ?", j, id)
	})
	return err
}

// QuitarFondo de un piso.
func (v *Inventario) QuitarFondo(ctx context.Context, a Actor, id string) error {
	return v.PonerFondo(ctx, a, id, nil)
}
