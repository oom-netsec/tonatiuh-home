package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/reports"
)

// With real data, report and trends have the contract's exact shape.
func TestReportAndTrendsByHttp(t *testing.T) {
	b := newBench(t)
	b.fill()
	for i, d := range []string{"pair 1-2 ok (10 m)", "pair 1-2 open at 4 m"} {
		if err := b.op.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO actions (id, action, port, phase, after, detail, start, end, who, since) VALUES (?,'cable_test','Gi0/9','done',?,'',?,?,'admin','')", []string{"0197a000-0000-7000-8000-000000000041", "0197a000-0000-7000-8000-000000000042"}[i], d, time.Now().Unix()-100, time.Now().Unix()-int64(50-i))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	b.passes(70 * time.Minute)
	if err := b.s.Series.Keep(ctx, false); err != nil {
		t.Fatal(err)
	}
	view := func(id, rpath string, destination any) {
		t.Helper()
		p := req{method: "GET", rpath: prefix + rpath, role: "viewer"}
		b.good(p, destination)
		l := all(t)
		b.as(l[slices.IndexFunc(l, func(o operations) bool { return o.id == id })], p.rpath, b.ask(p))
	}
	var ms []struct{ Month string }
	view("reports", "/operations/reports", &ms)
	if len(ms) == 0 {
		t.Fatal("no month")
	}
	var r api.Report
	view("report", "/operations/reports/"+ms[0].Month, &r)
	if len(r.Days) < 28 || len(r.Changes.Actions) != 2 || r.Changes.Actions[1].Done != 2 || len(r.Changes.List) == 0 || r.Internet.Availability == nil {
		t.Errorf("%+v", r.Changes)
	}
	var d api.Trends200JSONResponse
	view("trends", "/operations/trends", &d)
	if len(d.Data) != 1 || d.Data[0].Verdict != "degrades" || len(d.NoHistory) == 0 {
		t.Errorf("%+v", d)
	}
	for rpath, k := range map[string]int{"/operations/reports/2019-01": 404, "/operations/reports/2026-13": 400} {
		if w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "viewer"}); w.Code != k {
			t.Error(rpath, w.Code)
		}
	}
	for _, rpath := range []string{"/operations/reports", "/operations/reports/" + ms[0].Month, "/operations/trends"} {
		if w := b.ask(req{method: "GET", rpath: prefix + rpath, role: "wall"}); w.Code != 403 {
			t.Error("wall", rpath, w.Code)
		}
	}
}

// Of what was already pruned, or couldn't be read in time, 0 is not said.
func TestReportOfThatAlreadyNotKnows(t *testing.T) {
	b := newBench(t)
	b.backup()
	b.passes(220 * 24 * time.Hour)
	h := time.Now().AddDate(0, 0, -1)
	l, err := b.s.backupsOf(ctx, h, h.AddDate(0, 0, 3))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x["total"].(*int) != nil {
			t.Error(x)
		}
	}
	a := b.now().AddDate(0, 0, -3)
	if l, err = b.s.backupsOf(ctx, a, b.now()); err != nil || *l[0]["total"].(*int) != 0 {
		t.Error(l, err)
	}
	day := b.now().UTC().Format("2006-01-02")
	folder := filepath.Join(b.s.c.Syslog, "switch", day[:7])
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, day+".jsonl"), []byte(strings.Repeat(`{"cisco":"LINK-3-UPDOWN"}`+"\n", 200000)), 0o600); err != nil {
		t.Fatal(err)
	}
	m := reports.Month{Month: a.Format("2006-01"), Ini: a.Unix(), End: a.AddDate(0, 1, 0).Unix()}
	before := incidentsLimit
	incidentsLimit = time.Nanosecond
	defer func() { incidentsLimit = before }()
	if i, err := b.s.incidentsOf(ctx, m, b.now(), nil); err != nil || i != nil {
		t.Error("without time to read", i, err)
	}
	incidentsLimit = before
	c, end := context.WithCancel(ctx)
	end()
	if _, err := b.s.incidentsOf(c, m, b.now(), nil); !errors.Is(err, context.Canceled) {
		t.Error("not cut short", err)
	}
	incidentsLimit = 5 * time.Minute // «with time»: 200 000 lines under -race on a loaded machine can take longer than production's 8 s
	if i, err := b.s.incidentsOf(ctx, m, b.now(), nil); err != nil || i == nil {
		t.Error(i, err)
	}
}
