package inventario

import (
	"context"
	"encoding/json"

	"tonatiuh/backend/internal/fallo"
)

// Importacion es un inventario completo que llega de fuera, una sola vez.
type Importacion struct {
	Equipos  []*Equipo
	Enlaces  []Enlace
	Diagrama Diagrama
	Pisos    []Piso
	Red      Red
}

// Importar llena un inventario vacío. Con algo ya guardado se niega: la verdad vive aquí, no en el archivo.
func (v *Inventario) Importar(ctx context.Context, a Actor, i Importacion) error {
	_, err := v.cambiar(ctx, a, "importación", "", func(c *cambio) error {
		if len(c.f.Equipos) > 0 || len(c.f.Pisos) > 0 {
			return fallo.Conflicto("no_vacio", "El inventario no está vacío: la importación es de una sola vez").T("error.inventario.no_vacio")
		}
		if err := validarRed(i.Red); err != nil {
			return err
		}
		red, err := json.Marshal(i.Red)
		if err != nil {
			return err
		}
		if err := c.exec("INSERT INTO ajustes VALUES ('red', ?)", string(red)); err != nil {
			return err
		}
		for n, p := range i.Pisos {
			muros, err := json.Marshal(p.Muros)
			if err != nil {
				return err
			}
			cuartos, err := json.Marshal(p.Cuartos)
			if err != nil {
				return err
			}
			dibujo, err := json.Marshal(p.Dibujo)
			if err != nil {
				return err
			}
			if err := c.exec("INSERT INTO pisos VALUES (?,?,?,?,?,?,?)", p.ID, n, p.Titulo, p.AlturaCm, string(muros), string(cuartos), string(dibujo)); err != nil {
				return err
			}
			c.f.Pisos = append(c.f.Pisos, p)
		}
		pisos := c.pisos()
		for _, e := range i.Equipos {
			if err := (Nuevo{Nombre: e.Nombre, Tipo: e.Tipo, Lugar: e.Lugar, Vigilancia: &e.Vigilancia, RolRed: &e.RolRed}).aplicar(e, pisos); err != nil {
				return err
			}
			if err := c.ponerEquipo(e, "Importó "+e.Nombre); err != nil {
				return err
			}
		}
		for _, x := range i.Enlaces {
			if err := c.validarEnlace(x); err != nil {
				return err
			}
			if err := c.ponerEnlace(x, "Importó un enlace"); err != nil {
				return err
			}
		}
		return c.ponerDiagrama(i.Diagrama, "Importó el diagrama")
	})
	return err
}
