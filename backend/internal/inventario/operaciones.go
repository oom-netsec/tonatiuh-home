package inventario

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
)

const (
	maxEquipos  = 500
	MaxAprobar  = 100
	maxGrupos   = 100
	altoDeFila  = 120
	anchoDeNodo = 220
)

// Crear da de alta un equipo y lo pone en el diagrama principal.
func (v *Inventario) Crear(ctx context.Context, a Actor, n Nuevo) (*Equipo, error) {
	e := &Equipo{ID: ids.Nuevo(), Etapa: EnUso, Interfaces: []Interfaz{}, Flujos: []Flujo{}, Vigilancia: Vigilancia{Tipo: "ping"}}
	if n.Tipo == "consola" { // se apaga cuando no se juega
		e.Vigilancia = Vigilancia{Tipo: "ninguna", SeApagaAProposito: true}
	}
	_, err := v.cambiar(ctx, a, "alta", n.Nombre, func(c *cambio) error {
		if len(c.f.Equipos) >= maxEquipos {
			return fallo.Conflicto("demasiados", "Hay %d equipos: borra retirados antes de agregar", maxEquipos).T("error.equipo.demasiados", "n", maxEquipos)
		}
		if err := n.aplicar(e, c.pisos()); err != nil {
			return err
		}
		if err := c.ponerEquipo(e, "Alta de "+e.Nombre); err != nil {
			return err
		}
		return c.alDiagrama(e)
	})
	return v.Foto().Equipo(e.ID), err
}

func (c *cambio) alDiagrama(e *Equipo) error {
	if slices.Contains(Personales, e.Tipo) { // 1.20: van a «Dispositivos comunes» hasta que el dueño los ponga
		return nil
	}
	return c.colocar(e)
}

func (c *cambio) colocar(e *Equipo) error {
	d, hay := c.f.Diagramas[Principal]
	if !hay {
		d = Diagrama{ID: Principal, Titulo: "Red de la casa", Nodos: []Nodo{}, Grupos: []Grupo{}}
	}
	var x, y float64
	for _, n := range d.Nodos { // al final de la última fila
		if n.Y > y || (n.Y == y && n.X >= x) {
			x, y = n.X+anchoDeNodo, n.Y
		}
	}
	if x > 6*anchoDeNodo {
		x, y = 0, y+altoDeFila
	}
	d.Nodos = append(slices.Clone(d.Nodos), Nodo{Equipo: e.ID, X: x, Y: y})
	return c.ponerDiagrama(d, "Agregó "+e.Nombre+" al diagrama")
}

// Editar cambia un equipo; revision es la que se leyó.
func (v *Inventario) Editar(ctx context.Context, a Actor, id string, revision int, n *Nuevo) (*Equipo, error) {
	_, err := v.cambiar(ctx, a, "edición", v.nombreDe(id), func(c *cambio) error {
		e, err := c.equipo(id)
		if err != nil {
			return err
		}
		if e.Revision != revision {
			return fallo.Conflicto("revision", "Alguien lo cambió antes: revisa la versión actual").T("error.equipo.revision").Con(map[string]any{"revision": e.Revision})
		}
		if n == nil {
			return nil
		}
		antes := copia(e)
		if err := n.aplicar(e, c.pisos()); err != nil {
			return err
		}
		if e.Etapa == Aprobado {
			e.Etapa = EnUso
		}
		if !n.ConservarSecreto && otroDestino(antes, e) {
			for i := range e.Flujos {
				e.Flujos[i].Secreto = "falta"
			}
		}
		if reflect.DeepEqual(antes, e) {
			return nil
		}
		if err := c.ponerEquipo(e, resumenDe(antes, e)); err != nil {
			return err
		}
		if antes.Etapa == Aprobado && !slices.ContainsFunc(c.f.Diagramas[Principal].Nodos, func(n Nodo) bool { return n.Equipo == e.ID }) {
			return c.alDiagrama(e)
		}
		return nil
	})
	return v.Foto().Equipo(id), err
}

// otroDestino (1.16): cambió a dónde iría la contraseña de video: la IP, la MAC o el flujo.
func otroDestino(a, b *Equipo) bool {
	if len(a.Flujos) == 0 {
		return false
	}
	destino := func(e *Equipo) string {
		type interfaz struct{ MAC, IP *string }
		var x struct {
			I []interfaz
			F []Flujo
		}
		for _, i := range e.Interfaces {
			x.I = append(x.I, interfaz{i.MAC, i.IPEsperada})
		}
		for _, f := range e.Flujos {
			f.Secreto = ""
			x.F = append(x.F, f)
		}
		j, _ := json.Marshal(x) // también lo que apuntan los punteros
		return string(j)
	}
	return destino(a) != destino(b)
}

func resumenDe(a, b *Equipo) string {
	var q []string
	va, vb := reflect.ValueOf(*a), reflect.ValueOf(*b)
	for _, f := range reflect.VisibleFields(va.Type()) { // también los de la ficha
		if f.Name != "Revision" && !f.Anonymous && !reflect.DeepEqual(va.FieldByIndex(f.Index).Interface(), vb.FieldByIndex(f.Index).Interface()) {
			q = append(q, strings.SplitN(f.Tag.Get("json"), ",", 2)[0])
		}
	}
	return "Cambió " + strings.Join(q, ", ") + " de " + b.Nombre
}

func (v *Inventario) nombreDe(id string) string {
	if e := v.Foto().Equipo(id); e != nil {
		return e.Nombre
	}
	return id
}

// Mover cambia su lugar en el plano.
func (v *Inventario) Mover(ctx context.Context, a Actor, id string, l Lugar) (*Equipo, error) {
	return v.modificar(ctx, a, id, "lugar", func(c *cambio, e *Equipo) (string, error) {
		if err := l.validar(c.pisos()); err != nil {
			return "", err
		}
		e.Lugar = &l
		return "Movió " + e.Nombre, nil
	})
}

// QuitarLugar lo saca del plano.
func (v *Inventario) QuitarLugar(ctx context.Context, a Actor, id string) (*Equipo, error) {
	return v.modificar(ctx, a, id, "lugar", func(_ *cambio, e *Equipo) (string, error) {
		if e.Lugar == nil {
			return "", fallo.Conflicto("sin_lugar", "No está en el plano").T("error.equipo.sin_lugar")
		}
		e.Lugar = nil
		return "Quitó " + e.Nombre + " del plano", nil
	})
}

func (v *Inventario) modificar(ctx context.Context, a Actor, id, que string, f func(*cambio, *Equipo) (string, error)) (*Equipo, error) {
	_, err := v.cambiar(ctx, a, que, v.nombreDe(id), func(c *cambio) error {
		e, err := c.equipo(id)
		if err != nil {
			return err
		}
		resumen, err := f(c, e)
		if err != nil {
			return err
		}
		return c.ponerEquipo(e, resumen)
	})
	return v.Foto().Equipo(id), err
}

// Retirar lo saca de mapas y vigilancia sin perder su historial.
func (v *Inventario) Retirar(ctx context.Context, a Actor, id string) (*Equipo, error) {
	return v.modificar(ctx, a, id, "retiro", func(c *cambio, e *Equipo) (string, error) {
		if e.Etapa == Retirado {
			return "", fallo.Conflicto("ya_retirado", "Ya estaba retirado").T("error.equipo.ya_retirado")
		}
		if err := c.quitado(id); err != nil {
			return "", err
		}
		e.EtapaPrevia, e.Etapa = e.Etapa, Retirado
		return "Retiró " + e.Nombre, nil
	})
}

// Reactivar lo regresa a como estaba. Falla si su MAC ya es de otro.
func (v *Inventario) Reactivar(ctx context.Context, a Actor, id string) (*Equipo, error) {
	return v.modificar(ctx, a, id, "reactivación", func(_ *cambio, e *Equipo) (string, error) {
		if e.Etapa != Retirado {
			return "", fallo.Conflicto("no_retirado", "No está retirado").T("error.equipo.no_retirado")
		}
		e.Etapa, e.EtapaPrevia = e.EtapaPrevia, ""
		if e.Etapa == "" {
			e.Etapa = EnUso
		}
		return "Reactivó " + e.Nombre, nil
	})
}

// Borrar lo quita del todo; confirmo debe ser su nombre exacto.
func (v *Inventario) Borrar(ctx context.Context, a Actor, id, confirmo string) error {
	_, err := v.cambiar(ctx, a, "borrado", v.nombreDe(id), func(c *cambio) error {
		e, err := c.equipo(id)
		if err != nil {
			return err
		}
		if confirmo != e.Nombre {
			return fallo.Conflicto("confirmacion", "Para borrarlo escribe su nombre exacto").T("error.equipo.confirmacion")
		}
		return c.borrarEquipo(id, "Borró "+e.Nombre)
	})
	return err
}

func (c *cambio) quitarDeDiagramas(id, nombre string) error {
	for _, d := range c.f.Diagramas {
		n := slices.DeleteFunc(slices.Clone(d.Nodos), func(n Nodo) bool { return n.Equipo == id })
		if len(n) != len(d.Nodos) {
			d.Nodos = n
			if err := c.ponerDiagrama(d, "Quitó "+nombre+" del diagrama"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Visto es lo que se sabe de una MAC que anda en la red.
type Visto struct{ MAC, IP, Donde, Fabricante, Nombre string } // Nombre: el sugerido (0.1); vacío, el de siempre

// Aprobar marca como conocidas MAC que se han visto, sin darles nombre propio todavía.
func (v *Inventario) Aprobar(ctx context.Context, a Actor, macs []string, visto func(string) (Visto, bool)) error {
	if len(macs) == 0 || len(macs) > MaxAprobar {
		return fallo.Invalido("macs", "De 1 a %d equipos", MaxAprobar).T("error.equipo.aprobar", "n", MaxAprobar)
	}
	_, err := v.cambiar(ctx, a, "aprobación", strings.Join(macs, ", "), func(c *cambio) error {
		if len(c.f.Equipos)+len(macs) > maxEquipos {
			return fallo.Conflicto("demasiados", "Pasaría de %d equipos", maxEquipos).T("error.equipo.pasaria", "n", maxEquipos)
		}
		for _, m := range macs {
			if !lectura.MACValida(m) {
				return fallo.Invalido("macs", "MAC inválida: %s", m).T("error.equipo.mac_invalida_cual", "mac", m)
			}
			x, hay := visto(m)
			if !hay {
				return fallo.Conflicto("no_visto", "%s no se ha visto en la red", m).T("error.equipo.no_visto", "mac", m)
			}
			nombre := m
			if x.Nombre != "" {
				nombre = string([]rune(x.Nombre)[:min(60, len([]rune(x.Nombre)))])
			} else if x.Fabricante != "" {
				nombre = string([]rune(x.Fabricante)[:min(22, len([]rune(x.Fabricante)))]) + " " + m
			}
			e := &Equipo{ID: ids.Nuevo(), Nombre: nombre, Tipo: "otro", Icono: "otro", Etapa: Aprobado, Vigilancia: Vigilancia{Tipo: "ninguna"},
				Interfaces: []Interfaz{{ID: ids.Nuevo(), MAC: &m, ModoIP: "dhcp"}}}
			if err := c.ponerEquipo(e, "Aprobó "+m); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// PuedeReemplazar valida y devuelve el equipo viejo y, si la MAC nueva ya estaba aprobada, su equipo.
func (f *Foto) PuedeReemplazar(viejo, mac string) (*Equipo, *Equipo, error) {
	e := f.porID[viejo]
	if e == nil {
		return nil, nil, fallo.Invalido("viejo", "Ese equipo no existe").T("error.equipo.no_existe")
	}
	if e.Etapa != EnUso {
		return nil, nil, fallo.Conflicto("no_en_uso", "Solo se reemplaza un equipo en uso").T("error.equipo.no_en_uso")
	}
	if !lectura.MACValida(mac) {
		return nil, nil, fallo.Invalido("mac", "MAC inválida").T("error.equipo.mac_invalida")
	}
	n := f.porMAC[mac]
	if n == e {
		return nil, nil, fallo.Conflicto("mismo", "Esa MAC es la del mismo equipo").T("error.equipo.mismo")
	}
	if n != nil && n.Etapa != Aprobado {
		return nil, nil, fallo.Conflicto("mac_repetida", "La MAC %s ya es de «%s»", mac, n.Nombre).T("error.equipo.mac_repetida", "mac", mac, "de", n.Nombre)
	}
	return e, n, nil
}

// Reemplazar: el nuevo hereda nombre, lugar, papel, vigilancia, enlaces y su sitio en los diagramas; el viejo queda retirado.
func (v *Inventario) Reemplazar(ctx context.Context, a Actor, viejo, mac string, visto func(string) (Visto, bool)) (*Equipo, error) {
	nuevo := ids.Nuevo()
	_, err := v.cambiar(ctx, a, "reemplazo", v.nombreDe(viejo), func(c *cambio) error {
		e, aprobado, err := c.f.PuedeReemplazar(viejo, mac)
		if err != nil {
			return err
		}
		if _, hay := visto(mac); !hay {
			return fallo.Invalido("mac", "%s no se ha visto en la red", mac).T("error.equipo.no_visto", "mac", mac)
		}
		ifaz := Interfaz{ID: ids.Nuevo(), MAC: &mac, ModoIP: "dhcp"}
		if aprobado != nil {
			nuevo, ifaz = aprobado.ID, aprobado.Interfaces[0]
		}
		for _, i := range e.Interfaces { // la IP que debe tener se hereda: se avisa a mano en los pasos
			if i.IPEsperada != nil {
				ifaz.ModoIP, ifaz.IPEsperada = i.ModoIP, i.IPEsperada
				break
			}
		}
		n := copia(e)
		n.ID, n.Interfaces, n.ReemplazaA, n.Modelo = nuevo, []Interfaz{ifaz}, &e.ID, ""
		n.Ficha = Ficha{Etiquetas: e.Ficha.copia().Etiquetas} // lo demás es del aparato y se queda con el viejo
		for i := range n.Flujos {
			n.Flujos[i].Secreto = "falta" // la contraseña era del aparato anterior
		}
		r := copia(e)
		r.EtapaPrevia, r.Etapa = r.Etapa, Retirado
		r.Nombre = string([]rune(strings.TrimSuffix(r.Nombre, " (anterior)"))[:min(29, len([]rune(strings.TrimSuffix(r.Nombre, " (anterior)"))))]) + " (anterior)"
		if err := c.ponerEquipo(r, "Retiró "+e.Nombre+" por reemplazo"); err != nil {
			return err
		}
		if err := c.ponerEquipo(n, "Reemplazó "+e.Nombre); err != nil {
			return err
		}
		for _, x := range slices.Clone(c.f.Enlaces) {
			y := x
			if y.A.Equipo == viejo {
				y.A.Equipo = nuevo
			}
			if y.B.Equipo == viejo {
				y.B.Equipo = nuevo
			}
			if y != x && y.A.Equipo != y.B.Equipo {
				if err := c.ponerEnlace(y, "Pasó un enlace a "+n.Nombre); err != nil {
					return err
				}
			}
		}
		for _, d := range c.f.Diagramas {
			nodos := slices.DeleteFunc(slices.Clone(d.Nodos), func(x Nodo) bool { return x.Equipo == nuevo })
			cambio := len(nodos) != len(d.Nodos)
			for i := range nodos {
				if nodos[i].Equipo == viejo {
					nodos[i].Equipo, cambio = nuevo, true
				}
			}
			if cambio {
				d.Nodos = nodos
				if err := c.ponerDiagrama(d, "Puso el nuevo "+n.Nombre+" en su lugar"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return v.Foto().Equipo(nuevo), err
}

// PonerSecreto anota si la contraseña de sus flujos está guardada (la guarda el recolector, no el núcleo).
func (v *Inventario) PonerSecreto(ctx context.Context, a Actor, id string) error {
	_, err := v.modificar(ctx, a, id, "contraseña de cámara", func(_ *cambio, e *Equipo) (string, error) {
		for i := range e.Flujos {
			e.Flujos[i].Secreto = "puesto"
		}
		return "Puso la contraseña de " + e.Nombre, nil
	})
	return err
}

func (c *cambio) validarEnlace(x Enlace) error {
	if !slices.Contains([]string{"cable", "wifi", "logico"}, x.Tipo) {
		return fallo.Invalido("tipo", "Tipo de enlace desconocido").T("error.enlace.tipo")
	}
	if x.A.Equipo == x.B.Equipo {
		return fallo.Invalido("enlace", "Un enlace une dos equipos distintos").T("error.enlace.distintos")
	}
	for _, p := range []Extremo{x.A, x.B} {
		if e := c.f.porID[p.Equipo]; e == nil || e.Etapa == Retirado {
			return fallo.Invalido("enlace", "Un extremo no existe o está retirado").T("error.enlace.extremo")
		}
		if p.Puerto != nil {
			if t, err := texto("puerto", *p.Puerto, 32, true); err != nil || t != *p.Puerto {
				return fallo.Invalido("puerto", "Puerto inválido").T("error.enlace.puerto")
			}
		}
	}
	for _, o := range c.f.Enlaces {
		if o.ID != x.ID && (mismo(o.A, x.A) && mismo(o.B, x.B) || mismo(o.A, x.B) && mismo(o.B, x.A)) {
			return fallo.Conflicto("enlace_repetido", "Ese enlace ya existe").T("error.enlace.repetido")
		}
	}
	return nil
}

func mismo(a, b Extremo) bool { return a.Equipo == b.Equipo && igualPtr(a.Puerto, b.Puerto) }

// CrearEnlace agrega un enlace a mano.
func (v *Inventario) CrearEnlace(ctx context.Context, a Actor, x Enlace) (Enlace, error) {
	x.ID, x.Origen = ids.Nuevo(), "manual"
	_, err := v.cambiar(ctx, a, "enlace", x.ID, func(c *cambio) error {
		if err := c.validarEnlace(x); err != nil {
			return err
		}
		return c.ponerEnlace(x, "Enlazó "+c.f.porID[x.A.Equipo].Nombre+" con "+c.f.porID[x.B.Equipo].Nombre)
	})
	return x, err
}

// EditarEnlace cambia uno hecho a mano.
func (v *Inventario) EditarEnlace(ctx context.Context, a Actor, id string, x Enlace) (Enlace, error) {
	x.ID, x.Origen = id, "manual"
	_, err := v.cambiar(ctx, a, "enlace", id, func(c *cambio) error {
		i := slices.IndexFunc(c.f.Enlaces, func(o Enlace) bool { return o.ID == id })
		if i < 0 {
			return fallo.NoExiste("Ese enlace no existe").T("error.enlace.no_existe")
		}
		if err := c.validarEnlace(x); err != nil {
			return err
		}
		if reflect.DeepEqual(c.f.Enlaces[i], x) {
			return nil
		}
		return c.ponerEnlace(x, "Cambió un enlace de "+c.f.porID[x.A.Equipo].Nombre)
	})
	return x, err
}

// BorrarEnlace quita uno hecho a mano.
func (v *Inventario) BorrarEnlace(ctx context.Context, a Actor, id string) error {
	_, err := v.cambiar(ctx, a, "enlace", id, func(c *cambio) error { return c.borrarEnlace(id, "Quitó un enlace") })
	return err
}

var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// GuardarDiagrama reemplaza nodos y grupos. Si alguien guardó antes, 409 con la versión actual: gana quien guardó primero.
func (v *Inventario) GuardarDiagrama(ctx context.Context, a Actor, id string, revision int, nodos []Nodo, grupos []Grupo) (Diagrama, error) {
	_, err := v.cambiar(ctx, a, "diagrama", id, func(c *cambio) error {
		d, hay := c.f.Diagramas[id]
		if !hay {
			return fallo.NoExiste("Ese diagrama no existe").T("error.diagrama.no_existe")
		}
		if d.Revision != revision {
			return fallo.Conflicto("revision", "Alguien lo guardó antes: revisa la diferencia").T("error.diagrama.revision").Con(map[string]any{"actual": d})
		}
		deGrupo := map[string]bool{}
		if len(grupos) > maxGrupos {
			return fallo.Invalido("grupos", "Hasta %d grupos", maxGrupos).T("error.diagrama.grupos", "n", maxGrupos)
		}
		for _, g := range grupos {
			if _, err := texto("titulo", g.Titulo, 60, false); err != nil {
				return err
			}
			if !color.MatchString(g.Color) || !ids.Valido(g.ID) || deGrupo[g.ID] || !finito(g.X, g.Y, g.Ancho, g.Alto) || g.Ancho < 0 || g.Alto < 0 {
				return fallo.Invalido("grupos", "Grupo inválido o repetido").T("error.diagrama.grupo")
			}
			deGrupo[g.ID] = true
		}
		ya := map[string]bool{}
		for _, n := range nodos {
			e := c.f.porID[n.Equipo]
			if e == nil || e.Etapa == Retirado || ya[n.Equipo] || !finito(n.X, n.Y) || (n.Grupo != nil && !deGrupo[*n.Grupo]) {
				return fallo.Invalido("nodos", "Nodo inválido, repetido o de un equipo retirado").T("error.diagrama.nodo")
			}
			ya[n.Equipo] = true
		}
		for _, n := range d.Nodos { // los retirados no se ven, pero guardan su sitio por si se reactivan
			if e := c.f.porID[n.Equipo]; e != nil && e.Etapa == Retirado {
				if n.Grupo != nil && !deGrupo[*n.Grupo] {
					n.Grupo = nil
				}
				nodos = append(nodos, n)
			}
		}
		if reflect.DeepEqual(d.Nodos, nodos) && reflect.DeepEqual(d.Grupos, grupos) {
			return nil
		}
		d.Nodos, d.Grupos = nodos, grupos
		return c.ponerDiagrama(d, "Acomodó el diagrama")
	})
	return v.Foto().Diagramas[id], err
}

func finito(v ...float64) bool {
	for _, x := range v {
		if !(x > -1e6 && x < 1e6) {
			return false
		}
	}
	return true
}

// Visibles son los nodos de equipos no retirados.
func (f *Foto) Visibles(d Diagrama) []Nodo {
	r := []Nodo{}
	for _, n := range d.Nodos {
		if e := f.porID[n.Equipo]; e != nil && e.Etapa != Retirado {
			r = append(r, n)
		}
	}
	return r
}

// Alta de un equipo: su primera revisión. Cero si no tiene.
func (v *Inventario) Alta(ctx context.Context, id string) (time.Time, error) {
	var n sql.NullInt64
	err := v.b.Lee().QueryRowContext(ctx, "SELECT MIN(cuando) FROM revisiones WHERE objeto = 'equipo' AND objeto_id = ?", id).Scan(&n)
	if !n.Valid {
		return time.Time{}, err
	}
	return time.Unix(n.Int64, 0).UTC(), err
}
