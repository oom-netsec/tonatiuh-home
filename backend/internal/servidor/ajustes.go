package servidor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/vivo"
	"unicode/utf8"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/sesiones"
)

func usuario(c sesiones.Cuenta) api.Usuario {
	return api.Usuario{Id: uid(c.ID), Usuario: c.Usuario, Nombre: c.Nombre, Rol: api.UsuarioRol(c.Rol), Activo: c.Activo, UltimaEntrada: c.UltimaEntrada}
}

func datosDe(n api.UsuarioNuevo) sesiones.Datos {
	return sesiones.Datos{Usuario: n.Usuario, Nombre: n.Nombre, Rol: string(n.Rol), Contrasena: n.Contrasena, Activo: n.Activo}
}

func (s *Servidor) ListarUsuarios(ctx context.Context, _ api.ListarUsuariosRequestObject) (api.ListarUsuariosResponseObject, error) {
	l, err := s.Sesiones.Cuentas(ctx)
	r := api.ListarUsuarios200JSONResponse{}
	for _, c := range l {
		r = append(r, usuario(c))
	}
	return r, err
}

func (s *Servidor) CrearUsuario(ctx context.Context, q api.CrearUsuarioRequestObject) (api.CrearUsuarioResponseObject, error) {
	p := de(ctx)
	c, err := s.Sesiones.Crear(ctx, datosDe(*q.Body), p.ses.Usuario, p.ip)
	return api.CrearUsuario201JSONResponse(usuario(c)), err
}

func (s *Servidor) EditarUsuario(ctx context.Context, q api.EditarUsuarioRequestObject) (api.EditarUsuarioResponseObject, error) {
	p := de(ctx)
	c, err := s.Sesiones.Editar(ctx, q.Usuario, datosDe(*q.Body), p.ses.Usuario, p.ip)
	return api.EditarUsuario200JSONResponse(usuario(c)), err
}

func (s *Servidor) BorrarUsuario(ctx context.Context, q api.BorrarUsuarioRequestObject) (api.BorrarUsuarioResponseObject, error) {
	p := de(ctx)
	return api.BorrarUsuario204Response{}, s.Sesiones.Borrar(ctx, q.Usuario, p.ses.Usuario, p.ip)
}

func (s *Servidor) ListarSesiones(ctx context.Context, _ api.ListarSesionesRequestObject) (api.ListarSesionesResponseObject, error) {
	l, err := s.Sesiones.Abiertas(ctx)
	r := api.ListarSesiones200JSONResponse{}
	for _, x := range l {
		r = append(r, api.SesionAbierta{Id: uid(x.ID), Usuario: x.Usuario, Desde: x.Desde, Aparato: x.Aparato, Inicio: x.Inicio, Ultima: x.Ultima, Actual: x.ID == de(ctx).ses.ID})
	}
	return r, err
}

func (s *Servidor) CerrarSesion(ctx context.Context, q api.CerrarSesionRequestObject) (api.CerrarSesionResponseObject, error) {
	p := de(ctx)
	return api.CerrarSesion204Response{}, s.Sesiones.Cerrar(ctx, q.Sesion, p.ses.Usuario, p.ip)
}

func (s *Servidor) ListarLlavesPared(ctx context.Context, _ api.ListarLlavesParedRequestObject) (api.ListarLlavesParedResponseObject, error) {
	l, err := s.Sesiones.Llaves(ctx)
	r := api.ListarLlavesPared200JSONResponse{}
	if err != nil {
		return nil, err
	}
	m, err := s.Juegos.DePared(ctx)
	for _, x := range l {
		y := llave(x)
		if z, hay := m[x.ID]; hay {
			y.Panel = uidP(&z.ID)
		}
		r = append(r, y)
	}
	return r, err
}

func llave(x sesiones.Llave) api.LlavePared {
	i := api.LlaveParedIdioma(x.Idioma)
	return api.LlavePared{Id: uid(x.ID), Nombre: x.Nombre, Creada: x.Creada, Ultima: x.Ultima, Idioma: &i}
}

func (s *Servidor) CrearLlavePared(ctx context.Context, q api.CrearLlaveParedRequestObject) (api.CrearLlaveParedResponseObject, error) {
	p := de(ctx)
	l, secreto, err := s.Sesiones.CrearLlave(ctx, q.Body.Nombre, string(o(q.Body.Idioma, "")), p.ses.Usuario, p.ip)
	return api.CrearLlavePared201JSONResponse{Llave: secreto, Datos: llave(l)}, err
}

func (s *Servidor) RevocarLlavePared(ctx context.Context, q api.RevocarLlaveParedRequestObject) (api.RevocarLlaveParedResponseObject, error) {
	p := de(ctx)
	return api.RevocarLlavePared204Response{}, s.Sesiones.RevocarLlave(ctx, q.Llave, p.ses.Usuario, p.ip)
}

func (s *Servidor) Fuentes(ctx context.Context, _ api.FuentesRequestObject) (api.FuentesResponseObject, error) {
	r := api.Fuentes200JSONResponse{}
	admin := de(ctx).ses.Rol == sesiones.Admin
	for _, f := range s.Vivo.Fuentes() {
		if !admin {
			f.Error = errorPublico(f.Error)
		}
		r = append(r, s.Fuente(f, f.Error))
	}
	return r, nil
}

// errorPublico: el error de una fuente trae direcciones, usuarios y URLs del recolector; fuera del admin, el texto público.
func errorPublico(e *string) *string {
	if e == nil || porqueFuente[*e] != "" { // esos no traen nada secreto
		return e
	}
	m := (&fallo.Fallo{Mensaje: *e}).Publico().Mensaje
	return &m
}

// PublicarFuente por el flujo en vivo: completo solo al admin.
func (s *Servidor) PublicarFuente(f vivo.Fuente) {
	s.Eventos.PublicarAdmin("fuente", s.Fuente(f, f.Error), s.Fuente(f, errorPublico(f.Error)))
}

// Fuente en la forma del contrato (también sale por el flujo en vivo).
// err: el que ve quien lo pide (completo o público).
func (s *Servidor) Fuente(f vivo.Fuente, err *string) api.Fuente {
	r := api.Fuente{Id: f.ID, Estado: api.FuenteEstado(f.Estado), UltimaBuena: f.UltimaBuena, Error: err, CadaS: f.CadaS}
	t := textos.Textos{}
	if err != nil {
		if k := porqueFuente[*err]; k != "" { // TP-Link y Bambu rechazada: el porqué en los dos idiomas
			t["error"] = textos.T(k)
		}
	}
	dato := func(k string) any { // from the key/value pairs
		for i := 0; i+1 < len(f.NotaDatos); i += 2 {
			if f.NotaDatos[i] == k {
				return f.NotaDatos[i+1]
			}
		}
		return nil
	}
	switch f.Nota { // lo que conviene saber de una fuente sana
	case "fuente.sondas.nada":
		r.Nota = new("Nada que medir: el inventario no tiene equipos que vigilar y no se conoce la puerta de enlace")
	case "fuente.sondas.puerta":
		r.Nota = new(fmt.Sprintf("El inventario no tiene equipos que vigilar: se mide la puerta de enlace (%v)", dato("ip")))
	case "fuente.syslog.descartados":
		r.Nota = new(fmt.Sprintf("Sin guardar desde que arrancó: %v de equipos que no están en el inventario y %v de depuración o de más", dato("ajenos"), dato("descartados")))
	}
	if r.Nota != nil {
		t["nota"] = textos.T(f.Nota, f.NotaDatos...)
	}
	if len(t) > 0 {
		r.Textos = enAPI(t)
	}
	return r
}

// porqueFuente: los errores de fuente públicos por diseño (sin direcciones, usuarios ni URLs) con su clave: viajan así también al lector
// y a la pared, en los dos idiomas. Los demás se tapan con el genérico.
var porqueFuente = map[string]string{lectura.TplinkOcupado: "tplink.ocupado", lectura.TplinkBloqueado: "tplink.bloqueado", lectura.TplinkContrasena: "tplink.contrasena",
	lectura.TplinkSesionPropia: "tplink.sesion_propia", lectura.TplinkRechazo: "tplink.rechazo", bambu.ErrRechazada.Error(): "error.bambu.rechazada"}

var versionContrato string // la del contrato incrustado; se lee al arrancar

func (s *Servidor) Acerca(context.Context, api.AcercaRequestObject) (api.AcercaResponseObject, error) {
	m, c := consumo()
	return api.Acerca200JSONResponse{Version: s.c.Version, Commit: s.c.Commit, Contrato: versionContrato, MemoriaMb: float32(m), CpuPct: float32(c), Desde: noCero(s.Desde), Disponible: s.disponible()}, nil
}

// Arranco anota cuándo arrancó por primera vez esta versión, y lo devuelve. Sin tabla nueva: en ajustes.
func Arranco(ctx context.Context, b *base.Base, version string, ahora time.Time) (desde time.Time, err error) {
	err = b.Tx(ctx, func(tx base.Consultor) error {
		var j string
		var x struct {
			Version string    `json:"version"`
			Desde   time.Time `json:"desde"`
		}
		// Una versión anterior la guardaba como 'version desde', que versiones leía como un equipo: se muda una vez.
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO ajustes SELECT 'acerca desde', valor FROM ajustes WHERE clave = 'version desde'"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = 'version desde'"); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = 'acerca desde'").Scan(&j)
		if err == nil && json.Unmarshal([]byte(j), &x) == nil && x.Version == version {
			desde = x.Desde
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		x.Version, x.Desde, desde = version, ahora.UTC(), ahora.UTC()
		d, err := json.Marshal(x)
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES ('acerca desde', ?)", string(d))
		}
		return err
	})
	return desde, err
}

var (
	versionLista  = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}-[0-9a-f]{10}(-[a-z0-9]+)*$`)
	commitListo   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	contratoListo = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// disponible: lo que dejó desplegar.sh desde la laptop. El servidor nunca lo busca en internet. Ausente, dañado o con algo fuera de forma: nulo.
func (s *Servidor) disponible() *api.VersionDisponible {
	if s.c.Avisos == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(s.c.Avisos, "disponible.json"), os.O_RDONLY|syscall.O_NONBLOCK, 0) // una tubería no detiene a nadie
	if err != nil {
		return nil
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() {
		return nil
	}
	d, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	var x api.VersionDisponible
	if err != nil || len(d) > 64<<10 || json.Unmarshal(d, &x) != nil || !versionLista.MatchString(x.Version) || !commitListo.MatchString(x.Commit) ||
		!contratoListo.MatchString(x.Contrato) || x.Preparada.IsZero() || len(x.Cambios) > 40 || len(x.Pasos) > 10 {
		return nil
	}
	for _, l := range [][]string{x.Cambios, x.Pasos} {
		for _, t := range l {
			if utf8.RuneCountInString(t) > 300 || !utf8.ValidString(t) {
				return nil
			}
		}
	}
	x.Cambios, x.Pasos = cmpOr(x.Cambios), cmpOr(x.Pasos)
	x.Nueva = x.Version != s.c.Version && (s.Desde.IsZero() || x.Preparada.After(s.Desde))
	return &x
}

var arranque = time.Now()

// consumo del núcleo: memoria residente en MB y CPU promedio de un núcleo desde que arrancó.
func consumo() (mb, pct float64) {
	if d, err := os.ReadFile("/proc/self/statm"); err == nil {
		if f := strings.Fields(string(d)); len(f) > 1 {
			p, _ := strconv.ParseFloat(f[1], 64)
			mb = p * float64(os.Getpagesize()) / (1 << 20)
		}
	} else {
		x := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
		metrics.Read(x)
		mb = float64(x[0].Value.Uint64()) / (1 << 20)
	}
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		s := float64(u.Utime.Sec+u.Stime.Sec) + float64(u.Utime.Usec+u.Stime.Usec)/1e6
		pct = 100 * s / max(1, time.Since(arranque).Seconds())
	}
	return math.Round(mb*10) / 10, math.Round(pct*100) / 100
}
