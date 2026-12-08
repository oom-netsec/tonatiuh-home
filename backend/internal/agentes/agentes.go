// Package agentes da de alta, rota y revoca la credencial MQTT del agente de cada equipo. La contraseña se ve una sola
// vez; aquí queda su hash, en ajustes (sin tabla nueva), y en <carpeta>/agentes.json para que el host arme el passwd y la ACL de mosquitto.
package agentes

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/lectura"
)

const (
	Archivo     = "agentes.json"   // lo vigila el host (Release)
	Aplicado    = "aplicado.json"  // el acuse del host: {cambiado, aplicado}; lo escribe solo él
	Passwd      = "agentes.passwd" // 0.1: los lee mosquitto, que los vigila y recarga (el vigilante escribe el acuse)
	ACL         = "agentes.acl"
	Maximo      = 24
	clave       = "agente " // en ajustes, con el id del equipo
	iteraciones = 10000
)

// Agente de un equipo.
type Agente struct {
	Equipo  string     `json:"equipo"`
	Usuario string     `json:"usuario"`
	Creado  time.Time  `json:"creado"`
	Rotado  *time.Time `json:"rotado"`
	Tema    string     `json:"-"`
	// Revocado: solo en los revocados que el broker aún no acusa
	Revocado *time.Time `json:"-"`
	hash     string
}

type guardado struct {
	Agente
	Hash string `json:"hash"`
}

// Servicio de agentes.
type Servicio struct {
	b         *base.Base
	bit       *bitacora.Bitacora
	carpeta   string // vacía: no está configurado y no se da de alta a nadie
	ahora     func() time.Time
	mu        sync.Mutex
	l         map[string]Agente    // equipo → agente
	escrito   string               // el «cambiado» del último agentes.json escrito
	sucio     bool                 // no se pudo escribir: lo guardado no está en el archivo
	revocados map[string]Agente    // revocados que el broker aún no acusa
	aplicados map[string]time.Time // equipo → cuándo vio el núcleo el acuse de su credencial (hora del servidor); sin él, pendiente
}

// Nuevo: lo guardado, y el archivo del host al día.
func Nuevo(ctx context.Context, b *base.Base, bit *bitacora.Bitacora, carpeta string, ahora func() time.Time) (*Servicio, error) {
	s := &Servicio{b: b, bit: bit, carpeta: carpeta, ahora: ahora, l: map[string]Agente{}, revocados: map[string]Agente{}, aplicados: map[string]time.Time{}}
	f, err := b.Lee().QueryContext(ctx, "SELECT valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(clave), clave)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var v string
		var g guardado
		if err := f.Scan(&v); err != nil || json.Unmarshal([]byte(v), &g) != nil {
			continue
		}
		g.Agente.hash, g.Agente.Tema = g.Hash, Tema(g.Usuario)
		s.l[g.Equipo] = g.Agente
		s.aplicados[g.Equipo] = g.Creado // de antes de arrancar: ya estaba aplicada
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	if carpeta != "" {
		s.sucio = s.escribir(s.l) != nil // si no se puede, se reintenta y se dice pendiente
	}
	return s, nil
}

// Usuario de MQTT de un equipo: agente- y su id entero en hex, sin guiones (antes las 12 últimas cifras, que podían chocar con
// ids escritos a mano).
func Usuario(equipo string) string {
	return "agente-" + strings.ToLower(strings.ReplaceAll(equipo, "-", ""))
}

// Tema donde publica.
func Tema(usuario string) string { return "tonatiuh/agente/" + usuario + "/estado" }

// De un equipo.
func (s *Servicio) De(equipo string) (Agente, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[equipo]
	return a, ok
}

// Lista de todos, por usuario.
func (s *Servicio) Lista() []Agente {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := slices.Collect(maps.Values(s.l))
	slices.SortFunc(l, func(a, b Agente) int { return strings.Compare(a.Usuario, b.Usuario) })
	return l
}

// Ordenes: quién es quién, para el recolector; un revocado ya no está. Desde: cuándo se vio el acuse de su credencial; sin acuse,
// pendiente (lo que llegue antes puede ser del revocado, que tiene el mismo usuario).
func (s *Servicio) Ordenes() []lectura.AgenteOrden {
	s.mu.Lock()
	s.pendiente()
	ap := maps.Clone(s.aplicados)
	s.mu.Unlock()
	r := []lectura.AgenteOrden{}
	for _, a := range s.Lista() {
		t, hay := ap[a.Equipo]
		r = append(r, lectura.AgenteOrden{Usuario: a.Usuario, Equipo: a.Equipo, Desde: t, Pendiente: !hay})
	}
	return r
}

// Aplicado: cuándo se vio el acuse de la credencial vigente de un equipo; falso si todavía no.
func (s *Servicio) Aplicado(equipo string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendiente()
	t, hay := s.aplicados[equipo]
	return t, hay
}

func sinBroker() error {
	return fallo.NoDisponible("agente", "No se pudo poner la credencial en el broker de la casa: no se dio de alta").T("error.agente.broker")
}

func noHay() error { return fallo.NoExiste("Este equipo no tiene agente").T("error.agente.no_hay") }

// Crear el agente de un equipo. La contraseña regresa una sola vez.
func (s *Servicio) Crear(ctx context.Context, equipo, quien, desde string) (Agente, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[equipo]; ok {
		return Agente{}, "", fallo.Conflicto("ya", "Este equipo ya tiene agente: rota su contraseña o revócalo").T("error.agente.ya")
	}
	if len(s.l) >= Maximo {
		return Agente{}, "", fallo.Conflicto("tope", "Ya hay %d agentes: es el tope", Maximo).T("error.agente.tope", "n", Maximo)
	}
	c, h := nueva()
	u := Usuario(equipo)
	a := Agente{Equipo: equipo, Usuario: u, Creado: s.ahora().UTC(), Tema: Tema(u), hash: h}
	err := s.cambiar(ctx, equipo, &a, "agente: alta", quien, desde)
	if err == nil {
		delete(s.aplicados, equipo) // pendiente hasta el acuse de esta credencial
		s.pendiente()
	}
	return a, c, err
}

// Rotar: otra contraseña; la anterior deja de servir.
func (s *Servicio) Rotar(ctx context.Context, equipo, quien, desde string) (Agente, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[equipo]
	if !ok {
		return Agente{}, "", noHay()
	}
	c, h := nueva()
	t := s.ahora().UTC()
	a.hash, a.Rotado = h, &t
	err := s.cambiar(ctx, equipo, &a, "agente: rotar", quien, desde)
	if err == nil {
		delete(s.aplicados, equipo) // like an alta: pending until the host acknowledges the new credential (audit 0.3)
		s.pendiente()
	}
	return a, c, err
}

// Revocar el agente de un equipo.
func (s *Servicio) Revocar(ctx context.Context, equipo, quien, desde string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[equipo]; !ok {
		return noHay()
	}
	return s.cambiar(ctx, equipo, nil, "agente: revocar", quien, desde)
}

// cambiar: primero el archivo del host (sin él, nada cambia), luego lo guardado con su renglón de bitácora; si eso falla, el archivo vuelve.
func (s *Servicio) cambiar(ctx context.Context, equipo string, a *Agente, que, quien, desde string) error {
	if s.carpeta == "" {
		return sinBroker()
	}
	nuevo := maps.Clone(s.l)
	usuario := Usuario(equipo)
	if a == nil {
		delete(nuevo, equipo)
	} else {
		nuevo[equipo] = *a
	}
	if err := s.escribir(nuevo); err != nil {
		return sinBroker()
	}
	err := s.b.Tx(context.WithoutCancel(ctx), func(tx base.Consultor) error {
		if a == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave+equipo); err != nil {
				return err
			}
		} else {
			j, err := json.Marshal(guardado{*a, a.hash})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", clave+equipo, string(j)); err != nil {
				return err
			}
		}
		return s.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: que, Objeto: bitacora.Texto(usuario), OK: true, Detalle: "equipo " + equipo})
	})
	if err != nil {
		s.sucio = s.escribir(s.l) != nil
		return err
	}
	if v, ok := s.l[equipo]; ok && a == nil {
		t := s.ahora().UTC()
		v.Revocado = &t
		s.revocados[equipo] = v
	}
	s.l, s.sucio = nuevo, false
	return nil
}

// QuitarEn: la credencial de un equipo que se retira o se borra se va en la misma transacción del inventario.
// despues se llama ya guardado; sin agente, nil y nada que hacer.
func (s *Servicio) QuitarEn(ctx context.Context, tx base.Consultor, equipo, quien, desde string) (despues func(), err error) {
	s.mu.Lock()
	a, ok := s.l[equipo]
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave = ?", clave+equipo); err != nil {
		return nil, err
	}
	if err := s.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: quien, Desde: desde, Que: "agente: revocar", Objeto: bitacora.Texto(a.Usuario), OK: true, Detalle: "equipo " + equipo + ", al quitarlo del inventario"}); err != nil {
		return nil, err
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		nuevo := maps.Clone(s.l)
		delete(nuevo, equipo)
		s.sucio = s.escribir(nuevo) != nil // el recolector ya no lo toma; el broker, cuando se pueda escribir
		t := s.ahora().UTC()
		a.Revocado = &t
		s.l, s.revocados[equipo] = nuevo, a
	}, nil
}

// Pendiente: el host no ha acusado el último agentes.json (aplicado.json falta, no se entiende o es de otro).
func (s *Servicio) Pendiente() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendiente()
}

func (s *Servicio) pendiente() bool {
	if s.carpeta == "" {
		s.acusados()
		return false
	}
	if s.sucio {
		s.sucio = s.escribir(s.l) != nil
	}
	var x struct {
		Cambiado string `json:"cambiado"`
	}
	d, err := os.ReadFile(filepath.Join(s.carpeta, Aplicado))
	if s.sucio || err != nil || json.Unmarshal(d, &x) != nil || x.Cambiado != s.escrito {
		return true
	}
	clear(s.revocados)
	s.acusados()
	return false
}

// acusados: con el acuse a la vista, las credenciales vigentes que esperaban quedan aplicadas desde ahora.
func (s *Servicio) acusados() {
	for eq := range s.l {
		if _, hay := s.aplicados[eq]; !hay {
			s.aplicados[eq] = s.ahora().UTC()
		}
	}
}

// Revocado: uno que se revocó y el broker aún no acusa.
func (s *Servicio) Revocado(equipo string) (Agente, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendiente()
	a, ok := s.revocados[equipo]
	return a, ok
}

// escribir <carpeta>/agentes.json entero o nada (temporal y rename, que es lo que vigila el host).
func (s *Servicio) escribir(l map[string]Agente) error {
	type uno struct {
		Usuario string `json:"usuario"`
		Hash    string `json:"hash"`
	}
	t := s.ahora().UTC()
	if e, err := time.Parse(time.RFC3339Nano, s.escrito); err == nil && !t.After(e) {
		t = e.Add(time.Microsecond) // cada archivo con su propio «cambiado»: es lo que acusa el host
	}
	x := struct {
		Cambiado string `json:"cambiado"`
		Agentes  []uno  `json:"agentes"`
	}{t.Format(time.RFC3339Nano), []uno{}}
	for _, a := range l {
		x.Agentes = append(x.Agentes, uno{a.Usuario, a.hash})
	}
	slices.SortFunc(x.Agentes, func(a, b uno) int { return strings.Compare(a.Usuario, b.Usuario) })
	d, err := json.Marshal(x)
	if err != nil {
		return err
	}
	var passwd, acl strings.Builder // el tema lo pone el núcleo: aunque tomaran la credencial, solo alcanza el suyo
	for _, a := range x.Agentes {
		passwd.WriteString(a.Usuario + ":" + a.Hash + "\n")
		acl.WriteString("user " + a.Usuario + "\ntopic write tonatiuh/agente/" + a.Usuario + "/estado\n")
	}
	// la ACL y el passwd antes que agentes.json: lo que vigila el host (y su acuse) siempre ve lo que mosquitto va a leer
	for _, x := range []struct {
		n    string
		d    []byte
		modo os.FileMode
	}{{ACL, []byte(acl.String()), 0o640}, {Passwd, []byte(passwd.String()), 0o640}, {Archivo, d, 0o640}} {
		if err := s.poner(x.n, x.d, x.modo); err != nil {
			return err
		}
	}
	s.escrito = x.Cambiado
	return nil
}

// poner un archivo de la carpeta entero o nada (temporal y rename).
func (s *Servicio) poner(nombre string, d []byte, modo os.FileMode) error {
	f, err := os.CreateTemp(s.carpeta, ".agentes-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(modo), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), filepath.Join(s.carpeta, nombre)); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

// nueva contraseña (32 bytes al azar: 43 caracteres) y su hash.
func nueva() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	sal := make([]byte, 12)
	_, _ = rand.Read(sal)
	c := base64.RawURLEncoding.EncodeToString(b)
	return c, hash(c, sal, iteraciones)
}

// hash PBKDF2-SHA512 en el formato $7$ de mosquitto 2.x: $7$<iteraciones>$<sal base64>$<hash base64>.
func hash(c string, sal []byte, n int) string {
	h, _ := pbkdf2.Key(sha512.New, c, sal, n, 64)
	return "$7$" + strconv.Itoa(n) + "$" + base64.StdEncoding.EncodeToString(sal) + "$" + base64.StdEncoding.EncodeToString(h)
}

// Coincide: si esa contraseña es la de ese hash.
func Coincide(c, h string) bool {
	p := strings.Split(h, "$")
	if len(p) != 5 || p[1] != "7" {
		return false
	}
	n, err := strconv.Atoi(p[2])
	sal, e2 := base64.StdEncoding.DecodeString(p[3])
	if err != nil || e2 != nil || n < 1 || n > 1_000_000 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hash(c, sal, n)), []byte(h)) == 1
}
