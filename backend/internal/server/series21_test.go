package server

import (
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/series"
)

const h0 = int64(1_800_000_000) / 3600 * 3600

// shape: "v" for a point with a value, "_" for an empty point (a gap), with its time relative to h0 in seconds.
func shape(r api.Series) (l []string) {
	for _, p := range r.Points {
		x := "v"
		if p.V == nil {
			x = "_"
		}
		l = append(l, x+time.Duration((p.T.Unix()-h0)*int64(time.Second)).String())
	}
	return l
}

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

// What wasn't measured at the end of the range comes out as a gap (an empty point), and in between too, in all four series shapes:
// segments, hourly from segments, stored hourly (hourly metrics) and port rates.
func TestSeriesWithFinalGap(t *testing.T) {
	end := h0 + 3*3600
	r := segments(api.Series{}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}}, h0, end)
	equal(t, "tramos", shape(r), "v0s", "v10m0s", "_11m0s")
	r = byHour(api.Series{PerHour: true}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}, {Since: h0 + 2*3600, Until: h0 + 2*3600 + 60, V: 2}}, h0, end)
	equal(t, "hourly", shape(r), "v0s", "_1h0m0s", "v2h0m0s")
	r = byHour(api.Series{PerHour: true}, []series.Segment{{Since: h0, Until: h0 + 600, V: 1}}, h0, end)
	equal(t, "hourly, without the end", shape(r), "v0s", "_1h0m0s")
	r = savedHours(api.Series{PerHour: true}, []series.Hour{{TS: h0, Avg: 1}, {TS: h0 + 2*3600, Avg: 2}}, nil, h0, h0+5*3600)
	equal(t, "stored hours", shape(r), "v0s", "_1h0m0s", "v2h0m0s", "_3h0m0s")
	m := func(ts int64) series.PortSample { return series.PortSample{TS: ts, Seconds: 60, InBps: 5} }
	ent := func(x series.PortSample) float64 { return float64(x.InBps) }
	r = rates(api.Series{}, []series.PortSample{m(h0), m(h0 + 60), m(h0 + 1200)}, ent, h0+3600)
	equal(t, "tasas", shape(r), "v0s", "v1m0s", "_2m0s", "v20m0s", "_21m0s")
	r = rates(api.Series{PerHour: true}, []series.PortSample{m(h0), m(h0 + 2*3600)}, ent, end)
	equal(t, "hourly rates", shape(r), "v0s", "_1h0m0s", "v2h0m0s")
}

// The current hour (not yet stored by the hourly summary) comes from the raw data; the final gap only if it really wasn't measured.
// In hourly rates, the hour just started isn't a gap if the last sample is recent.
func TestHourInProgressNotIsGap(t *testing.T) {
	var saved []series.Hour
	for i := range int64(12) {
		saved = append(saved, series.Hour{TS: h0 + i*3600, Avg: 1})
	}
	end := h0 + 12*3600 + 1800 // 12:30
	r := savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 12*3600, Until: end - 60, V: 5}}, h0, end)
	if f := shape(r); f[len(f)-1] != "v12h0m0s" || len(f) != 13 {
		t.Fatal("with raw data from 12:00 to 12:30:", f)
	}
	r = savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 11*3600, Until: h0 + 11*3600 + 1800, V: 5}}, h0, end)
	if f := shape(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("no raw data since 11:30:", f)
	}
	m := func(ts int64) series.PortSample { return series.PortSample{TS: ts, Seconds: 60, InBps: 5} }
	ent := func(x series.PortSample) float64 { return float64(x.InBps) }
	var l []series.PortSample
	for ts := h0 + 11*3600; ts < h0+12*3600; ts += 60 {
		l = append(l, m(ts))
	}
	r = rates(api.Series{PerHour: true}, l, ent, h0+12*3600+30) // 12:00:30, the last sample at 11:59
	if f := shape(r); f[len(f)-1] != "v11h0m0s" {
		t.Fatal("the hour just started is not a gap:", f)
	}
	r = rates(api.Series{PerHour: true}, l[:30], ent, h0+12*3600+1800) // no samples since 11:30
	if f := shape(r); f[len(f)-1] != "_12h0m0s" {
		t.Fatal("no samples since 11:30:", f)
	}
}

// After a long outage (06:00 to 10:59), at 12:02 with 11:00 not stored yet, the hourly chart doesn't bridge the gap:
// […v5h, _6h, v11h, v12h].
func TestOutageLengthByHour(t *testing.T) {
	var saved []series.Hour
	for i := range int64(6) {
		saved = append(saved, series.Hour{TS: h0 + i*3600, Avg: 1})
	}
	end := h0 + 12*3600 + 120
	r := savedHours(api.Series{PerHour: true}, saved, []series.Segment{{Since: h0 + 11*3600, Until: end - 60, V: 5}}, h0, end)
	f := shape(r)
	equal(t, "outage", f[len(f)-4:], "v5h0m0s", "_6h0m0s", "v11h0m0s", "v12h0m0s")
}
