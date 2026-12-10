package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const maxChanges = 50 // from the timeline, in one report

var incidentsLimit = 8 * time.Second // how long a report reads syslog

func (s *Server) months(ctx context.Context) ([]reports.Month, error) {
	return remember(&s.memo, "months", time.Minute, func() ([]reports.Month, error) { return s.statusReport().Months(context.WithoutCancel(ctx)) })
}

func (s *Server) Reports(ctx context.Context, _ api.ReportsRequestObject) (api.ReportsResponseObject, error) {
	l, err := s.months(ctx)
	if err != nil {
		return nil, err
	}
	return pass[api.Reports200JSONResponse](l)
}

func (s *Server) Report(ctx context.Context, q api.ReportRequestObject) (api.ReportResponseObject, error) {
	l, err := s.months(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(l, func(m reports.Month) bool { return m.Month == q.Month })
	if i < 0 {
		return nil, fault.NotFound("There is no data for that month").T("error.report.none")
	}
	return remember(&s.memo, "report "+q.Month, 10*time.Minute, func() (api.Report200JSONResponse, error) {
		r, err := s.report(ctx, l[i]) // whoever leaves cuts the reading short; what didn't finish isn't remembered
		return api.Report200JSONResponse(r), err
	})
}

type account struct{ done, failed int }

func (s *Server) report(ctx context.Context, m reports.Month) (r api.Report, err error) {
	now := s.c.Now()
	ini, end := time.Unix(m.Ini, 0), time.Unix(m.End, 0)
	until := end
	if until.After(now) {
		until = now
	}
	b := s.statusReport()
	ports := s.LiveHub.Snapshot().Ports()
	x, err := b.Monthly(ctx, m, func(p string) string {
		i := slices.IndexFunc(ports, func(y reading.Port) bool { return y.Port == p })
		if i < 0 {
			return ""
		}
		return ports[i].Description
	}, s.unique(ports))
	if err != nil {
		return r, err
	}
	incidents, err := s.incidentsOf(ctx, m, until, ports)
	if err != nil {
		return r, err
	}
	changes, err := s.changesOf(ctx, ini, until)
	if err != nil {
		return r, err
	}
	changes["coverage"] = x.CInternet
	backups, err := s.backupsOf(ctx, ini, until)
	if err != nil {
		return r, err
	}
	internet := map[string]any{"availability": nil, "minutes": nil, "noInternet": nil, "byProvider": nil, "atHome": nil, "latencyMs": x.Internet.Latency, "downloadMbps": x.Internet.Download, "uploadMbps": x.Internet.Upload, "coverage": x.CInternet}
	if p := x.Internet; x.Measured {
		internet["availability"], internet["minutes"], internet["noInternet"] = p.Availability, p.Minutes, p.NoInternet
		if x.Provider {
			internet["byProvider"], internet["atHome"] = p.ByProvider, p.InHome
		}
	}
	outages := map[string]any{"total": x.OutagesTotal, "list": x.Outages, "cuts": x.OutagesTotal > len(x.Outages), "coverage": x.CInternet}
	if !x.Measured {
		outages["total"], outages["list"], outages["cuts"] = nil, []any{}, false
	}
	return pass[api.Report](map[string]any{"month": m.Month, "timezone": s.c.Timezone.String(), "since": ini.UTC(), "until": until.UTC(), "complete": m.Complete, "days": x.Days, "internet": internet,
		"outages": outages,
		"usage":   map[string]any{"downloadGb": x.Download, "uploadGb": x.Upload, "ports": x.Ports, "coverage": x.CUsage, "portCoverage": x.CPorts},
		"power":   map[string]any{"kwh": x.KWh, "coverage": x.CKWh}, "changes": changes,
		"health": map[string]any{"incidents": incidents, "devices": x.Devices, "coverage": x.CEvents}, "backups": backups})
}

// unique: the device that is alone on its port today.
func (s *Server) unique(ports []reading.Port) map[string]string {
	r, inv := map[string]string{}, s.Inventory.Snapshot()
	for _, p := range ports {
		ids := map[string]bool{}
		for _, x := range p.MACs {
			if e := inv.FromMAC(x.MAC); e != nil {
				ids[e.ID] = true
			}
		}
		if p.Neighbor != nil {
			if e := inv.FromAP(p.Neighbor.Name); e != nil {
				ids = map[string]bool{e.ID: true}
			}
		}
		if len(ids) == 1 {
			for id := range ids {
				r[p.Port] = id
			}
		}
	}
	return r
}

func (s *Server) incidentsOf(ctx context.Context, m reports.Month, until time.Time, ports []reading.Port) ([]map[string]any, error) {
	reads, end := context.WithTimeout(ctx, incidentsLimit)
	defer end()
	ms, err := syslogd.Between(reads, s.c.Syslog, time.Unix(m.Ini, 0).In(s.c.Timezone), until.In(s.c.Timezone), reports.IncidentsPatterns...)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) { // there wasn't time to read it: unknown
			return nil, nil
		}
		return nil, err
	}
	b := s.statusReport()
	b.Today = until
	days := int((until.Unix()-m.Ini)/86400) + 1
	a, err := s.Actions.Done(ctx, m.Ini)
	if err != nil {
		return nil, err
	}
	l, err := b.Incidents(ctx, days, ports, ms, a)
	if err != nil {
		return nil, err
	}
	n, causes := map[string]int{}, []string{}
	for _, i := range l {
		if i.Start < m.Ini {
			continue
		}
		if n[i.Cause]++; n[i.Cause] == 1 {
			causes = append(causes, i.Cause)
		}
	}
	slices.SortStableFunc(causes, func(a, b string) int { return cmp.Compare(n[b], n[a]) })
	r := []map[string]any{}
	for _, c := range causes {
		r = append(r, map[string]any{"cause": c, "total": n[c]})
	}
	return r, nil
}

func (s *Server) changesOf(ctx context.Context, ini, until time.Time) (map[string]any, error) {
	limit := time.Now().Add(timelineLimit)
	_, wasRead, err := s.configs.between(ctx, s.c.Syslog, ini.In(s.c.Timezone), until.In(s.c.Timezone), s.c.Now().In(s.c.Timezone), limit)
	if err != nil {
		return nil, err
	}
	l, err := s.segment(ctx, ini, until, limit)
	if err != nil {
		return nil, err
	}
	l = slices.DeleteFunc(slices.Clone(l), func(c timeline.Change) bool { return c.Type == "effect" })
	n, list := map[string]int{}, []map[string]any{}
	for _, c := range l {
		n[c.Type]++
		if len(list) < maxChanges {
			list = append(list, map[string]any{"when": c.Order().UTC(), "what": c.What, "who": c.Who, "type": c.Type, "texts": inAPI(texts.Texts{"what": c.T})})
		}
	}
	as, err := s.Actions.Between(ctx, ini, until)
	if err != nil {
		return nil, err
	}
	por, order := map[string]*account{}, []string{}
	plans := map[string]bool{}
	for _, a := range as {
		if a.Plan != "" {
			plans[a.Plan] = true
			continue
		}
		if por[a.Action] == nil {
			por[a.Action] = &account{}
			order = append(order, a.Action)
		}
		if a.Failed {
			por[a.Action].failed++
		} else {
			por[a.Action].done++
		}
	}
	actions := []map[string]any{}
	for _, k := range order {
		actions = append(actions, map[string]any{"action": k, "done": por[k].done, "failed": por[k].failed})
	}
	ps, err := s.Scheduler.List(ctx)
	if err != nil {
		return nil, err
	}
	pr := map[string]int{}
	for _, p := range ps {
		for _, c := range p.Runs {
			if !c.Due.Before(ini) && c.Due.Before(until) {
				pr[c.Result]++
			}
		}
	}
	var configuration *int // without reading the whole month it isn't known
	if k := n["session"] + n["lines"]; !wasRead.After(ini) {
		configuration = &k
	}
	return map[string]any{"actions": actions, "plans": len(plans), "list": list, "cuts": len(l) > len(list), "inventory": n["inventory"], "configuration": configuration,
		"scheduledChanges": map[string]any{"done": pr[scheduled.Done], "failed": pr[scheduled.Failed], "notDone": pr[scheduled.UnknownDid]}}, nil
}

func (s *Server) backupsOf(ctx context.Context, ini, until time.Time) ([]map[string]any, error) {
	l, err := s.Backups.List(ctx)
	if err != nil {
		return nil, err
	}
	r := []map[string]any{}
	for _, e := range l {
		n := 0
		var last *time.Time
		for _, x := range e.Backups {
			if t := x.Taken.UTC(); !t.Before(ini) && t.Before(until) {
				if n++; last == nil || t.After(*last) {
					last = &t
				}
			}
		}
		var total *int
		if !ini.Before(s.c.Now().AddDate(0, -backups.Months, 0)) { // further back they were already pruned
			total = &n
		}
		r = append(r, map[string]any{"device": e.ID, "name": e.Name, "total": total, "last": last})
	}
	return r, nil
}
