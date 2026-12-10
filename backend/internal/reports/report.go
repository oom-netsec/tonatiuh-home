package reports

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/texts"
)

const (
	maxOutages = 50
	maxPorts   = 10
	maxDevices = 10
	integerPct = 99 // de aquí para arriba, el mes está entero
)

// Cobertura: qué tanto del mes se midió.
type Coverage struct {
	Since  *time.Time  `json:"since"`
	Until  *time.Time  `json:"until"`
	Pct    int         `json:"pct"`
	Reason *string     `json:"reason"`
	Texts  texts.Texts `json:"texts,omitempty"`
}

// Mes del que hay reporte.
type Month struct {
	Month    string    `json:"month"`
	Complete bool      `json:"complete"`
	Since    time.Time `json:"since"`
	Ini, End int64     `json:"-"`
}

// DiaReporte; nulo: no se midió.
type ReportDay struct {
	Date         string   `json:"date"`
	Availability *float64 `json:"availability"`
	NoInternet   *int     `json:"noInternet"`
	DownloadGb   *float64 `json:"downloadGb"`
	UploadGb     *float64 `json:"uploadGb"`
	KWh          *float64 `json:"kwh"`
}

// CaidaReporte de internet.
type ReportOutage struct {
	Start   time.Time `json:"start"`
	Minutes float64   `json:"minutes"`
	From    string    `json:"from"`
}

// PuertoReporte: lo que movió.
type ReportPort struct {
	Port string  `json:"port"`
	Name *string `json:"name"`
	GB   float64 `json:"gb"`
}

// EquipoReporte: cuántas veces se cayó.
type ReportDevice struct {
	Device  string `json:"device"`
	Name    string `json:"name"`
	Outages int    `json:"outages"`
	Minutes int    `json:"minutes"`
}

// Mensual: lo que sale del historial.
type Monthly struct {
	Days                                     []ReportDay
	Internet                                 Period
	Measured                                 bool
	Outages                                  []ReportOutage
	OutagesTotal                             int
	Download, Upload, KWh                    *float64
	Ports                                    []ReportPort
	Devices                                  []ReportDevice
	Provider                                 bool // se midió si fallaba Proveedor
	CInternet, CUsage, CPorts, CKWh, CEvents Coverage
}

// mes de la zona de la casa.
func (b Base) month(t time.Time) (ini, end int64) {
	a, m, _ := t.In(b.Timezone).Date()
	return time.Date(a, m, 1, 0, 0, 0, 0, b.Timezone).Unix(), time.Date(a, m+1, 1, 0, 0, 0, 0, b.Timezone).Unix()
}

// Meses de los que hay datos, del más nuevo.
func (b Base) Months(ctx context.Context) ([]Month, error) {
	h, err := b.S.HoursMetric(ctx, "net.internet", b.now()-series.LengthDays*series.Day, b.now()+1)
	if err != nil {
		return nil, err
	}
	r, seg := []Month{}, map[string]int64{}
	for _, x := range h {
		t := time.Unix(x.TS, 0).In(b.Timezone)
		k := t.Format("2006-01")
		if n := len(r); n == 0 || r[n-1].Month != k {
			ini, end := b.month(t)
			r = append(r, Month{Month: k, Since: t.UTC(), Ini: ini, End: end})
		}
		seg[k] += x.Seconds
	}
	for i := range r {
		r[i].Complete = r[i].End <= b.now() && seg[r[i].Month]*100 >= (r[i].End-r[i].Ini)*integerPct
	}
	slices.Reverse(r)
	return r, nil
}

func (b Base) coverage(m Month, since, until, measured int64, onlyDays int) Coverage {
	c := Coverage{Pct: int(min(100, 100*measured/(m.End-m.Ini)))}
	if until > since {
		d, h := time.Unix(since, 0).UTC(), time.Unix(min(until, m.End), 0).UTC()
		c.Since, c.Until = &d, &h
	}
	says := func(s string, t texts.Text) { c.Reason, c.Texts = &s, texts.Texts{"reason": t} }
	switch {
	case onlyDays > 0 && m.Ini < b.now()-int64(onlyDays)*series.Day:
		says(fmt.Sprintf("De eso solo se guardan %d días", onlyDays), texts.T("report.coverage.pruned", "n", onlyDays))
	case c.Since == nil:
		c.Pct = 0
		says("No se midió en ese mes", texts.T("report.coverage.nothing"))
	case m.End > b.now():
		says("El mes todavía no acaba", texts.T("report.coverage.in_progress"))
	case c.Pct >= integerPct:
	case since > m.Ini+3600:
		says("No se medía desde el principio del mes", texts.T("report.coverage.before"))
	default:
		says("Hubo ratos sin medir", texts.T("report.coverage.gaps"))
	}
	return c
}

func (b Base) fromHours(m Month, h []series.Hour) Coverage {
	var since, until, seg int64
	for i, x := range h {
		if i == 0 {
			since = x.TS
		}
		until = min(x.TS+3600, b.now())
		seg += x.Seconds
	}
	return b.coverage(m, since, until, seg, 0)
}

// Mensual de ese mes. nombre: cómo se llama un puerto; enPuerto: qué equipo está hoy solo en él.
func (b Base) Monthly(ctx context.Context, m Month, name func(string) string, inPort map[string]string) (r Monthly, err error) {
	hours := map[string][]series.Hour{}
	for _, k := range append([]string{"net.usage_download", "net.usage_upload", "sw.poe_w", "sw.cpu", "sw.temperature"}, providerKeys...) {
		if hours[k], err = b.S.HoursMetric(ctx, k, m.Ini, m.End); err != nil {
			return r, err
		}
	}
	outages, err := b.S.Outages(ctx, m.Ini-series.Day)
	if err != nil {
		return r, err
	}
	byDay, total := map[string]accumulated{}, accumulated{map[string]float64{}, map[string]float64{}}
	day := func(ts int64) string { return time.Unix(ts, 0).In(b.Timezone).Format("2006-01-02") }
	for _, k := range providerKeys {
		for _, x := range hours[k] {
			de(byDay, day(x.TS)).more(k, x.Avg, float64(x.Seconds))
		}
	}
	measured := map[string]bool{}
	for _, x := range hours["net.internet"] {
		measured[day(x.TS)] = measured[day(x.TS)] || x.Seconds > 0
	}
	b.outagesByHour(outages, hours, byDay, "2006-01-02")
	sum := func(k string, por float64) (map[string]float64, *float64) {
		d, t := map[string]float64{}, 0.
		for _, x := range hours[k] {
			v := x.Avg * float64(x.Seconds) * por
			d[day(x.TS)] += v
			t += v
		}
		if len(hours[k]) == 0 {
			return d, nil
		}
		t = round(t, 100)
		return d, &t
	}
	const gb, kwh = 1. / 8e9, 1. / 3.6e6
	download, tb := sum("net.usage_download", gb)
	upload, ts := sum("net.usage_upload", gb)
	watts, tw := sum("sw.poe_w", kwh)
	r.Download, r.Upload, r.KWh = tb, ts, tw
	from2 := func(m map[string]float64, k string) *float64 {
		v, there := m[k]
		if !there {
			return nil
		}
		v = round(v, 100)
		return &v
	}
	r.Days = []ReportDay{}
	for t := time.Unix(m.Ini, 0).In(b.Timezone); t.Unix() < m.End; t = t.AddDate(0, 0, 1) {
		k := t.Format("2006-01-02")
		x := ReportDay{Date: k, DownloadGb: from2(download, k), UploadGb: from2(upload, k), KWh: from2(watts, k)}
		if a, there := byDay[k]; there && measured[k] { // solo con una caída importada no se sabe del resto del día
			if p, there := a.period(k); there {
				x.Availability, x.NoInternet = &p.Availability, &p.NoInternet
				for c := range a.seg {
					total.seg[c] += a.seg[c]
				}
				for c := range a.sum {
					total.sum[c] += a.sum[c]
				}
			}
		}
		r.Days = append(r.Days, x)
	}
	r.Internet, r.Measured = total.period(m.Month)
	r.Provider = total.seg["net.provider_outage"] > 0
	r.Outages = []ReportOutage{}
	for _, c := range outages {
		if c.Start >= m.Ini && c.Start < m.End { // solo se guardan las que tuvieron al módem respondiendo
			r.Outages = append(r.Outages, ReportOutage{time.Unix(c.Start, 0).UTC(), round(float64(c.End-c.Start)/60, 10), "provider"})
		}
	}
	slices.SortFunc(r.Outages, func(a, b ReportOutage) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), b.Start.Compare(a.Start))
	})
	r.OutagesTotal = len(r.Outages)
	r.Outages = r.Outages[:min(maxOutages, len(r.Outages))]
	raw := max(m.Ini, b.now()-series.RawDays*series.Day)
	since, until, seg, err := b.S.PortsSpan(ctx, raw, m.End)
	if err != nil {
		return r, err
	}
	sp, err := b.S.PortsSum(ctx, raw, m.End)
	if err != nil {
		return r, err
	}
	r.Ports = []ReportPort{}
	for _, p := range sp[:min(maxPorts, len(sp))] {
		r.Ports = append(r.Ports, ReportPort{p.Port, pointer(name(p.Port)), round(float64(p.Bytes)/1e9, 100)})
	}
	r.CInternet, r.CUsage, r.CKWh = b.fromHours(m, hours["net.internet"]), b.fromHours(m, hours["net.usage_download"]), b.fromHours(m, hours["sw.poe_w"])
	r.CPorts = b.coverage(m, since, until, seg, series.RawDays)
	r.CEvents = r.CInternet // lo que peor se midió: internet, o el switch por lo mejor que se le lee
	sw := b.fromHours(m, hours["sw.poe_w"])
	for _, k := range []string{"sw.cpu", "sw.temperature"} {
		if c := b.fromHours(m, hours[k]); c.Pct > sw.Pct {
			sw = c
		}
	}
	if sw.Pct < r.CEvents.Pct {
		r.CEvents = sw
	}
	r.Devices, err = b.devicesOutages(ctx, m, inPort)
	return r, err
}

func pointer(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// caidasDeEquipos: los enlaces que cayeron, de puertos con un solo equipo, y los fijos que se fueron del Wi-Fi.
// shortcut: un puerto se cuenta a quien hoy está en él; cambiarlo si los equipos se mueven seguido.
func (b Base) devicesOutages(ctx context.Context, m Month, inPort map[string]string) ([]ReportDevice, error) {
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: m.Ini, Until: m.End - 1, Types: []string{"port", "connected", "disconnected"}, Ascending: true})
	if err != nil {
		return nil, err
	}
	fixed, open, por := b.Inv.Fixed(), map[string]int64{}, map[string]*ReportDevice{}
	seg := map[string]int64{}
	closes := func(e, o string, ts int64) {
		if t, there := open[o]; there {
			seg[e] += ts - t
			delete(open, o)
		}
	}
	owner := map[string]string{} // objeto → equipo
	for _, e := range ev {
		id := inPort[e.Object]
		if x := fixed[e.Object]; x != nil {
			id = x.ID
		}
		x := b.Inv.Device(id)
		if x == nil {
			continue
		}
		owner[e.Object] = id
		switch {
		case e.Type == "disconnected", text(e.From) == "up" && text(e.A) == "down":
			if por[id] == nil {
				por[id] = &ReportDevice{Device: id, Name: x.Name}
			}
			por[id].Outages++
			open[e.Object] = e.TS
		case e.Type == "connected", text(e.A) == "up":
			closes(id, e.Object, e.TS)
		}
	}
	for o := range open { // sigue caído
		closes(owner[o], o, min(m.End, b.now()))
	}
	r := []ReportDevice{}
	for id, x := range por {
		x.Minutes = int(math.Round(float64(seg[id]) / 60))
		r = append(r, *x)
	}
	slices.SortFunc(r, func(a, b ReportDevice) int {
		return cmp.Or(cmp.Compare(b.Outages, a.Outages), cmp.Compare(b.Minutes, a.Minutes), cmp.Compare(a.Device, b.Device))
	})
	return r[:min(maxDevices, len(r))], nil
}
