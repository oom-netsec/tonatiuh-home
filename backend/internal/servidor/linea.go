package servidor

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
)

const (
	ventanaLinea = 30 * 24 * time.Hour  // por vuelta: descomprimir syslog cuesta
	fondoLinea   = 183 * 24 * time.Hour // más atrás no hay syslog ni con qué comparar
	topeLinea    = 4 * time.Second      // lo que una petición descomprime de syslog; lo que falte, en la siguiente
	margenLinea  = time.Hour            // alrededor de la ventana, para unir lo que está en su orilla
)

var equiposLinea = []string{"switch", "ewc"}

var tiposLinea = []string{"accion", "plan", "sesion", "renglones", "guardado", "inventario", "efecto", "version"}

// configs recuerda los avisos de configuración de cada día ya cerrado: un mes de syslog no se vuelve a descomprimir.
type configs struct {
	mu   sync.Mutex
	dias map[string][]informes.CambioConfig
}

// entre dos momentos, en orden. Lee del día más nuevo al más viejo hasta el tope; desde cuándo quedó leído todo.
func (c *configs) entre(ctx context.Context, carpeta string, desde, hasta, ahora, tope time.Time) (l []informes.CambioConfig, leido time.Time, err error) {
	c.mu.Lock() // una lectura a la vez: las demás aprovechan lo leído
	defer c.mu.Unlock()
	if c.dias == nil {
		c.dias = map[string][]informes.CambioConfig{}
	}
	dia := time.Date(hasta.Year(), hasta.Month(), hasta.Day(), 0, 0, 0, 0, hasta.Location())
	leido = hasta
	for leyo := false; !dia.AddDate(0, 0, 1).Before(desde); dia = dia.AddDate(0, 0, -1) {
		k, cerrado := dia.Format("2006-01-02"), dia.AddDate(0, 0, 1).Add(margenLinea).Before(ahora)
		x, hay := c.dias[k]
		if !hay {
			if leyo && time.Now().After(tope) {
				break
			}
			leyo = true
			ms, err := syslogred.Entre(ctx, carpeta, dia, dia.AddDate(0, 0, 1).Add(-time.Nanosecond), informes.PatronConfig)
			if err != nil {
				return nil, leido, err
			}
			x = informes.CambiosConfig(ms)
			if cerrado {
				c.dias[k] = x
			}
		}
		for _, y := range x {
			if !y.Cuando.Before(desde) && !y.Cuando.After(hasta) {
				l = append(l, y)
			}
		}
		leido = dia
	}
	if len(c.dias) > 2*183 {
		clear(c.dias)
	}
	slices.Reverse(l)
	if leido.Before(desde) {
		leido = desde
	}
	return l, leido, nil
}

// tramo de la línea: todo lo que se sabe entre dos momentos. Se recuerda un rato: lo piden varias pantallas y cada filtro.
func (s *Servidor) tramo(ctx context.Context, ini, fin, tope time.Time) ([]linea.Cambio, error) {
	k := "linea " + strconv.FormatInt(ini.Unix(), 10) + " " + strconv.FormatInt(fin.Unix(), 10)
	return recordar(&s.memo, k, 15*time.Second, func() ([]linea.Cambio, error) {
		ctx := context.WithoutCancel(ctx)
		var f linea.Fuentes
		desde, hasta := ini.Add(-margenLinea), fin.Add(margenLinea)
		suelo := s.c.Ahora().Add(-fondoLinea)
		for _, e := range equiposLinea {
			// para un cambio de la ventana puede hacer falta el respaldo que sigue
			cs, _, err := s.Respaldos.Cambios(ctx, e, ini, s.c.Ahora().Add(margenLinea))
			if err != nil {
				return nil, err
			}
			for i, c := range cs {
				if c.AntesTomado.Before(desde) && c.Antes != "" && i == 0 { // y lo que pasó desde el anterior
					desde = c.AntesTomado
				}
				f.Respaldos = append(f.Respaldos, linea.Respaldo{Equipo: e, ID: c.ID, Tomado: c.Tomado, Antes: c.Antes, Igual: c.AntesTomado, Bloques: c.Bloques})
				if c.Tomado.After(fin) { // con el primero de después basta
					if c.Tomado.After(hasta) {
						hasta = c.Tomado.Add(margenLinea) // quien seguía dentro de «conf t» sale después
					}
					break
				}
			}
		}
		if desde.Before(suelo) {
			desde = suelo
		}
		for _, e := range equiposLinea {
			l, err := s.Libro.De(ctx, "respaldo: tomar", e, desde)
			if err != nil {
				return nil, err
			}
			for _, a := range l {
				t, err := time.Parse(time.RFC3339Nano, a.Cuando)
				if err != nil || !a.OK || !strings.HasPrefix(a.Detalle, "sin cambios desde ") {
					continue
				}
				f.Vistos = append(f.Vistos, linea.Visto{Equipo: e, Cuando: t})
				for i := range f.Respaldos { // seguía como el anterior
					if r := &f.Respaldos[i]; r.Equipo == e && strings.HasSuffix(a.Detalle, " "+r.Antes) && t.Before(r.Tomado) && t.After(r.Igual) {
						r.Igual = t
					}
				}
			}
		}
		var err error
		if f.Acciones, err = s.Acciones.Entre(ctx, desde, hasta); err != nil {
			return nil, err
		}
		if f.Otros, err = s.Bloqueos.Entre(ctx, ini, fin); err != nil {
			return nil, err
		}
		f.Otros = append(f.Otros, s.Software.Entre(ini, fin)...)
		cs, leido, err := s.configs.entre(ctx, s.c.Syslog, desde.In(s.c.Zona), hasta.In(s.c.Zona), s.c.Ahora().In(s.c.Zona), tope)
		if err != nil {
			return nil, err
		}
		f.Pi, f.LeidoDesde = s.pi(), leido
		for _, c := range cs {
			x := linea.Config{Equipo: c.Emisor, Cuando: c.Cuando, Quien: c.Quien, Desde: c.Desde}
			if !slices.Contains(equiposLinea, x.Equipo) {
				continue
			}
			if x.SNMP = c.Quien != nil && *c.Quien == "snmp"; x.Desde != nil && !ipv4(*x.Desde) {
				x.Desde = nil
			}
			f.Configs = append(f.Configs, x)
		}
		rs, err := s.Inventario.RevisionesEntre(ctx, ini, fin)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			f.Revisiones = append(f.Revisiones, linea.Revision{ID: r.ID, Quien: r.Quien, Resumen: r.Resumen, Cuando: r.Cuando})
		}
		es, err := s.Series.Eventos(ctx, series.FiltroEventos{Desde: ini.Add(-margenLinea).Unix(), Hasta: fin.Add(margenLinea).Unix(), Tipos: []string{"puerto", "velocidad", "poe"}, Ascendente: true})
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if strings.HasPrefix(e.Objeto, "Gi") {
				f.Efectos = append(f.Efectos, linea.Efecto{N: e.N, Puerto: e.Objeto, De: o(e.De, "?"), A: o(e.A, "?"), Cuando: fecha(e.TS)})
			}
		}
		l := linea.Unir(f)
		return slices.DeleteFunc(l, func(c linea.Cambio) bool { t := c.Orden(); return t.Before(ini) || !t.Before(fin) }), nil
	})
}

// LineaTiempo: qué cambió, cuándo y quién, del más nuevo al más viejo.
func (s *Servidor) LineaTiempo(ctx context.Context, q api.LineaTiempoRequestObject) (api.LineaTiempoResponseObject, error) {
	p := q.Params
	ahora := s.c.Ahora().UTC().Truncate(time.Minute).Add(time.Minute) // el mismo tramo para quienes piden a la vez
	fin, suelo := ahora, ahora.Add(-fondoLinea)
	if p.Hasta != nil && p.Hasta.Before(fin) {
		fin = p.Hasta.UTC().Add(1) // también lo de ese instante
	}
	if p.Desde != nil && p.Desde.After(suelo) {
		suelo = p.Desde.UTC()
	}
	despues := "" // el último que ya se entregó, de ese mismo momento
	if c := o(p.Cursor, ""); c != "" {
		momento, id, hay := strings.Cut(c, "~")
		n, err := strconv.ParseInt(momento, 10, 64)
		if err != nil || !hay || n <= 0 {
			return nil, fallo.Invalido("cursor", "Cursor inválido").T("error.peticion.cursor")
		}
		t := time.Unix(0, n).UTC()
		if id != "" {
			t = t.Add(1)
		}
		if t.Before(fin) || t.Equal(fin) { // uno de después de «hasta» (o del futuro) no abre lo que se cerró
			fin, despues = t, id
		}
	}
	r := api.LineaTiempo200JSONResponse{Datos: []api.CambioLinea{}, ComparableDesde: ahora}
	r.Opciones.Equipos, r.Opciones.Quienes, r.Opciones.Tipos = equiposLinea, []string{}, tiposLinea
	for _, e := range equiposLinea {
		if _, t, err := s.Respaldos.Cambios(ctx, e, ahora, ahora); err != nil {
			return nil, err
		} else if !t.IsZero() && t.Before(r.ComparableDesde) {
			r.ComparableDesde = t
		}
	}
	limite := o(p.Limite, 100)
	tope := time.Now().Add(topeLinea)
	for n := 0; len(r.Datos) == 0 && fin.After(suelo) && (n == 0 || time.Now().Before(tope)); n++ {
		ini := fin.Add(-ventanaLinea)
		if ini.Before(suelo) {
			ini = suelo
		}
		l, err := s.tramo(ctx, ini, fin, tope)
		if err != nil {
			return nil, err
		}
		for _, c := range l {
			for _, q := range quienes(c) {
				if !slices.Contains(r.Opciones.Quienes, q) {
					r.Opciones.Quienes = append(r.Opciones.Quienes, q)
				}
			}
		}
		for _, c := range l {
			if despues != "" && c.Orden().Add(1).Equal(fin) && c.ID >= despues { // los de ese momento ya entregados
				continue
			}
			if !pasa(c, p) || c.T.Clave == "linea.version.serie" && de(ctx).ses.Rol != sesiones.Admin {
				continue
			}
			x, err := cambioAPI(c)
			if err != nil {
				return nil, err
			}
			if r.Datos = append(r.Datos, x); len(r.Datos) == limite {
				u := strconv.FormatInt(c.Orden().UnixNano(), 10) + "~" + c.ID
				r.Siguiente = &u
				break
			}
		}
		fin, despues = ini, ""
	}
	if r.Siguiente == nil && fin.After(suelo) {
		u := strconv.FormatInt(fin.UnixNano(), 10) + "~"
		r.Siguiente = &u
	}
	slices.Sort(r.Opciones.Quienes)
	return r, nil
}

// quienes: el autor, o quienes pudieron ser.
func quienes(c linea.Cambio) (l []string) {
	if c.Quien != nil {
		l = append(l, *c.Quien)
	}
	for _, x := range c.Candidatos {
		if x.Quien != nil {
			l = append(l, *x.Quien)
		}
	}
	return l
}

// pasa los filtros. Los efectos de puerto, solo si se piden: son muchos y ya van enlazados a su cambio.
func pasa(c linea.Cambio, p api.LineaTiempoParams) bool {
	if p.Equipo != nil && string(*p.Equipo) != c.Equipo || p.Quien != nil && !slices.ContainsFunc(quienes(c), func(q string) bool { return q == *p.Quien }) {
		return false
	}
	if t := string(o(p.Tipo, "")); t != "" && t != c.Tipo || t == "" && c.Tipo == "efecto" {
		return false
	}
	busca := strings.ToLower(strings.TrimSpace(o(p.Q, "")))
	if busca == "" {
		return true
	}
	tiene := func(l ...*string) bool {
		return slices.ContainsFunc(l, func(x *string) bool { return x != nil && strings.Contains(strings.ToLower(*x), busca) })
	}
	if tiene(&c.Que, &c.Puerto, c.Quien, c.Desde) {
		return true
	}
	for _, x := range c.Candidatos {
		if tiene(x.Quien, x.Desde) {
			return true
		}
	}
	for _, b := range c.Bloques {
		if tiene(&b.Nombre) || slices.ContainsFunc(b.Filas, func(f linea.Fila) bool { return tiene(f.A, f.B) }) {
			return true
		}
	}
	return false
}

func cambioAPI(c linea.Cambio) (api.CambioLinea, error) {
	lista := func() []map[string]any { return []map[string]any{} }
	or, ca, bl, no, en := lista(), lista(), lista(), lista(), lista()
	for _, x := range c.Origenes {
		or = append(or, map[string]any{"tipo": x.Tipo, "ref": x.Ref, "cuando": x.Cuando})
	}
	for _, x := range c.Candidatos {
		ca = append(ca, map[string]any{"quien": x.Quien, "desde": x.Desde, "cuando": x.Cuando})
	}
	for _, x := range c.Bloques {
		fs := lista()
		for _, f := range x.Filas {
			fs = append(fs, map[string]any{"t": f.T, "a": f.A, "b": f.B, "na": f.NA, "nb": f.NB})
		}
		bl = append(bl, map[string]any{"bloque": x.Nombre, "filas": fs})
	}
	for _, x := range c.NoSe {
		no = append(no, map[string]any{"campo": x.Campo, "motivo": x.Motivo, "textos": enAPI(textos.Textos{"motivo": x.T})})
	}
	for _, x := range c.Enlazados {
		en = append(en, map[string]any{"cuando": x.Cuando, "tipo": x.Tipo, "puerto": texto(x.Puerto), "texto": x.Texto, "textos": enAPI(textos.Textos{"texto": x.T})})
	}
	return pasar[api.CambioLinea](map[string]any{"id": c.ID, "cuando": c.Cuando.UTC(), "hasta": c.Hasta, "equipo": c.Equipo, "equipoId": texto(c.EquipoID), "carril": c.Carril, "tipo": c.Tipo, "que": c.Que, "quien": c.Quien, "desde": c.Desde, "puerto": texto(c.Puerto),
		"origenes": or, "candidatos": ca, "quedoIgual": c.Igual, "sinComprobar": c.SinComprobar, "bloques": bl, "corta": c.Corta, "respaldoA": texto(c.A), "respaldoB": texto(c.B), "noSeSabe": no, "enlazados": en, "textos": enAPI(textos.Textos{"que": c.T})})
}
