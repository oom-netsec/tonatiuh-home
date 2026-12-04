package auditoria

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
)

// Silencio de un hallazgo: no lo borra, deja de contar.
type Silencio struct {
	Motivo string    `json:"motivo"`
	Quien  string    `json:"quien"`
	Cuando time.Time `json:"cuando"`
	Huella string    `json:"huella"` // de los renglones que se silenciaron
}

// Silencios guardados en ajustes: sin tabla nueva, volver a la versión anterior no exige reponer datos.
type Silencios struct {
	b     *base.Base
	bit   *bitacora.Bitacora
	ahora func() time.Time
}

// NuevosSilencios en la base de operación.
func NuevosSilencios(b *base.Base, bit *bitacora.Bitacora, ahora func() time.Time) *Silencios {
	return &Silencios{b, bit, ahora}
}

func clave(equipo, id string) string { return "silencio " + equipo + " " + id }

// De un equipo, por hallazgo.
func (s *Silencios) De(ctx context.Context, equipo string) (map[string]Silencio, error) {
	pre := clave(equipo, "")
	f, err := s.b.Lee().QueryContext(ctx, "SELECT clave, valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(pre), pre)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := map[string]Silencio{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		var x Silencio
		if err := json.Unmarshal([]byte(v), &x); err != nil {
			return nil, err
		}
		r[strings.TrimPrefix(k, pre)] = x
	}
	return r, f.Err()
}

// Poner uno, con su motivo. Quien llama ya vio que el hallazgo existe.
func (s *Silencios) Poner(ctx context.Context, equipo, id, huella, motivo, quien, desde string) error {
	j, err := json.Marshal(Silencio{motivo, quien, s.ahora().UTC(), huella})
	if err != nil {
		return err
	}
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave(equipo, id), string(j)); err != nil {
			return err
		}
		return s.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: "auditoría: silenciar", Objeto: bitacora.Texto(equipo + " " + id), OK: true, Detalle: motivo})
	})
}

// Quitar uno.
func (s *Silencios) Quitar(ctx context.Context, equipo, id, quien, desde string) error {
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		r, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave(equipo, id))
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fallo.NoExiste("Ese hallazgo no existe").T("error.auditoria.no_existe")
		}
		return s.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: "auditoría: oír", Objeto: bitacora.Texto(equipo + " " + id), OK: true})
	})
}

// Silenciado: un silencio con su equipo y su hallazgo (1.15: exportar e importar).
type Silenciado struct {
	Equipo, Hallazgo string
	Silencio
}

// Todos, de todos los equipos, en orden. Sin c, lo guardado.
func (s *Silencios) Todos(ctx context.Context, c base.Consultor) ([]Silenciado, error) {
	pre := "silencio "
	if c == nil {
		c = s.b.Lee()
	}
	f, err := c.QueryContext(ctx, "SELECT clave, valor FROM ajustes WHERE substr(clave, 1, ?) = ? ORDER BY clave", len(pre), pre)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := []Silenciado{}
	for f.Next() {
		var k, v string
		if err := f.Scan(&k, &v); err != nil {
			return nil, err
		}
		x := Silenciado{}
		x.Equipo, x.Hallazgo, _ = strings.Cut(strings.TrimPrefix(k, pre), " ")
		if err := json.Unmarshal([]byte(v), &x.Silencio); err != nil {
			return nil, err
		}
		r = append(r, x)
	}
	return r, f.Err()
}

// PonerEn y QuitarEn: dentro de una transacción de quien llama, sin asiento (lo anota quien importa).
func (s *Silencios) PonerEn(ctx context.Context, tx base.Consultor, x Silenciado) error {
	j, err := json.Marshal(x.Silencio)
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave(x.Equipo, x.Hallazgo), string(j))
	}
	return err
}

func (s *Silencios) QuitarEn(ctx context.Context, tx base.Consultor, equipo, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave(equipo, id))
	return err
}
