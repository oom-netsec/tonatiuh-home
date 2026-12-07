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

	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/modulos/cisco"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/registro"
)

// 0.2: los conectores en marcha. Cada vuelta (revisar) relee ajustes/conectores.json, los secretos guardados y lo contestado sobre
// velocidad, y rearma solo el conector cuya configuración cambió; los demás siguen leyendo sin enterarse.
type enMarcha struct {
	log       *slog.Logger
	base      map[string]any // recolector.json
	c0        config
	archivo   map[string]registro.Secreto // el archivo de secretos de la instalación (o de antes de 0.2)
	guardados recolector.Guardados
	almacen   casa.Almacen
	motor     *recolector.Motor
	bloques   string // ajustes/conectores.json; vacío sin carpeta de ajustes

	colgadas atomic.Int32 // lecturas de prueba que siguen vivas (un módulo que no respeta ctx)

	mu      sync.Mutex
	estados map[string]recolector.EstadoConector
	firmas  map[string]string
	ewc     *cisco.EWC
	portada func(context.Context) ([]byte, error)
}

func nuevoEnMarcha(log *slog.Logger, ruta string, archivo map[string]registro.Secreto, m *recolector.Motor) (*enMarcha, error) {
	v := &enMarcha{log: log, archivo: archivo, motor: m, estados: map[string]recolector.EstadoConector{}, firmas: map[string]string{}}
	if err := arranque.LeerConfig(ruta, &v.c0); err != nil {
		return nil, err
	}
	d, _ := os.ReadFile(ruta)
	if err := json.Unmarshal(d, &v.base); err != nil {
		return nil, err
	}
	v.almacen, v.guardados = casa.Almacen{Carpeta: v.c0.Almacen}, recolector.Guardados{Carpeta: v.c0.Almacen}
	if v.c0.Ajustes != "" {
		v.bloques = filepath.Join(filepath.Dir(v.c0.Ajustes), conector.ArchivoBloques)
	}
	return v, nil
}

func (v *enMarcha) leerBloques() (map[string]conector.Bloque, bool, error) {
	if v.bloques == "" {
		return map[string]conector.Bloque{}, false, nil
	}
	return conector.LeerBloques(v.bloques)
}

// configDe un conector: recolector.json con su bloque encima (migrado) y, como mapa, para el hash.
func (v *enMarcha) configDe(f conector.Ficha, campos map[string]any, migrado bool) (config, map[string]any) {
	m := f.Mezclar(v.base, campos, migrado)
	var c config
	j, _ := json.Marshal(m)
	_ = json.Unmarshal(j, &c)
	return c, m
}

// revisar y rearmar lo que cambió. Un archivo a medias o un secreto que no se descifra no apaga nada: se queda lo de antes.
func (v *enMarcha) revisar() {
	bloques, migrado, err := v.leerBloques()
	if err != nil {
		v.log.Warn("los bloques de los conectores no se pueden leer: se queda lo de antes", "error", err)
		return
	}
	s, err := v.guardados.Juntar(v.archivo)
	if err != nil {
		v.log.Warn("los secretos guardados no se pueden leer: se queda lo de antes", "error", err)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, id := range orden {
		f, _ := conector.De(id)
		var campos map[string]any
		var cambiado *time.Time
		if b, hay := bloques[id]; hay && b.Descartado == "" { // uno descartado al migrar no se arma
			campos, cambiado = b.Campos, &b.Cambiado
			if campos == nil {
				campos = map[string]any{}
			}
		}
		if id == "tapo" { // arma el módulo de todas las cámaras
			campos, cambiado = camarasDe(bloques)
		}
		c, m := v.configDe(f, campos, migrado)
		h := sha256.New()
		_ = json.NewEncoder(h).Encode([]any{f.Suyo(m), cambiado, v.firmas[comparten[id]]})
		for _, n := range slices.Sorted(maps.Keys(s)) {
			if f.TieneSecreto(n) {
				fmt.Fprintf(h, "%s=%s\n", n, s[n].Valor())
			}
		}
		if id == "velocidad" {
			si, dicho := velocidadDicho(c)
			fmt.Fprint(h, si, dicho)
		}
		firma := hex.EncodeToString(h.Sum(nil))
		if firma == v.firmas[id] {
			continue
		}
		var x salidas
		mods, e := armarUno(v.log, id, c, s, v.almacen, &x, v.estados)
		if armadores[id].armar != nil && !v.motor.Armar(id, mods) {
			return // el motor todavía no corre: la siguiente vuelta
		}
		ahora := time.Now().UTC()
		e.Bloque, e.Armado = cambiado, &ahora
		switch id {
		case "cisco-ewc":
			v.ewc = x.ewc
		case "bambu":
			v.portada = x.portada
		}
		v.estados[id], v.firmas[id] = e, firma
	}
}

// Estados en el orden del contrato, con la entrega más grande de cada uno.
func (v *enMarcha) Estados() []recolector.EstadoConector {
	v.mu.Lock()
	defer v.mu.Unlock()
	var r []recolector.EstadoConector
	for _, id := range orden {
		e, hay := v.estados[id]
		if !hay {
			continue
		}
		if k, ok := v.motor.MayorKb(id); ok {
			d, _ := v.motor.MayorDesde(id)
			e.MayorKb, e.MayorKbDesde = &k, &d
		}
		r = append(r, e)
	}
	return r
}

func (v *enMarcha) Puestos() map[string]bool {
	s, err := v.guardados.Juntar(v.archivo)
	r := map[string]bool{}
	if err != nil {
		return r
	}
	for n, x := range s {
		if x.Valor() != "" {
			r[n] = true
		}
	}
	return r
}

func (v *enMarcha) CambiarSecretos(c map[string]*string) error { return v.guardados.Cambiar(c) }

func (v *enMarcha) Heredados() map[string]map[string]any { return conector.Heredados(v.base) }

func (v *enMarcha) configEWC(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	e := v.ewc
	v.mu.Unlock()
	if e == nil {
		return nil, errSinEWC
	}
	return e.Config(ctx)
}

var errSinEWC = fallo.NoDisponible("recolector", "El EWC no está configurado").T("error.recolector.ewc")

func (v *enMarcha) traerPortada(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	p := v.portada
	v.mu.Unlock()
	if p == nil {
		return nil, errSinPortada
	}
	return p(ctx)
}

var errSinPortada = fallo.NoDisponible("bambu", "La impresora 3D no está configurada").T("error.bambu.sin_configurar")

// esperaPrueba: lo más que tarda probar un bloque.
var esperaPrueba = 30 * time.Second

// Probar una lectura con el bloque propuesto, sin guardar nada: los secretos que no vienen son los guardados. Lo que dice nunca trae
// un secreto (como el error de un conector).
func (v *enMarcha) Probar(ctx context.Context, id string, campos map[string]any, secretos map[string]*string) (p recolector.Prueba) {
	inicio := time.Now()
	p.Leido = []recolector.Leido{}
	defer func() { p.DuracionMs = int(time.Since(inicio) / time.Millisecond) }()
	mal := func(m string) recolector.Prueba { p.Error = &m; return p }
	if v.colgadas.Load() > 0 { // una lectura que no respetó el tope sigue viva: no se lanza otra encima
		return mal("una prueba anterior sigue colgada: espera a que termine")
	}
	f, hay := conector.De(id)
	if !hay || !f.DeLectura() {
		return mal("no hay un conector de lectura con ese nombre")
	}
	s, err := v.guardados.Juntar(v.archivo)
	if err != nil {
		return mal("los secretos guardados no se pueden leer")
	}
	for n, x := range secretos {
		if x == nil {
			delete(s, n)
		} else {
			s[n] = registro.Secreto(*x)
		}
	}
	if campos == nil {
		campos = map[string]any{}
	}
	c, m := v.configDe(f, campos, true)
	puestos := map[string]bool{}
	for n, x := range s {
		puestos[n] = x.Valor() != ""
	}
	if falta := f.Falta(m, puestos); len(falta) > 0 {
		return mal(faltan(falta))
	}
	quien := id
	if armadores[id].armar == nil {
		quien = comparten[id]
	}
	a := armadores[quien]
	if !a.presente(c) {
		return mal("con este bloque queda apagado")
	}
	var x salidas
	mods, err := armarSeguro(a, v.log, c, s, v.almacen, &x)
	if err != nil {
		return mal(err.Error())
	}
	ctx, fin := context.WithTimeout(ctx, esperaPrueba)
	defer fin()
	vistas := map[string]bool{}
	for _, mod := range mods {
		if vistas[mod.Fuente] {
			continue
		}
		vistas[mod.Fuente] = true
		datos, err := v.leerUna(ctx, mod)
		if ctx.Err() != nil {
			p.Tiempo = true
			return mal("La prueba tardó más de 30 s")
		}
		if err != nil {
			return mal(err.Error())
		}
		j, _ := json.Marshal(datos)
		if f.Tope.LecturaKb > 0 && len(j) > f.Tope.LecturaKb*1024 {
			return mal(fmt.Sprintf("lectura de %d KB, tope %d", (len(j)+1023)/1024, f.Tope.LecturaKb))
		}
		n, ver := contar(datos)
		p.Leido = append(p.Leido, recolector.Leido{Fuente: mod.Fuente, Conteo: n, Version: ver})
	}
	p.OK = true
	return p
}

// leerUna vez un módulo: Leer, o Correr hasta su primera entrega. Un pánico es un error; colgado, lo corta ctx.
func (v *enMarcha) leerUna(ctx context.Context, m recolector.Modulo) (any, error) {
	type leido struct {
		datos any
		err   error
	}
	r := make(chan leido, 1)
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	v.colgadas.Add(1)
	go func() {
		defer v.colgadas.Add(-1)
		defer func() {
			if x := recover(); x != nil {
				select { // puede que ya haya entregado
				case r <- leido{err: fmt.Errorf("error interno del módulo: %v", x)}:
				default:
				}
			}
		}()
		if m.Leer != nil {
			d, err := m.Leer(ctx, v.motor.Ordenes())
			r <- leido{d, err}
			return
		}
		var una sync.Once
		err := m.Correr(ctx, v.motor.Ordenes, func(d any, err error) { una.Do(func() { r <- leido{d, err} }) })
		una.Do(func() { r <- leido{nil, err} })
	}()
	select {
	case x := <-r:
		return x.datos, x.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// contar lo leído: si es una lista, cuántos; si es un objeto, su lista más larga. version: la que diga el objeto (version o firmware).
// shortcut: cada fuente tiene su forma y esto adivina; si una prueba necesita decir algo preciso, que el módulo lo diga.
func contar(datos any) (n *int, version *string) {
	var x any
	j, _ := json.Marshal(datos)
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
		for _, y := range v {
			if l, ok := y.([]any); ok && (n == nil || len(l) > *n) {
				k := len(l)
				n = &k
			}
		}
	}
	return n, version
}

// camarasDe: el bloque con que se arma el módulo de cámaras: las fuentesCamaras de todos los conectores de cámaras con bloque (tapo y
// dahua la piden; onvif y rtsp no tienen campos) y el cambio más reciente. Sin ninguno, nil: sin bloque.
func camarasDe(bloques map[string]conector.Bloque) (map[string]any, *time.Time) {
	var campos map[string]any
	var cambiado *time.Time
	for _, id := range []string{"tapo", "dahua", "onvif", "rtsp"} {
		b, hay := bloques[id]
		if !hay || b.Descartado != "" {
			continue
		}
		if campos == nil {
			campos = map[string]any{}
		}
		if cambiado == nil || b.Cambiado.After(*cambiado) {
			c := b.Cambiado
			cambiado = &c
		}
		if f, ok := b.Campos["fuentesCamaras"].(map[string]any); ok {
			todas, _ := campos["fuentesCamaras"].(map[string]any)
			if todas == nil {
				todas = map[string]any{}
				campos["fuentesCamaras"] = todas
			}
			for k, v := range f {
				todas[k] = v
			}
		}
	}
	return campos, cambiado
}
