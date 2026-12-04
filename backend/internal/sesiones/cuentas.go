package sesiones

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

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
)

var formaUsuario = regexp.MustCompile(`^[a-z0-9_.-]{3,30}$`)

// Cuenta es un usuario.
type Cuenta struct {
	ID, Usuario, Nombre, Rol string
	Activo                   bool
	UltimaEntrada            *time.Time
}

// Datos es lo que se puede poner en una cuenta; Contrasena y Activo nulos = sin cambio.
type Datos struct {
	Usuario, Nombre, Rol string
	Contrasena           *string
	Activo               *bool
}

func (d Datos) validar() error {
	switch {
	case !formaUsuario.MatchString(d.Usuario):
		return fallo.Invalido("usuario", "Usuario: de 3 a 30 letras minúsculas, números, punto o guion").T("error.cuenta.usuario")
	case strings.TrimSpace(d.Nombre) == "" || utf8.RuneCountInString(d.Nombre) > 60:
		return fallo.Invalido("nombre", "El nombre es obligatorio, hasta 60 caracteres").T("error.cuenta.nombre", "n", 60)
	case d.Rol != Admin && d.Rol != Lector:
		return fallo.Invalido("rol", "Rol desconocido").T("error.cuenta.rol")
	case d.Contrasena != nil && (utf8.RuneCountInString(*d.Contrasena) < minimoClave || len(*d.Contrasena) > maximoClave):
		return fallo.Invalido("contrasena", "La contraseña lleva de %d a %d caracteres", minimoClave, maximoClave).T("error.cuenta.contrasena", "minimo", minimoClave, "maximo", maximoClave)
	}
	return nil
}

const columnasCuenta = "id, usuario, nombre, rol, activo, ultima_entrada"

func leerCuenta(f interface{ Scan(...any) error }) (c Cuenta, err error) {
	var ult sql.NullInt64
	err = f.Scan(&c.ID, &c.Usuario, &c.Nombre, &c.Rol, &c.Activo, &ult)
	if ult.Valid {
		t := time.Unix(ult.Int64, 0).UTC()
		c.UltimaEntrada = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = fallo.NoExiste("Ese usuario no existe").T("error.cuenta.no_existe")
	}
	return c, err
}

// Cuentas lista los usuarios.
func (s *Servicio) Cuentas(ctx context.Context) ([]Cuenta, error) {
	filas, err := s.b.Lee().QueryContext(ctx, "SELECT "+columnasCuenta+" FROM usuarios ORDER BY usuario")
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	r := []Cuenta{}
	for filas.Next() {
		c, err := leerCuenta(filas)
		if err != nil {
			return nil, err
		}
		r = append(r, c)
	}
	return r, filas.Err()
}

// Crear agrega un usuario.
func (s *Servicio) Crear(ctx context.Context, d Datos, quien, desde string) (Cuenta, error) {
	if err := d.validar(); err != nil {
		return Cuenta{}, err
	}
	if d.Contrasena == nil {
		return Cuenta{}, fallo.Invalido("contrasena", "Falta la contraseña").T("error.cuenta.falta_contrasena")
	}
	h, err := hashear(ctx, *d.Contrasena)
	if err != nil {
		return Cuenta{}, err
	}
	c := Cuenta{ID: ids.Nuevo(), Usuario: d.Usuario, Nombre: d.Nombre, Rol: d.Rol, Activo: d.Activo == nil || *d.Activo}
	return c, s.b.Tx(ctx, func(tx base.Consultor) error {
		if err := s.libre(ctx, tx, d.Usuario, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO usuarios (id, usuario, nombre, rol, activo, clave, creado) VALUES (?,?,?,?,?,?,?)",
			c.ID, c.Usuario, c.Nombre, c.Rol, c.Activo, h, s.ahora().Unix()); err != nil {
			return err
		}
		return s.anotar(ctx, tx, quien, desde, "crear usuario", c.Usuario, true, "rol "+c.Rol)
	})
}

func (s *Servicio) libre(ctx context.Context, tx base.Consultor, usuario, salvo string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE usuario = ? AND id <> ?", usuario, salvo).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fallo.Conflicto("usuario_repetido", "Ya hay un usuario con ese nombre").T("error.cuenta.repetido")
	}
	return nil
}

// Editar cambia un usuario. Cambiar rol, contraseña o desactivarlo cierra sus sesiones.
func (s *Servicio) Editar(ctx context.Context, id string, d Datos, quien, desde string) (Cuenta, error) {
	if err := d.validar(); err != nil {
		return Cuenta{}, err
	}
	var h *string
	if d.Contrasena != nil {
		x, err := hashear(ctx, *d.Contrasena)
		if err != nil {
			return Cuenta{}, err
		}
		h = &x
	}
	var c Cuenta
	return c, s.b.Tx(ctx, func(tx base.Consultor) (err error) {
		if c, err = leerCuenta(tx.QueryRowContext(ctx, "SELECT "+columnasCuenta+" FROM usuarios WHERE id = ?", id)); err != nil {
			return err
		}
		antes := c
		if err := s.libre(ctx, tx, d.Usuario, id); err != nil {
			return err
		}
		c.Usuario, c.Nombre, c.Rol = d.Usuario, d.Nombre, d.Rol
		if d.Activo != nil {
			c.Activo = *d.Activo
		}
		if _, err := tx.ExecContext(ctx, "UPDATE usuarios SET usuario = ?, nombre = ?, rol = ?, activo = ?, clave = COALESCE(?, clave) WHERE id = ?",
			c.Usuario, c.Nombre, c.Rol, c.Activo, h, id); err != nil {
			return err
		}
		if err := s.quedaAdmin(ctx, tx); err != nil {
			return err
		}
		if antes.Rol != c.Rol || !c.Activo || h != nil {
			for _, q := range []string{"DELETE FROM sesiones WHERE usuario = ?", "DELETE FROM aparatos WHERE usuario = ?"} {
				if _, err := tx.ExecContext(ctx, q, id); err != nil {
					return err
				}
			}
		}
		detalle := "rol " + c.Rol
		if h != nil {
			detalle += ", contraseña nueva"
		}
		if !c.Activo {
			detalle += ", desactivado"
		}
		return s.anotar(ctx, tx, quien, desde, "editar usuario", c.Usuario, true, detalle)
	})
}

// Borrar quita un usuario y cierra sus sesiones.
func (s *Servicio) Borrar(ctx context.Context, id, quien, desde string) error {
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		c, err := leerCuenta(tx.QueryRowContext(ctx, "SELECT "+columnasCuenta+" FROM usuarios WHERE id = ?", id))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM usuarios WHERE id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", "paneles "+id); err != nil { // se van con la cuenta
			return err
		}
		if err := s.quedaAdmin(ctx, tx); err != nil {
			return err
		}
		return s.anotar(ctx, tx, quien, desde, "borrar usuario", c.Usuario, true, "")
	})
}

func (s *Servicio) quedaAdmin(ctx context.Context, tx base.Consultor) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE rol = 'admin' AND activo").Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fallo.Conflicto("ultimo_admin", "Debe quedar al menos un administrador activo").T("error.cuenta.ultimo_admin")
	}
	return nil
}

// Llave es una llave de pared (sin su secreto).
type Llave struct {
	ID, Nombre, Idioma string
	Creada             time.Time
	Ultima             *time.Time
}

// Llaves lista las llaves vigentes.
func (s *Servicio) Llaves(ctx context.Context) ([]Llave, error) {
	filas, err := s.b.Lee().QueryContext(ctx, "SELECT id, nombre, creada, ultima, preferencias FROM llaves_pared WHERE revocada IS NULL ORDER BY creada")
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	r := []Llave{}
	for filas.Next() {
		var l Llave
		var creada int64
		var ult sql.NullInt64
		var prefs string
		if err := filas.Scan(&l.ID, &l.Nombre, &creada, &ult, &prefs); err != nil {
			return nil, err
		}
		l.Creada, l.Idioma = time.Unix(creada, 0).UTC(), leerPreferencias(prefs).Idioma
		if ult.Valid {
			t := time.Unix(ult.Int64, 0).UTC()
			l.Ultima = &t
		}
		r = append(r, l)
	}
	return r, filas.Err()
}

// CrearLlave devuelve la llave y su secreto, que no se vuelve a mostrar. Sin idioma, el de fábrica.
func (s *Servicio) CrearLlave(ctx context.Context, nombre, idioma, quien, desde string) (Llave, string, error) {
	nombre = strings.TrimSpace(nombre)
	if n := utf8.RuneCountInString(nombre); n == 0 || n > 40 {
		return Llave{}, "", fallo.Invalido("nombre", "El nombre es obligatorio, hasta 40 caracteres").T("error.cuenta.nombre", "n", 40)
	}
	secreto, h := secretoNuevo()
	p := deFabrica
	p.Idioma = cmp.Or(idioma, p.Idioma)
	j, err := json.Marshal(p)
	if err != nil {
		return Llave{}, "", err
	}
	l := Llave{ID: ids.Nuevo(), Nombre: nombre, Idioma: p.Idioma, Creada: s.ahora().UTC().Truncate(time.Second)}
	err = s.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO llaves_pared (id, nombre, huella, creada, preferencias) VALUES (?,?,?,?,?)", l.ID, l.Nombre, h, l.Creada.Unix(), string(j)); err != nil {
			return err
		}
		return s.anotar(ctx, tx, quien, desde, "crear llave de pared", nombre, true, "")
	})
	return l, secreto, err
}

// RevocarLlave la invalida y cierra sus sesiones.
func (s *Servicio) RevocarLlave(ctx context.Context, id, quien, desde string) error {
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		var nombre string
		err := tx.QueryRowContext(ctx, "UPDATE llaves_pared SET revocada = ? WHERE id = ? AND revocada IS NULL RETURNING nombre", s.ahora().Unix(), id).Scan(&nombre)
		if errors.Is(err, sql.ErrNoRows) {
			return fallo.NoExiste("No existe").T("error.peticion.no_existe")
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
		return s.anotar(ctx, tx, quien, desde, "revocar llave de pared", nombre, true, "")
	})
}

// EsAdmin: esa cuenta (por su id) existe, es administrador y está activa.
func (s *Servicio) EsAdmin(ctx context.Context, cuenta string) (bool, error) {
	var si bool
	err := s.b.Lee().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM usuarios WHERE id = ? AND rol = 'admin' AND activo)", cuenta).Scan(&si)
	return si, err
}

// PonerIdioma de una cuenta recién creada (el primer arranque, 0.1).
func (s *Servicio) PonerIdioma(ctx context.Context, cuenta, idioma string) error {
	j, err := json.Marshal(Preferencias{Idioma: idioma})
	if err != nil {
		return err
	}
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "UPDATE usuarios SET preferencias = ? WHERE id = ?", string(j), cuenta)
		return err
	})
}

// HayAdmin: alguna cuenta admin activa. Sin ninguna, el primer arranque sigue pendiente.
func (s *Servicio) HayAdmin(ctx context.Context) (bool, error) {
	var n int
	err := s.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM usuarios WHERE rol = 'admin' AND activo").Scan(&n)
	return n > 0, err
}
