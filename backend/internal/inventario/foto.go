package inventario

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/lectura"
)

// Foto es el inventario en un instante. No se modifica: quien la tenga la lee sin candados.
type Foto struct {
	Equipos   []*Equipo // por nombre
	Enlaces   []Enlace
	Diagramas map[string]Diagrama
	Pisos     []Piso
	Red       Red
	porID     map[string]*Equipo
	porMAC    map[string]*Equipo // solo no retirados
	porAP     map[string]*Equipo
}

// Equipo por id; nulo si no existe.
func (f *Foto) Equipo(id string) *Equipo { return f.porID[id] }

// DeMAC devuelve el equipo vigente con esa MAC; nulo si no hay.
func (f *Foto) DeMAC(mac string) *Equipo { return f.porMAC[mac] }

// Esperada es la IP que debe tener esa MAC; vacía si no se sabe.
func (f *Foto) Esperada(mac string) string {
	if e := f.porMAC[mac]; e != nil {
		for _, i := range e.Interfaces {
			if i.MAC != nil && *i.MAC == mac && i.IPEsperada != nil {
				return *i.IPEsperada
			}
		}
	}
	return ""
}

// DeCasa: una IP que puede ser la de un aparato. Fuera de la red de la casa solo vale la que alguien puso en una ficha.
func (f *Foto) DeCasa(ip string) bool {
	if !lectura.IPDeAparato(ip) {
		return false
	}
	red, err := netip.ParsePrefix(f.Red.Prefijo)
	if err != nil || red.Contains(netip.MustParseAddr(ip)) {
		return true
	}
	for _, e := range f.Equipos {
		for _, i := range e.Interfaces {
			if i.IPEsperada != nil && *i.IPEsperada == ip {
				return true
			}
		}
	}
	return false
}

// DeAP devuelve el equipo que es ese AP.
func (f *Foto) DeAP(nombre string) *Equipo { return f.porAP[strings.ToLower(nombre)] }

// DeTipo devuelve el primer equipo vigente de un tipo.
func (f *Foto) DeTipo(tipo string) *Equipo {
	for _, e := range f.Equipos {
		if e.Tipo == tipo && e.Etapa != Retirado {
			return e
		}
	}
	return nil
}

// Nombre de una MAC; vacío si no está en el inventario o solo está aprobada.
func (f *Foto) Nombre(mac string) string {
	if e := f.porMAC[mac]; e != nil && e.Etapa != Aprobado {
		return e.Nombre
	}
	return ""
}

// Vigentes son los no retirados.
func (f *Foto) Vigentes() (r []*Equipo) {
	for _, e := range f.Equipos {
		if e.Etapa != Retirado {
			r = append(r, e)
		}
	}
	return r
}

// Presencia son los equipos que se siguen.
func (f *Foto) Presencia() (r []*Equipo) {
	for _, e := range f.Vigentes() {
		if e.RolRed.Presencia && len(e.MACs()) > 0 {
			r = append(r, e)
		}
	}
	return r
}

// Fijos: MAC → equipo con lugar conocido que no se mueve (calibra distancias, delata cortes de luz).
func (f *Foto) Fijos() map[string]*Equipo {
	r := map[string]*Equipo{}
	for _, e := range f.Vigentes() {
		if e.Lugar != nil && e.RolRed.PuntoFijo {
			for _, m := range e.MACs() {
				r[m] = e
			}
		}
	}
	return r
}

// PisoDeAP dice en qué piso está un AP.
func (f *Foto) PisoDeAP(ap string) *string {
	if e := f.DeAP(ap); e != nil && e.Lugar != nil {
		return &e.Lugar.Piso
	}
	return nil
}

func (f *Foto) indexar() {
	slices.SortFunc(f.Equipos, func(a, b *Equipo) int {
		return strings.Compare(strings.ToLower(a.Nombre)+a.ID, strings.ToLower(b.Nombre)+b.ID)
	})
	f.porID, f.porMAC, f.porAP = map[string]*Equipo{}, map[string]*Equipo{}, map[string]*Equipo{}
	for _, e := range f.Equipos {
		f.porID[e.ID] = e
		if e.Etapa == Retirado {
			continue
		}
		for _, m := range e.MACs() {
			f.porMAC[m] = e
		}
		if e.RolRed.AP != nil {
			f.porAP[strings.ToLower(*e.RolRed.AP)] = e
		}
	}
}

func recorrer(ctx context.Context, c base.Consultor, f func(*sql.Rows) error, q string, a ...any) error {
	filas, err := c.QueryContext(ctx, q, a...)
	if err != nil {
		return err
	}
	defer filas.Close()
	for filas.Next() {
		if err := f(filas); err != nil {
			return err
		}
	}
	return filas.Err()
}

func leerFoto(ctx context.Context, c base.Consultor) (*Foto, error) {
	f := &Foto{Diagramas: map[string]Diagrama{}, Equipos: []*Equipo{}, Enlaces: []Enlace{}, Pisos: []Piso{}}
	porID := map[string]*Equipo{}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		e, err := escanearEquipo(r)
		f.Equipos = append(f.Equipos, e)
		porID[e.ID] = e
		return err
	}, "SELECT "+columnasEquipo+" FROM equipos"); err != nil {
		return nil, err
	}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		var k, j string
		if err := r.Scan(&k, &j); err != nil {
			return err
		}
		if e := porID[strings.TrimPrefix(k, claveFicha)]; e != nil && json.Unmarshal([]byte(j), &e.Ficha) != nil {
			e.Ficha = Ficha{} // una dañada no deja sin inventario
		}
		return nil
	}, "SELECT clave, valor FROM ajustes WHERE substr(clave, 1, ?) = ?", len(claveFicha), claveFicha); err != nil {
		return nil, err
	}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		eq, i, err := escanearInterfaz(r)
		if e := porID[eq]; e != nil {
			e.Interfaces = append(e.Interfaces, i)
		}
		return err
	}, "SELECT "+columnasInterfaz+" FROM interfaces ORDER BY equipo, orden"); err != nil {
		return nil, err
	}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		x, err := escanearEnlace(r)
		f.Enlaces = append(f.Enlaces, x)
		return err
	}, "SELECT "+columnasEnlace+" FROM enlaces ORDER BY id"); err != nil {
		return nil, err
	}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		d, err := escanearDiagrama(r)
		f.Diagramas[d.ID] = d
		return err
	}, "SELECT "+columnasDiagrama+" FROM diagramas"); err != nil {
		return nil, err
	}
	if err := recorrer(ctx, c, func(r *sql.Rows) error {
		var p Piso
		var muros, cuartos, dibujo string
		var fondo sql.NullString
		if err := r.Scan(&p.ID, &p.Titulo, &p.AlturaCm, &muros, &cuartos, &dibujo, &p.AnchoCm, &p.FondoCm, &fondo); err != nil {
			return err
		}
		f.Pisos = append(f.Pisos, p)
		u := &f.Pisos[len(f.Pisos)-1]
		err := errors.Join(json.Unmarshal([]byte(muros), &u.Muros), json.Unmarshal([]byte(cuartos), &u.Cuartos), json.Unmarshal([]byte(dibujo), &u.Dibujo))
		if fondo.Valid {
			u.Fondo = &Fondo{}
			err = errors.Join(err, json.Unmarshal([]byte(fondo.String), u.Fondo))
		}
		return err
	}, "SELECT id, titulo, altura_cm, muros, cuartos, dibujo, ancho_cm, fondo_cm, fondo FROM pisos ORDER BY orden"); err != nil {
		return nil, err
	}
	var red string
	err := c.QueryRowContext(ctx, "SELECT valor FROM ajustes WHERE clave = 'red'").Scan(&red)
	if err == nil {
		err = json.Unmarshal([]byte(red), &f.Red)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	f.indexar()
	return f, nil
}

type escaneable interface{ Scan(...any) error }

const (
	columnasEquipo   = "id, nombre, tipo, icono, modelo, dueno, notas, etapa, COALESCE(etapa_previa, ''), lugar, vigilancia, rol_red, flujos, reemplaza_a, revision"
	columnasInterfaz = "equipo, id, mac, modo_ip, ip_esperada"
	columnasEnlace   = "id, a, a_puerto, b, b_puerto, tipo, origen"
	columnasDiagrama = "id, titulo, revision, nodos, grupos"
)

func escanearEquipo(r escaneable) (*Equipo, error) {
	e := &Equipo{Interfaces: []Interfaz{}}
	var lugar sql.NullString
	var vig, rol, flujos string
	if err := r.Scan(&e.ID, &e.Nombre, &e.Tipo, &e.Icono, &e.Modelo, &e.Dueno, &e.Notas, &e.Etapa, &e.EtapaPrevia, &lugar, &vig, &rol, &flujos, &e.ReemplazaA, &e.Revision); err != nil {
		return e, err
	}
	var err error
	if lugar.Valid {
		err = json.Unmarshal([]byte(lugar.String), &e.Lugar)
	}
	return e, errors.Join(err, json.Unmarshal([]byte(vig), &e.Vigilancia), json.Unmarshal([]byte(rol), &e.RolRed), json.Unmarshal([]byte(flujos), &e.Flujos))
}

func escanearInterfaz(r escaneable) (equipo string, i Interfaz, err error) {
	err = r.Scan(&equipo, &i.ID, &i.MAC, &i.ModoIP, &i.IPEsperada)
	return equipo, i, err
}

func escanearEnlace(r escaneable) (x Enlace, err error) {
	err = r.Scan(&x.ID, &x.A.Equipo, &x.A.Puerto, &x.B.Equipo, &x.B.Puerto, &x.Tipo, &x.Origen)
	return x, err
}

func escanearDiagrama(r escaneable) (d Diagrama, err error) {
	var nodos, grupos string
	if err := r.Scan(&d.ID, &d.Titulo, &d.Revision, &nodos, &grupos); err != nil {
		return d, err
	}
	return d, errors.Join(json.Unmarshal([]byte(nodos), &d.Nodos), json.Unmarshal([]byte(grupos), &d.Grupos))
}
