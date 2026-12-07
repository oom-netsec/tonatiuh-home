package servidor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/textos"
)

// 0.2, agregar aparato: los bloques de lectura los escribe el núcleo en ajustes/conectores.json (sin secretos); los secretos van al
// recolector, que los guarda cifrados y rearma solo ese conector.

// esperaProbar: la prueba del recolector (30 s) y un margen para la respuesta.
const esperaProbar = 35 * time.Second

var bloquesMu sync.Mutex // un cambio de bloques a la vez (leer, cambiar, escribir)

func (s *Servidor) rutaBloques() string {
	return filepath.Join(cmp.Or(s.c.Ajustes, s.c.Datos), conector.ArchivoBloques)
}

func fichaDeLectura(id string) (conector.Ficha, error) {
	f, hay := conector.De(id)
	if !hay || !f.DeLectura() {
		return f, fallo.NoExiste("No hay un conector de lectura con ese nombre").T("error.conector.no_existe")
	}
	return f, nil
}

func claveTexto(n string) string { return strings.ToLower(strings.ReplaceAll(n, "-", "_")) }

func (s *Servidor) TiposConector(context.Context, api.TiposConectorRequestObject) (api.TiposConectorResponseObject, error) {
	r := api.TiposConector200JSONResponse{}
	for _, f := range conector.Lista() {
		if !f.DeLectura() {
			continue
		}
		x := api.TipoConector{Id: f.ID, Version: f.Version, Fuentes: f.Fuentes, DeFabrica: f.DeFabrica(), SaleAInternet: f.SaleAInternet(), NoSabe: f.NoSabe,
			Campos: []api.CampoConector{}}
		x.Tope.LecturaKb, x.Tope.MinimoS = f.Tope.LecturaKb, f.Tope.MinimoS
		for _, q := range f.Reconoce {
			x.Reconoce = append(x.Reconoce, struct {
				Marca  string `json:"marca"`
				Modelo string `json:"modelo"`
			}{q.Marca, q.Modelo})
		}
		if x.Reconoce == nil {
			x.Reconoce = []struct {
				Marca  string `json:"marca"`
				Modelo string `json:"modelo"`
			}{}
		}
		for _, c := range f.Campos() {
			k := conector.ClaveCampo(c.Nombre) // nombre es la clave técnica; lo que se enseña es la etiqueta
			x.Campos = append(x.Campos, api.CampoConector{Nombre: c.Nombre, Etiqueta: conector.Etiqueta(k), Tipo: api.CampoConectorTipo(c.Tipo), Opcional: c.Opcional,
				Textos: enAPI(textos.Textos{"etiqueta": textos.T(k)})})
		}
		x.Secretos = make([]struct {
			Etiqueta string      `json:"etiqueta"`
			Nombre   string      `json:"nombre"`
			Opcional bool        `json:"opcional"`
			Textos   *api.Textos `json:"textos,omitempty"`
		}, len(f.SecretosDeLectura()))
		for i, c := range f.SecretosDeLectura() {
			k := conector.ClaveSecreto(c.Nombre)
			x.Secretos[i].Etiqueta, x.Secretos[i].Nombre, x.Secretos[i].Opcional, x.Secretos[i].Textos = conector.Etiqueta(k), c.Nombre, c.Opcional, enAPI(textos.Textos{"etiqueta": textos.T(k)})
		}
		t := textos.Textos{}
		for i := range f.NoSabe {
			t = t.Con(fmt.Sprint("noSabe.", i), textos.T("conector.nosabe."+claveTexto(f.ID)+"."+fmt.Sprint(i)))
		}
		x.Textos = enAPI(t)
		r = append(r, x)
	}
	return r, nil
}

// bloques guardados. La primera vez (sin archivo) se migran los que había en recolector.json, una sola vez y a la bitácora; sin
// recolector no se puede saber cuáles eran y no se escribe nada (antes de escribir un bloque, eso es un 409).
func (s *Servidor) bloques(ctx context.Context) (map[string]conector.Bloque, error) {
	b, hay, err := conector.LeerBloques(s.rutaBloques())
	if err != nil || hay {
		return b, err
	}
	var h map[string]map[string]any
	c, fin := context.WithTimeout(ctx, esperaConectores)
	defer fin()
	if err := s.Recolector.Pedir(c, "GET", "/conectores/heredados", nil, &h); err != nil {
		return nil, fallo.Conflicto("recolector", "El recolector no contesta").T("error.recolector.no_contesta")
	}
	ahora := s.c.Ahora().UTC()
	var ids, fuera []string
	for _, id := range slices.Sorted(maps.Keys(h)) {
		f, err := fichaDeLectura(id)
		if err != nil {
			continue
		}
		x := conector.Bloque{Campos: h[id], Cambiado: ahora, Quien: "migración"}
		if err := f.Validar(h[id], nil); err != nil { // se guarda tal cual, marcado: el recolector no lo arma y su rearme dice fallo
			x.Descartado = "No pasó la migración: " + fallo.De(err).Mensaje + "; vuelve a ponerlo"
			fuera = append(fuera, id+" ("+fallo.De(err).Mensaje+")")
		} else {
			ids = append(ids, id)
		}
		b[id] = x
	}
	if err := conector.EscribirBloques(s.rutaBloques(), b); err != nil {
		return nil, err
	}
	d := "de recolector.json a ajustes/conectores.json: " + cmp.Or(strings.Join(ids, ", "), "ninguno")
	if len(fuera) > 0 {
		d += "; descartados: " + strings.Join(fuera, ", ")
	}
	return b, s.Libro.Asentar(ctx, bitacora.Asiento{Quien: "núcleo", Desde: "núcleo", Que: "conectores migrados", OK: true, Detalle: d})
}

// MigrarConectores, al arrancar y hasta que se pueda: los bloques de recolector.json pasan a ajustes/conectores.json.
func (s *Servidor) MigrarConectores(ctx context.Context) error {
	bloquesMu.Lock()
	defer bloquesMu.Unlock()
	_, err := s.bloques(ctx)
	return err
}

// estadosRecolector y los secretos puestos; sin recolector, nada (rearme pendiente, secretos sin saber).
func (s *Servidor) estadosRecolector(ctx context.Context) (map[string]recolector.EstadoConector, bool) {
	var l []recolector.EstadoConector
	c, fin := context.WithTimeout(ctx, esperaConectores)
	defer fin()
	if s.Recolector.Pedir(c, "GET", "/conectores", nil, &l) != nil {
		return nil, false
	}
	r := map[string]recolector.EstadoConector{}
	for _, e := range l {
		r[e.ID] = e
	}
	return r, true
}

func (s *Servidor) puestos(ctx context.Context) map[string]bool {
	var p map[string]bool
	c, fin := context.WithTimeout(ctx, esperaConectores)
	defer fin()
	if s.Recolector.Pedir(c, "GET", "/conectores/secretos", nil, &p) != nil {
		return nil
	}
	return p
}

// rearme: al_dia si el recolector lo armó con el bloque guardado (o, sin bloque, sin bloque); fallo si con ese no se pudo armar.
func rearme(b *conector.Bloque, e recolector.EstadoConector, hay bool) api.Rearme {
	r := api.Rearme{Estado: "pendiente"}
	if b != nil {
		r.Cambiado = &b.Cambiado
	}
	if b != nil && b.Descartado != "" {
		r.Estado, r.Error = "fallo", &b.Descartado
		return r
	}
	mismo := b == nil && e.Bloque == nil || b != nil && e.Bloque != nil && e.Bloque.Equal(b.Cambiado)
	if !hay || !mismo || e.Armado == nil {
		return r
	}
	r.Estado, r.Armado = "al_dia", e.Armado
	if e.Fallo != "" {
		r.Estado, r.Error = "fallo", &e.Fallo
	}
	return r
}

func bloqueAPI(f conector.Ficha, b conector.Bloque, e recolector.EstadoConector, hay bool, puestos map[string]bool) api.BloqueConector {
	x := api.BloqueConector{Id: f.ID, Campos: b.Campos, Cambiado: b.Cambiado, Quien: b.Quien, Secretos: map[string]bool{}, Rearme: rearme(&b, e, hay)}
	if x.Campos == nil {
		x.Campos = map[string]any{}
	}
	if puestos != nil {
		for _, c := range f.SecretosDeLectura() {
			x.Secretos[c.Nombre] = puestos[c.Nombre]
		}
		for n, v := range puestos { // los de los demás switches
			if f.TieneSecreto(n) {
				x.Secretos[n] = v
			}
		}
	}
	return x
}

func (s *Servidor) BloquesConector(ctx context.Context, _ api.BloquesConectorRequestObject) (api.BloquesConectorResponseObject, error) {
	bloquesMu.Lock()
	b, err := s.bloques(ctx)
	bloquesMu.Unlock()
	if err != nil {
		b = map[string]conector.Bloque{} // sin migrar todavía: no hay bloques que enseñar
	}
	estados, hay := s.estadosRecolector(ctx)
	p := s.puestos(ctx)
	r := api.BloquesConector200JSONResponse{}
	for _, f := range conector.Lista() {
		if x, ok := b[f.ID]; ok {
			r = append(r, bloqueAPI(f, x, estados[f.ID], hay, p))
		}
	}
	return r, nil
}

// guardarBloques sin estados a medias: primero conectores.json; luego los secretos, y si el recolector no los toma, vuelve el archivo
// de antes (409). Si el archivo no se puede escribir, los secretos ni se mandan.
func (s *Servidor) guardarBloques(ctx context.Context, nuevo, viejo map[string]conector.Bloque, sec map[string]*string) error {
	if err := conector.EscribirBloques(s.rutaBloques(), nuevo); err != nil {
		return err
	}
	if err := s.mandarSecretos(ctx, sec); err != nil {
		return errors.Join(err, conector.EscribirBloques(s.rutaBloques(), viejo))
	}
	return nil
}

// mandarSecretos al recolector; sin él, 409 y no se cambia nada.
func (s *Servidor) mandarSecretos(ctx context.Context, c map[string]*string) error {
	if len(c) == 0 {
		return nil
	}
	if err := s.Recolector.Pedir(ctx, "PUT", "/conectores/secretos", c, nil); err != nil {
		return fallo.Conflicto("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto")
	}
	return nil
}

func sinNulos(m map[string]any) map[string]any {
	r := map[string]any{}
	for k, v := range m {
		if v != nil {
			r[k] = v
		}
	}
	return r
}

func (s *Servidor) PonerBloqueConector(ctx context.Context, q api.PonerBloqueConectorRequestObject) (api.PonerBloqueConectorResponseObject, error) {
	f, err := fichaDeLectura(q.Conector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secretos != nil {
		sec = *q.Body.Secretos
	}
	if err := f.Validar(q.Body.Campos, sec); err != nil {
		return nil, err
	}
	bloquesMu.Lock()
	defer bloquesMu.Unlock()
	b, err := s.bloques(ctx)
	if err != nil {
		return nil, err
	}
	a := s.actor(ctx)
	x := conector.Bloque{Campos: sinNulos(q.Body.Campos), Cambiado: s.c.Ahora().UTC(), Quien: a.Quien}
	viejo := maps.Clone(b)
	b[f.ID] = x
	if err := s.guardarBloques(ctx, b, viejo, sec); err != nil {
		return nil, err
	}
	var d []string // solo nombres
	for _, n := range slices.Sorted(maps.Keys(x.Campos)) {
		d = append(d, n)
	}
	for _, n := range slices.Sorted(maps.Keys(sec)) {
		if sec[n] == nil {
			d = append(d, n+" quitado")
		} else {
			d = append(d, n+" puesto")
		}
	}
	id := f.ID
	if err := s.Libro.Asentar(ctx, bitacora.Asiento{Quien: a.Quien, Desde: a.Desde, Que: "bloque de conector", Objeto: &id, OK: true, Detalle: strings.Join(d, ", ")}); err != nil {
		return nil, err
	}
	estados, hay := s.estadosRecolector(ctx)
	return api.PonerBloqueConector200JSONResponse(bloqueAPI(f, x, estados[f.ID], hay, s.puestos(ctx))), nil
}

// QuitarBloqueConector con sus secretos, salvo los que usa otro conector que sigue con bloque (MQTT de pc y agente).
func (s *Servidor) QuitarBloqueConector(ctx context.Context, q api.QuitarBloqueConectorRequestObject) (api.QuitarBloqueConectorResponseObject, error) {
	f, err := fichaDeLectura(q.Conector)
	if err != nil {
		return nil, err
	}
	bloquesMu.Lock()
	defer bloquesMu.Unlock()
	b, err := s.bloques(ctx)
	if err != nil {
		return nil, err
	}
	if _, hay := b[f.ID]; !hay {
		return api.QuitarBloqueConector204Response{}, nil
	}
	viejo := maps.Clone(b)
	delete(b, f.ID)
	quitar := map[string]*string{}
	for _, c := range f.SecretosDeLectura() {
		usado := false
		for id := range b {
			if o, _ := conector.De(id); o.TieneSecreto(c.Nombre) {
				usado = true
			}
		}
		if !usado {
			quitar[c.Nombre] = nil
		}
	}
	if err := s.guardarBloques(ctx, b, viejo, quitar); err != nil {
		return nil, err
	}
	a, id := s.actor(ctx), f.ID
	return api.QuitarBloqueConector204Response{}, s.Libro.Asentar(ctx, bitacora.Asiento{Quien: a.Quien, Desde: a.Desde, Que: "quitar bloque de conector", Objeto: &id, OK: true})
}

func (s *Servidor) ProbarConector(ctx context.Context, q api.ProbarConectorRequestObject) (api.ProbarConectorResponseObject, error) {
	f, err := fichaDeLectura(q.Conector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secretos != nil {
		sec = *q.Body.Secretos
	}
	if err := f.Validar(q.Body.Campos, sec); err != nil {
		return nil, err
	}
	if sec, err = s.secretosDePrueba(ctx, f, q.Body.Campos, sec); err != nil {
		return nil, err
	}
	c, fin := context.WithTimeout(ctx, esperaProbar)
	defer fin()
	var p recolector.Prueba
	if err := s.Recolector.Pedir(c, "POST", "/conectores/"+f.ID+"/probar", map[string]any{"campos": sinNulos(q.Body.Campos), "secretos": sec}, &p); err != nil {
		return nil, sinRecolector(err)
	}
	r := api.ProbarConector200JSONResponse{Ok: p.OK, DuracionMs: p.DuracionMs, Error: p.Error}
	r.Leido = make([]struct {
		Conteo  *int    `json:"conteo"`
		Fuente  string  `json:"fuente"`
		Version *string `json:"version"`
	}, len(p.Leido))
	for i, l := range p.Leido {
		r.Leido[i].Conteo, r.Leido[i].Fuente, r.Leido[i].Version = l.Conteo, l.Fuente, l.Version
	}
	if p.Tiempo {
		r.Textos = enAPI(textos.Textos{"error": textos.T("error.conector.prueba_tiempo")})
	}
	return r, nil
}

// secretosDePrueba: con el destino del bloque guardado, los que no vienen se toman de lo guardado. Con otro destino, nunca: los
// obligatorios tienen que venir (si no, 400 sin abrir nada) y los demás guardados se mandan nulos, para que el recolector no los use.
// Así una prueba no puede llevar las contraseñas guardadas a otro equipo.
func (s *Servidor) secretosDePrueba(ctx context.Context, f conector.Ficha, campos map[string]any, sec map[string]*string) (map[string]*string, error) {
	b, _, _ := conector.LeerBloques(s.rutaBloques())
	if g, hay := b[f.ID]; hay && f.MismoDestino(g.Campos, campos) {
		return sec, nil
	}
	r := maps.Clone(sec)
	if r == nil {
		r = map[string]*string{}
	}
	var faltan []string
	for _, x := range f.SecretosDeLectura() {
		if _, viene := r[x.Nombre]; !viene {
			if !x.Opcional {
				faltan = append(faltan, x.Nombre)
			}
			r[x.Nombre] = nil
		}
	}
	if len(faltan) > 0 {
		l := strings.Join(faltan, ", ")
		return nil, fallo.Invalido("otro_destino", "Con otro destino, escribe sus secretos para probar (%s): los guardados solo van adonde ya iban", l).
			T("error.conector.otro_destino", "secretos", l)
	}
	for n := range s.puestos(ctx) { // los de los demás switches
		if _, viene := r[n]; !viene && f.TieneSecreto(n) {
			r[n] = nil
		}
	}
	return r, nil
}
