// Package paneles guarda los paneles y escenas de cada cuenta, y cuál enseña cada pared. Van en ajustes: sin tabla nueva, volver a la versión anterior no
// exige reponer datos. Se valida la forma, no que exista lo que nombran.
package paneles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
)

// Topes de una cuenta.
const (
	MaxPaneles = 12
	MaxPiezas  = 24
	MaxBytes   = 64 << 10
)

// Pieza de un panel. Los topes de texto y listas los pone el contrato.
type Pieza struct {
	ID       string   `json:"id"`
	Tipo     string   `json:"tipo"`
	Ancho    int      `json:"ancho"`
	Alto     int      `json:"alto"`
	Titulo   *string  `json:"titulo"`
	Camaras  []string `json:"camaras,omitempty"`
	Equipos  []string `json:"equipos,omitempty"`
	Metrica  *string  `json:"metrica,omitempty"`
	Horas    *int     `json:"horas,omitempty"`
	Puerto   *string  `json:"puerto,omitempty"`
	Piso     *string  `json:"piso,omitempty"`
	Personas []string `json:"personas,omitempty"`
}

// Escena: lo que un panel cambia en su pantalla mientras está abierto.
type Escena struct {
	Tema    *string  `json:"tema"`
	Camaras []string `json:"camaras"`
	Icono   string   `json:"icono"`
}

// Panel de una cuenta.
type Panel struct {
	ID       string  `json:"id"`
	Revision int     `json:"revision"`
	Nombre   string  `json:"nombre"`
	Piezas   []Pieza `json:"piezas"`
	Escena   *Escena `json:"escena"`
}

// Juego de una cuenta, en su orden.
type Juego struct {
	Paneles []Panel `json:"paneles"`
	Abre    *string `json:"abre"`
}

// Paneles guardados.
type Paneles struct {
	b   *base.Base
	bit *bitacora.Bitacora
	// Avisar a las sesiones de una cuenta y a las paredes que enseñan algo suyo.
	Avisar func(usuario string, paredes []string, panel string, revision int)
}

// Nuevos paneles en la base de operación.
func Nuevos(b *base.Base, bit *bitacora.Bitacora) *Paneles {
	return &Paneles{b: b, bit: bit, Avisar: func(string, []string, string, int) {}}
}

func noExiste() error { return fallo.NoExiste("Ese panel no existe").T("error.panel.no_existe") }

func leer(ctx context.Context, c base.Consultor, usuario string) (j Juego, err error) {
	j.Paneles = []Panel{}
	var t string
	err = c.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = ?", "paneles "+usuario).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return j, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(t), &j)
	}
	return j, err
}

// De una cuenta.
func (p *Paneles) De(ctx context.Context, usuario string) (Juego, error) {
	return leer(ctx, p.b.Lee(), usuario)
}

// cambiar el juego de una cuenta en una transacción.
func (p *Paneles) cambiar(ctx context.Context, usuario string, f func(*Juego) error) (j Juego, err error) {
	err = p.b.Tx(ctx, func(tx base.Consultor) error {
		if j, err = leer(ctx, tx, usuario); err != nil {
			return err
		}
		if err := f(&j); err != nil {
			return err
		}
		d, err := json.Marshal(j)
		if err != nil {
			return err
		}
		if len(d) > MaxBytes {
			return fallo.Invalido("grande", "Tus paneles pasan de %d KB", MaxBytes>>10).T("error.panel.grande", "n", MaxBytes>>10)
		}
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", "paneles "+usuario, string(d))
		return err
	})
	return j, err
}

func (p *Paneles) avisar(ctx context.Context, usuario, panel string, revision int) {
	l, _ := p.paredes(ctx, usuario, panel)
	p.Avisar(usuario, l, panel, revision)
}

// campos que pide (true) o admite (false) cada tipo de pieza.
var campos = map[string]map[string]bool{"camaras": {"camaras": true}, "plano": {"piso": false}, "presencia": {"personas": false}, "internet": {}, "estados": {"equipos": false}, "cifra": {"metrica": true},
	"grafica": {"metrica": true, "horas": true}, "puerto": {"puerto": true}, "impresion": {}, "atender": {}}

func validar(x Panel) error {
	vistas := map[string]bool{}
	for _, y := range x.Piezas {
		if vistas[y.ID] {
			return fallo.Invalido("pieza", "Hay dos piezas %s", y.ID).T("error.panel.repetida", "pieza", y.ID)
		}
		vistas[y.ID] = true
		c, conocida := campos[y.Tipo]
		trae := map[string]bool{"camaras": y.Camaras != nil, "equipos": y.Equipos != nil, "metrica": y.Metrica != nil, "horas": y.Horas != nil, "puerto": y.Puerto != nil, "piso": y.Piso != nil, "personas": y.Personas != nil}
		mal := !conocida
		for k, hay := range trae {
			pide, admite := c[k]
			mal = mal || hay && !admite || pide && !hay
		}
		if mal {
			return fallo.Invalido("pieza", "A la pieza %s le falta o le sobra algo", y.ID).T("error.panel.pieza", "pieza", y.ID)
		}
	}
	return nil
}

// Crear uno, al final.
func (p *Paneles) Crear(ctx context.Context, usuario string, x Panel) (Panel, error) {
	if err := validar(x); err != nil {
		return x, err
	}
	x.ID, x.Revision = ids.Nuevo(), 1
	_, err := p.cambiar(ctx, usuario, func(j *Juego) error {
		if len(j.Paneles) >= MaxPaneles {
			return fallo.Conflicto("tope", "A lo más %d paneles", MaxPaneles).T("error.panel.tope", "n", MaxPaneles)
		}
		j.Paneles = append(j.Paneles, x)
		return nil
	})
	if err == nil {
		p.avisar(ctx, usuario, x.ID, x.Revision)
	}
	return x, err
}

// ErrRevision con lo que hay ahora.
type ErrRevision struct{ Actual Panel }

func (ErrRevision) Error() string { return "revisión" }

// Guardar uno suyo, si nadie lo guardó antes.
func (p *Paneles) Guardar(ctx context.Context, usuario string, x Panel) (Panel, error) {
	if err := validar(x); err != nil {
		return x, err
	}
	_, err := p.cambiar(ctx, usuario, func(j *Juego) error {
		i := slices.IndexFunc(j.Paneles, func(y Panel) bool { return y.ID == x.ID })
		if i < 0 {
			return noExiste()
		}
		if j.Paneles[i].Revision != x.Revision {
			return ErrRevision{j.Paneles[i]}
		}
		x.Revision++
		j.Paneles[i] = x
		return nil
	})
	if err == nil {
		p.avisar(ctx, usuario, x.ID, x.Revision)
	}
	return x, err
}

// Borrar uno suyo. La pared que lo enseñaba vuelve a su pantalla.
func (p *Paneles) Borrar(ctx context.Context, usuario, id string) error {
	_, err := p.cambiar(ctx, usuario, func(j *Juego) error {
		n := len(j.Paneles)
		if j.Paneles = slices.DeleteFunc(j.Paneles, func(y Panel) bool { return y.ID == id }); len(j.Paneles) == n {
			return noExiste()
		}
		if j.Abre != nil && *j.Abre == id {
			j.Abre = nil
		}
		return nil
	})
	if err == nil {
		p.avisar(ctx, usuario, id, 0)
	}
	return err
}

// Ordenar los suyos y cuál abre al entrar.
func (p *Paneles) Ordenar(ctx context.Context, usuario string, orden []string, abre *string) (Juego, error) {
	j, err := p.cambiar(ctx, usuario, func(j *Juego) error {
		mal := func() error {
			return fallo.Invalido("orden", "El orden debe traer todos tus paneles, cada uno una vez").T("error.panel.orden")
		}
		var l []Panel
		for _, id := range orden {
			i := slices.IndexFunc(j.Paneles, func(y Panel) bool { return y.ID == id })
			if i < 0 || slices.ContainsFunc(l, func(y Panel) bool { return y.ID == id }) {
				return mal()
			}
			l = append(l, j.Paneles[i])
		}
		if len(l) != len(j.Paneles) || abre != nil && !slices.Contains(orden, *abre) {
			return mal()
		}
		if l == nil {
			l = []Panel{}
		}
		j.Paneles, j.Abre = l, abre
		return nil
	})
	if err == nil {
		p.avisar(ctx, usuario, "", 0)
	}
	return j, err
}

// ── pared ───────────────────────────────────────────────────────────────────

type enPared struct {
	Usuario string `json:"usuario"`
	Panel   string `json:"panel"`
}

const clavePared = "pared panel "

func (p *Paneles) deParedes(ctx context.Context) (map[string]enPared, error) {
	f, err := p.b.Lee().QueryContext(ctx, "SELECT substr(clave, ?), valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(clavePared)+1, len(clavePared), clavePared)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := map[string]enPared{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		var x enPared
		if err := json.Unmarshal([]byte(v), &x); err != nil {
			return nil, err
		}
		r[k] = x
	}
	return r, f.Err()
}

// paredes que enseñan ese panel.
func (p *Paneles) paredes(ctx context.Context, usuario, panel string) (l []string, err error) {
	m, err := p.deParedes(ctx)
	for k, x := range m {
		if x.Usuario == usuario && x.Panel == panel {
			l = append(l, k)
		}
	}
	slices.Sort(l)
	return l, err
}

// DePared: el que enseña cada llave, si todavía existe.
func (p *Paneles) DePared(ctx context.Context) (map[string]Panel, error) {
	m, err := p.deParedes(ctx)
	if err != nil {
		return nil, err
	}
	r := map[string]Panel{}
	for k, x := range m {
		j, err := p.De(ctx, x.Usuario)
		if err != nil {
			return nil, err
		}
		for _, y := range j.Paneles {
			if y.ID == x.Panel {
				r[k] = y
			}
		}
	}
	return r, nil
}

// PonerEnPared uno de quien lo pone; nulo, ninguno. Que la llave exista lo mira quien llama.
func (p *Paneles) PonerEnPared(ctx context.Context, llave, nombre, usuario string, panel *string, quien, desde string) error {
	err := p.b.Tx(ctx, func(tx base.Consultor) error {
		a := bitacora.Asiento{Quien: quien, Desde: desde, Que: "pared: panel", Objeto: bitacora.Texto(nombre), OK: true, Detalle: "ninguno"}
		if panel == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clavePared+llave); err != nil {
				return err
			}
			return p.bit.Anotar(ctx, tx, a)
		}
		j, err := leer(ctx, tx, usuario)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(j.Paneles, func(y Panel) bool { return y.ID == *panel })
		if i < 0 {
			return noExiste()
		}
		d, err := json.Marshal(enPared{usuario, *panel})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clavePared+llave, string(d)); err != nil {
			return err
		}
		a.Despues, a.Detalle = panel, j.Paneles[i].Nombre
		return p.bit.Anotar(ctx, tx, a)
	})
	if err == nil {
		p.Avisar(usuario, []string{llave}, "", 0)
	}
	return err
}
