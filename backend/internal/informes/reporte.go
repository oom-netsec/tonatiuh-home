package informes

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/textos"
)

const (
	maxCaidas  = 50
	maxPuertos = 10
	maxEquipos = 10
	enteroPct  = 99 // de aquí para arriba, el mes está entero
)

// Cobertura: qué tanto del mes se midió.
type Cobertura struct {
	Desde  *time.Time    `json:"desde"`
	Hasta  *time.Time    `json:"hasta"`
	Pct    int           `json:"pct"`
	Motivo *string       `json:"motivo"`
	Textos textos.Textos `json:"textos,omitempty"`
}

// Mes del que hay reporte.
type Mes struct {
	Mes      string    `json:"mes"`
	Completo bool      `json:"completo"`
	Desde    time.Time `json:"desde"`
	Ini, Fin int64     `json:"-"`
}

// DiaReporte; nulo: no se midió.
type DiaReporte struct {
	Fecha          string   `json:"fecha"`
	Disponibilidad *float64 `json:"disponibilidad"`
	SinInternet    *int     `json:"sinInternet"`
	BajadaGb       *float64 `json:"bajadaGb"`
	SubidaGb       *float64 `json:"subidaGb"`
	KWh            *float64 `json:"kwh"`
}

// CaidaReporte de internet.
type CaidaReporte struct {
	Inicio  time.Time `json:"inicio"`
	Minutos float64   `json:"minutos"`
	De      string    `json:"de"`
}

// PuertoReporte: lo que movió.
type PuertoReporte struct {
	Puerto string  `json:"puerto"`
	Nombre *string `json:"nombre"`
	GB     float64 `json:"gb"`
}

// EquipoReporte: cuántas veces se cayó.
type EquipoReporte struct {
	Equipo  string `json:"equipo"`
	Nombre  string `json:"nombre"`
	Caidas  int    `json:"caidas"`
	Minutos int    `json:"minutos"`
}

// Mensual: lo que sale del historial.
type Mensual struct {
	Dias                                          []DiaReporte
	Internet                                      Periodo
	Medido                                        bool
	Caidas                                        []CaidaReporte
	TotalCaidas                                   int
	Bajada, Subida, KWh                           *float64
	Puertos                                       []PuertoReporte
	Equipos                                       []EquipoReporte
	Proveedor                                        bool // se midió si fallaba Proveedor
	CInternet, CConsumo, CPuertos, CKWh, CSucesos Cobertura
}

// mes de la zona de la casa.
func (b Base) mes(t time.Time) (ini, fin int64) {
	a, m, _ := t.In(b.Zona).Date()
	return time.Date(a, m, 1, 0, 0, 0, 0, b.Zona).Unix(), time.Date(a, m+1, 1, 0, 0, 0, 0, b.Zona).Unix()
}

// Meses de los que hay datos, del más nuevo.
func (b Base) Meses(ctx context.Context) ([]Mes, error) {
	h, err := b.S.MetricaHoras(ctx, "net.internet", b.ahora()-series.DiasLargo*series.Dia, b.ahora()+1)
	if err != nil {
		return nil, err
	}
	r, seg := []Mes{}, map[string]int64{}
	for _, x := range h {
		t := time.Unix(x.TS, 0).In(b.Zona)
		k := t.Format("2006-01")
		if n := len(r); n == 0 || r[n-1].Mes != k {
			ini, fin := b.mes(t)
			r = append(r, Mes{Mes: k, Desde: t.UTC(), Ini: ini, Fin: fin})
		}
		seg[k] += x.Segundos
	}
	for i := range r {
		r[i].Completo = r[i].Fin <= b.ahora() && seg[r[i].Mes]*100 >= (r[i].Fin-r[i].Ini)*enteroPct
	}
	slices.Reverse(r)
	return r, nil
}

func (b Base) cobertura(m Mes, desde, hasta, medido int64, soloDias int) Cobertura {
	c := Cobertura{Pct: int(min(100, 100*medido/(m.Fin-m.Ini)))}
	if hasta > desde {
		d, h := time.Unix(desde, 0).UTC(), time.Unix(min(hasta, m.Fin), 0).UTC()
		c.Desde, c.Hasta = &d, &h
	}
	dice := func(s string, t textos.Texto) { c.Motivo, c.Textos = &s, textos.Textos{"motivo": t} }
	switch {
	case soloDias > 0 && m.Ini < b.ahora()-int64(soloDias)*series.Dia:
		dice(fmt.Sprintf("De eso solo se guardan %d días", soloDias), textos.T("reporte.cobertura.podado", "n", soloDias))
	case c.Desde == nil:
		c.Pct = 0
		dice("No se midió en ese mes", textos.T("reporte.cobertura.nada"))
	case m.Fin > b.ahora():
		dice("El mes todavía no acaba", textos.T("reporte.cobertura.en_curso"))
	case c.Pct >= enteroPct:
	case desde > m.Ini+3600:
		dice("No se medía desde el principio del mes", textos.T("reporte.cobertura.antes"))
	default:
		dice("Hubo ratos sin medir", textos.T("reporte.cobertura.huecos"))
	}
	return c
}

func (b Base) deHoras(m Mes, h []series.Hora) Cobertura {
	var desde, hasta, seg int64
	for i, x := range h {
		if i == 0 {
			desde = x.TS
		}
		hasta = min(x.TS+3600, b.ahora())
		seg += x.Segundos
	}
	return b.cobertura(m, desde, hasta, seg, 0)
}

// Mensual de ese mes. nombre: cómo se llama un puerto; enPuerto: qué equipo está hoy solo en él.
func (b Base) Mensual(ctx context.Context, m Mes, nombre func(string) string, enPuerto map[string]string) (r Mensual, err error) {
	horas := map[string][]series.Hora{}
	for _, k := range append([]string{"net.consumo_bajada", "net.consumo_subida", "sw.poe_w", "sw.cpu", "sw.temperatura"}, clavesProveedor...) {
		if horas[k], err = b.S.MetricaHoras(ctx, k, m.Ini, m.Fin); err != nil {
			return r, err
		}
	}
	caidas, err := b.S.Caidas(ctx, m.Ini-series.Dia)
	if err != nil {
		return r, err
	}
	porDia, total := map[string]acumulado{}, acumulado{map[string]float64{}, map[string]float64{}}
	dia := func(ts int64) string { return time.Unix(ts, 0).In(b.Zona).Format("2006-01-02") }
	for _, k := range clavesProveedor {
		for _, x := range horas[k] {
			de(porDia, dia(x.TS)).mas(k, x.Prom, float64(x.Segundos))
		}
	}
	medido := map[string]bool{}
	for _, x := range horas["net.internet"] {
		medido[dia(x.TS)] = medido[dia(x.TS)] || x.Segundos > 0
	}
	b.caidasPorHora(caidas, horas, porDia, "2006-01-02")
	suma := func(k string, por float64) (map[string]float64, *float64) {
		d, t := map[string]float64{}, 0.
		for _, x := range horas[k] {
			v := x.Prom * float64(x.Segundos) * por
			d[dia(x.TS)] += v
			t += v
		}
		if len(horas[k]) == 0 {
			return d, nil
		}
		t = redondo(t, 100)
		return d, &t
	}
	const gb, kwh = 1. / 8e9, 1. / 3.6e6
	bajada, tb := suma("net.consumo_bajada", gb)
	subida, ts := suma("net.consumo_subida", gb)
	watts, tw := suma("sw.poe_w", kwh)
	r.Bajada, r.Subida, r.KWh = tb, ts, tw
	de2 := func(m map[string]float64, k string) *float64 {
		v, hay := m[k]
		if !hay {
			return nil
		}
		v = redondo(v, 100)
		return &v
	}
	r.Dias = []DiaReporte{}
	for t := time.Unix(m.Ini, 0).In(b.Zona); t.Unix() < m.Fin; t = t.AddDate(0, 0, 1) {
		k := t.Format("2006-01-02")
		x := DiaReporte{Fecha: k, BajadaGb: de2(bajada, k), SubidaGb: de2(subida, k), KWh: de2(watts, k)}
		if a, hay := porDia[k]; hay && medido[k] { // solo con una caída importada no se sabe del resto del día
			if p, hay := a.periodo(k); hay {
				x.Disponibilidad, x.SinInternet = &p.Disponibilidad, &p.SinInternet
				for c := range a.seg {
					total.seg[c] += a.seg[c]
				}
				for c := range a.suma {
					total.suma[c] += a.suma[c]
				}
			}
		}
		r.Dias = append(r.Dias, x)
	}
	r.Internet, r.Medido = total.periodo(m.Mes)
	r.Proveedor = total.seg["net.proveedor_falla"] > 0
	r.Caidas = []CaidaReporte{}
	for _, c := range caidas {
		if c.Inicio >= m.Ini && c.Inicio < m.Fin { // solo se guardan las que tuvieron al módem respondiendo
			r.Caidas = append(r.Caidas, CaidaReporte{time.Unix(c.Inicio, 0).UTC(), redondo(float64(c.Fin-c.Inicio)/60, 10), "proveedor"})
		}
	}
	slices.SortFunc(r.Caidas, func(a, b CaidaReporte) int {
		return cmp.Or(cmp.Compare(b.Minutos, a.Minutos), b.Inicio.Compare(a.Inicio))
	})
	r.TotalCaidas = len(r.Caidas)
	r.Caidas = r.Caidas[:min(maxCaidas, len(r.Caidas))]
	crudo := max(m.Ini, b.ahora()-series.DiasCrudo*series.Dia)
	desde, hasta, seg, err := b.S.LapsoPuertos(ctx, crudo, m.Fin)
	if err != nil {
		return r, err
	}
	sp, err := b.S.SumaPuertos(ctx, crudo, m.Fin)
	if err != nil {
		return r, err
	}
	r.Puertos = []PuertoReporte{}
	for _, p := range sp[:min(maxPuertos, len(sp))] {
		r.Puertos = append(r.Puertos, PuertoReporte{p.Puerto, puntero(nombre(p.Puerto)), redondo(float64(p.Bytes)/1e9, 100)})
	}
	r.CInternet, r.CConsumo, r.CKWh = b.deHoras(m, horas["net.internet"]), b.deHoras(m, horas["net.consumo_bajada"]), b.deHoras(m, horas["sw.poe_w"])
	r.CPuertos = b.cobertura(m, desde, hasta, seg, series.DiasCrudo)
	r.CSucesos = r.CInternet // lo que peor se midió: internet, o el switch por lo mejor que se le lee
	sw := b.deHoras(m, horas["sw.poe_w"])
	for _, k := range []string{"sw.cpu", "sw.temperatura"} {
		if c := b.deHoras(m, horas[k]); c.Pct > sw.Pct {
			sw = c
		}
	}
	if sw.Pct < r.CSucesos.Pct {
		r.CSucesos = sw
	}
	r.Equipos, err = b.caidasDeEquipos(ctx, m, enPuerto)
	return r, err
}

func puntero(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// caidasDeEquipos: los enlaces que cayeron, de puertos con un solo equipo, y los fijos que se fueron del Wi-Fi.
// shortcut: un puerto se cuenta a quien hoy está en él; cambiarlo si los equipos se mueven seguido.
func (b Base) caidasDeEquipos(ctx context.Context, m Mes, enPuerto map[string]string) ([]EquipoReporte, error) {
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: m.Ini, Hasta: m.Fin - 1, Tipos: []string{"puerto", "conecta", "desconecta"}, Ascendente: true})
	if err != nil {
		return nil, err
	}
	fijos, abiertas, por := b.Inv.Fijos(), map[string]int64{}, map[string]*EquipoReporte{}
	seg := map[string]int64{}
	cierra := func(e, o string, ts int64) {
		if t, hay := abiertas[o]; hay {
			seg[e] += ts - t
			delete(abiertas, o)
		}
	}
	dueno := map[string]string{} // objeto → equipo
	for _, e := range ev {
		id := enPuerto[e.Objeto]
		if x := fijos[e.Objeto]; x != nil {
			id = x.ID
		}
		x := b.Inv.Equipo(id)
		if x == nil {
			continue
		}
		dueno[e.Objeto] = id
		switch {
		case e.Tipo == "desconecta", texto(e.De) == "arriba" && texto(e.A) == "abajo":
			if por[id] == nil {
				por[id] = &EquipoReporte{Equipo: id, Nombre: x.Nombre}
			}
			por[id].Caidas++
			abiertas[e.Objeto] = e.TS
		case e.Tipo == "conecta", texto(e.A) == "arriba":
			cierra(id, e.Objeto, e.TS)
		}
	}
	for o := range abiertas { // sigue caído
		cierra(dueno[o], o, min(m.Fin, b.ahora()))
	}
	r := []EquipoReporte{}
	for id, x := range por {
		x.Minutos = int(math.Round(float64(seg[id]) / 60))
		r = append(r, *x)
	}
	slices.SortFunc(r, func(a, b EquipoReporte) int {
		return cmp.Or(cmp.Compare(b.Caidas, a.Caidas), cmp.Compare(b.Minutos, a.Minutos), cmp.Compare(a.Equipo, b.Equipo))
	})
	return r[:min(maxEquipos, len(r))], nil
}
