// Package agentes da de alta, rota y revoca la credencial MQTT del agente de cada equipo. La contraseña se ve una sola
// vez; aquí queda su hash, en ajustes (sin tabla nueva), y en <carpeta>/agentes.json para que el host arme el passwd y la ACL de mosquitto.
package agents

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

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
)

const (
	File       = "agents.json"   // lo vigila el host (Release)
	Applied    = "applied.json"  // el acuse del host: {cambiado, aplicado}; lo escribe solo él
	Passwd     = "agents.passwd" // 0.1: los lee mosquitto, que los vigila y recarga (el vigilante escribe el acuse)
	ACL        = "agents.acl"
	Max        = 24
	keyName    = "agent " // en ajustes, con el id del equipo
	iterations = 10000
)

// Agente de un equipo.
type Agent struct {
	Device  string     `json:"device"`
	User    string     `json:"user"`
	Created time.Time  `json:"created"`
	Rotated *time.Time `json:"rotated"`
	Topic   string     `json:"-"`
	// Revocado: solo en los revocados que el broker aún no acusa
	Revoked *time.Time `json:"-"`
	hash    string
}

type saved struct {
	Agent
	Hash string `json:"hash"`
}

// Servicio de agentes.
type Service struct {
	b       *db.Base
	bit     *auditlog.AuditLog
	folder  string // vacía: no está configurado y no se da de alta a nadie
	now     func() time.Time
	mu      sync.Mutex
	l       map[string]Agent     // equipo → agente
	written string               // el «cambiado» del último agentes.json escrito
	dirty   bool                 // no se pudo escribir: lo guardado no está en el archivo
	revoked map[string]Agent     // revocados que el broker aún no acusa
	applied map[string]time.Time // equipo → cuándo vio el núcleo el acuse de su credencial (hora del servidor); sin él, pendiente
}

// Nuevo: lo guardado, y el archivo del host al día.
func New(ctx context.Context, b *db.Base, bit *auditlog.AuditLog, folder string, now func() time.Time) (*Service, error) {
	s := &Service{b: b, bit: bit, folder: folder, now: now, l: map[string]Agent{}, revoked: map[string]Agent{}, applied: map[string]time.Time{}}
	f, err := b.Reads().QueryContext(ctx, "SELECT value FROM settings WHERE substr(key, 1, ?) = ?", len(keyName), keyName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for f.Next() {
		var v string
		var g saved
		if err := f.Scan(&v); err != nil || json.Unmarshal([]byte(v), &g) != nil {
			continue
		}
		g.Agent.hash, g.Agent.Topic = g.Hash, Topic(g.User)
		s.l[g.Device] = g.Agent
		s.applied[g.Device] = g.Created // de antes de arrancar: ya estaba aplicada
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	if folder != "" {
		s.dirty = s.write(s.l) != nil // si no se puede, se reintenta y se dice pendiente
	}
	return s, nil
}

// Usuario de MQTT de un equipo: agente- y su id entero en hex, sin guiones (antes las 12 últimas cifras, que podían chocar con
// ids escritos a mano).
func User(device string) string {
	return "agente-" + strings.ToLower(strings.ReplaceAll(device, "-", ""))
}

// Tema donde publica.
func Topic(user string) string { return "tonatiuh/agent/" + user + "/state" }

// De un equipo.
func (s *Service) From(device string) (Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[device]
	return a, ok
}

// Lista de todos, por usuario.
func (s *Service) List() []Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := slices.Collect(maps.Values(s.l))
	slices.SortFunc(l, func(a, b Agent) int { return strings.Compare(a.User, b.User) })
	return l
}

// Ordenes: quién es quién, para el recolector; un revocado ya no está. Desde: cuándo se vio el acuse de su credencial; sin acuse,
// pendiente (lo que llegue antes puede ser del revocado, que tiene el mismo usuario).
func (s *Service) Orders() []reading.OrderAgent {
	s.mu.Lock()
	s.pending()
	ap := maps.Clone(s.applied)
	s.mu.Unlock()
	r := []reading.OrderAgent{}
	for _, a := range s.List() {
		t, there := ap[a.Device]
		r = append(r, reading.OrderAgent{User: a.User, Device: a.Device, Since: t, Pending: !there})
	}
	return r
}

// Aplicado: cuándo se vio el acuse de la credencial vigente de un equipo; falso si todavía no.
func (s *Service) Applied(device string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending()
	t, there := s.applied[device]
	return t, there
}

func noBroker() error {
	return fault.NotAvailable("agent", "No se pudo poner la credencial en el broker de la casa: no se dio de alta").T("error.agent.broker")
}

func none() error { return fault.NotFound("Este equipo no tiene agente").T("error.agent.none") }

// Crear el agente de un equipo. La contraseña regresa una sola vez.
func (s *Service) Create(ctx context.Context, device, who, since string) (Agent, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[device]; ok {
		return Agent{}, "", fault.Conflict("already", "Este equipo ya tiene agente: rota su contraseña o revócalo").T("error.agent.already")
	}
	if len(s.l) >= Max {
		return Agent{}, "", fault.Conflict("limit", "Ya hay %d agentes: es el tope", Max).T("error.agent.limit", "n", Max)
	}
	c, h := newOne()
	u := User(device)
	a := Agent{Device: device, User: u, Created: s.now().UTC(), Topic: Topic(u), hash: h}
	err := s.change(ctx, device, &a, "agent: enroll", who, since)
	if err == nil {
		delete(s.applied, device) // pendiente hasta el acuse de esta credencial
		s.pending()
	}
	return a, c, err
}

// Rotar: otra contraseña; la anterior deja de servir.
func (s *Service) Rotate(ctx context.Context, device, who, since string) (Agent, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.l[device]
	if !ok {
		return Agent{}, "", none()
	}
	c, h := newOne()
	t := s.now().UTC()
	a.hash, a.Rotated = h, &t
	err := s.change(ctx, device, &a, "agent: rotate", who, since)
	if err == nil {
		delete(s.applied, device) // like an alta: pending until the host acknowledges the new credential (audit 0.3)
		s.pending()
	}
	return a, c, err
}

// Revocar el agente de un equipo.
func (s *Service) Revoke(ctx context.Context, device, who, since string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.l[device]; !ok {
		return none()
	}
	return s.change(ctx, device, nil, "agent: revoke", who, since)
}

// cambiar: primero el archivo del host (sin él, nada cambia), luego lo guardado con su renglón de bitácora; si eso falla, el archivo vuelve.
func (s *Service) change(ctx context.Context, device string, a *Agent, what, who, since string) error {
	if s.folder == "" {
		return noBroker()
	}
	newer := maps.Clone(s.l)
	user := User(device)
	if a == nil {
		delete(newer, device)
	} else {
		newer[device] = *a
	}
	if err := s.write(newer); err != nil {
		return noBroker()
	}
	err := s.b.Tx(context.WithoutCancel(ctx), func(tx db.Querier) error {
		if a == nil {
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+device); err != nil {
				return err
			}
		} else {
			j, err := json.Marshal(saved{*a, a.hash})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", keyName+device, string(j)); err != nil {
				return err
			}
		}
		return s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: what, Object: auditlog.Text(user), OK: true, Detail: "equipo " + device})
	})
	if err != nil {
		s.dirty = s.write(s.l) != nil
		return err
	}
	if v, ok := s.l[device]; ok && a == nil {
		t := s.now().UTC()
		v.Revoked = &t
		s.revoked[device] = v
	}
	s.l, s.dirty = newer, false
	return nil
}

// QuitarEn: la credencial de un equipo que se retira o se borra se va en la misma transacción del inventario.
// despues se llama ya guardado; sin agente, nil y nada que hacer.
func (s *Service) RemoveIn(ctx context.Context, tx db.Querier, device, who, since string) (after func(), err error) {
	s.mu.Lock()
	a, ok := s.l[device]
	s.mu.Unlock()
	if !ok {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", keyName+device); err != nil {
		return nil, err
	}
	if err := s.bit.Record(ctx, tx, auditlog.AuditEntry{Who: who, Since: since, What: "agent: revoke", Object: auditlog.Text(a.User), OK: true, Detail: "equipo " + device + ", al quitarlo del inventario"}); err != nil {
		return nil, err
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		newer := maps.Clone(s.l)
		delete(newer, device)
		s.dirty = s.write(newer) != nil // el recolector ya no lo toma; el broker, cuando se pueda escribir
		t := s.now().UTC()
		a.Revoked = &t
		s.l, s.revoked[device] = newer, a
	}, nil
}

// Pendiente: el host no ha acusado el último agentes.json (aplicado.json falta, no se entiende o es de otro).
func (s *Service) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending()
}

func (s *Service) pending() bool {
	if s.folder == "" {
		s.acknowledged()
		return false
	}
	if s.dirty {
		s.dirty = s.write(s.l) != nil
	}
	var x struct {
		Changed string `json:"changed"`
	}
	d, err := os.ReadFile(filepath.Join(s.folder, Applied))
	if s.dirty || err != nil || json.Unmarshal(d, &x) != nil || x.Changed != s.written {
		return true
	}
	clear(s.revoked)
	s.acknowledged()
	return false
}

// acusados: con el acuse a la vista, las credenciales vigentes que esperaban quedan aplicadas desde ahora.
func (s *Service) acknowledged() {
	for eq := range s.l {
		if _, there := s.applied[eq]; !there {
			s.applied[eq] = s.now().UTC()
		}
	}
}

// Revocado: uno que se revocó y el broker aún no acusa.
func (s *Service) Revoked(device string) (Agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending()
	a, ok := s.revoked[device]
	return a, ok
}

// escribir <carpeta>/agentes.json entero o nada (temporal y rename, que es lo que vigila el host).
func (s *Service) write(l map[string]Agent) error {
	type one struct {
		User string `json:"user"`
		Hash string `json:"hash"`
	}
	t := s.now().UTC()
	if e, err := time.Parse(time.RFC3339Nano, s.written); err == nil && !t.After(e) {
		t = e.Add(time.Microsecond) // cada archivo con su propio «cambiado»: es lo que acusa el host
	}
	x := struct {
		Changed string `json:"changed"`
		Agents  []one  `json:"agents"`
	}{Changed: t.Format(time.RFC3339Nano), Agents: []one{}}
	for _, a := range l {
		x.Agents = append(x.Agents, one{a.User, a.hash})
	}
	slices.SortFunc(x.Agents, func(a, b one) int { return strings.Compare(a.User, b.User) })
	d, err := json.Marshal(x)
	if err != nil {
		return err
	}
	var passwd, acl strings.Builder // el tema lo pone el núcleo: aunque tomaran la credencial, solo alcanza el suyo
	for _, a := range x.Agents {
		passwd.WriteString(a.User + ":" + a.Hash + "\n")
		acl.WriteString("user " + a.User + "\ntopic write tonatiuh/agente/" + a.User + "/estado\n")
	}
	// la ACL y el passwd antes que agentes.json: lo que vigila el host (y su acuse) siempre ve lo que mosquitto va a leer
	for _, x := range []struct {
		n    string
		d    []byte
		mode os.FileMode
	}{{n: ACL, d: []byte(acl.String()), mode: 0o640}, {n: Passwd, d: []byte(passwd.String()), mode: 0o640}, {n: File, d: d, mode: 0o640}} {
		if err := s.set(x.n, x.d, x.mode); err != nil {
			return err
		}
	}
	s.written = x.Changed
	return nil
}

// poner un archivo de la carpeta entero o nada (temporal y rename).
func (s *Service) set(name string, d []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(s.folder, ".agents-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), filepath.Join(s.folder, name)); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

// nueva contraseña (32 bytes al azar: 43 caracteres) y su hash.
func newOne() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	out := make([]byte, 12)
	_, _ = rand.Read(out)
	c := base64.RawURLEncoding.EncodeToString(b)
	return c, hash(c, out, iterations)
}

// hash PBKDF2-SHA512 en el formato $7$ de mosquitto 2.x: $7$<iteraciones>$<sal base64>$<hash base64>.
func hash(c string, out []byte, n int) string {
	h, _ := pbkdf2.Key(sha512.New, c, out, n, 64)
	return "$7$" + strconv.Itoa(n) + "$" + base64.StdEncoding.EncodeToString(out) + "$" + base64.StdEncoding.EncodeToString(h)
}

// Coincide: si esa contraseña es la de ese hash.
func Matches(c, h string) bool {
	p := strings.Split(h, "$")
	if len(p) != 5 || p[1] != "7" {
		return false
	}
	n, err := strconv.Atoi(p[2])
	out, e2 := base64.StdEncoding.DecodeString(p[3])
	if err != nil || e2 != nil || n < 1 || n > 1_000_000 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hash(c, out, n)), []byte(h)) == 1
}
