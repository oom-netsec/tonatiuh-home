package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/modules/home"
)

// 0.2: los conectores en marcha. Cada vuelta (revisar) relee ajustes/conectores.json, los secretos guardados y lo contestado sobre
// velocidad, y rearma solo el conector cuya configuración cambió; los demás siguen leyendo sin enterarse.
type running struct {
	log    *slog.Logger
	base   map[string]any // recolector.json
	c0     config
	file   map[string]logging.Secret // el archivo de secretos de la instalación (o de antes de 0.2)
	saved  collector.Saved
	store  home.Store
	engine *collector.Engine
	blocks string // ajustes/conectores.json; vacío sin carpeta de ajustes

	hung atomic.Int32 // lecturas de prueba que siguen vivas (un módulo que no respeta ctx)

	mu         sync.Mutex
	states     map[string]collector.ConnectorState
	signatures map[string]string
	ewc        *cisco.EWC
	cover      func(context.Context) ([]byte, error)
}

func newInRunning(log *slog.Logger, rpath string, file map[string]logging.Secret, m *collector.Engine) (*running, error) {
	v := &running{log: log, file: file, engine: m, states: map[string]collector.ConnectorState{}, signatures: map[string]string{}}
	if err := bootstrap.ReadConfig(rpath, &v.c0); err != nil {
		return nil, err
	}
	d, _ := os.ReadFile(rpath)
	if err := json.Unmarshal(d, &v.base); err != nil {
		return nil, err
	}
	v.store, v.saved = home.Store{Folder: v.c0.Store}, collector.Saved{Folder: v.c0.Store}
	if v.c0.Settings != "" {
		v.blocks = filepath.Join(filepath.Dir(v.c0.Settings), connector.BlocksFile)
	}
	return v, nil
}

func (v *running) readBlocks() (map[string]connector.Block, bool, error) {
	if v.blocks == "" {
		return map[string]connector.Block{}, false, nil
	}
	return connector.ReadBlocks(v.blocks)
}

// configDe un conector: recolector.json con su bloque encima (migrado) y, como mapa, para el hash.
func (v *running) configOf(f connector.Token, fields map[string]any, migrated bool) (config, map[string]any) {
	m := f.Mix(v.base, fields, migrated)
	var c config
	j, _ := json.Marshal(m)
	_ = json.Unmarshal(j, &c)
	return c, m
}

// revisar y rearmar lo que cambió. Un archivo a medias o un secreto que no se descifra no apaga nada: se queda lo de antes.
func (v *running) review() {
	blocks, migrated, err := v.readBlocks()
	if err != nil {
		v.log.Warn("los bloques de los conectores no se pueden leer: se queda lo de antes", "error", err)
		return
	}
	s, err := v.saved.Merge(v.file)
	if err != nil {
		v.log.Warn("los secretos guardados no se pueden leer: se queda lo de antes", "error", err)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, id := range order {
		f, _ := connector.De(id)
		var fields map[string]any
		var changed *time.Time
		if b, there := blocks[id]; there && b.Dropped == "" { // uno descartado al migrar no se arma
			fields, changed = b.Fields, &b.Changed
			if fields == nil {
				fields = map[string]any{}
			}
		}
		if id == "tapo" { // arma el módulo de todas las cámaras
			fields, changed = camerasOf(blocks)
		}
		c, m := v.configOf(f, fields, migrated)
		h := sha256.New()
		_ = json.NewEncoder(h).Encode([]any{f.Its(m), changed, v.signatures[share[id]]})
		for _, n := range slices.Sorted(maps.Keys(s)) {
			if f.SecretHas(n) {
				fmt.Fprintf(h, "%s=%s\n", n, s[n].Value())
			}
		}
		if id == "velocidad" {
			yes, said := saidSpeed(c)
			fmt.Fprint(h, yes, said)
		}
		signing := hex.EncodeToString(h.Sum(nil))
		if signing == v.signatures[id] {
			continue
		}
		var x exits
		mods, e := buildOne(v.log, id, c, s, v.store, &x, v.states)
		if builders[id].build != nil && !v.engine.Build(id, mods) {
			return // el motor todavía no corre: la siguiente vuelta
		}
		now := time.Now().UTC()
		e.Block, e.Armed = changed, &now
		switch id {
		case "cisco-ewc":
			v.ewc = x.ewc
		case "bambu":
			v.cover = x.cover
		}
		v.states[id], v.signatures[id] = e, signing
	}
}

// Estados en el orden del contrato, con la entrega más grande de cada uno.
func (v *running) States() []collector.ConnectorState {
	v.mu.Lock()
	defer v.mu.Unlock()
	var r []collector.ConnectorState
	for _, id := range order {
		e, there := v.states[id]
		if !there {
			continue
		}
		if k, ok := v.engine.LargestKb(id); ok {
			d, _ := v.engine.LargestSince(id)
			e.LargestKb, e.LargestKbSince = &k, &d
		}
		r = append(r, e)
	}
	return r
}

func (v *running) Set() map[string]bool {
	s, err := v.saved.Merge(v.file)
	r := map[string]bool{}
	if err != nil {
		return r
	}
	for n, x := range s {
		if x.Value() != "" {
			r[n] = true
		}
	}
	return r
}

func (v *running) ChangeSecrets(c map[string]*string) error { return v.saved.Change(c) }

func (v *running) Legacy() map[string]map[string]any { return connector.Legacy(v.base) }

func (v *running) configEWC(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	e := v.ewc
	v.mu.Unlock()
	if e == nil {
		return nil, errNoEWC
	}
	return e.Config(ctx)
}

var errNoEWC = fault.NotAvailable("recolector", "El EWC no está configurado").T("error.recolector.ewc")

func (v *running) fetchCover(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	p := v.cover
	v.mu.Unlock()
	if p == nil {
		return nil, errNoCover
	}
	return p(ctx)
}

var errNoCover = fault.NotAvailable("bambu", "La impresora 3D no está configurada").T("error.bambu.sin_configurar")

// esperaPrueba: lo más que tarda probar un bloque.
var testWait = 30 * time.Second

// Probar una lectura con el bloque propuesto, sin guardar nada: los secretos que no vienen son los guardados. Lo que dice nunca trae
// un secreto (como el error de un conector).
func (v *running) RunTest(ctx context.Context, id string, fields map[string]any, secrets map[string]*string) (p collector.Test) {
	start := time.Now()
	p.Read = []collector.Read{}
	defer func() { p.DurationMs = int(time.Since(start) / time.Millisecond) }()
	bad := func(m string) collector.Test { p.Error = &m; return p }
	if v.hung.Load() > 0 { // una lectura que no respetó el tope sigue viva: no se lanza otra encima
		return bad("una prueba anterior sigue colgada: espera a que termine")
	}
	f, there := connector.De(id)
	if !there || !f.FromReading() {
		return bad("no hay un conector de lectura con ese nombre")
	}
	s, err := v.saved.Merge(v.file)
	if err != nil {
		return bad("los secretos guardados no se pueden leer")
	}
	for n, x := range secrets {
		if x == nil {
			delete(s, n)
		} else {
			s[n] = logging.Secret(*x)
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	c, m := v.configOf(f, fields, true)
	assigned := map[string]bool{}
	for n, x := range s {
		assigned[n] = x.Value() != ""
	}
	if missing := f.Missing(m, assigned); len(missing) > 0 {
		return bad(lacking(missing))
	}
	who := id
	if builders[id].build == nil {
		who = share[id]
	}
	a := builders[who]
	if !a.present(c) {
		return bad("con este bloque queda apagado")
	}
	var x exits
	mods, err := buildSafe(a, v.log, c, s, v.store, &x)
	if err != nil {
		return bad(err.Error())
	}
	ctx, end := context.WithTimeout(ctx, testWait)
	defer end()
	views := map[string]bool{}
	for _, mod := range mods {
		if views[mod.Source] {
			continue
		}
		views[mod.Source] = true
		data, err := v.readA(ctx, mod)
		if ctx.Err() != nil {
			p.Time = true
			return bad("La prueba tardó más de 30 s")
		}
		if err != nil {
			return bad(err.Error())
		}
		j, _ := json.Marshal(data)
		if f.Limit.ReadingKb > 0 && len(j) > f.Limit.ReadingKb*1024 {
			return bad(fmt.Sprintf("lectura de %d KB, tope %d", (len(j)+1023)/1024, f.Limit.ReadingKb))
		}
		n, view := count(data)
		p.Read = append(p.Read, collector.Read{Source: mod.Source, Count: n, Version: view})
	}
	p.OK = true
	return p
}

// leerUna vez un módulo: Leer, o Correr hasta su primera entrega. Un pánico es un error; colgado, lo corta ctx.
func (v *running) readA(ctx context.Context, m collector.Module) (any, error) {
	type wasRead struct {
		data any
		err  error
	}
	r := make(chan wasRead, 1)
	ctx, end := context.WithCancel(ctx)
	defer end()
	v.hung.Add(1)
	go func() {
		defer v.hung.Add(-1)
		defer func() {
			if x := recover(); x != nil {
				select { // puede que ya haya entregado
				case r <- wasRead{err: fmt.Errorf("error interno del módulo: %v", x)}:
				default:
				}
			}
		}()
		if m.Read != nil {
			d, err := m.Read(ctx, v.engine.Orders())
			r <- wasRead{d, err}
			return
		}
		var one sync.Once
		err := m.Run(ctx, v.engine.Orders, func(d any, err error) { one.Do(func() { r <- wasRead{d, err} }) })
		one.Do(func() { r <- wasRead{nil, err} })
	}()
	select {
	case x := <-r:
		return x.data, x.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// contar lo leído: si es una lista, cuántos; si es un objeto, su lista más larga. version: la que diga el objeto (version o firmware).
// shortcut: cada fuente tiene su forma y esto adivina; si una prueba necesita decir algo preciso, que el módulo lo diga.
func count(data any) (n *int, version *string) {
	var x any
	j, _ := json.Marshal(data)
	_ = json.Unmarshal(j, &x)
	switch v := x.(type) {
	case []any:
		k := len(v)
		return &k, nil
	case map[string]any:
		for _, c := range []string{"version", "firmware"} {
			if s, ok := v[c].(string); ok && s != "" {
				version = &s
				break
			}
		}
		for _, and := range v {
			if l, ok := and.([]any); ok && (n == nil || len(l) > *n) {
				k := len(l)
				n = &k
			}
		}
	}
	return n, version
}

// camarasDe: el bloque con que se arma el módulo de cámaras: las fuentesCamaras de todos los conectores de cámaras con bloque (tapo y
// dahua la piden; onvif y rtsp no tienen campos) y el cambio más reciente. Sin ninguno, nil: sin bloque.
func camerasOf(blocks map[string]connector.Block) (map[string]any, *time.Time) {
	var fields map[string]any
	var changed *time.Time
	for _, id := range []string{"tapo", "dahua", "onvif", "rtsp"} {
		b, there := blocks[id]
		if !there || b.Dropped != "" {
			continue
		}
		if fields == nil {
			fields = map[string]any{}
		}
		if changed == nil || b.Changed.After(*changed) {
			c := b.Changed
			changed = &c
		}
		if f, ok := b.Fields["fuentesCamaras"].(map[string]any); ok {
			all, _ := fields["fuentesCamaras"].(map[string]any)
			if all == nil {
				all = map[string]any{}
				fields["fuentesCamaras"] = all
			}
			for k, v := range f {
				all[k] = v
			}
		}
	}
	return fields, changed
}
