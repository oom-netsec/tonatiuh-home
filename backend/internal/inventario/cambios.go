package inventario

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
)

// Actor es quién pide el cambio y desde qué IP.
type Actor struct{ Quien, Desde string }

// Inventario guarda equipos en operacion.db y mantiene una Foto en memoria.
type Inventario struct {
	b      *base.Base
	bit    *bitacora.Bitacora
	ahora  func() time.Time
	mu     sync.Mutex // un cambio a la vez
	foto   atomic.Pointer[Foto]
	avisar func(objeto, id string, revision int)

	// AlQuitar: lo que se va con un equipo que se retira o se borra, dentro de la misma transacción (su agente).
	// despues corre ya guardado. Se pone antes del primer cambio.
	AlQuitar func(ctx context.Context, tx base.Consultor, equipo string, a Actor) (despues func(), err error)
}

// Abrir lee el inventario. avisar se llama después de cada cambio guardado.
func Abrir(ctx context.Context, b *base.Base, bit *bitacora.Bitacora, ahora func() time.Time, avisar func(objeto, id string, revision int)) (*Inventario, error) {
	v := &Inventario{b: b, bit: bit, ahora: ahora, avisar: avisar}
	return v, v.recargar(ctx)
}

// Foto del inventario ahora.
func (v *Inventario) Foto() *Foto { return v.foto.Load() }

func (v *Inventario) recargar(ctx context.Context) error {
	f, err := leerFoto(ctx, v.b.Lee())
	if err == nil {
		v.foto.Store(f)
	}
	return err
}

// Revision es un cambio guardado de un objeto.
type Revision struct {
	N                                           int64
	ID, Grupo, Quien, Objeto, ObjetoID, Resumen string
	Cuando                                      time.Time
	Antes, Despues                              *string // JSON
	Deshecha                                    bool
}

type cambio struct {
	ctx     context.Context
	tx      base.Consultor
	f       *Foto
	v       *Inventario
	actor   Actor
	grupo   string
	revs    []Revision
	despues []func()
	otro    bool              // cambió algo que no lleva revisión (la red, los pisos): la foto se vuelve a leer
	asiento *bitacora.Asiento // 0.2: lo que va a la bitácora cuando no hay revisión (los pisos)
}

func (v *Inventario) cambiar(ctx context.Context, a Actor, que, objeto string, f func(*cambio) error) ([]Revision, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := &cambio{v: v, actor: a, grupo: ids.Nuevo()}
	var nueva *Foto // se lee dentro de la transacción: después de guardar ya nada puede fallar
	err := v.b.Tx(ctx, func(tx base.Consultor) error {
		foto, err := leerFoto(ctx, tx)
		if err != nil {
			return err
		}
		c.ctx, c.tx, c.f = ctx, tx, foto
		if err := f(c); err != nil {
			return err
		}
		if len(c.revs) == 0 && !c.otro { // nada cambió: ni revisión ni bitácora
			return nil
		}
		if nueva, err = leerFoto(ctx, tx); err != nil {
			return err
		}
		if len(c.revs) == 0 {
			if c.asiento != nil {
				x := *c.asiento
				x.Quien, x.Desde = a.Quien, a.Desde
				return v.bit.Anotar(ctx, tx, x)
			}
			return nil
		}
		r := c.revs[0]
		return v.bit.Anotar(ctx, tx, bitacora.Asiento{Quien: a.Quien, Desde: a.Desde, Que: "inventario: " + que, Objeto: bitacora.Texto(objeto),
			Antes: r.Antes, Despues: r.Despues, OK: true, Detalle: r.Resumen + " (revisión " + r.ID + ")"})
	})
	if err != nil {
		return nil, err
	}
	if nueva != nil {
		v.foto.Store(nueva)
	}
	for _, f := range c.despues {
		f()
	}
	for _, r := range c.revs {
		rev := 0
		switch r.Objeto {
		case "equipo":
			if e := v.Foto().Equipo(r.ObjetoID); e != nil {
				rev = e.Revision
			}
		case "diagrama":
			rev = v.Foto().Diagramas[r.ObjetoID].Revision
		}
		v.avisar(r.Objeto, r.ObjetoID, rev)
	}
	return c.revs, nil
}

func (c *cambio) exec(q string, a ...any) error {
	_, err := c.tx.ExecContext(c.ctx, q, a...)
	return err
}

func (c *cambio) anotar(objeto, id, resumen string, antes, despues any) error {
	r := Revision{ID: ids.Nuevo(), Grupo: c.grupo, Quien: c.actor.Quien, Objeto: objeto, ObjetoID: id, Resumen: resumen, Cuando: c.v.ahora()}
	var err error
	if r.Antes, err = enJSON(antes); err != nil {
		return err
	}
	if r.Despues, err = enJSON(despues); err != nil {
		return err
	}
	c.revs = append(c.revs, r)
	return c.exec("INSERT INTO revisiones (id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues) VALUES (?,?,?,?,?,?,?,?,?)",
		r.ID, r.Grupo, r.Cuando.Unix(), r.Quien, objeto, id, resumen, r.Antes, r.Despues)
}

func enJSON(x any) (*string, error) {
	switch t := x.(type) {
	case nil:
		return nil, nil
	case *Equipo:
		if t == nil {
			return nil, nil
		}
	}
	j, err := json.Marshal(x)
	s := string(j)
	return &s, err
}

func (c *cambio) equipo(id string) (*Equipo, error) {
	e := c.f.porID[id]
	if e == nil {
		return nil, fallo.NoExiste("Ese equipo no existe").T("error.equipo.no_existe")
	}
	return copia(e), nil
}

func copia(e *Equipo) *Equipo {
	n := *e
	n.Interfaces = slices.Clone(e.Interfaces)
	n.Flujos = slices.Clone(e.Flujos)
	n.Ficha = e.Ficha.copia()
	return &n
}

func (c *cambio) pisos() map[string]bool {
	r := map[string]bool{}
	for _, p := range c.f.Pisos {
		r[p.ID] = true
	}
	return r
}

// ponerEquipo guarda e (nuevo o existente) y anota su revisión.
func (c *cambio) ponerEquipo(e *Equipo, resumen string) error {
	antes := c.f.porID[e.ID]
	e.Revision = 1
	if antes != nil {
		e.Revision = antes.Revision + 1
	} else if err := c.tx.QueryRowContext(c.ctx, "SELECT COUNT(*) + 1 + COALESCE((SELECT n FROM revisiones_podadas WHERE objeto = 'equipo' AND objeto_id = ?1), 0) FROM revisiones WHERE objeto = 'equipo' AND objeto_id = ?1", e.ID).Scan(&e.Revision); err != nil {
		return err // uno que se borró y vuelve sigue contando: una edición vieja no puede pasar por nueva
	}
	if e.Etapa != Retirado {
		for _, m := range e.MACs() {
			var otro string
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.nombre FROM interfaces i JOIN equipos e ON e.id = i.equipo WHERE i.mac = ? AND e.etapa <> 'retirado' AND e.id <> ?", m, e.ID).Scan(&otro)
			if err == nil {
				return fallo.Conflicto("mac_repetida", "La MAC %s ya es de «%s»", m, otro).T("error.equipo.mac_repetida", "mac", m, "de", otro)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		for _, i := range e.Interfaces {
			if i.IPEsperada == nil {
				continue
			}
			var otro string
			err := c.tx.QueryRowContext(c.ctx, "SELECT e.nombre FROM interfaces i JOIN equipos e ON e.id = i.equipo WHERE i.ip_esperada = ? AND e.etapa <> 'retirado' AND e.id <> ?", *i.IPEsperada, e.ID).Scan(&otro)
			if err == nil {
				return fallo.Conflicto("ip_repetida", "La IP %s ya es de «%s»", *i.IPEsperada, otro).T("error.equipo.ip_repetida", "ip", *i.IPEsperada, "de", otro)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if e.RolRed.AP != nil {
			for _, o := range c.f.Vigentes() {
				if o.ID != e.ID && o.RolRed.AP != nil && strings.EqualFold(*o.RolRed.AP, *e.RolRed.AP) {
					return fallo.Conflicto("ap_repetido", "«%s» ya es el AP %s", o.Nombre, *o.RolRed.AP).T("error.equipo.ap_repetido", "de", o.Nombre, "ap", *o.RolRed.AP)
				}
			}
		}
	}
	if e.Flujos == nil {
		e.Flujos = []Flujo{}
	}
	var lugar *string
	if e.Lugar != nil {
		var err error
		if lugar, err = enJSON(e.Lugar); err != nil {
			return err
		}
	}
	vig, err1 := enJSON(e.Vigilancia)
	rol, err2 := enJSON(e.RolRed)
	flu, err3 := enJSON(e.Flujos)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	if err := c.exec(`INSERT INTO equipos (id, nombre, tipo, icono, modelo, dueno, notas, etapa, etapa_previa, lugar, vigilancia, rol_red, flujos, reemplaza_a, revision)
		VALUES (?,?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET nombre = excluded.nombre, tipo = excluded.tipo, icono = excluded.icono,
		modelo = excluded.modelo, dueno = excluded.dueno, notas = excluded.notas, etapa = excluded.etapa, etapa_previa = excluded.etapa_previa, lugar = excluded.lugar,
		vigilancia = excluded.vigilancia, rol_red = excluded.rol_red, flujos = excluded.flujos, reemplaza_a = excluded.reemplaza_a, revision = excluded.revision`,
		e.ID, e.Nombre, e.Tipo, e.Icono, e.Modelo, e.Dueno, e.Notas, e.Etapa, e.EtapaPrevia, lugar, vig, rol, flu, e.ReemplazaA, e.Revision); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM interfaces WHERE equipo = ?", e.ID); err != nil {
		return err
	}
	for n, i := range e.Interfaces {
		if err := c.exec("INSERT INTO interfaces VALUES (?,?,?,?,?,?)", i.ID, e.ID, i.MAC, i.ModoIP, i.IPEsperada, n); err != nil {
			return err
		}
	}
	if err := c.guardarFicha(e.ID, e.Ficha); err != nil {
		return err
	}
	if antes == nil {
		c.f.Equipos = append(c.f.Equipos, e)
	} else {
		c.f.Equipos[slices.Index(c.f.Equipos, antes)] = e
	}
	c.f.indexar()
	return c.anotar("equipo", e.ID, resumen, antes, e)
}

// borrarEquipo con sus enlaces y sus sitios en los diagramas, cada uno con su revisión: deshacer lo regresa todo.
func (c *cambio) borrarEquipo(id, resumen string) error {
	if err := c.quitado(id); err != nil {
		return err
	}
	antes := c.f.porID[id]
	if antes == nil {
		return fallo.Conflicto("ya_no_existe", "Ese equipo ya no existe").T("error.equipo.ya_no_existe")
	}
	for _, x := range slices.Clone(c.f.Enlaces) {
		if x.A.Equipo == id || x.B.Equipo == id {
			if err := c.borrarEnlace(x.ID, "Quitó un enlace de "+antes.Nombre); err != nil {
				return err
			}
		}
	}
	if err := c.quitarDeDiagramas(id, antes.Nombre); err != nil {
		return err
	}
	if err := c.exec("DELETE FROM equipos WHERE id = ?", id); err != nil {
		return err
	}
	if err := c.guardarFicha(id, Ficha{}); err != nil {
		return err
	}
	c.f.Equipos = slices.DeleteFunc(c.f.Equipos, func(e *Equipo) bool { return e.ID == id })
	c.f.indexar()
	return c.anotar("equipo", id, resumen, antes, nil)
}

func (c *cambio) ponerEnlace(x Enlace, resumen string) error {
	var antes any
	if i := slices.IndexFunc(c.f.Enlaces, func(o Enlace) bool { return o.ID == x.ID }); i >= 0 {
		antes = c.f.Enlaces[i]
		c.f.Enlaces[i] = x
	} else {
		c.f.Enlaces = append(c.f.Enlaces, x)
	}
	if err := c.exec(`INSERT INTO enlaces VALUES (?,?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET a = excluded.a, a_puerto = excluded.a_puerto, b = excluded.b,
		b_puerto = excluded.b_puerto, tipo = excluded.tipo`, x.ID, x.A.Equipo, x.A.Puerto, x.B.Equipo, x.B.Puerto, x.Tipo, x.Origen); err != nil {
		return err
	}
	return c.anotar("enlace", x.ID, resumen, antes, x)
}

func (c *cambio) borrarEnlace(id, resumen string) error {
	i := slices.IndexFunc(c.f.Enlaces, func(o Enlace) bool { return o.ID == id })
	if i < 0 {
		return fallo.NoExiste("Ese enlace no existe").T("error.enlace.no_existe")
	}
	antes := c.f.Enlaces[i]
	c.f.Enlaces = slices.Delete(c.f.Enlaces, i, i+1)
	if err := c.exec("DELETE FROM enlaces WHERE id = ?", id); err != nil {
		return err
	}
	return c.anotar("enlace", id, resumen, antes, nil)
}

func (c *cambio) ponerDiagrama(d Diagrama, resumen string) error {
	var antes any
	d.Revision = 1
	if a, hay := c.f.Diagramas[d.ID]; hay {
		antes, d.Revision = a, a.Revision+1
	}
	nodos, err1 := enJSON(d.Nodos)
	grupos, err2 := enJSON(d.Grupos)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	if err := c.exec("INSERT OR REPLACE INTO diagramas VALUES (?,?,?,?,?)", d.ID, d.Titulo, d.Revision, nodos, grupos); err != nil {
		return err
	}
	c.f.Diagramas[d.ID] = d
	return c.anotar("diagrama", d.ID, resumen, antes, d)
}

// Revisiones de un objeto, de la más nueva a la más vieja, anteriores a antesDe (0 = desde el final).
func (v *Inventario) Revisiones(ctx context.Context, objeto, id string, antesDe int64, limite int) ([]Revision, error) {
	if antesDe <= 0 {
		antesDe = 1 << 62
	}
	return v.revisiones(ctx, v.b.Lee(), "objeto = ? AND objeto_id = ? AND n < ? ORDER BY n DESC LIMIT ?", objeto, id, antesDe, limite)
}

// RevisionesEntre dos momentos, de todo el inventario, en orden.
func (v *Inventario) RevisionesEntre(ctx context.Context, desde, hasta time.Time) ([]Revision, error) {
	return v.revisiones(ctx, v.b.Lee(), "cuando BETWEEN ? AND ? ORDER BY n", desde.Unix(), hasta.Unix())
}

func (v *Inventario) revisiones(ctx context.Context, c base.Consultor, donde string, a ...any) ([]Revision, error) {
	r := []Revision{}
	return r, recorrer(ctx, c, func(f *sql.Rows) error {
		var x Revision
		var t int64
		err := f.Scan(&x.N, &x.ID, &x.Grupo, &t, &x.Quien, &x.Objeto, &x.ObjetoID, &x.Resumen, &x.Antes, &x.Despues, &x.Deshecha)
		x.Cuando = time.Unix(t, 0).UTC()
		r = append(r, x)
		return err
	}, "SELECT n, id, grupo, cuando, quien, objeto, objeto_id, resumen, antes, despues, deshecha FROM revisiones WHERE "+donde, a...)
}

// Deshacer regresa un cambio entero (todo su grupo) si nada de lo que tocó volvió a cambiar. Deshacer un «deshizo» es rehacer.
func (v *Inventario) Deshacer(ctx context.Context, a Actor, id string) (Revision, error) {
	var pedida Revision
	revs, err := v.cambiar(ctx, a, "deshacer", id, func(c *cambio) error {
		l, err := v.revisiones(ctx, c.tx, "grupo = (SELECT grupo FROM revisiones WHERE id = ?) ORDER BY n DESC", id)
		if err != nil {
			return err
		}
		if len(l) == 0 {
			return fallo.NoExiste("Esa revisión no existe").T("error.historial.no_existe")
		}
		ultima := map[string]bool{}
		for _, r := range l {
			if r.ID == id {
				pedida = r
			}
			if r.Deshecha {
				return fallo.Conflicto("ya_deshecha", "Ese cambio ya se deshizo").T("error.historial.ya_deshecha")
			}
			k := r.Objeto + r.ObjetoID
			if !ultima[k] { // solo la última del grupo se compara con lo de ahora
				ultima[k] = true
				ahora, err := c.actual(r.Objeto, r.ObjetoID)
				if err != nil {
					return err
				}
				igual, err := mismoEstado(ahora, r.Despues)
				if err != nil {
					return err
				}
				if !igual {
					return fallo.Conflicto("cambio_despues", "Eso volvió a cambiar después; deshaz primero lo más nuevo").T("error.historial.cambio_despues")
				}
			}
		}
		for _, r := range l {
			if err := c.regresar(r); err != nil {
				return err
			}
		}
		if err := c.exec("UPDATE revisiones SET deshace = ? WHERE grupo = ?", pedida.Grupo, c.grupo); err != nil {
			return err
		}
		if err := c.exec("UPDATE revisiones SET deshecha = 0 WHERE grupo = (SELECT deshace FROM revisiones WHERE id = ?)", id); err != nil {
			return err // deshacer un «deshizo» revive el cambio original
		}
		return c.exec("UPDATE revisiones SET deshecha = 1 WHERE grupo = ?", pedida.Grupo)
	})
	if err != nil {
		return Revision{}, err
	}
	for _, r := range revs {
		if r.Objeto == pedida.Objeto && r.ObjetoID == pedida.ObjetoID {
			return r, nil
		}
	}
	return pedida, nil
}

func (c *cambio) actual(objeto, id string) (*string, error) {
	switch objeto {
	case "equipo":
		return enJSON(c.f.porID[id])
	case "enlace":
		for _, x := range c.f.Enlaces {
			if x.ID == id {
				return enJSON(x)
			}
		}
		return nil, nil
	}
	if d, hay := c.f.Diagramas[id]; hay {
		return enJSON(d)
	}
	return nil, nil
}

// mismoEstado compara sin contar el número de revisión.
func mismoEstado(a, b *string) (bool, error) {
	if a == nil || b == nil {
		return a == b, nil
	}
	var x, y map[string]any
	if err := errors.Join(json.Unmarshal([]byte(*a), &x), json.Unmarshal([]byte(*b), &y)); err != nil {
		return false, err
	}
	delete(x, "revision")
	delete(y, "revision")
	return reflect.DeepEqual(x, y), nil
}

func (c *cambio) regresar(r Revision) error {
	resumen := "Deshizo: " + r.Resumen
	switch r.Objeto {
	case "equipo":
		if r.Antes == nil {
			return c.borrarEquipo(r.ObjetoID, resumen)
		}
		e := &Equipo{}
		if err := json.Unmarshal([]byte(*r.Antes), e); err != nil {
			return err
		}
		if e.Etapa == Retirado { // deshacer una reactivación: lo que se va con un retirado, también
			if err := c.quitado(e.ID); err != nil {
				return err
			}
		}
		return c.ponerEquipo(e, resumen)
	case "enlace":
		if r.Antes == nil {
			return c.borrarEnlace(r.ObjetoID, resumen)
		}
		var x Enlace
		if err := json.Unmarshal([]byte(*r.Antes), &x); err != nil {
			return err
		}
		if c.f.porID[x.A.Equipo] == nil || c.f.porID[x.B.Equipo] == nil {
			return fallo.Conflicto("extremo", "Uno de sus equipos ya no existe: recupéralo primero").T("error.enlace.extremo_no_existe")
		}
		return c.ponerEnlace(x, resumen)
	default:
		if r.Antes == nil { // se creó con el primer equipo: queda vacío
			return c.ponerDiagrama(Diagrama{ID: r.ObjetoID, Titulo: c.f.Diagramas[r.ObjetoID].Titulo, Nodos: []Nodo{}, Grupos: []Grupo{}}, resumen)
		}
		var d Diagrama
		if err := json.Unmarshal([]byte(*r.Antes), &d); err != nil {
			return err
		}
		return c.ponerDiagrama(d, resumen)
	}
}

// quitado: avisa a AlQuitar que este equipo se va.
func (c *cambio) quitado(id string) error {
	if c.v.AlQuitar == nil {
		return nil
	}
	f, err := c.v.AlQuitar(c.ctx, c.tx, id, c.actor)
	if f != nil {
		c.despues = append(c.despues, f)
	}
	return err
}

// guardarRevisiones of each object, however old.
const guardarRevisiones = 20

// podables: revisions older than ?1, beyond the last guardarRevisiones of their object, in groups that go whole (undoing half a
// group would leave a mess).
const podables = `WITH viejas AS (
  SELECT n, grupo, objeto, objeto_id FROM revisiones r WHERE cuando < ?1
    AND n NOT IN (SELECT n FROM revisiones x WHERE x.objeto = r.objeto AND x.objeto_id = r.objeto_id ORDER BY n DESC LIMIT ?2)),
borrar AS (SELECT * FROM viejas WHERE grupo IN (
  SELECT grupo FROM viejas GROUP BY grupo HAVING COUNT(*) = (SELECT COUNT(*) FROM revisiones y WHERE y.grupo = viejas.grupo)))`

// PodarRevisiones older than antes (audit 0.3: they were never pruned). Says how many went.
func (v *Inventario) PodarRevisiones(ctx context.Context, antes time.Time) (n int64, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return n, v.b.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, podables+` INSERT INTO revisiones_podadas (objeto, objeto_id, n) SELECT objeto, objeto_id, COUNT(*) FROM borrar WHERE true
  GROUP BY objeto, objeto_id ON CONFLICT (objeto, objeto_id) DO UPDATE SET n = n + excluded.n`, antes.Unix(), guardarRevisiones); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, podables+` DELETE FROM revisiones WHERE n IN (SELECT n FROM borrar)`, antes.Unix(), guardarRevisiones)
		if err == nil {
			n, err = r.RowsAffected()
		}
		return err
	})
}
