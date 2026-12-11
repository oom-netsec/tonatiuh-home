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
	l, err := s.incidents(ctx, o(q.Params.Days, 7))
	return api.Incidents200JSONResponse(l), err
}

func (s *Server) Snapshot(ctx context.Context, q api.SnapshotRequestObject) (api.SnapshotResponseObject, error) {
	t, err := time.Parse(time.RFC3339, q.Params.When)
	now := s.c.Now()
	if err != nil || t.After(now.Add(time.Minute)) || !series.HasRawData(t.Unix(), now) {
		return nil, fault.Invalid("when", "Pick a moment within the last %d days", series.RawDays).T("error.operations.when", "n", series.RawDays)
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
		pu = append(pu, map[string]any{"port": x.Port, "description": x.Description, "state": x.State, "mbps": x.Mbps, "inBps": x.Entrance, "outBps": x.Out})
	}
	return pass[api.Snapshot200JSONResponse](map[string]any{"when": t.UTC(), "wifiSince": cw, "clients": forWall(ctx, s.clients(l)), "ports": pu, "rings": rings(inv, an)})
}

func (s *Server) Statistics(ctx context.Context, q api.StatisticsRequestObject) (api.StatisticsResponseObject, error) {
	days := o(q.Params.Days, 7)
	l, err := remember(&s.memo, "statistics "+strconv.Itoa(days), time.Minute, func() ([]reports.Day, error) { return s.statusReport().Statistics(context.WithoutCancel(ctx), days) })
	if err != nil {
		return nil, err
	}
	r := []map[string]any{}
	for _, d := range l {
		top := []map[string]any{}
		for _, t := range d.Top {
			top = append(top, map[string]any{"port": t.Port, "bytes": t.Bytes})
		}
		r = append(r, map[string]any{"date": d.Date, "maxClients": d.MaxClients, "peakHour": d.MaxHour, "new": d.New, "hops": d.Jumps, "portOutages": d.PortsOutages, "topPorts": top, "presenceMinutes": d.MinPresence})
	}
	return pass[api.Statistics200JSONResponse](r)
}

func (s *Server) MetricKeys(context.Context, api.MetricKeysRequestObject) (api.MetricKeysResponseObject, error) {
	return api.MetricKeys200JSONResponse(s.Series.Keys()), nil
}

func flot(v float64) *float32 { x := float32(math.Round(v*100) / 100); return &x }

// series of a key: raw up to 24 h; hourly beyond that.
func (s *Server) serial(ctx context.Context, keyName string, hours int) (api.Series, error) {
	unit, there := series.Unit(keyName)
	if !there {
		return api.Series{}, fault.NotFound("That metric doesn't exist").T("error.operations.metric")
	}
	end := s.c.Now().Unix() + 1
	ini := end - int64(hours)*3600
	r := api.Series{Key: keyName, Unit: unit, PerHour: hours > 24, Points: []api.Point{}}
	if p, direction, es := series.RatePort(keyName); es {
		since := ini
		if direction == "discards" {
			since -= discardsWindow
		}
		l, err := s.Series.Port(ctx, p, since, end)
		if err != nil {
			return r, err
		}
		switch direction {
		case "in":
			return rates(r, l, func(m series.PortSample) float64 { return float64(m.InBps) }, end), nil
		case "out":
			return rates(r, l, func(m series.PortSample) float64 { return float64(m.OutBps) }, end), nil
		}
		return discards(r, l, ini, end), nil
	}
	if mac, es := series.SignalClient(keyName); es {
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
		c, err := s.Series.Metric(ctx, keyName, rawSince(l, ini, end), end) // hours not yet summarized: from the raw data
		return savedHours(r, l, c, ini, end), err
	}
	l, err := s.Series.Metric(ctx, keyName, ini, end)
	return segments(r, l, ini, end), err
}

// empty: a point with no value, which breaks the line (what wasn't measured shows as a gap, also at the end of the range).
func empty(ts int64) api.Point { return api.Point{T: date(ts)} }

// rawSince: from where hours have no stored summary (the hourly summary only stores whole hours): the one after the last
// stored, and at most the hour before the current one.
func rawSince(l []series.Hour, ini, end int64) int64 {
	d := ini
	if n := len(l); n > 0 {
		d = l[n-1].TS + 3600
	}
	return max(d, (end-1)/3600*3600-3600)
}

// savedHours (hourly metrics): an hour without a summary is a gap. Those not yet summarized (the current one) come from the raw data,
// as in byHour; the final gap only if it really wasn't measured.
func savedHours(r api.Series, l []series.Hour, raw []series.Segment, ini, end int64) api.Series {
	for i, h := range l {
		if i > 0 && h.TS-l[i-1].TS > 3600 {
			r.Points = append(r.Points, empty(l[i-1].TS+3600))
		}
		r.Points = append(r.Points, api.Point{T: date(h.TS), V: flot(h.Avg), Min: flot(h.Min), Max: flot(h.Max)})
	}
	if len(l) == 0 && len(raw) == 0 {
		return r
	}
	if n := len(l); n > 0 && len(raw) > 0 && raw[0].Since >= l[n-1].TS+2*3600 { // an outage the summary hasn't seen yet: a gap, not a line
		r.Points = append(r.Points, empty(l[n-1].TS+3600))
	}
	return byHour(r, raw, rawSince(l, ini, end), end)
}

// segments: each is two points; a gap shows as a gap, not a line, also the one at the end of the range.
func segments(r api.Series, l []series.Segment, ini, end int64) api.Series {
	for i, t := range l {
		if i > 0 && t.Since-l[i-1].Until > 3*series.EveryReading {
			r.Points = append(r.Points, api.Point{T: date(l[i-1].Until + series.EveryReading)})
		}
		r.Points = append(r.Points, api.Point{T: date(max(t.Since, ini)), V: flot(t.V)})
		if t.Until > max(t.Since, ini) {
			r.Points = append(r.Points, api.Point{T: date(t.Until), V: flot(t.V)})
		}
	}
	if n := len(l); n > 0 && end-l[n-1].Until > 3*series.EveryReading {
		r.Points = append(r.Points, empty(l[n-1].Until+series.EveryReading))
	}
	return r
}

// byHour summarizes segments that have no stored summary.
func byHour(r api.Series, l []series.Segment, ini, end int64) api.Series {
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
			r.Points = append(r.Points, api.Point{T: date(h), V: flot(sum / seg), Min: flot(mn), Max: flot(mx)})
		} else if n := len(r.Points); n > 0 && r.Points[n-1].V != nil { // an unmeasured hour: a gap (one is enough to break the line)
			r.Points = append(r.Points, empty(h))
		}
	}
	return r
}

// rates of a port; what wasn't measured (in between and at the end of the range) is a gap.
func rates(r api.Series, l []series.PortSample, value func(series.PortSample) float64, end int64) api.Series {
	if !r.PerHour {
		for i, m := range l {
			if i > 0 && m.TS-l[i-1].TS > 3*series.EveryReading {
				r.Points = append(r.Points, empty(l[i-1].TS+series.EveryReading))
			}
			r.Points = append(r.Points, api.Point{T: date(m.TS), V: flot(value(m))})
		}
		if n := len(l); n > 0 && end-l[n-1].TS > 3*series.EveryReading {
			r.Points = append(r.Points, empty(l[n-1].TS+series.EveryReading))
		}
		return r
	}
	var before int64 = -1
	for i := 0; i < len(l); {
		h := l[i].TS / 3600
		if before >= 0 && h-before > 1 {
			r.Points = append(r.Points, empty((before+1)*3600))
		}
		before = h
		var sum, seg float64
		mn, mx := math.Inf(1), 0.0
		for ; i < len(l) && l[i].TS/3600 == h; i++ {
			v := value(l[i])
			sum, seg, mn, mx = sum+v*float64(l[i].Seconds), seg+float64(l[i].Seconds), min(mn, v), max(mx, v)
		}
		r.Points = append(r.Points, api.Point{T: date(h * 3600), V: flot(sum / seg), Min: flot(mn), Max: flot(mx)})
	}
	if n := len(l); n > 0 && end-l[n-1].TS > 3*series.EveryReading && (before+1)*3600 < end { // the hour just started isn't a gap if the last sample is recent
		r.Points = append(r.Points, empty((before+1)*3600))
	}
	return r
}

const discardsWindow = 900 // s: the same as today (15 min derivative in HA)

// discards per hour: those of the last 15 min, scaled to an hour. What comes before ini only fills the first window.
func discards(r api.Series, l []series.PortSample, ini, end int64) api.Series {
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
	r, err := s.serial(ctx, q.Key, o(q.Params.Hours, 24))
	return api.Metric200JSONResponse(r), err
}

func (s *Server) Internet(ctx context.Context, _ api.InternetRequestObject) (api.InternetResponseObject, error) {
	if s.LiveHub.Snapshot().Internet == nil {
		return nil, noData("from the internet", "error.no_data.internet")
	}
	r, err := s.InternetNow(ctx)
	return api.Internet200JSONResponse(r), err
}

func (s *Server) Provider(ctx context.Context, _ api.ProviderRequestObject) (api.ProviderResponseObject, error) {
	type two struct{ days, months []reports.Period }
	x, err := remember(&s.memo, "provider", time.Minute, func() (d two, err error) {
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
		gaps = append(gaps, map[string]any{"since": date(h[0]), "until": date(h[1])})
	}
	p := []map[string]any{}
	for _, x := range l {
		p = append(p, map[string]any{"port": x.Port, "description": x.Description, "watts": x.Watts, "kwhPerMonth": x.KWhMonth})
	}
	return pass[api.Power200JSONResponse](map[string]any{"watts": t.Watts, "kwhPerMonth": t.KWhMonth, "hours": hours, "gaps": gaps, "ports": p})
}

func (s *Server) HostHealth(context.Context, api.HostHealthRequestObject) (api.HostHealthResponseObject, error) {
	d := s.LiveHub.Snapshot().Host
	if d == nil {
		return nil, noData("from the server", "error.no_data.host")
	}
	return pass[api.HostHealth200JSONResponse](d)
}

const syslogDays = 14 // per page; the cursor keeps going back up to 6 months

func (s *Server) Syslog(ctx context.Context, q api.SyslogRequestObject) (api.SyslogResponseObject, error) {
	p := syslogd.Request{Sender: o(q.Params.Sender, ""), MaxSev: o(q.Params.Severity, 6), Limit: o(q.Params.Limit, 100), Days: syslogDays}
	if c := o(q.Params.Cursor, ""); c != "" {
		ns, n, _ := strings.Cut(c, "-")
		t, err := strconv.ParseInt(ns, 10, 64)
		k, err2 := strconv.Atoi(n)
		if err != nil || err2 != nil || k < 0 || k > 10_000 {
			return nil, fault.Invalid("cursor", "Invalid cursor").T("error.request.cursor")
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

// ── audit log ───────────────────────────────────────────────────────────────

func auditEntry(a auditlog.AuditEntry) (api.AuditEntry, error) {
	t, err := time.Parse(time.RFC3339Nano, a.When)
	return api.AuditEntry{N: int(a.N), When: t, Who: a.Who, Since: a.Since, What: a.What, Object: a.Object, Before: a.Before, After: a.After, Ok: a.OK, Detail: a.Detail, Hash: a.Hash}, err
}

func (s *Server) AuditLog(ctx context.Context, q api.AuditLogRequestObject) (api.AuditLogResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	bound := o(q.Params.Limit, 100)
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
			if !raw && !a.OK && strings.HasPrefix(a.What, "action: ") && before.Before(s.Since) { // written by a version before 0.3: a failed action kept only the raw text
				a.Detail = "Only the administrator sees what the device said"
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
	v, err := remember(&s.memo, "auditLog", time.Minute, func() (auditlog.Verification, error) { return s.Book.Verify(context.WithoutCancel(ctx)) })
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
	w.Header().Set("Content-Disposition", `attachment; filename="audit-log.ndjson"`)
	return e.s.Book.Export(e.ctx, w)
}

func (s *Server) ExportAuditLog(ctx context.Context, _ api.ExportAuditLogRequestObject) (api.ExportAuditLogResponseObject, error) {
	p := de(ctx)
	return exports{s, ctx}, s.Book.Append(ctx, auditlog.AuditEntry{Who: p.ses.User, Since: p.ip, What: "export audit log", OK: true})
}

// ── backups ─────────────────────────────────────────────────────────────────

func backup(r backups.Backup) api.Backup {
	return api.Backup{Id: r.ID, Type: api.BackupType(r.Type), Bytes: r.Bytes, Taken: r.Taken, Origin: api.BackupOrigin(r.Origin)}
}

func (s *Server) ListBackups(ctx context.Context, _ api.ListBackupsRequestObject) (api.ListBackupsResponseObject, error) {
	l, err := s.Backups.List(ctx)
	r := api.ListBackups200JSONResponse{}
	for _, e := range l {
		x := api.DeviceConfigBackups{Device: e.ID, Name: e.Name, Automatic: e.Automatic, Start: e.Start, Live: e.Live, LiveUnavailable: text(e.LiveNot), Texts: inAPI(e.Texts), Backups: []api.Backup{}}
		for _, y := range e.Backups {
			x.Backups = append(x.Backups, backup(y))
		}
		r = append(r, x)
	}
	return r, err
}

const backupLimit = 90 * time.Second

func (s *Server) TakeBackup(ctx context.Context, q api.TakeBackupRequestObject) (api.TakeBackupResponseObject, error) {
	p := de(ctx)
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), backupLimit) // closing the app doesn't leave it half done
	defer end()
	x, newer, err := s.Backups.Take(ctx, q.Device, "button", p.ses.User, p.ip)
	return api.TakeBackup200JSONResponse{Backup: backup(x), New: newer}, err
}

func (s *Server) UploadBackup(ctx context.Context, q api.UploadBackupRequestObject) (api.UploadBackupResponseObject, error) {
	p := de(ctx)
	d, err := base64.StdEncoding.DecodeString(q.Body.Base64)
	if err != nil {
		return nil, fault.Invalid("file", "Invalid file").T("error.backup.file")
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

// savedOnly: "now" and "start" ask the switch for a copy (it writes over SNMP and opens TFTP): admin only.
func savedOnly(ctx context.Context, sides ...string) error {
	if de(ctx).ses.Role != sessions.Admin && slices.ContainsFunc(sides, func(x string) bool { return slices.Contains([]string{"now", "start", "running", "startup"}, x) }) {
		return fault.Forbidden("no_permission", "Only an administrator can request the device's configuration; compare stored backups instead").T("error.backup.admin_only")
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

// ── actions ─────────────────────────────────────────────────────────────────

// Action in the contract's shape (it also goes out on the live stream).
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

// WallAction: the wall knows what runs and how it ended, not what was written to a port.
func (s *Server) WallAction(e orders.State) api.ActionState {
	e.Scheduled = ""
	if e.Action == "description" || e.Action == "vlan" {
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

// Task in the contract's shape (it also goes out on the live stream).
func (s *Server) Task(t tasks.Task) api.Task {
	return api.Task{Id: uid(t.ID), Task: api.TaskTask(t.Class), Device: t.Device, Name: t.Name, Phase: api.TaskPhase(t.Phase), Before: t.Before, After: t.After, Detail: t.Detail,
		Start: t.Start, End: t.End, DurationS: &t.LastsS, Step: step[api.TaskStep](t.Step), Who: text(t.Who), Texts: inAPI(t.Texts)}
}

func (s *Server) AvailableActions(_ context.Context, q api.AvailableActionsRequestObject) (api.AvailableActionsResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if !s.writes(keyName) { // read-only: every port, with no actions and a reason why
		r := api.AvailableActions200JSONResponse{}
		d, _ := s.LiveHub.Snapshot().FromSwitch(keyName)
		if d == nil {
			return nil, noData("from the switch", "error.no_data.switch")
		}
		for _, p := range d.Ports {
			t := texts.T("action.why_not.no_write_access")
			r = append(r, api.AvailableAction{Port: text(p.Port), Actions: []api.AvailableActionActions{}, WhyNot: text("This switch is read-only: the executor is not set up to write to it"),
				Texts: inAPI(texts.Texts{"whyNot": t})})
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
			t["whyNot"] = texts.T("action.why_not.no_protected_ports")
		case r[i].WhyNot != nil && *r[i].WhyNot == orders.NoCDP:
			t["whyNot"] = texts.T("action.why_not.no_cdp")
		case r[i].WhyNot != nil:
			t["whyNot"] = texts.T("action.no_pin")
		}
		if r[i].Port != nil && r[i].Warning != nil && prot[*r[i].Port].Link != "" {
			t["warning"] = texts.T("action.protected.switch_link", "name", prot[*r[i].Port].Link)
		}
		if r[i].NotSchedulable != nil && r[i].Port != nil {
			t["notSchedulable"] = texts.T("error.scheduled_change.port", "port", *r[i].Port)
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
	e, err := s.Actions.Run(ctx, orders.Action{Switch: keyName, Action: string(q.Body.Action), Port: q.Body.Port, Value: q.Body.Value, PIN: q.Params.XPin, Origin: p.ip, Confirmed: o(q.Body.Confirmed, false)}, p.ses.User)
	return api.RunAction202JSONResponse(s.Action(e)), err
}

func (s *Server) ActionState(ctx context.Context, q api.ActionStateRequestObject) (api.ActionStateResponseObject, error) {
	e, err := s.Actions.State(ctx, q.Action)
	if de(ctx).ses.Role == sessions.Wall {
		return api.ActionState200JSONResponse(s.WallAction(e)), err
	}
	return api.ActionState200JSONResponse(s.Action(e)), err
}
