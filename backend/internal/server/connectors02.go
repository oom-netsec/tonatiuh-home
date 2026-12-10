package server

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
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/texts"
)

// 0.2, agregar aparato: los bloques de lectura los escribe el núcleo en ajustes/conectores.json (sin secretos); los secretos van al
// recolector, que los guarda cifrados y rearma solo ese conector.

// esperaProbar: la prueba del recolector (30 s) y un margen para la respuesta.
const testWait = 35 * time.Second

var muBlocks sync.Mutex // un cambio de bloques a la vez (leer, cambiar, escribir)

func (s *Server) blocksPath() string {
	return filepath.Join(cmp.Or(s.c.Settings, s.c.Data), connector.BlocksFile)
}

func readingToken(id string) (connector.Token, error) {
	f, there := connector.From(id)
	if !there || !f.FromReading() {
		return f, fault.NotFound("No hay un conector de lectura con ese nombre").T("error.connector.not_found")
	}
	return f, nil
}

func textKey(n string) string { return strings.ToLower(strings.ReplaceAll(n, "-", "_")) }

func (s *Server) ConnectorTypes(context.Context, api.ConnectorTypesRequestObject) (api.ConnectorTypesResponseObject, error) {
	r := api.ConnectorTypes200JSONResponse{}
	for _, f := range connector.List() {
		if !f.FromReading() {
			continue
		}
		x := api.ConnectorType{Id: f.ID, Version: f.Version, Sources: f.Sources, FactoryDefault: f.FactoryDefault(), ReachesInternet: f.InternetToExits(), Unknowns: f.NotKnows,
			Fields: []api.ConnectorField{}}
		x.Limit.ReadingKb, x.Limit.MinIntervalS = f.Limit.ReadingKb, f.Limit.MinS
		for _, q := range f.Recognizes {
			x.Recognizes = append(x.Recognizes, struct {
				Brand string `json:"brand"`
				Model string `json:"model"`
			}{Brand: q.Brand, Model: q.Model})
		}
		if x.Recognizes == nil {
			x.Recognizes = []struct {
				Brand string `json:"brand"`
				Model string `json:"model"`
			}{}
		}
		for _, c := range f.Fields() {
			k := connector.FieldKey(c.Name) // nombre es la clave técnica; lo que se enseña es la etiqueta
			x.Fields = append(x.Fields, api.ConnectorField{Name: c.Name, Label: connector.Label(k), Type: api.ConnectorFieldType(c.Type), Optional: c.Optional,
				Texts: inAPI(texts.Texts{"label": texts.T(k)})})
		}
		x.Secrets = make([]struct {
			Label    string     `json:"label"`
			Name     string     `json:"name"`
			Optional bool       `json:"optional"`
			Texts    *api.Texts `json:"texts,omitempty"`
		}, len(f.ReadingSecrets()))
		for i, c := range f.ReadingSecrets() {
			k := connector.SecretKey(c.Name)
			x.Secrets[i].Label, x.Secrets[i].Name, x.Secrets[i].Optional, x.Secrets[i].Texts = connector.Label(k), c.Name, c.Optional, inAPI(texts.Texts{"label": texts.T(k)})
		}
		t := texts.Texts{}
		for i := range f.NotKnows {
			t = t.Con(fmt.Sprint("unknowns.", i), texts.T("connector.unknowns."+textKey(f.ID)+"."+fmt.Sprint(i)))
		}
		x.Texts = inAPI(t)
		r = append(r, x)
	}
	return r, nil
}

// bloques guardados. La primera vez (sin archivo) se migran los que había en recolector.json, una sola vez y a la bitácora; sin
// recolector no se puede saber cuáles eran y no se escribe nada (antes de escribir un bloque, eso es un 409).
func (s *Server) blocks(ctx context.Context) (map[string]connector.Block, error) {
	b, there, err := connector.ReadBlocks(s.blocksPath())
	if err != nil || there {
		return b, err
	}
	var h map[string]map[string]any
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if err := s.Collector.Request(c, "GET", "/connectors/legacy", nil, &h); err != nil {
		return nil, fault.Conflict("collector", "El recolector no contesta").T("error.collector.not_answering")
	}
	now := s.c.Now().UTC()
	var ids, outside []string
	for _, id := range slices.Sorted(maps.Keys(h)) {
		f, err := readingToken(id)
		if err != nil {
			continue
		}
		x := connector.Block{Fields: h[id], Changed: now, Who: "migration"}
		if err := f.Validate(h[id], nil); err != nil { // se guarda tal cual, marcado: el recolector no lo arma y su rearme dice fallo
			x.Dropped = "No pasó la migración: " + fault.From(err).Message + "; vuelve a ponerlo"
			outside = append(outside, id+" ("+fault.From(err).Message+")")
		} else {
			ids = append(ids, id)
		}
		b[id] = x
	}
	if err := connector.WriteBlocks(s.blocksPath(), b); err != nil {
		return nil, err
	}
	d := "de recolector.json a ajustes/conectores.json: " + cmp.Or(strings.Join(ids, ", "), "none")
	if len(outside) > 0 {
		d += "; descartados: " + strings.Join(outside, ", ")
	}
	return b, s.Book.Append(ctx, auditlog.AuditEntry{Who: "core", Since: "core", What: "conectores migrados", OK: true, Detail: d})
}

// MigrarConectores, al arrancar y hasta que se pueda: los bloques de recolector.json pasan a ajustes/conectores.json.
func (s *Server) MigrateConnectors(ctx context.Context) error {
	muBlocks.Lock()
	defer muBlocks.Unlock()
	_, err := s.blocks(ctx)
	return err
}

// estadosRecolector y los secretos puestos; sin recolector, nada (rearme pendiente, secretos sin saber).
func (s *Server) collectorStates(ctx context.Context) (map[string]collector.ConnectorState, bool) {
	var l []collector.ConnectorState
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if s.Collector.Request(c, "GET", "/connectors", nil, &l) != nil {
		return nil, false
	}
	r := map[string]collector.ConnectorState{}
	for _, e := range l {
		r[e.ID] = e
	}
	return r, true
}

func (s *Server) assigned(ctx context.Context) map[string]bool {
	var p map[string]bool
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if s.Collector.Request(c, "GET", "/connectors/secrets", nil, &p) != nil {
		return nil
	}
	return p
}

// rearme: al_dia si el recolector lo armó con el bloque guardado (o, sin bloque, sin bloque); fallo si con ese no se pudo armar.
func reload(b *connector.Block, e collector.ConnectorState, there bool) api.Reload {
	r := api.Reload{State: "pending"}
	if b != nil {
		r.Changed = &b.Changed
	}
	if b != nil && b.Dropped != "" {
		r.State, r.Error = "failed", &b.Dropped
		return r
	}
	same := b == nil && e.Block == nil || b != nil && e.Block != nil && e.Block.Equal(b.Changed)
	if !there || !same || e.Armed == nil {
		return r
	}
	r.State, r.Armed = "up_to_date", e.Armed
	if e.Failed != "" {
		r.State, r.Error = "failed", &e.Failed
	}
	return r
}

func apiBlock(f connector.Token, b connector.Block, e collector.ConnectorState, there bool, assigned map[string]bool) api.ConnectorBlock {
	x := api.ConnectorBlock{Id: f.ID, Fields: b.Fields, Changed: b.Changed, Who: b.Who, Secrets: map[string]bool{}, Reload: reload(&b, e, there)}
	if x.Fields == nil {
		x.Fields = map[string]any{}
	}
	if assigned != nil {
		for _, c := range f.ReadingSecrets() {
			x.Secrets[c.Name] = assigned[c.Name]
		}
		for n, v := range assigned { // los de los demás switches
			if f.SecretHas(n) {
				x.Secrets[n] = v
			}
		}
	}
	return x
}

func (s *Server) ConnectorBlocks(ctx context.Context, _ api.ConnectorBlocksRequestObject) (api.ConnectorBlocksResponseObject, error) {
	muBlocks.Lock()
	b, err := s.blocks(ctx)
	muBlocks.Unlock()
	if err != nil {
		b = map[string]connector.Block{} // sin migrar todavía: no hay bloques que enseñar
	}
	states, there := s.collectorStates(ctx)
	p := s.assigned(ctx)
	r := api.ConnectorBlocks200JSONResponse{}
	for _, f := range connector.List() {
		if x, ok := b[f.ID]; ok {
			r = append(r, apiBlock(f, x, states[f.ID], there, p))
		}
	}
	return r, nil
}

// guardarBloques sin estados a medias: primero conectores.json; luego los secretos, y si el recolector no los toma, vuelve el archivo
// de antes (409). Si el archivo no se puede escribir, los secretos ni se mandan.
func (s *Server) saveBlocks(ctx context.Context, newer, old map[string]connector.Block, sec map[string]*string) error {
	if err := connector.WriteBlocks(s.blocksPath(), newer); err != nil {
		return err
	}
	if err := s.sendSecrets(ctx, sec); err != nil {
		return errors.Join(err, connector.WriteBlocks(s.blocksPath(), old))
	}
	return nil
}

// mandarSecretos al recolector; sin él, 409 y no se cambia nada.
func (s *Server) sendSecrets(ctx context.Context, c map[string]*string) error {
	if len(c) == 0 {
		return nil
	}
	if err := s.Collector.Request(ctx, "PUT", "/connectors/secrets", c, nil); err != nil {
		return fault.Conflict("collector", "No se pudo guardar la contraseña").T("error.collector.secret")
	}
	return nil
}

func noNull(m map[string]any) map[string]any {
	r := map[string]any{}
	for k, v := range m {
		if v != nil {
			r[k] = v
		}
	}
	return r
}

func (s *Server) SetConnectorBlock(ctx context.Context, q api.SetConnectorBlockRequestObject) (api.SetConnectorBlockResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secrets != nil {
		sec = *q.Body.Secrets
	}
	if err := f.Validate(q.Body.Fields, sec); err != nil {
		return nil, err
	}
	muBlocks.Lock()
	defer muBlocks.Unlock()
	b, err := s.blocks(ctx)
	if err != nil {
		return nil, err
	}
	a := s.actor(ctx)
	x := connector.Block{Fields: noNull(q.Body.Fields), Changed: s.c.Now().UTC(), Who: a.Who}
	old := maps.Clone(b)
	b[f.ID] = x
	if err := s.saveBlocks(ctx, b, old, sec); err != nil {
		return nil, err
	}
	var d []string // solo nombres
	for _, n := range slices.Sorted(maps.Keys(x.Fields)) {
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
	if err := s.Book.Append(ctx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "bloque de conector", Object: &id, OK: true, Detail: strings.Join(d, ", ")}); err != nil {
		return nil, err
	}
	states, there := s.collectorStates(ctx)
	return api.SetConnectorBlock200JSONResponse(apiBlock(f, x, states[f.ID], there, s.assigned(ctx))), nil
}

// QuitarBloqueConector con sus secretos, salvo los que usa otro conector que sigue con bloque (MQTT de pc y agente).
func (s *Server) RemoveConnectorBlock(ctx context.Context, q api.RemoveConnectorBlockRequestObject) (api.RemoveConnectorBlockResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	muBlocks.Lock()
	defer muBlocks.Unlock()
	b, err := s.blocks(ctx)
	if err != nil {
		return nil, err
	}
	if _, there := b[f.ID]; !there {
		return api.RemoveConnectorBlock204Response{}, nil
	}
	old := maps.Clone(b)
	delete(b, f.ID)
	remove := map[string]*string{}
	for _, c := range f.ReadingSecrets() {
		used := false
		for id := range b {
			if o, _ := connector.From(id); o.SecretHas(c.Name) {
				used = true
			}
		}
		if !used {
			remove[c.Name] = nil
		}
	}
	if err := s.saveBlocks(ctx, b, old, remove); err != nil {
		return nil, err
	}
	a, id := s.actor(ctx), f.ID
	return api.RemoveConnectorBlock204Response{}, s.Book.Append(ctx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "quitar bloque de conector", Object: &id, OK: true})
}

func (s *Server) TestConnector(ctx context.Context, q api.TestConnectorRequestObject) (api.TestConnectorResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secrets != nil {
		sec = *q.Body.Secrets
	}
	if err := f.Validate(q.Body.Fields, sec); err != nil {
		return nil, err
	}
	if sec, err = s.testSecrets(ctx, f, q.Body.Fields, sec); err != nil {
		return nil, err
	}
	c, end := context.WithTimeout(ctx, testWait)
	defer end()
	var p collector.Test
	if err := s.Collector.Request(c, "POST", "/connectors/"+f.ID+"/test", map[string]any{"fields": noNull(q.Body.Fields), "secrets": sec}, &p); err != nil {
		return nil, noCollector(err)
	}
	r := api.TestConnector200JSONResponse{Ok: p.OK, DurationMs: p.DurationMs, Error: p.Error}
	r.Read = make([]struct {
		Count   *int    `json:"count"`
		Source  string  `json:"source"`
		Version *string `json:"version"`
	}, len(p.Read))
	for i, l := range p.Read {
		r.Read[i].Count, r.Read[i].Source, r.Read[i].Version = l.Count, l.Source, l.Version
	}
	if p.Time {
		r.Texts = inAPI(texts.Texts{"error": texts.T("error.connector.test_timeout")})
	}
	return r, nil
}

// secretosDePrueba: con el destino del bloque guardado, los que no vienen se toman de lo guardado. Con otro destino, nunca: los
// obligatorios tienen que venir (si no, 400 sin abrir nada) y los demás guardados se mandan nulos, para que el recolector no los use.
// Así una prueba no puede llevar las contraseñas guardadas a otro equipo.
func (s *Server) testSecrets(ctx context.Context, f connector.Token, fields map[string]any, sec map[string]*string) (map[string]*string, error) {
	b, _, _ := connector.ReadBlocks(s.blocksPath())
	if g, there := b[f.ID]; there && f.SameDestination(g.Fields, fields) {
		return sec, nil
	}
	r := maps.Clone(sec)
	if r == nil {
		r = map[string]*string{}
	}
	var lacking []string
	for _, x := range f.ReadingSecrets() {
		if _, comes := r[x.Name]; !comes {
			if !x.Optional {
				lacking = append(lacking, x.Name)
			}
			r[x.Name] = nil
		}
	}
	if len(lacking) > 0 {
		l := strings.Join(lacking, ", ")
		return nil, fault.Invalid("other_destination", "Con otro destino, escribe sus secretos para probar (%s): los guardados solo van adonde ya iban", l).
			T("error.connector.other_destination", "secrets", l)
	}
	for n := range s.assigned(ctx) { // los de los demás switches
		if _, comes := r[n]; !comes && f.SecretHas(n) {
			r[n] = nil
		}
	}
	return r, nil
}
