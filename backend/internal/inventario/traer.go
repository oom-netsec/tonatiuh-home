package inventario

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/textos"
)

// Datos es lo que escribió el dueño en el inventario, como se exporta y se importa.
type Datos struct {
	Red      Red       `json:"red"`
	Equipos  []*Equipo `json:"equipos"`
	Enlaces  []Enlace  `json:"enlaces"`
	Diagrama Diagrama  `json:"diagrama"`
	Pisos    []Piso    `json:"pisos"`
}

// Datos de la foto. Comparte memoria con ella: no se modifica.
func (f *Foto) Datos() Datos {
	d := Datos{Red: f.Red, Equipos: f.Equipos, Enlaces: f.Enlaces, Diagrama: f.Diagramas[Principal], Pisos: f.Pisos}
	if d.Diagrama.ID == "" { // aún sin equipos
		d.Diagrama = Diagrama{ID: Principal, Titulo: "Red de la casa", Nodos: []Nodo{}, Grupos: []Grupo{}}
	}
	return d
}

// Cambio de una importación: qué objeto, cómo se llama y qué campos. En un conflicto, por qué.
type Cambio struct {
	Objeto, ID, Nombre string
	Campos             []string
	Mensaje            string
	Texto              *textos.Texto
}

// Plan de una importación. El archivo manda: lo que no trae se quita, y quitar un equipo es retirarlo.
type Plan struct {
	Agrega, Cambia, Quita, Conflictos []Cambio
	Retirados                         []string // vigentes que se retiran: lo suyo se va con ellos (su agente)
}

// Objetos en el orden en que se enseñan.
var Objetos = []string{"red", "equipo", "enlace", "diagrama", "piso", "maqueta", "programada", "silencio"}

// Ordenar los cambios por objeto y nombre.
func Ordenar(l []Cambio) {
	slices.SortStableFunc(l, func(a, b Cambio) int {
		return cmp.Or(cmp.Compare(slices.Index(Objetos, a.Objeto), slices.Index(Objetos, b.Objeto)), strings.Compare(strings.ToLower(a.Nombre), strings.ToLower(b.Nombre)), strings.Compare(a.ID, b.ID))
	})
}

// destino: lo que se escribe para quedar como el archivo.
type destino struct {
	red      *Red
	pisos    []Piso // nulo: se quedan
	equipos  []*Equipo
	enlaces  []Enlace
	quitar   []string // enlaces
	diagrama *Diagrama
}

var errSoloVer = errors.New("solo ver")

// Traer deja el inventario como dice d, en un solo cambio que se deshace entero. Sin aplicar, solo dice qué haría. junto corre en la misma transacción
// antes de escribir, con lo que había; su error deshace todo.
func (v *Inventario) Traer(ctx context.Context, a Actor, d Datos, aplicar bool, junto func(tx base.Consultor, f *Foto, p Plan) error) (Plan, error) {
	var p Plan
	_, err := v.cambiar(ctx, a, "importar", "", func(c *cambio) error {
		var dst destino
		var err error
		if p, dst, err = c.f.comparar(d); err != nil {
			return err
		}
		if junto != nil {
			if err := junto(c.tx, c.f, p); err != nil {
				return err
			}
		}
		if !aplicar {
			return errSoloVer
		}
		if n := len(p.Conflictos); n > 0 {
			return fallo.Conflicto("conflicto", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.importar.conflicto", "n", n)
		}
		return c.traer(dst)
	})
	if errors.Is(err, errSoloVer) {
		err = nil
	}
	return p, err
}

// malArchivo: el mensaje es el de su texto (los dos idiomas dicen lo mismo); el porqué, en el detalle.
func malArchivo(formato string, a ...any) error {
	return fallo.Invalido("formato", "No es un archivo exportado de Tonatiuh, o está dañado").T("error.importar.formato").Con(map[string]any{"motivo": fmt.Sprintf(formato, a...)})
}

// mapa de un objeto en JSON, para comparar campo por campo.
func mapa(x any) map[string]any {
	j, _ := json.Marshal(x)
	var m map[string]any
	_ = json.Unmarshal(j, &m)
	return m
}

// diferentes: los campos que no son iguales, en orden.
func diferentes(a, b any, fuera ...string) (r []string) {
	ma, mb := mapa(a), mapa(b)
	for k := range ma {
		if _, hay := mb[k]; !hay {
			mb[k] = nil
		}
	}
	for k, y := range mb {
		if !slices.Contains(fuera, k) && !reflect.DeepEqual(ma[k], y) {
			r = append(r, k)
		}
	}
	slices.Sort(r)
	return r
}

// normal: sin diferencias entre vacío y nulo.
func normal(e *Equipo) *Equipo {
	x := copia(e)
	if x.Interfaces == nil {
		x.Interfaces = []Interfaz{}
	}
	if x.Flujos == nil {
		x.Flujos = []Flujo{}
	}
	if x.Lugar != nil && len(x.Lugar.Etiqueta) == 0 {
		l := *x.Lugar
		l.Etiqueta, x.Lugar = nil, &l
	}
	return x
}

func camposEquipo(a, b *Equipo) []string {
	r := diferentes(normal(a), normal(b), "revision")
	if i := slices.Index(r, "servicios"); i >= 0 {
		r[i] = "serviciosVigilados" // como se llama en el contrato
	}
	return r
}

func normalDiagrama(d Diagrama) Diagrama {
	if d.Nodos == nil {
		d.Nodos = []Nodo{}
	}
	if d.Grupos == nil {
		d.Grupos = []Grupo{}
	}
	return d
}

func (f *Foto) comparar(d Datos) (p Plan, dst destino, err error) {
	if d.Red != f.Red {
		if err := validarRed(d.Red); err != nil {
			return p, dst, err
		}
		dst.red = &d.Red
		p.Cambia = append(p.Cambia, Cambio{Objeto: "red", ID: "red", Nombre: "Red de la casa", Campos: diferentes(f.Red, d.Red)})
	}

	// pisos
	pisos, aqui := map[string]bool{}, map[string]Piso{}
	for _, x := range f.Pisos {
		aqui[x.ID] = x
	}
	for i := range d.Pisos {
		if h, hay := aqui[d.Pisos[i].ID]; hay { // el archivo no trae el fondo (es una imagen aparte); sin medidas, se quedan las de aquí
			d.Pisos[i].Fondo = h.Fondo
			if d.Pisos[i].AnchoCm == nil && d.Pisos[i].FondoCm == nil {
				d.Pisos[i].AnchoCm, d.Pisos[i].FondoCm = h.AnchoCm, h.FondoCm
			}
		}
		x := d.Pisos[i]
		t, err := texto("titulo", x.Titulo, 60, false)
		if !idPiso.MatchString(x.ID) || pisos[x.ID] || err != nil || t != x.Titulo { // the API's own rule (audit 0.3): what is imported can be edited later
			return p, dst, malArchivo("Piso sin id, repetido o con un título que no se puede guardar: %q", x.ID)
		}
		pisos[x.ID] = true
		h, hay := aqui[x.ID]
		c := diferentes(h, x)
		if hay && len(c) == 0 { // lo que ya está guardado no se vuelve a juzgar
			continue
		}
		if err := validarPiso(x); err != nil {
			return p, dst, err
		}
		if !hay {
			p.Agrega = append(p.Agrega, Cambio{Objeto: "piso", ID: x.ID, Nombre: x.Titulo})
		} else {
			p.Cambia = append(p.Cambia, Cambio{Objeto: "piso", ID: x.ID, Nombre: x.Titulo, Campos: c})
		}
	}
	if len(d.Pisos) > maxPisos {
		return p, dst, malArchivo("Más de %d pisos", maxPisos)
	}
	for _, h := range f.Pisos {
		if !pisos[h.ID] {
			p.Quita = append(p.Quita, Cambio{Objeto: "piso", ID: h.ID, Nombre: h.Titulo})
		}
	}
	if !reflect.DeepEqual(mapa(struct{ P []Piso }{f.Pisos}), mapa(struct{ P []Piso }{d.Pisos})) { // también el orden
		dst.pisos = slices.Clone(d.Pisos)
	}

	// equipos: los del archivo como vienen; los de aquí que no trae, retirados
	final, interfaces := map[string]*Equipo{}, map[string]bool{}
	for _, x := range d.Equipos {
		if x == nil || final[x.ID] != nil {
			return p, dst, malArchivo("Equipo repetido")
		}
		for _, i := range x.Interfaces {
			if interfaces[i.ID] {
				return p, dst, malArchivo("Interfaz repetida: %s", i.ID)
			}
			interfaces[i.ID] = true
		}
		n, err := traido(x, pisos)
		if err != nil {
			return p, dst, err
		}
		h := f.porID[n.ID]
		secreto := "falta" // el archivo no manda en las contraseñas: siguen en el recolector, por id
		if h != nil && len(h.Flujos) > 0 {
			secreto = h.Flujos[0].Secreto
		}
		for i := range n.Flujos {
			n.Flujos[i].Secreto = secreto
		}
		n.EtapaPrevia = "" // el contrato no la trae: sale de lo de aquí
		if h != nil && n.Etapa == Retirado {
			n.EtapaPrevia = h.EtapaPrevia
			if h.Etapa != Retirado { // el archivo lo retira: regresa a lo que era
				n.EtapaPrevia = h.Etapa
			}
		}
		final[n.ID] = n
		switch {
		case h == nil:
			p.Agrega = append(p.Agrega, Cambio{Objeto: "equipo", ID: n.ID, Nombre: n.Nombre})
		case len(camposEquipo(h, n)) > 0:
			p.Cambia = append(p.Cambia, Cambio{Objeto: "equipo", ID: n.ID, Nombre: n.Nombre, Campos: camposEquipo(h, n)})
			if n.Etapa == Retirado && h.Etapa != Retirado {
				p.Retirados = append(p.Retirados, n.ID)
			}
		default:
			continue
		}
		dst.equipos = append(dst.equipos, n)
	}
	for _, h := range f.Equipos {
		if final[h.ID] != nil {
			continue
		}
		n := copia(h)
		final[n.ID] = n
		for _, i := range n.Interfaces { // se queda (retirado) con las suyas
			if interfaces[i.ID] {
				return p, dst, malArchivo("Interfaz de «%s» en otro equipo", n.Nombre)
			}
		}
		if n.Lugar != nil && !pisos[n.Lugar.Piso] { // su piso se va
			n.Lugar = nil
		}
		if h.Etapa != Retirado {
			n.EtapaPrevia, n.Etapa = h.Etapa, Retirado
			p.Quita = append(p.Quita, Cambio{Objeto: "equipo", ID: n.ID, Nombre: n.Nombre})
			p.Retirados = append(p.Retirados, n.ID)
		} else if n.Lugar == nil && h.Lugar != nil {
			p.Cambia = append(p.Cambia, Cambio{Objeto: "equipo", ID: n.ID, Nombre: n.Nombre, Campos: []string{"lugar"}})
		} else {
			continue
		}
		dst.equipos = append(dst.equipos, n)
	}
	slices.SortStableFunc(dst.equipos, func(a, b *Equipo) int { // los que se retiran, primero: sueltan su MAC, su IP y su AP
		return cmp.Compare(retirado(b), retirado(a))
	})
	p.Conflictos = conflictos(final)

	// enlaces
	enlaces, deAqui := map[string]bool{}, map[string]Enlace{}
	for _, x := range f.Enlaces {
		deAqui[x.ID] = x
	}
	for _, x := range d.Enlaces {
		if err := enlaceTraido(x, final, enlaces); err != nil {
			return p, dst, err
		}
		enlaces[x.ID] = true
		nombre := final[x.A.Equipo].Nombre + " – " + final[x.B.Equipo].Nombre
		if h, hay := deAqui[x.ID]; !hay {
			p.Agrega = append(p.Agrega, Cambio{Objeto: "enlace", ID: x.ID, Nombre: nombre})
		} else if c := diferentes(h, x, "origen"); len(c) > 0 { // el origen es de quien lo creó
			p.Cambia = append(p.Cambia, Cambio{Objeto: "enlace", ID: x.ID, Nombre: nombre, Campos: c})
		} else {
			continue
		}
		dst.enlaces = append(dst.enlaces, x)
	}
	for _, h := range f.Enlaces {
		if !enlaces[h.ID] {
			nombre := final[h.A.Equipo].Nombre + " – " + final[h.B.Equipo].Nombre
			p.Quita = append(p.Quita, Cambio{Objeto: "enlace", ID: h.ID, Nombre: nombre})
			dst.quitar = append(dst.quitar, h.ID)
		}
	}

	// diagrama
	x, h := normalDiagrama(d.Diagrama), normalDiagrama(f.Datos().Diagrama)
	if err := diagramaTraido(x, final); err != nil {
		return p, dst, err
	}
	if c := diferentes(h, x, "revision", "id"); len(c) > 0 {
		x.Revision = h.Revision
		dst.diagrama = &x
		p.Cambia = append(p.Cambia, Cambio{Objeto: "diagrama", ID: x.ID, Nombre: x.Titulo, Campos: c})
	}
	for _, l := range [][]Cambio{p.Agrega, p.Cambia, p.Quita, p.Conflictos} {
		Ordenar(l)
	}
	return p, dst, nil
}

func retirado(e *Equipo) int {
	if e.Etapa == Retirado {
		return 1
	}
	return 0
}

const (
	maxPisos   = 20
	maxCuartos = 200
	maxMuros   = 500
	maxPuntos  = 400 // números de un muro, o puntos de un contorno
	lejos      = 100_000
)

// validarPiso: lo que el plano y la maqueta pueden dibujar.
func validarPiso(x Piso) error {
	mal := func(que string) error { return malArchivo("Piso «%s»: %s", x.ID, que) }
	if x.AlturaCm < 100 || x.AlturaCm > 2000 {
		return mal("altura fuera de 100 a 2000 cm")
	}
	for _, m := range []*int{x.AnchoCm, x.FondoCm} {
		if m != nil && (*m < 100 || *m > 100000) {
			return mal("medidas fuera de 100 a 100000 cm")
		}
	}
	if len(x.Muros) > maxMuros || len(x.Cuartos) > maxCuartos {
		return mal("demasiados muros o cuartos")
	}
	for _, m := range x.Muros {
		if len(m) < 4 || len(m)%2 != 0 || len(m) > maxPuntos || !cerca(m...) {
			return mal("un muro no es una línea")
		}
	}
	puntos := func(l [][]float64, min int) bool {
		if len(l) > maxPuntos || len(l) > 0 && len(l) < min {
			return false
		}
		for _, q := range l {
			if len(q) != 2 || !cerca(q...) {
				return false
			}
		}
		return true
	}
	par := func(l []float64) bool { return len(l) == 0 || len(l) == 2 && cerca(l...) }
	for _, c := range x.Cuartos {
		n, err1 := texto("nombre", c.Nombre, 60, false)
		nota, err2 := texto("nota", c.Nota, 200, false)
		estilo, err3 := texto("estilo", c.Estilo, 20, false)
		if errors.Join(err1, err2, err3) != nil || n != c.Nombre || nota != c.Nota || estilo != c.Estilo || (c.Color != "" && !color.MatchString(c.Color)) ||
			!cerca(c.X, c.Y, c.Ancho, c.Fondo) || c.Ancho < 0 || c.Fondo < 0 || !puntos(c.Puntos, 3) || !par(c.Etiqueta) || !par(c.Acostado) {
			return mal("un cuarto no se puede dibujar")
		}
	}
	n, err := texto("escaleraNombre", x.Dibujo.EscaleraNombre, 60, false)
	if err != nil || n != x.Dibujo.EscaleraNombre || !puntos(x.Dibujo.Escalera, 3) || !puntos(x.Dibujo.Entrada, 2) {
		return mal("la escalera o la entrada no se pueden dibujar")
	}
	return nil
}

func cerca(v ...float64) bool {
	return finito(v...) && !slices.ContainsFunc(v, func(x float64) bool { return x < -lejos || x > lejos })
}

// traido: un equipo del archivo, validado como si se diera de alta.
func traido(e *Equipo, pisos map[string]bool) (*Equipo, error) {
	if !ids.Valido(e.ID) || !slices.Contains([]string{Aprobado, EnUso, Retirado}, e.Etapa) || (e.ReemplazaA != nil && !ids.Valido(*e.ReemplazaA)) {
		return nil, malArchivo("Equipo con id o etapa que no se entienden: %q", e.ID)
	}
	l := []InterfazNueva{}
	for _, i := range e.Interfaces {
		if !ids.Valido(i.ID) {
			return nil, malArchivo("Interfaz sin id de %q", e.Nombre)
		}
		if i.MAC != nil {
			modo := i.ModoIP
			l = append(l, InterfazNueva{MAC: *i.MAC, ModoIP: &modo, IP: i.IPEsperada, PoneIP: true})
		} else if err := i.validarIP(); err != nil { // las de MAC las valida el alta
			return nil, err
		}
	}
	if e.Lugar != nil && !pisos[e.Lugar.Piso] {
		return nil, malArchivo("«%s» está en un piso que el archivo no trae", e.Nombre)
	}
	n := copia(e)
	n.Flujos, n.Ficha, n.Revision = nil, Ficha{}, 0
	f := e.Ficha.copia()
	flujos := slices.Clone(e.Flujos)
	if flujos == nil {
		flujos = []Flujo{}
	}
	nuevo := Nuevo{Nombre: e.Nombre, Tipo: e.Tipo, Icono: &e.Icono, Modelo: &e.Modelo, Dueno: &e.Dueno, Notas: &e.Notas, Interfaces: &l, Lugar: e.Lugar,
		Vigilancia: &e.Vigilancia, RolRed: &e.RolRed, Flujos: &flujos,
		Ficha: FichaNueva{Serie: &f.Serie, SoftwareSO: &f.SoftwareSO, SoftwareVersion: &f.SoftwareVersion, Compra: &f.Compra, Garantia: &f.Garantia,
			Etiquetas: &f.Etiquetas, Documentos: &f.Documentos, Servicios: &f.Servicios}}
	if err := nuevo.aplicar(n, pisos); err != nil {
		return nil, err
	}
	return n, nil
}

func conflictos(final map[string]*Equipo) (r []Cambio) {
	l := []*Equipo{}
	for _, e := range final {
		if e.Etapa != Retirado {
			l = append(l, e)
		}
	}
	slices.SortFunc(l, func(a, b *Equipo) int {
		return strings.Compare(strings.ToLower(a.Nombre)+a.ID, strings.ToLower(b.Nombre)+b.ID)
	})
	macs, ips, aps := map[string]*Equipo{}, map[string]*Equipo{}, map[string]*Equipo{}
	for _, e := range l {
		for _, m := range e.MACs() {
			if o := macs[m]; o != nil {
				r = append(r, Cambio{Objeto: "equipo", ID: e.ID, Nombre: e.Nombre, Campos: []string{"interfaces.mac"}, Mensaje: "La MAC " + m + " ya es de «" + o.Nombre + "»",
					Texto: &textos.Texto{Clave: "importar.conflicto.mac", Datos: map[string]any{"mac": m, "de": o.Nombre}}})
			}
			macs[m] = e
		}
		for _, i := range e.Interfaces {
			if i.IPEsperada == nil || (i.ModoIP != "fija" && i.ModoIP != "reserva") {
				continue
			}
			if o := ips[*i.IPEsperada]; o != nil && o != e {
				r = append(r, Cambio{Objeto: "equipo", ID: e.ID, Nombre: e.Nombre, Campos: []string{"interfaces.ipEsperada"}, Mensaje: "La IP " + *i.IPEsperada + " ya es de «" + o.Nombre + "»",
					Texto: &textos.Texto{Clave: "importar.conflicto.ip", Datos: map[string]any{"ip": *i.IPEsperada, "de": o.Nombre}}})
			}
			ips[*i.IPEsperada] = e
		}
		if e.RolRed.AP != nil {
			k := strings.ToLower(*e.RolRed.AP)
			if o := aps[k]; o != nil {
				r = append(r, Cambio{Objeto: "equipo", ID: e.ID, Nombre: e.Nombre, Campos: []string{"rolRed.ap"}, Mensaje: "«" + o.Nombre + "» ya es el AP " + *e.RolRed.AP,
					Texto: &textos.Texto{Clave: "importar.conflicto.ap", Datos: map[string]any{"ap": *e.RolRed.AP, "de": o.Nombre}}})
			}
			aps[k] = e
		}
	}
	return r
}

func enlaceTraido(x Enlace, final map[string]*Equipo, ya map[string]bool) error {
	if !ids.Valido(x.ID) || ya[x.ID] || !slices.Contains([]string{"cable", "wifi", "logico"}, x.Tipo) || !slices.Contains([]string{"manual", "descubierto"}, x.Origen) ||
		x.A.Equipo == x.B.Equipo || final[x.A.Equipo] == nil || final[x.B.Equipo] == nil {
		return malArchivo("Enlace repetido, que no se entiende o con un equipo que el archivo no trae")
	}
	for _, p := range []*string{x.A.Puerto, x.B.Puerto} {
		if p != nil {
			if t, err := texto("puerto", *p, 32, true); err != nil || t != *p {
				return malArchivo("Enlace con un puerto inválido")
			}
		}
	}
	return nil
}

func diagramaTraido(d Diagrama, final map[string]*Equipo) error {
	t, err := texto("titulo", d.Titulo, 60, true)
	if d.ID != Principal || err != nil || t != d.Titulo || len(d.Grupos) > maxGrupos {
		return malArchivo("El diagrama no se entiende")
	}
	grupos := map[string]bool{}
	for _, g := range d.Grupos {
		if t, err := texto("titulo", g.Titulo, 60, false); err != nil || t != g.Titulo || !color.MatchString(g.Color) || !ids.Valido(g.ID) || grupos[g.ID] ||
			!finito(g.X, g.Y, g.Ancho, g.Alto) || g.Ancho < 0 || g.Alto < 0 {
			return malArchivo("Grupo del diagrama inválido o repetido")
		}
		grupos[g.ID] = true
	}
	ya := map[string]bool{}
	for _, n := range d.Nodos {
		if final[n.Equipo] == nil || ya[n.Equipo] || !finito(n.X, n.Y) || (n.Grupo != nil && !grupos[*n.Grupo]) {
			return malArchivo("Nodo del diagrama inválido, repetido o de un equipo que el archivo no trae")
		}
		ya[n.Equipo] = true
	}
	return nil
}

// traer escribe el destino.
func (c *cambio) traer(d destino) error {
	if d.red != nil {
		j, err := json.Marshal(d.red)
		if err != nil {
			return err
		}
		if err := c.exec("INSERT OR REPLACE INTO ajustes VALUES ('red', ?)", string(j)); err != nil {
			return err
		}
		c.otro = true
	}
	if d.pisos != nil {
		if err := c.exec("DELETE FROM pisos"); err != nil {
			return err
		}
		for n, p := range d.pisos {
			muros, err1 := json.Marshal(p.Muros)
			cuartos, err2 := json.Marshal(p.Cuartos)
			dibujo, err3 := json.Marshal(p.Dibujo)
			if err := errors.Join(err1, err2, err3); err != nil {
				return err
			}
			if err := c.insertarPiso(n, p, muros, cuartos, dibujo); err != nil {
				return err
			}
		}
		c.f.Pisos, c.otro = d.pisos, true
	}
	for _, e := range d.equipos { // sueltan sus interfaces: un intercambio de tarjetas no choca consigo mismo
		if err := c.exec("DELETE FROM interfaces WHERE equipo = ?", e.ID); err != nil {
			return err
		}
	}
	for _, e := range d.equipos {
		antes := c.f.porID[e.ID]
		resumen := "Importó " + e.Nombre
		if antes != nil {
			resumen = "Importó cambios de " + e.Nombre
			if e.Etapa == Retirado && antes.Etapa != Retirado {
				if err := c.quitado(e.ID); err != nil {
					return err
				}
				resumen = "Retiró " + e.Nombre + " al importar"
			}
		}
		if err := c.ponerEquipo(e, resumen); err != nil {
			return err
		}
	}
	for _, id := range d.quitar {
		if err := c.borrarEnlace(id, "Quitó un enlace al importar"); err != nil {
			return err
		}
	}
	for _, x := range d.enlaces {
		if err := c.ponerEnlace(x, "Importó un enlace"); err != nil {
			return err
		}
	}
	if d.diagrama != nil {
		return c.ponerDiagrama(*d.diagrama, "Importó el diagrama")
	}
	return nil
}
