package sessions

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
)

var userShape = regexp.MustCompile(`^[a-z0-9_.-]{3,30}$`)

// Cuenta es un usuario.
type Account struct {
	ID, User, Name, Role string
	Active               bool
	LastIn               *time.Time
}

// Datos es lo que se puede poner en una cuenta; Contrasena y Activo nulos = sin cambio.
type Data struct {
	User, Name, Role string
	Password         *string
	Active           *bool
}

func (d Data) validate() error {
	switch {
	case !userShape.MatchString(d.User):
		return fault.Invalid("usuario", "Usuario: de 3 a 30 letras minúsculas, números, punto o guion").T("error.cuenta.usuario")
	case strings.TrimSpace(d.Name) == "" || utf8.RuneCountInString(d.Name) > 60:
		return fault.Invalid("nombre", "El nombre es obligatorio, hasta 60 caracteres").T("error.cuenta.nombre", "n", 60)
	case d.Role != Admin && d.Role != Viewer:
		return fault.Invalid("rol", "Rol desconocido").T("error.cuenta.rol")
	case d.Password != nil && (utf8.RuneCountInString(*d.Password) < minKey || len(*d.Password) > maxKey):
		return fault.Invalid("contrasena", "La contraseña lleva de %d a %d caracteres", minKey, maxKey).T("error.cuenta.contrasena", "minimo", minKey, "maximo", maxKey)
	}
	return nil
}

const accountColumns = "id, usuario, nombre, rol, activo, ultima_entrada"

func readAccount(f interface{ Scan(...any) error }) (c Account, err error) {
	var last sql.NullInt64
	err = f.Scan(&c.ID, &c.User, &c.Name, &c.Role, &c.Active, &last)
	if last.Valid {
		t := time.Unix(last.Int64, 0).UTC()
		c.LastIn = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fault.NotFound("Ese usuario no existe").T("error.cuenta.no_existe")
	}
	return c, err
}

// Cuentas lista los usuarios.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.b.Reads().QueryContext(ctx, "SELECT "+accountColumns+" FROM usuarios ORDER BY usuario")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := []Account{}
	for rows.Next() {
		c, err := readAccount(rows)
		if err != nil {
			return nil, err
		}
		r = append(r, c)
	}
	return r, rows.Err()
}

// Crear agrega un usuario.
func (s *Service) Create(ctx context.Context, d Data, who, since string) (Account, error) {
	if err := d.validate(); err != nil {
		return Account{}, err
	}
	if d.Password == nil {
		return Account{}, fault.Invalid("contrasena", "Falta la contraseña").T("error.cuenta.falta_contrasena")
	}
	h, err := hash(ctx, *d.Password)
	if err != nil {
		return Account{}, err
	}
	c := Account{ID: ids.New(), User: d.User, Name: d.Name, Role: d.Role, Active: d.Active == nil || *d.Active}
	return c, s.b.Tx(ctx, func(tx db.Querier) error {
		if err := s.free(ctx, tx, d.User, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO usuarios (id, usuario, nombre, rol, activo, clave, creado) VALUES (?,?,?,?,?,?,?)",
			c.ID, c.User, c.Name, c.Role, c.Active, h, s.now().Unix()); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "crear usuario", c.User, true, "rol "+c.Role)
	})
}

func (s *Service) free(ctx context.Context, tx db.Querier, user, except string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE usuario = ? AND id <> ?", user, except).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fault.Conflict("usuario_repetido", "Ya hay un usuario con ese nombre").T("error.cuenta.repetido")
	}
	return nil
}

// Editar cambia un usuario. Cambiar rol, contraseña o desactivarlo cierra sus sesiones.
func (s *Service) Edit(ctx context.Context, id string, d Data, who, since string) (Account, error) {
	if err := d.validate(); err != nil {
		return Account{}, err
	}
	var h *string
	if d.Password != nil {
		x, err := hash(ctx, *d.Password)
		if err != nil {
			return Account{}, err
		}
		h = &x
	}
	var c Account
	return c, s.b.Tx(ctx, func(tx db.Querier) (err error) {
		if c, err = readAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM usuarios WHERE id = ?", id)); err != nil {
			return err
		}
		before := c
		if err := s.free(ctx, tx, d.User, id); err != nil {
			return err
		}
		c.User, c.Name, c.Role = d.User, d.Name, d.Role
		if d.Active != nil {
			c.Active = *d.Active
		}
		if _, err := tx.ExecContext(ctx, "UPDATE usuarios SET usuario = ?, nombre = ?, rol = ?, activo = ?, clave = COALESCE(?, clave) WHERE id = ?",
			c.User, c.Name, c.Role, c.Active, h, id); err != nil {
			return err
		}
		if err := s.adminRemains(ctx, tx); err != nil {
			return err
		}
		if before.Role != c.Role || !c.Active || h != nil {
			for _, q := range []string{"DELETE FROM sesiones WHERE usuario = ?", "DELETE FROM aparatos WHERE usuario = ?"} {
				if _, err := tx.ExecContext(ctx, q, id); err != nil {
					return err
				}
			}
		}
		detail := "rol " + c.Role
		if h != nil {
			detail += ", contraseña nueva"
		}
		if !c.Active {
			detail += ", desactivado"
		}
		return s.record(ctx, tx, who, since, "editar usuario", c.User, true, detail)
	})
}

// Borrar quita un usuario y cierra sus sesiones.
func (s *Service) Delete(ctx context.Context, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		c, err := readAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM usuarios WHERE id = ?", id))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM usuarios WHERE id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", "paneles "+id); err != nil { // se van con la cuenta
			return err
		}
		if err := s.adminRemains(ctx, tx); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "borrar usuario", c.User, true, "")
	})
}

func (s *Service) adminRemains(ctx context.Context, tx db.Querier) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE rol = 'admin' AND activo").Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fault.Conflict("ultimo_admin", "Debe quedar al menos un administrador activo").T("error.cuenta.ultimo_admin")
	}
	return nil
}

// Llave es una llave de pared (sin su secreto).
type Key struct {
	ID, Name, Language string
	Created            time.Time
	Last               *time.Time
}

// Llaves lista las llaves vigentes.
func (s *Service) Keys(ctx context.Context) ([]Key, error) {
	rows, err := s.b.Reads().QueryContext(ctx, "SELECT id, nombre, creada, ultima, preferencias FROM llaves_pared WHERE revocada IS NULL ORDER BY creada")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := []Key{}
	for rows.Next() {
		var l Key
		var created int64
		var last sql.NullInt64
		var prefs string
		if err := rows.Scan(&l.ID, &l.Name, &created, &last, &prefs); err != nil {
			return nil, err
		}
		l.Created, l.Language = time.Unix(created, 0).UTC(), readPreferences(prefs).Language
		if last.Valid {
			t := time.Unix(last.Int64, 0).UTC()
			l.Last = &t
		}
		r = append(r, l)
	}
	return r, rows.Err()
}

// CrearLlave devuelve la llave y su secreto, que no se vuelve a mostrar. Sin idioma, el de fábrica.
func (s *Service) CreateKey(ctx context.Context, name, language, who, since string) (Key, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 40 {
		return Key{}, "", fault.Invalid("nombre", "El nombre es obligatorio, hasta 40 caracteres").T("error.cuenta.nombre", "n", 40)
	}
	secret, h := newSecret()
	p := factoryDefault
	p.Language = cmp.Or(language, p.Language)
	j, err := json.Marshal(p)
	if err != nil {
		return Key{}, "", err
	}
	l := Key{ID: ids.New(), Name: name, Language: p.Language, Created: s.now().UTC().Truncate(time.Second)}
	err = s.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO llaves_pared (id, nombre, huella, creada, preferencias) VALUES (?,?,?,?,?)", l.ID, l.Name, h, l.Created.Unix(), string(j)); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "crear llave de pared", name, true, "")
	})
	return l, secret, err
}

// RevocarLlave la invalida y cierra sus sesiones.
func (s *Service) RevokeKey(ctx context.Context, id, who, since string) error {
	return s.b.Tx(ctx, func(tx db.Querier) error {
		var name string
		err := tx.QueryRowContext(ctx, "UPDATE llaves_pared SET revocada = ? WHERE id = ? AND revocada IS NULL RETURNING nombre", s.now().Unix(), id).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.NotFound("No existe").T("error.peticion.no_existe")
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sesiones WHERE llave = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", "pared panel "+id); err != nil {
			return err
		}
		return s.record(ctx, tx, who, since, "revocar llave de pared", name, true, "")
	})
}

// EsAdmin: esa cuenta (por su id) existe, es administrador y está activa.
func (s *Service) IsAdmin(ctx context.Context, account string) (bool, error) {
	var yes bool
	err := s.b.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM usuarios WHERE id = ? AND rol = 'admin' AND activo)", account).Scan(&yes)
	return yes, err
}

// PonerIdioma de una cuenta recién creada (el primer arranque, 0.1).
func (s *Service) SetLanguage(ctx context.Context, account, language string) error {
	j, err := json.Marshal(Preferences{Language: language})
	if err != nil {
		return err
	}
	return s.b.Tx(ctx, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "UPDATE usuarios SET preferencias = ? WHERE id = ?", string(j), account)
		return err
	})
}

// HayAdmin: alguna cuenta admin activa. Sin ninguna, el primer arranque sigue pendiente.
func (s *Service) HasAdmin(ctx context.Context) (bool, error) {
	var n int
	err := s.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE rol = 'admin' AND activo").Scan(&n)
	return n > 0, err
}
