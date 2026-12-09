package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/wifi"
)

func (s *Server) Health(ctx context.Context, _ api.HealthRequestObject) (api.HealthResponseObject, error) {
	l, err := s.findings(ctx)
	if err != nil {
		return nil, err
	}
	r := api.Health200JSONResponse{}
	for _, h := range l {
		r = append(r, api.Finding{Level: api.FindingLevel(h.Level), Rule: h.Rule, Object: h.Object, Device: uidP(h.Device), Port: h.Port, Name: s.name(h.Object, h.Device), What: h.What, Review: h.Review, Texts: inAPI(h.Texts)})
	}
	return r, nil
}

func (s *Server) Incidents(ctx context.Context, q api.IncidentsRequestObject) (api.IncidentsResponseObject, error) {
	l, err := s.incidents(ctx, or(q.Params.Days, 7))
	return api.Incidents200JSONResponse(l), err
}

func (s *Server) Snapshot(ctx context.Context, q api.SnapshotRequestObject) (api.SnapshotResponseObject, error) {
	t, err := time.Parse(time.RFC3339, q.Params.When)
	now := s.c.Now()
	if err != nil || t.After(now.Add(time.Minute)) || !series.HasRawData(t.Unix(), now) {
		return nil, fault.Invalid("cuando", "Un momento de los últimos %d días", series.RawDays).T("error.operacion.cuando", "n", series.RawDays)
	}
	c, when, p, err := s.statusReport().Snapshot(ctx, t.Unix(), s.LiveHub.Snapshot().Ports())
	if err != nil {
		return nil, err
	}
	inv := s.Inventory.Snapshot()
	l := make([]reading.Client, len(c))
	for i, x := range c {
		l[i] = x.Client
	}
	_, an := wifi.Map(inv, l, func(c reading.Client) float64 { return float64(c.RSSI) })
	var cw *time.Time
	if when > 0 {
		cw = pDate(&when)
	}
	pu := []map[string]any{}
	for _, x := range p {
		pu = append(pu, map[string]any{"puerto": x.Port, "descripcion": x.Description, "estado": x.State, "mbps": x.Mbps, "entradaBps": x.In, "salidaBps": x.Out})
	}
	return pass[api.Snapshot200JSONResponse](map[string]any{"cuando": t.UTC(), "cuandoWifi": cw, "clientes": forWall(ctx, s.clients(l)), "puertos": pu, "anillos": rings(inv, an)})
}

func (s *Server) Statistics(ctx context.Context, q api.StatisticsRequestObject) (api.StatisticsResponseObject, error) {
	days := or(q.Params.Days, 7)
	l, err := remember(&s.memo, "estadisticas "+strconv.Itoa(days), time.Minute, func() ([]reports.Day, error) { return s.statusReport().Statistics(context.WithoutCancel(ctx), days) })
	if err != nil {
		return nil, err
	}
	r := []map[string]any{}
	for _, d := range l {
		top := []map[string]any{}
		for _, t := range d.Top {
			top = append(top, map[string]any{"puerto": t.Port, "bytes": t.Bytes})
		}
		r = append(r, map[string]any{"fecha": d.Date, "maxClientes": d.MaxClients, "horaMax": d.MaxHour, "nuevos": d.New, "saltos": d.Jumps, "caidasPuertos": d.PortsOutages, "topPuertos": top, "presenciaMin": d.MinPresence})
	}
	return pass[api.Statistics200JSONResponse](r)
}

func (s *Server) MetricKeys(context.Context, api.MetricKeysRequestObject) (api.MetricKeysResponseObject, error) {
	return api.MetricKeys200JSONResponse(s.Series.Keys()), nil
}

func flot(v float64) *float32 { x := float32(math.Round(v*100) / 100); return &x }

// serie de una clave: cruda hasta 24 h; por hora para más.
func (s *Server) serial(ctx context.Context, keyName string, hours int) (api.Serial, error) {
	unit, there := series.Unit(keyName)
	if !there {
		return api.Serial{}, fault.NotFound("Esa métrica no existe").T("error.operacion.metrica")
	}
	end := s.c.Now().Unix() + 1
	ini := end - int64(hours)*3600
	r := api.Serial{Key: keyName, Unit: unit, PerHour: hours > 24, Colon: []api.Point{}}
	if p, direction, is := series.RatePort(keyName); is {
		since := ini
		if direction == "descartes" {
			since -= discardsWindow
		}
		l, err := s.Series.Port(ctx, p, since, end)
		if err != nil {
			return r, err
		}
		switch direction {
		case "entrada":
			return rates(r, l, func(m series.PortSample) float64 { return float64(m.InBps) }, end), nil
		case "salida":
			return rates(r, l, func(m series.PortSample) float64 { return float64(m.OutBps) }, end), nil
		}
		return discards(r, l, ini, end), nil
	}
	if mac, is := series.SignalClient(keyName); is {
		w, err := s.Series.FromClient(ctx, mac, ini, end)
		l := []series.Segment{}
		for _, t := range w {
			if t.WithSignal() {
				l = append(l, t.Value(float64(t.RSSI)))
			}
		}
		if r.PerHour {
			return byHour(r, l, ini, end), err
		}
		return segments(r, l, ini, end), err
	}
	if r.PerHour {
		l, err := s.Series.HoursMetric(ctx, keyName, ini, end)
		if err != nil {
			return r, err
		}
		c, err := s.Series.Metric(ctx, keyName, rawSince(l, ini, end), end) // las horas que aún no se resumen: de las crudas
		return savedHours(r, l, c, ini, end), err
	}
	l, err := s.Series.Metric(ctx, keyName, ini, end)
	return segments(r, l, ini, end), err
}

// vacio: un punto sin valor, que corta la línea (lo no medido se ve como hueco, también al final del rango).
func empty(ts int64) api.Point { return api.Point{T: date(ts)} }

// desdeCrudas: desde dónde las horas no tienen resumen guardado (resumirHoras solo guarda horas completas): la siguiente a la última
// guardada, y a lo más la hora anterior a la que corre.
func rawSince(l []series.Hour, ini, end int64) int64 {
	d := ini
	if n := len(l); n > 0 {
		d = l[n-1].TS + 3600
	}
	return max(d, (end-1)/3600*3600-3600)
}

// horasGuardadas (MetricaHoras): una hora sin resumen es hueco. Las que aún no se resumen (la que corre) salen de las crudas, como en
// porHora; el hueco final solo si de verdad no se midió.
func savedHours(r api.Serial, l []series.Hour, raw []series.Segment, ini, end int64) api.Serial {
	for i, h := range l {
		if i > 0 && h.TS-l[i-1].TS > 3600 {
			r.Colon = append(r.Colon, empty(l[i-1].TS+3600))
		}
		r.Colon = append(r.Colon, api.Point{T: date(h.TS), V: flot(h.Avg), Min: flot(h.Min), Max: flot(h.Max)})
	}
	if len(l) == 0 && len(raw) == 0 {
		return r
	}
	if n := len(l); n > 0 && len(raw) > 0 && raw[0].Since >= l[n-1].TS+2*3600 { // un apagón que «resumir» aún no vio: hueco, no línea
		r.Colon = append(r.Colon, empty(l[n-1].TS+3600))
	}
	return byHour(r, raw, rawSince(l, ini, end), end)
}

// tramos: uno son dos puntos; un hueco se ve como hueco, no como línea, también el del final del rango.
func segments(r api.Serial, l []series.Segment, ini, end int64) api.Serial {
	for i, t := range l {
		if i > 0 && t.Since-l[i-1].Until > 3*series.EveryReading {
			r.Colon = append(r.Colon, api.Point{T: date(l[i-1].Until + series.EveryReading)})
		}
		r.Colon = append(r.Colon, api.Point{T: date(max(t.Since, ini)), V: flot(t.V)})
		if t.Until > max(t.Since, ini) {
			r.Colon = append(r.Colon, api.Point{T: date(t.Until), V: flot(t.V)})
		}
	}
	if n := len(l); n > 0 && end-l[n-1].Until > 3*series.EveryReading {
		r.Colon = append(r.Colon, empty(l[n-1].Until+series.EveryReading))
	}
	return r
}

// porHora resume tramos que no tienen resumen guardado.
func byHour(r api.Serial, l []series.Segment, ini, end int64) api.Serial {
	for h, i := ini/3600*3600, 0; h < end; h += 3600 {
		for i < len(l) && l[i].Until+series.EveryReading <= h {
			i++
		}
		var sum, seg float64
		mn, mx := math.Inf(1), math.Inf(-1)
		for _, t := range l[i:] {
			if t.Since >= h+3600 {
				break
			}
			if p := float64(t.Weight(h, h+3600)); p > 0 {
				sum, seg, mn, mx = sum+t.V*p, seg+p, min(mn, t.V), max(mx, t.V)
			}
		}
		if seg > 0 {
			r.Colon = append(r.Colon, api.Point{T: date(h), V: flot(sum / seg), Min: flot(mn), Max: flot(mx)})
		} else if n := len(r.Colon); n > 0 && r.Colon[n-1].V != nil { // una hora sin medir: hueco (uno basta para cortar)
			r.Colon = append(r.Colon, empty(h))
		}
	}
	return r
}

// tasas de un puerto; lo no medido (en medio y al final del rango) es hueco.
func rates(r api.Serial, l []series.PortSample, value func(series.PortSample) float64, end int64) api.Serial {
	if !r.PerHour {
		for i, m := range l {
			if i > 0 && m.TS-l[i-1].TS > 3*series.EveryReading {
				r.Colon = append(r.Colon, empty(l[i-1].TS+series.EveryReading))
			}
			r.Colon = append(r.Colon, api.Point{T: date(m.TS), V: flot(value(m))})
		}
		if n := len(l); n > 0 && end-l[n-1].TS > 3*series.EveryReading {
			r.Colon = append(r.Colon, empty(l[n-1].TS+series.EveryReading))
		}
		return r
	}
	var before int64 = -1
	for i := 0; i < len(l); {
		h := l[i].TS / 3600
		if before >= 0 && h-before > 1 {
			r.Colon = append(r.Colon, empty((before+1)*3600))
		}
		before = h
		var sum, seg float64
		mn, mx := math.Inf(1), 0.0
		for ; i < len(l) && l[i].TS/3600 == h; i++ {
			v := value(l[i])
			sum, seg, mn, mx = sum+v*float64(l[i].Seconds), seg+float64(l[i].Seconds), min(mn, v), max(mx, v)
		}
		r.Colon = append(r.Colon, api.Point{T: date(h * 3600), V: flot(sum / seg), Min: flot(mn), Max: flot(mx)})
	}
	if n := len(l); n > 0 && end-l[n-1].TS > 3*series.EveryReading && (before+1)*3600 < end { // la hora recién empezada no es hueco si la última muestra es reciente
		r.Colon = append(r.Colon, empty((before+1)*3600))
	}
	return r
}

const discardsWindow = 900 // s: la misma de hoy (derivative de 15 min en HA)

// descartes por hora: los de los últimos 15 min, llevados a una hora. Lo anterior a ini solo llena la primera ventana.
func discards(r api.Serial, l []series.PortSample, ini, end int64) api.Serial {
	var d, seg int64
	j, byMoment := 0, map[int64]float64{}
	for _, m := range l {
		for d, seg = d+m.Discards, seg+m.Seconds; l[j].TS <= m.TS-discardsWindow; j++ {
			d, seg = d-l[j].Discards, seg-l[j].Seconds
		}
		byMoment[m.TS] = float64(d) * 3600 / float64(max(seg, 1))
	}
	l = l[sort.Search(len(l), func(i int) bool { return l[i].TS >= ini }):]
	return rates(r, l, func(m series.PortSample) float64 { return byMoment[m.TS] }, end)
}

func (s *Server) Metric(ctx context.Context, q api.MetricRequestObject) (api.MetricResponseObject, error) {
	r, err := s.serial(ctx, q.Key, or(q.Params.Hours, 24))
	return api.Metric200JSONResponse(r), err
}

func (s *Server) Internet(ctx context.Context, _ api.InternetRequestObject) (api.InternetResponseObject, error) {
	if s.LiveHub.Snapshot().Internet == nil {
		return nil, noData("del internet", "error.sin_datos.internet")
	}
	r, err := s.InternetNow(ctx)
	return api.Internet200JSONResponse(r), err
}

func (s *Server) Provider(ctx context.Context, _ api.ProviderRequestObject) (api.ProviderResponseObject, error) {
	type two struct{ days, months []reports.Period }
	x, err := remember(&s.memo, "proveedor", time.Minute, func() (d two, err error) {
		d.days, d.months, err = s.statusReport().Provider(context.WithoutCancel(ctx))
		return
	})
	if err != nil {
		return nil, err
	}
	sets := func(l []reports.Period) []api.ProviderPeriod {
		r := []api.ProviderPeriod{}
		for _, p := range l {
			r = append(r, api.ProviderPeriod{Period: p.Name, Minutes: p.Minutes, NoInternet: p.NoInternet, ByProvider: p.ByProvider, AtHome: p.InHome, Availability: float32(p.Availability),
				LatencyMs: f32(p.Latency), DownloadMbps: f32(p.Download), UploadMbps: f32(p.Upload)})
		}
		return r
	}
	return api.Provider200JSONResponse{Name: text(s.settings().Provider), Days: sets(x.days), Months: sets(x.months)}, nil
}

func (s *Server) Power(ctx context.Context, _ api.PowerRequestObject) (api.PowerResponseObject, error) {
	t, hours, l, hs, err := s.statusReport().Power(ctx, s.LiveHub.Snapshot().Ports())
	if err != nil {
		return nil, err
	}
	gaps := []map[string]any{}
	for _, h := range hs {
		gaps = append(gaps, map[string]any{"desde": date(h[0]), "hasta": date(h[1])})
	}
	p := []map[string]any{}
	for _, x := range l {
		p = append(p, map[string]any{"puerto": x.Port, "descripcion": x.Description, "watts": x.Watts, "kwhMes": x.KWhMonth})
	}
	return pass[api.Power200JSONResponse](map[string]any{"watts": t.Watts, "kwhMes": t.KWhMonth, "horas": hours, "huecos": gaps, "puertos": p})
}

func (s *Server) HostHealth(context.Context, api.HostHealthRequestObject) (api.HostHealthResponseObject, error) {
	d := s.LiveHub.Snapshot().Host
	if d == nil {
		return nil, noData("del servidor", "error.sin_datos.host")
	}
	return pass[api.HostHealth200JSONResponse](d)
}

const syslogDays = 14 // por vuelta; el cursor sigue hacia atrás hasta los 6 meses

func (s *Server) Syslog(ctx context.Context, q api.SyslogRequestObject) (api.SyslogResponseObject, error) {
	p := syslogd.Request{Sender: or(q.Params.Sender, ""), MaxSev: or(q.Params.Severity, 6), Limit: or(q.Params.Limit, 100), Days: syslogDays}
	if c := or(q.Params.Cursor, ""); c != "" {
		ns, n, _ := strings.Cut(c, "-")
		t, err := strconv.ParseInt(ns, 10, 64)
		k, err2 := strconv.Atoi(n)
		if err != nil || err2 != nil || k < 0 || k > 10_000 {
			return nil, fault.Invalid("cursor", "Cursor inválido").T("error.peticion.cursor")
		}
		p.Before, p.Skips = time.Unix(0, t), k
	}
	l, continues, err := syslogd.Recent(ctx, s.c.Syslog, s.c.Now().In(s.c.Timezone), p)
	if err != nil {
		return nil, err
	}
	r := api.Syslog200JSONResponse{Data: []api.Syslog{}}
	for _, m := range l {
		t := m.Text
		if t == "" {
			t = m.Raw
		}
		r.Data = append(r.Data, api.Syslog{When: m.When().UTC(), Sender: m.Device, Severity: m.Severity, Code: text(m.Cisco), Text: t})
	}
	if len(l) == p.Limit {
		u, k := l[len(l)-1].When(), 0
		for _, m := range l {
			if m.When().Equal(u) {
				k++
			}
		}
		if u.Equal(p.Before) {
			k += p.Skips
		}
		c := fmt.Sprintf("%d-%d", u.UnixNano(), k)
		r.Next = &c
	} else if !continues.IsZero() {
		c := fmt.Sprintf("%d-0", continues.UnixNano())
		r.Next = &c
	}
	return r, nil
}

func (s *Server) ConfigChanges(ctx context.Context, _ api.ConfigChangesRequestObject) (api.ConfigChangesResponseObject, error) {
	m, err := s.messages(ctx, 30, reports.ConfigPattern)
	r := api.ConfigChanges200JSONResponse{}
	for _, c := range reports.ConfigChanges(m) {
		x := api.ConfigChange{When: c.When, Sender: c.Sender, Who: c.Who, Text: c.Text}
		if c.Since != nil && ipv4(*c.Since) {
			x.Since = c.Since
		}
		r = append(r, x)
	}
	return r, err
}

func ipv4(t string) bool {
	p := strings.Split(t, ".")
	if len(p) != 4 {
		return false
	}
	for _, x := range p {
		if n, err := strconv.Atoi(x); err != nil || n < 0 || n > 255 {
			return false
		}
	}
	return true
}

// ── bitácora ────────────────────────────────────────────────────────────────

func auditEntry(a auditlog.AuditEntry) (api.AuditEntry, error) {
	t, err := time.Parse(time.RFC3339Nano, a.When)
	return api.AuditEntry{N: int(a.N), When: t, Who: a.Who, Since: a.Since, What: a.What, Object: a.Object, Before: a.Before, After: a.After, Ok: a.OK, Detail: a.Detail, Hash: a.Hash}, err
}

func (s *Server) AuditLog(ctx context.Context, q api.AuditLogRequestObject) (api.AuditLogResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	bound := or(q.Params.Limit, 100)
	l, err := s.Book.Page(ctx, n, bound+1)
	if err != nil {
		return nil, err
	}
	r := api.AuditLog200JSONResponse{Data: []api.AuditEntry{}}
	for i, a := range l {
		if i == bound {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Next = &c
			break
		}
		role := de(ctx).ses.Role
		a.Before, a.After = noJSONReservation(a.What, a.Before, role), noJSONReservation(a.What, a.After, role)
		if role != sessions.Admin { // what a device said, with its addresses, is for the admin only (audit 0.3 N2)
			var raw bool
			a.Detail, _, raw = strings.Cut(a.Detail, auditlog.AdminOnly)
			before, _ := time.Parse(time.RFC3339Nano, a.When)
			if !raw && !a.OK && strings.HasPrefix(a.What, "accion: ") && before.Before(s.Since) { // written by a version before 0.3: a failed action kept only the raw text
				a.Detail = "Lo que dijo el equipo solo lo ve el administrador"
			}
		}
		x, err := auditEntry(a)
		if err != nil {
			return nil, err
		}
		r.Data = append(r.Data, x)
	}
	return r, nil
}

func (s *Server) VerifyAuditLog(ctx context.Context, _ api.VerifyAuditLogRequestObject) (api.VerifyAuditLogResponseObject, error) {
	v, err := remember(&s.memo, "bitacora", time.Minute, func() (auditlog.Verification, error) { return s.Book.Verify(context.WithoutCancel(ctx)) })
	if err != nil {
		return nil, err
	}
	return api.VerifyAuditLog200JSONResponse{Intact: v.Intact, Lines: int(v.Lines), FirstFailure: ent(v.FirstFailure), Verified: v.Verified}, nil
}

type exports struct {
	s   *Server
	ctx context.Context
}

func (e exports) VisitExportAuditLogResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="bitacora.ndjson"`)
	return e.s.Book.Export(e.ctx, w)
}

func (s *Server) ExportAuditLog(ctx context.Context, _ api.ExportAuditLogRequestObject) (api.ExportAuditLogResponseObject, error) {
	p := de(ctx)
	return exports{s, ctx}, s.Book.Append(ctx, auditlog.AuditEntry{Who: p.ses.User, Since: p.ip, What: "exportar bitácora", OK: true})
}

// ── respaldos ───────────────────────────────────────────────────────────────

func backup(r backups.Backup) api.Backup {
	return api.Backup{Id: r.ID, Type: api.BackupType(r.Type), Bytes: r.Bytes, Taken: r.Taken, Origin: api.BackupOrigin(r.Origin)}
}

func (s *Server) ListBackups(ctx context.Context, _ api.ListBackupsRequestObject) (api.ListBackupsResponseObject, error) {
	l, err := s.Backups.List(ctx)
	r := api.ListBackups200JSONResponse{}
	for _, e := range l {
		x := api.DeviceConfigBackups{Device: e.ID, Name: e.Name, Automatic: e.Automatic, Start: e.Start, Live: e.Live, LiveUnavailable: text(e.LiveNot), Texts: inAPI(e.Texts), Backups: []api.Backup{}}
		for _, and := range e.Backups {
			x.Backups = append(x.Backups, backup(and))
		}
		r = append(r, x)
	}
	return r, err
}

const backupLimit = 90 * time.Second

func (s *Server) TakeBackup(ctx context.Context, q api.TakeBackupRequestObject) (api.TakeBackupResponseObject, error) {
	p := de(ctx)
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), backupLimit) // cerrar la app no lo deja a medias
	defer end()
	x, newer, err := s.Backups.Take(ctx, q.Device, "boton", p.ses.User, p.ip)
	return api.TakeBackup200JSONResponse{Backup: backup(x), New: newer}, err
}

func (s *Server) UploadBackup(ctx context.Context, q api.UploadBackupRequestObject) (api.UploadBackupResponseObject, error) {
	p := de(ctx)
	d, err := base64.StdEncoding.DecodeString(q.Body.Base64)
	if err != nil {
		return nil, fault.Invalid("archivo", "Archivo inválido").T("error.respaldo.archivo")
	}
	x, err := s.Backups.Upload(ctx, q.Device, d, p.ses.User, p.ip)
	return api.UploadBackup200JSONResponse(backup(x)), err
}

func (s *Server) ViewBackup(ctx context.Context, q api.ViewBackupRequestObject) (api.ViewBackupResponseObject, error) {
	t, err := s.Backups.View(ctx, q.Device, q.Backup)
	return api.ViewBackup200JSONResponse{Text: t}, err
}

func comparison(c backups.Comparison) api.Comparison {
	r := api.Comparison{A: c.A, B: c.B, Rows: make([]api.DiffRow, 0, len(c.Rows))}
	r.Account.Changes, r.Account.Removes, r.Account.Adds = c.Changes, c.Removes, c.Adds
	for _, f := range c.Rows {
		r.Rows = append(r.Rows, api.DiffRow{T: api.DiffRowT(f.T), A: f.A, B: f.B, Na: f.NA, Nb: f.NB})
	}
	return r
}

// soloGuardados: «ahora» y «arranque» le piden una copia al switch (escribe por SNMP y abre TFTP): solo admin.
func savedOnly(ctx context.Context, sides ...string) error {
	if de(ctx).ses.Role != sessions.Admin && (slices.Contains(sides, "ahora") || slices.Contains(sides, "arranque")) {
		return fault.Forbidden("sin_permiso", "Pedirle la configuración al equipo es solo del administrador; compara respaldos guardados").T("error.respaldo.solo_admin")
	}
	return nil
}

func (s *Server) CompareBackups(ctx context.Context, q api.CompareBackupsRequestObject) (api.CompareBackupsResponseObject, error) {
	if err := savedOnly(ctx, q.Params.A, q.Params.B); err != nil {
		return nil, err
	}
	c, err := s.Backups.Compare(ctx, q.Device, q.Params.A, q.Params.B, de(ctx).ses.User)
	return api.CompareBackups200JSONResponse(comparison(c)), err
}

func (s *Server) ComparePorts(ctx context.Context, q api.ComparePortsRequestObject) (api.ComparePortsResponseObject, error) {
	if err := savedOnly(ctx, q.Params.Backup); err != nil {
		return nil, err
	}
	c, err := s.Backups.ComparePorts(ctx, q.Device, q.Params.Backup, q.Params.A, q.Params.B, de(ctx).ses.User)
	return api.ComparePorts200JSONResponse(comparison(c)), err
}

func (s *Server) DeleteBackup(ctx context.Context, q api.DeleteBackupRequestObject) (api.DeleteBackupResponseObject, error) {
	p := de(ctx)
	return api.DeleteBackup204Response{}, s.Backups.Delete(ctx, q.Device, q.Backup, p.ses.User, p.ip)
}

type file struct {
	name string
	d    []byte
}

func (a file) VisitDownloadBackupResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, a.name))
	return api.DownloadBackup200ApplicationoctetStreamResponse{Body: io.NopCloser(bytes.NewReader(a.d)), ContentLength: int64(len(a.d))}.VisitDownloadBackupResponse(w)
}

func (s *Server) DownloadBackup(ctx context.Context, q api.DownloadBackupRequestObject) (api.DownloadBackupResponseObject, error) {
	p := de(ctx)
	d, n, err := s.Backups.Download(ctx, q.Device, q.Backup, p.ses.User, p.ip)
	return file{n, d}, err
}

// ── acciones ────────────────────────────────────────────────────────────────

// Accion en la forma del contrato (también sale por el flujo en vivo).
func (s *Server) Action(e orders.State) api.ActionState {
	var lasts *int
	if e.LastsS > 0 {
		lasts = &e.LastsS
	}
	var sw *string
	if e.Switch != "" {
		sw = &e.Switch
	}
	return api.ActionState{Switch: sw, ScheduledChange: uidP(text(e.Scheduled)), DurationS: lasts, Step: step[api.ActionStateStep](e.Step), Who: text(e.Who), Id: uid(e.ID), Action: api.ActionStateAction(e.Action), Port: e.Port, Phase: api.ActionStatePhase(e.Phase), Before: e.Before, After: e.After, Detail: e.Detail, Start: e.Start, End: e.End, Texts: inAPI(e.Texts)}
}

// AccionPared: la pared sabe qué corre y cómo acabó, no lo que se escribió en un puerto.
func (s *Server) WallAction(e orders.State) api.ActionState {
	e.Scheduled = ""
	if e.Action == "descripcion" || e.Action == "vlan" {
		e.Before, e.After, e.Detail, e.Texts = nil, nil, "", nil
	}
	return s.Action(e)
}

func step[T ~string](p string) *T {
	if p == "" {
		return nil
	}
	x := T(p)
	return &x
}

// Tarea en la forma del contrato (también sale por el flujo en vivo).
func (s *Server) Task(t tasks.Task) api.Task {
	return api.Task{Id: uid(t.ID), Task: api.TaskTask(t.Class), Device: t.Device, Name: t.Name, Phase: api.TaskPhase(t.Phase), Before: t.Before, After: t.After, Detail: t.Detail,
		Start: t.Start, End: t.End, DurationS: &t.LastsS, Step: step[api.TaskStep](t.Step), Who: text(t.Who), Texts: inAPI(t.Texts)}
}

func (s *Server) AvailableActions(_ context.Context, q api.AvailableActionsRequestObject) (api.AvailableActionsResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if !s.writes(keyName) { // solo se lee: cada puerto, sin acciones y con por qué
		r := api.AvailableActions200JSONResponse{}
		d, _ := s.LiveHub.Snapshot().FromSwitch(keyName)
		if d == nil {
			return nil, noData("del switch", "error.sin_datos.switch")
		}
		for _, p := range d.Ports {
			t := texts.T("accion.motivo_no.sin_escritura")
			r = append(r, api.AvailableAction{Port: text(p.Port), Actions: []api.AvailableActionActions{}, WhyNot: text("Este switch solo se lee: el ejecutor no lo tiene configurado para escribir"),
				Texts: inAPI(texts.Texts{"motivoNo": t})})
		}
		return r, nil
	}
	d, err := s.Actions.AvailableOf(keyName)
	if err != nil {
		return nil, err
	}
	r, err := pass[api.AvailableActions200JSONResponse](d)
	prot := s.Actions.ProtectedOf(keyName)
	for i := range r {
		t := texts.Texts{}
		switch {
		case r[i].WhyNot != nil && *r[i].WhyNot == orders.NoProtected:
			t["motivoNo"] = texts.T("accion.motivo_no.sin_protegidos")
		case r[i].WhyNot != nil && *r[i].WhyNot == orders.NoCDP:
			t["motivoNo"] = texts.T("accion.motivo_no.sin_cdp")
		case r[i].WhyNot != nil:
			t["motivoNo"] = texts.T("accion.sin_pin")
		}
		if r[i].Port != nil && r[i].Warning != nil && prot[*r[i].Port].Link != "" {
			t["aviso"] = texts.T("accion.protegido.enlace_switch", "nombre", prot[*r[i].Port].Link)
		}
		if r[i].NotSchedulable != nil && r[i].Port != nil {
			t["noProgramable"] = texts.T("error.programada.puerto", "puerto", *r[i].Port)
		}
		r[i].Texts = inAPI(t)
	}
	return r, err
}

func (s *Server) RunAction(ctx context.Context, q api.RunActionRequestObject) (api.RunActionResponseObject, error) {
	keyName, err := s.writable(q.Body.Switch)
	if err != nil {
		return nil, err
	}
	if keyName == main {
		keyName = ""
	}
	p := de(ctx)
	e, err := s.Actions.Run(ctx, orders.Action{Switch: keyName, Action: string(q.Body.Action), Port: q.Body.Port, Value: q.Body.Value, PIN: q.Params.XPin, Origin: p.ip, Confirmed: or(q.Body.Confirmed, false)}, p.ses.User)
	return api.RunAction202JSONResponse(s.Action(e)), err
}

func (s *Server) ActionState(ctx context.Context, q api.ActionStateRequestObject) (api.ActionStateResponseObject, error) {
	e, err := s.Actions.State(ctx, q.Action)
	if de(ctx).ses.Role == sessions.Wall {
		return api.ActionState200JSONResponse(s.WallAction(e)), err
	}
	return api.ActionState200JSONResponse(s.Action(e)), err
}
