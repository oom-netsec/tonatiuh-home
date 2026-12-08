// Package sesiones lleva usuarios, sesiones y llaves de pared: quién es quién y cuánto dura.
package sesiones

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
)

const (
	SinUso      = 12 * time.Hour      // se cierra si no se usa
	MaximaVida  = 30 * 24 * time.Hour // y en todo caso a los 30 días, salvo la pared
	tocarCada   = time.Minute         // «última vez» no se escribe más seguido (SD)
	ventana     = 15 * time.Minute
	maxSesiones = 20 // vivas por cuenta o llave: la más vieja se cierra
)

// Roles.
const (
	Admin  = "admin"
	Lector = "lector"
	Pared  = "pared"
)

// Cuenta de la sesión; vacía si es de una pared.
func (s Sesion) Cuenta() string {
	if s.usuarioID == nil {
		return ""
	}
	return *s.usuarioID
}

// Llave de la pared; vacía si es de una cuenta.
func (s Sesion) Llave() string {
	if s.llave == nil {
		return ""
	}
	return *s.llave
}

// Preferencias de quien mira.
type Preferencias struct {
	Tema              string `json:"tema"`
	Nivel             string `json:"nivel"`
	ReducirMovimiento bool   `json:"reducirMovimiento"`
	Idioma            string `json:"idioma"` // es | en
}

var deFabrica = Preferencias{Tema: "oro", Nivel: "auto", Idioma: "en"} // English is the canonical language since 0.3

// Sesion es una sesión válida.
type Sesion struct {
	ID, Usuario, Rol string // Usuario: nombre de cuenta o «pared: nombre»
	usuarioID, llave *string
	Expira           time.Time
	Preferencias     Preferencias
}

// Servicio administra cuentas y sesiones sobre operacion.db.
type Servicio struct {
	b         *base.Base
	bit       *bitacora.Bitacora
	ahora     func() time.Time
	porPar    *limite // cuenta + IP
	porIP     *limite
	porCuenta *limite
	buenas    *limite // entradas que sí abrieron sesión, por cuenta o llave (B11)
	senuelo   string
}

// Nuevo prepara el servicio.
func Nuevo(ctx context.Context, b *base.Base, bit *bitacora.Bitacora, ahora func() time.Time) (*Servicio, error) {
	s, err := hashear(ctx, "señuelo: gasta el mismo tiempo con una cuenta que no existe")
	if err != nil {
		return nil, err
	}
	return &Servicio{b: b, bit: bit, ahora: ahora, senuelo: s, porPar: nuevoLimite(5, ventana, ahora), porIP: nuevoLimite(20, ventana, ahora), porCuenta: nuevoLimite(30, ventana, ahora), buenas: nuevoLimite(20, ventana, ahora)}, nil
}

func (s *Servicio) anotar(ctx context.Context, tx base.Consultor, quien, desde, que, objeto string, ok bool, detalle string) error {
	return s.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: bitacora.Texto(objeto), OK: ok, Detalle: detalle})
}

// Entrar valida usuario y contraseña y abre una sesión. Devuelve el secreto de la cookie.
func (s *Servicio) Entrar(ctx context.Context, usuario, contrasena, desde, aparato string) (Sesion, string, error) {
	cuenta := strings.ToLower(strings.TrimSpace(usuario))
	if len(cuenta) > 30 || len(contrasena) > maximoClave {
		cuenta, contrasena = "", ""
	}
	if s.buenas.lleno(cuenta) { // solo lo llena quien sabe la contraseña: antes de gastar el Argon2
		return Sesion{}, "", demasiados()
	}
	par := cuenta + "\x00" + desde
	if !s.porPar.tomar(par) {
		return Sesion{}, "", demasiados()
	}
	if !s.porIP.tomar(desde) {
		return Sesion{}, "", demasiados()
	}
	// el tope por cuenta frena a quien prueba desde muchas IP; un aparato desde el que esa cuenta ya entró no lo consume ni lo
	// sufre (nadie deja fuera al dueño de su propio iPad) y le quedan sus topes por cuenta+IP y por IP
	conocido, err := s.conocido(ctx, cuenta, desde)
	if err != nil {
		return Sesion{}, "", err
	}
	if !conocido && !s.porCuenta.tomar(cuenta) {
		return Sesion{}, "", demasiados()
	}
	var id, rol, guardada string
	var activo bool
	err = s.b.Lee().QueryRowContext(ctx, "SELECT id, rol, clave, activo FROM usuarios WHERE usuario = ?", cuenta).Scan(&id, &rol, &guardada, &activo)
	existe := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		guardada, err = s.senuelo, nil
	}
	if err != nil {
		return Sesion{}, "", err
	}
	// si quien intenta corta la conexión, el intento se comprueba y queda anotado igual
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer fin()
	bien, err := coincide(ctx, contrasena, guardada)
	if err != nil {
		return Sesion{}, "", err
	}
	if !bien || !existe || !activo {
		quien := "desconocido"
		if existe { // un nombre que no existe no se guarda: suele ser la contraseña tecleada en el campo equivocado
			quien = cuenta
		}
		if err := s.b.Tx(ctx, func(tx base.Consultor) error {
			return s.anotar(ctx, tx, quien, desde, "entrar", "", false, "usuario o contraseña incorrectos")
		}); err != nil {
			return Sesion{}, "", err
		}
		return Sesion{}, "", fallo.SinSesion("credencial", "Usuario o contraseña incorrectos").T("error.sesion.credencial")
	}
	s.porPar.olvidar(par)
	s.porIP.devolver(desde)
	if !conocido {
		s.porCuenta.devolver(cuenta)
	}
	if !s.buenas.tomar(cuenta) {
		return Sesion{}, "", demasiados()
	}
	return s.abrir(ctx, &id, nil, guardada, cuenta, desde, aparato)
}

// EntrarPared abre una sesión de solo lectura con la llave de un aparato.
func (s *Servicio) EntrarPared(ctx context.Context, llave, desde, aparato string) (Sesion, string, error) {
	if !s.porIP.tomar(desde) {
		return Sesion{}, "", demasiados()
	}
	var id, nombre string
	err := s.b.Lee().QueryRowContext(ctx, "SELECT id, nombre FROM llaves_pared WHERE huella = ? AND revocada IS NULL", huella(llave)).Scan(&id, &nombre)
	ctx = context.WithoutCancel(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.b.Tx(ctx, func(tx base.Consultor) error {
			return s.anotar(ctx, tx, "desconocido", desde, "entrar pared", "", false, "llave desconocida o revocada")
		}); err != nil {
			return Sesion{}, "", err
		}
		return Sesion{}, "", fallo.SinSesion("credencial", "Llave desconocida o revocada").T("error.sesion.llave")
	}
	if err != nil {
		return Sesion{}, "", err
	}
	s.porIP.devolver(desde)
	if !s.buenas.tomar("llave " + id) {
		return Sesion{}, "", demasiados()
	}
	return s.abrir(ctx, nil, &id, "", "pared: "+nombre, desde, aparato)
}

// conocido: esa cuenta entró desde esa IP en los últimos 30 días.
func (s *Servicio) conocido(ctx context.Context, cuenta, desde string) (si bool, err error) {
	err = s.b.Lee().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM aparatos a JOIN usuarios u ON u.id = a.usuario WHERE u.usuario = ? AND a.desde = ? AND a.ultima > ?)",
		cuenta, desde, s.ahora().Add(-MaximaVida).Unix()).Scan(&si)
	return si, err
}

func demasiados() error {
	return fallo.Demasiados("Demasiados intentos. Espera 15 minutos.").T("error.sesion.demasiados")
}

// abrir una sesión, si la contraseña (clave) o la llave siguen valiendo: pudieron cambiar mientras se comprobaban.
func (s *Servicio) abrir(ctx context.Context, usuario, llave *string, clave, quien, desde, aparato string) (Sesion, string, error) {
	secreto, h := secretoNuevo()
	t := s.ahora().Unix()
	err := s.b.Tx(ctx, func(tx base.Consultor) error {
		var vale bool
		q, args := "SELECT EXISTS (SELECT 1 FROM usuarios WHERE id = ? AND clave = ? AND activo)", []any{usuario, clave}
		if llave != nil {
			q, args = "SELECT EXISTS (SELECT 1 FROM llaves_pared WHERE id = ? AND revocada IS NULL)", []any{llave}
		}
		if err := tx.QueryRowContext(ctx, q, args...).Scan(&vale); err != nil {
			return err
		}
		if !vale {
			return fallo.SinSesion("credencial", "Usuario o contraseña incorrectos").T("error.sesion.credencial")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sesiones VALUES (?,?,?,?,?,?,?,?)", ids.Nuevo(), h, usuario, llave, desde, recortar(aparato, 200), t, t); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sesiones WHERE (usuario IS ?1 AND llave IS ?2) AND id NOT IN (
			SELECT id FROM sesiones WHERE usuario IS ?1 AND llave IS ?2 ORDER BY inicio DESC, rowid DESC LIMIT ?3)`, usuario, llave, maxSesiones); err != nil {
			return err
		}
		var id *string
		q, id = "UPDATE usuarios SET ultima_entrada = ? WHERE id = ?", usuario
		if llave != nil {
			q, id = "UPDATE llaves_pared SET ultima = ? WHERE id = ?", llave
		}
		if _, err := tx.ExecContext(ctx, q, t, *id); err != nil {
			return err
		}
		que := "entrar"
		if llave != nil {
			que = "entrar pared"
		} else if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO aparatos VALUES (?,?,?)", *usuario, desde, t); err != nil {
			return err
		}
		return s.anotar(ctx, tx, quien, desde, que, "", true, "")
	})
	if err != nil {
		return Sesion{}, "", err
	}
	ses, err := s.Validar(ctx, secreto)
	return ses, secreto, err
}

func recortar(t string, n int) string {
	t = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == utf8.RuneError {
			return -1
		}
		return r
	}, t)
	if r := []rune(t); len(r) > n {
		return string(r[:n])
	}
	return t
}

// Validar devuelve la sesión del secreto, o un 401. Alarga «última vez».
func (s *Servicio) Validar(ctx context.Context, secreto string) (Sesion, error) {
	return s.validar(ctx, secreto, true)
}

// Mirar es Validar sin contar como uso.
func (s *Servicio) Mirar(ctx context.Context, secreto string) (Sesion, error) {
	return s.validar(ctx, secreto, false)
}

func (s *Servicio) validar(ctx context.Context, secreto string, usar bool) (Sesion, error) {
	var ses Sesion
	var usuario, rol, pared sql.NullString
	var activo sql.NullBool
	var prefs string
	var inicio, ultima int64
	var revocada sql.NullInt64
	err := s.b.Lee().QueryRowContext(ctx, `SELECT s.id, s.usuario, s.llave, s.inicio, s.ultima, u.usuario, u.rol, u.activo, l.nombre, l.revocada, COALESCE(u.preferencias, l.preferencias)
		FROM sesiones s LEFT JOIN usuarios u ON u.id = s.usuario LEFT JOIN llaves_pared l ON l.id = s.llave WHERE s.huella = ?`, huella(secreto)).
		Scan(&ses.ID, &ses.usuarioID, &ses.llave, &inicio, &ultima, &usuario, &rol, &activo, &pared, &revocada, &prefs)
	if errors.Is(err, sql.ErrNoRows) {
		return Sesion{}, sinSesion()
	}
	if err != nil {
		return Sesion{}, err
	}
	t := s.ahora()
	tope := time.Unix(inicio, 0).Add(MaximaVida)
	ses.Expira = time.Unix(ultima, 0).Add(SinUso)
	if ses.llave == nil && tope.Before(ses.Expira) { // la pared no tiene vida máxima: se cierra al revocar su llave o sin uso
		ses.Expira = tope
	}
	if !t.Before(ses.Expira) || (ses.usuarioID != nil && !activo.Bool) || revocada.Valid {
		return Sesion{}, sinSesion()
	}
	ses.Usuario, ses.Rol = usuario.String, rol.String
	if ses.llave != nil {
		ses.Usuario, ses.Rol = "pared: "+pared.String, Pared
	}
	ses.Preferencias = leerPreferencias(prefs)
	if usar && t.Sub(time.Unix(ultima, 0)) >= tocarCada {
		if err := s.b.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, "UPDATE sesiones SET ultima = ? WHERE id = ?", t.Unix(), ses.ID)
			return err
		}); err != nil {
			return Sesion{}, err
		}
		ses.Expira = t.Add(SinUso)
		if ses.llave == nil && tope.Before(ses.Expira) {
			ses.Expira = tope
		}
	}
	return ses, nil
}

func sinSesion() error { return fallo.SinSesion("sin_sesion", "Entra primero").T("error.sesion.entra") }

func leerPreferencias(t string) Preferencias {
	p := deFabrica
	if t != "" {
		if err := json.Unmarshal([]byte(t), &p); err != nil {
			return deFabrica
		}
	}
	return p
}

// Salir cierra la sesión.
func (s *Servicio) Salir(ctx context.Context, ses Sesion, desde string) error {
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sesiones WHERE id = ?", ses.ID); err != nil {
			return err
		}
		return s.anotar(ctx, tx, ses.Usuario, desde, "salir", "", true, "")
	})
}

// GuardarPreferencias guarda las de la propia cuenta o pared.
func (s *Servicio) GuardarPreferencias(ctx context.Context, ses Sesion, p Preferencias) (Preferencias, error) {
	err := s.b.Tx(ctx, func(tx base.Consultor) error {
		tabla, id := "usuarios", ses.usuarioID
		if ses.llave != nil {
			tabla, id = "llaves_pared", ses.llave
		}
		if p.Idioma == "" { // sin decirlo no cambia; se lee aquí: otra pantalla pudo cambiarlo
			var antes string
			if err := tx.QueryRowContext(ctx, "SELECT preferencias FROM "+tabla+" WHERE id = ?", *id).Scan(&antes); err != nil {
				return err
			}
			p.Idioma = leerPreferencias(antes).Idioma
		}
		j, err := json.Marshal(p)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE "+tabla+" SET preferencias = ? WHERE id = ?", string(j), *id)
		return err
	})
	return p, err
}

// Abierta es una sesión en la lista del administrador.
type Abierta struct {
	ID, Usuario, Desde, Aparato string
	Inicio, Ultima              time.Time
}

// Abiertas lista las sesiones vigentes.
func (s *Servicio) Abiertas(ctx context.Context) ([]Abierta, error) {
	t := s.ahora()
	filas, err := s.b.Lee().QueryContext(ctx, `SELECT s.id, COALESCE(u.usuario, 'pared: ' || l.nombre), s.desde, s.aparato, s.inicio, s.ultima
		FROM sesiones s LEFT JOIN usuarios u ON u.id = s.usuario LEFT JOIN llaves_pared l ON l.id = s.llave
		WHERE s.ultima > ? AND (s.llave IS NOT NULL OR s.inicio > ?) ORDER BY s.ultima DESC`, t.Add(-SinUso).Unix(), t.Add(-MaximaVida).Unix())
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	r := []Abierta{}
	for filas.Next() {
		var a Abierta
		var ini, ult int64
		if err := filas.Scan(&a.ID, &a.Usuario, &a.Desde, &a.Aparato, &ini, &ult); err != nil {
			return nil, err
		}
		a.Inicio, a.Ultima = time.Unix(ini, 0).UTC(), time.Unix(ult, 0).UTC()
		r = append(r, a)
	}
	return r, filas.Err()
}

// Cerrar revoca una sesión.
func (s *Servicio) Cerrar(ctx context.Context, id, quien, desde string) error {
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		if err := uno(tx.ExecContext(ctx, "DELETE FROM sesiones WHERE id = ?", id)); err != nil {
			return err
		}
		return s.anotar(ctx, tx, quien, desde, "cerrar sesión", id, true, "")
	})
}

// Podar borra las sesiones vencidas.
func (s *Servicio) Podar(ctx context.Context) error {
	t := s.ahora()
	return s.b.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sesiones WHERE ultima <= ? OR (llave IS NULL AND inicio <= ?)", t.Add(-SinUso).Unix(), t.Add(-MaximaVida).Unix())
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM aparatos WHERE ultima <= ?", t.Add(-MaximaVida).Unix())
		}
		return err
	})
}

func uno(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, fallo.NoExiste("No existe").T("error.peticion.no_existe"))
	}
	return nil
}
